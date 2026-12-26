//go:build linux

// memory_linux.go reads the resident memory of a running plugin (#603).

package plugin

import (
	"bufio"
	"net"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// residentBytes is the resident memory (VmRSS) of the process that serves a
// plugin's socket, or 0 when it cannot be read. The process is the one the
// kernel names for the socket (SO_PEERCRED), which works both for a plugin the
// supervisor started and for one that runs as a systemd unit under its own
// user, and never names a process id that was reused after a restart. Only
// that process is counted, not what it may have started.
func residentBytes(socket string) uint64 {
	conn, err := net.DialTimeout("unix", socket, time.Second)
	if err != nil {
		return 0
	}
	defer func() { _ = conn.Close() }()
	unix, ok := conn.(*net.UnixConn)
	if !ok {
		return 0
	}
	raw, err := unix.SyscallConn()
	if err != nil {
		return 0
	}
	var cred *syscall.Ucred
	var credErr error
	if err := raw.Control(func(fd uintptr) {
		cred, credErr = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
	}); err != nil || credErr != nil || cred.Pid <= 0 {
		return 0
	}
	f, err := os.Open("/proc/" + strconv.Itoa(int(cred.Pid)) + "/status")
	if err != nil {
		return 0
	}
	defer func() { _ = f.Close() }()
	s := bufio.NewScanner(f)
	for s.Scan() {
		// "VmRSS:	   11368 kB"
		if fields := strings.Fields(s.Text()); len(fields) == 3 && fields[0] == "VmRSS:" {
			kb, err := strconv.ParseUint(fields[1], 10, 64)
			if err != nil {
				return 0
			}
			return kb * 1024
		}
	}
	return 0
}
