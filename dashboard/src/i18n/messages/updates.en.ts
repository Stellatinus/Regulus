// Texts of the Updates page (UpdatesPage).
// Keys start with "updates.". Add the Italian text in updates.it.ts.
export const updates = {
  "updates.loading": "Loading…",
  "updates.unknown": "unknown",

  "updates.channel.stable": "stable",
  "updates.channel.beta": "beta",
  "updates.channel.alpha": "alpha",

  "updates.version.title": "Regulus Mesh on this hub",
  "updates.version.desc": "Installed version, release check, and update actions for this hub.",
  "updates.version.runs": "This hub runs",
  "updates.version.platform": "({platform}).",
  "updates.version.devBuild":
    "This is a development build. It does not compare itself with releases, so it is never offered an update.",
  "updates.version.checksOffBefore":
    "Update checks are turned off in the configuration (",
  "updates.version.checksOffAfter":
    "), so the hub does not contact any server.",
  "updates.version.availableLabel": "Update available",
  "updates.version.availableVersion": "Version {version}",
  "updates.version.isAvailable": "is available.",
  "updates.version.releasePage": "Release page",
  "updates.version.notesEnglish": "The release notes are written in English.",
  "updates.version.upToDate":
    "Regulus is up to date: the newest {channel} release is {version}.",
  "updates.version.noRelease": "The release server lists no {channel} release.",
  "updates.version.checked": "Checked {ago}.",
  "updates.version.notChecked": "Not checked yet.",
  "updates.version.checkFailed": "The last check failed: {error}",
  "updates.version.stale":
    "This hub has not been able to ask for new releases since {when}. It may not know about an update, a security fix included. Check that it can reach api.github.com.",
  "updates.version.staleNever":
    "This hub has never been able to ask for new releases. It may not know about an update, a security fix included. Check that it can reach api.github.com.",
  "updates.version.lastSuccess": "Last successful check: {ago}.",

  // #263: the signed index of releases (latest.json).
  "updates.index.expired":
    "The signed list of releases that this hub last verified expired on {detail}. The release server may be hiding a newer release, a security fix included. Check again later, and look at the releases page of the project.",
  "updates.index.replayed":
    "The release server offered a signed list of releases from {detail}, older than one this hub already verified. Someone may be replaying old answers: the hub may not know about a newer release.",
  "updates.index.hidden":
    "The signed list of releases names version {detail}, but the release server does not list it. A mirror or proxy may be hiding it: the hub may not know about a newer release.",
  "updates.index.missing":
    "The release server no longer offers the signed list of releases that this hub verified before. It may be hiding a newer release, a security fix included.",
  "updates.index.invalid":
    "The signed list of releases could not be verified: {detail}. The hub may not know about a newer release.",

  "updates.staged.label": "Downloaded update",
  "updates.staged.version": "Version",
  "updates.staged.downloaded": "is downloaded ({size}, {archive}).",
  "updates.staged.signature":
    "Its signature was checked: it was made by this project's release workflow for this version, and the file matches it.",
  "updates.staged.checksum": "Its SHA-256 matches the release's checksum list.",
  "updates.staged.itIs": "It is",
  "updates.staged.notInstalled": "not installed",
  "updates.staged.applyOn": ".",
  "updates.staged.applyOff":
    ": this hub was not set up to install updates itself (updates.apply, and the regulus-update.path unit of the installer).",
  "updates.postgres.note":
    "This hub uses PostgreSQL. If an update fails and Regulus puts the previous version back, it puts back the program only, not the database: the update helper cannot copy a database server. If the new version changed the database, the previous version may refuse to start until you restore a backup. Set a backup passphrase in Settings → Backup: the hub then keeps a backup before every update, which you can restore from there. Without one, make a backup (pg_dump) before you update.",
  "updates.staged.checksumNote":
    "The checksum list comes from the same place as the file, so it catches a damaged download but does not prove who published it.",

  "updates.downloading": "Downloading…",
  "updates.applying.head": "Installing {what}…",
  "updates.applying.theUpdate": "the update",
  "updates.applying.rest":
    "The hub restarts in a moment and this page may stop answering for a short while; it checks again by itself. If the new version does not start properly, the previous one is put back.",
  "updates.stalled":
    "Nothing has picked up the request for a few minutes. The unit that installs updates is probably not running:",
  "updates.noStatusSocket":
    "This hub has no local status socket, so `regulus status` shows no live data, and an update from a release that does not yet write running.json (made before the fix of #312) rolls back on it. Updates from this version on work. Reason:",
  "updates.trustFallback":
    "The hub could not fetch the current Sigstore trusted root, so it checks releases with the one built into this version. That one does not know about signing keys Sigstore has revoked since. It tries again by itself. Reason:",
  "updates.last.applied": "Updated to {version} {ago}.",
  "updates.last.appliedFrom": "Updated to {version} from {from} {ago}.",
  "updates.last.rolledBack":
    "Version {version} did not start properly, so the previous version was put back.",
  "updates.last.notInstalled": "Version {version} was not installed.",
  // The server's own update policy said no (#378): nothing failed.
  "updates.last.policyRefused":
    "Version {version} was not installed: this server's own update policy does not allow it. Nothing failed and nothing was changed.",
  "updates.policy.refusal":
    "This server's own update policy does not allow version {version}, so it is not downloaded and Install is off. The policy is the file /etc/regulus/update-policy.yaml on the server; it is not a problem of the release.",
  "updates.blocked.dataDir":
    "Install is off: this hub's data directory is not the default one, and the installer on this server does not watch it yet, so a request from here would wait for nothing. Run this once on the server (it makes the installer's units follow data_dir; nothing else is reinstalled), then reload this page:",
  "updates.blocked.dataDirUnsafe":
    "Install is off: this hub's data directory has characters that the installer's units cannot carry. Use an absolute path of letters, digits and . _ - / for data_dir, then run sudo regulus host-sync on the server.",
  "updates.policy.change":
    "To allow it, change that file on the server (only root can), then check again.",
  "updates.downloadFailed": "The download failed: {error}",

  "updates.action.checkNow": "Check now",
  "updates.action.checking": "Checking…",
  "updates.action.download": "Download {version}",
  "updates.action.install": "Install {version}",
  "updates.action.cancel": "Cancel",
  "updates.action.save": "Save",
  "updates.action.stop": "Stop",
  "updates.confirm.title": "Install {version}",
  "updates.confirm.confirm": "Confirm",
  "updates.confirm.text":
    "The hub is checked and replaced by version {version} and restarts: the dashboard and the agents reconnect by themselves. If the new version does not start, the previous one is put back (rollback).",

  "updates.settings.title": "Settings",
  "updates.settings.when": "When a new version is out",
  "updates.mode.manual": "Only tell me",
  "updates.mode.download": "Download and check it, then wait for me",
  "updates.mode.automatic":
    "Download it and install it by itself, inside a maintenance window",
  "updates.settings.applyOff":
    "Installing is not set up on this hub (updates.apply and the regulus-update.path unit, which the installer enables).",
  "updates.settings.windowStarts": "Window starts",
  "updates.settings.windowEnds": "Window ends",
  "updates.settings.windowZone": "Time zone of the window",
  "updates.settings.windowZoneHub": "The hub's local time",
  "updates.settings.windowNote":
    "The window is read in the time zone chosen for it. The hub restarts during the update, and a version that had to be rolled back is not tried again by itself.",
  "updates.settings.windowInYourZone": "In your time zone ({zone}): {start}–{end}.",
  "updates.settings.channel": "Channel",
  "updates.settings.channelStable": "Stable",
  "updates.settings.channelBeta": "Beta (releases and betas)",
  "updates.settings.channelAlpha": "Alpha (every release, alphas included)",

  "updates.rollout.behindLabel": "Servers behind",
  "updates.alert.title": "Units left behind by an update",
  "updates.alert.units": "On {server}, these units are not the ones of this version: {units}",
  "updates.alert.run": "Run on that machine:",
  "updates.alert.copy": "Copy the command",
  "updates.alert.dismiss": "Dismiss",
  "updates.alert.hub": "the hub",
  "updates.alert.history": "Closed notices ({count})",
  "updates.alert.dismissed": "You dismissed it.",
  "updates.alert.recovered": "The hub closed it: the units match again.",
  "updates.alert.replaced": "The hub closed it: a newer notice replaced it.",
  "updates.alert.closed": "The hub closed it.",
  "updates.host.label": "Units to refresh",
  "updates.host.itemsIntro":
    "This version needs the following on this server and it is not there. Repair creates it from here; nothing that exists is changed.",
  "updates.host.kind.unit": "Unit",
  "updates.host.kind.directory": "Directory",
  "updates.host.kind.setting": "Setting",
  "updates.host.status.missing": "missing",
  "updates.host.status.wrong": "cannot be read by the hub",
  "updates.host.status.unsafe":
    "cannot be used in a unit: use an absolute path of letters, digits and . _ - /",
  "updates.host.dataDirSync": "run the command below on the server",
  "updates.host.repair": "Repair",
  "updates.host.repairOne": "Repair {name}",
  "updates.host.repairAll": "Repair all",
  "updates.host.repairNote":
    "The repair is done by the update helper of this server, which runs as root. A unit that is not enabled on purpose stays as it is.",
  "updates.host.notFixable": "needs the installer (below)",
  "updates.host.repairing": "Repairing… the helper is working on it.",
  "updates.host.repaired": "The repair is done.",
  "updates.host.repairFailed":
    "The repair did not work: {error}. Use one of the commands below instead.",
  "updates.host.backupFirst":
    "Before running a command by hand, take a backup.",
  "updates.host.backupLink": "How to back up",
  "updates.host.intro":
    "An update from the dashboard replaces only the program, so a release that changes or adds a systemd unit does not put it on this server by itself.",
  "updates.host.differ":
    "These units differ from the ones this version ships: {units}.",
  "updates.host.missing": "These units are not installed: {units}.",
  "updates.host.fix":
    "If you did not change them yourself, refresh them once from a terminal on this server:",
  "updates.host.syncFix":
    "To install only the missing helper units (nothing else is reinstalled), run on this server:",
  "updates.host.status.inactive": "installed but not active",
  "updates.host.status.differs": "differs from the one this version ships",
  "updates.units.label": "Regulus units of {name}",
  "updates.units.title": "Regulus units on this server",
  "updates.units.pill.notReported": "not reported",
  "updates.units.pill.unmanaged": "not checked",
  "updates.units.pill.ok": "all in place",
  "updates.units.pill.one": "1 unit to fix",
  "updates.units.pill.many": "{count} units to fix",
  "updates.units.desc.notReported":
    "This agent does not report its units: it is older than the check. Update it, and it will. Until then nothing here says the units are fine.",
  "updates.units.desc.unmanaged":
    "This server does not install the agent's updates through systemd, so there is no list of units to compare with.",
  "updates.units.desc.ok":
    "Every unit Regulus expects on this server is installed and active.",
  "updates.units.desc.problems":
    "An update from the dashboard replaces only the program, so a unit that is missing, not active or different stays that way until it is fixed. Each one is listed with what it is needed for and the command that fixes it.",
  "updates.units.item": "{name}: {status}",
  "updates.units.needed": "Needed for: {feature}.",
  "updates.units.feature.service": "the agent itself",
  "updates.units.feature.updates": "updating this server from the dashboard",
  "updates.units.feature.packages": "system packages (apt)",
  "updates.units.feature.power": "restart and shut down from the dashboard",
  "updates.units.feature.apps": "Docker and the apps",
  "updates.units.fix.hostSync":
    "Run on this server to install it (nothing that exists is changed):",
  "updates.units.fix.inactive": "Run on this server to start it:",
  "updates.units.fix.reinstall":
    "Run once on this server, with the options that Servers, Add a server shows (the server keeps its certificate and data):",
  "updates.units.repair": "Repair",
  "updates.units.repairOne": "Repair {name}",
  "updates.units.repairAll": "Repair all",
  "updates.units.requested":
    "The repair was handed to this server. Its result shows here after the next report.",
  "updates.units.repairing":
    "Repairing… the update helper of this server is working on it.",
  "updates.units.repaired": "The repair is done.",
  "updates.units.repairFailed":
    "The repair did not work: {error}. Use the commands above instead.",
  "updates.units.repairNote":
    "The repair is done by the update helper of this server, which runs as root. A unit that is not enabled on purpose stays as it is.",
  "updates.lower.label": "Less stable level",
  "updates.lower.warning":
    "You are on {fromLevel} {fromVersion} and this installs {toLevel} {toVersion}, a less stable level.",
  "updates.lower.meaning":
    "A {toLevel} release is less tested than a {fromLevel} one and may need a rollback.",
  "updates.lower.back":
    "To climb back up later, set the channel to {fromLevel} below and update when a newer {fromLevel} release exists. Nothing moves you back up by itself.",
  "updates.lower.automatic":
    "The automatic mode never installs an update like this by itself: it only reports it, and an administrator confirms it here.",
  "updates.lower.confirm":
    "I understand that this moves this hub to {toLevel}, a less stable level",
  "updates.lower.serversOne":
    "A server runs a more stable level than {toLevel} ({versions}). Updating it to a less stable version is not recommended.",
  "updates.lower.serversMany":
    "{count} of the servers run a more stable level than {toLevel} ({versions}). Updating them to a less stable version is not recommended.",
  "updates.lower.serversMeaning":
    "A {toLevel} release is less tested and may need a rollback. You can still update by forcing the move to a less stable release.",
  "updates.lower.serversConfirm": "Force the move to a less stable release",
  "updates.lower.levelsLink": "What the levels mean",
  "updates.rollout.waitingOne":
    "1 server runs an older version and has not reconnected yet. It can be updated as soon as it connects.",
  "updates.rollout.waitingMany":
    "{count} servers run an older version and have not reconnected yet. They can be updated as soon as they connect.",
  "updates.rollout.waitingLabel": "Servers behind that are not connected",
  "updates.rollout.unreported": "Not known yet, the server has not reported its version: {names}.",
  "updates.rollout.runs": "{name} runs {version}",
  "updates.rollout.atATime": "At a time",
  "updates.rollout.all": "All",
  "updates.rollout.confirmTitle": "Update the servers to {target}",
  "updates.rollout.confirmOne":
    "This server downloads {target} from the hub and installs it, then reconnects. If the new version does not start, the previous one is put back (rollback).",
  "updates.rollout.confirmMany":
    "These {count} servers download {target} from the hub and install it, {wave} at a time, and reconnect. The update stops at the first failure. A server on which the new version does not start gets the previous one back (rollback).",

  "updates.agent.pending": "waiting",
  "updates.agent.offered": "fetching the update",
  "updates.agent.installing": "installing, waiting for it to come back",
  "updates.agent.updated": "updated",
  "updates.agent.failed": "failed",
  "updates.agent.skipped": "not tried",
  "updates.agent.unknown": "result unknown",
  "updates.agent.row": "{name} ({from}): {status}",
  "updates.agent.rowMessage": "{name} ({from}): {status} — {message}",

  // #368: what the installer on a server wrote (internal/update/applycode.go).
  "updates.applyMsg.request_unreadable":
    "The update request could not be read (it was not a request, was too large or was not a regular file). It was removed.",
  "updates.applyMsg.invalid_version":
    "The request names an invalid version: {error}",
  "updates.applyMsg.not_newer":
    "Version {version} is not newer than the installed {installed}. Updates never go backwards.",
  "updates.applyMsg.rolled_back":
    "{error}. Version {version} was put back.{note}",
  "updates.applyMsg.rollback_failed":
    "{error}. Putting {version} back failed: {rollback_error}",
  "updates.applyMsg.interrupted_stands":
    "The installer was interrupted. The new version was checked afterwards and stands.",
  "updates.applyMsg.interrupted_not_installed":
    "The installer was interrupted before the new version was installed. {version} is still in place.",
  "updates.applyMsg.interrupted_rolled_back":
    "The installer was interrupted. Version {version} was put back.{note}",
  "updates.applyMsg.interrupted_rollback_fail":
    "The installer was interrupted and putting {version} back failed: {error}",

  // #372: the steps that fail with the text of a system error ({error} is that text, in English).
  "updates.applyMsg.version_unreadable":
    "The installed version could not be read: {error}",
  "updates.applyMsg.work_dir_failed":
    "The installer could not make its working directory: {error}",
  "updates.applyMsg.fetch_failed":
    "The downloaded release could not be used: {error}",
  "updates.applyMsg.extract_failed":
    "The program could not be taken out of the archive: {error}",
  "updates.applyMsg.new_binary_mismatch":
    "The new program does not report version {version} (it reported: {got}).",
  "updates.applyMsg.backup_failed":
    "The current program could not be kept for a rollback: {error}",
  "updates.applyMsg.database_copy_failed":
    "A copy of the database could not be kept for a rollback: {error}. Nothing was changed.",
  "updates.applyMsg.pending_write_failed":
    "The update in progress could not be recorded: {error}",
  "updates.applyMsg.swap_failed":
    "The new program could not be put in place: {error}",
  "updates.applyMsg.marker_unreadable":
    "The note of an interrupted update could not be read. It was removed.",
  "updates.applyMsg.marker_outside":
    "The note of an interrupted update names a file outside the state directory. It was removed.",
  "updates.applyMsg.boot_not_confirmed":
    "Version {version} was not confirmed after the machine started {count} times with it. Version {from} was put back.{note}",
  "updates.applyMsg.boot_not_confirmed_bad":
    "Version {version} was not confirmed after the machine started {count} times with it, and putting {from} back failed: {error}",
  "updates.applyMsg.boot_unusable":
    "The update was interrupted and the program left in place cannot be used. Version {from} was put back.{note}",
  "updates.applyMsg.boot_unusable_bad":
    "The update was interrupted and the program left in place cannot be used, and putting {from} back failed: {error}",
  "updates.applyMsg.boot_database_bad":
    "The update was interrupted. {from} is in place, but the database could not be restored: {error}",
  "updates.applyMsg.boot_database_back":
    "The update was interrupted. Version {from} is in place.{note}",
  "updates.applyMsg.policy_channel":
    "Version {version} is on the {channel} channel, and this server's update policy allows at most {max}.",
  "updates.applyMsg.policy_major":
    "Version {version} is a new major version, and this server's update policy allows at most {max}.",
  "updates.applyMsg.policy_unreadable":
    "The local update policy cannot be used, so nothing is installed: {error}",

  // #368: the message of a server's step in an update of the servers
  // (internal/hub/rollout.go).
  "updates.rolloutMsg.not_connected": "The server is not connected.",
  "updates.rolloutMsg.no_archive":
    "The hub has no archive for this server: {error}",
  "updates.rolloutMsg.stopped": "Stopped.",
  "updates.rolloutMsg.agent_too_old":
    "This agent is too old to update itself: update it once with install.sh.",
  "updates.rolloutMsg.result_unknown":
    "The update of the servers was stopped before this server's result was known.",
  "updates.rolloutMsg.rolled_back":
    "The server connected with version {version}, then came back with version {back}: the installer rolled the update back.",
  "updates.rolloutMsg.did_not_take":
    "The server came back with version {back} and not {version} within {wait}: the update did not take or was rolled back.",
  "updates.rolloutMsg.did_not_stay":
    "The server connected with version {version} but did not stay connected.",
  "updates.rolloutMsg.did_not_return":
    "The server did not connect again within {wait}.",
  "updates.rolloutMsg.helper_rolled_back":
    "The installer on the server rolled the update to {version} back: {detail}",
  "updates.rolloutMsg.helper_policy":
    "This server's own update policy does not allow version {version}, so nothing was installed: {detail}",
  "updates.rolloutMsg.helper_failed":
    "The installer on the server could not install version {version}: {detail}",

  // The design's per-server stack of updates (#451): the operating system's
  // packages (apt) and Regulus Mesh, each with its own button.

  "updates.apt.title": "System packages (apt)",
  "updates.apt.stop": "Stop after this server",
  "updates.apt.pill.one": "1 package",
  "updates.apt.pill.many": "{count} packages",
  "updates.apt.pill.upToDate": "Up to date",
  "updates.apt.pill.security": "{count} security",
  "updates.apt.pill.held": "{count} held",
  "updates.apt.pill.reboot": "Restart required",
  "updates.apt.pill.unknown": "Unknown",
  "updates.apt.pill.noApt": "No apt",
  "updates.apt.heldTitle":
    "Held back: on hold, or needing a new package, so apt upgrade leaves them as they are.",
  // #914: the one line of the apt, system and Mesh cards: when it was last
  // checked, and nothing else.
  "updates.lastCheck": "Last check: {ago}.",
  "updates.apt.desc.never":
    "The package lists have not been refreshed on this server, or the time is unknown.",
  "updates.apt.desc.stale":
    "Refresh the list before applying: applying needs a refresh from the last hour.",
  "updates.apt.desc.reboot":
    "A restart is required. Regulus does not restart servers: do it yourself.",
  "updates.apt.desc.notReporting":
    "This server's agent does not report its packages. Update the agent (Regulus Mesh, below) to manage them from here.",
  "updates.apt.desc.noApt":
    "This server does not use apt, so there is nothing to manage here.",
  "updates.apt.refresh": "Refresh list",
  "updates.apt.refreshing": "Refreshing…",
  "updates.apt.upgrade": "Upgrade all ({count})",
  "updates.apt.upgradeSecurity": "Security only ({count})",
  "updates.apt.upgradeSelected": "Upgrade selected ({count})",
  "updates.apt.select.show": "Choose packages",
  "updates.apt.select.hide": "Hide the choice",
  "updates.apt.select.tooOld":
    "The agent of this server is too old to upgrade chosen packages. Update it (Regulus Mesh, below).",
  "updates.apt.select.list": "Packages of {name} to upgrade",
  "updates.apt.select.search": "Search packages",
  "updates.apt.select.clear": "Clear",
  "updates.apt.select.empty": "No package matches.",
  "updates.apt.select.security": "Select security ({count})",
  "updates.apt.select.all": "Select all ({count})",
  "updates.apt.select.limit":
    "Only the first {count} upgradable packages are listed and can be chosen; the others are not offered here.",
  "updates.apt.working": "Working…",
  "updates.apt.more": "+{count} more",
  "updates.apt.tag": "{name}: {old} to {new}",
  "updates.apt.tagSecurity": "{name}: security update, {old} to {new}",
  "updates.apt.packagesLabel": "Upgradable packages of {name}",

  "updates.apt.confirm.titleSecurity": "Apply security updates",
  "updates.apt.confirm.titleAll": "Apply all updates",
  "updates.apt.confirm.titleSelected": "Upgrade the chosen packages",
  "updates.apt.confirm.dryRunSelected":
    "Dry run: only the packages you chose, at the last reading of {name}. Nothing has been changed yet. Before it installs anything the server simulates this exact upgrade again (apt-get -s --only-upgrade) and refuses it if it would need a new package or remove one.",
  "updates.apt.confirm.intro":
    "This upgrades packages that are already installed on {count} servers, one at a time, and stops at the first failure. It does not install new programs, remove any, upgrade the distribution release or restart a server.",
  "updates.apt.confirm.introOne":
    "This upgrades packages that are already installed on this server. It does not install new programs, remove any, upgrade the distribution release or restart the server.",
  "updates.apt.confirm.dryRun":
    "Dry run (apt-get -s upgrade) at the last reading of {name}: nothing has been changed yet.",
  "updates.apt.confirm.stale":
    "The package lists of {name} were not refreshed in the last hour. Close this and refresh them first.",
  "updates.apt.confirm.nothing": "{name}: nothing to upgrade for this choice.",
  "updates.apt.confirm.outsideWindow":
    "It is outside the maintenance window you set ({start} to {end}, hub time). The window only advises: you may apply now.",
  "updates.apt.confirm.skipped":
    "{count} selected servers do not report packages, or have no apt, and are left out.",
  "updates.apt.confirm.package": "{name}: {old} → {new}",
  "updates.apt.confirm.security": "security",
  "updates.apt.confirm.apply": "Apply to {count} servers",
  "updates.apt.confirm.applyOne": "Apply to this server",
  "updates.apt.confirm.cancel": "Cancel",

  "updates.apt.run.label": "Package run",
  "updates.apt.run.refresh": "Refreshing package lists",
  "updates.apt.run.applySecurity": "Applying security updates",
  "updates.apt.run.applyAll": "Applying all updates",
  "updates.apt.run.applySelected": "Upgrading the chosen packages",
  "updates.apt.run.now": "installing {name} ({done} done)",
  "updates.apt.run.nowOf": "installing {name} ({done} of {total} done)",
  "updates.apt.run.nowShort": "installing {name}",
  "updates.apt.run.running": "in progress",
  "updates.apt.run.done": "finished",
  "updates.apt.run.failed": "stopped by a failure",
  "updates.apt.run.stopped": "stopped",
  "updates.apt.status.pending": "waiting",
  "updates.apt.status.running": "working",
  "updates.apt.status.done": "done",
  "updates.apt.status.failed": "failed",
  "updates.apt.status.skipped": "not tried",
  "updates.apt.run.row": "{name}: {status}",
  "updates.apt.run.rowMessage": "{name}: {status} — {message}",
  "updates.apt.msg.apt_nothing_to_do": "nothing to upgrade on this server",
  "updates.apt.msg.apt_stopped": "not reached: the run stopped",
  "updates.apt.msg.apt_not_connected": "the server is not connected",
  "updates.apt.msg.apt_agent_too_old":
    "this agent is too old to manage packages: update it",

  "updates.mesh.title": "Regulus Mesh",
  "updates.mesh.hubAvailable":
    "Version {version} is available. Install it from “Regulus Mesh on this hub”, below.",
  "updates.mesh.agentUnknown": "Has not reported its version yet.",
  "updates.mesh.agentMixed": "Runs {version} while the hub runs {target}.",
  "updates.mesh.mixed":
    "The hub and this server run different releases. Update this server so that both run the same one.",
  "updates.mesh.agentBehind": "Runs an older release than the hub ({target}).",
  "updates.mesh.hubFirst": "Update the hub first: the hub is being updated.",
  "updates.mesh.update": "Update Mesh",
  "updates.mesh.updating": "Updating…",
  "updates.mesh.lowers":
    "This moves the server to {level}, a less stable level than the one it runs now.",
  "updates.mesh.lowersConfirm": "Move {name} to {level}",
  "updates.mesh.confirmTitle": "Update {name} to {target}",
  "updates.mesh.confirmText":
    "{name} downloads {target} from the hub and installs it, then reconnects. If the new version does not start, the previous one is put back (rollback).",
  "updates.mesh.progress": "Progress of the Regulus update of this server",
  "updates.noBackupPassphrase":
    "No backup passphrase is stored in Settings, Backup: automatic pre-update backups will be skipped until you set one.",
} as const;
