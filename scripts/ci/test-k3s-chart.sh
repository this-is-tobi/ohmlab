#!/usr/bin/env bash
# Tests of the k3s app: the Secret k3s reads its S3 settings from, which the
# etcd claim's record gives, and the VSO identity that writes it in kube-system.
#
#   test-k3s-chart.sh
#
# Needs helm and yq (mikefarah v4). No render is printed.
set -uo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
# shellcheck source=scripts/lib/instances.sh
source "$ROOT/scripts/lib/instances.sh"
CHART="$ROOT/argo-cd/apps/k3s"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

failures=0

if [ -f "$CHART/Chart.lock" ] && [ ! -d "$CHART/charts" ]; then
  helm dependency build "$CHART" >/dev/null || { echo "cannot build the dependencies of $CHART" >&2; exit 1; }
fi
args=()
app_args "$ROOT/argo-cd/instances/_example/values/core/k3s.yaml" || { echo "no manager parameters for k3s" >&2; exit 1; }

# check <label> <expected> <actual>
check() {
  if [ "$3" = "$2" ]; then echo "ok   $1"; else
    echo "FAIL $1"
    echo "     expected: $2"
    echo "     actual:   $3"
    failures=$((failures + 1))
  fi
}

# render [<helm args>...]: the chart with the example instance's values into
# $work/render.yaml, left empty when it does not render.
render() {
  if ! helm template k3s "$CHART" --namespace kube-system "${args[@]}" "$@" >"$work/render.yaml" 2>"$work/err"; then
    : >"$work/render.yaml"
    check "the chart renders${*:+ with $*}" "" "$(grep -m1 Error "$work/err" | cut -c1-200)"
  fi
}

secret='select(.kind == "VaultStaticSecret" and .spec.destination.name == "k3s-etcd-s3")'

# The claim is the manager's: without it there is no Secret to write.
render
check "no claim: no Secret" "" "$(yq ea "$secret | .metadata.name" "$work/render.yaml")"

claim=(
  --set-json 'global={"ohmlab":{"vault":{"mount":"ohmlab","pathPrefix":"platforms/production/core"},"storage":{"etcd":{"enabled":true,"bucket":"ohmlab-k3s-etcd"}}}}'
)
render "${claim[@]}"
check "the claim's record is read at the app's path, on the core mount" 'platforms/production/core/k3s/s3 ohmlab' \
  "$(yq ea "$secret | .spec.path + \" \" + .spec.mount" "$work/render.yaml")"
check "the Secret has the name and the type k3s reads its S3 settings from" 'k3s-etcd-s3 etcd.k3s.cattle.io/s3-config-secret' \
  "$(yq ea "$secret | .spec.destination.name + \" \" + .spec.destination.type" "$work/render.yaml")"
check "the Secret carries k3s's S3 keys, and nothing else" \
  'etcd-s3-access-key etcd-s3-bucket etcd-s3-bucket-lookup-type etcd-s3-endpoint etcd-s3-endpoint-ca etcd-s3-region etcd-s3-retention etcd-s3-secret-key' \
  "$(yq ea "$secret | .spec.destination.transformation.templates | keys | .[]" "$work/render.yaml" | sort | tr '\n' ' ' | sed 's/ $//')"
check "the record's other fields stay out, as does the raw path" '[".*"] true' \
  "$(yq ea -o=json -I=0 "$secret | .spec.destination.transformation.excludes" "$work/render.yaml") $(yq ea "$secret | .spec.destination.transformation.excludeRaw" "$work/render.yaml")"
check "each key of the record is read from the claim's key" '["etcd-s3-access-key","etcd-s3-bucket","etcd-s3-bucket-lookup-type","etcd-s3-endpoint","etcd-s3-endpoint-ca","etcd-s3-region","etcd-s3-secret-key"]' \
  "$(yq ea -o=json -I=0 "$secret | [.spec.destination.transformation.templates | to_entries | .[] | select(.value.text | test(\"Secrets \\\"etcd\\\"\")) | .key] | sort" "$work/render.yaml")"
# VSO evaluates these templates against the record when it writes the Secret;
# helm's tpl has the same functions, so each one is evaluated here against the
# two records an instance can have: the in-cluster store's, and a cloud S3's.
yq ea -o=json -I=0 "$secret | .spec.destination.transformation.templates" "$work/render.yaml" >"$work/templates.json"
mkdir -p "$work/eval/templates"
printf 'apiVersion: v2\nname: eval\nversion: 0.0.0\n' >"$work/eval/Chart.yaml"
cat >"$work/eval/templates/out.yaml" <<'TPL'
{{- range $key, $t := .Values.templates }}
{{ $key }}: {{ tpl $t.text (dict "Secrets" $.Values.secrets) | quote }}
{{- end }}
TPL
# evaluated <record json>: the Secret's keys for that record, as JSON.
evaluated() {
  helm template eval "$work/eval" --set-json "templates=$(cat "$work/templates.json")" --set-json "secrets={\"etcd\":$1}" | yq -o=json -I=0 'sort_keys(..)' -
}
# The instance checks (check-vault-seeds) follow every .Secrets read of an
# enabled app's VaultStaticSecret; an example keeps this app off, so they would
# first meet these templates on an instance that turns it on.
jq -c '[.[].text]' "$work/templates.json" >"$work/texts.json"
jq -n --slurpfile t "$work/texts.json" '[{label: "k3s", secret: "etcdS3", path: "ohmlab/platforms/production/core/k3s/s3", texts: $t[0]}]' >"$work/reads.json"
echo '[]' >"$work/seeds.json"
seeds_out=$("$(dirname "$0")/check-vault-seeds.sh" --reads "$work/reads.json" "$work/seeds.json" hub 2>&1)
check "the instance checks can follow every template, each read being a key of the record" 'ok' "$(printf '%s\n' "$seeds_out" | cut -c1-2)"
incluster='{"accessKey":"AK","secretKey":"SK","endpoint":"https://rustfs-svc.rustfs-backups.svc:9000","region":"us-east-1","bucket":"ohmlab-k3s-etcd","ca":"CA","pathStyle":true}'
check "an in-cluster store: host:port, its CA, path-style addressing" \
  '{"etcd-s3-access-key":"AK","etcd-s3-bucket":"ohmlab-k3s-etcd","etcd-s3-bucket-lookup-type":"path","etcd-s3-endpoint":"rustfs-svc.rustfs-backups.svc:9000","etcd-s3-endpoint-ca":"CA","etcd-s3-region":"us-east-1","etcd-s3-retention":"15","etcd-s3-secret-key":"SK"}' \
  "$(evaluated "$incluster")"
cloud='{"accessKey":"AK","secretKey":"SK","endpoint":"https://s3.fr-par.scw.cloud","region":"fr-par","bucket":"snapshots","ca":"","pathStyle":false}'
check "a cloud S3, straight: its host, no CA (the system roots), virtual-hosted addressing" \
  '{"endpoint":"s3.fr-par.scw.cloud","ca":"","lookup":"dns"}' \
  "$(evaluated "$cloud" | jq -c '{endpoint: .["etcd-s3-endpoint"], ca: .["etcd-s3-endpoint-ca"], lookup: .["etcd-s3-bucket-lookup-type"]}')"
check "a record written by hand, pathStyle as the string false, is virtual-hosted too" 'dns' \
  "$(evaluated '{"endpoint":"https://s3.example.com","pathStyle":"false"}' | jq -r '.["etcd-s3-bucket-lookup-type"]')"
check "a record without pathStyle is addressed by path" 'path' \
  "$(evaluated '{"endpoint":"https://s3.example.com"}' | jq -r '.["etcd-s3-bucket-lookup-type"]')"
check "S3 keeps 5 snapshots per master: the retention counts all of them together" '15' \
  "$(yq ea "$secret | .spec.destination.transformation.templates.etcd-s3-retention.text" "$work/render.yaml")"

# Its own identity in kube-system: Cilium's VSO service account is `vso` there.
check "the app has a service account of its own, which its VaultAuth logs in with" 'k3s-vso k3s k3s-vso' \
  "$(yq ea 'select(.kind == "ServiceAccount") | .metadata.name' "$work/render.yaml") $(yq ea 'select(.kind == "VaultAuth") | .spec.kubernetes.role + " " + .spec.kubernetes.serviceAccount' "$work/render.yaml")"
check "the Secret is written through that VaultAuth" "$(yq ea 'select(.kind == "VaultAuth") | .metadata.name' "$work/render.yaml")" \
  "$(yq ea "$secret | .spec.vaultAuthRef" "$work/render.yaml")"

[ "$failures" -eq 0 ] || { echo "$failures failure(s)"; exit 1; }
