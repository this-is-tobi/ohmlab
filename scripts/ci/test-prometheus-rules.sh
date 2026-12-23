#!/usr/bin/env bash
# Unit-tests the alert rules each chart renders. For every
# <root>/<chart>/tests/prometheusrules.test.yaml (roots: those given, else
# argo-cd/apps and charts), render the chart the
# way production does (the values of a real instance of INSTANCES_DIR first,
# the documented _example as fallback, or the chart's own tests/values.yaml
# when it has one; see scripts/lib/instances.sh),
# keep its PrometheusRule groups, and run promtool.
# Charts render into namespace "test", so rules filtering on the release
# namespace are tested with namespace="test".
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
# shellcheck source=scripts/lib/instances.sh
source "$ROOT/scripts/lib/instances.sh"

[ "$#" -gt 0 ] || set -- argo-cd/apps charts
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failures=0

promtool_in() { # $1 = directory holding rules.yaml and test.yaml, rest = promtool args
  local dir="$1"; shift
  if command -v promtool >/dev/null; then
    (cd "$dir" && promtool "$@")
  else
    docker run --rm -v "$dir:/w" -w /w --entrypoint promtool \
      "quay.io/prometheus/prometheus:${PROMETHEUS_VERSION:-v3.15.0}" "$@"
  fi
}

# values_args <chart dir>: the values to render a chart with. A chart that
# renders nothing until a feature is on (the ohmlab controller is one) brings
# its own in tests/values.yaml; the others are rendered the way production does.
values_args() {
  local vf
  if [ -f "$1/tests/values.yaml" ]; then printf '%s\n' -f "$1/tests/values.yaml"; return; fi
  vf=$(values_file "$(basename "$1")")
  if [ -n "$vf" ] && app_args "$vf"; then printf '%s\n' "${args[@]}"; fi
}

tests=()
for root; do tests+=("$root"/*/tests/prometheusrules.test.yaml); done
for test in "${tests[@]}"; do
  [ -f "$test" ] || continue
  chart=$(dirname "$(dirname "$test")")
  name=$(basename "$chart")
  dir="$work/$name"
  mkdir -p "$dir"
  mapfile -t args < <(values_args "$chart")
  echo "::group::$name"
  # As on a cluster with the Prometheus Operator: charts gate their rules on it.
  if helm template ci "$chart" --namespace test --api-versions monitoring.coreos.com/v1 "${args[@]}" \
      | yq ea '[select(.kind == "PrometheusRule") | .spec.groups[]] | {"groups": .}' >"$dir/rules.yaml" \
    && cp "$test" "$dir/test.yaml" \
    && promtool_in "$dir" check rules rules.yaml \
    && promtool_in "$dir" test rules test.yaml; then
    :
  else
    failures=$((failures + 1))
  fi
  echo "::endgroup::"
done

exit "$failures"
