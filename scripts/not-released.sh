#!/usr/bin/env bash
# Fails when a version has a tag already. The jobs of a release ask right before they publish something: a job of an old
# run that is started again must not replace the image or the chart of a version that has come out since.
set -euo pipefail
problem=$(mktemp)
if gh api --silent "repos/$GITHUB_REPOSITORY/git/ref/tags/v$1" 2>"$problem"; then
  echo "::error::version $1 has been released already"
  exit 1
fi
grep -q "HTTP 404" "$problem" || { cat "$problem" >&2; exit 1; }
