#!/bin/sh
# Runs after the files are in place. Called by dpkg with "configure [old
# version]" (the old version is empty on a first install) and by rpm with 1 for
# a first install and 2 for an upgrade.
set -e

# dpkg also calls this script with abort-upgrade, abort-remove and
# abort-deconfigure, after a failed step elsewhere. Those must not reload units
# or restart the service (#398).
case "${1:-}" in
	configure | 1 | 2) ;;
	*) exit 0 ;;
esac

env_file=/etc/regulus/regulus.env

# The installer may have written settings here before the package arrived. They
# are not secret, but only the service needs to read them.
if [ -f "$env_file" ]; then
	chown root:regulus "$env_file"
	chmod 0640 "$env_file"
fi

# "agent" when the installer was asked for the agent role (install.sh --role
# agent): then only the agent unit is used, and the installer starts it after
# enrolling. The file holds no secret.
role=hub
if [ -r /etc/regulus/role ]; then
	role=$(head -n 1 /etc/regulus/role)
fi
if [ "$role" = agent ]; then
	install -d -o regulus -g regulus -m 0750 /var/lib/regulus-agent
fi

# With PostgreSQL, say now whether the database can be used. The installer
# (install.sh) checks it before it installs anything, but the package can also
# be installed by apt alone. This never fails the package: a broken
# configuration state is worse than a hub that waits. The service starts below
# and, while the database does not answer, the hub exits after a minute and
# systemd starts it again (Restart=on-failure), until the settings are fixed.
# The password is read by regulus itself from the environment file; it is never
# printed.
if [ "$role" != agent ] && [ -r "$env_file" ] && grep -q '^REGULUS_DATABASE_TYPE=.*postgres' "$env_file"; then
	if out=$(/usr/bin/regulus db check 2>&1); then
		echo "Regulus: the PostgreSQL database answers."
	else
		{
			echo "Regulus: the PostgreSQL database cannot be used yet:"
			echo "$out"
			echo "Fix the settings in $env_file (or the database), check with: sudo regulus db check"
			echo "then: sudo systemctl restart regulus"
		} >&2
	fi
fi

fresh=false
case "$1" in
	configure)
		if [ -z "${2:-}" ]; then fresh=true; fi
		;;
	1) fresh=true ;;
esac
# After "remove" (not purge) dpkg passes the last configured version on the next
# install, so it looks like an upgrade. preremove leaves a marker when it
# disables the units; seeing it makes this a fresh start again (#398).
if [ -e /etc/regulus/.removed ]; then
	fresh=true
	rm -f /etc/regulus/.removed
fi

if [ ! -d /run/systemd/system ]; then
	echo "Regulus: systemd is not running, so the service was not started."
	echo "Start it with: systemctl enable --now regulus"
	exit 0
fi

# Remove /etc/systemd/system/regulus* copies that still carry an unmodified
# host-sync marker and matching body hash (#1357, #1052) so the package's
# /usr/lib/systemd/system/ units take over without shadowing. Admin-edited
# units (missing marker or modified hash) are left untouched (UPD-6).
if command -v sha256sum >/dev/null 2>&1; then
	for f in /etc/systemd/system/regulus*.service /etc/systemd/system/regulus*.path /etc/systemd/system/regulus*.socket; do
		[ -f "$f" ] || continue
		line1=$(sed -n '1p' "$f" | tr -d '\r')
		line2=$(sed -n '2p' "$f" | tr -d '\r')
		case "$line1" in
			"# Managed by regulus host-sync"*) ;;
			*) continue ;;
		esac
		case "$line2" in
			"# regulus-hostsync-sha256: "*)
				want=${line2#"# regulus-hostsync-sha256: "}
				got=$(tail -n +3 "$f" | sha256sum | cut -d' ' -f1)
				if [ "$got" = "$want" ]; then
					rm -f "$f"
				fi
				;;
		esac
	done
fi

systemctl daemon-reload || true
# The unified root helper socket (#1301): enabled on both fresh installs and
# upgrades so plugin and node operations use it immediately.
systemctl enable --now regulus-helper.socket || true
# An installation that installs updates from the dashboard also settles an
# update that a power cut interrupted, when the machine starts. On an upgrade
# from a package that did not have these units they are enabled here; on a
# first install the installer does it.
if systemctl is-enabled --quiet regulus-update.path 2>/dev/null || systemctl is-enabled --quiet regulus-agent-update.path 2>/dev/null; then
	systemctl enable regulus-update-recover.service regulus-update-confirm.service || true
fi
# The plugin store's helper, on a hub that installs its updates from the
# dashboard (plugins are installed on hubs only). The plugins directory belongs
# to root: whatever is in it runs as the hub's user.
if systemctl is-enabled --quiet regulus-update.path 2>/dev/null; then
	install -d -m 0755 -o root -g root /usr/local/lib/regulus /usr/local/lib/regulus/plugins || true
	systemctl enable --now regulus-plugin-apply.path || true
fi
# The root helper of the system packages (the Updates page's apt part), on a hub
# and on an agent that install their updates from the dashboard. On an upgrade
# from a package that did not have it, it is enabled here; an administrator who
# disabled it stays disabled only until the next upgrade, as for the units above.
if systemctl is-enabled --quiet regulus-update.path 2>/dev/null; then
	systemctl enable --now regulus-apt.path || true
fi
if systemctl is-enabled --quiet regulus-agent-update.path 2>/dev/null; then
	systemctl enable --now regulus-agent-apt.path || true
fi
# The root helper of the power commands (restart and shut down from the node
# window, #705), on a hub and on an agent, with the same rule as the apt helper.
if systemctl is-enabled --quiet regulus-update.path 2>/dev/null; then
	systemctl enable --now regulus-power.path || true
fi
if systemctl is-enabled --quiet regulus-agent-update.path 2>/dev/null; then
	systemctl enable --now regulus-agent-power.path || true
fi
# The root helper of disk health (regulus-smart.path, regulus-agent-smart.path,
# #149) is installed and deliberately NOT enabled: reading S.M.A.R.T. is a
# grant the administrator gives (docs/disk-health.md). An upgrade leaves it as
# the administrator set it.
# The root helper of the apps (Docker and the lifecycle of an app), on a hub and
# on an agent.
if systemctl is-enabled --quiet regulus-update.path 2>/dev/null; then
	systemctl enable --now regulus-apps.path || true
fi
if systemctl is-enabled --quiet regulus-agent-update.path 2>/dev/null; then
	systemctl enable --now regulus-agent-apps.path || true
fi
# A data_dir other than the default: the helpers' units follow it through a
# systemd drop-in that host-sync writes from the configuration (#378). On an
# upgrade it also refreshes a drop-in written for an older unit text; on a first
# install no update path is enabled yet, so it does nothing and the installer
# runs it again once they are. It never fails the package.
if [ -x /usr/bin/regulus ]; then
	/usr/bin/regulus host-sync || echo "Regulus: host-sync did not finish (data_dir other than the default needs it); run it by hand: sudo regulus host-sync" >&2
fi
if [ "$fresh" = true ] && [ "$role" = agent ]; then
	echo "Regulus agent is installed; the installer enrolls it and starts the service."
elif [ "$fresh" = true ]; then
	systemctl enable --now regulus.service || {
		echo "Regulus: the service could not be started; see: journalctl -u regulus" >&2
		exit 0
	}
	cat <<'MSG'

Regulus is installed and running.
  Dashboard:    http://127.0.0.1:8080 (this server only)
  Setup token:  journalctl -u regulus -o cat | grep setup_token
From your computer: ssh -L 8080:127.0.0.1:8080 you@this-server, then open
http://localhost:8080 and use the token to create the first admin account.
To reach the dashboard from the network, see "Reaching the dashboard" in
docs/installation.md (HTTPS with tls_cert and tls_key, or a reverse proxy).
MSG
else
	systemctl try-restart regulus.service regulus-agent.service || true
fi
