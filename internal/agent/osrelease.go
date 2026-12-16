package agent

import (
	"context"
	"errors"
	"os"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/osrelease"
)

// OsReleaseOptions turn on the check for a newer release of the machine's
// distribution (#911): the command OsReleaseCheck, which runs
// "do-release-upgrade -c" as the agent's own user and only reads. The zero
// value reports nothing and refuses the command, which the hub shows as "not
// reported".
type OsReleaseOptions struct {
	Enabled bool
	// Home is a directory the agent can write to, where the tool keeps its
	// cache (the agent's data directory); empty uses the temporary directory.
	Home string
	// Supported tells whether the machine has the tool; nil looks for it on
	// this machine. Runner runs it; nil runs the real one. Tests set both.
	Supported func() bool
	Runner    osrelease.Runner
	// OSReleaseFile is /etc/os-release when empty.
	OSReleaseFile string
}

func (o OsReleaseOptions) supported() bool {
	if !o.Enabled {
		return false
	}
	if o.Supported != nil {
		return o.Supported()
	}
	return osrelease.Supported()
}

// osReleaseState is the capability sent with every heartbeat; nil when the
// agent is not set up for the check.
func (a *agent) osReleaseState() *agentv1.OsReleaseState {
	if !a.opts.OsRelease.Enabled {
		return nil
	}
	return &agentv1.OsReleaseState{Supported: a.opts.OsRelease.supported()}
}

// startOsRelease runs the check in the background (it asks the distribution's
// server and may take a while) and delivers the answer as the command's result:
// success with code "none" or "available", or an error with code "unavailable"
// or "failed".
func (a *agent) startOsRelease(ctx context.Context, id string, results chan<- *agentv1.CommandResult) {
	go func() {
		res := a.osReleaseCheck(ctx, id)
		select {
		case results <- res:
		case <-ctx.Done():
		}
	}()
}

func (a *agent) osReleaseCheck(ctx context.Context, id string) *agentv1.CommandResult {
	o := a.opts.OsRelease
	res := &agentv1.CommandResult{CommandId: id}
	if !o.supported() {
		res.Code, res.Error = "unavailable", "this machine has no do-release-upgrade"
		return res
	}
	home := o.Home
	if home == "" {
		home = os.TempDir()
	}
	r, err := osrelease.Check(ctx, o.Runner, home, o.OSReleaseFile)
	if err != nil {
		code := "failed"
		if errors.Is(err, osrelease.ErrUnsupported) {
			code = "unavailable"
		}
		res.Code, res.Error = code, err.Error()
		return res
	}
	res.Args = map[string]string{}
	if r.Current != "" {
		res.Args["current"] = r.Current
	}
	switch r.Outcome {
	case osrelease.None:
		res.Success, res.Code = true, osrelease.None
	case osrelease.Available:
		res.Success, res.Code = true, osrelease.Available
		res.Args["version"] = r.Version
	default:
		res.Code, res.Error = "failed", r.Reason
	}
	return res
}
