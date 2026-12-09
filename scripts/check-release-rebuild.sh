#!/bin/sh
# Rebuilds a published release from its tag and fails when the hash of an
# archive, a package or the installer differs from the one the release
# published in checksums.txt (#378). check-reproducible.sh proves that two
# builds of the current commit on one machine agree; this is the stronger
# check, a build of the tag that was released, made later in a clean
# environment, against what people actually downloaded. A difference means that
# the release is not what its source builds to: a build that depends on the
# machine or the day, or a release that was not built from the tag.
#
# Usage:
#   scripts/check-release-rebuild.sh vX.Y.Z [--repo OWNER/REPO] [--published FILE] [--source DIR]
#   scripts/check-release-rebuild.sh --compare PUBLISHED_CHECKSUMS REBUILT_CHECKSUMS
#
# Run it in a clean container with goreleaser (the version release.yml pins),
# go, node, make and git; the workflow verify-release.yml does. It builds the
# way release.yml does (goreleaser release, nothing signed or published) in a
# checkout of the tag.
#   --repo       where the release is (default $RELEASE_REPO or Stellatinus/Regulus)
#   --published  a checksums.txt to compare with, instead of the one on the release
#   --source     a checkout of the tag (HEAD must be exactly the tag), instead of a fresh clone
#   --compare    only compare two checksums files (no build): the part the tests run
# What is compared: every *.tar.gz, *.deb, *.rpm and install.sh line. The SBOMs
# record when they were made and checksums.txt lists them, so they are left out;
# the signature of checksums.txt is checked by `cosign verify-blob` (docs/releases.md).
set -eu

repo=${RELEASE_REPO:-Stellatinus/Regulus}
goreleaser=${GORELEASER:-goreleaser}
# A release makes at least the archives and the packages of two architectures.
min=${REBUILD_MIN_FILES:-4}

# compare PUBLISHED REBUILT prints one line per file and returns 1 on any
# difference, a file that only one side has, or fewer than $min files compared.
compare() {
	awk -v min="$min" '
		function wanted(n) { return n ~ /\.(tar\.gz|deb|rpm)$/ || n == "install.sh" }
		FNR == NR { if (wanted($2)) pub[$2] = $1; next }
		{ if (wanted($2)) reb[$2] = $1 }
		END {
			bad = 0; same = 0
			for (n in pub) {
				if (!(n in reb)) { printf "MISSING  %s (the release has it, the rebuild does not)\n", n; bad++ }
				else if (pub[n] != reb[n]) { printf "DIFFERS  %s\n  release: %s\n  rebuilt: %s\n", n, pub[n], reb[n]; bad++ }
				else { printf "same     %s\n", n; same++ }
			}
			for (n in reb) if (!(n in pub)) { printf "EXTRA    %s (the rebuild has it, the release does not)\n", n; bad++ }
			if (same + bad < min) { printf "only %d files were compared (at least %d expected): nothing to trust\n", same + bad, min; bad++ }
			exit bad > 0
		}' "$1" "$2"
}

if [ "${1:-}" = --compare ]; then
	[ $# -eq 3 ] || { echo "usage: $0 --compare PUBLISHED REBUILT" >&2; exit 2; }
	compare "$2" "$3"
	exit $?
fi

tag=${1:-}
case $tag in
	v[0-9]*) shift ;;
	*) echo "usage: $0 vX.Y.Z [--repo OWNER/REPO] [--published FILE] [--source DIR]" >&2; exit 2 ;;
esac
published=
src=
while [ $# -gt 0 ]; do
	case $1 in
		--repo) repo=${2:?--repo needs a value}; shift 2 ;;
		--published) published=${2:?--published needs a file}; shift 2 ;;
		--source) src=${2:?--source needs a directory}; shift 2 ;;
		*) echo "unknown option $1" >&2; exit 2 ;;
	esac
done

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# The hashes the release published. checksums.txt is signed by the release
# workflow; this script reads it as it is, so run `cosign verify-blob` on it
# too when the question is whether to trust the release itself.
if [ -z "$published" ]; then
	published=$work/published.txt
	curl -fsSL -o "$published" "https://github.com/$repo/releases/download/$tag/checksums.txt" ||
		{ echo "cannot download checksums.txt of $tag from $repo" >&2; exit 1; }
fi
[ -s "$published" ] || { echo "$published is empty" >&2; exit 1; }

if [ -z "$src" ]; then
	src=$work/src
	git clone --quiet "https://github.com/$repo.git" "$src" || { echo "cannot clone $repo" >&2; exit 1; }
	git -C "$src" checkout --quiet "$tag" || { echo "$repo has no tag $tag" >&2; exit 1; }
fi
# The build must be of the tag itself: goreleaser takes the version and the
# commit time from it.
head_tags=$(git -C "$src" tag --points-at HEAD)
printf '%s\n' "$head_tags" | grep -qx -- "$tag" ||
	{ echo "$src is not at $tag (HEAD has: ${head_tags:-no tag})" >&2; exit 1; }
if [ -n "$(git -C "$src" status --porcelain)" ]; then
	echo "$src has changes: a rebuild is made from a clean checkout of the tag" >&2
	exit 1
fi

echo "rebuilding $tag of $repo ($(git -C "$src" rev-parse --short HEAD)) with $($goreleaser --version 2>/dev/null | head -n 1)"
rm -rf "$src/dist" "$src/dashboard/dist"
# The command of release.yml, without the SBOMs (they are not compared): nothing
# is signed or published.
if ! (cd "$src" && $goreleaser release --clean --skip=publish,sign,sbom,announce >"$work/goreleaser.log" 2>&1); then
	cat "$work/goreleaser.log" >&2
	echo "goreleaser failed" >&2
	exit 1
fi
[ -s "$src/dist/checksums.txt" ] || { echo "the rebuild made no checksums.txt" >&2; exit 1; }

if compare "$published" "$src/dist/checksums.txt"; then
	echo "reproduced: the files of $tag rebuild to the hashes the release published"
else
	echo "NOT REPRODUCED: $tag does not rebuild to what the release published (the lines above)" >&2
	exit 1
fi
