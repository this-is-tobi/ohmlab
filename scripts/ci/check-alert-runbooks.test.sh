#!/usr/bin/env bash
# Decision table for scripts/ci/check-alert-runbooks.sh on a hand-written tree.
set -uo pipefail

SCRIPT="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/check-alert-runbooks.sh"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
fail=0
URL=https://github.com/this-is-tobi/ohmlab/blob/main/docs/11-alerts.md

# check <label> <expected exit> <text the output must hold> <annotations of alert AppDown> <sections of the page>
check() {
  local out rc
  rm -rf "${work:?}/root"
  mkdir -p "$work/root/docs" "$work/root/argo-cd/apps/app/templates" "$work/root/argo-cd/apps/app/dashboards"
  printf '{"uid": "app"}\n' >"$work/root/argo-cd/apps/app/dashboards/app.json"
  printf '# Alerts\n\n%s\n' "$5" >"$work/root/docs/11-alerts.md"
  {
    printf 'spec:\n  groups:\n  - name: app\n    rules:\n    - alert: AppDown\n      annotations:\n        summary: s\n'
    printf '%s\n' "$4"
  } >"$work/root/argo-cd/apps/app/templates/prometheusrule.yaml"
  out=$("$SCRIPT" "$work/root" 2>&1); rc=$?
  if [ "$rc" = "$2" ] && grep -qF -- "$3" <<<"$out"; then echo "ok   $1"; else
    echo "FAIL $1 (exit $rc, want $2, looking for '$3')"; printf '%s\n' "$out" | sed 's/^/     /'; fail=1
  fi
}

runbook="        runbook_url: $URL#appdown"
check "an alert that leads to its section passes" 0 "ok   1 alert(s)" "$runbook" "### AppDown"
check "one without a runbook fails" 1 "AppDown: its runbook_url is -" "" "### AppDown"
check "one that leads to another section fails" 1 "not $URL#appdown" "        runbook_url: $URL#other" "### AppDown"
check "one whose section does not exist fails" 1 "AppDown has no section" "$runbook" "Some text"
check "a section of no alert fails" 1 "no alert is called Gone" "$runbook" "$(printf '### AppDown\n\n### Gone\n')"
check "a dashboard of the repository passes" 0 "ok   " "$(printf '%s\n        dashboard_uid: app' "$runbook")" "### AppDown"
check "a dashboard nobody has fails" 1 "no dashboard of the repository has the uid nope" "$(printf '%s\n        dashboard_uid: nope' "$runbook")" "### AppDown"

# An alert of a chart outside the apps counts as well.
mkdir -p "$work/root/charts/hub/templates"
printf 'spec:\n  groups:\n  - name: hub\n    rules:\n    - alert: HubDown\n      annotations:\n        summary: s\n' >"$work/root/charts/hub/templates/prometheusrule.yaml"
if grep -q "HubDown: its runbook_url is -" <<<"$("$SCRIPT" "$work/root" 2>&1)"; then echo "ok   a chart outside the apps is read"; else echo "FAIL a chart outside the apps is read"; fail=1; fi

exit "$fail"
