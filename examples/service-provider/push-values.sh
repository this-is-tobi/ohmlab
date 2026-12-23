#!/usr/bin/env bash
# Copies each customer's values to the repository its own cluster reads
# (valuesRepoURL in its instance.yaml). Run it from the CI on every push to the
# main branch, with git credentials that can push there. This repository stays
# the source: a change made in a copy is lost. Needs git and yq.
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")"
revision=$(git rev-parse --short HEAD)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

for file in argo-cd/instances/*/instance.yaml; do
  url=$(yq '.valuesRepoURL // ""' "$file")
  [ -n "$url" ] || continue
  branch=$(yq '.targetRevision // "main"' "$file")
  instance=$(dirname "$file")
  copy="$work/$(basename "$instance")"
  git clone -q "$url" "$copy"
  git -C "$copy" switch -q "$branch" 2>/dev/null || git -C "$copy" switch -q --orphan "$branch"
  rm -rf "$copy/argo-cd"
  # What is committed, never a file that only lies there.
  git archive HEAD "$instance/values" | tar -x -C "$copy"
  git -C "$copy" add --all
  if git -C "$copy" diff --cached --quiet; then
    echo "$url: up to date"
    continue
  fi
  git -C "$copy" -c user.name=push-values -c user.email=push-values@localhost commit -qm "chore: values of $revision"
  git -C "$copy" push -q origin "$branch"
  echo "$url: $revision"
done
