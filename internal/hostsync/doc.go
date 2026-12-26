// Package hostsync makes a machine match what this version of Regulus needs
// outside its executable: systemd units, directories and settings.
//
// An update from the dashboard replaces only /usr/bin/regulus. Whatever a
// newer version adds around it (a unit, a directory, a setting) is put there
// by the package or by install.sh, which such an installation never runs
// again, so Sync does it, as root, after every update. Every step checks
// first and changes nothing that is already right, and never overrides a
// value an administrator chose.
//
// It also compares the units of this version with the installed ones
// (UnitDrift, read-only) so the Updates page can say which ones an update from
// the dashboard left behind; it never rewrites a unit that is there (#254).
//
// On a node where SSH access for the dashboard's terminal is already on (the
// authorized key file of `regulus node-access enable` exists), it also rewrites
// the sshd drop-in when this version writes it differently and removes the
// sudoers file an earlier version wrote (nodeaccess.Reassert). On a node where it is off it creates
// nothing: only the explicit enable does.
//
// Check lists what this version expects on the machine and what it lacks
// (units, the plugins directory, plugins_dir), read-only, and Repair creates
// only the items named by their ids from that list, for the Updates page's
// Repair button (#787). Both use the lists Sync uses, so the page offers what
// the sync fixes.
//
// An agent checks its own units with CheckAgent (the agent's service, update
// helper and helpers; missing, inactive, differs) and reports them to the hub
// (#643, #707, #791); Repair is what the agent's update helper runs for the
// ones the hub asks to create. It only reads and never rewrites a unit.
//
// When data_dir is not the default, the units of the root helpers (which carry
// /var/lib/regulus in their text) are made to follow it with a systemd drop-in
// per unit, written from the configured directory; an administrator's own
// drop-in is left alone, a directory a unit file cannot carry is refused, and
// until they follow the check says so and the Updates page turns Install off
// (datadir.go, #378).
//
// It does not run the update, restart the hub for any other reason than a
// setting it just added, download anything, or decide what a version needs
// beyond the list in Sync. Adding to that list is part of any change that adds
// something outside the executable (AGENTS.md).
package hostsync
