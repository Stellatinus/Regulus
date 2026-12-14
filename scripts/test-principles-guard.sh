#!/bin/sh
# Tests scripts/principles-guard.sh without GitHub: gh is a stub that answers
# from the environment, already in the shape the script's --jq asks for.
#
# Usage: scripts/test-principles-guard.sh
set -eu

here=$(cd "$(dirname "$0")" && pwd)
failures=0
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/bin"

pass() { printf 'ok   %s\n' "$1"; }
fail() {
	printf 'FAIL %s\n' "$1"
	failures=$((failures + 1))
}

# The stub: FILES_1, FILES_2 (tab-separated filename and old name), LABELS,
# EVENTS (tab-separated event, label, actor) and ROLE; GH_FAIL makes every
# call fail.
cat >"$tmp/bin/gh" <<'EOF'
#!/bin/sh
[ -n "${GH_FAIL:-}" ] && exit 1
case $2 in
*/files\?*page=1) printf '%b' "${FILES_1:-}" ;;
*/files\?*page=2) printf '%b' "${FILES_2:-}" ;;
*/files\?*) ;;
*/labels*) printf '%b' "${LABELS:-}" ;;
*/events\?*page=1) printf '%b' "${EVENTS:-}" ;;
*/events\?*) ;;
*/permission) printf '%s\n' "${ROLE:-none}" ;;
*) exit 1 ;;
esac
EOF
chmod +x "$tmp/bin/gh"

# expect NAME STATUS: run the guard with the current environment and compare
# its exit status.
expect() {
	set +e
	PATH="$tmp/bin:$PATH" REPO=o/r PR=1 sh "$here/principles-guard.sh" >"$tmp/out" 2>&1
	got=$?
	set -e
	if [ "$got" -eq "$2" ]; then pass "$1"; else
		fail "$1 (exit $got, want $2)"
		sed 's/^/     /' "$tmp/out"
	fi
}

reset() {
	unset FILES_1 FILES_2 LABELS EVENTS ROLE GH_FAIL || true
}

reset
export FILES_1='docs/decisions.md\t\nREADME.md\t\n'
expect "no protected file passes" 0

reset
export FILES_1='docs/principles.md\t\n'
expect "the principles without the label are refused" 1

reset
export FILES_1='docs/principles.md\t\n' LABELS='documentation\nprinciples-approved\n'
export EVENTS='labeled\tprinciples-approved\twriter\n' ROLE=write
expect "a label put on by a writer is refused" 1

reset
export FILES_1='docs/principles.md\t\n' LABELS='principles-approved\n'
export EVENTS='labeled\tprinciples-approved\tboss\n' ROLE=admin
expect "a label put on by an admin passes" 0

reset
export FILES_1='.github/CODEOWNERS\t\n' LABELS='principles-approved\n'
export EVENTS='labeled\tprinciples-approved\tkeeper\n' ROLE=maintain
expect "a label put on by a maintainer passes" 0

reset
export FILES_1='docs/principles.md\t\n' LABELS='principles-approved\n'
export EVENTS='labeled\tprinciples-approved\tboss\nunlabeled\tprinciples-approved\tboss\nlabeled\tprinciples-approved\twriter\n' ROLE=write
expect "the last person who put the label on counts" 1

reset
export FILES_1='docs/rules.md\tdocs/principles.md\n'
expect "a rename away from the principles is refused" 1

reset
export FILES_1='scripts/principles-guard.sh\t\n'
expect "a change of the guard itself is refused" 1

reset
big=$(i=0; while [ $i -lt 100 ]; do printf 'docs/f%s.md\\t\\n' $i; i=$((i + 1)); done)
export FILES_1="$big" FILES_2='docs/principles.md\t\n'
expect "a protected file on the second page is seen" 1

reset
export FILES_1='docs/principles.md\t\n' LABELS='principles-approved\n' EVENTS=''
expect "a label with no event is refused" 1

reset
export GH_FAIL=1
expect "an unreadable pull request fails closed" 2

if [ "$failures" -ne 0 ]; then
	printf '%s test(s) failed\n' "$failures"
	exit 1
fi
echo "all principles guard tests passed"
