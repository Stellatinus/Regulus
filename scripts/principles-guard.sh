#!/bin/sh
# Principles guard (#980, #989). docs/principles.md binds the four Regulus
# repositories, and only the maintainer may change it (GOV-2). A pull request
# that changes it, or a file that protects it, passes only when it carries the
# label principles-approved and the last person who put that label on has the
# admin or maintain role on the repository. Any other pull request passes.
#
# Usage: REPO=owner/name PR=<number> scripts/principles-guard.sh
# Needs gh, authenticated (GH_TOKEN), and only REST calls. The workflow runs
# the copy of this script from the base branch, so a pull request cannot
# weaken the check that judges it.
#
# Exit status: 0 the pull request may go on, 1 it may not, 2 the check could
# not read what it needs (CI then fails: a guard that cannot see does not pass).
set -eu

label=principles-approved
protected='docs/principles.md
.github/CODEOWNERS
.github/workflows/principles-guard.yml
scripts/principles-guard.sh
scripts/test-principles-guard.sh'

: "${REPO:?REPO is required (owner/name)}"
: "${PR:?PR is required (the pull request number)}"

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

cannot() {
	printf 'Principles guard: cannot read %s; failing closed.\n' "$1" >&2
	exit 2
}

# Every path the pull request touches, and the old path of a rename. A page
# holds at most 100 files; a shorter page is the last one.
page=1
: >"$tmp/files"
while :; do
	gh api "repos/$REPO/pulls/$PR/files?per_page=100&page=$page" \
		--jq '.[] | [.filename, (.previous_filename // "")] | @tsv' >"$tmp/page" || cannot "the files of the pull request"
	tr '\t' '\n' <"$tmp/page" | sed '/^$/d' >>"$tmp/files"
	[ "$(grep -c '' "$tmp/page" || true)" -lt 100 ] && break
	page=$((page + 1))
done

touched=$(printf '%s\n' "$protected" | while IFS= read -r p; do
	if grep -Fxq -- "$p" "$tmp/files"; then printf '%s\n' "$p"; fi
done)

if [ -z "$touched" ]; then
	echo "Principles guard: no protected file is changed."
	exit 0
fi

printf 'Principles guard: this pull request changes protected files:\n'
printf '%s\n' "$touched" | sed 's/^/  /'

gh api "repos/$REPO/issues/$PR/labels?per_page=100" --jq '.[].name' >"$tmp/labels" || cannot "the labels"
if ! grep -Fxq "$label" "$tmp/labels"; then
	cat <<EOF
It has no label "$label". docs/principles.md changes only with the
maintainer's explicit approval (GOV-2, AGENTS.md "Principles come first"):
ask the maintainer, who puts the label on when the change is approved.
EOF
	exit 1
fi

# Who put the label on last: the events of the pull request, oldest first.
page=1
actor=
while :; do
	gh api "repos/$REPO/issues/$PR/events?per_page=100&page=$page" \
		--jq '.[] | [.event, (.label.name // ""), (.actor.login // "")] | @tsv' >"$tmp/page" || cannot "the events"
	last=$(awk -F '\t' -v l="$label" '$1 == "labeled" && $2 == l { a = $3 } END { print a }' "$tmp/page")
	[ -n "$last" ] && actor=$last
	[ "$(grep -c '' "$tmp/page" || true)" -lt 100 ] && break
	page=$((page + 1))
done

if [ -z "$actor" ]; then
	echo "The label \"$label\" is on, but no event says who put it on; failing closed."
	exit 1
fi

role=$(gh api "repos/$REPO/collaborators/$actor/permission" --jq '.role_name // .permission') || cannot "the role of $actor"
case $role in
admin | maintain)
	echo "Approved: \"$label\" was put on by $actor ($role)."
	exit 0
	;;
*)
	echo "The label \"$label\" was put on by $actor, whose role is \"$role\"; only an admin or a maintainer approves a change of the principles."
	exit 1
	;;
esac
