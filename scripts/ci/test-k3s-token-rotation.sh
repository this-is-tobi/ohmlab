#!/usr/bin/env bash
# Tests the play that replaces the k3s token (tag k3s-rotate-token) on a real
# cluster: three servers and an agent, each a container running systemd, made
# by the playbook's own k3s-masters and k3s-workers tags at the example
# inventory's k3sVersion.
#
# Every node joins through the last server, which is the worst case: it is the
# last to learn the new token.
#
#   [PLAYS_OUTPUT=<file>] test-k3s-token-rotation.sh [rotate|resume]
#
# rotate: the play from start to end. resume: from the worst place it can stop.
# Both by default, on one cluster. PLAYS_OUTPUT keeps what every play printed.
#
# Needs docker, ansible with ansible/collections/requirements.yml, yq and curl.
# It downloads k3s, and each takes about three minutes.
set -uo pipefail

case "${1:-all}" in
  all | rotate | resume) scenario="${1:-all}" ;;
  *) echo "usage: $0 [rotate|resume]" >&2; exit 2 ;;
esac

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
P="ohmlab-token-$$"
NODES="s1 s2 s3 a1"
work=$(mktemp -d)
INV="$work/inventory"
TOKEN_FILE="$INV/group_vars/.k3sToken"
all="${PLAYS_OUTPUT:-$work/all-out}"
: >"$all"
collections="${ANSIBLE_COLLECTIONS_PATH:-$HOME/.ansible/collections:/usr/share/ansible/collections}"
clean() {
  local n
  for n in $NODES; do docker rm -fv "$P-$n" >/dev/null 2>&1; done
  docker network rm "$P" >/dev/null 2>&1
  docker image rm "$P" >/dev/null 2>&1
  rm -rf "$work"
}
trap clean EXIT

failures=0
check() { # <label> <expected> <actual>
  if [ "$3" = "$2" ]; then echo "ok   $1"; else
    echo "FAIL $1"; echo "     expected: $2"; echo "     actual:   $3"; failures=$((failures + 1))
  fi
}
on() { local n=$1; shift; docker exec -i "$P-$n" "$@"; }
k() { on s1 k3s kubectl "$@"; }

# play <tags> [args...]: the playbook, quietly. Its output is kept: no token
# may be in it, whatever the verbosity.
play() {
  local tags=$1; shift
  HOME="$work/home" ANSIBLE_CONFIG="$ROOT/ansible/ansible.cfg" ANSIBLE_VAULT_PASSWORD_FILE="$work/vault-password" \
    ANSIBLE_COLLECTIONS_PATH="$collections" ANSIBLE_NOCOLOR=1 \
    ansible-playbook "$ROOT/ansible/install.yml" -i "${inventory:-$INV}" --tags "$tags" -vv "$@" >"$work/out" 2>&1
  rc=$?
  cat "$work/out" >>"$all"
}
# explain: the end of the last play, when it did not do what it should.
explain() { tail -40 "$work/out" | cut -c1-400; }

token() { on "$1" cat /var/lib/rancher/k3s/server/token; }
# keep <name>: remembers the token in use, for the checks below, and how a file
# that holds it looks when Ansible prints what it read.
keep() {
  token s1 >"$work/$1"
  cat "$work/$1" >>"$work/tokens"
  on s1 sh -c 'cd /var/lib/rancher/k3s/server && base64 -w0 token && echo && base64 -w0 node-token && echo' >>"$work/encoded"
}
# answer <server> <name>: what the server says to who holds that token.
answer() {
  sed 's/.*::server:\(.*\)/user = "server:\1"/' "$work/$2" \
    | curl -sk -o /dev/null -w '%{http_code}' -K - "https://$(docker port "$P-$1" 6443 | head -1)/v1-k3s/server-bootstrap"
}
# door <old> <new>: whether each server refuses the one and takes the other.
door() { local s; for s in s1 s2 s3; do printf '%s %s ' "$(answer $s "$1")" "$(answer $s "$2")"; done; }
ready() { k get nodes --no-headers 2>/dev/null | awk '$2 == "Ready"' | wc -l | tr -d ' '; }
# pods: the containers that run, to see that none was restarted.
pods() { k get pods -A -o jsonpath='{range .items[*]}{.metadata.uid} {.status.containerStatuses[*].containerID}{"\n"}{end}' | sort; }
# traces: what a rotation leaves on the nodes while it is under way.
traces() {
  local n
  for n in $NODES; do
    on $n sh -c 'ls /etc/rancher/k3s/token-rotation /etc/rancher/k3s/restart-for-token /var/lib/rancher/k3s/server/db/snapshots/before-token-rotation-* 2>/dev/null' | sed "s|^|$n |"
  done
}

version=$(yq '.k3sVersion' "$ROOT/ansible/inventory-example/group_vars/k3s.yml")
case "$(docker info --format '{{.Architecture}}')" in
  aarch64 | arm64) binary=k3s-arm64 ;;
  *) binary=k3s ;;
esac
mkdir -p "$work/image" "$work/home"
echo dummy >"$work/vault-password"
curl -fsSL -o "$work/image/k3s" "https://github.com/k3s-io/k3s/releases/download/$version/$binary" || { echo "cannot download k3s $version"; exit 1; }
cat >"$work/image/Dockerfile" <<'DOCKERFILE'
FROM debian:trixie-slim
RUN apt-get update && apt-get install -y --no-install-recommends systemd systemd-sysv python3 iproute2 iptables kmod ca-certificates curl \
  && rm -rf /var/lib/apt/lists/* && mkdir -p /etc/rancher/k3s
COPY k3s /usr/local/bin/k3s
RUN chmod 0755 /usr/local/bin/k3s
STOPSIGNAL SIGRTMIN+3
CMD ["/sbin/init"]
DOCKERFILE
docker build -q -t "$P" "$work/image" >/dev/null || { echo "cannot build the node image"; exit 1; }

cp -R "$ROOT/ansible/inventory-example" "$INV"
P="$P" yq -n '.k3s.children.masters.hosts = {"s1": {}, "s2": {}, "s3": {}} | .k3s.children.workers.hosts = {"a1": {}}
  | .k3s.children[].hosts |= with_entries(.value.ansible_host = strenv(P) + "-" + .key)
  | .gateway.hosts = {} | .all.vars.ansible_connection = "community.docker.docker"' >"$INV/hosts.yml"
yq -i '.ansible_user = "root" | del(.ansible_password)' "$INV/group_vars/all.yml"
flags="--node-name {{ inventory_hostname }}"
F="$flags" yq -i '.k3sApiServerEndpoint = "api" | .k3sResolvConfPath = "" | .k3sExtraAgentArgs = strenv(F)
  | .k3sExtraServerArgs = strenv(F) + " --tls-san api --disable traefik --disable metrics-server --disable local-storage --disable servicelb"' "$INV/group_vars/k3s.yml"

docker network create "$P" >/dev/null
for n in $NODES; do
  docker run -d --name "$P-$n" --hostname "$n" --network "$P" --network-alias "$n" --privileged --cgroupns private \
    --tmpfs /run --tmpfs /run/lock -v /var/lib/rancher -v /var/lib/kubelet -p 127.0.0.1::6443 "$P" >/dev/null || exit 1
done
# join_through <server>: the address every node joins through.
join_through() {
  local n ip
  ip=$(docker inspect -f "{{(index .NetworkSettings.Networks \"$P\").IPAddress}}" "$P-$1")
  for n in $NODES; do on $n sh -c "{ grep -v ' api$' /etc/hosts; echo '$ip api'; } >/tmp/hosts && cat /tmp/hosts >/etc/hosts"; done
}

join_through s1
play k3s-masters,k3s-workers
for _ in $(seq 60); do [ "$(ready)" = 4 ] && [ -n "$(k get pods -A --no-headers 2>/dev/null | grep -w Running)" ] && break; sleep 2; done
[ "$rc $(ready)" = "0 4" ] || { echo "the playbook made no cluster (exit $rc, $(ready) nodes ready)"; explain; exit 1; }
join_through s3

if [ "$scenario" != resume ]; then
  keep first
  play k3s-rotate-token --limit s1
  check "a run that leaves nodes out is refused" "nonzero same" \
    "$([ "$rc" -ne 0 ] && echo nonzero || echo 0) $(token s1 | cmp -s - "$work/first" && echo same || echo changed)"

  # It would not start again, once its token is replaced behind its back.
  cp -R "$INV" "$work/short"
  yq -i 'del(.k3s.children.workers.hosts.a1)' "$work/short/hosts.yml"
  inventory="$work/short" play k3s-rotate-token
  check "a node the inventory does not have is refused" "nonzero same" \
    "$([ "$rc" -ne 0 ] && echo nonzero || echo 0) $(token s1 | cmp -s - "$work/first" && echo same || echo changed)"

  pods >"$work/pods"
  play k3s-rotate-token
  keep second
  check "the play replaces the token: exit" "0" "$rc"
  [ "$rc" = 0 ] || explain
  check "the token is another one" "changed" "$(cmp -s "$work/first" "$work/second" && echo same || echo changed)"
  check "every server refuses the old one and takes the new one" "401 200 401 200 401 200 " "$(door first second)"
  check "the inventory keeps the new one, for its owner only" "same -rw-------" \
    "$([ "$(cat "$TOKEN_FILE")" = "$(cat "$work/second")" ] && echo same || echo other) $(ls -l "$TOKEN_FILE" | cut -c1-10)"
  check "every node is ready" "4" "$(ready)"
  check "no container was restarted" "same" "$([ -s "$work/pods" ] && pods | cmp -s - "$work/pods" && echo same || echo changed)"
  check "nothing is left on the nodes" "" "$(traces)"

  # A vaulted token from before the rotation used to win over the cluster's.
  V="$(cat "$work/first")" yq -i '.vault_k3s_token = strenv(V)' "$INV/group_vars/vault.yml"
  play k3s-workers --limit a1
  check "a stale vaulted token does not reach a node" "0 same" \
    "$rc $([ "$(on a1 cat /etc/rancher/k3s/token)" = "$(cat "$work/second")" ] && echo same || echo other)"
  play k3s-workers --limit a1 -e token_server_file=/nowhere
  check "nor when the first server cannot tell which one is in use" "0 same" \
    "$rc $([ "$(on a1 cat /etc/rancher/k3s/token)" = "$(cat "$work/second")" ] && echo same || echo other)"
  yq -i '.vault_k3s_token = ""' "$INV/group_vars/vault.yml"
fi

if [ "$scenario" != rotate ]; then
  # The worst stop: the token changed, no node was told, and one server restarted
  # in between with the old one, which leaves it unable to start. Another was
  # given the new one by the k3s-masters play, which restarts nothing. Then the
  # agent hangs as it starts.
  keep before
  on s1 sh -c 'sha256sum </var/lib/rancher/k3s/server/token >/etc/rancher/k3s/token-rotation && touch /etc/rancher/k3s/restart-for-token &&
    k3s token rotate >/dev/null 2>&1 && echo done >/etc/rancher/k3s/token-rotation'
  keep third
  token s1 | on s3 sh -c 'cat >/etc/rancher/k3s/token'
  on s2 systemctl restart k3s >/dev/null 2>&1
  sleep 8
  check "a server that restarts with the old token is down" "yes" "$([ "$(on s2 systemctl is-active k3s)" = active ] && echo no || echo yes)"
  on a1 sh -c 'mkdir -p /etc/systemd/system/k3s.service.d && printf "[Service]\nExecStartPre=/bin/sleep infinity\n" >/etc/systemd/system/k3s.service.d/broken.conf && systemctl daemon-reload'
  play k3s-rotate-token -e token_ready_timeout=60
  check "a node that does not come back stops the run" "nonzero" "$([ "$rc" -ne 0 ] && echo nonzero || echo 0)"
  check "the servers are done by then, the one that was down too" "401 200 401 200 401 200 " "$(door before third)"
  check "the nodes say where it stopped" "s1 /etc/rancher/k3s/token-rotation a1 /etc/rancher/k3s/restart-for-token" "$(traces | grep -v snapshots | tr '\n' ' ' | sed 's/ $//')"
  on a1 sh -c 'rm -r /etc/systemd/system/k3s.service.d && systemctl daemon-reload'
  play k3s-rotate-token
  check "running again finishes, with the same token" "0 same 4" "$rc $(token s1 | cmp -s - "$work/third" && echo same || echo changed) $(ready)"
  [ "$rc" = 0 ] || explain
  check "nothing is left on the nodes after that" "" "$(traces)"
fi

# The passwords alone: the first half of a token is the CA's public hash.
sed 's/.*::server://' "$work/tokens" | sort -u >"$work/passwords"
check "no token reaches the output" "known 0" "$([ "$(wc -l <"$work/passwords")" -ge 2 ] && echo known || echo none) $(grep -cFf "$work/passwords" "$all")"
check "nor does a file that holds one" "known 0" "$([ -s "$work/encoded" ] && echo known || echo none) $(grep -cFf "$work/encoded" "$all")"

exit "$failures"
