#!/usr/bin/env bash
# Whoever owns CoreDNS is one: k3s's bundled copy or the ohmlab chart's. The
# chart's (coredns.enabled in an instance's core/ohmlab.yaml) needs k3s's
# switched off (k3sBundledCoreDns: false, k3s's --disable coredns) on every
# server. With the chart's alone both fight over the same objects, with the
# flag alone nothing serves DNS and Argo CD never becomes healthy; neither
# shows in a render.
#
#   check-coredns-ownership.sh <k3s group_vars file> [<instance dir>...]
#
# The instance dirs default to INSTANCES_DIR's. They are read as one cluster:
# a repository whose instances share an inventory but not a cluster does not
# run this check. Prints `ok   ...` or `FAIL ...`; exits 1 on a mismatch. Needs
# yq (mikefarah v4).
set -uo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
LIB="$ROOT/scripts/lib"
# shellcheck source=scripts/lib/instances.sh
source "$LIB/instances.sh"

vars="${1:?k3s group_vars file}"
shift
[ -f "$vars" ] || { echo "FAIL $vars: no such file"; exit 1; }

if [ "$#" -gt 0 ]; then dirs=("$@"); else mapfile -t dirs < <(instance_dirs); fi

chart_owns=()
for d in "${dirs[@]}"; do
  file="$d/values/core/ohmlab.yaml"
  [ -f "$file" ] || continue
  [ "$(yq '.coredns.enabled // false' "$file")" = "true" ] && chart_owns+=("${file#"$ROOT"/}")
done

# The flag's variable is read as a value, not matched in the args text: the
# args are a Jinja string. Absent means the k3s default, the bundled copy.
# yq's `//` also replaces a false, so presence is tested instead.
bundled=$(yq 'with_entries(select(.key == "k3sBundledCoreDns")) | (.k3sBundledCoreDns | tostring) // "true"' "$vars")
case "$bundled" in
  true | false) ;;
  null | "") bundled=true ;;
  *) echo "FAIL ${vars#"$ROOT"/}: k3sBundledCoreDns is '$bundled', not a literal true or false"; exit 1 ;;
esac

if [ "${#chart_owns[@]}" -gt 0 ] && [ "$bundled" = "true" ]; then
  echo "FAIL ${chart_owns[0]}: coredns.enabled is true but ${vars#"$ROOT"/} leaves k3sBundledCoreDns true: k3s's CoreDNS and the chart's would own the same objects"
  exit 1
fi
if [ "${#chart_owns[@]}" -eq 0 ] && [ "$bundled" = "false" ]; then
  echo "FAIL ${vars#"$ROOT"/}: k3sBundledCoreDns is false but no instance sets coredns.enabled: nothing would serve cluster DNS"
  exit 1
fi
if [ "${#chart_owns[@]}" -gt 0 ]; then
  echo "ok   CoreDNS: owned by the chart (${chart_owns[0]}), k3s's switched off"
else
  echo "ok   CoreDNS: owned by k3s, the chart's off"
fi
