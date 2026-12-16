#!/bin/sh
# Gives an issue its effort label (docs/decisions/project/governance/2026-12-16-effort-label-required.md).
#
# Reads ISSUE_NUMBER, ISSUE_TITLE, ISSUE_BODY and ISSUE_LABELS (a JSON array of names) from the
# environment, never from the command line, because a title and a body are written by
# whoever opens the issue. Calls `gh` only to add the label or to comment once.
#   - the issue already has an `effort:` label: nothing to do;
#   - the issue form answered "Effort": that label is added;
#   - a `[Test]` issue or one with the label `test`: `effort: testing`;
#   - otherwise one comment asks for the label.
# EFFORT_DRY_RUN=1 prints what it would do instead of calling `gh`.
set -eu

run() {
	if [ "${EFFORT_DRY_RUN:-}" = 1 ]; then echo "would run: $*"; else "$@"; fi
}

if printf '%s\n' "${ISSUE_LABELS:-}" | grep -q '"effort: '; then
	echo "issue ${ISSUE_NUMBER}: already has an effort label"
	exit 0
fi

# The answer of the form is the line after the heading "### Effort".
answer=$(printf '%s\n' "${ISSUE_BODY:-}" | tr -d '\r' | awk '
	/^### Effort[[:space:]]*$/ { found = 1; next }
	found && NF { print; exit }
')

label=""
case "$answer" in
low | medium | high | testing) label="effort: $answer" ;;
esac
if [ -z "$label" ]; then
	case "${ISSUE_TITLE:-}" in "[Test]"*) label="effort: testing" ;; esac
	if printf '%s\n' "${ISSUE_LABELS:-}" | grep -q '"test"'; then label="effort: testing"; fi
fi

if [ -n "$label" ]; then
	run gh issue edit "$ISSUE_NUMBER" --add-label "$label"
	exit 0
fi

marker='<!-- effort-label-missing -->'
if [ "${EFFORT_DRY_RUN:-}" != 1 ] && gh issue view "$ISSUE_NUMBER" --json comments -q '.comments[].body' | grep -qF "$marker"; then
	echo "issue ${ISSUE_NUMBER}: already asked"
	exit 0
fi
run gh issue comment "$ISSUE_NUMBER" --body "$marker
This issue has no effort label. Every issue needs exactly one of \`effort: low\` (about 20 fit in one batch), \`effort: medium\` (about 5), \`effort: high\` (done alone) or \`effort: testing\` (a check on a real machine). Please add one; see CONTRIBUTING.md."
