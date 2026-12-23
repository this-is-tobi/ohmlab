#!/usr/bin/env bash
# Every alert this repository defines says what to do: its runbook_url leads to
# a section of docs/11-alerts.md that bears its name, and a dashboard_uid is the
# one of a dashboard of the repository. A section of an alert that no longer
# exists fails too. The rules are read from the templates, not from a render,
# which leaves out what an instance does not turn on.
#
#   check-alert-runbooks.sh [<root>]
#
# Prints one FAIL line per problem, else one ok line; exits with the number of
# problems, at most 255.
set -uo pipefail

root="${1:-$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)}"
cd "$root" || exit 1
page=docs/11-alerts.md
base="https://github.com/this-is-tobi/ohmlab/blob/main/$page"
failures=0
fail() { echo "FAIL $1"; failures=$((failures + 1)); }

# alert, its runbook_url and its dashboard_uid ("-" when missing), one per line.
alerts() {
  awk '
    function flush() { if (name != "") print name, (url == "" ? "-" : url), (uid == "" ? "-" : uid); name = url = uid = "" }
    /^[[:space:]]*- alert:/ { flush(); name = $3; next }
    /^[[:space:]]*runbook_url:/ { url = $2 }
    /^[[:space:]]*dashboard_uid:/ { uid = $2 }
    END { flush() }' "$1"
}

uids=$(find argo-cd charts -path '*dashboards/*.json' -not -path '*/charts/*/charts/*' -exec jq -r '.uid // empty' {} + 2>/dev/null)
sections=$(sed -n 's/^### //p' "$page" 2>/dev/null)
defined=""
count=0
for f in argo-cd/apps/*/templates/prometheusrule*.yaml charts/*/templates/prometheusrule*.yaml; do
  [ -f "$f" ] || continue
  while read -r name url uid; do
    count=$((count + 1))
    defined+="$name"$'\n'
    want="$base#$(tr '[:upper:]' '[:lower:]' <<<"$name")"
    [ "$url" = "$want" ] || fail "$f: $name: its runbook_url is $url, not $want"
    grep -qxF -- "$name" <<<"$sections" || fail "$f: $name has no section in $page"
    [ "$uid" = - ] || grep -qxF -- "$uid" <<<"$uids" || fail "$f: $name: no dashboard of the repository has the uid $uid"
  done < <(alerts "$f")
done
while IFS= read -r section; do
  [ -z "$section" ] || grep -qxF -- "$section" <<<"$defined" || fail "$page: no alert is called $section"
done <<<"$sections"

[ "$failures" -gt 0 ] || echo "ok   $count alert(s) lead to their section of $page"
exit "$((failures > 255 ? 255 : failures))"
