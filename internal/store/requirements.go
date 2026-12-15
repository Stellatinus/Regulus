package store

import (
	"fmt"
	"strings"

	"github.com/CodexCircle/Regulus/internal/plugin"
)

// The rules between plugins (#518, docs/plugins/store.md "Requirements"). The
// pure checks live in internal/plugin, so the hub, the root helper and the
// supervisor of the plugins apply the same rules; this file turns them into
// the store's refusals and reads the installed plugins' manifests.

func pluginNeeds(ns []Need) []plugin.Need {
	out := make([]plugin.Need, 0, len(ns))
	for _, n := range ns {
		out = append(out, plugin.Need{Capability: n.Capability, Optional: n.Optional})
	}
	return out
}

func requirementFromIndex(id string, v IndexVersion) plugin.Requirement {
	return plugin.Requirement{ID: id, Provides: append([]string(nil), v.Provides...), Needs: pluginNeeds(v.Needs)}
}

func installedRequirements(dir string) (map[string]plugin.Requirement, []plugin.Requirement) {
	found, _, err := plugin.Discover(dir)
	if err != nil {
		return map[string]plugin.Requirement{}, nil
	}
	byID := map[string]plugin.Requirement{}
	all := make([]plugin.Requirement, 0, len(found))
	for _, f := range found {
		r := plugin.RequirementOf(f.Manifest)
		byID[r.ID] = r
		all = append(all, r)
	}
	return byID, all
}

func requirementsExcept(all []plugin.Requirement, id string) []plugin.Requirement {
	out := make([]plugin.Requirement, 0, len(all))
	for _, r := range all {
		if r.ID != id {
			out = append(out, r)
		}
	}
	return out
}

func needsUnmetError(id string, missing []string) *Error {
	msg := fmt.Sprintf("%s needs %s, which no installed plugin provides", id, strings.Join(missing, ", "))
	return &Error{CodeStr: ErrCodeNeedsUnmet, Msg: msg, Extra: map[string]any{
		"plugin": id, "missing": strings.Join(missing, ", "),
	}}
}

func requiredByError(id string, dependents, capabilities []string) *Error {
	msg := fmt.Sprintf("%s is needed by %s: it cannot stop providing %s while they depend on it",
		id, strings.Join(dependents, ", "), strings.Join(capabilities, ", "))
	return &Error{CodeStr: ErrCodeRequiredBy, Msg: msg, Extra: map[string]any{
		"plugin": id, "dependents": strings.Join(dependents, ", "), "capabilities": strings.Join(capabilities, ", "),
	}}
}

func dependencyCycleError(cycle []string) *Error {
	msg := "the change would create a requirement cycle: " + strings.Join(cycle, " -> ")
	return &Error{CodeStr: ErrCodeDependencyCycle, Msg: msg, Extra: map[string]any{
		"cycle": strings.Join(cycle, " -> "),
	}}
}

// checkChange checks installing or changing a plugin to target when old is the
// version installed now (nil for a fresh install) and others are the installed
// plugins other than target. It checks what the change stops providing, the
// target's own needs and cycles through target.
func checkChange(target plugin.Requirement, old *plugin.Requirement, others []plugin.Requirement) *Error {
	if old != nil {
		if deps, caps := plugin.StopsProviding(*old, target, others); len(deps) > 0 {
			return requiredByError(target.ID, deps, caps)
		}
	}
	all := append(append([]plugin.Requirement{}, others...), target)
	if missing := plugin.MissingNeeds(target, all); len(missing) > 0 {
		return needsUnmetError(target.ID, missing)
	}
	if cycle := plugin.FindCycle(all, target.ID); len(cycle) > 0 {
		return dependencyCycleError(cycle)
	}
	return nil
}

// checkRemoval checks removing target when others are the installed plugins
// other than it.
func checkRemoval(target plugin.Requirement, others []plugin.Requirement) *Error {
	if deps, caps := plugin.StopsProviding(target, plugin.Requirement{ID: target.ID}, others); len(deps) > 0 {
		return requiredByError(target.ID, deps, caps)
	}
	return nil
}
