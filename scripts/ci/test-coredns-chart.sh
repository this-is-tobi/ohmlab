#!/usr/bin/env bash
# The bootstrap chart's optional CoreDNS, rendered each way it can be turned on:
#
# - off: nothing of it renders;
# - one replica: no PodDisruptionBudget, which would make the pod impossible to
#   evict and so its node impossible to drain;
# - two replicas: a budget that keeps one pod, and the pods spread over nodes;
# - always: the kube-dns Service keeps the ClusterIP every kubelet hands out
#   (--cluster-dns), the pods resolve with the node's resolvers (dnsPolicy
#   Default, or they would forward to their own Service and stop on the loop
#   plugin), and the node list reaches the hosts file.
#
#   test-coredns-chart.sh
#
# Needs helm, yq (mikefarah v4) and jq. No render is printed.
set -uo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
CHART="$ROOT/charts/ohmlab"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failures=0

if [ -f "$CHART/Chart.lock" ] && [ ! -d "$CHART/charts" ]; then
  helm dependency build "$CHART" >/dev/null || { echo "cannot build the dependencies of $CHART" >&2; exit 1; }
fi

# render <name> <--set args...>: the CoreDNS objects as JSON lines in $work/<name>.
render() {
  local name="$1"; shift
  helm template ohmlab "$CHART" --namespace argocd-system --show-only templates/coredns.yaml "$@" 2>"$work/err" \
    | yq -o=json -I=0 'select(. != null)' >"$work/$name" || true
}

# expect <label> <name> <jq filter> <expected>: the filter over the objects, slurped.
expect() {
  local label="$1" got
  got=$(jq -s -r "$3" "$work/$2" 2>&1)
  if [ "$got" = "$4" ]; then echo "ok   $label"; else echo "FAIL $label: got '$got', expected '$4'"; failures=$((failures + 1)); fi
}

render off
expect "off: no object renders" off 'length' 0

render one --set coredns.enabled=true --set coredns.replicas=1
expect "one replica: no PodDisruptionBudget" one '[.[] | select(.kind == "PodDisruptionBudget")] | length' 0
expect "one replica: no topology spread (it would leave a one-node cluster pending)" one '.[] | select(.kind == "Deployment") | .spec.template.spec.topologySpreadConstraints // [] | length' 0

render two --set coredns.enabled=true --set coredns.replicas=2 \
  --set 'coredns.nodeHosts[0].ip=192.0.2.10' --set 'coredns.nodeHosts[0].name=node-a'
expect "two replicas: a budget keeps one pod" two '[.[] | select(.kind == "PodDisruptionBudget") | .spec.minAvailable] | first' 1
expect "two replicas: spread over hostnames" two '.[] | select(.kind == "Deployment") | .spec.template.spec.topologySpreadConstraints[0].topologyKey' kubernetes.io/hostname
expect "two replicas: the Deployment runs two pods" two '.[] | select(.kind == "Deployment") | .spec.replicas' 2

for variant in one two; do
  expect "$variant: kube-dns keeps the ClusterIP every kubelet hands out" "$variant" '.[] | select(.kind == "Service" and .metadata.name == "kube-dns") | .spec.clusterIP' 10.43.0.10
  expect "$variant: the pods resolve with the node's resolvers" "$variant" '.[] | select(.kind == "Deployment") | .spec.template.spec.dnsPolicy' Default
  expect "$variant: objects are in kube-system" "$variant" '[.[] | select(.kind == "Deployment" or .kind == "Service") | .metadata.namespace] | unique | join(",")' kube-system
done
expect "the node list reaches the hosts file" two '.[] | select(.kind == "ConfigMap") | .data.NodeHosts | contains("192.0.2.10 node-a")' true

exit $((failures > 0))
