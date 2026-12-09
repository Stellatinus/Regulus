#!/bin/sh
# Tests scripts/check-release-rebuild.sh (the comparison with a release, and the
# whole script with a stand-in for goreleaser and a local repository) and
# scripts/check-sboms.sh (#378). Nothing is downloaded and no real release is
# rebuilt: that needs the release and a clean container (verify-release.yml).
#
# Usage: scripts/test-release-checks.sh
set -eu

here=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
failures=0

pass() { printf 'ok   %s\n' "$1"; }
fail() {
	printf 'FAIL %s\n' "$1"
	failures=$((failures + 1))
}
check() {
	name=$1
	shift
	if "$@" >"$tmp/out" 2>&1; then pass "$name"; else
		fail "$name"
		sed 's/^/     /' "$tmp/out"
	fi
}
check_not() {
	name=$1
	shift
	if "$@" >"$tmp/out" 2>&1; then
		fail "$name"
		sed 's/^/     /' "$tmp/out"
	else pass "$name"; fi
}
says() { # says WHAT: the last command's output has WHAT
	grep -q -- "$1" "$tmp/out"
}

rebuild=$here/check-release-rebuild.sh
sboms=$here/check-sboms.sh

# --- the comparison -------------------------------------------------------
h() { printf '%064d' "$1"; }
cat >"$tmp/published" <<EOF
$(h 1)  regulus_1.0.0_linux_amd64.tar.gz
$(h 2)  regulus_1.0.0_linux_arm64.tar.gz
$(h 3)  regulus_1.0.0_linux_amd64.deb
$(h 4)  regulus_1.0.0_linux_arm64.deb
$(h 5)  regulus_1.0.0_linux_amd64.rpm
$(h 6)  install.sh
$(h 7)  regulus_1.0.0_linux_amd64.tar.gz.sbom.json
EOF
# The SBOMs differ between builds (they record the time) and are not compared.
sed "s/$(h 7)/$(h 99)/" "$tmp/published" >"$tmp/same"
check "the same hashes are reproduced (an SBOM may differ)" sh "$rebuild" --compare "$tmp/published" "$tmp/same"
says "same     regulus_1.0.0_linux_amd64.deb" && pass "it lists what matched" || fail "it lists what matched"

sed "s/$(h 2)/$(h 42)/" "$tmp/published" >"$tmp/differs"
check_not "a different archive hash fails" sh "$rebuild" --compare "$tmp/published" "$tmp/differs"
says "DIFFERS  regulus_1.0.0_linux_arm64.tar.gz" && pass "it names the archive that differs" || fail "it names the archive that differs"
says "$(h 42)" && pass "and shows both hashes" || fail "and shows both hashes"

sed "s/$(h 3)/$(h 43)/" "$tmp/published" >"$tmp/pkg"
check_not "a different package hash fails" sh "$rebuild" --compare "$tmp/published" "$tmp/pkg"
sed "s/$(h 6)/$(h 46)/" "$tmp/published" >"$tmp/installer"
check_not "a different installer hash fails" sh "$rebuild" --compare "$tmp/published" "$tmp/installer"

grep -v rpm "$tmp/published" >"$tmp/norpm"
check_not "a file the rebuild lacks fails" sh "$rebuild" --compare "$tmp/published" "$tmp/norpm"
says "MISSING" && pass "it says the rebuild lacks it" || fail "it says the rebuild lacks it"
check_not "a file the release lacks fails" sh "$rebuild" --compare "$tmp/norpm" "$tmp/published"
says "EXTRA" && pass "it says the release lacks it" || fail "it says the release lacks it"

head -n 2 "$tmp/published" >"$tmp/few"
check_not "too few files to compare is a failure, not a pass" sh "$rebuild" --compare "$tmp/few" "$tmp/few"
: >"$tmp/empty"
check_not "two empty lists are not a pass" sh "$rebuild" --compare "$tmp/empty" "$tmp/empty"
check_not "a tag is required" sh "$rebuild"
check_not "a bad tag is refused" sh "$rebuild" main

# --- the whole script, with a stand-in for goreleaser ----------------------
repo=$tmp/repo
mkdir -p "$repo"
git -C "$repo" init -q
git -C "$repo" -c user.name=t -c user.email=t@example.invalid commit -q --allow-empty -m first
git -C "$repo" tag v1.0.0
printf 'dist/\n' >"$repo/.gitignore"
git -C "$repo" add .gitignore
git -C "$repo" -c user.name=t -c user.email=t@example.invalid commit -q -m ignore
git -C "$repo" tag v1.0.1

# The stand-in "builds" the files listed in $FAKE_SUMS into dist/checksums.txt.
cat >"$tmp/goreleaser" <<'EOF'
#!/bin/sh
[ "${1:-}" = --version ] && { echo "fake goreleaser"; exit 0; }
[ -n "${FAKE_FAIL:-}" ] && { echo "boom" >&2; exit 1; }
mkdir -p dist
cp "$FAKE_SUMS" dist/checksums.txt
EOF
chmod 0755 "$tmp/goreleaser"
run() { GORELEASER="$tmp/goreleaser" FAKE_SUMS=$1 sh "$rebuild" "$2" --published "$tmp/published" --source "$repo"; }

check_not "HEAD must be the tag" run "$tmp/published" v1.0.0
says "is not at v1.0.0" && pass "it says which tag HEAD is" || fail "it says which tag HEAD is"
check "a rebuild that matches is reproduced" run "$tmp/same" v1.0.1
says "reproduced" && pass "and says so" || fail "and says so"
check_not "a rebuild that differs fails" run "$tmp/differs" v1.0.1
says "NOT REPRODUCED" && pass "and says so" || fail "and says so"
check_not "a failing build fails" env FAKE_FAIL=1 GORELEASER="$tmp/goreleaser" sh "$rebuild" v1.0.1 --published "$tmp/published" --source "$repo"
says "goreleaser failed" && pass "and shows why" || fail "and shows why"
printf 'x\n' >"$repo/stray"
check_not "a checkout with changes is refused" run "$tmp/same" v1.0.1
rm -f "$repo/stray"

# --- the SBOMs --------------------------------------------------------------
d=$tmp/dist
mkdir -p "$d"
for f in regulus_1.0.0_linux_amd64.tar.gz regulus_1.0.0_linux_amd64.deb regulus_1.0.0_linux_amd64.rpm; do
	: >"$d/$f"
	printf '{"spdxVersion":"SPDX-2.3"}\n' >"$d/$f.sbom.json"
done
check "archives and packages that all have an SBOM pass" sh "$sboms" "$d"
rm "$d/regulus_1.0.0_linux_amd64.deb.sbom.json"
check_not "a package without an SBOM fails" sh "$sboms" "$d"
says "regulus_1.0.0_linux_amd64.deb" && pass "and is named" || fail "and is named"
: >"$d/regulus_1.0.0_linux_amd64.deb.sbom.json"
check_not "an empty SBOM fails" sh "$sboms" "$d"
printf 'not spdx\n' >"$d/regulus_1.0.0_linux_amd64.deb.sbom.json"
check_not "an SBOM that is not SPDX fails" sh "$sboms" "$d"
printf '{"spdxVersion":"SPDX-2.3"}\n' >"$d/regulus_1.0.0_linux_amd64.deb.sbom.json"
rm "$d/regulus_1.0.0_linux_amd64.rpm.sbom.json"
check_not "an rpm without an SBOM fails" sh "$sboms" "$d"
mkdir -p "$tmp/emptydir"
check_not "a directory with nothing in it is not a pass" sh "$sboms" "$tmp/emptydir"
# The configuration promises both: one entry for the archives and one for the packages.
check "goreleaser makes SBOMs for the archives" grep -q 'artifacts: archive' "$here/../.goreleaser.yaml"
check "goreleaser makes SBOMs for the packages" grep -q 'artifacts: package' "$here/../.goreleaser.yaml"
check "the release build checks the SBOMs" grep -q 'scripts/check-sboms.sh' "$here/../.github/workflows/release.yml"

if [ "$failures" -ne 0 ]; then
	printf '%d test(s) failed\n' "$failures"
	exit 1
fi
echo "release check tests passed"
