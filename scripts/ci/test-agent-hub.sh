#!/usr/bin/env bash
# The bootstrap chart's optional argocd-agent principal, the hub's side of the
# remote clusters that call in. What must hold:
#
# - off: nothing of it renders;
# - an agent gets in with a client certificate of the agents' CA only, as the
#   cluster its certificate names, and no setting lets the principal make up a
#   key or a certificate of its own;
# - its rights: it reads what it relays, writes Applications in its own
#   namespace, and never writes a Secret nor anything elsewhere;
# - its certificates come from Vault and restart it when they change;
# - argocd-server reaches Redis through it, also while it cannot run yet
#   (a bootstrap, before VSO);
# - a setting it needs and does not find stops the render, naming the setting.
#
#   test-agent-hub.sh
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

cat >"$work/on.yaml" <<'EOF'
global:
  ohmlab:
    vault: {mount: ohmlab, pathPrefix: platforms/hub/core}
agentPrincipal:
  enabled: true
  host: agents.example.com
vso:
  enabled: true
argo-cd:
  server:
    extraArgs:
    - --redis=argocd-agent-redis-proxy:6379
EOF

ok() { echo "ok   $1"; }
fail() { echo "FAIL $1"; failures=$((failures + 1)); }

# render <name> <helm args...>: the chart's objects as JSON lines in $work/<name>.
render() {
  local name="$1"; shift
  if helm template ohmlab "$CHART" --namespace argocd-system "$@" 2>"$work/$name.err" \
    | yq -o=json -I=0 'select(. != null)' >"$work/$name"; then return; fi
  fail "$name renders ($(grep -m1 Error "$work/$name.err" | cut -c1-300))"
}

# expect <label> <name> <jq filter> <expected>: the filter over the objects,
# slurped, with `one(kind; name)` and `env` (the principal's settings) at hand.
expect() {
  local label="$1" got
  got=$(jq -s -r '
    def one($kind; $name): .[] | select(.kind == $kind and .metadata.name == $name);
    def principal: one("Deployment"; "argocd-agent-principal").spec.template.spec;
    def env: principal.containers[0].env | map({(.name): (.value // .valueFrom)}) | add;
    '"$3" "$work/$2" 2>&1)
  if [ "$got" = "$4" ]; then ok "$label"; else fail "$label: got '${got:0:300}', expected '$4'"; fi
}

# refuses <label> <expected words> <helm args...>
refuses() {
  local label="$1" words="$2"; shift 2
  if helm template ohmlab "$CHART" --namespace argocd-system "$@" >/dev/null 2>"$work/err"; then
    fail "$label: it renders"
  elif grep -qF -- "$words" "$work/err"; then ok "$label"
  else fail "$label: $(grep -m1 Error "$work/err" | cut -c1-300)"; fi
}

render off
expect "off: no object of it renders" off '[.[] | select(.metadata.name | contains("agent"))] | length' 0
render off-vso --set vso.enabled=true --set global.ohmlab.vault.mount=ohmlab --set global.ohmlab.vault.pathPrefix=x
expect "off with VSO: no object of it renders" off-vso '[.[] | select(.metadata.name | contains("agent"))] | length' 0

render on -f "$work/on.yaml"
expect "one replica, never two at once" on 'one("Deployment"; "argocd-agent-principal").spec | "\(.replicas) \(.strategy.type)"' "1 Recreate"
expect "the pod is restricted" on 'principal | [.securityContext.runAsNonRoot, .securityContext.seccompProfile.type, (.containers[0].securityContext | .allowPrivilegeEscalation, .readOnlyRootFilesystem, .capabilities.drop[0])] | map(tostring) | join(" ")' "true RuntimeDefault false true ALL"
expect "requests and limits are set" on 'principal.containers[0].resources | [.requests.cpu, .requests.memory, .limits.memory] | all' true
expect "both probes ask the health port" on 'principal.containers[0] | [.livenessProbe, .readinessProbe] | map(.httpGet | "\(.path) \(.port)") | unique | join(",")' "/healthz healthz"
expect "the health port is the one it listens on" on '(env.ARGOCD_PRINCIPAL_HEALTH_CHECK_PORT) as $p | principal.containers[0].ports[] | select(.name == "healthz") | (.containerPort | tostring) == $p' true
expect "the image has a tag" on 'principal.containers[0].image | test("^quay.io/argoprojlabs/argocd-agent:v[0-9]+[.][0-9]+[.][0-9]+$")' true

expect "a client certificate is required, and names the agent" on 'env | [.ARGOCD_PRINCIPAL_TLS_CLIENT_CERT_REQUIRE, .ARGOCD_PRINCIPAL_TLS_CLIENT_CERT_MATCH_SUBJECT, .ARGOCD_PRINCIPAL_AUTH] | join(" ")' 'true true mtls:subject:CN=([^,]+)'
expect "an Application goes to the agent of its destination" on 'env.ARGOCD_PRINCIPAL_DESTINATION_BASED_MAPPING' true
expect "it relays labelled objects only" on 'env.ARGOCD_PRINCIPAL_LABEL_SELECTOR' argocd-agent=true
expect "it stays in its namespace" on 'env | "\(.ARGOCD_PRINCIPAL_NAMESPACE.fieldRef.fieldPath) \(.ARGOCD_PRINCIPAL_ALLOWED_NAMESPACES)"' "metadata.namespace argocd-system"
expect "it never makes up a key or a certificate" on '[env | to_entries[] | select(.key | test("GENERATE|INSECURE|NAMESPACE_CREATE|SELF_"))] | length' 0
expect "its certificates and key are files" on '
  (principal.containers[0].volumeMounts | map(.mountPath)) as $mounts
  | [env | .ARGOCD_PRINCIPAL_TLS_SERVER_CERT_PATH, .ARGOCD_PRINCIPAL_TLS_SERVER_KEY_PATH, .ARGOCD_PRINCIPAL_TLS_SERVER_ROOT_CA_PATH,
     .ARGOCD_PRINCIPAL_RESOURCE_PROXY_TLS_CERT_PATH, .ARGOCD_PRINCIPAL_RESOURCE_PROXY_TLS_KEY_PATH, .ARGOCD_PRINCIPAL_RESOURCE_PROXY_TLS_CA_PATH, .ARGOCD_PRINCIPAL_JWT_KEY_PATH]
  | map(. as $f | ($f // "") != "" and any($mounts[]; . as $m | $f | startswith($m + "/"))) | all' true
expect "the volumes are the Secrets Vault fills" on 'principal.volumes | map(.secret.secretName // empty) | sort | join(",")' argocd-agent-jwt,argocd-agent-principal-tls
expect "the Redis password comes from Argo CD's Secret" on 'env.REDIS_PASSWORD.secretKeyRef | "\(.name) \(.key)"' "argocd-redis auth"
expect "Redis: the HAProxy of redis-ha" on 'env.ARGOCD_PRINCIPAL_REDIS_SERVER_ADDRESS' argocd-redis-ha-haproxy:6379

expect "cluster-wide it only reads" on '[one("ClusterRole"; "argocd-agent-principal").rules[].verbs[]] | unique | join(",")' get,list,watch
expect "cluster-wide it reads no Secret" on '[one("ClusterRole"; "argocd-agent-principal").rules[].resources[]] | unique | join(",")' applications,applicationsets,namespaces
expect "it writes Applications, and creates its identity ConfigMap" on '
  [one("Role"; "argocd-agent-principal").rules[] | .resources[] as $r | .verbs[] | select(IN("get", "list", "watch") | not) | "\($r):\(.)"] | unique | join(",")' \
  applications:delete,applications:patch,applications:update,configmaps:create
expect "both bindings are to its own service account" on '[.[] | select((.kind == "RoleBinding" or .kind == "ClusterRoleBinding") and .metadata.name == "argocd-agent-principal") | .subjects[] | "\(.name) \(.namespace)"] | unique | join(",")' "argocd-agent-principal argocd-system"
expect "the pod runs as it" on 'principal.serviceAccountName' argocd-agent-principal

expect "its certificate: role, names, lifetime" on 'one("VaultPKISecret"; "argocd-agent-principal-tls").spec | [.mount, .role, .commonName, (.altNames | join("+")), .ttl, .expiryOffset, .destination.type, .destination.name] | join(" ")' \
  "pki-agents principal agents.example.com argocd-agent-resource-proxy 2160h 720h kubernetes.io/tls argocd-agent-principal-tls"
expect "its signing key: role, format, lifetime" on 'one("VaultPKISecret"; "argocd-agent-jwt").spec | [.mount, .role, .privateKeyFormat, .ttl, .expiryOffset, .destination.name] | join(" ")' \
  "pki-agents jwt pkcs8 8760h 720h argocd-agent-jwt"
expect "the signing key's Secret holds the key alone" on 'one("VaultPKISecret"; "argocd-agent-jwt").spec.destination.transformation | "\(.excludeRaw) \(.excludes | join(",")) \(.templates | keys | join(","))"' "true .* jwt.key"
expect "a new certificate or key restarts it" on '[.[] | select(.kind == "VaultPKISecret" and (.metadata.name | IN("argocd-agent-principal-tls", "argocd-agent-jwt"))) | .spec.rolloutRestartTargets[] | "\(.kind)/\(.name)"] | join(",")' \
  Deployment/argocd-agent-principal,Deployment/argocd-agent-principal
expect "Vault login: its own role and service account, a token for Vault alone" on '
  one("VaultAuth"; "argocd-agent-principal").spec | [.method, .mount, .kubernetes.role, .kubernetes.serviceAccount, (.kubernetes.audiences | join("+"))] | join(" ")' \
  "kubernetes kubernetes argocd-agent-principal argocd-agent-vault vault"
expect "that service account exists and is not the principal's" on '[.[] | select(.kind == "ServiceAccount" and (.metadata.name | contains("agent"))) | .metadata.name] | sort | join(",")' argocd-agent-principal,argocd-agent-vault
expect "the certificates log in that way" on '[.[] | select(.kind == "VaultPKISecret") | .spec.vaultAuthRef] | unique | join(",")' argocd-agent-principal

expect "the services and their ports" on '[.[] | select(.kind == "Service" and (.metadata.name | contains("agent"))) | "\(.metadata.name):\(.spec.ports[0].port)>\(.spec.ports[0].targetPort)"] | sort | join(" ")' \
  "argocd-agent-principal-metrics:8000>metrics argocd-agent-principal:443>principal argocd-agent-redis-proxy:6379>redis-proxy argocd-agent-resource-proxy:9090>resource-proxy"
expect "every service selects the pod" on '
  (one("Deployment"; "argocd-agent-principal").spec.template.metadata.labels) as $labels
  | [.[] | select(.kind == "Service" and (.metadata.name | contains("agent"))) | .spec.selector | to_entries | (length > 0 and all(.[]; $labels[.key] == .value))] | all' true
expect "the target ports exist" on '
  ([principal.containers[0].ports[].name]) as $ports
  | [.[] | select(.kind == "Service" and (.metadata.name | contains("agent"))) | .spec.ports[0].targetPort | IN($ports[])] | all' true

from='[one("NetworkPolicy"; "argocd-agent-principal").spec.ingress[] | select(any(.ports[]; .port == $port))]'
expect "agents may come from anywhere" on "8443 as \$port | $from | \"\\(length) \\(.[0] | has(\"from\"))\"" "1 false"
for port in 6379 9090; do
  expect "$port: from argocd-server only" on "$port as \$port | $from | map(.from[] | tojson) | join(\",\")" '{"podSelector":{"matchLabels":{"app.kubernetes.io/name":"argocd-server"}}}'
done
expect "metrics: from Prometheus's namespace only" on "8000 as \$port | $from | map(.from[] | tojson) | join(\",\")" '{"namespaceSelector":{"matchLabels":{"kubernetes.io/metadata.name":"prometheus-stack"}}}'
expect "redis-ha has no policy, and gets none (one would cut everyone else off)" on '[.[] | select(.kind == "NetworkPolicy" and (.metadata.name | contains("redis")))] | length' 0
render single -f "$work/on.yaml" --set argo-cd.redis-ha.enabled=false
expect "Redis: the single one without redis-ha" single 'env.ARGOCD_PRINCIPAL_REDIS_SERVER_ADDRESS' argocd-redis:6379
expect "its policy lets the principal in too" single '
  (one("NetworkPolicy"; "argocd-redis").spec.podSelector) as $redis | one("NetworkPolicy"; "argocd-agent-principal-redis").spec
  | "\(.podSelector == $redis) \(.ingress[0].from[0].podSelector.matchLabels["app.kubernetes.io/name"]) \(.ingress[0].ports[0].port)"' "true argocd-agent-principal redis"
render open -f "$work/on.yaml" --set argo-cd.redis-ha.enabled=false --set argo-cd.global.networkPolicy.create=false
expect "a single Redis without a policy gets none either" open '[.[] | select(.kind == "NetworkPolicy" and (.metadata.name | contains("redis")))] | length' 0

expect "no route unless asked for" on '[.[] | select(.kind == "TLSRoute")] | length' 0
render routed -f "$work/on.yaml" --set agentPrincipal.gateway.enabled=true --set gateway.gatewayName=edge
expect "the route passes TLS through to the principal" routed 'one("TLSRoute"; "argocd-agent-principal").spec | [(.parentRefs[0] | .name, .namespace, .sectionName), .hostnames[0], (.rules[0].backendRefs[0] | .name, (.port | tostring))] | join(" ")' \
  "edge kube-system agents-passthrough agents.example.com argocd-agent-principal 443"
render balanced -f "$work/on.yaml" --set agentPrincipal.service.type=LoadBalancer --set 'agentPrincipal.service.annotations.example\.com/pool=public'
expect "or a load balancer of its own" balanced 'one("Service"; "argocd-agent-principal") | "\(.spec.type) \(.metadata.annotations["example.com/pool"])"' "LoadBalancer public"

render bootstrap -f "$work/on.yaml" --set vso.enabled=false
expect "before VSO: nothing of the agents, not even a Service: argocd-server would keep the connections it opens to it" bootstrap '[.[] | select(.metadata.name | contains("agent"))] | length' 0

refuses "no host" "agentPrincipal.host" -f "$work/on.yaml" --set agentPrincipal.host=
refuses "argocd-server not on the principal's Redis" "--redis=argocd-agent-redis-proxy:6379" -f "$work/on.yaml" --set-json 'argo-cd.server.extraArgs=[]'
refuses "that is checked before VSO too" "--redis=argocd-agent-redis-proxy:6379" -f "$work/on.yaml" --set vso.enabled=false --set-json 'argo-cd.server.extraArgs=["--other"]'
refuses "Redis over TLS" "argo-cd.redis.tls.enabled" -f "$work/on.yaml" --set argo-cd.redis.tls.enabled=true
refuses "a Redis of the adopter's own, whose password it does not know" "argo-cd.externalRedis" -f "$work/on.yaml" --set argo-cd.redis-ha.enabled=false --set argo-cd.redis.enabled=false --set argo-cd.externalRedis.host=redis.example.com
refuses "redis-ha without the proxy that gives it one address" "argo-cd.redis-ha.haproxy.enabled" -f "$work/on.yaml" --set argo-cd.redis-ha.haproxy.enabled=false
refuses "the flag left behind once the part is off" "remove \`--redis=argocd-agent-redis-proxy:6379\` from argo-cd.server.extraArgs" -f "$work/on.yaml" --set agentPrincipal.enabled=false

echo
if [ "$failures" -gt 0 ]; then echo "$failures failed"; exit 1; fi
echo "all passed"
