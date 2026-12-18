#!/usr/bin/env bash
# Decision table for scripts/ci/check-coredns-ownership.sh on throwaway trees.
set -uo pipefail

SCRIPT="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/check-coredns-ownership.sh"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
fail=0

# setup <name> <k3sBundledCoreDns line or empty> <coredns.enabled: true|false|absent>
# Prints the group_vars file; the instance dir is <name>/instances/prod.
setup() {
  local root="$work/$1" inst="$work/$1/instances/prod"
  mkdir -p "$inst/values/core" "$root/group_vars"
  printf 'k3sCni: cilium\n%s\n' "$2" >"$root/group_vars/k3s.yml"
  case "$3" in
    true | false) printf 'coredns:\n  enabled: %s\n' "$3" >"$inst/values/core/ohmlab.yaml" ;;
    *) printf 'rootManager:\n  enabled: true\n' >"$inst/values/core/ohmlab.yaml" ;;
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

check "k3s's CoreDNS, the chart's off: consistent" 0 "$(setup bundled 'k3sBundledCoreDns: true' false)" "owned by k3s"
check "no variable and no chart value: the k3s default, consistent" 0 "$(setup default '' absent)" "owned by k3s"
check "the chart's CoreDNS with k3s's switched off: consistent" 0 "$(setup chart 'k3sBundledCoreDns: false' true)" "owned by the chart"
check "the chart's CoreDNS while k3s's is on fails" 1 "$(setup fight 'k3sBundledCoreDns: true' true)" "own the same objects"
check "the chart's CoreDNS with no variable (k3s's on by default) fails" 1 "$(setup fightdefault '' true)" "own the same objects"
check "k3s's switched off with no chart CoreDNS fails" 1 "$(setup nodns 'k3sBundledCoreDns: false' false)" "nothing would serve cluster DNS"
check "k3s's switched off, chart value absent, fails" 1 "$(setup nodnsabsent 'k3sBundledCoreDns: false' absent)" "nothing would serve cluster DNS"

check "a templated value is refused, not guessed" 1 "$(setup templated 'k3sBundledCoreDns: "{{ coredns_bundled }}"' true)" "not a literal true or false"

# A commented-out flag is not the flag.
root=$(setup commented '# k3sBundledCoreDns: false' true)
check "a commented-out k3sBundledCoreDns does not count" 1 "$root" "own the same objects"

# One instance enabling it is enough: they share the cluster.
root=$(setup two 'k3sBundledCoreDns: false' false)
mkdir -p "$root/instances/other/values/core"
printf 'coredns:\n  enabled: true\n' >"$root/instances/other/values/core/ohmlab.yaml"
out=$("$SCRIPT" "$root/group_vars/k3s.yml" "$root/instances/prod" "$root/instances/other" 2>&1); rc=$?
if [ "$rc" = 0 ]; then echo "ok   one of two instances enabling the chart's CoreDNS is enough"; else echo "FAIL two instances: exit $rc"; printf '%s\n' "$out" | sed 's/^/     /'; fail=1; fi

# A missing inventory file is an error, not a pass.
out=$("$SCRIPT" "$work/nope.yml" 2>&1); rc=$?
if [ "$rc" = 1 ] && grep -qF 'no such file' <<<"$out"; then echo "ok   a missing group_vars file fails"; else echo "FAIL missing file: exit $rc"; fail=1; fi

exit "$fail"
