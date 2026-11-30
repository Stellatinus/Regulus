#!/usr/bin/env bash
# Measure what one more node costs the hub: the hub's memory and CPU while N
# real remote agents are connected (docs/footprint.md, #606).
#
# It starts the real binary as a hub (built-in agent on, as in production) on
# loopback, enrolls and starts N real `regulus agent` processes, each with its
# own data directory and mTLS connection, and for every step of STEPS waits for
# the hub to settle and then samples the hub process from /proc. It prints one
# CSV line per step. Nothing here is a benchmark of a network or of ARM: all
# processes share one machine.
#
# Usage: scripts/measure-footprint.sh [path/to/regulus]   (default: bin/regulus)
#
# Environment (all optional):
#   STEPS=0 10 20 40       total remote agents at each step (ascending)
#   SETTLE=60              seconds to wait after adding agents, before sampling
#   WINDOW=20              seconds over which the hub is sampled once a second
#   METRICS_INTERVAL=      hub --metrics-interval (for example 1s). The default
#                          is the hub's own (10s). 1s fills the one-hour history
#                          of each agent about ten times faster (see the docs).
#   BASE_PORT=18080        dashboard port; the agent listener is BASE_PORT+363.
#                          Use different values to run two measurements at once
#   OUT=                   directory for the data and the logs (default: a new
#                          temporary directory, removed at the end)
#   GOGC, GOMEMLIMIT       passed through to the hub, to compare settings
set -euo pipefail

bin=${1:-bin/regulus}
steps=${STEPS:-0 10 20 40}
settle=${SETTLE:-60}
window=${WINDOW:-20}
interval=${METRICS_INTERVAL:-}
port=${BASE_PORT:-18080}
aport=$((port + 363))
password='footprint-measure-123'

if [[ -n ${OUT:-} ]]; then
	tmp=$OUT
	rm -rf "$tmp"
	mkdir -p "$tmp"
	keep=1
else
	tmp=$(mktemp -d)
	keep=
fi
log=$tmp/hub.log
jar=$tmp/cookies
hub=
agents=()
base=http://127.0.0.1:$port

cleanup() {
	for p in "${agents[@]}"; do kill "$p" 2>/dev/null || true; done
	[[ -n $hub ]] && kill "$hub" 2>/dev/null || true
	wait 2>/dev/null || true
	[[ -n $keep ]] || rm -rf "$tmp"
}
trap cleanup EXIT

fail() {
	echo "measurement FAILED: $*" >&2
	tail -n 20 "$log" >&2 || true
	exit 1
}

hub_args=(hub --listen "127.0.0.1:$port" --agent-listen "127.0.0.1:$aport" --data-dir "$tmp/data")
[[ -n $interval ]] && hub_args+=(--metrics-interval "$interval")
"$bin" "${hub_args[@]}" >"$log" 2>&1 &
hub=$!
for _ in $(seq 1 100); do
	grep -q 'agent listener ready' "$log" && break
	kill -0 "$hub" 2>/dev/null || fail "the hub exited during startup"
	sleep 0.1
done
setup_token=$(sed -n 's/.*setup_token=\([^ ]*\).*/\1/p' "$log" | head -n1)
[[ -n $setup_token ]] || fail "the hub did not log a setup token (is the data directory new?)"
curl -fsS -c "$jar" -H 'Content-Type: application/json' \
	-d "{\"setup_token\":\"$setup_token\",\"username\":\"admin\",\"password\":\"$password\"}" \
	"$base/api/auth/setup" >/dev/null || fail "setup of the admin failed"

# Creating a token needs a recent proof of identity ("step-up"): sign in again
# before each step, or a long run is refused with 403.
login() {
	curl -fsS -c "$jar" -H 'Content-Type: application/json' \
		-d "{\"username\":\"admin\",\"password\":\"$password\"}" "$base/api/auth/login" >/dev/null
}

rss_kb() { awk '/^VmRSS:/{print $2}' "/proc/$1/status"; }
cpu_ticks() { awk '{print $14 + $15}' "/proc/$1/stat"; } # utime + stime
hz=$(getconf CLK_TCK)

echo "remote_agents,connected,hub_rss_min_kb,hub_rss_median_kb,hub_threads,hub_cpu_pct,agent_rss_avg_kb,agent_cpu_pct_avg,data_dir_kb"
n=0
for target in $steps; do
	if ((n < target)); then login; fi
	while ((n < target)); do
		n=$((n + 1))
		grant=$(curl -fsS -b "$jar" -H 'Content-Type: application/json' -d "{\"name\":\"n$n\"}" "$base/api/enrollment-tokens") ||
			fail "creating the enrollment token of agent $n failed"
		token=$(sed -n 's/.*"token":"\([^"]*\)".*/\1/p' <<<"$grant")
		fp=$(sed -n 's/.*"ca_fingerprint":"\([^"]*\)".*/\1/p' <<<"$grant")
		"$bin" agent --hub "127.0.0.1:$aport" --token "$token" --ca-fingerprint "$fp" \
			--data-dir "$tmp/a$n" --enroll-only >/dev/null 2>&1 || fail "enrolling agent $n failed"
		"$bin" agent --hub "127.0.0.1:$aport" --data-dir "$tmp/a$n" >"$tmp/a$n.log" 2>&1 &
		agents+=($!)
	done
	sleep "$settle"

	c0=$(cpu_ticks "$hub")
	a0=0
	for p in "${agents[@]}"; do a0=$((a0 + $(cpu_ticks "$p"))); done
	samples=()
	for _ in $(seq 1 "$window"); do
		samples+=("$(rss_kb "$hub")")
		sleep 1
	done
	c1=$(cpu_ticks "$hub")
	a1=0
	for p in "${agents[@]}"; do a1=$((a1 + $(cpu_ticks "$p"))); done

	mapfile -t sorted < <(printf '%s\n' "${samples[@]}" | sort -n)
	rmin=${sorted[0]}
	rmed=${sorted[$((${#sorted[@]} / 2))]}
	hcpu=$(awk -v a="$c0" -v b="$c1" -v hz="$hz" -v w="$window" 'BEGIN { printf "%.2f", (b - a) / hz / w * 100 }')
	acpu=0
	arss=0
	if ((n > 0)); then
		acpu=$(awk -v a="$a0" -v b="$a1" -v hz="$hz" -v w="$window" -v n="$n" 'BEGIN { printf "%.2f", (b - a) / hz / w * 100 / n }')
		total=0
		for p in "${agents[@]}"; do total=$((total + $(rss_kb "$p"))); done
		arss=$((total / n))
	fi
	login
	connected=$(curl -fsS -b "$jar" "$base/api/agents" | grep -o '"status":"connected"' | wc -l)
	threads=$(find "/proc/$hub/task" -mindepth 1 -maxdepth 1 | wc -l)
	echo "$n,$connected,$rmin,$rmed,$threads,$hcpu,$arss,$acpu,$(du -sk "$tmp/data" | cut -f1)"
done
