#!/bin/sh
# Decides what a change touches, so that CI can skip what it cannot break
# (#488): the whole backend for a change of documents or of the dashboard only.
#
# Usage: scripts/ci-changes.sh [BASE [HEAD]]
#
# Prints three lines in the form $GITHUB_OUTPUT takes:
#   docs_only=true|false      every path is a document;
#   dashboard_only=true|false every path is a document or under dashboard/, and
#                             at least one is under dashboard/;
#   skip_backend=true|false   docs_only or dashboard_only: the Go jobs, the
#                             database, mTLS (end-to-end), packaging and
#                             protobuf jobs have nothing to check.
# With no arguments it compares HEAD^1 with HEAD: for a pull request CI checks
# out the merge of the pull request into its base, whose first parent is the
# base, so that is the change of the pull request.
#
# Only these paths count as documents: docs/, any *.md, LICENSE, and the issue
# and pull request templates. dashboard/ is the front end (source, package.json,
# lockfile): the Go code does not read it, it reaches the binary only through
# internal/webui/dist, which the Go jobs run without (it holds a .gitkeep).
# Everything else (code, scripts, workflows, packaging, go.mod, internal/webui,
# the browser tests under scripts/) is backend, and the Go test that reads text
# files (TestNoStaleRepositoryName) still runs when the backend is skipped.
#
# Whatever it cannot decide counts as `false`, so CI then runs everything: an
# empty list of files, a commit it cannot read, a path with an odd name. The
# exit status is 0 in every case, so a failure here never fails CI by itself.
set -u

all_false() { printf 'docs_only=false\ndashboard_only=false\nskip_backend=false\n'; }

base=${1:-HEAD^1}
head=${2:-HEAD}

if ! files=$(git -c core.quotepath=off diff --name-only --no-renames "$base" "$head" 2>/dev/null); then
	all_false
	exit 0
fi
if [ -z "$files" ]; then
	all_false
	exit 0
fi

only_docs=true
only_front=true # documents and dashboard/ only
has_dashboard=false
# One path per line; a path that is quoted by git (it holds a newline or a quote) counts as backend.
while IFS= read -r f; do
	case $f in
	'"'*)
		only_docs=false
		only_front=false
		;;
	docs/* | *.md | LICENSE | .github/ISSUE_TEMPLATE/*) ;;
	dashboard/*)
		only_docs=false
		has_dashboard=true
		;;
	*)
		only_docs=false
		only_front=false
		;;
	esac
done <<EOF2
$files
EOF2

dashboard_only=false
[ "$only_front" = true ] && [ "$has_dashboard" = true ] && dashboard_only=true
skip=false
{ [ "$only_docs" = true ] || [ "$dashboard_only" = true ]; } && skip=true
echo "docs_only=$only_docs"
echo "dashboard_only=$dashboard_only"
echo "skip_backend=$skip"
