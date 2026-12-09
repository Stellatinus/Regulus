#!/bin/sh
# Tests the functions of packaging/install.sh without touching the system:
# version and checksum checks, option handling and the settings file.
#
# Usage: scripts/test-install.sh
set -eu

here=$(cd "$(dirname "$0")" && pwd)
failures=0
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

REGULUS_INSTALL_SOURCED=1
export REGULUS_INSTALL_SOURCED
# shellcheck disable=SC1091
. "$here/../packaging/install.sh"
set +e # the tests check exit statuses themselves

# The database variables main() sets; set -u is on.
database=
db_host=
db_port=
db_name=
db_user=
db_sslmode=
db_sslrootcert=
db_password_file=
db_password=
db_keep=0
db_local=0
db_reuse=0
db_local_new=0
db_options=
existing=none
role=hub
assume_yes=1

pass() { printf 'ok   %s\n' "$1"; }
fail() {
	printf 'FAIL %s\n' "$1"
	failures=$((failures + 1))
}

# check NAME COMMAND...: the command must succeed.
check() {
	name=$1
	shift
	if "$@" >/dev/null 2>&1; then pass "$name"; else fail "$name"; fi
}

# check_not NAME COMMAND...: the command must fail.
check_not() {
	name=$1
	shift
	if "$@" >/dev/null 2>&1; then fail "$name"; else pass "$name"; fi
}

# equal NAME ACTUAL EXPECTED
equal() {
	if [ "$2" = "$3" ]; then pass "$1"; else fail "$1 (got '$2', want '$3')"; fi
}

# in_subshell runs a function that may call die (and so exit).
in_subshell() ( "$@" )

check "accepts a stable version" valid_version 1.2.3
check "accepts a beta version" valid_version 0.3.0-beta.1
check "accepts a snapshot version" valid_version 0.0.0-SNAPSHOT-ade16df
check_not "rejects a word" valid_version latest

# channels
equal "channel of a release" "$(channel_of 1.2.3)" stable
equal "channel of a beta" "$(channel_of 1.3.0-beta.2)" beta
equal "channel of a release candidate" "$(channel_of 1.3.0-RC.1)" beta
equal "channel of an alpha" "$(channel_of 1.4.0-alpha.1)" alpha
equal "channel of another pre-release" "$(channel_of 1.4.0-dev.5)" alpha
check_not "stable does not offer a beta" offers stable 1.3.0-beta.1
check "beta offers a release" offers beta 1.2.3
check_not "beta does not offer an alpha" offers beta 1.4.0-alpha.1
check "alpha offers a beta" offers alpha 1.3.0-beta.1
tags='v0.2.0
v0.3.0-beta.10
v0.3.0-beta.9
v0.4.0-alpha.1
v0.1.0
v0.3.0-beta.2
not-a-version'
equal "newest stable" "$(printf '%s\n' "$tags" | newest_on_channel stable)" 0.2.0
equal "newest beta (numeric order)" "$(printf '%s\n' "$tags" | newest_on_channel beta)" 0.3.0-beta.10
equal "newest alpha" "$(printf '%s\n' "$tags" | newest_on_channel alpha)" 0.4.0-alpha.1
equal "a release is newer than its beta" "$(printf 'v0.3.0-beta.10\nv0.3.0\n' | newest_on_channel beta)" 0.3.0
equal "a beta is newer than an alpha of the same version" "$(printf 'v0.3.0-beta.1\nv0.3.0-alpha.4\n' | newest_on_channel alpha)" 0.3.0-beta.1
equal "no release on the channel" "$(printf 'v0.3.0-alpha.1\n' | newest_on_channel stable)" ""
check_not "rejects an empty version" valid_version ""
check_not "rejects shell characters" valid_version '1.2.3;rm'
check_not "rejects a path" valid_version ../1.2.3

# levels (#487): stable > beta > alpha, a release candidate is beta
equal "level of a release" "$(level_rank 1.2.3)" 0
equal "level of a release candidate" "$(level_rank 1.3.0-rc.1)" 1
equal "level of an alpha" "$(level_rank 1.4.0-alpha.1)" 2
for pair in "1.1.2 1.1.3-beta.1" "1.1.2 1.1.3-alpha.1" "1.1.3-beta.1 1.1.4-alpha.1" "1.1.2 1.1.3-rc.1" "1.1.3-rc.1 1.1.4-alpha.1"; do
	# shellcheck disable=SC2086 # two words on purpose
	check "lowers the level: $pair" lowers_level $pair
done
for pair in "1.1.2 1.1.3" "1.1.3-beta.1 1.1.3-beta.2" "1.1.3-alpha.1 1.1.3-alpha.2" "1.1.3-beta.2 1.1.3" "1.1.3-alpha.2 1.1.3" "1.1.3-alpha.2 1.1.3-beta.1" "1.1.3-rc.1 1.1.4-beta.1"; do
	# shellcheck disable=SC2086
	check_not "keeps or raises the level: $pair" lowers_level $pair
done
allow_lower_level=0
assume_yes=0
check "no warning when the level does not drop" in_subshell confirm_lower_level 1.1.2 1.1.3
check_not "a drop stops without a terminal or the flag" in_subshell confirm_lower_level 1.1.2 1.1.3-alpha.1
assume_yes=1
check_not "--yes does not answer the question" in_subshell confirm_lower_level 1.1.2 1.1.3-alpha.1
allow_lower_level=1
check "--allow-lower-level goes on" in_subshell confirm_lower_level 1.1.2 1.1.3-alpha.1
allow_lower_level=0
assume_yes=1
warned=$( (confirm_lower_level 1.1.2 1.1.3-alpha.1) 2>&1 || true)
case "$warned" in
	*"stable 1.1.2"*"alpha 1.1.3-alpha.1"*"rollback"*"--channel stable"*) pass "the warning names both versions and how to go back" ;;
	*) fail "the warning names both versions and how to go back (got: $warned)" ;;
esac
fakebin=$tmp/fakebin
printf '#!/bin/sh\necho v1.1.2\n' >"$fakebin"
chmod +x "$fakebin"
equal "the installed version is read from the binary" "$(REGULUS_INSTALLED_BIN=$fakebin installed_version)" 1.1.2
equal "no installed binary, no version" "$(REGULUS_INSTALLED_BIN=$tmp/none installed_version)" ""
printf '#!/bin/sh\necho dev\n' >"$fakebin"
equal "a development build is not compared" "$(REGULUS_INSTALLED_BIN=$fakebin installed_version)" ""

# checksums
dir=$tmp/dl
mkdir -p "$dir"
printf 'package' >"$dir/regulus_1.0.0_linux_amd64.deb"
sum=$(cd "$dir" && sha256sum regulus_1.0.0_linux_amd64.deb | cut -d' ' -f1)
printf '%s  regulus_1.0.0_linux_amd64.deb\n' "$sum" >"$dir/checksums.txt"
check "accepts a matching checksum" in_subshell verify_checksum "$dir" regulus_1.0.0_linux_amd64.deb
printf 'tampered' >"$dir/regulus_1.0.0_linux_amd64.deb"
check_not "rejects a changed file" in_subshell verify_checksum "$dir" regulus_1.0.0_linux_amd64.deb
check_not "rejects a file missing from checksums.txt" in_subshell verify_checksum "$dir" regulus_1.0.0_linux_arm64.deb

# signature (#208): required by default, with the exact tag identity
version=1.0.0
file=regulus_1.0.0_linux_amd64.deb
base_url=https://example.invalid/releases
allow_unsigned=0
# shellcheck disable=SC2329 # called by verify_signature
say() { :; }
# shellcheck disable=SC2329
warn() { :; }
# The bundle: fetched into the directory, or missing.
# shellcheck disable=SC2329 # called by verify_signature
fetch() { [ "${bundle_available:-1}" = 1 ] && printf 'bundle' >"$2"; }
bundle_available=0
check_not "fails when the release has no signature file" in_subshell verify_signature "$dir"
allow_unsigned=1
check "--allow-unsigned goes on without a signature" in_subshell verify_signature "$dir"
allow_unsigned=0
bundle_available=1

# With cosign: the identity is exactly the release workflow at the tag.
# shellcheck disable=SC2329 # called by verify_signature
have() { command -v "$1" >/dev/null 2>&1 || [ "$1" = cosign ]; }
cosign_log=$tmp/cosign.args
# shellcheck disable=SC2329
cosign() {
	printf '%s\n' "$@" >"$cosign_log"
	[ "${cosign_ok:-1}" = 1 ]
}
cosign_ok=1
check "accepts a signature cosign verifies" in_subshell verify_signature "$dir"
check "cosign gets the exact tag identity" grep -qx "https://github.com/$REPO/.github/workflows/release.yml@refs/tags/v1.0.0" "$cosign_log"
check_not "cosign is not given a regular expression" grep -q -- "identity-regexp" "$cosign_log"
cosign_ok=0
check_not "rejects a signature cosign refuses (invalid or another tag)" in_subshell verify_signature "$dir"
unset -f cosign
unset -f have
have() { command -v "$1" >/dev/null 2>&1; }

# Without cosign: regulus verify-release from the package. A fake package whose
# regulus accepts only the tag v1.0.0 stands in for the real one.
# shellcheck disable=SC2329 # called by verify_signature
have() { [ "$1" != cosign ] && command -v "$1" >/dev/null 2>&1; }
if command -v dpkg-deb >/dev/null 2>&1; then
	pkg=$tmp/pkg
	mkdir -p "$pkg/DEBIAN" "$pkg/usr/bin"
	printf 'Package: regulus\nVersion: 1.0.0\nArchitecture: all\nMaintainer: test\nDescription: test\n' >"$pkg/DEBIAN/control"
	cat >"$pkg/usr/bin/regulus" <<'FAKE'
#!/bin/sh
[ "$1" = verify-release ] && [ "$2" = --tag ] && [ "$3" = v1.0.0 ] && [ -f "$4" ] && [ -f "$5" ]
FAKE
	chmod 0755 "$pkg/usr/bin/regulus"
	vdir=$tmp/verify
	mkdir -p "$vdir"
	dpkg-deb -b "$pkg" "$vdir/$file" >/dev/null 2>&1
	printf 'sums' >"$vdir/checksums.txt"
	check "accepts a signature the package's verify-release accepts" in_subshell verify_signature "$vdir"
	version=1.0.1
	check_not "rejects a signature made for another tag" in_subshell verify_signature "$vdir"
	version=1.0.0
	rm -f "$vdir/checksums.txt"
	check_not "rejects when checksums.txt is missing" in_subshell verify_signature "$vdir"
	printf 'sums' >"$vdir/checksums.txt"
	rm -rf "$vdir/verify"
	printf '#!/bin/sh\nexit 1\n' >"$pkg/usr/bin/regulus"
	dpkg-deb -b "$pkg" "$vdir/$file" >/dev/null 2>&1
	check_not "rejects when the package's verify-release refuses" in_subshell verify_signature "$vdir"
	printf 'not a package' >"$vdir/$file"
	rm -rf "$vdir/verify"
	check_not "rejects a file that is not a package" in_subshell verify_signature "$vdir"
else
	printf 'skip signature checks through the package: dpkg-deb is not installed\n'
fi
# The overrides above replaced functions of the installer: load it again.
unset -f have say warn fetch
# shellcheck disable=SC1091
. "$here/../packaging/install.sh"
set +e

# fetch: https only, unless a test server is allowed
# shellcheck disable=SC2329 # called by fetch
curl() { printf '%s\n' "$@" >"$tmp/curl.args"; }
fetch_proto='=https'
fetch https://example.invalid/x "$tmp/x"
check "downloads with https only and TLS 1.2" grep -qx -- "=https" "$tmp/curl.args"
check "downloads with TLS 1.2 at least" grep -qx -- "--tlsv1.2" "$tmp/curl.args"
unset -f curl

# architecture
# shellcheck disable=SC2329 # called by detect_arch
uname() { if [ "${1:-}" = -m ]; then echo "$fake_arch"; else command uname "$@"; fi; }
fake_arch=x86_64
equal "x86_64 is amd64" "$(detect_arch)" amd64
fake_arch=aarch64
equal "aarch64 is arm64" "$(detect_arch)" arm64
fake_arch=armv7l
check_not "rejects 32-bit arm" detect_arch
unset -f uname

# the answer about the built-in agent
builtin_agent=true
# shellcheck disable=SC2034 # read by ask_builtin_agent
assume_yes=0
ask_builtin_agent
equal "keeps an answer given by flag" "$builtin_agent" true
builtin_agent=
# shellcheck disable=SC2034
assume_yes=1
ask_builtin_agent
equal "uses the default without asking" "$builtin_agent" default

# settings file
# shellcheck disable=SC2034 # read by write_settings
SUDO=
CONFIG_DIR=$tmp/etc
builtin_agent=default
self_update=0
write_settings
check_not "the default writes nothing" test -e "$CONFIG_DIR/regulus.env"
printf 'REGULUS_LOG_LEVEL=debug\nREGULUS_BUILTIN_AGENT=true\n' >"$tmp/seed"
mkdir -p "$CONFIG_DIR"
cp "$tmp/seed" "$CONFIG_DIR/regulus.env"
builtin_agent=false
write_settings
equal "replaces the answer and keeps other settings" "$(cat "$CONFIG_DIR/regulus.env")" "REGULUS_LOG_LEVEL=debug
REGULUS_BUILTIN_AGENT=false"

builtin_agent=default
self_update=1
write_settings
equal "switches the update helper on and keeps the rest" "$(cat "$CONFIG_DIR/regulus.env")" "REGULUS_LOG_LEVEL=debug
REGULUS_BUILTIN_AGENT=false
REGULUS_UPDATES_APPLY=true
REGULUS_PLUGINS_DIR=/usr/local/lib/regulus/plugins"
write_settings
equal "does not repeat a key" "$(grep -c UPDATES_APPLY "$CONFIG_DIR/regulus.env")" 1
equal "does not repeat the plugins directory" "$(grep -c PLUGINS_DIR "$CONFIG_DIR/regulus.env")" 1
rm -f "$CONFIG_DIR/regulus.env"
role=agent write_settings
check_not "an agent is given no plugins directory (plugins are installed on hubs only)" grep -q PLUGINS_DIR "$CONFIG_DIR/regulus.env"
SUDO=
(systemctl() { echo called; }; self_update=0; enable_self_update; ) >/dev/null
rm -f "$CONFIG_DIR/regulus.env"

# #378: the installer runs host-sync, which makes the helpers' units follow a
# data_dir other than the default, once the units are enabled (the step is
# inside enable_self_update, which needs systemd); a failure of it is a warning
# and never stops the installation.
SUDO=
printf '#!/bin/sh\necho "$*" >>"%s/host-sync.log"\nexit "${FAKE_STATUS:-0}"\n' "$tmp" >"$tmp/regulus-fake"
chmod 0755 "$tmp/regulus-fake"
REGULUS_BIN="$tmp/regulus-fake"
export REGULUS_BIN
sync_data_dir >/dev/null 2>&1
equal "sync_data_dir runs the executable's host-sync" "$(cat "$tmp/host-sync.log")" "host-sync"
out=$(FAKE_STATUS=1 sync_data_dir 2>&1)
equal "a failing host-sync does not fail the installation" "$?" 0
case $out in *"sudo regulus host-sync"*) pass "a failing host-sync says how to run it" ;; *) fail "a failing host-sync says how to run it" ;; esac
REGULUS_BIN="$tmp/none"
sync_data_dir >/dev/null 2>&1
equal "no executable, nothing to run" "$?" 0
unset REGULUS_BIN
check "enable_self_update ends with the data_dir step" sh -c 'awk "/^enable_self_update\\(\\)/,/^}/" "$1" | grep -q "^	sync_data_dir\$"' _ "$here/../packaging/install.sh"

# the port to wait for
printf 'listen: "127.0.0.1:9090" # comment\nbuiltin_agent: true\n' >"$CONFIG_DIR/config.yaml"
equal "reads the port from config.yaml" "$(REGULUS_LISTEN="" listen_port)" 9090
equal "the environment wins for the port" "$(REGULUS_LISTEN=:7000 listen_port)" 7000
only_here() { (REGULUS_LISTEN=$1 && local_only); }
check "127.0.0.1 is this server only" only_here 127.0.0.1:8080
check "[::1] is this server only" only_here '[::1]:8080'
check_not "a port alone is every interface" only_here :8080
check_not "a LAN address is not this server only" only_here 10.0.0.5:8080
equal "plain HTTP without tls_cert" "$(REGULUS_TLS_CERT="" dashboard_scheme)" http
printf 'listen: ":8443"\ntls_cert: /etc/regulus/tls/cert.pem\n' >"$CONFIG_DIR/config.yaml"
equal "HTTPS with tls_cert in config.yaml" "$(REGULUS_TLS_CERT="" dashboard_scheme)" https
rm -f "$CONFIG_DIR/config.yaml"
equal "the built-in default is loopback" "$(REGULUS_LISTEN="" listen_address)" 127.0.0.1:8080
printf 'REGULUS_LISTEN=:9100\n' >"$CONFIG_DIR/regulus.env"
equal "the settings file of the service wins over the default" "$(REGULUS_LISTEN="" listen_address)" :9100
rm -f "$CONFIG_DIR/regulus.env"

# keep_old_listen (packaging/scripts/preinstall.sh): an upgrade keeps the
# address of a hub that listened on every interface.
keep_old() { (REGULUS_PREINSTALL_SOURCED=1 . "$here/../packaging/scripts/preinstall.sh" && keep_old_listen "$1") >/dev/null 2>&1; }
up=$tmp/upgrade
mkdir -p "$up"
printf 'listen: ":8080"\n' >"$up/config.yaml"
keep_old "$up"
equal "the old packaged :8080 is kept" "$(grep -c '^REGULUS_LISTEN=:8080$' "$up/regulus.env")" 1
keep_old "$up"
equal "it is kept once" "$(grep -c '^REGULUS_LISTEN=' "$up/regulus.env")" 1
rm -f "$up/regulus.env"
printf 'builtin_agent: true\n' >"$up/config.yaml"
keep_old "$up"
equal "a file without listen (the old default applied) is kept too" "$(grep -c '^REGULUS_LISTEN=:8080$' "$up/regulus.env")" 1
rm -f "$up/regulus.env"
printf 'listen: "127.0.0.1:8080"\n' >"$up/config.yaml"
keep_old "$up"
check_not "an address chosen on purpose is left alone" test -e "$up/regulus.env"
printf 'listen: ":8080"\n' >"$up/config.yaml"
printf 'REGULUS_LISTEN=10.0.0.5:8080\n' >"$up/regulus.env"
keep_old "$up"
equal "an address in the settings file is left alone" "$(cat "$up/regulus.env")" "REGULUS_LISTEN=10.0.0.5:8080"
rm -f "$up/regulus.env"
echo agent >"$up/role"
keep_old "$up"
check_not "an agent is left alone" test -e "$up/regulus.env"
rm -f "$up/role"
rm -f "$up/config.yaml"
keep_old "$up"
check_not "a first install writes nothing" test -e "$up/regulus.env"

# The version being replaced decides (#397): from 0.3.0 on the loopback default
# is the packaged one, so a missing or removed listen line is meant.
keep_old_v() { (REGULUS_PREINSTALL_SOURCED=1 . "$here/../packaging/scripts/preinstall.sh" && keep_old_listen "$1" "$2") >/dev/null 2>&1; }
printf 'builtin_agent: true\n' >"$up/config.yaml"
rm -f "$up/regulus.env"
keep_old_v "$up" 0.3.0-alpha.1
check_not "an upgrade from 0.3.0-alpha.1 does not reopen the dashboard" test -e "$up/regulus.env"
keep_old_v "$up" 1:0.4.2
check_not "an epoch and a later version do not either" test -e "$up/regulus.env"
keep_old_v "$up" 0.2.0-alpha.1
equal "an upgrade from 0.2.0-alpha.1 keeps :8080" "$(grep -c '^REGULUS_LISTEN=:8080$' "$up/regulus.env")" 1
rm -f "$up/regulus.env"
keep_old_v "$up" 0.2.0~alpha.1
equal "the rpm spelling of a pre-release is read" "$(grep -c '^REGULUS_LISTEN=:8080$' "$up/regulus.env")" 1
rm -f "$up/regulus.env"
keep_old_v "$up" ""
equal "an unknown old version acts as before" "$(grep -c '^REGULUS_LISTEN=:8080$' "$up/regulus.env")" 1
rm -f "$up/regulus.env" "$up/config.yaml"

# the agent role
equal "adds the default port" "$(normalize_hub hub.example)" hub.example:8443
equal "keeps the given port" "$(normalize_hub hub.example:9000)" hub.example:9000
equal "accepts a URL" "$(normalize_hub https://hub.example:9000/)" hub.example:9000
equal "accepts an IPv4 address" "$(normalize_hub 10.0.0.5:8443)" 10.0.0.5:8443
equal "accepts an IPv6 address in brackets" "$(normalize_hub '[::1]:8443')" '[::1]:8443'
equal "adds the port to a bracketed IPv6 address" "$(normalize_hub '[fd00::1]')" '[fd00::1]:8443'
check_not "rejects an empty address" normalize_hub ""
check_not "rejects a port of zero" normalize_hub hub.example:0
check_not "rejects a port that is too large" normalize_hub hub.example:70000
check_not "rejects a port that is not a number" normalize_hub hub.example:http
check_not "rejects a missing host" normalize_hub :8443
check_not "rejects an IPv6 address without brackets" normalize_hub fd00::1:8443
check_not "rejects shell characters in the address" normalize_hub 'hub;rm:8443'
check_not "rejects spaces in the address" normalize_hub 'hub example:8443'

check "accepts a token" valid_token Ab3_-xYz0123456789
check_not "rejects an empty token" valid_token ""
check_not "rejects shell characters in a token" valid_token 'abc;rm -rf /'
fp=sha256:$(printf 'a%.0s' $(seq 1 64))
check "accepts a fingerprint" valid_fingerprint "$fp"
check_not "rejects a fingerprint without the prefix" valid_fingerprint "${fp#sha256:}"
check_not "rejects a short fingerprint" valid_fingerprint sha256:abcd
check_not "rejects a fingerprint that is not hex" valid_fingerprint "sha256:$(printf 'z%.0s' $(seq 1 64))"

# shellcheck disable=SC2034 # read by check_agent_args
hub=hub.example
# shellcheck disable=SC2034
token=abc
# shellcheck disable=SC2034
ca_fingerprint=$fp
check "accepts complete agent options" in_subshell check_agent_args
hub=
check_not "needs the hub address" in_subshell check_agent_args
# shellcheck disable=SC2034
hub=hub.example
token=
check_not "needs a token" in_subshell check_agent_args
# shellcheck disable=SC2034
token=abc
ca_fingerprint=
check_not "needs the CA fingerprint" in_subshell check_agent_args
# shellcheck disable=SC2034
ca_fingerprint=sha256:00
check_not "rejects a bad CA fingerprint" in_subshell check_agent_args

# the role file read by the package scripts
# shellcheck disable=SC2034 # read by set_role
SUDO=
CONFIG_DIR=$tmp/etc-role
# shellcheck disable=SC2034
role=agent
set_role
equal "the agent role is recorded" "$(cat "$CONFIG_DIR/role")" agent
# shellcheck disable=SC2034
role=hub
set_role
check_not "the hub role removes the record" test -e "$CONFIG_DIR/role"

# options
# The script is sourced here, so the children must not inherit that switch.
run_script() { env -u REGULUS_INSTALL_SOURCED sh "$here/../packaging/install.sh" "$@"; }
check "shows the help" run_script --help
check_not "rejects an unknown option" run_script --nope
check_not "needs a value for --version" run_script --version
check_not "rejects an unknown role" run_script --role server
check_not "the agent role needs a hub" run_script --role agent --token abc --ca-fingerprint "$fp"
check_not "the agent role needs a token" run_script --role agent --hub hub.example --ca-fingerprint "$fp"
check_not "the agent role needs a fingerprint" run_script --role agent --hub hub.example --token abc
check_not "the hub role takes no token" run_script --role hub --token abc
check_not "the agent role takes no built-in agent flag" run_script --role agent --hub hub.example --token abc --ca-fingerprint "$fp" --no-builtin-agent

# ---------------------------------------------------------------- database

check "accepts a host name" valid_db_host db.example.com
check "accepts an IPv4 address" valid_db_host 10.0.0.5
check "accepts an IPv6 address" valid_db_host fd00::5
check_not "rejects an empty host" valid_db_host ""
check_not "rejects shell characters in a host" valid_db_host 'db;rm'
check_not "rejects a host that looks like an option" valid_db_host -x
check "accepts port 5432" valid_db_port 5432
check_not "rejects port 0" valid_db_port 0
check_not "rejects port 65536" valid_db_port 65536
check_not "rejects a port that is not a number" valid_db_port 54x2
check_not "rejects a very long port" valid_db_port 0000000005432
check "accepts a database name" valid_db_ident regulus_prod-1.a
check_not "rejects a name with a space" valid_db_ident 'a b'
check_not "rejects a name with a quote" valid_db_ident "a'b"
check_not "rejects a name that looks like an option" valid_db_ident -x
check "accepts verify-full" valid_db_sslmode verify-full
check_not "rejects an unknown sslmode" valid_db_sslmode sometimes
check "accepts an absolute CA path" valid_db_path /etc/ssl/db-ca.pem
check_not "rejects a relative CA path" valid_db_path ca.pem
check_not "rejects spaces in a CA path" valid_db_path '/etc/my ca.pem'

# check_database_args: role, database, host, port, sslmode, password file
args_case() {
	role=$1 database=$2 db_host=$3 db_port=$4 db_sslmode=$5 db_password_file=$6 db_name= db_user= db_sslrootcert=
	( check_database_args )
}
check "no database option is fine" args_case hub "" "" "" "" ""
check "sqlite alone is fine" args_case hub sqlite "" "" "" ""
check "postgres with a host is fine" args_case hub postgres db.example 5433 require ""
check_not "an unknown database is refused" args_case hub mysql "" "" "" ""
check_not "a PostgreSQL option with sqlite is refused" args_case hub sqlite db.example "" "" ""
check_not "a PostgreSQL option without --database is refused" args_case hub "" db.example "" "" ""
check_not "the agent role takes --database" args_case agent postgres "" "" "" ""
check_not "the agent role takes the PostgreSQL options" args_case agent "" db.example "" "" ""
check_not "a bad port is refused" args_case hub postgres db.example 99999 "" ""
check_not "a bad sslmode is refused" args_case hub postgres db.example "" maybe ""
check_not "a missing password file is refused" args_case hub postgres db.example "" "" "$tmp/no-such-file"
role=hub

# prepare_database on a new installation
# shellcheck disable=SC2329 # replaces the real one for the tests below
dpkg() { return 1; }
SUDO=
CONFIG_DIR=$tmp/db-etc
DATA_DIR=$tmp/db-var
mkdir -p "$CONFIG_DIR" "$DATA_DIR"
reset_db() {
	database= db_host= db_port= db_name= db_user= db_sslmode= db_sslrootcert= db_password_file= db_password= db_keep=0 db_local=0 db_reuse=0 db_local_new=0 db_options= existing=none
}
reset_db
assume_yes=1
prepare_database
equal "a new installation without answers uses SQLite" "$database" sqlite
equal "SQLite asks for nothing and stores nothing" "$db_password$db_host" ""

secret='p"a\ss $word#1'
printf '%s\n' "$secret" >"$tmp/pw"
chmod 600 "$tmp/pw"
reset_db
database=postgres db_host=db.example db_password_file=$tmp/pw db_options=x
prepare_database
equal "PostgreSQL gets the default port" "$db_port" 5432
equal "PostgreSQL gets the default database" "$db_name" regulus
equal "PostgreSQL gets the default user" "$db_user" regulus
equal "PostgreSQL gets the default TLS mode" "$db_sslmode" prefer
equal "the password comes from the file, first line" "$db_password" "$secret"

reset_db
database=postgres db_host=db.example db_options=x
(REGULUS_DATABASE_PASSWORD=from-env; prepare_database; [ "$db_password" = from-env ] && [ -z "${REGULUS_DATABASE_PASSWORD:-}" ]) >/dev/null 2>&1
equal "the password can come from the environment, and is then unset" "$?" 0
reset_db
database=postgres db_host=db.example db_options=x
check_not "without a password source and without a terminal it stops" in_subshell prepare_database
reset_db
database=postgres db_options=x db_password_file=$tmp/pw
check_not "PostgreSQL without a host stops" in_subshell prepare_database
: >"$tmp/empty"
reset_db
database=postgres db_host=db.example db_options=x db_password_file=$tmp/empty
check_not "an empty password file stops" in_subshell prepare_database
printf 'bad\001pw\n' >"$tmp/ctl"
reset_db
database=postgres db_host=db.example db_options=x db_password_file=$tmp/ctl
check_not "a password with a control character stops" in_subshell prepare_database

# the settings file
reset_db
database=postgres db_host=db.example db_port=5433 db_name=hub db_user=hubuser db_sslmode=verify-full db_sslrootcert=/etc/ssl/ca.pem db_password=$secret
builtin_agent=default
self_update=0
env_file=$CONFIG_DIR/regulus.env
rm -f "$env_file"
write_settings
equal "the environment file is 0640" "$(stat -c %a "$env_file")" 640
equal "the type is stored" "$(grep -c '^REGULUS_DATABASE_TYPE=postgres$' "$env_file")" 1
equal "the host is stored" "$(grep -c '^REGULUS_DATABASE_HOST=db.example$' "$env_file")" 1
equal "the user is stored" "$(grep -c '^REGULUS_DATABASE_USER=hubuser$' "$env_file")" 1
equal "the CA file is stored" "$(grep -c '^REGULUS_DATABASE_SSLROOTCERT=/etc/ssl/ca.pem$' "$env_file")" 1
equal "the password is quoted and escaped" "$(grep '^REGULUS_DATABASE_PASSWORD=' "$env_file")" 'REGULUS_DATABASE_PASSWORD="p\"a\\ss $word#1"'
check_not "config.yaml is not written" test -e "$CONFIG_DIR/config.yaml"
write_settings
equal "a second run does not repeat the password" "$(grep -c '^REGULUS_DATABASE_PASSWORD=' "$env_file")" 1

# an installation that exists keeps its database
rm -f "$env_file"
printf 'REGULUS_LOG_LEVEL=debug\nREGULUS_DATABASE_TYPE=postgres\nREGULUS_DATABASE_HOST=old.example\n' >"$env_file"
equal "an existing PostgreSQL installation is recognised" "$(existing_backend)" postgres
before=$(cksum <"$env_file")
reset_db
database=sqlite
check_not "SQLite over an existing PostgreSQL installation is refused" in_subshell prepare_database
msg=$( (prepare_database) 2>&1 || true)
case "$msg" in
	*"already uses postgres"*"Nothing was changed"*"#124"*) pass "the refusal explains and points to the migration feature" ;;
	*) fail "the refusal explains and points to the migration feature (got: $msg)" ;;
esac
equal "the refused run touched nothing" "$(cksum <"$env_file")" "$before"
reset_db
prepare_database
equal "a re-run without --database keeps PostgreSQL" "$database" postgres
equal "and keeps the choice as it is" "$db_keep" 1
write_settings
equal "the environment file is unchanged by a kept choice" "$(cksum <"$env_file")" "$before"
# only what is given changes on an existing PostgreSQL installation
reset_db
database=postgres db_port=5444 db_options=x
prepare_database
equal "a changed option does not bring the defaults back" "$db_name$db_user$db_sslmode" ""
write_settings
equal "the given option is updated" "$(grep -c '^REGULUS_DATABASE_PORT=5444$' "$env_file")" 1
equal "the other options stay" "$(grep -c '^REGULUS_DATABASE_HOST=old.example$' "$env_file")" 1

rm -f "$env_file"
: >"$DATA_DIR/regulus.db"
equal "an existing SQLite installation is recognised" "$(existing_backend)" sqlite
reset_db
database=postgres db_host=db.example db_options=x db_password_file=$tmp/pw
check_not "PostgreSQL over an existing SQLite installation is refused" in_subshell prepare_database
reset_db
prepare_database
equal "a re-run without --database keeps SQLite" "$database" sqlite
rm -f "$DATA_DIR/regulus.db"
printf 'agent\n' >"$CONFIG_DIR/role"
equal "an agent installation has no database" "$(existing_backend)" none
rm -f "$CONFIG_DIR/role"

# The password never appears in the arguments of a command, in the output, or
# in a trace. The shims record the arguments of the external commands the
# script runs; builtins (printf, read, test) start no process.
shim=$tmp/shim
cmdlog=$tmp/cmds.log
mkdir -p "$shim"
: >"$cmdlog"
for c in grep sed mv install mktemp cat head tail stat tr cut rm chmod; do
	real=$(command -v "$c") || continue
	printf '#!/bin/sh\nprintf "%%s\\n" "%s $*" >>"%s"\nexec %s "$@"\n' "$c" "$cmdlog" "$real" >"$shim/$c"
	chmod +x "$shim/$c"
done
cat >"$shim/dpkg-deb" <<EOF
#!/bin/sh
# dpkg-deb -x PACKAGE DIR: puts the fake binary in DIR
mkdir -p "\$3/usr/bin"
cp "$tmp/fake-regulus" "\$3/usr/bin/regulus"
chmod +x "\$3/usr/bin/regulus"
EOF
chmod +x "$shim/dpkg-deb"
cat >"$tmp/fake-regulus" <<EOF
#!/bin/sh
if [ "\$1 \$2" = "db -h" ]; then exit \${FAKE_HAS_DB:-0}; fi
printf '%s\n' "regulus \$*" >>"$cmdlog"
printf '%s\n' "env-password=\$REGULUS_DATABASE_PASSWORD env-host=\$REGULUS_DATABASE_HOST" >>"$tmp/fake-env.log"
echo "Database: PostgreSQL (fake)"
[ "\${FAKE_CHECK_RC:-0}" = 0 ] || echo "regulus: database check failed: authentication failed: wrong password for this user" >&2
exit \${FAKE_CHECK_RC:-0}
EOF
chmod +x "$tmp/fake-regulus"

work=$tmp/work
mkdir -p "$work"
file=regulus_1.0.0_linux_amd64.deb
version=1.0.0
: >"$work/$file"
leak_driver=$tmp/driver.sh
cat >"$leak_driver" <<EOF
REGULUS_INSTALL_SOURCED=1
. "$here/../packaging/install.sh"
set +e
SUDO=
CONFIG_DIR=$tmp/leak-etc
DATA_DIR=$tmp/leak-var
dpkg() { return 1; }
mkdir -p "\$CONFIG_DIR" "\$DATA_DIR"
assume_yes=1 role=hub
database=postgres db_host=db.example db_port= db_name= db_user= db_sslmode= db_sslrootcert= db_password= db_keep=0 db_local=0 db_reuse=0 db_local_new=0
db_password_file=$tmp/pw db_options=x builtin_agent=default self_update=0
work=$work file=$file version=$version
prepare_database
precheck_database
write_settings
printf 'finished\n'
EOF
: >"$tmp/fake-env.log"
out=$(PATH="$shim:$PATH" FAKE_HAS_DB=0 FAKE_CHECK_RC=0 sh -x "$leak_driver" 2>&1)
case "$out" in
	*finished*) pass "the database steps run to the end" ;;
	*) fail "the database steps run to the end ($out)" ;;
esac
case "$out" in
	*'p"a'* | *'ss $word'*) fail "the password is not in the output or the sh -x trace" ;;
	*) pass "the password is not in the output or the sh -x trace" ;;
esac
if grep -q 'ss \$word' "$cmdlog" || grep -q 'p"a' "$cmdlog"; then
	fail "the password is not in the arguments of any command"
else
	pass "the password is not in the arguments of any command"
fi
equal "the checked binary got the password in its environment" "$(grep -c -F "env-password=$secret" "$tmp/fake-env.log")" 1
equal "the binary was run to check" "$(grep -c '^regulus db check' "$cmdlog")" 1
equal "the settings were written after the check" "$(grep -c '^REGULUS_DATABASE_PASSWORD=' "$tmp/leak-etc/regulus.env")" 1
equal "the environment file keeps mode 0640" "$(stat -c %a "$tmp/leak-etc/regulus.env")" 640

# the check before installing
reset_db
SUDO=
database=postgres db_host=db.example db_port=5432 db_name=regulus db_user=regulus db_sslmode=prefer db_password=x
PATH="$shim:$PATH" FAKE_HAS_DB=0 FAKE_CHECK_RC=0 in_subshell precheck_database >/dev/null 2>&1
equal "a good check lets the installation go on" "$?" 0
out=$(PATH="$shim:$PATH" FAKE_HAS_DB=0 FAKE_CHECK_RC=1 in_subshell precheck_database 2>&1)
rc=$?
equal "a failed check stops the installation" "$rc" 1
case "$out" in
	*"wrong password"*"nothing was installed or changed"*) pass "the failure shows the cause and says nothing was changed" ;;
	*) fail "the failure shows the cause and says nothing was changed ($out)" ;;
esac
out=$(PATH="$shim:$PATH" FAKE_HAS_DB=2 in_subshell precheck_database 2>&1)
case "$out" in
	*"cannot use PostgreSQL"*) pass "a release without PostgreSQL support is refused" ;;
	*) fail "a release without PostgreSQL support is refused ($out)" ;;
esac
db_keep=1
PATH="$shim:$PATH" FAKE_CHECK_RC=1 in_subshell precheck_database >/dev/null 2>&1
equal "a kept choice is not checked before the install" "$?" 0
db_keep=0 database=sqlite
PATH="$shim:$PATH" FAKE_CHECK_RC=1 in_subshell precheck_database >/dev/null 2>&1
equal "SQLite is not checked" "$?" 0

# the options on the command line
check_not "needs a value for --database" run_script --database
check_not "rejects an unknown database" run_script --database mysql
check_not "PostgreSQL options with sqlite are refused" run_script --database sqlite --db-host db.example
check_not "PostgreSQL options without --database are refused" run_script --db-host db.example
check_not "the agent role takes no database" run_script --role agent --hub hub.example --token abc --ca-fingerprint "$fp" --database postgres
check_not "the agent role takes no PostgreSQL option" run_script --role agent --hub hub.example --token abc --ca-fingerprint "$fp" --db-host db.example
check_not "a bad port is refused" run_script --database postgres --db-host db.example --db-port 70000
check_not "a bad TLS mode is refused" run_script --database postgres --db-host db.example --db-sslmode sometimes
check_not "a password file that does not exist is refused" run_script --database postgres --db-host db.example --database-password-file "$tmp/none"
check_not "the password is not an option" run_script --database postgres --db-host db.example --db-password hunter2

# ---------------------------------------------------------------- --db-local

# local_args ROLE DATABASE HOST PASSWORD_FILE LOCAL REUSE SSLROOTCERT
local_args() {
	role=$1 database=$2 db_host=$3 db_password_file=$4 db_local=$5 db_reuse=$6 db_sslrootcert=$7 db_port= db_sslmode= db_name= db_user=
	( check_database_args )
}
check "--db-local alone is fine" local_args hub "" "" "" 1 0 ""
check "--db-local with --database postgres is fine" local_args hub postgres "" "" 1 0 ""
check "--db-local --db-reuse with a password file is fine" local_args hub "" "" "$tmp/pw" 1 1 ""
check_not "--db-local with sqlite is refused" local_args hub sqlite "" "" 1 0 ""
check_not "--db-local with a host is refused" local_args hub "" db.example "" 1 0 ""
check_not "--db-local with a CA file is refused" local_args hub "" "" "" 1 0 /etc/ssl/ca.pem
check_not "--db-local generates the password, so a password file is refused" local_args hub "" "" "$tmp/pw" 1 0 ""
check_not "--db-reuse without --db-local is refused" local_args hub postgres db.example "" 0 1 ""
check_not "the agent role takes --db-local" local_args agent "" "" "" 1 0 ""
db_local=0 db_reuse=0 db_password_file= db_sslrootcert= db_host= database=

# a generated password
p1=$(generate_db_password)
p2=$(generate_db_password)
equal "a generated password has 32 characters" "${#p1}" 32
case "$p1" in
	*[!A-Za-z0-9]*) fail "a generated password has only letters and digits ($p1)" ;;
	*) pass "a generated password has only letters and digits" ;;
esac
if [ "$p1" != "$p2" ]; then pass "two generated passwords differ"; else fail "two generated passwords differ"; fi

# setup_local_database with the system replaced by stubs. pg_sql reads the SQL
# from its standard input, as the real one does, and answers the two questions
# about the role and the database from FAKE_ROLE and FAKE_DB.
pg_log=$tmp/pg-args
pg_sql_log=$tmp/pg-sql
pg_calls=$tmp/pg-calls
reset_pg() { : >"$pg_log"; : >"$pg_sql_log"; : >"$pg_calls"; }
# shellcheck disable=SC2329 # the stubs replace the real functions
pg_sql() {
	printf '%s\n' "$*" >>"$pg_log"
	sql=$(cat)
	case "$sql" in
		*"FROM pg_roles"*) printf '%s\n' "${FAKE_ROLE:-}" ;;
		*"FROM pg_database"*) printf '%s\n' "${FAKE_DB:-}" ;;
		*)
			printf '%s\n' "$sql" >>"$pg_sql_log"
			return "${FAKE_SQL_RC:-0}"
			;;
	esac
}
# shellcheck disable=SC2329
pg_install() { echo install >>"$pg_calls"; return "${FAKE_INSTALL_RC:-0}"; }
# shellcheck disable=SC2329
pg_wait_ready() { return "${FAKE_READY_RC:-0}"; }
db_user=regulus db_name=regulus db_port=5432

run_local() { ( setup_local_database; printf '%s' "$db_password" >"$tmp/generated" ) >"$tmp/local-out" 2>&1; }

reset_pg
rm -f "$tmp/generated"
db_reuse=0 db_password=
FAKE_ROLE= FAKE_DB= run_local
equal "a new role and database are created" "$?" 0
generated=$(cat "$tmp/generated")
equal "the password was generated" "${#generated}" 32
case "$(cat "$pg_sql_log")" in
	*'CREATE ROLE "regulus" LOGIN PASSWORD'*'CREATE DATABASE "regulus" OWNER "regulus"'*) pass "the role and the database are created and owned by the role" ;;
	*) fail "the role and the database are created and owned by the role ($(cat "$pg_sql_log"))" ;;
esac
case "$(cat "$pg_sql_log")" in
	*"$generated"*) pass "the password reaches PostgreSQL on standard input" ;;
	*) fail "the password reaches PostgreSQL on standard input" ;;
esac
case "$(cat "$pg_sql_log")" in
	*"CREATE EXTENSION IF NOT EXISTS citext"*) pass "citext is enabled" ;;
	*) fail "citext is enabled" ;;
esac
if grep -qF "$generated" "$pg_log" "$tmp/local-out"; then
	fail "the password is in no command argument and not printed"
else
	pass "the password is in no command argument and not printed"
fi
# pg_sql takes the database as its argument; the questions about the role and
# the database use the default one, the extension must name the new database.
if grep -qx regulus "$pg_log"; then pass "the extension is created in the new database, not elsewhere"; else fail "the extension is created in the new database, not elsewhere"; fi
equal "PostgreSQL was already there, nothing was installed" "$(cat "$pg_calls")" ""

# an existing role or database is refused, and nothing is created
reset_pg
db_password=
FAKE_ROLE=1 FAKE_DB= run_local
equal "an existing role stops it" "$?" 1
case "$(cat "$tmp/local-out")" in
	*"role regulus already exists"*"Nothing was changed"*) pass "an existing role is explained" ;;
	*) fail "an existing role is explained ($(cat "$tmp/local-out"))" ;;
esac
equal "an existing role: nothing was created" "$(cat "$pg_sql_log")" ""
reset_pg
FAKE_ROLE= FAKE_DB=1 run_local
equal "an existing database stops it" "$?" 1
equal "an existing database: nothing was created" "$(cat "$pg_sql_log")" ""

# --db-reuse uses what exists and keeps the password it was given
reset_pg
db_reuse=1 db_password=given-password
FAKE_ROLE=1 FAKE_DB=1 run_local
equal "--db-reuse accepts an existing role and database" "$?" 0
equal "--db-reuse keeps the given password" "$(cat "$tmp/generated")" given-password
case "$(cat "$pg_sql_log")" in
	*"CREATE ROLE"* | *"CREATE DATABASE"*) fail "--db-reuse creates nothing" ;;
	*) pass "--db-reuse creates nothing" ;;
esac
case "$(cat "$pg_sql_log")" in
	*"CREATE EXTENSION IF NOT EXISTS citext"*) pass "--db-reuse still makes sure citext is there" ;;
	*) fail "--db-reuse still makes sure citext is there" ;;
esac
FAKE_ROLE= FAKE_DB=1 run_local
equal "--db-reuse needs the role to exist" "$?" 1
FAKE_ROLE=1 FAKE_DB= run_local
equal "--db-reuse needs the database to exist" "$?" 1
db_reuse=0 db_password=

# PostgreSQL is installed only when it is missing, and a failure is reported
reset_pg
(
	# shellcheck disable=SC2329
	have() { return 1; }
	FAKE_ROLE= FAKE_DB= run_local
)
equal "a missing PostgreSQL is installed" "$(cat "$pg_calls")" install
reset_pg
(
	# shellcheck disable=SC2329
	have() { return 1; }
	FAKE_INSTALL_RC=1 FAKE_ROLE= FAKE_DB= run_local
	exit $?
)
equal "a failed apt install stops it before anything is created" "$?:$(cat "$pg_sql_log")" "1:"
reset_pg
FAKE_READY_RC=1 run_local
equal "a PostgreSQL that does not answer stops it" "$?" 1
reset_pg
FAKE_SQL_RC=1 FAKE_ROLE= FAKE_DB= run_local
equal "a failed creation stops it" "$?" 1

# prepare_database with --db-local: a new installation, and a re-run
reset_db
database=postgres db_local=1
prepare_database >/dev/null 2>&1
equal "--db-local on a new server creates the database" "$db_local_new" 1
equal "--db-local uses this server" "$db_host" 127.0.0.1
equal "--db-local needs no password from the user" "$db_password" ""
existing_backend() { printf '%s\n' "${FAKE_EXISTING:-none}"; }
reset_db
database=postgres db_local=1
FAKE_EXISTING=postgres prepare_database >/dev/null 2>&1
equal "a re-run on a PostgreSQL installation creates nothing" "$db_local_new" 0
equal "a re-run on a PostgreSQL installation keeps the settings" "$db_keep" 1
reset_db
database=postgres db_local=1
(FAKE_EXISTING=sqlite prepare_database) >/dev/null 2>&1
equal "--db-local on a SQLite installation is refused" "$?" 1
reset_db

# on the command line
check_not "--db-local with sqlite is refused" run_script --db-local --database sqlite
check_not "--db-local with a host is refused" run_script --db-local --db-host db.example
check_not "--db-reuse alone is refused" run_script --db-reuse
check_not "the agent role takes no --db-local" run_script --role agent --hub hub.example --token abc --ca-fingerprint "$fp" --db-local
help_lists() { run_script --help | grep -q -- "$1"; }
check "the help lists --db-local" help_lists --db-local
check "the help lists --db-reuse" help_lists --db-reuse

# The report at the end of a hub installation (#421, #422). The system is
# replaced by stubs: journalctl has an old setup token, systemctl says whether
# the unit is active, and wait_for_hub records that it was called.
report_case() { # first_install was_active unit_now hub_answers
	(
		CONFIG_DIR=$tmp/report-etc
		mkdir -p "$CONFIG_DIR"
		SUDO=
		version=9.9.9
		first_install=$1
		was_active=$2
		unit_now=$3
		answers=$4
		REGULUS_LISTEN=127.0.0.1:8080
		REGULUS_TLS_CERT=
		export REGULUS_LISTEN REGULUS_TLS_CERT
		hostname() { echo 10.0.0.9; }
		journalctl() { echo 'level=INFO msg="setup" setup_token=OLDTOKEN123'; }
		systemctl() { [ "$unit_now" = active ]; }
		wait_for_hub() { echo waited >>"$tmp/waited"; [ "$answers" = yes ]; }
		report 2>&1
	)
}
rm -f "$tmp/waited"
out=$(report_case 0 1 active yes)
case $out in *"Setup token"*) fail "an upgrade prints no setup token" ;; *) pass "an upgrade prints no setup token" ;; esac
case $out in *"first admin"*) fail "an upgrade does not say to create the first admin" ;; *) pass "an upgrade does not say to create the first admin" ;; esac
case $out in *"9.9.9 is installed and running"*"127.0.0.1:8080"*) pass "an upgrade prints the version and the dashboard address" ;; *) fail "an upgrade prints the version and the dashboard address" ;; esac
out=$(report_case 1 0 active yes)
case $out in *"Setup token: OLDTOKEN123"*) pass "a first installation prints the setup token" ;; *) fail "a first installation prints the setup token" ;; esac
case $out in *"create the first admin"*) pass "a first installation says to create the first admin" ;; *) fail "a first installation says to create the first admin" ;; esac
# A service that was stopped before and is stopped after is left as it was.
rm -f "$tmp/waited"
out=$(report_case 0 0 inactive no)
case $out in *warning*) fail "a service left stopped gives no warning" ;; *) pass "a service left stopped gives no warning" ;; esac
case $out in *"left stopped"*"systemctl start regulus"*) pass "a service left stopped says so and how to start it" ;; *) fail "a service left stopped says so and how to start it" ;; esac
check_not "a service left stopped is not waited for" test -e "$tmp/waited"
# An active service that does not answer still warns.
out=$(report_case 0 1 active no)
case $out in *"did not answer within 30 seconds"*) pass "an active service that does not answer still warns" ;; *) fail "an active service that does not answer still warns" ;; esac
out=$(report_case 0 1 inactive no)
case $out in *"did not answer within 30 seconds"*) pass "a service that stopped during the upgrade still warns" ;; *) fail "a service that stopped during the upgrade still warns" ;; esac

# --uninstall (#391): the system is replaced by stubs that write what they were
# asked to do to a log, and the directories are temporary ones.
uninstall_case() { # role delete_data assume_yes  -> prints the log; the status is the function's
	(
		CONFIG_DIR=$tmp/un-etc
		AGENT_DATA_DIR=$tmp/un-data
		DATA_DIR=$tmp/un-nohub
		SUDO=
		rm -rf "$CONFIG_DIR" "$AGENT_DATA_DIR" "$tmp/un-log"
		mkdir -p "$CONFIG_DIR" "$AGENT_DATA_DIR"
		echo key >"$AGENT_DATA_DIR/agent.key"
		[ -z "$1" ] || echo "$1" >"$CONFIG_DIR/role"
		delete_data=$2
		assume_yes=$3
		log() { echo "$*" >>"$tmp/un-log"; }
		systemctl() { log "systemctl $*"; }
		purge_package() { log "purge regulus"; }
		remove_system_user() { log "deluser regulus"; }
		id() { return 0; }
		package_installed() { return 0; }
		running_systemd() { return 0; }
		can_ask() { return 1; }
		fetch() { log "NETWORK $*"; return 1; } # the hub, GitHub: nothing is needed
		uninstall >"$tmp/un-out" 2>&1
		status=$?
		[ ! -f "$tmp/un-log" ] || cat "$tmp/un-log"
		return $status
	)
}
un_has() { printf '%s\n' "$out" | grep -q -- "$1"; }

out=$(uninstall_case "" 0 1); st=$?
equal "uninstall refuses a server that is not an agent" "$st" 1
[ -z "$out" ] && pass "uninstall changes nothing on a server that is not an agent" || fail "uninstall changes nothing on a server that is not an agent"
out=$(uninstall_case hub 0 1); st=$?
equal "uninstall refuses a hub" "$st" 1

out=$(uninstall_case agent 0 1); st=$?
equal "uninstall of an agent succeeds" "$st" 0
un_has "systemctl disable --now regulus-agent.service" && pass "uninstall stops and disables the agent unit" || fail "uninstall stops and disables the agent unit"
un_has "systemctl disable --now regulus-agent-update.path" && pass "uninstall stops the update path" || fail "uninstall stops the update path"
un_has "purge regulus" && pass "uninstall purges the package" || fail "uninstall purges the package"
[ -d "$tmp/un-data" ] && pass "--yes alone keeps the data directory" || fail "--yes alone keeps the data directory"
un_has "deluser" && fail "--yes alone keeps the user" || pass "--yes alone keeps the user"
un_has NETWORK && fail "uninstall needs no network (it works when the hub does not know the server)" || pass "uninstall needs no network (it works when the hub does not know the server)"
grep -q "enroll this server again" "$tmp/un-out" && pass "uninstall says how to enroll again when it keeps the data" || fail "uninstall says how to enroll again when it keeps the data"

out=$(uninstall_case agent 1 1); st=$?
equal "uninstall --delete-data succeeds" "$st" 0
[ ! -d "$tmp/un-data" ] && pass "--delete-data deletes the data directory" || fail "--delete-data deletes the data directory"
un_has "deluser regulus" && pass "--delete-data removes the user when there is no hub" || fail "--delete-data removes the user when there is no hub"

# Without a terminal and without --yes it does not go ahead, and says so.
out=$(uninstall_case agent 0 0); st=$?
equal "uninstall with no terminal and no --yes is refused" "$st" 1
un_has "purge" && fail "a refused uninstall does not purge" || pass "a refused uninstall does not purge"
check "the help lists --uninstall" help_lists --uninstall
check_not "--delete-data without --uninstall is refused" run_script --delete-data

if [ "$failures" -ne 0 ]; then
	printf '%d test(s) failed\n' "$failures"
	exit 1
fi
echo "install script tests passed"
