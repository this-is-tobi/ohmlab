#!/usr/bin/env bash
# Decision table for scripts/ci/check-agent-clusters.sh. Two instances, a hub
# and the layer of a remote cluster, are rendered once with the real charts;
# each case then changes that render.
set -uo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
SCRIPT="$ROOT/scripts/ci/check-agent-clusters.sh"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
fail=0

# instance <name> <instance.yaml extra>: its folder, the apps on stdin.
instance() {
  local d="$work/repo/argo-cd/instances/$1"
  mkdir -p "$d/values/core"
  printf 'instance: {name: %s, env: %s}\nrepoURL: https://git.example/x.git\n%s\n' "$1" "$1" "$2" >"$d/instance.yaml"
  cat >"$d/core.yaml"
  printf 'apps: []\n' >"$d/tenant.yaml"
}
instance hub "" <<'YAML'
apps:
- {app: ohmlab, enabled: "true", namespace: argocd-system, chartPath: charts/ohmlab}
- {app: vault-operator, enabled: "true", namespace: vault-operator-system}
YAML
cat >"$work/repo/argo-cd/instances/hub/values/core/ohmlab.yaml" <<'YAML'
agentPrincipal: {enabled: true, host: agents.example.com}
clusters:
  edge: {agent: true}
  old: {server: "https://old.example.com:6443"}
vso: {enabled: true}
argo-cd:
  server:
    extraArgs: [--redis=argocd-agent-redis-proxy:6379]
YAML
cat >"$work/repo/argo-cd/instances/hub/values/core/vault-operator.yaml" <<'YAML'
vault:
  externalConfig:
    agentPrincipal: {host: agents.example.com}
    spokeClusters:
    - {name: edge, agent: true, oidcDiscoveryUrl: https://edge.example.com, instances: []}
YAML
instance edge "destination: {name: edge}" <<'YAML'
apps:
- {app: argocd-agent, enabled: "true", namespace: argocd-system}
YAML
cat >"$work/repo/argo-cd/instances/edge/values/core/argocd-agent.yaml" <<'YAML'
agent:
  cluster: edge
  principal: {host: agents.example.com}
hubVault: {address: https://vault.example.com}
YAML

# expect <label> <expected exit> <text the output must hold> <render dir>
expect() {
  local out rc
  out=$("$SCRIPT" "$4" 2>&1); rc=$?
  if [ "$rc" = "$2" ] && grep -qF -- "$3" <<<"$out"; then echo "ok   $1"; else
    echo "FAIL $1 (exit $rc, want $2, looking for '$3')"; printf '%s\n' "$out" | cut -c1-300 | sed 's/^/     /'; fail=1
  fi
}

if ! INSTANCES_DIR="$work/repo/argo-cd/instances" RENDER_OUT="$work/render" "$ROOT/scripts/ci/render-instance.sh" >"$work/render.log" 2>&1; then
  echo "FAIL the instances do not render"; sed 's/^/     /' "$work/render.log"; exit 1
fi
expect "a hub and its remote cluster" 0 "ok   edge: hub/core/ohmlab declares it, edge/core/argocd-agent is its agent" "$work/render"

# The CRDs are most of the render, and no case reads them.
for f in "$work"/render/*/*/*.yaml; do yq -i 'select(.kind != "CustomResourceDefinition")' "$f"; done
AGENT=edge/core/argocd-agent HUB=hub/core/ohmlab VAULT=hub/core/vault-operator
# change <case>: a fresh copy of the render, its path in $r.
change() { r="$work/$1"; cp -R "$work/render" "$r"; }
# image <file> <workload> <image>
image() { W="$2" I="$3" yq -i '(select(.metadata.name == strenv(W) and .spec.template != null) | .spec.template.spec.containers[0].image) = strenv(I)' "$1"; }

change undeclared; yq -i 'select(.metadata.name != "cluster-edge")' "$r/$HUB.yaml"
expect "a cluster no hub declares" 1 "FAIL edge: edge/core/argocd-agent goes there, and no hub declares it (clusters.edge.agent: true)" "$r"
change nohub; rm -r "$r/hub"
expect "without a hub, nothing is checked" 0 "ok   agent clusters not checked: no instance enables the ohmlab app" "$r"
change none; rm -r "$r/edge"; yq -i 'select(.metadata.name != "cluster-edge")' "$r/$HUB.yaml"
expect "no agent cluster at all" 0 "ok   no cluster goes through an agent" "$r"
# by_url <URL>: one more instance, dev, whose one app goes to that URL.
by_url() { mkdir -p "$r/dev/tenant"; echo "$1 dev-gitea" >"$r/dev/tenant/gitea.destination"; echo 'kind: ConfigMap' >"$r/dev/tenant/gitea.yaml"; }
by_url https://gone.example.com:6443
expect "nor are URLs checked then" 0 "ok   no cluster goes through an agent" "$r"
change left; by_url https://edge.example.com:6443
expect "an instance left on the URL of a cluster that moved to an agent" 1 "FAIL https://edge.example.com:6443: dev/tenant/gitea goes there by URL, and the hub declares no cluster with it (clusters.<name>.server): with agent: true, its instance needs destination.name \"<name>\"" "$r"
change token; by_url https://old.example.com:6443/
expect "an instance on a cluster the hub calls itself" 0 "ok   edge:" "$r"
change waiting; rm -r "$r/edge"
expect "a declared cluster that no instance uses yet" 0 "ok   edge: hub/core/ohmlab declares it, no instance goes there yet" "$r"

change agentless; mv "$r/$AGENT.yaml" "$r/edge/core/gitea.yaml"; mv "$r/$AGENT.destination" "$r/edge/core/gitea.destination"; echo 'kind: ConfigMap' >"$r/edge/core/gitea.yaml"
expect "a cluster without its agent" 1 "FAIL edge: no instance enables argocd-agent there, so nothing applies what the hub sends" "$r"
change twoagents; mkdir -p "$r/more/core"; for e in yaml destination; do cp "$r/$AGENT.$e" "$r/more/core/argocd-agent.$e"; done
expect "two agents on a cluster" 1 "FAIL edge: two agents, edge/core/argocd-agent and more/core/argocd-agent: the hub knows one per cluster" "$r"
change othername; echo "prod argocd-system" >"$r/$AGENT.destination"; echo "edge x" >"$r/$HUB-x.destination"; echo 'kind: ConfigMap' >"$r/$HUB-x.yaml"
expect "an agent on another cluster than its own" 2 "FAIL edge: its agent edge/core/argocd-agent goes to prod" "$r"
change byserver; echo "https://edge.example.com argocd-system" >"$r/$AGENT.destination"
expect "an agent deployed by its cluster's URL" 1 "FAIL edge: its agent edge/core/argocd-agent goes to https://edge.example.com" "$r"

change host; yq -i '(select(.kind == "Deployment") | .spec.template.spec.containers[0].env[] | select(.name == "ARGOCD_AGENT_REMOTE_SERVER") | .value) = "old.example.com"' "$r/$AGENT.yaml"
expect "an agent that calls another host" 1 "FAIL edge: its agent calls old.example.com, and the hub's principal is agents.example.com" "$r"
change login; yq -i '(select(.kind == "Vault") | .spec.externalConfig.auth) |= map(select(.path != "jwt-agent-edge"))' "$r/$VAULT.yaml"
expect "a cluster that cannot log in to the hub's Vault" 1 'FAIL edge: VaultAuth argocd-agent-hub logs in on the jwt mount "jwt-agent-edge", which Vault does not define' "$r"
change role; yq -i '(select(.kind == "Vault") | .spec.externalConfig.secrets[] | select(.type == "pki") | .configuration.roles) |= map(select(.name != "edge"))' "$r/$VAULT.yaml"
expect "a cluster whose certificate no role issues" 1 'FAIL edge: argocd-agent-client-tls asks for a certificate of the role "edge" of pki-agents, which Vault does not define' "$r"
change novault; rm "$r/$VAULT".*
expect "a hub without its Vault" 1 "FAIL edge: its agent asks the hub's Vault for a certificate, and no instance runs one on the hub's cluster" "$r"

# The principal refuses an agent of another version: a hub that moves first can
# no longer send its remotes the update.
A=quay.io/argoprojlabs/argocd-agent C=quay.io/argoproj/argocd
version() { # version <label> <exit> <text> <hub agent> <remote agent> <hub Argo CD> <remote Argo CD>
  change "v-$4-$5-$6-$7"
  image "$r/$HUB.yaml" argocd-agent-principal "$A:$4"; image "$r/$AGENT.yaml" argocd-agent-agent "$A:$5"
  image "$r/$HUB.yaml" argocd-application-controller "$C:$6"; image "$r/$AGENT.yaml" argocd-application-controller "$C:$7"
  expect "$1" "$2" "$3" "$r"
}
version "a remote ahead of the hub, which follows" 0 "disconnected until the hub follows from v0.11.1 to v0.12.0" v0.11.1 v0.12.0 v3.6.7 v3.7.0
version "a remote behind the hub" 1 "FAIL edge: the hub's v0.11.1 refuses its agent v0.10.0, and can then not send it the update: keep agentPrincipal.image.tag at v0.10.0 until the agent has moved" v0.11.1 v0.10.0 v3.6.7 v3.6.7
version "a patch behind is refused too" 1 "FAIL edge: the hub's v0.11.1 refuses its agent v0.11.0" v0.11.1 v0.11.0 v3.6.7 v3.6.7
version "another build of the same version" 1 "FAIL edge: the hub's v0.11.1 refuses its agent v0.11.1-rc1" v0.11.1 v0.11.1-rc1 v3.6.7 v3.6.7
version "a mirror whose tags have no v" 0 "ok   edge: hub/core/ohmlab declares it, edge/core/argocd-agent is its agent" v0.11.1 0.11.1 v3.6.7 v3.6.7
version "the same version, by digest" 0 "ok   edge: hub/core/ohmlab declares it, edge/core/argocd-agent is its agent" v0.11.1 v0.11.1@sha256:0000 v3.6.7 v3.6.8@sha256:0000
version "an Argo CD one minor behind" 0 "ok   edge:" v0.11.1 v0.11.1 v3.6.7 v3.5.9
version "an Argo CD two minors behind" 1 "FAIL edge: Argo CD v3.4.0 there is more than one minor version from the hub's v3.6.7" v0.11.1 v0.11.1 v3.6.7 v3.4.0
version "an Argo CD two minors ahead" 1 "FAIL edge: Argo CD v3.8.0 there is more than one minor version from the hub's v3.6.7" v0.11.1 v0.11.1 v3.6.7 v3.8.0
version "an Argo CD of another major version" 1 "FAIL edge: Argo CD v3.6.7 there is more than one minor version from the hub's v4.0.0" v0.11.1 v0.11.1 v4.0.0 v3.6.7

exit "$fail"
