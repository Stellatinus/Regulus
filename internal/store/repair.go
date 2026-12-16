package store

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/CodexCircle/Regulus/internal/plugin"
	"github.com/CodexCircle/Regulus/internal/update"
)

// Repair (#573). A plugin directory can be left in a state the store cannot
// act on: a package half unpacked, a removal that stopped, a `current` link
// that points nowhere, a missing source.json, a directory the hub cannot read.
// Getting out of it is done from the dashboard (maintainer's decision,
// 2026-11-28), through the same root helper as an install: the hub diagnoses
// (it can read the directory and changes nothing), says what it found, and
// asks the helper to repair, which looks again as root, fixes what is safe to
// fix, and reports each thing it did. docs/plugins/store.md has the states and
// what each repair does.

// Codes of a Finding. They are part of the API: the dashboard translates them.
const (
	FindingNotDirectory    = "not_a_directory"
	FindingNoUsableVersion = "no_usable_version"
	FindingCurrentBroken   = "current_broken"
	FindingManifestInvalid = "manifest_invalid"
	FindingRecordMissing   = "record_missing"
	FindingRecordMismatch  = "record_mismatch"
	FindingBadMode         = "bad_mode"
	FindingLeftovers       = "leftovers"
	FindingHandInstalled   = "hand_installed"
)

// Finding is one thing a diagnosis found.
type Finding struct {
	Code    string `json:"code"`
	Message string `json:"message"` // English, for the log; the dashboard translates Code
	// Fixable: the helper repairs it on the spot. A finding that is not fixable
	// is either information (hand_installed) or needs the package again.
	Fixable bool `json:"fixable"`
	// Reinstall: only installing the plugin again from its source fixes it.
	Reinstall bool `json:"reinstall,omitempty"`
}

// Diagnosis is the state of one plugin directory.
type Diagnosis struct {
	Plugin string `json:"plugin"`
	// Present: there is something at <plugins dir>/<id>, usable or not.
	Present bool `json:"present"`
	// Usable: the hub can read a valid manifest from it, so it is installed.
	Usable   bool      `json:"usable"`
	Findings []Finding `json:"findings"`
	// Source is the source recorded in source.json, if it can be read.
	Source string `json:"source,omitempty"`
}

// Healthy reports whether there is nothing to repair. A plugin put there by
// hand is healthy: the store does not touch it.
func (d Diagnosis) Healthy() bool {
	for _, f := range d.Findings {
		if f.Code != FindingHandInstalled {
			return false
		}
	}
	return true
}

func (d Diagnosis) needsReinstall() bool {
	for _, f := range d.Findings {
		if f.Reinstall {
			return true
		}
	}
	return false
}

var leftoverPrefixes = []string{".stage-", ".current-new", ".tmp-source-", ".tmp-"}

func isLeftover(name string) bool {
	for _, p := range leftoverPrefixes {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// readableByAll reports whether a path has the read (and for a directory the
// search) bits for group and others, which the hub's user needs.
func lacksReadBits(info os.FileInfo) bool {
	want := os.FileMode(0o044)
	if info.IsDir() {
		want = 0o055
	}
	return info.Mode().Perm()&want != want
}

func validManifest(dir, id string) bool {
	f, err := openRegular(filepath.Join(dir, plugin.ManifestName))
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	m, err := plugin.ParseInstalledManifest(f)
	return err == nil && m.ID == id
}

// versionDirs lists the version directories of pdir that hold a valid
// manifest for id, newest first.
func versionDirs(pdir, id string) []string {
	entries, _ := os.ReadDir(pdir)
	type vv struct {
		name string
		v    update.Version
	}
	var out []vv
	for _, e := range entries {
		v, err := update.ParseVersion(e.Name())
		if err != nil || !e.IsDir() || !validManifest(filepath.Join(pdir, e.Name()), id) {
			continue
		}
		out = append(out, vv{e.Name(), v})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].v.Compare(out[j].v) > 0 })
	names := make([]string, len(out))
	for i := range out {
		names[i] = out[i].name
	}
	return names
}

// Diagnose reads <pluginsDir>/<id> and says what is wrong with it. It changes
// nothing and needs no privilege.
func Diagnose(pluginsDir, id string) Diagnosis {
	d := Diagnosis{Plugin: id, Findings: []Finding{}}
	pdir := filepath.Join(pluginsDir, id)
	info, err := os.Lstat(pdir)
	if err != nil {
		return d
	}
	d.Present = true
	add := func(code string, fixable, reinstall bool, format string, args ...any) {
		d.Findings = append(d.Findings, Finding{Code: code, Message: fmt.Sprintf(format, args...), Fixable: fixable, Reinstall: reinstall})
	}
	if !info.IsDir() {
		add(FindingNotDirectory, false, false, "%s is not a directory", pdir)
		return d
	}
	if lacksReadBits(info) {
		add(FindingBadMode, true, false, "%s has mode %o: the hub cannot read it", pdir, info.Mode().Perm())
	}
	rec, hasRec := plugin.ReadSourceRecord(pdir)
	if hasRec {
		d.Source = rec.Source
	}
	entries, _ := os.ReadDir(pdir)
	var left []string
	for _, e := range entries {
		if isLeftover(e.Name()) {
			left = append(left, e.Name())
		}
	}
	if len(left) > 0 {
		add(FindingLeftovers, true, false, "leftovers of an interrupted change: %s", strings.Join(left, ", "))
	}

	_, curErr := os.Lstat(filepath.Join(pdir, plugin.CurrentName))
	_, flatErr := os.Lstat(filepath.Join(pdir, plugin.ManifestName))
	if curErr != nil && flatErr == nil { // the flat layout of a plugin put there by hand
		if validManifest(pdir, id) {
			d.Usable = true
			if !hasRec {
				add(FindingHandInstalled, false, false, "%s was put in the plugins directory by hand: the store leaves it alone", id)
			}
		} else {
			add(FindingManifestInvalid, false, true, "plugin.yaml of %s cannot be read or is not valid", id)
		}
		return d
	}

	versions := versionDirs(pdir, id)
	dir, versioned, err := plugin.ResolveCurrent(pdir)
	switch {
	case err != nil || !versioned:
		// current is missing, not a link, or points nowhere.
		if len(versions) > 0 {
			add(FindingCurrentBroken, true, false, "current is missing or points nowhere (%v); version %s is on disk", errOr(err, "no link"), versions[0])
		} else {
			add(FindingNoUsableVersion, false, true, "no version of %s with a valid plugin.yaml is on disk", id)
		}
	case !validManifest(dir, id):
		if len(versions) > 0 {
			add(FindingCurrentBroken, true, false, "current points at %s, whose plugin.yaml is not valid; version %s is valid", filepath.Base(dir), versions[0])
		} else {
			add(FindingManifestInvalid, false, true, "plugin.yaml of the current version is not valid")
		}
	default:
		d.Usable = true
		ver := filepath.Base(dir)
		if vi, err := os.Lstat(dir); err == nil && lacksReadBits(vi) {
			add(FindingBadMode, true, false, "%s has mode %o: the hub cannot read it", dir, vi.Mode().Perm())
		}
		switch {
		case !hasRec:
			add(FindingRecordMissing, false, true, "source.json is missing or unreadable: no source can update %s", id)
		case rec.Version != ver:
			add(FindingRecordMismatch, true, false, "source.json says %s, current is %s", rec.Version, ver)
		}
	}
	if sinfo, err := os.Lstat(filepath.Join(pdir, plugin.SourceFileName)); err == nil && sinfo.Mode().IsRegular() && lacksReadBits(sinfo) {
		add(FindingBadMode, true, false, "source.json has mode %o: the hub cannot read it", sinfo.Mode().Perm())
	}
	return d
}

func errOr(err error, def string) string {
	if err != nil {
		return err.Error()
	}
	return def
}

// repair is the helper's half. It looks again as root, never trusting the
// hub's diagnosis, and returns what it did.
func (a *Applier) repair(req Request) (actions []string, aerr *applyError) {
	if !idRE.MatchString(req.Plugin) || len(req.Plugin) < 2 || len(req.Plugin) > 40 {
		return nil, fail(CodeBadRequest, "%q is not a plugin id", req.Plugin)
	}
	if aerr := a.checkPluginsDir(); aerr != nil {
		return nil, aerr
	}
	a.step(req.Plugin, req.Action, "", StepRepairing)
	pdir := filepath.Join(a.PluginsDir, req.Plugin)
	d := Diagnose(a.PluginsDir, req.Plugin)
	if !d.Present {
		return nil, fail(CodeNotInstalled, "%s is not installed", req.Plugin)
	}
	did := func(format string, args ...any) { actions = append(actions, fmt.Sprintf(format, args...)) }
	info, _ := os.Lstat(pdir)
	if !info.IsDir() { // a link or a file: never followed
		return nil, fail(CodeHandInstalled, "%s is not a directory: remove it from the store or by hand", pdir)
	}

	// Remove what is left and cannot be used, when the hub asks for a reinstall.
	// A plugin the store did not install and that works is never touched.
	if req.Reinstall {
		if d.Usable && d.Healthy() {
			return nil, fail(CodeHandInstalled, "%s works: nothing to reinstall", req.Plugin)
		}
		if _, err := os.Lstat(filepath.Join(pdir, plugin.ManifestName)); err == nil && d.Usable {
			return nil, fail(CodeHandInstalled, "%s was put there by hand: the store does not remove it", req.Plugin)
		}
		if err := os.RemoveAll(pdir); err != nil {
			return actions, failErr(CodeInternal, err, "cannot remove %s", pdir)
		}
		did("removed %s, which could not be used", pdir)
		return actions, nil
	}

	for _, f := range d.Findings {
		switch f.Code {
		case FindingLeftovers:
			entries, _ := os.ReadDir(pdir)
			for _, e := range entries {
				if !isLeftover(e.Name()) {
					continue
				}
				if err := os.RemoveAll(filepath.Join(pdir, e.Name())); err != nil {
					return actions, failErr(CodeInternal, err, "cannot remove %s", e.Name())
				}
				did("removed the leftover %s", e.Name())
			}
		case FindingCurrentBroken:
			versions := versionDirs(pdir, req.Plugin)
			if len(versions) == 0 {
				continue
			}
			target := versions[0]
			if rec, ok := plugin.ReadSourceRecord(pdir); ok {
				for _, v := range versions {
					if v == rec.Version {
						target = v
					}
				}
			}
			if err := os.RemoveAll(filepath.Join(pdir, plugin.CurrentName)); err != nil {
				return actions, failErr(CodeInternal, err, "cannot replace current")
			}
			if err := switchCurrent(pdir, target); err != nil {
				return actions, failErr(CodeInternal, err, "cannot point current at %s", target)
			}
			did("pointed current at version %s", target)
		}
	}
	// Records and modes are looked at after the link, which can have changed.
	dir, versioned, err := plugin.ResolveCurrent(pdir)
	if err == nil && versioned {
		ver := filepath.Base(dir)
		if rec, ok := plugin.ReadSourceRecord(pdir); ok && rec.Version != ver {
			rec.Previous, rec.Version, rec.SHA256 = rec.Version, ver, ""
			if err := plugin.WriteSourceRecord(pdir, rec); err != nil {
				return actions, failErr(CodeInternal, err, "cannot rewrite source.json")
			}
			did("source.json now says version %s (it said %s)", ver, rec.Previous)
		}
	}
	for _, p := range a.readablePaths(pdir) {
		st, err := os.Lstat(p)
		if err != nil || st.Mode()&os.ModeSymlink != 0 || !lacksReadBits(st) {
			continue
		}
		want := os.FileMode(0o044)
		if st.IsDir() {
			want = 0o055
		}
		if err := os.Chmod(p, st.Mode().Perm()|want); err != nil {
			return actions, failErr(CodeInternal, err, "cannot change the mode of %s", p)
		}
		did("made %s readable by the hub (mode %o)", filepath.Base(p), st.Mode().Perm()|want)
	}
	if len(actions) == 0 {
		did("nothing to repair here")
	}
	return actions, nil
}

// readablePaths are the paths whose mode the repair looks at: the plugin
// directory, its version directories, current's target and source.json.
func (a *Applier) readablePaths(pdir string) []string {
	paths := []string{pdir}
	entries, _ := os.ReadDir(pdir)
	for _, e := range entries {
		if e.IsDir() && !isLeftover(e.Name()) {
			paths = append(paths, filepath.Join(pdir, e.Name()))
		}
	}
	return append(paths, filepath.Join(pdir, plugin.SourceFileName))
}
