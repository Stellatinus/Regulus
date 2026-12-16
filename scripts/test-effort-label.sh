#!/bin/sh
# Tests scripts/effort-label.sh in dry-run mode: which label an issue would get.
set -eu
fail=0
check() { # name, expected substring, title, body, labels
	out=$(EFFORT_DRY_RUN=1 ISSUE_NUMBER=1 ISSUE_TITLE="$3" ISSUE_BODY="$4" ISSUE_LABELS="$5" sh scripts/effort-label.sh 2>&1 | head -1)
	case "$out" in
	*"$2"*) ;;
	*) echo "FAIL $1: got '$out', want '$2'"; fail=1 ;;
	esac
}
check "form answer" "--add-label effort: medium" x "$(printf '### Problem\n\nfoo\n\n### Effort\n\nmedium\n')" '["enhancement"]'
check "crlf body" "--add-label effort: high" x "$(printf '### Effort\r\n\r\nhigh\r\n')" '[]'
check "test title" "--add-label effort: testing" "[Test] a" none '[]'
check "test label" "--add-label effort: testing" x none '["test"]'
check "already labelled" "already has an effort label" x none '["bug","effort: low"]'
check "missing asks" "issue comment" x blank '["bug"]'
check "garbage answer asks" "issue comment" x "$(printf '### Effort\n\n$(id)\n')" '[]'
[ "$fail" = 0 ] && echo "effort-label: ok"
exit "$fail"
