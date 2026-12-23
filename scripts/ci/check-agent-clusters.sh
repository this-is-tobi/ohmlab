#!/usr/bin/env bash
# Every cluster that goes through an argocd-agent has both of its ends. A
# mistake here shows as Applications that never sync, or that sync to nothing:
# - a cluster an instance names (destination.name) is one the hub declares, in
#   the ohmlab chart's `clusters` with agent: true;
# - an instance that goes by URL goes to a cluster the hub still calls itself
#   (`clusters.<name>.server`), once one of them goes through an agent;
# - exactly one instance runs the argocd-agent app there, and that app carries
#   the cluster's name: the hub knows an agent by the name in its certificate;
# - the agent calls the host the hub's principal has a certificate for;
# - the hub's Vault lets the agent log in and issues its certificate
#   (check-vault-access.sh);
# - the hub's principal is not ahead of the agent there: it refuses any other
#   version than its own, and could then no longer send the update. A remote
#   takes a new version first, and waits for the hub to follow;
# - Argo CD there is within one minor version of the hub's.
# A hub's own side of Vault is check-vault-access.sh's.
#
#   check-agent-clusters.sh <render dir>
#
# <render dir> is render-instance.sh's RENDER_OUT: <instance>/<tier>/<app>.yaml
# and .destination. The hub is the app that renders the AppProjects; without
# one, nothing is checked. Prints `ok   <cluster>: ...` or
# `FAIL <cluster>: ...`, never a render; exits with the number of failures, at
# most 255 (an exit status is taken modulo 256). Needs yq and jq.
set -uo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
# shellcheck source=scripts/lib/instances.sh
source "$ROOT/scripts/lib/instances.sh"
dir="${1:?usage: check-agent-clusters.sh <render dir>}"
dir="${dir%/}"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# Each app with its cluster, and the objects this check reads.
: >"$work/apps.jsonl"
while IFS= read -r file; do
  id="${file#"$dir"/}"
  id="${id%.yaml}"
  read -r cluster namespace <"${file%.yaml}.destination"
  objects='[]'
  if grep -qE 'argocd-agent|^kind: (AppProject|Vault)$' "$file"; then
    objects=$(yq -o=json -I=0 'select(.kind == "AppProject" or .kind == "Vault" or .kind == "VaultPKISecret" or .kind == "VaultStaticSecret" or .kind == "Deployment" or .kind == "StatefulSet")' "$file" \
      | jq -sc 'map({kind, name: .metadata.name, labels: .metadata.labels, container: .spec.template.spec.containers[0]?, commonName: .spec.commonName, secretLabels: .spec.destination.labels?, server: .spec.destination.transformation.templates.server.text?})')
  fi
  jq -nc --arg id "$id" --arg cluster "$cluster" --arg ns "$namespace" --argjson objects "$objects" '{$id, $cluster, $ns, $objects}' >>"$work/apps.jsonl"
done < <(command find "$dir" -mindepth 3 -maxdepth 3 -name '*.yaml' | sort)

# One line per finding: ok, FAIL, or vault <agent app> <namespace> <the hub's
# Vault app>, which check-vault-access.sh answers.
jq -rs '
  def agent_name: "argocd-agent.argoproj-labs.io/agent-name";
  def named: contains("://") | not;
  def object($kind; $name): first(.objects[] | select(.kind == $kind and .name == $name));
  # The version of the workload whose name ends so, from its image: {tag, number: [major, minor, patch], exact: the tag without its v}.
  def version($name): first(.objects[] | select(.container != null and (.name | endswith($name)))
    | .container.image | sub("@.*$"; "") | split(":") | last
    | {tag: ., exact: ltrimstr("v"), number: [(capture("^v?(?<a>[0-9]+)\\.(?<b>[0-9]+)(\\.(?<c>[0-9]+))?") // {}) | .a, .b, .c | tonumber? // 0]}) // null;
  def owners: if length == 2 then "\(.[0]) and \(.[1])" else join(", ") end;
  . as $apps
  | (first($apps[] | select(any(.objects[]; .kind == "AppProject"))) // null) as $hub
  | [$apps[] | . as $app | (object("Deployment"; "argocd-agent-agent") // empty) | {name: .labels[agent_name], host: (.container.env | map(select(.name == "ARGOCD_AGENT_REMOTE_SERVER")) | first.value), app: $app}] as $agents
  | [$apps[] | select(.cluster | named)] as $there
  | if $hub == null then "ok\tagent clusters not checked: no instance enables the ohmlab app"
    else
      [$hub.objects[] | select(.kind == "VaultPKISecret") | .secretLabels[agent_name]? // empty] as $declared
      | ($hub | version("argocd-agent-principal")) as $principal
      | (($there | map(.cluster)) + $declared + ($agents | map(.name)) | unique) as $clusters
      | if $clusters == [] then "ok\tno cluster goes through an agent" else empty end,
        ($clusters[] as $c
         | [$there[] | select(.cluster == $c)] as $users
         | [$agents[] | select(.name == $c)] as $mine
         | [ (if $declared | index($c) then empty
              else "\(($users + ($mine | map(.app)))[0].id) goes there, and no hub declares it (clusters.\($c).agent: true)" end),
             (if ($mine | length) > 1 then "two agents, \($mine | map(.app.id) | owners): the hub knows one per cluster"
              elif $mine == [] and $users != [] and ($declared | index($c)) then "no instance enables argocd-agent there, so nothing applies what the hub sends"
              else empty end),
             ($mine[] | select(.app.cluster != $c) | "its agent \(.app.id) goes to \(.app.cluster): its instance needs destination.name \($c)"),
             ($mine[] | (first($hub.objects[] | select(.kind == "VaultPKISecret" and .name == "argocd-agent-principal-tls") | .commonName) // null) as $host
              | select($host != null and .host != $host) | "its agent calls \(.host), and the hub'"'"'s principal is \($host)"),
             ($mine[] | .app | version("argocd-agent-agent") as $there | select($there != null and $principal != null and ($there.number < $principal.number or ($there.number == $principal.number and $there.exact != $principal.exact)))
              | "the hub'"'"'s \($principal.tag) refuses its agent \($there.tag), and can then not send it the update: keep agentPrincipal.image.tag at \($there.tag) until the agent has moved"),
             ($mine[] | .app | version("application-controller") as $there | ($hub | version("application-controller")) as $here
              | select($there != null and $here != null and ($there.number[0] != $here.number[0] or ($there.number[1] - $here.number[1] | fabs) > 1))
              | "Argo CD \($there.tag) there is more than one minor version from the hub'"'"'s \($here.tag)")
           ] as $wrong
         | if $wrong != [] then $wrong[] | "FAIL\t\($c)\t\(.)"
           elif $mine == [] then "ok\t\($c)\t\($hub.id) declares it, no instance goes there yet"
           else "ok\t\($c)\t\($hub.id) declares it, \($mine[0].app.id) is its agent"
             + ($mine[0].app | version("argocd-agent-agent") as $there | if $there != null and $principal != null and $there.number > $principal.number
                then ", disconnected until the hub follows from \($principal.tag) to \($there.tag)" else "" end) end,
           # An agent whose certificate is placed by hand asks Vault for none.
           ($mine[] | .app | select(object("VaultPKISecret"; "argocd-agent-client-tls"))
            | (first($apps[] | select(.cluster == $hub.cluster and any(.objects[]; .kind == "Vault"))) // null) as $vault
            | if $vault == null then "FAIL\t\($c)\tits agent asks the hub'"'"'s Vault for a certificate, and no instance runs one on the hub'"'"'s cluster"
              else "vault\t\($c)\t\(.id)\t\(.ns)\t\($vault.id)" end)),
        # A cluster that moved to an agent has no cluster Secret for its URL any more.
        (if $declared == [] then empty else
          [$hub.objects[] | select(.kind == "VaultStaticSecret" and .secretLabels["argocd.argoproj.io/secret-type"]? == "cluster") | .server // empty | rtrimstr("/")] as $called
          | [$apps[] | select((.cluster | named | not) and (.id as $id | any($agents[]; .app.id == $id) | not))] | group_by(.cluster)[]
          | (.[0].cluster | rtrimstr("/")) as $url | select($url != "https://kubernetes.default.svc" and ($called | index($url) | not))
          | "FAIL\t\($url)\t\(.[0].id) goes there by URL, and the hub declares no cluster with it (clusters.<name>.server): with agent: true, its instance needs destination.name \"<name>\"" end)
    end' "$work/apps.jsonl" >"$work/lines" || { echo "FAIL cannot read the objects of $dir"; exit 1; }

: >"$work/out"
while IFS=$'\t' read -r verdict cluster text namespace vault; do
  case "$verdict" in
    vault)
      vault_description <"$dir/$vault.yaml" >"$work/vault.json"
      "$ROOT/scripts/ci/check-vault-access.sh" --stdin "$cluster" "$namespace" "$work/vault.json" <"$dir/$text.yaml" | sed 's/^/FAIL /' >>"$work/out" ;;
    *) printf '%-4s %s\n' "$verdict" "$cluster${text:+: $text}" >>"$work/out" ;;
  esac
done <"$work/lines"

# A cluster with a failure is not ok.
awk '$1 == "FAIL" {bad[$2] = 1} {line[NR] = $0} END {for (i = 1; i <= NR; i++) {split(line[i], w, " "); if (w[1] != "ok" || !(w[2] in bad)) print line[i]}}' "$work/out"
failures=$(grep -c '^FAIL' "$work/out")
exit $((failures > 255 ? 255 : failures))
