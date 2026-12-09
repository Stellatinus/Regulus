package apt

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/CodexCircle/Regulus/internal/update"
)

// MaxProgressDone is how many finished packages a Progress keeps.
const MaxProgressDone = 400

const progressName = "progress.json"

// Progress is what the helper appends while an operation runs (#871): the
// package apt is working on and the ones it has finished. It carries package
// names that passed ValidName and nothing else; the agent reads it and
// forwards it in its heartbeat. Like the rest of the helper's files it is only
// ever extended.
type Progress struct {
	// ID is the request it belongs to.
	ID string `json:"id"`
	// Current is the package being unpacked or configured; empty between two.
	Current string `json:"current,omitempty"`
	// Done are the packages apt finished, in order, at most MaxProgressDone.
	Done []string `json:"done,omitempty"`
	// Total is how many packages the operation is going to upgrade, when the
	// helper could tell beforehand; 0 when not.
	Total int `json:"total,omitempty"`
	// Finished is set once the operation ended.
	Finished  bool      `json:"finished,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

// ReadProgress returns the progress the helper last wrote, if any.
func ReadProgress(dir string) (Progress, bool) {
	var p Progress
	ok := update.ReadControl(filepath.Join(dir, progressName), &p)
	return p, ok
}

func writeProgress(dir string, p Progress) error {
	return update.WriteControl(filepath.Join(dir, progressName), p, 0o644)
}

// StatusRunner is a Runner that can also hand over what apt says on its status
// file descriptor (apt-get -o APT::Status-Fd=3), line by line, while the
// command runs. That channel is written by apt itself without buffering, so
// it works when dpkg's own output is held back by a pipe. ExecRunner is one;
// a Runner that is not is run without progress.
type StatusRunner interface {
	Runner
	RunStatus(ctx context.Context, onStatus func(line string), name string, args ...string) ([]byte, error)
}

// RunStatus implements StatusRunner: descriptor 3 of the child is a pipe read
// line by line.
func (ExecRunner) RunStatus(ctx context.Context, onStatus func(string), name string, args ...string) ([]byte, error) {
	r, w, err := os.Pipe()
	if err != nil {
		return ExecRunner{}.Run(ctx, name, args...)
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = execEnv()
	cmd.ExtraFiles = []*os.File{w}
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		_ = r.Close()
		_ = w.Close()
		return nil, err
	}
	_ = w.Close() // the child has its own copy; reading ends when it exits
	done := make(chan struct{})
	go func() {
		defer close(done)
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 0, 4096), 64<<10)
		for sc.Scan() {
			onStatus(sc.Text())
		}
		_, _ = io.Copy(io.Discard, r)
	}()
	werr := cmd.Wait()
	<-done
	_ = r.Close()
	return out.Bytes(), werr
}

// A line of apt's status file descriptor for a package:
//
//	pmstatus:libssl3:50.0000:Unpacking libssl3 (amd64)
//	pmstatus:libc6:i386:100.0000:Installed libc6 (i386)
var statusLine = regexp.MustCompile(`^pmstatus:([^:\s]+(?::[a-z0-9\-]+)?):([0-9.]+):(.*)$`)

// StatusEvent is what a status line says about a package.
type StatusEvent struct {
	Name string
	// Done: the package is finished ("Installed"); otherwise it is being
	// worked on.
	Done bool
}

// ParseStatusLine reads a line of apt's status file descriptor. ok is false
// for every line that is not about one package (download progress, the
// "dlstatus" lines, the "pmerror" and "pmconffile" lines) and for a name that
// is not a package name.
func ParseStatusLine(line string) (StatusEvent, bool) {
	m := statusLine.FindStringSubmatch(strings.TrimRight(line, "\r\n"))
	if m == nil {
		return StatusEvent{}, false
	}
	name := m[1]
	if i := strings.IndexByte(name, ':'); i >= 0 {
		name = name[:i] // the architecture is not part of the name the lists use
	}
	if !ValidName(name) {
		return StatusEvent{}, false
	}
	msg := m[3]
	switch {
	case strings.HasPrefix(msg, "Installed "):
		return StatusEvent{Name: name, Done: true}, true
	case strings.HasPrefix(msg, "Preparing "), strings.HasPrefix(msg, "Unpacking "), strings.HasPrefix(msg, "Configuring "):
		return StatusEvent{Name: name}, true
	}
	return StatusEvent{}, false
}

// tracker keeps the progress of a run and writes it each time it changes.
type tracker struct {
	dir  string
	p    Progress
	now  func() time.Time
	seen map[string]bool
}

func newTracker(dir, id string, total int, now func() time.Time) *tracker {
	t := &tracker{dir: dir, p: Progress{ID: id, Total: total}, now: now, seen: map[string]bool{}}
	t.write()
	return t
}

func (t *tracker) write() {
	t.p.UpdatedAt = t.now()
	_ = writeProgress(t.dir, t.p)
}

// onStatus takes a line of the status file descriptor.
func (t *tracker) onStatus(line string) {
	ev, ok := ParseStatusLine(line)
	if !ok {
		return
	}
	if ev.Done {
		if t.seen[ev.Name] {
			return
		}
		t.seen[ev.Name] = true
		if len(t.p.Done) < MaxProgressDone {
			t.p.Done = append(t.p.Done, ev.Name)
		}
		if t.p.Current == ev.Name {
			t.p.Current = ""
		}
		t.write()
		return
	}
	if t.p.Current == ev.Name || t.seen[ev.Name] {
		return
	}
	t.p.Current = ev.Name
	t.write()
}

// finish marks the end of the run.
func (t *tracker) finish() {
	t.p.Current, t.p.Finished = "", true
	t.write()
}
