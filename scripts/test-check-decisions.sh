#!/bin/sh
# Tests scripts/check-decisions.sh on a small made-up repository.
set -eu
here=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
pass=0
fail=0

# A repository with one category, one subcategory and one good decision.
setup() {
	rm -rf "$tmp/r"
	mkdir -p "$tmp/r/docs/decisions/data/backup"
	printf '# Decisions\n' >"$tmp/r/docs/decisions/README.md"
	printf '# Data\n\n| [backup](backup/) | Backups. |\n' >"$tmp/r/docs/decisions/data/README.md"
	printf '# Principles\n\n## Governance\n' >"$tmp/r/docs/principles.md"
	cat >"$tmp/r/docs/decisions/data/backup/0651-scheduled-backups.md" <<'MD'
# Scheduled backups (#651)

- **Status:** decided
- **Issues:** #651
- **Date:** 2026-12-08
- **Principles:** GOV-3

See [governance](../../../principles.md#governance), [the index](../../README.md) and [the next part](#scheduled-backups-651).
MD
}

# expect <name> <exit code> [text the output must contain]
expect() {
	name=$1 want=$2 text=${3:-}
	set +e
	out=$(sh "$here/check-decisions.sh" "$tmp/r" 2>&1)
	got=$?
	set -e
	if [ "$got" -eq "$want" ] && { [ -z "$text" ] || printf '%s' "$out" | grep -qF -- "$text"; }; then
		pass=$((pass + 1))
	else
		fail=$((fail + 1))
		printf 'FAIL %s: exit %s, want %s%s\n%s\n' "$name" "$got" "$want" "${text:+ and \"$text\"}" "$out" >&2
	fi
}

setup
expect "a good decision" 0 "check-decisions: ok"

setup
printf '# X\n' >"$tmp/r/docs/decisions/data/backup/Bad_Name.md"
expect "a bad file name" 1 "name it NNNN-slug.md"

setup
printf '# X\n\n- **Status:** decided\n' >"$tmp/r/docs/decisions/data/backup/0001-x.md"
expect "a missing header line" 1 "'- **Principles:** ...' is missing"

setup
mkdir -p "$tmp/r/docs/decisions/data/restore"
cp "$tmp/r/docs/decisions/data/backup/0651-scheduled-backups.md" "$tmp/r/docs/decisions/data/restore/0652-x.md"
expect "a subcategory the category does not list" 1 "does not list the subcategory restore"

setup
printf '# Backup\n' >"$tmp/r/docs/decisions/data/backup/README.md"
expect "a subcategory README" 1 "a subcategory has no README"

setup
mkdir -p "$tmp/r/docs/decisions/data/backup/deeper"
cp "$tmp/r/docs/decisions/data/backup/0651-scheduled-backups.md" "$tmp/r/docs/decisions/data/backup/deeper/0001-x.md"
expect "a decision too deep" 1 "too deep"

setup
cp "$tmp/r/docs/decisions/data/backup/0651-scheduled-backups.md" "$tmp/r/docs/decisions/data/0001-x.md"
expect "a decision outside a subcategory" 1 "<category>/<subcategory>/<name>.md"

setup
printf '\n[gone](../../../nope.md)\n' >>"$tmp/r/docs/decisions/data/backup/0651-scheduled-backups.md"
expect "a link to a missing file" 1 "nope.md: no such file"

setup
printf '\n[gone](../../../principles.md#nope)\n' >>"$tmp/r/docs/decisions/data/backup/0651-scheduled-backups.md"
expect "a link to a missing heading" 1 "no heading #nope"

setup
# shellcheck disable=SC2016
printf '\n```\n[not a link](nope.md)\n```\n\n`[not a link](nope.md)` and [a site](https://example.com/x)\n' >>"$tmp/r/docs/principles.md"
expect "code and absolute links are not checked" 0

setup
# shellcheck disable=SC2016
printf '\n## Repeated\n\n## Repeated\n\n## A `code` heading, with [a link](https://x)\n\n[r](#repeated-1) [c](#a-code-heading-with-a-link)\n' >>"$tmp/r/docs/principles.md"
expect "anchors as GitHub makes them" 0

echo "test-check-decisions: $pass passed, $fail failed"
[ "$fail" -eq 0 ]
