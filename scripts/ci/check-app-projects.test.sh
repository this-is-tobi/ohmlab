#!/usr/bin/env bash
# Decision table for scripts/ci/check-app-projects.sh: hand-written projects
# and Applications (--match), then a throwaway instances directory whose hub
# renders the projects through a fixture chart.
set -uo pipefail

SCRIPT="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/check-app-projects.sh"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
fail=0

IN=https://kubernetes.default.svc
NONPROD=https://nonprod.example.com:6443

# match <label> <expected exit> <text the output must hold> <projects JSON> <apps JSON>
match() {
  local out rc
  printf '%s\n' "$4" >"$work/projects.json"
  printf '%s\n' "$5" >"$work/apps.json"
  out=$("$SCRIPT" --match "$work/projects.json" "$work/apps.json" 2>&1); rc=$?
  if [ "$rc" = "$2" ] && grep -qF -- "$3" <<<"$out"; then echo "ok   $1"; else
    echo "FAIL $1 (exit $rc, want $2, looking for '$3')"; printf '%s\n' "$out" | sed 's/^/     /'; fail=1
  fi
}
# project <name> <server> <namespace> -> one project with one destination
project() { jq -nc --arg n "$1" --arg s "$2" --arg ns "$3" '[{name: $n, destinations: [{server: $s, namespace: $ns}]}]'; }
# app <project> <server> <namespace> -> one Application, id i/tenant/a
app() { jq -nc --arg p "$1" --arg s "$2" --arg ns "$3" '[{id: "i/tenant/a", project: $p, server: $s, namespace: $ns}]'; }

match "an exact server and namespace are allowed" 0 "ok   i/tenant/a" "$(project p "$IN" a)" "$(app p "$IN" a)"
match "a * namespace allows any" 0 "ok   i/tenant/a" "$(project p "$IN" '*')" "$(app p "$IN" a)"
match "dev-* allows dev-gitea" 0 "ok   i/tenant/a" "$(project p "$NONPROD" 'dev-*')" "$(app p "$NONPROD" dev-gitea)"
match "dev-* refuses preprod-gitea" 1 "project p allows no destination $NONPROD preprod-gitea" \
  "$(project p "$NONPROD" 'dev-*')" "$(app p "$NONPROD" preprod-gitea)"
match "another server is refused" 1 "allows no destination $IN a" "$(project p "$NONPROD" '*')" "$(app p "$IN" a)"
match "a * server allows any" 0 "ok   i/tenant/a" "$(project p '*' '*')" "$(app p "$NONPROD" a)"
match "a project that does not exist is refused" 1 "project dev-tenant does not exist" "$(project p "$IN" '*')" "$(app dev-tenant "$IN" a)"
match "a ! destination is reported, as this check does not read it" 1 "starting with !" "$(project p "$IN" '!kube-system')" "$(app p "$IN" a)"
match "a dot in a pattern is a dot" 1 "allows no destination" "$(project p 'https://a.example.com' '*')" "$(app p 'https://aXexample.com' a)"
# A cluster by its name goes through an agent, which gets the projects that name
# it: a project that only lists servers does not reach it.
named() { jq -nc --arg n "$1" --arg d "$2" --arg ns "$3" '[{name: $n, destinations: [{name: $d, namespace: $ns}]}]'; }
match "a cluster by its name is allowed" 0 "ok   i/tenant/a" "$(named p edge a)" "$(app p edge a)"
match "a glob of names allows it" 0 "ok   i/tenant/a" "$(named p 'prod-*' '*')" "$(app p prod-eu a)"
match "another name is refused" 1 "project p allows no destination prod-eu a" "$(named p prod '*')" "$(app p prod-eu a)"
match "another namespace of that cluster is refused" 1 "project p allows no destination edge b" "$(named p edge a)" "$(app p edge b)"
match "a * server does not allow a cluster by its name" 1 "allows no destination edge a: list it by name" "$(project p '*' '*')" "$(app p edge a)"
match "a name does not allow a server" 1 "allows no destination $NONPROD a" "$(named p nonprod '*')" "$(app p "$NONPROD" a)"
match "a ! name is reported" 1 "starting with !" "$(named p '!edge' '*')" "$(app p other a)"
# Argo CD refuses an Application with one source its project does not list.
from() { # from <sourceRepos JSON> <sources JSON>: match's last two arguments, in $projects and $apps
  projects=$(jq -nc --arg s "$IN" --argjson r "$1" '[{name: "p", destinations: [{server: $s, namespace: "*"}], sourceRepos: $r}]')
  apps=$(jq -nc --arg s "$IN" --argjson r "$2" '[{id: "i/tenant/a", project: "p", server: $s, namespace: "a", sources: $r}]')
}
from '["https://git.example/x.git", "oci://r.example/catalog"]' '["https://git.example/x.git", "oci://r.example/catalog"]'
match "sources the project lists are allowed" 0 "ok   i/tenant/a" "$projects" "$apps"
from '["https://git.example/x.git"]' '["https://git.example/x.git", "https://git.example/customer.git"]'
match "a source the project does not list is refused" 1 "project p does not allow the source https://git.example/customer.git" "$projects" "$apps"
from '["https://git.example/X"]' '["https://git.example/x.git"]'
match "the .git suffix and the case do not count" 0 "ok   i/tenant/a" "$projects" "$apps"
from '["*"]' '["https://git.example/x.git"]'
match "a * source allows any" 0 "ok   i/tenant/a" "$projects" "$apps"
from '["https://git.example/*"]' '["https://git.example/x.git"]'
match "a glob of sources allows one level" 0 "ok   i/tenant/a" "$projects" "$apps"
from '["https://git.example/*"]' '["https://git.example/team/x.git"]'
match "a glob of sources stops at a slash" 1 "does not allow the source https://git.example/team/x.git" "$projects" "$apps"
from '["https://git.example/**"]' '["https://git.example/team/x.git"]'
match "a ** crosses slashes" 0 "ok   i/tenant/a" "$projects" "$apps"
from '["*", "!https://git.example/x.git"]' '["https://git.example/x.git"]'
match "a source after ! is refused" 1 "does not allow the source https://git.example/x.git" "$projects" "$apps"
from '[]' '["https://git.example/x.git"]'
match "a project without sources allows none" 1 "does not allow the source https://git.example/x.git" "$projects" "$apps"

# An exit status is taken modulo 256: 256 failures must not read as success.
match "256 failures exit 255" 255 "FAIL i/tenant/a256" "$(project p "$IN" a)" \
  "$(jq -nc --arg s "$IN" '[range(1; 257) | {id: "i/tenant/a\(.)", project: "p", server: $s, namespace: "b"}]')"

# The loop: the projects come from the ohmlab entry of the instance that enables
# it (here a chartPath of a fixture catalog), the Applications from every
# instance's enabled entries.
mkdir -p "$work/cat/argo-cd/apps" "$work/cat/charts/boot/templates"
printf 'apiVersion: v2\nname: boot\nversion: 0.1.0\n' >"$work/cat/charts/boot/Chart.yaml"
cat >"$work/cat/charts/boot/templates/projects.yaml" <<YAML
apiVersion: argoproj.io/v1alpha1
kind: AppProject
metadata: {name: admin-core}
spec:
  sourceRepos: [https://git.example/x.git]
  destinations: [{server: "$IN", namespace: "*"}]
---
apiVersion: argoproj.io/v1alpha1
kind: AppProject
metadata: {name: dev-tenant}
spec:
  sourceRepos: [https://git.example/x.git]
  destinations: [{server: "$NONPROD", namespace: "dev-*"}]
---
apiVersion: argoproj.io/v1alpha1
kind: AppProject
metadata: {name: edge-tenant}
spec:
  sourceRepos: [https://git.example/x.git, https://git.example/edge.git, oci://r.example/catalog, r.example/charts]
  destinations: [{name: edge, namespace: "*"}]
YAML
inst() { # inst <name> <instance.yaml extra> <core apps> <tenant apps>
  local d="$work/repo/argo-cd/instances/$1"
  mkdir -p "$d/values/core" "$d/values/tenant"
  printf 'instance: {name: %s}\nrepoURL: https://git.example/x.git\n%s\n' "$1" "$2" >"$d/instance.yaml"
  printf 'apps:\n%s\n' "$3" >"$d/core.yaml"
  printf 'apps:\n%s\n' "$4" >"$d/tenant.yaml"
}
inst hub "" '- {app: ohmlab, enabled: "true", namespace: argocd-system, chartPath: charts/boot}' ' []'
printf '{}\n' >"$work/repo/argo-cd/instances/hub/values/core/ohmlab.yaml"
inst dev "destination: {server: $NONPROD}
namespacePrefix: dev-
projects: {tenant: dev-tenant}" ' []' '- {app: gitea, enabled: "true"}
- {app: idle, enabled: "false"}'
inst bad "destination: {server: $NONPROD}
namespacePrefix: preprod-
projects: {tenant: dev-tenant}" ' []' '- {app: gitea, enabled: "true"}'
inst edge "destination: {name: edge}
projects: {tenant: edge-tenant}" ' []' '- {app: gitea, enabled: "true"}
- {app: wiki, enabled: "true", destination: {name: other}}'
out=$(APPS_DIR="$work/cat/argo-cd/apps" INSTANCES_DIR="$work/repo/argo-cd/instances" "$SCRIPT" 2>&1); rc=$?
if [ "$rc" = 2 ] && grep -qF 'ok   hub/core/ohmlab' <<<"$out" && grep -qF 'ok   dev/tenant/gitea' <<<"$out" \
  && grep -qF "FAIL bad/tenant/gitea: project dev-tenant allows no destination $NONPROD preprod-gitea" <<<"$out" \
  && grep -qF 'ok   edge/tenant/gitea' <<<"$out" && grep -qF 'FAIL edge/tenant/wiki: project edge-tenant allows no destination other wiki' <<<"$out" \
  && ! grep -qF 'idle' <<<"$out"; then
  echo "ok   each enabled Application of every instance is checked against the projects the hub renders"
else
  echo "FAIL the loop: exit $rc"; printf '%s\n' "$out" | sed 's/^/     /'; fail=1
fi

# Its sources are the repository of its values and its entry's catalog.
sources() { # sources <label> <instance.yaml extra> <tenant app extra> <the line expected>
  inst edge "destination: {name: edge}
projects: {tenant: edge-tenant}
catalogs: {bundle: {repoURL: oci://r.example/catalog, version: 1.0.0}, charts: r.example/charts, other: r.example/other}
$2" ' []' "- {app: gitea, enabled: \"true\"$3}"
  out=$(APPS_DIR="$work/cat/argo-cd/apps" INSTANCES_DIR="$work/repo/argo-cd/instances" "$SCRIPT" 2>&1)
  if grep -qxF -- "$4" <<<"$out"; then echo "ok   $1"; else echo "FAIL $1"; printf '%s\n' "$out" | sed 's/^/     /'; fail=1; fi
}
refused="FAIL edge/tenant/gitea: project edge-tenant does not allow the source"
sources "a repository of values the project lists passes" "valuesRepoURL: https://git.example/edge.git" "" "ok   edge/tenant/gitea"
sources "a repository of values it does not list fails" "valuesRepoURL: https://git.example/new.git" "" "$refused https://git.example/new.git"
sources "the default catalog it lists passes" "defaultCatalog: bundle" "" "ok   edge/tenant/gitea"
sources "the default catalog it does not list fails" "defaultCatalog: other" "" "$refused r.example/other"
sources "an entry's own catalog counts, not the default" "defaultCatalog: other" ", catalog: charts" "ok   edge/tenant/gitea"

# The root manager reads the instance-manager chart from rootManager.repoURL.sources:
# a repository of instances alone, such as a copied example, holds no such chart.
cat >"$work/cat/charts/boot/templates/manager.yaml" <<'YAML'
{{- with .Values.rootManager }}
apiVersion: argoproj.io/v1alpha1
kind: ApplicationSet
metadata: {name: manager}
spec:
  template:
    spec:
      sources:
      - {repoURL: {{ .repoURL.sources | quote }}, path: argo-cd/apps/instance-manager}
      - {repoURL: {{ .repoURL.values | default .repoURL.sources | quote }}, ref: values}
{{- end }}
YAML
manager() { # manager <label> <sources> <FAIL expected: yes|no>
  local got=no
  printf 'rootManager: {repoURL: {sources: %s}}\n' "$2" >"$work/repo/argo-cd/instances/hub/values/core/ohmlab.yaml"
  out=$(APPS_DIR="$work/cat/argo-cd/apps" INSTANCES_DIR="$work/repo/argo-cd/instances" "$SCRIPT" 2>&1)
  grep -qF "FAIL hub/core/ohmlab: the root manager reads argo-cd/apps/instance-manager from $2," <<<"$out" && got=yes
  if [ "$got" = "$3" ]; then echo "ok   $1"; else echo "FAIL $1"; printf '%s\n' "$out" | sed 's/^/     /'; fail=1; fi
}
manager "a root manager reading its chart from the instances' own repository, which holds none, fails" https://git.example/x.git yes
manager "a root manager reading its chart from a catalog bundle passes" oci://ghcr.io/x/catalog no
mkdir -p "$work/repo/argo-cd/apps/instance-manager"
printf 'apiVersion: v2\nname: instance-manager\nversion: 0.1.0\n' >"$work/repo/argo-cd/apps/instance-manager/Chart.yaml"
manager "a repository holding both the instances and the chart passes" https://git.example/x.git no
rm -rf "$work/repo/argo-cd/apps"
rm -rf "$work/repo/argo-cd/instances/hub"
out=$(APPS_DIR="$work/cat/argo-cd/apps" INSTANCES_DIR="$work/repo/argo-cd/instances" "$SCRIPT" 2>&1); rc=$?
if [ "$rc" = 0 ] && grep -qF 'projects not checked: no instance enables the ohmlab app' <<<"$out"; then
  echo "ok   without an instance that enables ohmlab, the projects are not checked"
else
  echo "FAIL no ohmlab: exit $rc"; printf '%s\n' "$out" | sed 's/^/     /'; fail=1
fi

exit "$fail"
