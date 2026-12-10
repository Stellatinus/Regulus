#!/bin/sh
# Read-only collector for a real-machine check of Regulus (#440).
#
# On the machine to check, as root, read this script first and then run it:
#   curl -fsSL https://raw.githubusercontent.com/Stellatinus/Regulus/main/scripts/realtest/collect.sh | sudo sh
# Fetch it from main or from a tag only.
#
# It changes nothing: every command only reads. It prints a short summary that
# fits in a screenshot and writes the full report to a file whose path is the
# last line of the summary. Attach that file to the [Test] issue, or read it
# out. Secret values (passwords, tokens, keys) are never printed: environment
# files show their names only, YAML keys that name a secret are redacted, and
# the journal is scrubbed too.
set -u

LC_ALL=C
export LC_ALL
umask 077

ETC=${REGULUS_REALTEST_ETC:-/etc/regulus}
OUT=${REGULUS_REALTEST_OUT:-${TMPDIR:-/tmp}}
STAMP=$(date -u +%Y%m%dT%H%M%SZ 2>/dev/null || date +%Y%m%dT%H%M%S)
HOST=$(hostname 2>/dev/null || uname -n 2>/dev/null || echo unknown)
REPORT="$OUT/regulus-realtest-$HOST-$STAMP.txt"
UNITS="regulus.service regulus-agent.service regulus.socket regulus-update.path regulus-agent-update.path"

have() { command -v "$1" >/dev/null 2>&1; }

mkdir -p "$OUT" 2>/dev/null || true
: >"$REPORT" 2>/dev/null || {
	printf 'cannot write the report to %s: set REGULUS_REALTEST_OUT to a writable directory\n' "$REPORT" >&2
	exit 1
}

section() { printf '\n===== %s =====\n' "$1" >>"$REPORT"; }

# cmd runs one read-only command, or says that it is not available.
cmd() {
	if have "$1"; then
		"$@" 2>&1 || printf '(exited with status %s)\n' "$?"
	else
		printf '(not available: %s)\n' "$1"
	fi
}

# redact_text removes values that look like a password, a token or a key from
# text that goes into the report (the journal can name the one-time setup token).
redact_text() {
	sed -E \
		-e 's/((password|passphrase|secret|token|key)"?[[:space:]]*[=:][[:space:]]*"?)[^",[:space:]]+/\1<redacted>/Ig' \
		-e 's/(Bearer[[:space:]]+)[A-Za-z0-9._~+\/-]+/\1<redacted>/g'
}

{
	section "System"
	printf 'Collected (UTC): %s\n' "$STAMP"
	printf 'Hostname: '
	cmd hostname
	printf 'Kernel: '
	cmd uname -a
	printf 'Architecture: '
	cmd uname -m
	printf 'Distribution:\n'
	cmd lsb_release -a
	printf 'Uptime: '
	cmd uptime
	printf 'Regulus package: '
	cmd dpkg-query -W -f='${Package} ${Version}\n' regulus
	printf 'regulus version: '
	cmd regulus version

	section "Regulus units"
	for u in $UNITS; do
		printf '\n--- %s ---\n' "$u"
		if have systemctl; then
			printf 'is-enabled: '
			systemctl is-enabled "$u" 2>&1 || true
			printf 'is-active: '
			systemctl is-active "$u" 2>&1 || true
			printf 'is-failed: '
			systemctl is-failed "$u" 2>&1 || true
			systemctl status --no-pager --full "$u" 2>&1 || true
		else
			printf '(not available: systemctl)\n'
		fi
	done
	printf '\n--- failed units ---\n'
	if have systemctl; then
		systemctl --failed --no-pager 2>&1 || true
	else
		printf '(not available: systemctl)\n'
	fi

	section "Listening TCP ports"
	if have ss; then
		ss -ltnp 2>&1 || true
	else
		printf '(not available: ss)\n'
	fi

	section "Configuration directory"
	printf 'Path: %s\n' "$ETC"
	if [ -d "$ETC" ]; then
		ls -la "$ETC" 2>&1 || true
	else
		printf '(missing)\n'
	fi

	section "Configuration (secret values removed)"
	for f in "$ETC/config.yaml" "$ETC/agent.yaml" "$ETC/regulus.env" "$ETC/agent.env"; do
		[ -f "$f" ] || continue
		printf '\n--- %s ---\n' "$f"
		case "$f" in
		*.env)
			# Names only: a value can be a password or a token.
			sed -n 's/^[[:space:]]*\(export[[:space:]][[:space:]]*\)\{0,1\}\([A-Za-z_][A-Za-z0-9_]*\)[[:space:]]*=.*/\2=<redacted>/p' "$f" 2>/dev/null || true
			;;
		*)
			awk '
				{
					line = $0
					low = tolower(line)
					if (low ~ /^[[:space:]]*(-[[:space:]]+)?[a-z0-9_.-]*(pass|secret|token|key|dsn|database_url|url|credential)[a-z0-9_.-]*[[:space:]]*:/) {
						sub(/:[[:space:]]*.*/, ": <redacted>", line)
					}
					print line
				}
			' "$f" 2>/dev/null || true
			;;
		esac
	done

	section "Last 80 journal lines"
	if have journalctl; then
		journalctl -u regulus -u regulus-agent -n 80 --no-pager -o short-iso 2>&1 | redact_text || true
	else
		printf '(not available: journalctl)\n'
	fi
} >>"$REPORT" 2>&1

# A last pass over the whole file, for anything a command printed that the
# section above did not expect. If it fails, remove the report: a file with a
# secret in it must not be left behind.
if ! redact_text <"$REPORT" >"$REPORT.scrubbed" 2>/dev/null; then
	rm -f "$REPORT" "$REPORT.scrubbed"
	printf 'cannot remove the secret values from the report; nothing was written\n' >&2
	exit 1
fi
mv "$REPORT.scrubbed" "$REPORT" || {
	rm -f "$REPORT" "$REPORT.scrubbed"
	printf 'cannot write the report to %s\n' "$REPORT" >&2
	exit 1
}

summary_unit() {
	u=$1
	if ! have systemctl; then
		printf '  %s: (systemctl not available)\n' "$u"
		return
	fi
	active=$(systemctl is-active "$u" 2>/dev/null || true)
	enabled=$(systemctl is-enabled "$u" 2>/dev/null || true)
	[ -n "$active" ] || active=unknown
	[ -n "$enabled" ] || enabled=unknown
	printf '  %s: %s, %s\n' "$u" "$active" "$enabled"
}

DISTRO=$(lsb_release -ds 2>/dev/null | tr -d '"' || true)
[ -n "$DISTRO" ] || DISTRO=unknown
ARCH=$(uname -m 2>/dev/null || echo unknown)
VERSION=$(regulus version 2>/dev/null | head -n 1 || true)
[ -n "$VERSION" ] || VERSION='not installed'
if have ss; then
	LISTENERS=$(ss -ltn 2>/dev/null | awk 'NR > 1' | wc -l | tr -d ' ')
else
	LISTENERS=unknown
fi

printf 'Regulus real-machine check (read-only)\n'
printf 'Host: %s\n' "$HOST"
printf 'System: %s (%s)\n' "$DISTRO" "$ARCH"
printf 'Regulus: %s\n' "$VERSION"
printf 'Units:\n'
for u in $UNITS; do summary_unit "$u"; done
printf 'TCP listeners: %s\n' "$LISTENERS"
printf 'Configuration: %s (secret values removed)\n' "$ETC"
printf 'Full report: %s\n' "$REPORT"
if [ "$(id -u 2>/dev/null || echo 0)" != 0 ]; then
	printf 'Note: not root; process names and some unit details may be missing. Run it with sudo.\n'
fi
printf 'Attach the file to the [Test] issue, or read it out.\n'
