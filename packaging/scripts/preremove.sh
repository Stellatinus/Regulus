#!/bin/sh
# Stops the service when the package is removed. An upgrade keeps it running:
# the new version restarts it in its own postinstall. dpkg passes "remove",
# "upgrade" or "deconfigure"; rpm passes the number of copies left (0 = removed).
set -e

case "$1" in
	remove | 0) ;;
	*) exit 0 ;;
esac

# The next install of the package must start the hub again, although dpkg will
# call it an upgrade (it passes the last configured version): see
# postinstall.sh (#398).
if [ -d /etc/regulus ]; then
	: >/etc/regulus/.removed
fi

if [ -d /run/systemd/system ]; then
	systemctl disable --now regulus-update.path || true
	systemctl disable --now regulus-agent-update.path || true
	systemctl disable --now regulus-plugin-apply.path || true
	systemctl disable --now regulus-apt.path || true
	systemctl disable --now regulus-agent-apt.path || true
	systemctl disable --now regulus-apps.path || true
	systemctl disable --now regulus-agent-apps.path || true
	systemctl disable --now regulus-power.path || true
	systemctl disable --now regulus-agent-power.path || true
	systemctl disable --now regulus-smart.path || true
	systemctl disable --now regulus-agent-smart.path || true
	systemctl disable regulus-update-recover.service regulus-update-confirm.service || true
	systemctl disable --now regulus-helper.socket regulus-helper.service || true
	systemctl disable --now regulus.service || true
	systemctl disable --now regulus-agent.service || true
fi
