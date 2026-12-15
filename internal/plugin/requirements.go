package plugin

import "sort"

// Requirement is what a plugin provides and needs for the checks between
// plugins (#518). The store checks an index entry or a package, and the
// supervisor checks what is installed before it starts a plugin.
type Requirement struct {
	ID       string
	Provides []string
	Needs    []Need
}

// RequirementOf returns what a manifest provides and needs.
func RequirementOf(m Manifest) Requirement {
	return Requirement{ID: m.ID, Provides: append([]string(nil), m.Provides...), Needs: append([]Need(nil), m.Needs...)}
}

// MissingNeeds returns the non-optional capabilities of target that no plugin
// in all provides. A plugin never satisfies its own need (the manifest refuses
// one, and an index entry is not trusted to keep that rule).
func MissingNeeds(target Requirement, all []Requirement) []string {
	providers := map[string]bool{}
	for _, p := range all {
		if p.ID == target.ID {
			continue
		}
		for _, c := range p.Provides {
			providers[c] = true
		}
	}
	seen := map[string]bool{}
	var missing []string
	for _, n := range target.Needs {
		if n.Optional || providers[n.Capability] || seen[n.Capability] {
			continue
		}
		seen[n.Capability] = true
		missing = append(missing, n.Capability)
	}
	sort.Strings(missing)
	return missing
}

// StopsProviding says which installed plugins (from others) would be left
// needing a capability if a plugin changed from old to next: every capability
// old provides and next does not, which another plugin still needs and no
// other installed plugin provides. old and next are two versions of one plugin.
func StopsProviding(old, next Requirement, others []Requirement) (dependents, capabilities []string) {
	nextProvides := map[string]bool{}
	for _, c := range next.Provides {
		nextProvides[c] = true
	}
	lost := map[string]bool{}
	for _, c := range old.Provides {
		if !nextProvides[c] {
			lost[c] = true
		}
	}
	if len(lost) == 0 {
		return nil, nil
	}
	// Who still provides each lost capability (never the changing plugin).
	providers := map[string]map[string]bool{}
	for _, o := range others {
		if o.ID == old.ID {
			continue
		}
		for _, c := range o.Provides {
			if !lost[c] {
				continue
			}
			if providers[c] == nil {
				providers[c] = map[string]bool{}
			}
			providers[c][o.ID] = true
		}
	}
	depSet, capSet := map[string]bool{}, map[string]bool{}
	for _, o := range others {
		if o.ID == old.ID {
			continue
		}
		for _, n := range o.Needs {
			if n.Optional || !lost[n.Capability] {
				continue
			}
			// Another installed plugin (not the changing one, not the
			// dependent itself) still provides it: the need stays met.
			still := false
			for id := range providers[n.Capability] {
				if id != o.ID {
					still = true
					break
				}
			}
			if !still {
				depSet[o.ID] = true
				capSet[n.Capability] = true
			}
		}
	}
	for id := range depSet {
		dependents = append(dependents, id)
	}
	for c := range capSet {
		capabilities = append(capabilities, c)
	}
	sort.Strings(dependents)
	sort.Strings(capabilities)
	return dependents, capabilities
}

// FindCycle returns a requirement cycle reachable from the plugin fromID in
// reqs, as plugin ids with the first repeated at the end ("a -> b -> a"), or
// nil. Optional needs never make a cycle. With fromID empty, any plugin is a
// starting point.
func FindCycle(reqs []Requirement, fromID string) []string {
	byID := map[string]Requirement{}
	var ids []string
	for _, r := range reqs {
		if _, ok := byID[r.ID]; !ok {
			ids = append(ids, r.ID)
		}
		byID[r.ID] = r
	}
	sort.Strings(ids)
	adj := map[string][]string{}
	for _, id := range ids {
		r := byID[id]
		seen := map[string]bool{}
		for _, n := range r.Needs {
			if n.Optional {
				continue
			}
			for _, p := range reqs {
				if p.ID == id || seen[p.ID] {
					continue
				}
				for _, c := range p.Provides {
					if c == n.Capability {
						seen[p.ID] = true
						adj[id] = append(adj[id], p.ID)
						break
					}
				}
			}
		}
		sort.Strings(adj[id])
	}
	state := map[string]int{}
	var stack []string
	var cycle []string
	var dfs func(id string) bool
	dfs = func(id string) bool {
		state[id] = 1
		stack = append(stack, id)
		for _, nxt := range adj[id] {
			switch state[nxt] {
			case 0:
				if dfs(nxt) {
					return true
				}
			case 1:
				for i, x := range stack {
					if x == nxt {
						cycle = append(append([]string(nil), stack[i:]...), nxt)
						return true
					}
				}
			}
		}
		stack = stack[:len(stack)-1]
		state[id] = 2
		return false
	}
	if fromID != "" {
		if _, ok := byID[fromID]; ok && dfs(fromID) {
			return cycle
		}
		return nil
	}
	for _, id := range ids {
		if state[id] == 0 && dfs(id) {
			return cycle
		}
	}
	return nil
}
