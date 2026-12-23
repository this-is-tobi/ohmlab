#!/usr/bin/env bash
# End to end test of a remote cluster that goes through argocd-agent, on two
# kind clusters, with this checkout's charts and its CLI:
#
# - the hub: Argo CD and the principal (charts/ohmlab, installed as `ohmlab
#   bootstrap` does, first without VSO and then with it), VSO, and a Vault dev
#   server configured by bank-vaults from what the vault-operator chart renders;
# - the remote: empty until `ohmlab cluster add`, which installs the argocd-agent
#   app with a first certificate. Everything else comes from the hub, VSO included.
#
# Two git repositories, served next to the clusters: the product (public) and
# the instances (private), whose password reaches the remote from the hub's
# Vault. The instances: `prod` runs on the remote; `prod-eu` names a cluster
# whose agent never comes, and nothing of it may reach `prod`.
#
#   e2e-argocd-agent.sh
#
# Environment:
#   KEEP   set to keep the clusters afterwards (their kubeconfig is printed)
# Needs go, kind, docker, kubectl, helm 4, git, yq, jq, curl and openssl.
set -uo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
HUB=ohmlab-e2e-hub
REMOTE=ohmlab-e2e-remote
GIT=ohmlab-e2e-git
NS=argocd-system
NS_VAULT=vault-operator-system
# What a pod of the other cluster calls: kind's nodes share a Docker network.
HUB_HOST="$HUB-control-plane"
AGENTS_PORT=30443
VAULT_PORT=30820
VAULT_IMAGE="mirror.gcr.io/hashicorp/vault:$(yq '.vault.image.tag' "$ROOT/argo-cd/apps/vault-operator/values.yaml")"
BANK_VAULTS_IMAGE=$(yq '.vault.bankVaultsImage' "$ROOT/argo-cd/apps/vault-operator/values.yaml")
BUSYBOX_IMAGE=mirror.gcr.io/library/busybox:1.37.0
work=$(mktemp -d)
failures=0
pf=""
export KUBECONFIG="$work/kubeconfig"

cleanup() {
  [ -n "$pf" ] && kill "$pf" 2>/dev/null
  if [ -n "${KEEP:-}" ]; then
    echo "kept: kind clusters $HUB and $REMOTE, container $GIT, KUBECONFIG=$KUBECONFIG"
    return
  fi
  kind delete cluster --name "$HUB" >/dev/null 2>&1
  kind delete cluster --name "$REMOTE" >/dev/null 2>&1
  docker rm -fv "$GIT" >/dev/null 2>&1
  rm -rf "$work"
}
for c in "$HUB" "$REMOTE"; do
  if grep -qx "$c" <<<"$(kind get clusters 2>/dev/null)"; then
    echo "kind cluster $c exists: delete it first (kind delete cluster --name $c)" >&2
    exit 1
  fi
done
trap cleanup EXIT

h() { kubectl --context "kind-$HUB" "$@"; }
r() { kubectl --context "kind-$REMOTE" "$@"; }
vexec() { h -n "$NS_VAULT" exec -i deploy/vault -- env VAULT_ADDR=http://127.0.0.1:8200 VAULT_TOKEN=root vault "$@"; }
step() { printf '\n== %s (%ss)\n' "$*" "$SECONDS"; }
pass() { echo "ok   $1"; }
fail() { echo "FAIL $1"; failures=$((failures + 1)); }
# die <what>: a failure nothing after it can pass.
die() { fail "$1"; dump; exit 1; }
same() { if [ "$2" = "$3" ]; then pass "$1"; else fail "$1: '$2', expected '$3'"; fi; }
dump() {
  h -n "$NS" get applications,pods -o wide 2>&1 | cut -c1-200
  h -n "$NS" get applications -o json 2>/dev/null | jq -r '.items[] | .metadata.name as $n | .status.conditions[]? | "\($n): \(.type): \(.message[0:300])"'
  h -n "$NS" get vaultpkisecrets,vaultstaticsecrets 2>&1 | head -20
  h -n "$NS" logs deploy/argocd-agent-principal --tail=15 2>&1 | cut -c1-300
  r get pods -A 2>&1 | cut -c1-160
  r -n "$NS" get applications,appprojects 2>&1
  r -n "$NS" logs deploy/argocd-agent-agent --tail=15 2>&1 | cut -c1-300
}
# why: helm's own reason, from its last error output.
why() { grep -vE '^$|--debug' "$work/err" | tail -2 | cut -c1-400; }
# within <seconds> <condition...>: whether it becomes true in that time.
within() {
  local deadline=$((SECONDS + $1)); shift
  until "$@" >/dev/null 2>&1; do
    [ "$SECONDS" -lt "$deadline" ] || return 1
    sleep 1
  done
}
# expect <label> <seconds> <condition...>
expect() {
  local label="$1"; shift
  if within "$@"; then pass "$label"; else fail "$label"; fi
}

# hub_cli <command...>: the CLI, on the hub. It writes in no folder of the user.
hub_cli() { HOME="$work/home" XDG_CONFIG_HOME="$work/home" "$work/ohmlab" "$@" --kubeconfig "$KUBECONFIG" --context "kind-$HUB" </dev/null >"$work/said" 2>&1; }
# cluster_add <name>: with this checkout's charts and the test's instances.
# An app that arrives before its project waits up to three minutes, and VSO and
# the agent's own app can do so in turn.
cluster_add() { hub_cli cluster add "$1" --cluster-context "kind-$REMOTE" --instances "$INSTANCES_DIR" --instance hub --product "$ROOT" --timeout 10m --yes; }
# said: the last things the CLI said.
said() { tail -4 "$work/said" | cut -c1-600; }

# The product as an adopter's Argo CD reads it, with the charts' dependencies,
# and an app small enough to look at.
product() {
  local app
  mkdir -p "$work/product/argo-cd/apps/probe/templates"
  for app in instance-manager vault-operator argocd-agent; do cp -R "$ROOT/argo-cd/apps/$app" "$work/product/argo-cd/apps/"; done
  printf 'apiVersion: v2\nname: probe\nversion: 0.1.0\n' >"$work/product/argo-cd/apps/probe/Chart.yaml"
  cat >"$work/product/argo-cd/apps/probe/templates/probe.yaml" <<YAML
apiVersion: v1
kind: ConfigMap
metadata: {name: probe}
data: {greeting: {{ required "greeting is required" .Values.greeting | quote }}}
---
apiVersion: v1
kind: Secret
metadata: {name: probe}
stringData: {word: hidden}
---
apiVersion: apps/v1
kind: Deployment
metadata: {name: probe}
spec:
  selector: {matchLabels: {app: probe}}
  template:
    metadata: {labels: {app: probe}}
    spec:
      terminationGracePeriodSeconds: 0
      containers:
      - {name: probe, image: $BUSYBOX_IMAGE, command: [sleep, infinity]}
YAML
}

# instance <name> <instance.yaml extra> <core apps> <tenant apps>
instance() {
  local d="$work/instances/argo-cd/instances/$1"
  mkdir -p "$d/values/core" "$d/values/tenant"
  cat >"$d/instance.yaml" <<YAML
instance: {name: $1, env: e2e}
repoURL: http://$GIT/cgi-bin/git/instances.git
catalogs:
  product: {repoURL: http://$GIT/cgi-bin/git/product.git, version: main}
defaultCatalog: product
$2
YAML
  printf 'apps:\n%s\n' "$3" >"$d/core.yaml"
  printf 'apps:\n%s\n' "$4" >"$d/tenant.yaml"
}

# repository_secret <project>: how Argo CD gets the private repository's
# password from the hub's Vault: for the hub itself without a project, for a
# remote with the project of its Applications and the label the principal relays.
repository_secret() {
  local label=""
  [ -z "$1" ] || label=', argocd-agent: "true"'
  cat <<YAML
    instances${1:+-$1}:
      vaultAuthRef: ohmlab-vso-default
      hmacSecretData: true
      destination:
        name: repo-instances${1:+-$1}
        labels: {argocd.argoproj.io/secret-type: repository$label}
        transformation:
          excludeRaw: true
          excludes: [".*"]
          templates:
            type: {text: git}
            url: {text: "http://$GIT/cgi-bin/git/instances.git"}
            username: {text: '{{ get .Secrets "username" }}'}
            password: {text: '{{ get .Secrets "password" }}'}
YAML
  [ -z "$1" ] || echo "            project: {text: $1}"
}

instances() {
  local d="$work/instances/argo-cd/instances"
  instance hub "" " []" " []"
  cat >"$d/hub/values/core/ohmlab.yaml" <<YAML
rootManager:
  repoURL:
    sources: http://$GIT/cgi-bin/git/product.git
    values: http://$GIT/cgi-bin/git/instances.git
agentPrincipal:
  enabled: true
  host: $HUB_HOST
clusters:
  prod: {agent: true}
  prod-eu: {agent: true}
projects:
  prod-core: {enabled: true, inherit: core, name: prod-core, destinations: [{name: prod, namespace: "*"}]}
  prod-tenant: {enabled: true, inherit: tenant, name: prod-tenant, destinations: [{name: prod, namespace: "prod-*"}]}
  prod-eu: {enabled: true, inherit: core, name: prod-eu, destinations: [{name: prod-eu, namespace: "*"}]}
vso:
  extraObjects: [{apiVersion: v1, kind: ServiceAccount, metadata: {name: vso}}]
  vaultAuth: {default: {login: {role: argo-cd-core}}}
  vaultStaticSecrets:
$(repository_secret "")
$(repository_secret prod-core)
$(repository_secret prod-tenant)
argo-cd:
  redis-ha: {enabled: false}
  dex: {enabled: false}
  controller: {replicas: 1}
  server:
    replicas: 1
    extraArgs: [--redis=argocd-agent-redis-proxy:6379]
  repoServer: {replicas: 1}
  applicationSet: {replicas: 1}
YAML
  cat >"$d/hub/values/core/vault-operator.yaml" <<YAML
vault:
  externalConfig:
    agentPrincipal: {host: $HUB_HOST}
    spokeClusters:
    - name: prod
      agent: true
      publicKeys:
      - |
$(docker exec "$REMOTE-control-plane" cat /etc/kubernetes/pki/sa.pub | sed 's/^/        /')
    - name: prod-eu
      agent: true
      publicKeys:
      - |
$(openssl genrsa 2048 2>/dev/null | openssl rsa -pubout 2>/dev/null | sed 's/^/        /')
YAML

  instance prod "destination: {name: prod}
vault: {hub: hub}
namespacePrefix: prod-
projects: {core: prod-core, tenant: prod-tenant}" \
    "- {app: argocd-agent, enabled: \"true\", namespace: $NS, syncWave: 11}
- {app: vault-operator, enabled: \"true\", namespace: $NS_VAULT, syncWave: 10}" \
    '- {app: probe, enabled: "true"}
- {app: stray, chart: probe, enabled: "true", namespace: elsewhere}'
  cat >"$d/prod/values/core/argocd-agent.yaml" <<YAML
agent:
  cluster: prod
  principal: {host: $HUB_HOST, port: $AGENTS_PORT}
hubVault:
  address: http://$HUB_HOST:$VAULT_PORT
YAML
  vso_only "http://$HUB_HOST:$VAULT_PORT" >"$d/prod/values/core/vault-operator.yaml"
  echo 'greeting: from the private repository' | tee "$d/prod/values/tenant/probe.yaml" >"$d/prod/values/tenant/stray.yaml"

  instance prod-eu "destination: {name: prod-eu}
vault: {hub: hub}
projects: {core: prod-eu, tenant: prod-eu}" " []" '- {app: probe, enabled: "true"}'
  echo 'greeting: for another cluster' >"$d/prod-eu/values/tenant/probe.yaml"
}
# vso_only <Vault address>: the vault-operator chart's values for VSO alone.
vso_only() {
  cat <<YAML
vault-operator: {enabled: false}
vault: {enabled: false}
vaultOidcCredentials: {enabled: false}
vso:
  defaultVaultConnection: {address: "$1", caCertSecret: ""}
YAML
}

# repository <folder>: its content as a bare repository to serve.
repository() {
  git -C "$work/$1" init -q -b main
  git -C "$work/$1" add -A -f
  git -C "$work/$1" -c user.name=e2e -c user.email=e2e@example.com commit -q -m e2e
  git clone -q --bare "$work/$1" "$work/served/$1.git"
}

step "clusters"
GIT_PASSWORD=$(openssl rand -hex 16)
for app in vault-operator argocd-agent; do
  [ -d "$ROOT/argo-cd/apps/$app/charts" ] || helm dependency build "$ROOT/argo-cd/apps/$app" >/dev/null || die "the dependencies of $app"
done
[ -d "$ROOT/charts/ohmlab/charts" ] || helm dependency build "$ROOT/charts/ohmlab" >/dev/null || die "the dependencies of ohmlab"
(cd "$ROOT/cli" && go build -o "$work/ohmlab" .) || die "the CLI builds"
# One kubeconfig each while they are created side by side: kind locks the file.
pids=()
for c in "$HUB" "$REMOTE"; do
  kind create cluster --name "$c" --kubeconfig "$work/$c.kubeconfig" --wait 120s >"$work/$c.log" 2>&1 &
  pids+=($!)
done
docker build -q -t "$GIT" - >/dev/null 2>"$work/git.log" <<'DOCKERFILE' || die "the git server's image: $(tail -1 "$work/git.log")"
FROM mirror.gcr.io/library/alpine:3.22
RUN apk add --no-cache git-daemon busybox-extras && git config --system --add safe.directory '*' && mkdir -p /www/cgi-bin
RUN printf '#!/bin/sh\nexport GIT_PROJECT_ROOT=/served GIT_HTTP_EXPORT_ALL=1 GIT_PROTOCOL="$HTTP_GIT_PROTOCOL"\nexec /usr/libexec/git-core/git-http-backend\n' >/www/cgi-bin/git && chmod +x /www/cgi-bin/git
CMD ["busybox-extras", "httpd", "-f", "-p", "80", "-h", "/www", "-c", "/served/httpd.conf"]
DOCKERFILE
for i in 0 1; do wait "${pids[$i]}" || die "a kind cluster: $(tail -3 "$work"/ohmlab-e2e-*.log)"; done
KUBECONFIG="$work/$HUB.kubeconfig:$work/$REMOTE.kubeconfig" kubectl config view --flatten --raw >"$KUBECONFIG"
chmod 600 "$KUBECONFIG"
# Nothing here falls back to a current context.
kubectl config unset current-context >/dev/null

product
instances
mkdir -p "$work/served"
printf '/cgi-bin/git/instances.git:argocd:%s\n' "$GIT_PASSWORD" >"$work/served/httpd.conf"
repository product
repository instances
docker rm -fv "$GIT" >/dev/null 2>&1
docker run -d --name "$GIT" --network kind -v "$work/served:/served:ro" "$GIT" >/dev/null || die "the git server"
h create namespace "$NS" >/dev/null
h create namespace "$NS_VAULT" >/dev/null
pass "two clusters and a git server"

step "the hub's Vault, configured from the vault-operator chart"
h apply -f - >/dev/null <<YAML
apiVersion: v1
kind: ServiceAccount
metadata: {name: vault, namespace: $NS_VAULT}
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata: {name: e2e-vault-auth-delegator}
roleRef: {apiGroup: rbac.authorization.k8s.io, kind: ClusterRole, name: system:auth-delegator}
subjects: [{kind: ServiceAccount, name: vault, namespace: $NS_VAULT}]
---
apiVersion: apps/v1
kind: Deployment
metadata: {name: vault, namespace: $NS_VAULT}
spec:
  selector: {matchLabels: {app: vault}}
  template:
    metadata: {labels: {app: vault, app.kubernetes.io/name: vault}}
    spec:
      serviceAccountName: vault
      containers:
      - name: vault
        image: $VAULT_IMAGE
        args: [server, -dev, -dev-root-token-id=root, "-dev-listen-address=0.0.0.0:8200"]
        readinessProbe: {httpGet: {path: /v1/sys/health, port: 8200}}
---
apiVersion: v1
kind: Service
metadata: {name: vault, namespace: $NS_VAULT}
spec:
  type: NodePort
  selector: {app: vault}
  ports: [{port: 8200, nodePort: $VAULT_PORT}]
---
# Where bank-vaults keeps the root token, which the CLI reads.
apiVersion: v1
kind: Secret
metadata: {name: vault-unseal-keys, namespace: $NS_VAULT}
stringData: {vault-root: root, vault-unseal-0: a-dev-server-has-none}
YAML
# The instance's manager gives every app its parameters, as on a real hub.
INSTANCES_DIR="$work/instances/argo-cd/instances"
# shellcheck source=scripts/lib/instances.sh
source "$ROOT/scripts/lib/instances.sh"
args=()
app_args "$INSTANCES_DIR/hub/values/core/vault-operator.yaml" || die "the hub's instance-manager"
helm template vault-operator "$ROOT/argo-cd/apps/vault-operator" --namespace "$NS_VAULT" "${args[@]}" 2>"$work/err" \
  | yq 'select(.kind == "Vault") | .spec.externalConfig' >"$work/vault-config.yaml"
[ -s "$work/vault-config.yaml" ] || die "the Vault configuration renders: $(why)"
vso_only "http://vault.$NS_VAULT.svc:8200" >"$work/hub-vso.yaml"
helm --kube-context "kind-$HUB" upgrade --install vault-operator "$ROOT/argo-cd/apps/vault-operator" -n "$NS_VAULT" -f "$work/hub-vso.yaml" --wait --timeout 4m >/dev/null 2>"$work/err" &
vso=$!
h -n "$NS_VAULT" rollout status deploy/vault --timeout=180s >/dev/null || die "Vault starts"
h -n "$NS_VAULT" create configmap vault-config --from-file=vault-config.yaml="$work/vault-config.yaml" >/dev/null
# In the cluster, as Vault's service account: the Kubernetes auth takes its
# settings from the pod that configures it.
h apply -f - >/dev/null <<YAML
apiVersion: batch/v1
kind: Job
metadata: {name: vault-configure, namespace: $NS_VAULT}
spec:
  backoffLimit: 3
  template:
    spec:
      restartPolicy: Never
      serviceAccountName: vault
      volumes: [{name: config, configMap: {name: vault-config}}, {name: keys, emptyDir: {}}]
      initContainers:
      - {name: root, image: $BUSYBOX_IMAGE, command: [sh, -c, "printf root >/keys/vault-root"], volumeMounts: [{name: keys, mountPath: /keys}]}
      containers:
      - name: configure
        image: $BANK_VAULTS_IMAGE
        command: [bank-vaults, configure, --once, --fatal, --mode=file, --file-path=/keys, --vault-config-file=/config/vault-config.yaml]
        env: [{name: VAULT_ADDR, value: "http://vault:8200"}]
        volumeMounts: [{name: config, mountPath: /config}, {name: keys, mountPath: /keys}]
YAML
expect "bank-vaults applies it" 120 h -n "$NS_VAULT" wait --for=condition=Complete job/vault-configure --timeout=1s
# The private repository's password, where the hub's own secrets are.
printf '{"username":"argocd","password":"%s"}' "$GIT_PASSWORD" \
  | vexec kv put -mount=ohmlab platforms/e2e/core/argo-cd - >/dev/null || fail "the password goes to Vault"
wait "$vso" || die "VSO installs on the hub: $(why)"
pass "VSO runs on the hub"

step "the hub's Argo CD and its principal"
args=()
app_args "$INSTANCES_DIR/hub/values/core/ohmlab.yaml" || die "the hub's instance-manager"
hub_chart() { helm --kube-context "kind-$HUB" upgrade --install ohmlab "$ROOT/charts/ohmlab" -n "$NS" "${args[@]}" "$@" --wait --timeout 5m >/dev/null 2>"$work/err"; }
server_pod() { h -n "$NS" get pods -l app.kubernetes.io/name=argocd-server -o jsonpath='{.items[*].metadata.name}'; }
# As `ohmlab bootstrap` installs it: Argo CD alone for its CRDs, then the chart
# without VSO, which comes later on a new hub.
alone=(--set vso.enabled=false --set rootManager.enabled=false)
for p in core tenant prod-core prod-tenant prod-eu; do alone+=(--set "projects.$p.enabled=false"); done
hub_chart "${alone[@]}" || die "Argo CD alone: $(why)"
hub_chart --set vso.enabled=false || die "the first installation: $(why)"
same "before VSO, nothing of the agents" "" "$(h -n "$NS" get deploy,service -o name | grep argocd-agent)"
server_pod >"$work/server"
hub_chart --set vso.enabled=true || die "the second: $(why)"
expect "the principal is ready, on certificates VSO asked for" 60 h -n "$NS" wait --for=condition=Available deploy/argocd-agent-principal --timeout=1s
for s in cluster-prod cluster-prod-eu repo-instances repo-instances-prod-core repo-instances-prod-tenant; do
  expect "VSO writes the Secret $s" 60 h -n "$NS" get secret "$s"
done
# The first try came before the repository's Secret; the next is 3 minutes later.
h -n "$NS" annotate applicationset manager argocd.argoproj.io/application-set-refresh=true >/dev/null
# What the hub's Gateway does on a real one.
h -n "$NS" create service nodeport e2e-agents --tcp=443:8443 --node-port="$AGENTS_PORT" --dry-run=client -o json \
  | jq '.spec.selector = {"app.kubernetes.io/name": "argocd-agent-principal", "app.kubernetes.io/component": "principal"}' | h apply -f - >/dev/null

step "a cluster Git does not know"
if cluster_add staging; then fail "the CLI adds a cluster Git does not know"; else pass "it is not added"; fi
key=$(docker exec "$REMOTE-control-plane" sed -n 2p /etc/kubernetes/pki/sa.pub)
if grep -q 'values/core/ohmlab.yaml' "$work/said" && grep -q 'spokeClusters' "$work/said" && grep -qF "$key" "$work/said"; then pass "the CLI prints what to commit, the cluster's public key filled in"; else fail "the CLI prints what to commit: $(said)"; fi
same "nothing is written to Git" "" "$(git -C "$work/instances" status --porcelain)"
same "nor to the cluster" "" "$(r get namespace "$NS" -o name 2>/dev/null)"

step "ohmlab cluster add"
cluster_add prod || { fail "the CLI adds the remote: $(said)"; dump; exit 1; }
pass "the CLI adds the remote, empty until then"
agent_pod() { r -n "$NS" get pods -l app.kubernetes.io/name=argocd-agent-agent -o json | jq -r '.items[0] | "\(.metadata.name) \(.status.containerStatuses[0].restartCount)"'; }
connected() { r -n "$NS" get --raw "/api/v1/namespaces/$NS/pods/$(agent_pod | cut -d' ' -f1):8002/proxy/healthz"; }
expect "the agent is connected" 5 connected
first_pod=$(agent_pod)

step "what the hub sends"
# app_is <h|r> <application> <sync> <health>
app_is() { [ "$($1 -n "$NS" get application "$2" -o jsonpath='{.status.sync.status} {.status.health.status}')" = "$3 $4" ]; }
greeting() { [ "$(r -n prod-probe get configmap probe -o jsonpath='{.data.greeting}')" = "from the private repository" ]; }
# The app and its project arrive together: when the remote's Argo CD reads the
# app first, it refuses it until its next refresh, up to three minutes later,
# and a retry may follow.
expect "an app runs on the remote, its values from the private repository" 300 greeting
expect "the hub shows it Synced and Healthy" 90 app_is h prod-probe Synced Healthy
same "the hub deploys nothing itself" "" "$(h get namespace prod-probe -o name 2>/dev/null)"

step "VSO arrived through the agent and took the certificate over"
certificate() { r -n "$NS" get secret argocd-agent-client-tls -o jsonpath='{.data.tls\.crt}' | base64 -d; }
expect "VSO runs on the remote" 180 app_is h prod-vault-operator Synced Healthy
same "the certificate is VSO's, for two weeks" yes "$(certificate | openssl x509 -checkend $((13 * 86400)) -noout >/dev/null && echo yes)"
expect "the hub shows the agent's own app Synced and Healthy" 120 app_is h prod-argocd-agent Synced Healthy
expect "the agent is connected" 30 connected
same "the agent took it without a restart" "$first_pod" "$(agent_pod)"
before=$(certificate)
cluster_add prod || fail "the CLI adds it again: $(said)"
same "added again, it keeps its certificate" "$before" "$(certificate)"
same "and its pod" "$first_pod" "$(agent_pod)"

step "what each side may do"
h -n "$NS" port-forward svc/argocd-server 18443:443 >/dev/null 2>&1 &
pf=$!
within 30 curl -skf -o /dev/null https://127.0.0.1:18443/healthz
# The session goes to curl in a file, never on a command line.
h -n "$NS" get secret argocd-initial-admin-secret -o jsonpath='{.data.password}' | base64 -d | jq -Rs '{username: "admin", password: .}' \
  | curl -sk -H 'Content-Type: application/json' -d @- https://127.0.0.1:18443/api/v1/session | jq -r '"header = \"Authorization: Bearer \(.token)\""' >"$work/session"
# live <kind> <group>: the HTTP status and body of the live object `probe`, as the hub's UI asks for it.
# A request the principal loses as an agent reconnects gets no answer for a
# minute: ask again, as whoever reads the page does.
live() { curl -sk -m 10 -K "$work/session" -w '\n%{http_code}' "https://127.0.0.1:18443/api/v1/applications/prod-probe/resource?namespace=prod-probe&resourceName=probe&version=v1&group=$2&kind=$1"; }
live_deployment() { local out; out=$(live Deployment apps); [ "$(tail -1 <<<"$out")" = 200 ] && grep -q "$BUSYBOX_IMAGE" <<<"$out"; }
# ui <label>: the hub's UI reads the remote, or what it answers instead.
ui() { if within 60 live_deployment; then pass "$1"; else fail "$1: $(live Deployment apps | tr '\n' ' ' | cut -c1-400)"; fi; }
ui "the hub's UI reads a live object of the remote"
same "from the argocd-server that started before the principal" "$(cat "$work/server")" "$(server_pod)"
secret_refused() { [ "$(live Secret "" | tail -1)" = 403 ]; }
expect "it cannot read a Secret there" 60 secret_refused

refused() { h -n "$NS" get application prod-stray -o json | jq -e 'any(.status.conditions[]?; .message | test("do not match any of the allowed destinations"))'; }
expect "an app outside its project's namespaces is refused, and the hub says so" 90 refused
same "nothing of it runs there" "" "$(r get namespace elsewhere -o name 2>/dev/null)"
same "the remote has its own projects and no other" "prod-core prod-tenant" "$(r -n "$NS" get appprojects -o json | jq -r '[.items[].metadata.name | select(. != "default")] | sort | join(" ")')"
same "nor another cluster's app" "" "$(r -n "$NS" get applications -o name | grep prod-eu)"
same "whose app waits on the hub" 1 "$(h -n "$NS" get applications -o name | grep -c '/prod-eu-probe$')"

# not_signed <role> <name>: Vault refuses that name, for the name.
not_signed() { grep -q 'not allowed by this role' <<<"$(vexec write "pki-agents/issue/$1" common_name="$2" ttl=1h 2>&1 >/dev/null)"; }
if not_signed prod prod-eu && not_signed prod x@prod && not_signed jwt prod; then pass "no role of the CA signs another cluster's name"; else fail "a role of the CA signs another cluster's name"; fi

step "without the hub"
h -n "$NS" scale deploy argocd-agent-principal --replicas=0 >/dev/null
h -n "$NS" wait --for=delete pod -l app.kubernetes.io/name=argocd-agent-principal --timeout=60s >/dev/null 2>&1
disconnected() { ! connected; }
expect "the agent notices" 90 disconnected
r -n prod-probe patch configmap probe --type=merge -p '{"data":{"greeting":"changed by hand"}}' >/dev/null
expect "a change on the remote is still repaired" 90 greeting
same "and the agent waits without a restart" "$first_pod" "$(agent_pod)"
h -n "$NS" scale deploy argocd-agent-principal --replicas=1 >/dev/null
expect "it comes back with the hub" 180 connected

step "an Application deleted on the hub"
uid() { $1 -n "$2" get "$3" "$4" -o jsonpath='{.metadata.uid}'; }
workload=$(uid r prod-probe deployment probe)
application=$(uid h "$NS" application prod-probe)
h -n "$NS" delete application prod-probe --timeout=60s >/dev/null || fail "the hub deletes the Application"
recreated() { local new; new=$(uid h "$NS" application prod-probe) && [ -n "$new" ] && [ "$new" != "$application" ]; }
expect "its ApplicationSet makes it again" 60 recreated
expect "and it is Synced and Healthy again" 120 app_is h prod-probe Synced Healthy
same "the workload was never touched" "$workload" "$(uid r prod-probe deployment probe)"

step "a new certificate for the principal"
principal_pod() { h -n "$NS" get pods -l app.kubernetes.io/name=argocd-agent-principal -o json | jq -r '[.items[] | select(.metadata.deletionTimestamp == null)] | sort_by(.metadata.creationTimestamp) | last.metadata.name'; }
before=$(principal_pod)
h -n "$NS" patch vaultpkisecret argocd-agent-principal-tls --type=merge -p '{"spec":{"ttl":"2159h"}}' >/dev/null
restarted() { [ "$(principal_pod)" != "$before" ] && h -n "$NS" rollout status deploy/argocd-agent-principal --timeout=1s; }
expect "VSO restarts the principal with it" 120 restarted
expect "the agent comes back" 180 connected
r -n prod-probe delete deployment probe >/dev/null
healed() { [ "$(uid r prod-probe deployment probe)" != "$workload" ] && app_is h prod-probe Synced Healthy; }
expect "and the hub sees the remote again" 120 healed
ui "its UI too"

step "ohmlab rotate agent-certificates"
# issue <file>: a client certificate for prod, as whoever was there could get one.
issue() { vexec write -format=json pki-agents/issue/prod common_name=prod ttl=24h | jq -r '.data | .certificate, .private_key' >"$work/$1"; }
# byte <n>, field <number> <text>: a protobuf message, piece by piece.
byte() { printf "\\$(printf %03o "$1")"; }
field() {
  byte $(($1 * 8 + 2))
  if [ ${#2} -lt 128 ]; then byte ${#2}; else byte $((${#2} % 128 + 128)); byte $((${#2} / 128)); fi
  printf %s "$2"
}
# ask <file> <method>: the gRPC status the principal answers the holder of that
# certificate. The message comes on stdin.
ask() {
  local size
  cat >"$work/message"
  size=$(wc -c <"$work/message")
  docker exec -i "$REMOTE-control-plane" sh -c 'cat >/tmp/client.pem' <"$work/$1"
  { byte 0; byte 0; byte 0; byte $((size / 256)); byte $((size % 256)); cat "$work/message"; } |
    docker exec -i "$REMOTE-control-plane" curl -sk -m 10 --http2 --cert /tmp/client.pem -H 'content-type: application/grpc' -H 'te: trailers' \
      -D /tmp/answer -o /tmp/logins --data-binary @- "https://$HUB_HOST:$AGENTS_PORT/authapi.Authentication/$2"
  docker exec "$REMOTE-control-plane" sed -n 's/\r$//; s/^grpc-status: //p' /tmp/answer
}
# The principal looks at its blocklist first, then asks who it lets in for
# their version (3), and refuses the others (16).
login() { { field 1 mtls; field 3 managed; if [ -n "${2:-}" ]; then field 4 "$2"; fi; field 5 "$NS"; } | ask "$1" Authenticate; }
answers() { [ "$("${@:2}")" = "$1" ]; }
renew_login() { field 1 "$(cat "$work/stolen-login")" | ask stolen.pem RefreshToken; }
rotate() { hub_cli rotate agent-certificates --cluster prod --yes "$@"; }
hub_serial() { h -n "$NS" get vaultpkisecret cluster-prod -o jsonpath='{.status.serialNumber}'; }
issue stolen.pem
expect "a certificate nobody saw is good" 10 answers 3 login stolen.pem
expect "and logs in" 10 answers 0 login stolen.pem "$(yq '.agentPrincipal.image.tag | sub("^v", "")' "$ROOT/charts/ohmlab/values.yaml")"
docker exec "$REMOTE-control-plane" grep -aoE 'eyJ[A-Za-z0-9_-]+(\.[A-Za-z0-9_-]+){2}' /tmp/logins | tail -1 >"$work/stolen-login"
expect "that login renews itself" 10 answers 0 renew_login
before=$(certificate) hub_before=$(hub_serial) first_pod=$(agent_pod)
rotate --cluster-context "kind-$REMOTE" || fail "the CLI replaces the certificates: $(said)"
if [ "$(certificate)" != "$before" ] && [ "$(hub_serial)" != "$hub_before" ]; then pass "the agent and the hub have new certificates"; else fail "the agent and the hub have new certificates"; fi
expect "the one nobody saw is refused" 10 answers 16 login stolen.pem
expect "and the login made with it is over" 10 answers 16 renew_login
expect "the agent is connected" 5 connected
same "without a restart" "$first_pod" "$(agent_pod)"
ui "the hub's UI still reads the remote"
rotate --block-only || fail "the CLI cuts the cluster off: $(said)"
expect "cut off from the hub alone, the agent is away" 60 disconnected
cluster_add prod || fail "the CLI repairs it: $(said)"
expect "added again, it is back" 30 connected
ui "and so is the hub's UI"

step "ohmlab cluster remove"
workload=$(uid r prod-probe deployment probe)
if hub_cli cluster remove prod --instances "$INSTANCES_DIR" --instance hub --yes; then fail "it is not over while the hub declares the cluster"; else pass "it is not over while the hub declares the cluster"; fi
if grep -q 'delete it from Git' "$work/said"; then pass "and the CLI says so"; else fail "and the CLI says so: $(said)"; fi
expect "the agent is away" 60 disconnected
r -n "$NS" annotate vaultpkisecret argocd-agent-client-tls e2e/ask-again=now --overwrite >/dev/null
vso_refused() { [ "$(r -n "$NS" get vaultpkisecret argocd-agent-client-tls -o jsonpath='{.status.valid}')" = false ]; }
expect "Vault gives the cluster no other certificate" 60 vso_refused
same "what runs there was never touched" "$workload" "$(uid r prod-probe deployment probe)"
same "another cluster keeps its login" "jwt-agent-prod-eu/" "$(vexec auth list -format=json | jq -r 'keys[] | select(startswith("jwt-agent-"))')"

step "what the logs say"
# What a missing right looks like: nothing above fails for it at once. The Secret
# `probe` is the one asked for above.
for l in "h argocd-agent-principal" "r argocd-agent-agent"; do
  logs=$(${l% *} -n "$NS" logs "deploy/${l#* }" 2>&1)
  same "no right is missing in ${l#* }" "" "$(grep -i forbidden <<<"$logs" | grep -v 'secrets .*probe.* is forbidden' | head -3 | cut -c1-300)"
done
same "nor in the remote's Argo CD" "" "$(r -n "$NS" logs sts/argocd-application-controller 2>&1 | grep -i forbidden | head -3 | cut -c1-300)"

echo
if [ "$failures" -gt 0 ]; then echo "$failures failure(s)"; dump; fi
exit $((failures > 0))
