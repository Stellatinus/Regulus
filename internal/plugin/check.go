package plugin

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// CheckOptions says how strict Check is.
type CheckOptions struct {
	// CoreVersion is the Regulus release the plugin is checked against: its
	// `api` must be one that release speaks and its `requires` range must
	// contain it. Empty, or a build that is not a release ("dev"), checks
	// only that the range can be read and that `api` is one this build speaks.
	CoreVersion string
	// RequireBuilt makes a component command that does not exist a problem. A
	// plugin directory in a source tree has no built programs yet, so by
	// default a missing command is accepted; one that exists must still be a
	// regular executable file inside the directory, as the supervisor demands
	// when it starts it.
	RequireBuilt bool
}

// CheckError is the first problem Check found. Key names the manifest key it
// is about ("components.hub.command"), or is empty when the problem is the
// manifest as a whole (it could not be read, a key is unknown).
type CheckError struct {
	Key string
	Err error
}

func (e *CheckError) Error() string {
	if e.Key == "" {
		return e.Err.Error()
	}
	return e.Key + ": " + e.Err.Error()
}

func (e *CheckError) Unwrap() error { return e.Err }

// Check does what the hub or the agent does with a plugin directory before it
// runs it, and stops at the first problem: it reads <dir>/plugin.yaml with
// the parser of new manifests (the same rules, an agent component refused), checks that `api` and
// `requires` fit the Regulus in opts, and checks the files the manifest names
// (the component commands, the UI module) with the functions the supervisor
// and the dashboard use. It starts nothing and writes nothing. It is what
// `regulus plugin check` runs, so that a repository of plugins asks Regulus
// instead of keeping a copy of these rules.
func Check(dir string, opts CheckOptions) (Manifest, error) {
	m, err := readManifest(filepath.Join(dir, ManifestName))
	if err != nil {
		return Manifest{}, &CheckError{Err: err}
	}
	// What is checked is a new manifest, so the rule for new manifests holds
	// even though readManifest tolerates an installed one.
	if err := m.refuseAgentComponent(); err != nil {
		return m, &CheckError{Key: "components.agent", Err: err}
	}
	if m.API < MinAPIVersion || m.API > APIVersion {
		return m, &CheckError{Key: "api", Err: fmt.Errorf("the plugin speaks plugin API %d; this Regulus speaks %d to %d", m.API, MinAPIVersion, APIVersion)}
	}
	if err := m.Compatible(opts.CoreVersion); err != nil {
		return m, &CheckError{Key: "requires", Err: err}
	}
	for _, role := range []string{RoleAgent, RoleHub} {
		p := m.Program(role)
		if p == nil {
			continue
		}
		key := "components." + role + ".command"
		if _, err := resolveCommand(dir, p.Command); err != nil {
			if errors.Is(err, os.ErrNotExist) && !opts.RequireBuilt {
				continue
			}
			return m, &CheckError{Key: key, Err: err}
		}
	}
	if ui := m.Components.UI; ui != nil {
		full := filepath.Join(dir, filepath.FromSlash(ui.Module))
		info, err := os.Stat(full)
		switch {
		case errors.Is(err, os.ErrNotExist):
			return m, &CheckError{Key: "components.ui.module", Err: fmt.Errorf("%s does not exist", ui.Module)}
		case err != nil:
			return m, &CheckError{Key: "components.ui.module", Err: err}
		case !within(dir, full):
			return m, &CheckError{Key: "components.ui.module", Err: errors.New("the module is not inside the plugin directory")}
		case !info.Mode().IsRegular():
			return m, &CheckError{Key: "components.ui.module", Err: errors.New("the module is not a regular file")}
		case info.Size() > maxModule:
			return m, &CheckError{Key: "components.ui.module", Err: fmt.Errorf("the module is larger than %d MiB", maxModule>>20)}
		}
	}
	return m, nil
}
