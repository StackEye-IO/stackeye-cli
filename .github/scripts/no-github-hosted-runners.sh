#!/usr/bin/env bash
# stackeye-7253: fail if any workflow or local action names a GitHub-hosted runner label.
# Owner rule: every job runs on our self-hosted ARC runners. Comments are ignored; a line that
# legitimately contains such a token (not a runner) can be marked with "hosted-runner-ok".
set -euo pipefail
pat='(^|[^[:alnum:]_.-])(ubuntu|macos|windows)-(latest|[0-9][0-9.]*)([^[:alnum:].]|$)'
hits=""
while IFS= read -r -d '' f; do
  h=$(awk -v f="$f" -v pat="$pat" '
    /hosted-runner-ok/ { next }
    { line=$0; sub(/(^|[[:space:]])#.*$/, "", line); if (line ~ pat) print f ":" NR ": " $0 }' "$f")
  [ -n "$h" ] && hits+="$h"$'\n'
done < <(find .github/workflows .github/actions -type f \( -name '*.yml' -o -name '*.yaml' \) -print0 2>/dev/null)
if [ -n "$hits" ]; then
  printf '%s' "$hits"
  echo "::error::GitHub-hosted runner label found. Owner rule: all jobs run on our self-hosted ARC runners (stackeye-7253). Use a self-hosted-* label; mark a non-runner use with '# hosted-runner-ok'."
  exit 1
fi
echo "OK: no GitHub-hosted runner labels in .github/workflows or .github/actions"
