#!/usr/bin/env bash
# Tests of the longhorn app's volume backups: the default BackupTarget the
# app renders from backups.target, and the Secret of the volumes claim's key
# that the target names.
#
#   test-longhorn-chart.sh
#
# Needs helm and yq (mikefarah v4). No render is printed.
set -uo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
# shellcheck source=scripts/lib/instances.sh
source "$ROOT/scripts/lib/instances.sh"
CHART="$ROOT/argo-cd/apps/longhorn"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

failures=0

if [ -f "$CHART/Chart.lock" ] && [ ! -d "$CHART/charts" ]; then
  helm dependency build "$CHART" >/dev/null || { echo "cannot build the dependencies of $CHART" >&2; exit 1; }
fi
args=()
app_args "$ROOT/argo-cd/instances/_example/values/core/longhorn.yaml" || { echo "no manager parameters for longhorn" >&2; exit 1; }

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
  if ! helm template longhorn "$CHART" --namespace longhorn-system "${args[@]}" "$@" >"$work/render.yaml" 2>"$work/err"; then
    : >"$work/render.yaml"
    check "the chart renders${*:+ with $*}" "" "$(grep -m1 Error "$work/err" | cut -c1-200)"
  fi
}

# of <kind> <name> <yq expression>: a field of the object, "" when it is absent.
of() {
  yq ea "select(.kind == \"$1\" and .metadata.name == \"$2\") | $3 // \"\"" "$work/render.yaml"
}

# Without a target there is nowhere to back up to: no BackupTarget, no Secret,
# no alert on backups.
render
check "no target: no BackupTarget" "" "$(yq ea 'select(.kind == "BackupTarget") | .metadata.name' "$work/render.yaml")"
check "no target: no Secret for the volumes claim" "" "$(yq ea 'select(.kind == "VaultStaticSecret" and .spec.destination.name == "longhorn-s3") | .metadata.name' "$work/render.yaml")"
check "no target: no backup alert" "" "$(yq ea 'select(.kind == "PrometheusRule") | .spec.groups[].rules[].alert | select(test("Backup"))' "$work/render.yaml")"

# The manager's wiring of the claim: the target and the claim's own values.
claim=(
  --set 'backups.target.url=s3://ohmlab-longhorn-volumes@us-east-1/'
  --set 'backups.target.credentialSecret=longhorn-s3'
  --set-json 'global={"ohmlab":{"vault":{"mount":"ohmlab","pathPrefix":"platforms/production/core"},"storage":{"volumes":{"enabled":true,"bucket":"ohmlab-longhorn-volumes"}}}}'
)
render "${claim[@]}"
check "the default BackupTarget names the bucket and the Secret" \
  '{"backupTargetURL":"s3://ohmlab-longhorn-volumes@us-east-1/","credentialSecret":"longhorn-s3"}' \
  "$(yq ea -o=json -I=0 'select(.kind == "BackupTarget" and .metadata.name == "default") | .spec' "$work/render.yaml")"
check "the BackupTarget is in the release namespace and survives a prune" 'longhorn-system Prune=false' \
  "$(of BackupTarget default '.metadata.namespace') $(of BackupTarget default '.metadata.annotations["argocd.argoproj.io/sync-options"]')"
check "with a target: an alert on the target and one on stale backups" 'OhmlabLonghornBackupStale OhmlabLonghornBackupTargetUnavailable' \
  "$(yq ea 'select(.kind == "PrometheusRule") | .spec.groups[].rules[].alert' "$work/render.yaml" | sort | tr '\n' ' ' | sed 's/ $//')"
render "${claim[@]}" --set 'monitoring.prometheusRule.enabled=false'
check "the alerts can be turned off" "" "$(yq ea 'select(.kind == "PrometheusRule") | .metadata.name' "$work/render.yaml")"
render "${claim[@]}" --set 'backups.target.pollInterval=10m'
check "a poll interval is passed on" '10m' "$(of BackupTarget default '.spec.pollInterval')"

check "the claim's record becomes Longhorn's S3 keys in the Secret the target names" \
  'longhorn-s3 platforms/production/core/longhorn/s3 ohmlab' \
  "$(yq ea 'select(.kind == "VaultStaticSecret" and .spec.destination.name == "longhorn-s3") | .spec.destination.name + " " + .spec.path + " " + .spec.mount' "$work/render.yaml")"
check "the Secret carries the four keys Longhorn reads, and nothing else" \
  'AWS_ACCESS_KEY_ID AWS_CERT AWS_ENDPOINTS AWS_SECRET_ACCESS_KEY' \
  "$(yq ea 'select(.kind == "VaultStaticSecret" and .spec.destination.name == "longhorn-s3") | .spec.destination.transformation.templates | keys | .[]' "$work/render.yaml" | sort | tr '\n' ' ' | sed 's/ $//')"
check "every key of the Secret reads the claim's key of its record" '0' \
  "$(yq ea 'select(.kind == "VaultStaticSecret" and .spec.destination.name == "longhorn-s3") | [.spec.destination.transformation.templates[].text | select(test("Secrets \"volumes\"") | not)] | length' "$work/render.yaml")"
check "the Secret leaves out the record's other fields" '[".*"]' \
  "$(yq ea -o=json -I=0 'select(.kind == "VaultStaticSecret" and .spec.destination.name == "longhorn-s3") | .spec.destination.transformation.excludes' "$work/render.yaml")"

# A target the instance keeps for itself (an NFS share, a store of its own):
# the app renders it and no Secret, which is the instance's to give.
render --set 'backups.target.url=nfs://nas.example:/backups' --set 'backups.target.credentialSecret='
check "a target of the instance's own gets no Secret from the claim" "" \
  "$(yq ea 'select(.kind == "VaultStaticSecret" and .spec.destination.name == "longhorn-s3") | .metadata.name' "$work/render.yaml")"
check "a target without a Secret has none in its spec" 'nfs://nas.example:/backups ' \
  "$(yq ea 'select(.kind == "BackupTarget") | .spec.backupTargetURL + " " + (.spec.credentialSecret // "")' "$work/render.yaml")"

exit "$failures"
