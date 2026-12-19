#!/usr/bin/env bash
# The servers upload their etcd snapshots to the object storage only when three
# things agree: the servers' flag (k3sEtcdS3 in the inventory), the k3s app of
# the instance (the Secret k3s reads its S3 settings from), and the address the
# servers' hosts file maps the store's name to (k3sEtcdS3IP) being the one the
# store's second Service has (storage.stores.<name>.hostAccess.clusterIP).
# Any one missing fails only when a snapshot is taken, in k3s's log; nothing in
# a render shows it.
#
#   check-etcd-snapshots.sh <k3s group_vars file> [<instance dir>...]
#
# The instance dirs default to INSTANCES_DIR's. They are read as one cluster.
# Prints `ok   ...` or `FAIL ...`; exits 1 on a mismatch. Needs yq (mikefarah v4).
set -uo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
LIB="$ROOT/scripts/lib"
# shellcheck source=scripts/lib/instances.sh
source "$LIB/instances.sh"

vars="${1:?k3s group_vars file}"
shift
[ -f "$vars" ] || { echo "FAIL $vars: no such file"; exit 1; }
name="${vars#"$ROOT"/}"

if [ "$#" -gt 0 ]; then dirs=("$@"); else mapfile -t dirs < <(instance_dirs); fi

# The flag is read as a value, not matched in the args text: the args are a
# Jinja string. Absent means off. yq's `//` also replaces a false, so presence
# is tested instead.
flag=$(yq 'with_entries(select(.key == "k3sEtcdS3")) | (.k3sEtcdS3 | tostring) // "false"' "$vars")
case "$flag" in
  true | false) ;;
  null | "") flag=false ;;
  *) echo "FAIL $name: k3sEtcdS3 is '$flag', not a literal true or false"; exit 1 ;;
esac
if [ "$flag" = false ]; then
  echo "ok   etcd snapshots: stay on the servers (k3sEtcdS3 is off)"
  exit 0
fi

ip=$(yq '.k3sEtcdS3IP // ""' "$vars")
[ -n "$ip" ] || { echo "FAIL $name: k3sEtcdS3 is true but k3sEtcdS3IP is empty: the servers cannot reach the store"; exit 1; }

with_app=()
for d in "${dirs[@]}"; do
  [ -f "$d/core.yaml" ] || continue
  [ "$(yq '[.apps[] | select(.app == "k3s" and (.enabled | tostring) == "true")] | length' "$d/core.yaml")" -gt 0 ] && with_app+=("$d")
done
if [ "${#with_app[@]}" -eq 0 ]; then
  echo "FAIL $name: k3sEtcdS3 is true but no instance enables the k3s app in core.yaml: k3s would find no Secret to upload with"
  exit 1
fi

for d in "${with_app[@]}"; do
  addresses=$(yq '[.storage.stores[]? | .hostAccess.clusterIP | select(. != null)] | .[]' "$d/instance.yaml" 2>/dev/null)
  if [ -z "$addresses" ]; then
    echo "FAIL ${d#"$ROOT"/}/instance.yaml: no store sets hostAccess, but $name turns on k3sEtcdS3: the servers would be refused at the store"
    exit 1
  fi
  if ! grep -qxF "$ip" <<<"$addresses"; then
    echo "FAIL $name: k3sEtcdS3IP is $ip but the store's hostAccess.clusterIP in ${d#"$ROOT"/}/instance.yaml is $(paste -sd, - <<<"$addresses"): the servers' hosts file would point at nothing"
    exit 1
  fi
done
echo "ok   etcd snapshots: the servers upload to the store at $ip, the k3s app is on"
