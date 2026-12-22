// Package packaging holds the files that the packages and the installer put on
// a machine. The ones `regulus host-sync` may have to put there later are
// embedded, so an installation that was updated from the dashboard (which
// replaces only the executable) gets exactly the files a package would have
// given it, and the others are compared with the installed ones. It does not
// install anything by itself.
package packaging

import "embed"

// Units are the systemd units of the package: the plugin store's root helper,
// which `regulus host-sync` may write, and the others, which this version
// compares with the installed ones to tell an administrator when an update
// from the dashboard left them behind (internal/hostsync, UnitDrift, #254).
//
//go:embed *.service *.path *.socket
var Units embed.FS
