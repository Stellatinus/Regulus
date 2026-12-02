#!/bin/sh
# Tests scripts/ci-changes.sh on a throw-away repository (#488). Run from
# anywhere; needs git. Part of `make test` and of the Scripts job of CI.
set -eu

here=$(cd "$(dirname "$0")" && pwd)
script=$here/ci-changes.sh
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
cd "$tmp"
git init -q .
git config user.email test@example.invalid
git config user.name test
git config commit.gpgsign false

fail=0
commit() { git add -A && git commit -q -m "$1"; }
expect() { # expect WANT DESCRIPTION [ARGS...]: WANT is docs_only; the backend is skipped exactly when it is true
	want=$1 what=$2
	shift 2
	got=$(sh "$script" "$@" | tr '\n' ' ')
	if [ "$got" = "docs_only=$want dashboard_only=false skip_backend=$want " ]; then
		echo "ok   $what"
	else
		echo "FAIL $what: got '$got', want docs_only=$want dashboard_only=false skip_backend=$want"
		fail=1
	fi
}
expect_dashboard() { # expect_dashboard WANT DESCRIPTION [ARGS...]: WANT is dashboard_only (and skip_backend)
	want=$1 what=$2
	shift 2
	got=$(sh "$script" "$@" | tr '\n' ' ')
	if [ "$got" = "docs_only=false dashboard_only=$want skip_backend=$want " ]; then
		echo "ok   $what"
	else
		echo "FAIL $what: got '$got', want docs_only=false dashboard_only=$want skip_backend=$want"
		fail=1
	fi
}

mkdir -p docs cmd dashboard/src internal/webui .github/ISSUE_TEMPLATE .github/workflows
echo a >docs/a.md
echo a >README.md
echo a >cmd/main.go
echo a >dashboard/src/app.tsx
echo a >dashboard/package-lock.json
echo a >internal/webui/webui.go
echo a >.github/workflows/ci.yml
commit base
git tag t-base

echo b >>docs/a.md
commit "a document"
git tag t-doc
expect true "a document only"

echo b >>README.md
echo b >>docs/a.md
echo x >docs/diagram.svg
commit "documents, one of them not markdown"
expect true "everything under docs/ and any markdown file count"

echo b >>cmd/main.go
commit "code"
expect false "code"

echo b >>docs/a.md
echo b >>.github/workflows/ci.yml
commit "a document and a workflow"
expect false "a document with a workflow"

echo b >.github/ISSUE_TEMPLATE/bug.yml
echo c >LICENSE
commit "templates and licence"
expect true "issue templates and the licence"

git mv cmd/main.go docs/main.md
commit "a code file renamed into docs"
expect false "a rename out of code is a code change"

git commit -q --allow-empty -m "nothing"
expect false "an empty change is not known to be documents only"

expect false "a commit that does not exist" does-not-exist HEAD

printf 'weird\n' >'docs/with"quote.md'
commit "a path that git quotes"
expect false "a quoted path"

expect true "an explicit range" t-base t-doc

echo b >>dashboard/src/app.tsx
commit "the dashboard"
expect_dashboard true "the dashboard only"

echo b >>dashboard/package-lock.json
echo b >>docs/a.md
commit "the dashboard lockfile and a document"
expect_dashboard true "the dashboard and documents"

echo b >>dashboard/src/app.tsx
echo b >>cmd/main.go
commit "the dashboard and code"
expect_dashboard false "the dashboard with code runs everything"

echo b >>dashboard/src/app.tsx
echo b >>.github/workflows/ci.yml
commit "the dashboard and a workflow"
expect_dashboard false "the dashboard with a workflow runs everything"

echo b >>internal/webui/webui.go
commit "the embedding of the dashboard"
expect_dashboard false "internal/webui is backend"

[ "$fail" = 0 ] && echo "all ci-changes checks passed"
exit "$fail"
