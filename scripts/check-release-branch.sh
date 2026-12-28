#!/bin/sh
# Checks that a release tag's commit SHA belongs to main or to a release/*
# branch matching the tag's major.minor (#207, #438, #1359).
#
# Usage: scripts/check-release-branch.sh TAG SHA [REMOTE_PREFIX]
set -eu

tag=${1:-}
sha=${2:-}
remote_prefix=${3:-refs/remotes/origin}

if [ -z "$tag" ] || [ -z "$sha" ]; then
	echo "::error::Usage: check-release-branch.sh TAG SHA [REMOTE_PREFIX]" >&2
	exit 2
fi

core=${tag#v}
if ! printf '%s\n' "$core" | grep -Eq '^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z.-]+)?$'; then
	echo "::error::Tag '$tag' is not a valid SemVer release tag." >&2
	exit 1
fi

major=${core%%.*}
rest=${core#*.}
minor=${rest%%.*}
series="${major}.${minor}"

if git rev-parse --verify -q "${remote_prefix}/main" >/dev/null &&
	git merge-base --is-ancestor "$sha" "${remote_prefix}/main"; then
	echo "${sha} is on main."
	exit 0
fi

for branch in "release/${series}" "release/${series}.0"; do
	ref="${remote_prefix}/${branch}"
	if git rev-parse --verify -q "$ref" >/dev/null &&
		git merge-base --is-ancestor "$sha" "$ref"; then
		echo "${sha} is on ${branch} (matching ${series})."
		exit 0
	fi
done

echo "::error::${tag} is on ${sha}, which is not on main or on a matching release/${series}* branch." >&2
exit 1
