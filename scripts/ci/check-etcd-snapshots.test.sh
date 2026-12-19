#!/usr/bin/env bash
# Decision table for scripts/ci/check-etcd-snapshots.sh on throwaway trees.
set -uo pipefail

SCRIPT="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/check-etcd-snapshots.sh"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
fail=0

# setup <name> <group_vars lines> <store's hostAccess.clusterIP or none> <k3s app enabled: true|false|absent>
# Prints the root; the group_vars file is <root>/group_vars/k3s.yml, the instance <root>/instances/prod.
setup() {
  local root="$work/$1" inst="$work/$1/instances/prod"
  mkdir -p "$inst" "$root/group_vars"
  printf 'k3sCni: cilium\n%s\n' "$2" >"$root/group_vars/k3s.yml"
  if [ "$3" = none ]; then
    printf 'storage:\n  stores:\n    rustfs-backups: {app: rustfs-backups}\n' >"$inst/instance.yaml"
  else
    printf 'storage:\n  stores:\n    rustfs-backups:\n      app: rustfs-backups\n      hostAccess: {sources: [10.45.0.0/16], clusterIP: %s}\n' "$3" >"$inst/instance.yaml"
  fi
  printf 'apps:\n- {app: vault-operator, enabled: "true"}\n' >"$inst/core.yaml"
  case "$4" in
    true | false) printf -- '- {app: k3s, enabled: "%s", namespace: kube-system}\n' "$4" >>"$inst/core.yaml" ;;
  esac
  echo "$root"
}

check() { # label expected-exit root [text the output must contain]
  local out rc
  out=$("$SCRIPT" "$3/group_vars/k3s.yml" "$3/instances/prod" 2>&1); rc=$?
  if [ "$rc" != "$2" ]; then
    echo "FAIL $1: exit $rc, expected $2"; printf '%s\n' "$out" | sed 's/^/     /'; fail=1
  elif [ -n "${4:-}" ] && ! grep -qF -- "$4" <<<"$out"; then
    echo "FAIL $1: output does not contain '$4'"; printf '%s\n' "$out" | sed 's/^/     /'; fail=1
  else
    echo "ok   $1"
  fi
}

ON=$'k3sEtcdS3: true\nk3sEtcdS3IP: 10.43.0.250'
check "no variable: snapshots stay on the servers, consistent" 0 "$(setup absent '' none absent)" "stay on the servers"
check "off, whatever the instance has: consistent" 0 "$(setup off 'k3sEtcdS3: false' 10.43.0.250 true)" "stay on the servers"
check "on, the store's address and the app: consistent" 0 "$(setup good "$ON" 10.43.0.250 true)" "10.43.0.250"
check "on with the app absent from core.yaml fails" 1 "$(setup noapp "$ON" 10.43.0.250 absent)" "no instance enables the k3s app"
check "on with the app disabled fails" 1 "$(setup disabled "$ON" 10.43.0.250 false)" "no instance enables the k3s app"
check "on with another address than the store's fails" 1 "$(setup drift $'k3sEtcdS3: true\nk3sEtcdS3IP: 10.43.0.9' 10.43.0.250 true)" "10.43.0.9"
check "on with a store that has no hostAccess fails" 1 "$(setup nohost "$ON" none true)" "no store"
check "on with no address fails" 1 "$(setup noip 'k3sEtcdS3: true' 10.43.0.250 true)" "k3sEtcdS3IP"
check "a flag that is not a literal fails" 1 "$(setup jinja "k3sEtcdS3: \"{{ x }}\"" 10.43.0.250 true)" "not a literal"

exit "$fail"
