#!/bin/sh
# Checks docs/decisions/ and the links of the documents (#990).
#
# 1. Layout: every decision is docs/decisions/<category>/<subcategory>/<name>.md,
#    named NNNN-slug.md (the issue) or YYYY-MM-DD-slug.md (no issue); every
#    category has a README.md that lists each of its subcategories; every
#    decision starts with a title and the Status, Issues, Date and Principles
#    lines (docs/decisions/README.md).
# 2. Links: every relative link in a Markdown file of the repository points to
#    a file or folder that exists and, when it names a heading (#anchor) of a
#    Markdown file, to a heading that exists.
#
# Usage: sh scripts/check-decisions.sh [repository root]. Exits 1 on a problem.
set -eu
ROOT=${1:-$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd)}
cd "$ROOT"
D=docs/decisions
fail=0
err() { printf '%s\n' "$*" >&2; fail=1; }

# ---- 1. layout
[ -f "$D/README.md" ] || err "$D/README.md is missing"
for f in $(find "$D" -name '*.md' | sort); do
	rel=${f#"$D"/}
	case $rel in
	README.md) continue ;;
	*/*/*/*) err "$f: too deep; a decision is $D/<category>/<subcategory>/<name>.md"; continue ;;
	*/*/README.md) err "$f: a subcategory has no README; describe it in the category's README.md"; continue ;;
	*/README.md) continue ;;
	*/*/*) ;;
	*) err "$f: a decision is $D/<category>/<subcategory>/<name>.md"; continue ;;
	esac
	cat=${rel%%/*}
	sub=${rel#*/}
	sub=${sub%%/*}
	name=${rel##*/}
	printf '%s\n' "$name" | grep -Eq '^([0-9]{4}|[0-9]{4}-[0-9]{2}-[0-9]{2})-[a-z0-9]+(-[a-z0-9]+)*\.md$' ||
		err "$f: name it NNNN-slug.md (the issue) or YYYY-MM-DD-slug.md, lower case"
	[ -f "$D/$cat/README.md" ] || err "$D/$cat/README.md is missing"
	[ -f "$D/$cat/README.md" ] && ! grep -q "](${sub}/)" "$D/$cat/README.md" &&
		err "$D/$cat/README.md does not list the subcategory $sub"
	head -n 1 "$f" | grep -q '^# ' || err "$f: the first line is the title (# ...)"
	for field in Status Issues Date Principles; do
		grep -q "^- \*\*$field:\*\* " "$f" || err "$f: the line '- **$field:** ...' is missing"
	done
done

# ---- 2. links
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
# .issues/ holds drafts of issue texts, which quote other files' links.
find . -name '*.md' -not -path '*/node_modules/*' -not -path './.git/*' -not -path './.issues/*' \
	-not -path '*/dist/*' | sed 's|^\./||' >"$tmp/files"
sort -u "$tmp/files" -o "$tmp/files"

# anchors: "<file>\t<anchor>" for every heading, as GitHub makes them
# (lower case; punctuation other than - and _ dropped; spaces to hyphens;
# -1, -2 ... for repeats), outside code fences.
# shellcheck disable=SC2016,SC1112
xargs awk '
FNR == 1 { fence = 0; delete seen }
/^ ? ? ?(```|~~~)/ { fence = !fence; next }
fence { next }
/^#+ / {
	h = $0
	sub(/^#+ +/, "", h); sub(/ +#+ *$/, "", h); sub(/ +$/, "", h)
	gsub(/\]\([^)]*\)/, "]", h)
	h = tolower(h)
	gsub(/[][!"#$%&'"'"'()*+,.\/:;<=>?@\\^`{|}~]/, "", h)
	gsub(/—|–|’|‘|“|”|…|·|→|←|×|≥|≤|«|»/, "", h)
	gsub(/ /, "-", h)
	a = h
	if (h in seen) a = h "-" seen[h]
	seen[h]++
	print FILENAME "\t" a
}
# explicit anchors: <a id="x"> or <a name="x">
{
	s = $0
	while (match(s, /<a (id|name)="[^"]+"/)) {
		t = substr(s, RSTART, RLENGTH); sub(/^<a (id|name)="/, "", t); sub(/"$/, "", t)
		print FILENAME "\t" t
		s = substr(s, RSTART + RLENGTH)
	}
}' <"$tmp/files" >"$tmp/anchors"

# links: "<file>\t<line>\t<target>" for every relative Markdown link,
# outside code fences and inline code.
# shellcheck disable=SC2016
xargs awk '
FNR == 1 { fence = 0 }
/^ ? ? ?(```|~~~)/ { fence = !fence; next }
fence { next }
{
	s = $0
	gsub(/`[^`]*`/, "", s)
	while (match(s, /\]\([^) ]+\)/)) {
		t = substr(s, RSTART + 2, RLENGTH - 3)
		s = substr(s, RSTART + RLENGTH)
		if (t ~ /^[a-zA-Z][a-zA-Z0-9+.-]*:/ || t ~ /^\//) continue
		print FILENAME "\t" FNR "\t" t
	}
}' <"$tmp/files" >"$tmp/links"

while IFS='	' read -r src line target; do
	path=${target%%#*}
	frag=
	case $target in *'#'*) frag=${target#*#} ;; esac
	if [ -z "$path" ]; then
		dest=$src
	else
		dest=$(dirname -- "$src")/$path
	fi
	if [ ! -e "$dest" ]; then
		err "$src:$line: $target: no such file"
		continue
	fi
	[ -n "$frag" ] || continue
	case $dest in *.md) ;; *) continue ;; esac
	# normalise the path the way the anchors file names it
	norm=$(CDPATH='' cd -- "$(dirname -- "$dest")" && pwd)/$(basename -- "$dest")
	norm=${norm#"$PWD"/}
	grep -qxF "$norm	$frag" "$tmp/anchors" || err "$src:$line: $target: no heading #$frag in $norm"
done <"$tmp/links"

if [ "$fail" -ne 0 ]; then
	echo "check-decisions: problems found (see docs/decisions/README.md)" >&2
	exit 1
fi
echo "check-decisions: ok"
