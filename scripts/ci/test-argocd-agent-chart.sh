#!/usr/bin/env bash
# The argocd-agent app: the reduced Argo CD of a remote cluster and the agent
# that calls the hub. What must hold:
#
# - it runs an application controller, a repo-server, Redis and the agent, and
#   nothing a person signs in to;
# - it matches the hub: the same Argo CD, the same agent, the same health rules
#   (the hub shows what this side computes);
# - what the hub can do here through the agent: read what the UI shows, never a
#   Secret, and restart a workload;
# - its certificate comes from the hub's Vault, and it can start with one placed
#   by hand before VSO runs;
# - a pod that waits for an absent hub is not restarted for it;
# - a missing setting stops the render, naming the setting.
#
#   test-argocd-agent-chart.sh
#
# Needs helm, yq (mikefarah v4) and jq. No render is printed.
set -uo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
CHART="$ROOT/argo-cd/apps/argocd-agent"
HUB="$ROOT/charts/ohmlab"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failures=0

if [ -f "$CHART/Chart.lock" ] && [ ! -d "$CHART/charts" ]; then
  helm dependency build "$CHART" >/dev/null || { echo "cannot build the dependencies of $CHART" >&2; exit 1; }
fi

cat >"$work/on.yaml" <<'EOF'
agent:
  cluster: edge
  principal: {host: agents.example.com}
hubVault:
  address: https://vault.example.com
EOF

ok() { echo "ok   $1"; }
fail() { echo "FAIL $1"; failures=$((failures + 1)); }
same() { if [ "$2" = "$3" ]; then ok "$1"; else fail "$1: '$2' and '$3'"; fi; }

# render <name> <helm args...>: the chart's objects as JSON lines in $work/<name>.
render() {
  local name="$1"; shift
  if helm template argocd-agent "$CHART" --namespace argocd-system "$@" 2>"$work/$name.err" \
    | yq -o=json -I=0 'select(. != null)' >"$work/$name"; then return; fi
  fail "$name renders ($(grep -m1 Error "$work/$name.err" | cut -c1-300))"
}

# expect <label> <name> <jq filter> <expected>: the filter over the objects,
# slurped, with `one(kind; name)` and `env` (the agent's settings) at hand.
expect() {
  local label="$1" got
  # shellcheck disable=SC2016
  got=$(jq -s -r '
    def one($kind; $name): .[] | select(.kind == $kind and .metadata.name == $name);
    def agent: one("Deployment"; "argocd-agent-agent").spec.template.spec;
    def env: agent.containers[0].env | map({(.name): (.value // .valueFrom)}) | add;
    def rules: [one("ClusterRole"; "argocd-agent-agent").rules[]];
    '"$3" "$work/$2" 2>&1)
  if [ "$got" = "$4" ]; then ok "$label"; else fail "$label: got '${got:0:300}', expected '$4'"; fi
}

# refuses <label> <expected words> <helm args...>
refuses() {
  local label="$1" words="$2"; shift 2
  if helm template argocd-agent "$CHART" --namespace argocd-system "$@" >/dev/null 2>"$work/err"; then
    fail "$label: it renders"
  elif grep -qF -- "$words" "$work/err"; then ok "$label"
  else fail "$label: $(grep -m1 Error "$work/err" | cut -c1-300)"; fi
}

render on -f "$work/on.yaml"
expect "it says whose agent it is" on 'one("Deployment"; "argocd-agent-agent").metadata.labels["argocd-agent.argoproj-labs.io/agent-name"]' edge
expect "what runs: a reduced Argo CD and the agent" on '[.[] | select(.kind | IN("Deployment", "StatefulSet", "DaemonSet", "Job", "CronJob")) | select(.spec.replicas != 0) | "\(.kind)/\(.metadata.name)"] | sort | join(" ")' \
  "Deployment/argocd-agent-agent Deployment/argocd-redis Deployment/argocd-repo-server Job/argocd-redis-secret-init StatefulSet/argocd-application-controller"
expect "the CRDs of Argo CD come with it" on '[.[] | select(.kind == "CustomResourceDefinition") | .spec.names.kind] | sort | join(" ")' "AppProject Application ApplicationSet"
expect "every container has requests and a memory limit" on '[.[] | select(.kind | IN("Deployment", "StatefulSet", "Job")) | .spec.template.spec | (.containers + (.initContainers // []))[] | select((.resources | .requests.cpu and .requests.memory and .limits.memory) | not) | .name] | join(",")' ""

agent_tag=$(yq '.agent.image | .repository + ":" + .tag' "$CHART/values.yaml" 2>/dev/null)
same "the agent and the hub's principal are one version" "$agent_tag" "$(yq '.agentPrincipal.image | .repository + ":" + .tag' "$HUB/values.yaml")"
version() { yq '.dependencies[] | select(.name == "argo-cd") | .version' "$1/Chart.yaml" 2>/dev/null; }
same "the same Argo CD as the hub" "$(version "$CHART")" "$(version "$HUB")"
same "the same Argo CD as the tenant one" "$(version "$CHART")" "$(version "$ROOT/argo-cd/apps/argo-cd")"
health() { yq '.argo-cd.configs.cm."resource.customizations"' "$1/values.yaml" 2>/dev/null | shasum | cut -c1-40; }
same "the same health rules as the hub" "$(health "$CHART")" "$(health "$HUB")"

expect "managed by the hub, known by its certificate" on 'env | "\(.ARGOCD_AGENT_MODE) \(.ARGOCD_AGENT_CREDS)"' "managed mtls:any"
expect "it calls the principal" on 'env | "\(.ARGOCD_AGENT_REMOTE_SERVER):\(.ARGOCD_AGENT_REMOTE_PORT)"' agents.example.com:443
expect "routing as on the hub" on 'env | "\(.ARGOCD_AGENT_DESTINATION_BASED_MAPPING) \(.ARGOCD_AGENT_LABEL_SELECTOR)"' "true argocd-agent=true"
expect "it stays in its namespace" on 'env | "\(.ARGOCD_AGENT_NAMESPACE.fieldRef.fieldPath) \(.ARGOCD_AGENT_ALLOWED_NAMESPACES) \(.ARGOCD_AGENT_CREATE_NAMESPACE)"' "metadata.namespace argocd-system null"
expect "it checks the principal against the agents' CA, from a file" on 'env.ARGOCD_AGENT_TLS_ROOT_CA_PATH as $ca
  | (agent.volumes[] | select(.secret.secretName == "argocd-agent-client-tls")) as $v | (agent.containers[0].volumeMounts[] | select(.name == $v.name)) as $m
  | "\($ca) \($ca == ($m.mountPath + "/" + $v.secret.items[0].path)) \($v.secret.items[0].key)"' "/app/config/tls/ca.crt true ca.crt"
expect "and never skips that check" on '[env | keys[] | select(test("INSECURE"))] | length' 0
expect "its certificate is read from the Secret, so that a new one needs no restart" on 'env | "\(.ARGOCD_AGENT_TLS_SECRET_NAME) \(.ARGOCD_AGENT_TLS_CLIENT_CERT_PATH)"' "argocd-agent-client-tls null"
expect "Redis, with its password" on 'env | "\(.REDIS_ADDR) \(.REDIS_PASSWORD.secretKeyRef.name) \(.REDIS_PASSWORD.secretKeyRef.key)"' "argocd-redis:6379 argocd-redis auth"
expect "one replica, never two at once" on 'one("Deployment"; "argocd-agent-agent").spec | "\(.replicas) \(.strategy.type)"' "1 Recreate"
expect "the pod is restricted" on 'agent | [.securityContext.runAsNonRoot, .securityContext.seccompProfile.type, (.containers[0].securityContext | .allowPrivilegeEscalation, .readOnlyRootFilesystem, .capabilities.drop[0])] | map(tostring) | join(" ")' "true RuntimeDefault false true ALL"
expect "ready when the hub answers" on 'agent.containers[0].readinessProbe.httpGet | "\(.path) \(.port)"' "/healthz healthz"
expect "alive whatever the hub does" on 'agent.containers[0].livenessProbe | "\(has("httpGet")) \(.tcpSocket.port)"' "false healthz"

expect "the hub reads no Secret here, and nothing is a wildcard of the core group" on '[rules[] | select(.apiGroups | index("")) | .resources[] | select(. == "secrets" or . == "*" or startswith("secrets/"))] | length' 0
expect "nor through a wildcard group" on '[rules[].apiGroups[] | select(. == "*")] | length' 0
expect "it sees what the UI shows" on '[rules[] | select(.apiGroups | index("")) | .resources[] | select(IN("pods", "pods/log", "events", "services"))] | length' 4
expect "it opens no terminal" on '[rules[].resources[] | select(test("exec|attach|portforward|proxy"))] | length' 0
expect "it changes nothing but a restart" on '[rules[] | .resources[] as $r | .verbs[] | select(IN("get", "list", "watch") | not) | "\($r):\(.)"] | unique | join(",")' daemonsets:patch,deployments:patch,statefulsets:patch
expect "restarts are of the apps group" on '[rules[] | select(.verbs | index("patch")) | .apiGroups[]] | join(",")' apps
expect "in its namespace it writes what the hub sends" on '[one("Role"; "argocd-agent-agent").rules[] | .resources[] as $r | .verbs[] | select(. == "create") | $r] | unique | join(",")' applications,appprojects,configmaps,secrets
render frozen -f "$work/on.yaml" --set agent.allowRestart=false
expect "without allowRestart it only reads" frozen '[rules[].verbs[]] | unique | join(",")' get,list,watch

pki='one("VaultPKISecret"; "argocd-agent-client-tls").spec'
expect "its certificate: role, name, lifetime" on "$pki"' | [.mount, .role, .commonName, .ttl, .expiryOffset, .vaultAuthRef] | join(" ")' "pki-agents edge edge 336h 168h argocd-agent-hub"
expect "it takes over the one placed by hand" on "$pki"'.destination | "\(.name) \(.type) \(.create) \(.overwrite)"' "argocd-agent-client-tls kubernetes.io/tls true true"
expect "no restart for a new one" on "$pki"' | has("rolloutRestartTargets")' false
expect "the login of this cluster in the hub's Vault, a token for Vault alone" on 'one("VaultAuth"; "argocd-agent-hub").spec | [.method, .mount, .vaultConnectionRef, .jwt.role, .jwt.serviceAccount, (.jwt.audiences | join("+"))] | join(" ")' \
  "jwt jwt-agent-edge argocd-agent-hub argocd-agent argocd-agent-vault vault"
expect "that service account exists and is not the agent's" on '[.[] | select(.kind == "ServiceAccount" and (.metadata.name | contains("agent"))) | .metadata.name] | sort | join(",")' argocd-agent-agent,argocd-agent-vault
expect "a connection of its own, checked" on 'one("VaultConnection"; "argocd-agent-hub").spec | "\(.address) \(.skipTLSVerify) \(.caCertSecretRef)"' "https://vault.example.com false null"
render ca -f "$work/on.yaml" --set hubVault.caCert=PEM --set hubVault.audience=other
expect "a private CA of the hub's Vault" ca '(one("VaultConnection"; "argocd-agent-hub").spec.caCertSecretRef) as $ref | one("Secret"; $ref).stringData["ca.crt"]' PEM
expect "another audience" ca 'one("VaultAuth"; "argocd-agent-hub").spec.jwt.audiences[0]' other

render first -f "$work/on.yaml" --set certificates.enabled=false --set hubVault.address=
expect "before VSO: nothing of VSO" first '[.[] | select(.apiVersion | startswith("secrets.hashicorp.com"))] | length' 0
expect "before VSO: the agent waits for the Secret placed by hand" first '[agent.volumes[] | select(.secret.secretName == "argocd-agent-client-tls") | .secret.optional // false] | tostring' "[false]"

expect "Redis lets the agent in" on '
  (one("NetworkPolicy"; "argocd-redis").spec.podSelector) as $redis | one("NetworkPolicy"; "argocd-agent-agent-redis").spec
  | "\(.podSelector == $redis) \(.ingress[0].from[0].podSelector.matchLabels["app.kubernetes.io/name"]) \(.ingress[0].ports[0].port)"' "true argocd-agent-agent redis"
expect "nobody calls the agent but Prometheus" on 'one("NetworkPolicy"; "argocd-agent-agent").spec.ingress | "\(length) \(.[0].from[0].namespaceSelector.matchLabels["kubernetes.io/metadata.name"]) \(.[0].ports | map(.port | tostring) | join(","))"' "1 prometheus-stack 8000"
render open -f "$work/on.yaml" --set argo-cd.global.networkPolicy.create=false
expect "a Redis without a policy gets none (one would cut everyone else off)" open '[.[] | select(.kind == "NetworkPolicy" and (.metadata.name | contains("redis")))] | length' 0

expect "without the Prometheus Operator, no monitor and no rule" on '[.[] | select(.apiVersion | startswith("monitoring.coreos.com"))] | length' 0
render watched -f "$work/on.yaml" --api-versions monitoring.coreos.com/v1
expect "Prometheus reads the agent's metrics" watched '
  one("ServiceMonitor"; "argocd-agent-agent").spec as $m
  | [.[] | select(.kind == "Service") | select(.metadata.labels as $l | $m.selector.matchLabels | to_entries | all(.[]; $l[.key] == .value))
     | select(any(.spec.ports[]; .name == $m.endpoints[0].port)) | .metadata.name] | join(",")' argocd-agent-agent-metrics
render byhand -f "$work/on.yaml" --api-versions monitoring.coreos.com/v1 --set certificates.enabled=false
expect "no alert on a certificate placed by hand, which VSO knows nothing of" byhand '[one("PrometheusRule"; "argocd-agent-agent").spec.groups[0].rules[].alert] | join(",")' ArgocdAgentHubUnreachable

refuses "no cluster" "agent.cluster" -f "$work/on.yaml" --set agent.cluster=
refuses "no principal" "agent.principal.host" -f "$work/on.yaml" --set agent.principal.host=
refuses "no Vault to ask" "hubVault.address" -f "$work/on.yaml" --set hubVault.address=

echo
if [ "$failures" -gt 0 ]; then echo "$failures failed"; exit 1; fi
echo "all passed"
