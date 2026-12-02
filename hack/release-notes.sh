#!/usr/bin/env bash
# Prints the CHANGELOG.md section of a version as release notes.
# A release candidate (X.Y.Z-rc.N) has no section of its own, so it gets "Unreleased".
set -euo pipefail
version="${1:?usage: release-notes.sh X.Y.Z[-rc.N] [changelog]}"
changelog="${2:-CHANGELOG.md}"
case "$version" in *-rc.*) section="Unreleased" ;; *) section="$version" ;; esac
notes=$(awk -v s="## [$section]" 'index($0, s) == 1 { on = 1; next } on && /^## \[/ { exit } on' "$changelog")
# A release without notes is a mistake in the release commit; a candidate may have none.
if [ -z "$(tr -d '[:space:]' <<< "$notes")" ] && [ "$section" != "Unreleased" ]; then
  echo "no section [$section] in $changelog" >&2
  exit 1
fi
printf '%s\n' "$notes"
