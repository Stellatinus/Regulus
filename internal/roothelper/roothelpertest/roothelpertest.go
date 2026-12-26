// Package roothelpertest runs a root helper server for tests. It listens
// before it returns, so a test can call the helper at once: waiting for the
// socket file to appear is not enough, the file is there from bind(2) and a
// call made before listen(2) is refused (#1287). It is for tests only and
// does not cover how the real helper gets its socket (systemd activation,
// permissions, peer users).
package roothelpertest

import (
	"context"
	"net"
	"testing"

	"github.com/CodexCircle/Regulus/internal/roothelper"
)

// Serve serves srv on the Unix socket at sock until the returned stop
// function is called, or the test ends. stop returns once the server has
// stopped accepting and may be called more than once.
func Serve(tb testing.TB, srv *roothelper.Server, sock string) (stop func()) {
	tb.Helper()
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: sock, Net: "unix"})
	if err != nil {
		tb.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := srv.Serve(ctx, ln); err != nil {
			tb.Errorf("root helper: %v", err)
		}
	}()
	stop = func() {
		cancel()
		<-done
	}
	tb.Cleanup(stop)
	return stop
}
