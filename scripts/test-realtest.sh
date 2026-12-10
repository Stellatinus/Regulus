#!/bin/sh
# Tests scripts/realtest/collect.sh without touching the system: the commands
# are stubs, the configuration is a temporary directory, and the report must
# not contain a secret (#440).
#
# Usage: scripts/test-realtest.sh
set -eu

here=$(cd "$(dirname "$0")" && pwd)
failures=0
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/bin" "$tmp/etc" "$tmp/out"

pass() { printf 'ok   %s\n' "$1"; }
fail() {
	printf 'FAIL %s\n' "$1"
	failures=$((failures + 1))
}

# has NAME FILE PATTERN: FILE contains PATTERN.
has() {
	if grep -Fq -- "$3" "$2"; then pass "$1"; else fail "$1"; fi
}

# hasnt NAME FILE PATTERN: FILE does not contain PATTERN.
hasnt() {
	if grep -Fq -- "$3" "$2"; then fail "$1"; else pass "$1"; fi
}

cat >"$tmp/bin/systemctl" <<'EOF'
#!/bin/sh
printf 'systemctl %s\n' "$*" >>"$REGULUS_TEST_CALLS"
case "$1" in
is-active) echo active ;;
is-enabled) echo enabled ;;
is-failed) echo active; exit 1 ;;
--failed) echo '0 loaded units listed.' ;;
status) echo "stub status for $*" ;;
*) echo "stub systemctl $*" ;;
esac
EOF
cat >"$tmp/bin/journalctl" <<'EOF'
#!/bin/sh
printf 'journalctl %s\n' "$*" >>"$REGULUS_TEST_CALLS"
echo '{"msg":"hub listening","setup_token":"tok_from_log_999"}'
echo 'a normal line'
EOF
cat >"$tmp/bin/ss" <<'EOF'
#!/bin/sh
printf 'ss %s\n' "$*" >>"$REGULUS_TEST_CALLS"
echo 'State Recv-Q Send-Q Local Address:Port Peer Address:Port Process'
echo 'LISTEN 0 4096 127.0.0.1:8080 0.0.0.0:* users:(("regulus",pid=1,fd=3))'
EOF
cat >"$tmp/bin/lsb_release" <<'EOF'
#!/bin/sh
if [ "${1:-}" = "-ds" ]; then
	echo 'Ubuntu 24.04.5 LTS'
	exit 0
fi
echo 'Distributor ID: Ubuntu'
echo 'Description:    Ubuntu 24.04.5 LTS'
echo 'Release:        24.04'
echo 'Codename:       noble'
EOF
cat >"$tmp/bin/uname" <<'EOF'
#!/bin/sh
if [ "${1:-}" = "-m" ]; then echo x86_64; else echo 'Linux testhost 6.8.0 x86_64 GNU/Linux'; fi
EOF
cat >"$tmp/bin/hostname" <<'EOF'
#!/bin/sh
echo testhost
EOF
cat >"$tmp/bin/regulus" <<'EOF'
#!/bin/sh
if [ "${1:-}" = "version" ]; then echo 'regulus 0.3.0-alpha.1'; else echo "stub regulus $*"; fi
EOF
cat >"$tmp/bin/dpkg-query" <<'EOF'
#!/bin/sh
echo 'regulus 0.3.0-alpha.1'
EOF
chmod +x "$tmp/bin/"*

cat >"$tmp/etc/config.yaml" <<'EOF'
listen: 127.0.0.1:8080
database_url: postgres://regulus:hunter2@db/regulus
github_token: ghp_secret789
tls_key: /etc/regulus/tls.key
public_url: https://hub.example
EOF
cat >"$tmp/etc/agent.yaml" <<'EOF'
hub: 10.0.0.5:8443
token: agentsecret000
EOF
cat >"$tmp/etc/regulus.env" <<'EOF'
# a comment
REGULUS_DB_PASSWORD=supersecret123
export REGULUS_UPDATE_TOKEN="tok_live_abc"
REGULUS_DATA_DIR=/var/lib/regulus
EOF
cat >"$tmp/etc/agent.env" <<'EOF'
REGULUS_AGENT_TOKEN=agenttoken456
EOF

REGULUS_REALTEST_ETC="$tmp/etc" \
	REGULUS_REALTEST_OUT="$tmp/out" \
	REGULUS_TEST_CALLS="$tmp/calls" \
	PATH="$tmp/bin:$PATH" \
	sh "$here/realtest/collect.sh" >"$tmp/stdout" 2>"$tmp/stderr" || fail "collect.sh exits 0"

report=$(sed -n 's/^Full report: //p' "$tmp/stdout")
if [ -n "$report" ] && [ -f "$report" ]; then pass "the report is written"; else fail "the report is written ($report)"; fi

has "the summary names the check" "$tmp/stdout" "Regulus real-machine check (read-only)"
has "the summary names the unit state" "$tmp/stdout" "regulus.service: active, enabled"
has "the report has the distribution" "$report" "Ubuntu 24.04.5 LTS"
has "the report has the architecture" "$report" "x86_64"
has "the report has the Regulus version" "$report" "regulus 0.3.0-alpha.1"
has "the report has the unit status" "$report" "stub status for status --no-pager --full regulus.service"
has "the report has the listeners" "$report" "127.0.0.1:8080"
has "the report has the journal" "$report" "a normal line"
has "an environment value is redacted" "$report" "REGULUS_DB_PASSWORD=<redacted>"
has "an exported environment value is redacted" "$report" "REGULUS_UPDATE_TOKEN=<redacted>"
has "a configuration value is redacted" "$report" '<redacted>'

for secret in supersecret123 tok_live_abc agenttoken456 hunter2 ghp_secret789 tok_from_log_999 agentsecret000; do
	hasnt "the report does not contain $secret" "$report" "$secret"
	hasnt "the summary does not contain $secret" "$tmp/stdout" "$secret"
done

if grep -Eq 'systemctl (restart|stop|start|enable|disable|daemon-reload)|apt-get|apt |reboot|rm -' "$tmp/calls"; then
	fail "only read commands are run"
else
	pass "only read commands are run"
fi

# shellcheck disable=SC2012 # a temporary directory with one expected file
files=$(ls "$tmp/out" | wc -l | tr -d ' ')
if [ "$files" = 1 ]; then pass "one report file is left"; else fail "one report file is left ($files)"; fi

if [ "$failures" -ne 0 ]; then
	printf '\n%d test(s) failed\n' "$failures"
	exit 1
fi
printf '\nall tests passed\n'
