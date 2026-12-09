#!/bin/sh
# Checks that every archive and every package in a directory has its SBOM next to
# it (#378): regulus_X_linux_amd64.tar.gz, .deb and .rpm each need
# <file>.sbom.json, a non-empty SPDX document. GoReleaser makes them with syft
# (the `sboms` entries of .goreleaser.yaml: one for the archives, one for the
# packages). release.yml runs this on what the build job made and again, in the
# publish job, on what it is about to publish, so a release cannot go out with a
# package that has no SBOM.
#
# Usage: scripts/check-sboms.sh DIR
set -eu

dir=${1:-}
[ -d "$dir" ] || { echo "usage: $0 DIR" >&2; exit 2; }
missing=0
seen=0
for f in "$dir"/*.tar.gz "$dir"/*.deb "$dir"/*.rpm; do
	[ -e "$f" ] || continue
	seen=$((seen + 1))
	sbom=$f.sbom.json
	if [ ! -s "$sbom" ]; then
		echo "no SBOM for $(basename "$f"): $(basename "$sbom") is missing or empty" >&2
		missing=$((missing + 1))
	elif ! grep -q '"spdxVersion"' "$sbom"; then
		echo "$(basename "$sbom") is not an SPDX document" >&2
		missing=$((missing + 1))
	fi
done
if [ "$seen" -eq 0 ]; then
	echo "no archive or package in $dir: nothing to check" >&2
	exit 1
fi
if [ "$missing" -ne 0 ]; then
	exit 1
fi
echo "every one of the $seen archives and packages has its SBOM"
