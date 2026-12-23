#!/usr/bin/env bash
# Evaluates the child ApplicationSet templates of the instance-manager chart
# for hand-written catalogue entries and checks the chart source each
# generated Application gets. Argo CD renders these templates with Go
# templates plus the sprig functions, the same engine Helm's `tpl` uses, so
# the placeholders can be evaluated offline. Needs helm, yq and jq.
set -uo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
CHART="${1:-$ROOT/argo-cd/apps/instance-manager}"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
fail=0

GIT=https://git.example/repo.git
REGISTRY=ghcr.io/example/charts

# eval_template <appset-file> <elements-json> -> the YAML the ApplicationSet's
# template gives for each element, one document per element.
eval_template() {
  local file="$1" elements="$2"
  rm -rf "$work/eval" && mkdir -p "$work/eval/templates"
  printf 'apiVersion: v2\nname: eval\nversion: 0.1.0\n' >"$work/eval/Chart.yaml"
  sed -n '/^  template:$/,/^  [a-zA-Z]/p' "$file" | sed '1d;$d' | sed 's/^    //' >"$work/eval/app.tpl"
  cat >"$work/eval/templates/out.yaml" <<'EOF'
{{- range .Values.elements }}
---
{{ tpl ($.Files.Get "app.tpl") . }}
{{- end }}
EOF
  # Helm's tpl evaluates a missing nested key (.destination.server) to an error
  # where Argo CD's renderer prints nothing, so every element gets an empty
  # destination, the one nested key the templates read.
  elements=$(jq -c 'map(. + {destination: (.destination // {})})' <<<"$elements")
  helm template eval "$work/eval" --set-json "elements=$elements" 2>"$work/eval.err"
  [ -s "$work/eval.err" ] && { head -c 400 "$work/eval.err"; echo; } >&2
  return 0
}

# render_sources <scope> <elements-json> [<helm args>...] -> one compact JSON
# object per element: the first source of the Application it generates,
# without the empty fields (an empty field is the same as an unset one to Argo
# CD) and, unless KEEP_PARAMS=true, without its Helm parameters (render_params
# checks those). The helm arguments set the catalogs of the instance.
render_sources() {
  local scope="$1" elements="$2"
  shift 2
  helm template t "$CHART" --set instance.name=t --set "repoURL=$GIT" "$@" >"$work/appsets.yaml" || return 1
  yq ea "select(.kind == \"ApplicationSet\" and .metadata.name == \"$scope-t\")" "$work/appsets.yaml" >"$work/appset.yaml"
  eval_template "$work/appset.yaml" "$elements" \
    | yq ea -o=json -I=0 '[.spec.sources[0]]' - 2>/dev/null \
    | jq -c --argjson keep "${KEEP_PARAMS:-false}" '.[] | (if $keep then . else del(.helm.parameters) end) | to_entries | map(select(.value != "")) | sort_by(.key) | from_entries' 2>/dev/null
  return 0
}

check() {
  local label="$1" expected="$2" actual="$3"
  if [ "$actual" = "$expected" ]; then
    echo "ok   $label"
  else
    echo "FAIL $label"
    echo "     expected: $expected"
    echo "     actual:   $actual"
    fail=1
  fi
}


for scope in core tenant; do
  elements='[
    {"app":"plain"},
    {"app":"alias","chart":"other","releaseName":"rel"},
    {"app":"inrepo","chartPath":"charts/ohmlab","targetRevision":"v1"},
    {"app":"ohmlab","catalog":"ohmlab","targetRevision":"0.1.3"},
    {"app":"renamed","catalog":"ohmlab","chart":"ohmlab","targetRevision":"0.1.3","releaseName":"ohmlab"},
    {"app":"unpinned","catalog":"ohmlab"},
    {"app":"stray","catalog":"nope","targetRevision":"1.0.0"}
  ]'
  out=$(render_sources "$scope" "$elements" --set-json "catalogs={\"ohmlab\":\"$REGISTRY\"}")
  line() { printf '%s\n' "$out" | sed -n "${1}p"; }

  check "$scope: plain entry keeps the git path source" \
    '{"helm":{"releaseName":"plain","valueFiles":["$values/argo-cd/instances/t/values/'"$scope"'/plain.yaml"]},"path":"argo-cd/apps/plain","repoURL":"'"$GIT"'","targetRevision":"main"}' "$(line 1)"
  check "$scope: chart override keeps the git path source" \
    '{"helm":{"releaseName":"rel","valueFiles":["$values/argo-cd/instances/t/values/'"$scope"'/alias.yaml"]},"path":"argo-cd/apps/other","repoURL":"'"$GIT"'","targetRevision":"main"}' "$(line 2)"
  check "$scope: chartPath and targetRevision overrides keep the git source" \
    '{"helm":{"releaseName":"inrepo","valueFiles":["$values/argo-cd/instances/t/values/'"$scope"'/inrepo.yaml"]},"path":"charts/ohmlab","repoURL":"'"$GIT"'","targetRevision":"v1"}' "$(line 3)"
  check "$scope: catalog entry becomes an OCI chart source" \
    '{"chart":"ohmlab","helm":{"releaseName":"ohmlab","valueFiles":["$values/argo-cd/instances/t/values/'"$scope"'/ohmlab.yaml"]},"repoURL":"'"$REGISTRY"'","targetRevision":"0.1.3"}' "$(line 4)"
  check "$scope: catalog entry with an explicit chart name" \
    '{"chart":"ohmlab","helm":{"releaseName":"ohmlab","valueFiles":["$values/argo-cd/instances/t/values/'"$scope"'/renamed.yaml"]},"repoURL":"'"$REGISTRY"'","targetRevision":"0.1.3"}' "$(line 5)"

  unpinned=$(line 6 | jq -r '.targetRevision // ""')
  case "$unpinned" in
    ""|main|latest|"*") echo "FAIL $scope: a catalog entry without targetRevision must not resolve to '$unpinned'"; fail=1 ;;
    *) echo "ok   $scope: catalog entry without targetRevision fails closed ('$unpinned')" ;;
  esac
  check "$scope: unknown catalog gives no repository" "" "$(line 7 | jq -r ".repoURL // \"\"")"
done

# source <scope> <app> <repoURL> <path> <revision> -> the expected first source
# of an Application of the scope for the app (release name = app).
source_json() {
  printf '{"helm":{"releaseName":"%s","valueFiles":["$values/argo-cd/instances/t/values/%s/%s.yaml"]},"path":"%s","repoURL":"%s","targetRevision":"%s"}' \
    "$2" "$1" "$2" "$4" "$3" "$5"
}

BUNDLE=oci://registry.example/catalog
bundles="{\"bundle\":{\"repoURL\":\"$BUNDLE\",\"version\":\"0.2.0\"},\"unversioned\":{\"repoURL\":\"$BUNDLE\"},\"legacy\":\"$REGISTRY\"}"

# A bundle is a repository URL and a revision with the layout of the git
# repository, so an entry only changes where it is fetched from.
for scope in core tenant; do
  elements='[
    {"app":"gitea","catalog":"bundle"},
    {"app":"alias","chart":"other","catalog":"bundle"},
    {"app":"ohmlab","chartPath":"charts/ohmlab","catalog":"bundle"},
    {"app":"old","catalog":"bundle","targetRevision":"0.1.0"},
    {"app":"floating","catalog":"unversioned"},
    {"app":"pinned","catalog":"unversioned","targetRevision":"0.3.0"},
    {"app":"stray","catalog":"nope"},
    {"app":"legacy","catalog":"legacy","targetRevision":"1.2.3"}
  ]'
  out=$(render_sources "$scope" "$elements" --set-json "catalogs=$bundles")
  line() { printf '%s\n' "$out" | sed -n "${1}p"; }

  check "$scope: a bundle entry takes its repository, path and version from the catalog" \
    "$(source_json "$scope" gitea "$BUNDLE" argo-cd/apps/gitea 0.2.0)" "$(line 1)"
  check "$scope: a bundle entry with a chart override keeps the chart folder name" \
    '{"helm":{"releaseName":"alias","valueFiles":["$values/argo-cd/instances/t/values/'"$scope"'/alias.yaml"]},"path":"argo-cd/apps/other","repoURL":"'"$BUNDLE"'","targetRevision":"0.2.0"}' "$(line 2)"
  check "$scope: a bundle entry with a chartPath takes that path in the bundle" \
    "$(source_json "$scope" ohmlab "$BUNDLE" charts/ohmlab 0.2.0)" "$(line 3)"
  check "$scope: targetRevision of an entry overrides the version of its catalog" \
    "$(source_json "$scope" old "$BUNDLE" argo-cd/apps/old 0.1.0)" "$(line 4)"
  unversioned=$(line 5 | jq -r '.targetRevision // ""')
  case "$unversioned" in
    ""|main|latest|"*") echo "FAIL $scope: a bundle without version must not resolve to '$unversioned'"; fail=1 ;;
    *) echo "ok   $scope: a bundle without version and an entry without targetRevision fails closed ('$unversioned')" ;;
  esac
  check "$scope: a bundle without version takes the targetRevision of the entry" \
    "$(source_json "$scope" pinned "$BUNDLE" argo-cd/apps/pinned 0.3.0)" "$(line 6)"
  check "$scope: an unknown catalog gives no repository" "" "$(line 7 | jq -r ".repoURL // \"\"")"
  check "$scope: a registry catalog next to bundles is still an exact chart version" \
    '{"chart":"legacy","helm":{"releaseName":"legacy","valueFiles":["$values/argo-cd/instances/t/values/'"$scope"'/legacy.yaml"]},"repoURL":"'"$REGISTRY"'","targetRevision":"1.2.3"}' "$(line 8)"
done

# defaultCatalog: the catalog of every entry that names none; `git` is the
# repository of the instance itself and opts an entry out of it.
for scope in core tenant; do
  elements='[
    {"app":"plain"},
    {"app":"custom","chart":"other","chartPath":"x/y"},
    {"app":"bumped","targetRevision":"0.1.0"},
    {"app":"mine","catalog":"git"},
    {"app":"minebranch","catalog":"git","targetRevision":"dev"},
    {"app":"legacy","catalog":"legacy","targetRevision":"1.2.3"}
  ]'
  out=$(render_sources "$scope" "$elements" --set-json "catalogs=$bundles" --set defaultCatalog=bundle)
  line() { printf '%s\n' "$out" | sed -n "${1}p"; }

  check "$scope: with a default catalog an entry without catalog comes from it" \
    "$(source_json "$scope" plain "$BUNDLE" argo-cd/apps/plain 0.2.0)" "$(line 1)"
  check "$scope: with a default catalog an entry with chartPath still comes from it" \
    '{"helm":{"releaseName":"custom","valueFiles":["$values/argo-cd/instances/t/values/'"$scope"'/custom.yaml"]},"path":"x/y","repoURL":"'"$BUNDLE"'","targetRevision":"0.2.0"}' "$(line 2)"
  check "$scope: with a default catalog targetRevision still overrides the version" \
    "$(source_json "$scope" bumped "$BUNDLE" argo-cd/apps/bumped 0.1.0)" "$(line 3)"
  check "$scope: catalog git takes the repository and revision of the instance" \
    "$(source_json "$scope" mine "$GIT" argo-cd/apps/mine main)" "$(line 4)"
  check "$scope: catalog git takes targetRevision of the entry as a git revision" \
    "$(source_json "$scope" minebranch "$GIT" argo-cd/apps/minebranch dev)" "$(line 5)"
  check "$scope: with a default catalog an entry can still name a registry catalog" \
    '{"chart":"legacy","helm":{"releaseName":"legacy","valueFiles":["$values/argo-cd/instances/t/values/'"$scope"'/legacy.yaml"]},"repoURL":"'"$REGISTRY"'","targetRevision":"1.2.3"}' "$(line 6)"

  out=$(render_sources "$scope" '[{"app":"plain"},{"app":"mine","catalog":"git"}]' --set-json "catalogs=$bundles" --set defaultCatalog=git)
  check "$scope: defaultCatalog git is the behaviour without any default" \
    "$(source_json "$scope" plain "$GIT" argo-cd/apps/plain main)" "$(line 1)"
done

# The revision of `git` is the one of the instance, not a fixed branch.
for scope in core tenant; do
  out=$(render_sources "$scope" '[{"app":"plain"},{"app":"mine","catalog":"git"}]' --set targetRevision=release)
  check "$scope: an entry from git follows the targetRevision of the instance" \
    "$(source_json "$scope" plain "$GIT" argo-cd/apps/plain release)" "$(printf '%s\n' "$out" | sed -n 1p)"
  check "$scope: catalog git follows the targetRevision of the instance" \
    "$(source_json "$scope" mine "$GIT" argo-cd/apps/mine release)" "$(printf '%s\n' "$out" | sed -n 2p)"
done

# render_params <scope> <instance> [<helm args>...] -> the Helm parameters of
# the scope's ApplicationSet template, compact JSON. They are literal, the same
# for every Application of the scope.
render_params() {
  local scope="$1" inst="$2"
  shift 2
  helm template t "$CHART" --set "instance.name=$inst" --set "repoURL=$GIT" "$@" \
    | yq ea -o=json -I=0 "select(.kind == \"ApplicationSet\" and .metadata.name == \"$scope-$inst\") | .spec.template.spec.sources[0].helm.parameters" -
}
# render_names and render_vault: render_params, only the names, or only the Vault
# parameters (global.ohmlab.names, global.ohmlab.vault).
render_names() { render_params "$@" | jq -c 'map(select(.name | startswith("global.ohmlab.names.")))'; }
render_vault() { render_params "$@" | jq -c 'map(select(.name | startswith("global.ohmlab.vault.")))'; }

# names_json <gateway> <keycloakRealm> <keycloakRealmDisplayName> <vaultMount>
# -> the parameters the manager gives for these names, sorted by key.
names_json() {
  jq -nc --arg g "$1" --arg r "$2" --arg d "$3" --arg m "$4" '[
    {name: "global.ohmlab.names.gateway", value: $g, forceString: true},
    {name: "global.ohmlab.names.keycloakRealm", value: $r, forceString: true},
    {name: "global.ohmlab.names.keycloakRealmDisplayName", value: $d, forceString: true},
    {name: "global.ohmlab.names.vaultMount", value: $m, forceString: true}]'
}

# The names of the instance reach every Application, from git or a registry
# catalog alike, as string Helm parameters the charts read under
# global.ohmlab.names. Each derives from the instance's name unless the
# instance sets it.
for scope in core tenant; do
  out=$(KEEP_PARAMS=true render_sources "$scope" '[{"app":"plain"},{"app":"ohmlab","catalog":"ohmlab","targetRevision":"0.1.3"}]' \
    --set-json "catalogs={\"ohmlab\":\"$REGISTRY\"}" --set-json 'names={"vaultMount":"homelab","gateway":"homelab-gateway","keycloakRealmDisplayName":"Home, lab"}')
  params=$(names_json homelab-gateway t "Home, lab" homelab)
  check "$scope: the names of the instance become Helm parameters" "$params" "$(printf '%s\n' "$out" | sed -n 1p | jq -c '.helm.parameters | map(select(.name | startswith("global.ohmlab.names.")))')"
  check "$scope: a registry chart gets the same parameters" "$params" "$(printf '%s\n' "$out" | sed -n 2p | jq -c '.helm.parameters | map(select(.name | startswith("global.ohmlab.names.")))')"
  check "$scope: a registry chart gets the same Vault parameters" \
    "$(printf '%s\n' "$out" | sed -n 1p | jq -c '.helm.parameters | map(select(.name | startswith("global.ohmlab.vault.")))')" \
    "$(printf '%s\n' "$out" | sed -n 2p | jq -c '.helm.parameters | map(select(.name | startswith("global.ohmlab.vault.")))')"
  check "$scope: the names derive from the instance name" \
    "$(names_json my-lab-gateway my-lab My-Lab my-lab)" "$(render_names "$scope" my-lab)"
  check "$scope: a name of the instance overrides only its key" \
    "$(names_json edge t T t)" "$(render_names "$scope" t --set-json 'names={"gateway":"edge"}')"
done

# vault_json <mount> [<path prefix>] [<jwt mount> <hub>] -> the Vault
# parameters the manager gives; with a jwt mount, those of an instance reading
# the hub's Vault.
vault_json() {
  jq -nc --arg m "$1" --arg p "${2:-}" --arg a "${3:-}" --arg h "${4:-}" '[{name: "global.ohmlab.vault.mount", value: $m, forceString: true}]
    + (if $p == "" then [] else [{name: "global.ohmlab.vault.pathPrefix", value: $p, forceString: true}] end)
    + (if $a == "" then [] else [{name: "global.ohmlab.vault.auth.method", value: "jwt", forceString: true},
                                 {name: "global.ohmlab.vault.auth.mount", value: $a, forceString: true},
                                 {name: "global.ohmlab.vault.hub", value: $h, forceString: true}] end)'
}

# Each app reads its secrets from its tier's KV mount: the core apps from the
# ohmlab system mount, the tenant apps from the instance's, under
# platforms/<instance.env>/<scope>.
check "core: the core apps read the system mount, under platforms/<env>/core" \
  "$(vault_json ohmlab platforms/production/core)" "$(render_vault core t --set instance.env=production)"
check "tenant: the tenant apps read the instance's mount, under platforms/<env>/tenant" \
  "$(vault_json t platforms/production/tenant)" "$(render_vault tenant t --set instance.env=production)"
check "tenant: the instance's mount follows names.vaultMount" \
  "$(vault_json lab platforms/production/tenant)" "$(render_vault tenant t --set instance.env=production --set-json 'names={"vaultMount":"lab"}')"
check "core: names.vaultMount leaves the core apps on the system mount" \
  "$(vault_json ohmlab platforms/production/core)" "$(render_vault core t --set instance.env=production --set-json 'names={"vaultMount":"lab"}')"
check "without instance.env, no path prefix" "$(vault_json ohmlab)" "$(render_vault core t)"
check "the Vault parameters come after the names" \
  "global.ohmlab.names.gateway,global.ohmlab.names.keycloakRealm,global.ohmlab.names.keycloakRealmDisplayName,global.ohmlab.names.vaultMount,global.ohmlab.vault.mount,global.ohmlab.vault.pathPrefix" \
  "$(render_params core t --set instance.env=production | jq -r 'map(.name) | join(",")')"

# An instance on another cluster reads the Vault of the instance vault.hub
# names: both tiers read its own mount there, logging in through its jwt mount,
# and every app knows the hub's name.
for scope in core tenant; do
  check "$scope: a remote instance's apps read its own mount, through its jwt mount, and know the hub" \
    "$(vault_json dev "platforms/development/$scope" jwt-dev platform)" "$(render_vault "$scope" dev --set instance.env=development --set vault.hub=platform)"
  check "$scope: a remote instance's mount follows names.vaultMount" \
    "$(vault_json lab "platforms/development/$scope" jwt-dev platform)" "$(render_vault "$scope" dev --set instance.env=development --set vault.hub=platform --set-json 'names={"vaultMount":"lab"}')"
done

# A catalog section that cannot work must fail the render of the manager, not
# produce Applications that quietly come from somewhere else.
refuse() { # label helm-args...
  local label="$1" only; shift
  for only in "" "scopes.tenant.enabled=false" "scopes.core.enabled=false"; do
    if helm template t "$CHART" --set instance.name=t --set "repoURL=$GIT" ${only:+--set "$only"} "$@" >/dev/null 2>&1; then
      echo "FAIL $label (${only:-both scopes}): the chart rendered"; fail=1
    else
      echo "ok   $label (${only:-both scopes})"
    fi
  done
}
refuse "an instance that names itself as its Vault hub is refused" --set vault.hub=t
refuse "a Vault hub that is not a DNS label is refused" --set vault.hub=A_B
refuse "a default catalog that is not declared is refused" --set defaultCatalog=nope
refuse "a catalog named git is refused (reserved)" --set-json "catalogs={\"git\":{\"repoURL\":\"$BUNDLE\"}}"
refuse "a bundle catalog without repoURL is refused" --set-json 'catalogs={"bundle":{"version":"0.2.0"}}'
refuse "a name the product does not read is refused" --set-json 'names={"vaultmount":"homelab"}'
refuse "an empty name is refused" --set-json 'names={"gateway":""}'
refuse "a name with a quote is refused" --set-json 'names={"keycloakRealmDisplayName":"My \"lab\""}'
refuse "a name with braces is refused" --set-json 'names={"keycloakRealmDisplayName":"{{ .app }}"}'
refuse "traefikGateway is no longer a name" --set-json 'names={"traefikGateway":"x"}'
refuse "an instance name that cannot name a Gateway is refused" --set instance.name=My_Lab
refuse "an instance name too long for its Gateway name is refused" --set instance.name=a2345678901234567890123456789012345678901234567890123456

# refuse_msg <label> <message> <helm args...>: the render fails and its error
# says why.
refuse_msg() {
  local label="$1" message="$2" err
  shift 2
  if err=$(helm template t "$CHART" --set instance.name=t --set "repoURL=$GIT" "$@" 2>&1 >/dev/null); then
    echo "FAIL $label: the chart rendered"; fail=1
  elif grep -qF -- "$message" <<<"$err"; then
    echo "ok   $label"
  else
    echo "FAIL $label: expected '$message' in: $(grep -m1 Error <<<"$err" | cut -c1-240)"; fail=1
  fi
}
# accept <label> <helm args...>: the render succeeds.
accept() {
  local label="$1"
  shift
  if helm template t "$CHART" --set instance.name=t --set "repoURL=$GIT" "$@" >/dev/null 2>&1; then echo "ok   $label"; else
    echo "FAIL $label: the chart did not render"; fail=1
  fi
}
refuse_msg "an instance name that cannot name a Gateway says which" 'instance.name "My_Lab"' --set instance.name=My_Lab
accept "an instance name of 55 characters is accepted" --set instance.name=a234567890123456789012345678901234567890123456789012345
check "a numeric instance name keeps its digits" "$(names_json 2024-gateway 2024 2024 2024)" "$(render_names core 2024)"
refuse_msg "an instance.env that cannot be a path segment is refused" 'instance.env "Prod/1" must match' --set instance.env=Prod/1
refuse_msg "an instance named after Keycloak's admin realm is refused" \
  'instance.name "master" gives names.keycloakRealm "master", which is reserved by Keycloak' --set instance.name=master
refuse_msg "an instance named after a Vault system mount is refused" \
  'instance.name "sys" gives names.vaultMount "sys", which is reserved by Vault' --set instance.name=sys
refuse_msg "a realm named master is refused" 'names.keycloakRealm "master" is reserved by Keycloak' --set-json 'names={"keycloakRealm":"master"}'
refuse_msg "a mount under a Vault system path is refused" 'names.vaultMount "auth/x" is reserved by Vault' --set-json 'names={"vaultMount":"auth/x"}'
refuse_msg "a gateway that is not a DNS label is refused" 'names.gateway "Edge_GW" must match' --set-json 'names={"gateway":"Edge_GW"}'
refuse_msg "a realm with a slash is refused" 'names.keycloakRealm "a/b" must match' --set-json 'names={"keycloakRealm":"a/b"}'
refuse_msg "a name with a control character is refused" 'names.keycloakRealmDisplayName cannot contain' --set-json 'names={"keycloakRealmDisplayName":"a\nb"}'
accept "a nested Vault mount is accepted" --set-json 'names={"vaultMount":"team/lab"}'
helm template t "$CHART" --set instance.name=t --set "repoURL=$GIT" --set-json "catalogs=$bundles" --set defaultCatalog=bundle >/dev/null 2>&1 \
  && echo "ok   a declared default catalog renders" || { echo "FAIL a declared default catalog renders"; fail=1; }

# Object storage, in the homelab's shape: one backups store, the core tier on
# the ohmlab system mount and the tenant tier on the instance's.
cat >"$work/storage.yaml" <<'EOF'
instance: {name: homelab, env: production}
storage:
  stores:
    rustfs-backups:
      app: rustfs-backups
      namespace: rustfs-backups
      endpoint: https://rustfs-svc.rustfs-backups.svc:9000
      size: 50Gi
      storageClass: longhorn-two-replicas
  backups: rustfs-backups
EOF
STORE='https://rustfs-svc.rustfs-backups.svc:9000'
ROOTKEYS='ohmlab/platforms/production/core/rustfs-backups'

# im <name> <helm args...>: renders the manager and writes its ApplicationSet of
# that name to $work/<name>.yaml (empty when it does not render).
im() {
  local name="$1"
  shift
  helm template t "$CHART" --set "repoURL=$GIT" "$@" >"$work/im.yaml" || return 1
  yq ea "select(.kind == \"ApplicationSet\" and .metadata.name == \"$name\")" "$work/im.yaml" >"$work/$name.yaml"
}
# merged_element <appset-file> <element-json>: the element merged with the
# merge list's element of the same app, as Argo CD's merge generator does.
merged_element() {
  local list
  list=$(yq -o=json -I=0 '.spec.generators[0].merge.generators[1].list.elements // []' "$1")
  jq -c --argjson list "$list" '. as $e | $e + (($list | map(select(.app == $e.app)) | first) // {})' <<<"$2"
}
# app_values <appset-file> <element-json>: the inline Helm values of the
# Application the element gets, as Argo CD hands them to Helm ("" for none).
app_values() {
  eval_template "$1" "[$(merged_element "$1" "$2")]" \
    | yq ea -o=json -I=0 'select(.spec != null) | (.spec.sources[0] // .spec.source).helm.values // ""' - | jq -r .
}
# claims_values <tier> <helm args...>: the claims chart's values that
# storage-<tier>-homelab carries, as JSON.
claims_values() {
  local tier="$1"
  shift
  im "storage-$tier-homelab" -f "$work/storage.yaml" "$@"
  yq -o=json -I=0 '.spec.generators[0].matrix.generators[1].list.elements[0].claimsValues' "$work/storage-$tier-homelab.yaml"
}
# changed <json-a> <json-b>: the leaf paths whose values differ, as JSON.
changed() {
  jq -nc --argjson a "$1" --argjson b "$2" '[($a, $b) | paths(scalars)] | unique | map(select(. as $p | ($a | getpath($p)) != ($b | getpath($p))))'
}

# No storage: the tier ApplicationSets keep their matrix and no inline values,
# and no storage-* ApplicationSet renders. A storage block that names no store
# renders exactly as none.
im core-homelab --set instance.name=homelab --set instance.env=production
check "no storage: no storage ApplicationSet" "" \
  "$(yq ea 'select(.kind == "ApplicationSet" and (.metadata.name | test("^storage-"))) | .metadata.name' "$work/im.yaml")"
check "no storage: the core ApplicationSet keeps its matrix" '["matrix"]' "$(yq -o=json -I=0 '.spec.generators[0] | keys' "$work/core-homelab.yaml")"
check "no storage: no inline values" "" "$(yq '.spec.template.spec.sources[0].helm.values // ""' "$work/core-homelab.yaml")"
cp "$work/im.yaml" "$work/im-none.yaml"
cp "$work/core-homelab.yaml" "$work/core-none.yaml"
im core-homelab -f "$work/storage.yaml" --set storage.backups=
check "a storage block that names no store renders as none" "same" "$(cmp -s "$work/im-none.yaml" "$work/im.yaml" && echo same)"

im core-homelab -f "$work/storage.yaml"
check "storage: the core ApplicationSet merges on app" '["app"]' "$(yq -o=json -I=0 '.spec.generators[0].merge.mergeKeys' "$work/core-homelab.yaml")"
check "storage: the merge's first generator is the tier's matrix, unchanged" \
  "$(yq -o=json -I=0 '.spec.generators[0]' "$work/core-none.yaml")" "$(yq -o=json -I=0 '.spec.generators[0].merge.generators[0]' "$work/core-homelab.yaml")"
check "storage: the merge list is sorted by app" \
  "$(yq -o=json -I=0 '[.spec.generators[0].merge.generators[1].list.elements[].app] | sort' "$work/core-homelab.yaml")" \
  "$(yq -o=json -I=0 '[.spec.generators[0].merge.generators[1].list.elements[].app]' "$work/core-homelab.yaml")"
ctl=$(app_values "$work/core-homelab.yaml" '{"app":"ohmlab-controller"}')
check "storage: the controller's target is on" "true" "$(jq -c '.targets.storage.enabled' <<<"$ctl")"
check "storage: the controller gets the store, its root keys and capacity" \
  "[{\"bucketPrefix\":\"\",\"capacity\":\"50Gi\",\"endpoint\":\"$STORE\",\"name\":\"rustfs-backups\",\"namespace\":\"rustfs-backups\",\"pathStyle\":true,\"region\":\"us-east-1\",\"rootCredentials\":{\"key\":\"admin\",\"path\":\"$ROOTKEYS\"},\"type\":\"rustfs\"}]" \
  "$(jq -cS '.targets.storage.stores' <<<"$ctl")"
check "storage: the store's app gets its size, class and region" \
  '{"config":{"rustfs":{"region":"us-east-1"}},"storageclass":{"dataStorageSize":"50Gi","name":"longhorn-two-replicas"}}' \
  "$(app_values "$work/core-homelab.yaml" '{"app":"rustfs-backups"}' | jq -cS '.rustfs')"
check "storage: the store's app is told it is wired, which its chart waits for" '{"wired":true}' \
  "$(app_values "$work/core-homelab.yaml" '{"app":"rustfs-backups"}' | jq -cS '.store')"
kc=$(app_values "$work/core-homelab.yaml" '{"app":"keycloak"}')
check "storage: keycloak's claim" \
  "{\"bucket\":\"ohmlab-keycloak-pg\",\"enabled\":true,\"endpoint\":\"$STORE\",\"pathStyle\":true,\"region\":\"us-east-1\"}" \
  "$(jq -cS '.global.ohmlab.storage.pg' <<<"$kc")"
check "storage: keycloak's Postgres backs up to its bucket" \
  "{\"destinationPath\":\"s3://ohmlab-keycloak-pg/\",\"enabled\":true,\"endpointCA\":{\"key\":\"ca.crt\",\"name\":\"keycloak-pg-cluster-backup\"},\"endpointURL\":\"$STORE\"}" \
  "$(jq -cS '.cnpg.backups' <<<"$kc")"
check "storage: vault-operator gets the store's root keys path, its claim and backup-utils" \
  "{\"backup-utils\":{\"enabled\":true},\"global\":{\"ohmlab\":{\"storage\":{\"vault\":{\"bucket\":\"ohmlab-vault-operator-vault\",\"enabled\":true,\"endpoint\":\"$STORE\",\"pathStyle\":true,\"region\":\"us-east-1\"}}}},\"ohmlab\":{\"controller\":{\"storage\":{\"stores\":[{\"name\":\"rustfs-backups\",\"path\":\"$ROOTKEYS\"}]}}}}" \
  "$(app_values "$work/core-homelab.yaml" '{"app":"vault-operator"}' | jq -cS .)"
check "storage: an app without a claim gets no values" "" "$(app_values "$work/core-homelab.yaml" '{"app":"homepage"}')"
lh=$(app_values "$work/core-homelab.yaml" '{"app":"longhorn"}')
check "storage: longhorn's claim" \
  "{\"bucket\":\"ohmlab-longhorn-volumes\",\"enabled\":true,\"endpoint\":\"$STORE\",\"pathStyle\":true,\"region\":\"us-east-1\"}" \
  "$(jq -cS '.global.ohmlab.storage.volumes' <<<"$lh")"
check "storage: longhorn backs its volumes up to its bucket, with the claim's key" \
  '{"credentialSecret":"longhorn-s3","url":"s3://ohmlab-longhorn-volumes@us-east-1/"}' "$(jq -cS '.backups.target' <<<"$lh")"
check "storage: the claim's pods are the managers and the instance managers" \
  '[{"app":"longhorn-manager"},{"longhorn.io/component":"instance-manager"}]' \
  "$(claims_values core | jq -cS '.claims.longhorn.volumes.clients')"

# A store the nodes themselves reach (k3s's etcd snapshots): the addresses they
# come from, and a fixed address for the store's second Service.
HOSTACCESS='{"sources":["10.45.0.0/16"],"clusterIP":"10.43.0.250"}'
im core-homelab -f "$work/storage.yaml" --set-json "storage.stores.rustfs-backups.hostAccess=$HOSTACCESS"
k3s=$(app_values "$work/core-homelab.yaml" '{"app":"k3s"}')
check "storage: k3s's claim" \
  "{\"bucket\":\"ohmlab-k3s-etcd\",\"enabled\":true,\"endpoint\":\"$STORE\",\"pathStyle\":true,\"region\":\"us-east-1\"}" \
  "$(jq -cS '.global.ohmlab.storage.etcd' <<<"$k3s")"
check "storage: the nodes' claim is wired to nothing but the app's own values" '["global"]' "$(jq -c 'keys' <<<"$k3s")"
check "storage: the store's app is given the fixed address of its second Service" \
  '{"hostService":{"clusterIP":"10.43.0.250"},"wired":true}' \
  "$(app_values "$work/core-homelab.yaml" '{"app":"rustfs-backups"}' | jq -cS '.store')"
hv=$(claims_values core --set-json "storage.stores.rustfs-backups.hostAccess=$HOSTACCESS")
check "storage: the claims chart gets the store's host sources" '["10.45.0.0/16"]' "$(jq -c '.stores["rustfs-backups"].hostSources' <<<"$hv")"
check "storage: and the claim marked hostAccess, at the quota of the registry" '{"hostAccess":true,"quota":"4Gi","store":"rustfs-backups"}' \
  "$(jq -cS '.claims.k3s.etcd | {hostAccess, quota, store}' <<<"$hv")"
# k3s deletes the snapshots past its retention, 6 a day on three servers: with
# the default week of noncurrent versions they would outgrow the quota.
check "storage: the snapshots' deleted versions go after a day, not a week" '{"expireDays":0,"noncurrentDays":1}' \
  "$(jq -cS '.claims.k3s.etcd.lifecycle' <<<"$hv")"
check "storage: no hostAccess on the store, no host sources" 'null' "$(claims_values core | jq -c '.stores["rustfs-backups"].hostSources')"
check "storage: no hostAccess on the store, its app gets no second Service" '{"wired":true}' \
  "$(im core-homelab -f "$work/storage.yaml" && app_values "$work/core-homelab.yaml" '{"app":"rustfs-backups"}' | jq -cS '.store')"
refuse_msg "a store's hostAccess without sources is refused" 'storage.stores.rustfs-backups.hostAccess.sources is required' \
  -f "$work/storage.yaml" --set-json 'storage.stores.rustfs-backups.hostAccess={"clusterIP":"10.43.0.250"}'
refuse_msg "a host source that is not a CIDR is refused" 'storage.stores.rustfs-backups.hostAccess.sources "10.45.0.1" must be an IPv4 CIDR' \
  -f "$work/storage.yaml" --set-json 'storage.stores.rustfs-backups.hostAccess={"sources":["10.45.0.1"],"clusterIP":"10.43.0.250"}'
refuse_msg "a store's hostAccess without a fixed address is refused" 'storage.stores.rustfs-backups.hostAccess.clusterIP "" must be an IPv4 address' \
  -f "$work/storage.yaml" --set-json 'storage.stores.rustfs-backups.hostAccess={"sources":["10.45.0.0/16"]}'
refuse_msg "an unknown key of a store's hostAccess is refused" 'storage.stores.rustfs-backups.hostAccess has unknown keys: [port]' \
  -f "$work/storage.yaml" --set-json 'storage.stores.rustfs-backups.hostAccess={"sources":["10.45.0.0/16"],"clusterIP":"10.43.0.250","port":9000}'

im tenant-homelab -f "$work/storage.yaml"
check "storage: a tenant app's bucket is on the instance's mount" "homelab-gitea-pg" \
  "$(app_values "$work/tenant-homelab.yaml" '{"app":"gitea"}' | jq -r '.global.ohmlab.storage.pg.bucket')"
check "storage: the tenant list carries no controller or store" "[]" \
  "$(yq -o=json -I=0 '[.spec.generators[0].merge.generators[1].list.elements[].app | select(. == "ohmlab-controller" or . == "rustfs-backups")]' "$work/tenant-homelab.yaml")"

# wireConsumers false: the records come first, no consumer is wired.
im core-homelab -f "$work/storage.yaml" --set storage.wireConsumers=false
check "wireConsumers false: keycloak gets no values" "" "$(app_values "$work/core-homelab.yaml" '{"app":"keycloak"}')"
check "wireConsumers false: the controller keeps its store" "rustfs-backups" \
  "$(app_values "$work/core-homelab.yaml" '{"app":"ohmlab-controller"}' | jq -r '.targets.storage.stores[0].name')"
check "wireConsumers false: vault-operator keeps the root keys path only" \
  "{\"ohmlab\":{\"controller\":{\"storage\":{\"stores\":[{\"name\":\"rustfs-backups\",\"path\":\"$ROOTKEYS\"}]}}}}" \
  "$(app_values "$work/core-homelab.yaml" '{"app":"vault-operator"}' | jq -cS .)"
check "wireConsumers false: the store keeps its size" "50Gi" \
  "$(app_values "$work/core-homelab.yaml" '{"app":"rustfs-backups"}' | jq -r '.rustfs.storageclass.dataStorageSize')"
im tenant-homelab -f "$work/storage.yaml" --set storage.wireConsumers=false
check "wireConsumers false: the tenant ApplicationSet keeps its matrix" '["matrix"]' "$(yq -o=json -I=0 '.spec.generators[0] | keys' "$work/tenant-homelab.yaml")"
check "wireConsumers false: the claims still render" "homelab-gitea-pg" "$(claims_values tenant --set storage.wireConsumers=false | jq -r '.claims.gitea.pg.bucket')"

# A store's cloud replica: the controller gets the store's replicator record,
# vault-operator a replicating store for the crypt seed, the store's app the job.
cat >"$work/replica.yaml" <<'EOF'
storage:
  stores:
    rustfs-backups:
      replica:
        endpoint: https://s3.fr-par.scw.cloud
        region: fr-par
        bucket: cloud-replica
        provider: Scaleway
        dryRun: true
EOF
im core-homelab -f "$work/storage.yaml"
norep=$(app_values "$work/core-homelab.yaml" '{"app":"rustfs-backups"}')
check "no replica: no replicator, no replica values" "null null" \
  "$(jq -r '.targets.storage.stores[0].replicator' <<<"$ctl") $(jq -r '.replica // null' <<<"$norep")"
im core-homelab -f "$work/storage.yaml" -f "$work/replica.yaml"
check "replica: the controller's store names its replicator record" "$ROOTKEYS/s3" \
  "$(app_values "$work/core-homelab.yaml" '{"app":"ohmlab-controller"}' | jq -r '.targets.storage.stores[0].replicator')"
check "replica: vault-operator's store replicates" "[{\"name\":\"rustfs-backups\",\"path\":\"$ROOTKEYS\",\"replica\":true}]" \
  "$(app_values "$work/core-homelab.yaml" '{"app":"vault-operator"}' | jq -cS '.ohmlab.controller.storage.stores')"
check "replica: the store's app gets the job's values, with the instance as prefix" \
  '{"bucket":"cloud-replica","dryRun":true,"enabled":true,"endpoint":"https://s3.fr-par.scw.cloud","prefix":"homelab","provider":"Scaleway","region":"fr-par","store":"rustfs-backups","vault":{"crypt":"platforms/production/core/rustfs-backups/replica-crypt","mount":"ohmlab","record":"platforms/production/core/rustfs-backups/s3","target":"platforms/production/core/rustfs-backups/replica"}}' \
  "$(app_values "$work/core-homelab.yaml" '{"app":"rustfs-backups"}' | jq -cS '.replica')"
check "replica: the store's app keeps its size and wiring" "50Gi true" \
  "$(app_values "$work/core-homelab.yaml" '{"app":"rustfs-backups"}' | jq -r '.rustfs.storageclass.dataStorageSize + " " + (.store.wired | tostring)')"
refuse_msg "a replica without bucket is refused" "storage.stores.rustfs-backups.replica.bucket" -f "$work/storage.yaml" -f "$work/replica.yaml" --set storage.stores.rustfs-backups.replica.bucket=
refuse_msg "a replica without region is refused" "storage.stores.rustfs-backups.replica.region" -f "$work/storage.yaml" -f "$work/replica.yaml" --set storage.stores.rustfs-backups.replica.region=
refuse_msg "a replica on plain http is refused" "storage.stores.rustfs-backups.replica.endpoint" -f "$work/storage.yaml" -f "$work/replica.yaml" --set storage.stores.rustfs-backups.replica.endpoint=http://s3.example
refuse_msg "a replica bucket that is no bucket name is refused" "storage.stores.rustfs-backups.replica.bucket" -f "$work/storage.yaml" -f "$work/replica.yaml" --set storage.stores.rustfs-backups.replica.bucket=Not_A_Bucket

# Overrides in instance.yaml, per field.
base=$(claims_values tenant)
check "the claims values carry the tier, the store and each claim" \
  "{\"access\":\"readWrite\",\"bucket\":\"homelab-gitea-pg\",\"clients\":{\"cnpg.io/cluster\":\"gitea-pg-cluster\"},\"key\":\"pg\",\"lifecycle\":{\"expireDays\":0,\"noncurrentDays\":7},\"networkPolicy\":true,\"quota\":\"2Gi\",\"record\":\"homelab/platforms/production/tenant/gitea/s3\",\"replicate\":true,\"store\":\"rustfs-backups\",\"versioning\":true}" \
  "$(jq -cS '.claims.gitea.pg' <<<"$base")"
check "the claims values name the scope, the controller's namespace and the store" \
  '{"controller":{"namespace":"ohmlab-system"},"namespacePrefix":"","namespaceSuffix":"","networkPolicies":false,"scope":"tenant","stores":{"rustfs-backups":{"namespace":"rustfs-backups","port":9000,"size":"50Gi"}}}' \
  "$(jq -cS 'del(.claims)' <<<"$base")"
check "storage.networkPolicies reaches the claims chart" "true" "$(claims_values tenant --set storage.networkPolicies=true | jq -c '.networkPolicies')"
check "an override of one claim's quota changes only that claim" '[["claims","gitea","pg","quota"]]' \
  "$(changed "$base" "$(claims_values tenant --set storage.claims.gitea.pg.quota=3Gi)")"
check "an override of a nested field keeps its siblings" '[["claims","gitea","pg","lifecycle","noncurrentDays"]]' \
  "$(changed "$base" "$(claims_values tenant --set storage.claims.gitea.pg.lifecycle.noncurrentDays=14)")"
check "a claim turned off leaves the claims values" "null" "$(claims_values tenant --set storage.claims.gitea.pg.enabled=false | jq -c '.claims.gitea')"
check "a claim's pods get an egress policy unless the registry (prometheus-stack) or instance.yaml turns it off" \
  '{"gitea":true,"gitea-off":false,"prometheus-stack":false}' \
  "$(jq -cn --argjson t "$base" --argjson off "$(claims_values tenant --set storage.claims.gitea.pg.networkPolicy=false)" --argjson c "$(claims_values core)" \
    '{gitea: $t.claims.gitea.pg.networkPolicy, "gitea-off": $off.claims.gitea.pg.networkPolicy, "prometheus-stack": $c.claims["prometheus-stack"].pg.networkPolicy}')"
im tenant-homelab -f "$work/storage.yaml" --set storage.claims.gitea.pg.enabled=false
check "a claim turned off leaves its app unwired" "" "$(app_values "$work/tenant-homelab.yaml" '{"app":"gitea"}')"
check "a claim's false and 0 override the defaults, which its siblings keep" '{"gitea":30,"keycloak":{"expireDays":0,"versioning":false}}' \
  "$(claims_values core --set storage.claimDefaults.lifecycle.expireDays=30 --set storage.claims.keycloak.pg.versioning=false --set storage.claims.keycloak.pg.lifecycle.expireDays=0 \
    | jq -cS '{keycloak: (.claims.keycloak.pg | {versioning, expireDays: .lifecycle.expireDays}), gitea: .claims.gitea.pg.lifecycle.expireDays}')"
im core-homelab -f "$work/storage.yaml" --set storage.backups=
check "storage.backups empty: no storage ApplicationSet" "" \
  "$(yq ea 'select(.kind == "ApplicationSet" and (.metadata.name | test("^storage-"))) | .metadata.name' "$work/im.yaml")"
check "storage.backups empty: the core ApplicationSet keeps its matrix" '["matrix"]' "$(yq -o=json -I=0 '.spec.generators[0] | keys' "$work/core-homelab.yaml")"

# The claims Application of each tier.
im storage-core-homelab -f "$work/storage.yaml"
cv=$(yq -o=json -I=0 '.spec.generators[0].matrix.generators[1].list.elements[0].claimsValues' "$work/storage-core-homelab.yaml")
app=$(eval_template "$work/storage-core-homelab.yaml" "[{\"apps\":[{\"app\":\"vault-operator\",\"enabled\":\"true\"}],\"claimsValues\":$cv}]" \
  | yq ea -o=json -I=0 'select(.spec != null)' -)
check "storage-core-homelab: the Application of the core claims" "homelab-storage-core" "$(jq -r '.metadata.name' <<<"$app")"
check "storage-core-homelab: the chart storage-claims, from the default catalog" \
  "{\"path\":\"argo-cd/apps/storage-claims\",\"repoURL\":\"$GIT\",\"targetRevision\":\"main\"}" "$(jq -cS '.spec.source | del(.helm)' <<<"$app")"
check "storage-core-homelab: release storage-core, into ohmlab-system" "storage-core ohmlab-system" \
  "$(jq -r '.spec.source.helm.releaseName + " " + .spec.destination.namespace' <<<"$app")"
check "storage-core-homelab: the chart gets the claims" "ohmlab-vault-operator-vault" \
  "$(jq -r '.spec.source.helm.values | fromjson | .claims["vault-operator"].vault.bucket' <<<"$app")"
check "storage-core-homelab: and the tier file's apps" '[{"app":"vault-operator","enabled":"true"}]' \
  "$(jq -c '.spec.source.helm.values | fromjson | .apps' <<<"$app")"
im storage-tenant-homelab -f "$work/storage.yaml"
check "storage-tenant-homelab renders, labelled core" "core" "$(yq '.metadata.labels."ohmlab.fr/instance-scope"' "$work/storage-tenant-homelab.yaml")"

# A cluster by its name goes through its argocd-agent: every Application of the
# instance, the claims' included, names the cluster and carries the label the
# principal selects.
# dest <appset-file> <element-json>: name, server and label of the Application.
dest() {
  eval_template "$1" "[$2]" \
    | yq -o=json -I=0 '{"name": .spec.destination.name // "", "server": .spec.destination.server // "", "agent": .metadata.labels["argocd-agent"]}' \
    | jq -r '"\(.name)|\(.server)|\(.agent)"'
}
LOCAL=https://kubernetes.default.svc
EDGE=(-f "$work/storage.yaml" --set destination.name=edge)
for scope in core tenant; do
  im "$scope-homelab" "${EDGE[@]}"
  check "$scope: destination.name sends an app to that cluster, by its name" "edge||true" "$(dest "$work/$scope-homelab.yaml" '{"app":"gitea"}')"
  check "$scope: an entry's own server wins, without the label" "|https://other:6443|false" "$(dest "$work/$scope-homelab.yaml" '{"app":"gitea","destination":{"server":"https://other:6443"}}')"
  check "$scope: an entry's own name wins" "other||true" "$(dest "$work/$scope-homelab.yaml" '{"app":"gitea","destination":{"name":"other"}}')"
  im "storage-$scope-homelab" "${EDGE[@]}"
  check "$scope: the claims go to that cluster too" "edge||true" "$(dest "$work/storage-$scope-homelab.yaml" '{"apps":[],"claimsValues":{}}')"

  im "$scope-homelab" -f "$work/storage.yaml"
  check "$scope: an instance on the hub's own cluster names no cluster" "|$LOCAL|null" "$(dest "$work/$scope-homelab.yaml" '{"app":"gitea"}')"
  im "storage-$scope-homelab" -f "$work/storage.yaml"
  check "$scope: nor do its claims" "|$LOCAL|null" "$(dest "$work/storage-$scope-homelab.yaml" '{"apps":[],"claimsValues":{}}')"
  im "$scope-homelab" -f "$work/storage.yaml" --set destination.server=https://remote:6443
  check "$scope: destination.server works as before" "|https://remote:6443|null" "$(dest "$work/$scope-homelab.yaml" '{"app":"gitea"}')"
  im "storage-$scope-homelab" -f "$work/storage.yaml" --set destination.server=https://remote:6443
  check "$scope: and its claims follow it" "|https://remote:6443|null" "$(dest "$work/storage-$scope-homelab.yaml" '{"apps":[],"claimsValues":{}}')"
done
# Losing the remote, or its entry, must never delete what runs there.
im none "${EDGE[@]}"
check "by name: every ApplicationSet keeps the resources when it goes" "4 true" \
  "$(yq ea -o=json -I=0 '[select(.kind == "ApplicationSet") | .spec.syncPolicy.preserveResourcesOnDeletion]' "$work/im.yaml" | jq -r '"\(length) \(all)"')"
check "by name: no Application carries a finalizer" "0" "$(grep -c '^ *finalizers:' "$work/im.yaml")"
refuse_msg "a cluster given twice is refused" 'destination.name "edge" and destination.server "https://remote:6443": set one' \
  --set destination.name=edge --set destination.server=https://remote:6443

# Storage refuses what it cannot run.
S=(-f "$work/storage.yaml")
refuse_msg "a store of another type is refused" 'storage.stores.rustfs-backups.type "external": only rustfs stores exist so far' "${S[@]}" --set storage.stores.rustfs-backups.type=external
refuse_msg "a store without an endpoint is refused" 'storage.stores.rustfs-backups needs app, namespace, endpoint and size' "${S[@]}" --set storage.stores.rustfs-backups.endpoint=
refuse_msg "an endpoint other than https://<host>:<port> is refused" 'storage.stores.rustfs-backups.endpoint "http://x" must be https://<host>:<port>' "${S[@]}" --set storage.stores.rustfs-backups.endpoint=http://x
refuse_msg "a size that is not a quantity is refused" 'storage.stores.rustfs-backups.size "big" must be a quantity like 50Gi' "${S[@]}" --set storage.stores.rustfs-backups.size=big
refuse_msg "a role naming no store is refused" 'storage.backups "x" is not a store of storage.stores' "${S[@]}" --set storage.backups=x
refuse_msg "a claim role other than backups or data is refused" 'storage.claims.gitea.pg.role "y" is not backups or data' "${S[@]}" --set storage.claims.gitea.pg.role=y
refuse_msg "storage without instance.env is refused" "storage needs instance.env: it is a segment of every record's path" "${S[@]}" --set instance.env=
refuse_msg "storage on an instance reading a hub's Vault is refused" "storage on an instance that reads another instance's Vault (vault.hub) is not supported yet" "${S[@]}" --set vault.hub=platform
refuse_msg "an unknown wiring is refused" 'storage.claims.gitea.pg.wiring "cnpgg" is not cnpg, backup-utils, longhorn or none' "${S[@]}" --set storage.claims.gitea.pg.wiring=cnpgg
refuse_msg "a chart registry as the default catalog is refused" 'storage needs a git or bundle default catalog: defaultCatalog "charts" is a chart registry' \
  "${S[@]}" --set-json "catalogs={\"charts\":\"$REGISTRY\"}" --set defaultCatalog=charts
im storage-core-homelab -f "$work/storage.yaml" --set-json "catalogs=$bundles" --set defaultCatalog=bundle
check "a bundle default catalog gives the claims chart its repository and version" \
  "{\"path\":\"argo-cd/apps/storage-claims\",\"repoURL\":\"$BUNDLE\",\"targetRevision\":\"0.2.0\"}" \
  "$(yq -o=json -I=0 '.spec.template.spec.source | del(.helm)' "$work/storage-core-homelab.yaml" | jq -cS .)"

# A sync that misses another app's API retries while the core apps come up, and
# from the latest revision. The tries end: an operation keeps the chart version
# and the parameters it started with, so one without end would never see a fix.
for as in core tenant storage-core storage-tenant; do
  im "$as-homelab" -f "$work/storage.yaml"
  check "$as-homelab: retries for a while, from the latest revision" \
    '{"backoff":{"duration":"30s","factor":2,"maxDuration":"3m"},"limit":10,"refresh":true}' \
    "$(yq -o=json -I=0 '.spec.template.spec.syncPolicy.retry' "$work/$as-homelab.yaml" | jq -cS .)"
done

# The registry: every cnpg claim's clients name the app's own Postgres cluster.
n=0
for app in $(yq -r '.storage.claims | to_entries[] | select([.value[] | .wiring] | any_c(. == "cnpg")) | .key' "$CHART/values.yaml"); do
  n=$((n + 1))
  check "registry: $app's cnpg clients are its cluster's pods" "$(yq -r '.cnpg.fullnameOverride' "$ROOT/argo-cd/apps/$app/values.yaml")" \
    "$(yq -r ".storage.claims[\"$app\"][] | select(.wiring == \"cnpg\") | .clients[\"cnpg.io/cluster\"]" "$CHART/values.yaml")"
done
check "registry: the 11 Postgres apps back up through cnpg" "11" "$n"

exit "$fail"
