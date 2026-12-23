#!/usr/bin/env bash
# Tests of the messages Alertmanager sends to Mattermost: renders the
# prometheus-stack chart, checks the Alertmanager configuration, then renders the
# message of sample alerts with amtool. A template that fails to render is an
# alert nobody receives, so the samples also cover alerts with next to no label.
#
#   test-alert-messages.sh
#
# Needs helm, yq (mikefarah v4), jq and docker: amtool comes from the image the
# chart deploys.
set -uo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
# shellcheck source=scripts/lib/instances.sh
source "$ROOT/scripts/lib/instances.sh"
CHART="$ROOT/argo-cd/apps/prometheus-stack"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
chmod 755 "$work"

failures=0

# check <label> <expected> <actual>
check() {
  if [ "$3" = "$2" ]; then echo "ok   $1"; else
    echo "FAIL $1"; echo "     expected: $2"; echo "     actual:   $3"; failures=$((failures + 1))
  fi
}

# has <label> <text> <actual>, hasnt <label> <text> <actual>
has() { if [[ "$3" == *"$2"* ]]; then check "$1" "" ""; else check "$1" "a text with: $2" "$3"; fi; }
hasnt() { if [[ "$3" == *"$2"* ]]; then check "$1" "a text without: $2" "$3"; else check "$1" "" ""; fi; }

if [ -f "$CHART/Chart.lock" ] && [ ! -d "$CHART/charts" ]; then
  helm dependency build "$CHART" >/dev/null || { echo "cannot build the dependencies of $CHART" >&2; exit 1; }
fi
args=()
app_args "$ROOT/argo-cd/instances/_example/values/core/prometheus-stack.yaml" || { echo "no manager parameters for prometheus-stack" >&2; exit 1; }

# amtool_in <args>...: amtool with $work as its directory.
amtool_in() {
  docker run --rm -v "$work:/w:ro" -w /w --entrypoint /bin/amtool "$image" "$@"
}

# chart <dir> [<helm args>...]: the configuration and the templates the chart
# gives Alertmanager, in $work/<dir>.
chart() {
  local dir="$work/$1"
  shift
  mkdir -p "$dir"
  helm template prometheus-stack "$CHART" --namespace prometheus-stack "${args[@]}" "$@" >"$dir/render.yaml" 2>"$work/err" \
    || { check "the chart renders" "" "$(grep -m1 Error "$work/err" | cut -c1-200)"; return; }
  yq ea 'select(.kind == "Secret" and .metadata.name == "alertmanager-*").data["alertmanager.yaml"] // "" | @base64d' "$dir/render.yaml" >"$dir/alertmanager.yaml"
  yq ea 'select(.kind == "ConfigMap" and .metadata.name == "alertmanager-messages").data["mattermost.tmpl"] // ""' "$dir/render.yaml" >"$dir/mattermost.tmpl"
}

# message <dir> <title|text|color|card> <alerts JSON>: that part of the message,
# as the receiver of the chart's own configuration asks for it.
message() {
  local field=".$2" data
  [ "$2" = card ] && field=.props.card
  data=$(mktemp "$work/data.XXXXXX")
  jq '. as $alerts
    | def common(f): reduce .[] as $a (null; if . == null then ($a | f) else with_entries(select(.value == ($a | f)[.key])) end) // {};
    {receiver: "mattermost", externalURL: "http://alertmanager:9093",
     status: (if any(.[]; .status == "firing") then "firing" else "resolved" end), alerts: $alerts,
     groupLabels: (common(.labels) | with_entries(select(.key == "alertname" or .key == "namespace"))),
     commonLabels: common(.labels), commonAnnotations: common(.annotations)}' <<<"$3" >"$data"
  chmod 644 "$data"
  amtool_in template render --template.glob="$1/*.tmpl" --template.type=text --template.data="$(basename "$data")" \
    --template.text="$(yq ".receivers[] | select(.name == \"mattermost\").mattermost_configs[0]$field" "$work/$1/alertmanager.yaml")" 2>&1
}

# alert <labels JSON> [<annotations JSON>] [<more JSON>]: one firing alert.
alert() {
  jq -cn --argjson l "$1" --argjson a "${2:-null}" --argjson more "${3:-null}" \
    '{status: "firing", labels: $l, annotations: ($a // {summary: "Something is wrong.", description: "It has been for 15 minutes."}),
      startsAt: "2026-01-15T22:24:00Z", endsAt: "0001-01-01T00:00:00Z",
      generatorURL: "http://prometheus:9090/graph?g0.expr=up%7Bjob%3D%22a%22%7D+%3E+2&g0.tab=1"} + ($more // {})'
}

# Loki renders only with a storage to write to.
cat >"$work/loki.yaml" <<'EOF'
lokiStack: {enabled: true}
loki:
  loki:
    storage: {type: filesystem}
    schemaConfig: {configs: [{from: "2024-01-01", store: tsdb, object_store: filesystem, schema: v13, index: {prefix: index_, period: 24h}}]}
  singleBinary: {replicas: 1}
  write: {replicas: 0}
  read: {replicas: 0}
  backend: {replicas: 0}
EOF
chart on -f "$work/loki.yaml"
image=$(yq ea 'select(.kind == "Alertmanager").spec.image' "$work/on/render.yaml")
docker pull --quiet "$image" >/dev/null || { echo "cannot pull $image" >&2; exit 1; }
chart no-loki
chart no-grafana --set kube-prometheus-stack.grafana.enabled=false

echo "== configuration"
check "Alertmanager accepts the configuration" 0 "$(amtool_in check-config on/alertmanager.yaml >"$work/out" 2>&1; echo $?)"
check "alerts go to Mattermost's own receiver, resolved ones too" "alerts true /etc/alertmanager/secrets/alertmanager-mattermost/webhookUrl" \
  "$(yq '.receivers[] | select(.name == "mattermost").mattermost_configs[0] | .channel + " " + (.send_resolved | tostring) + " " + .webhook_url_file' "$work/on/alertmanager.yaml")"
check "Alertmanager mounts the templates its configuration names" "/etc/alertmanager/configmaps/alertmanager-messages/*.tmpl alertmanager-messages" \
  "$(yq '.templates[] | select(contains("configmaps"))' "$work/on/alertmanager.yaml") $(yq ea 'select(.kind == "Alertmanager").spec.configMaps | join(",")' "$work/on/render.yaml")"
check "node-exporter's metrics carry the node's name" "__meta_kubernetes_pod_node_name node" \
  "$(yq ea 'select(.kind == "ServiceMonitor" and .metadata.name == "*node-exporter").spec.endpoints[0].relabelings[] | select(.targetLabel == "node") | .sourceLabels[0] + " " + .targetLabel' "$work/on/render.yaml")"

echo "== one alert on a node"
node=$(alert '{"alertname":"NodeSystemSaturation","severity":"warning","namespace":"prometheus-stack","job":"node-exporter","node":"worker-1","instance":"192.0.2.7:9100","pod":"node-exporter-rkk66","container":"node-exporter","endpoint":"http-metrics","service":"node-exporter","prometheus":"prometheus-stack/prometheus"}' \
  '{"summary":"System saturated, load per core is very high.","description":"Load per core has been above 2.\nIt is at 4.72.\n","runbook_url":"https://runbooks.example.com/nodesystemsaturation"}')
text=$(message on text "[$node]")
check "the title says how bad and what" "🟠 Warning: System saturated, load per core is very high" "$(message on title "[$node]")"
check "a warning is orange" "#f2a33a" "$(message on color "[$node]")"
has "the text is the rule's description" $'Load per core has been above 2.\nIt is at 4.72.' "$text"
has "it names the node, and since when in local time" '**Where** `worker-1` · **Since** 15 Jan 23:24' "$text"
hasnt "not the exporter's pod" "rkk66" "$text"
has "a link to the node's dashboard" "[Dashboard](https://monitoring.example.com/d/k8s_views_nodes?var-node=worker-1)" "$text"
has "a link to the runbook" "[Runbook](https://runbooks.example.com/nodesystemsaturation)" "$text"
hasnt "no link to the logs: a node's are not collected" "[Logs]" "$text"
has "a link that silences this alert on this node" "[Silence](https://monitoring.example.com/alerting/silence/new?alertmanager=Alertmanager&matcher=alertname%3DNodeSystemSaturation&matcher=namespace%3Dprometheus-stack&matcher=node%3Dworker-1)" "$text"
panes=$(grep -o 'panes=[^)]*' <<<"$text" | head -1 | cut -d= -f2-)
panes=$(python3 -c 'import sys, urllib.parse; print(urllib.parse.unquote_plus(sys.argv[1]))' "$panes")
check "a graph of the rule's expression, from an hour before the alert" 'up{job="a"} > 2 prometheus 1768512240000 now' \
  "$(jq -r '.a | [.queries[0].expr, .datasource, .range.from, .range.to] | join(" ")' <<<"$panes" 2>&1)"
card=$(message on card "[$node]")
has "the side panel has every label" '| instance | `192.0.2.7:9100` |' "$card"
has "and the expression" 'up{job="a"} > 2' "$card"

echo "== one alert on a pod"
pod=$(alert '{"alertname":"KubePodCrashLooping","severity":"critical","namespace":"shop","pod":"api-0","container":"api","job":"kube-state-metrics","instance":"10.0.0.9:8080"}' \
  '{"summary":"Pod is crash looping.","description":"Pod shop/api-0 is crash looping."}')
text=$(message on text "[$pod]")
check "a critical alert says so" "🔴 Critical: Pod is crash looping" "$(message on title "[$pod]")"
check "in red" "#d24b4e" "$(message on color "[$pod]")"
has "it names the pod" '**Where** `shop/api-0 (api)`' "$text"
has "a link to the pod's dashboard" "/d/k8s_views_pods?var-namespace=shop&var-pod=api-0)" "$text"
has "a link to the pod's logs" "[Logs](https://monitoring.example.com/explore?" "$text"
has "of that pod only" "$(python3 -c 'import urllib.parse, json; print(urllib.parse.quote_plus(json.dumps("{namespace=\"shop\", pod=\"api-0\"}")))')" "$text"
hasnt "no link to a runbook it does not have" "[Runbook]" "$text"
hasnt "without Loki, no link to logs" "[Logs]" "$(message no-loki text "[$pod]")"

echo "== other alerts"
own=$(alert '{"alertname":"OhmlabStoreFull","severity":"critical","namespace":"ohmlab-system"}' \
  '{"summary":"A store is full","description":"d","dashboard_uid":"ohmlab-controller"}')
has "a rule that names its dashboard links to it" "[Dashboard](https://monitoring.example.com/d/ohmlab-controller)" "$(message on text "[$own]")"
for kind in deployment statefulset daemonset cronjob job_name persistentvolumeclaim horizontalpodautoscaler; do
  one=$(alert "$(jq -cn --arg k "$kind" '{alertname: "A", severity: "warning", namespace: "shop", ($k): "thing"}')")
  has "an alert on a $kind names it" '`shop/thing`' "$(message on text "[$one]")"
done
kubelet=$(alert '{"alertname":"KubeNodeNotReady","severity":"warning","namespace":"prometheus-stack","job":"kube-state-metrics","node":"worker-1"}')
has "an alert on a node names it without the namespace of who saw it" '**Where** `worker-1` ·' "$(message on text "[$kubelet]")"
full=$(alert '{"alertname":"NodeFilesystemAlmostOutOfSpace","severity":"warning","job":"node-exporter","instance":"192.0.2.7:9100","mountpoint":"/var","device":"/dev/sda1"}')
has "without a node's name, its address, and the disk" '`192.0.2.7:9100 /var`' "$(message on text "[$full]")"
bare=$(alert '{"alertname":"Bare"}' '{}' '{"generatorURL":""}')
check "an alert with no label, text or link still makes a message" "🔵 Info: Bare" "$(message on title "[$bare]")"
hasnt "which holds no template error" "rror" "$(message on text "[$bare]")$(message on card "[$bare]")"
hasnt "and no empty value" "<no value>" "$(message on text "[$bare]")$(message on card "[$bare]")"
odd=$(alert '{"alertname":"Odd","severity":"warning","namespace":"a|b","pod":"x&y=z)"}' '{"summary":"s","description":"one | two\nthree"}')
has "a link escapes what a label holds" "matcher=pod%3Dx%26y%3Dz%29" "$(message on text "[$odd]")"

mixin=$(alert '{"alertname":"KubePodNotReady","severity":"warning","namespace":"shop","pod":"api-0"}' '{"summary":"s","description":"Pod shop/api-0 has not been ready for 15 minutes on cluster ."}')
has "with a single cluster, no sentence stops at its missing name" $'for 15 minutes.\n' "$(message on text "[$mixin]")"
has "in a table neither" 'for 15 minutes. |' "$(message on text "[$mixin,$pod]")"
has "nor in the side panel" $'for 15 minutes.\n' "$(message on card "[$mixin]")"
named=$(jq -c '.annotations.description = "Not ready on cluster prod."' <<<"$mixin")
has "a cluster with a name keeps it" "Not ready on cluster prod." "$(message on text "[$named]")"

echo "== several alerts"
two=$(jq -cn --argjson a "$pod" --argjson b "$odd" '[$a, ($b | .labels.alertname = "KubePodCrashLooping")]')
text=$(message on text "$two")
check "different summaries: the title is the alert's name, with the count and the worst severity" "🔴 Critical: KubePodCrashLooping (2)" "$(message on title "$two")"
has "one row each" $'| Where | Since | Details |\n|:--|:--|:--|\n| `shop/api-0 (api)` | 15 Jan 23:24 | Pod shop/api-0 is crash looping. |' "$text"
has "a row stays a row" '| one \| two three |' "$text"
many=$(jq -cn --argjson a "$pod" '[range(14) as $i | $a | .labels.pod = "api-\($i)"]')
text=$(message on text "$many")
check "ten rows at most" 10 "$(grep -c '^| `shop/api-' <<<"$text")"
has "and how many more" "…and 4 more" "$text"
has "the dashboard is the namespace's" "/d/k8s_views_ns?var-namespace=shop)" "$text"
has "and so are the logs" "$(python3 -c 'import urllib.parse, json; print(urllib.parse.quote_plus(json.dumps("{namespace=\"shop\"}")))')" "$text"
has "the silence covers them all" "matcher=alertname%3DKubePodCrashLooping&matcher=namespace%3Dshop)" "$text"
hasnt "not a single pod" "matcher=pod" "$text"

echo "== resolved alerts"
done_node=$(jq -c '.status = "resolved" | .endsAt = "2026-01-15T22:29:00Z"' <<<"$node")
check "the title says it is over" "✅ Resolved: System saturated, load per core is very high" "$(message on title "[$done_node]")"
check "in green" "#3db887" "$(message on color "[$done_node]")"
check "one line: where, when and how long" '`worker-1` · 15 Jan 23:24 to 23:29 (5m 0s)' "$(message on text "[$done_node]" | sed '/^$/d')"
mixed=$(jq -cn --argjson a "$node" --argjson b "$done_node" '[$a, ($b | .labels.node = "worker-2")]')
text=$(message on text "$mixed")
check "some still firing: the title counts these" "🟠 Warning: System saturated, load per core is very high" "$(message on title "$mixed")"
has "the text lists what is over" '✅ `worker-2` · 15 Jan 23:24 to 23:29 (5m 0s)' "$text"

echo "== without Grafana"
text=$(message no-grafana text "[$node]")
has "the runbook is still there" "[Runbook](https://runbooks.example.com/nodesystemsaturation)" "$text"
hasnt "no link to a Grafana that does not run" "/explore" "$text"
hasnt "nor a silence" "[Silence]" "$text"

exit "$((failures > 0))"
