package store

import (
	"context"
	"encoding/json"
	"sort"
	"time"

	"github.com/CodexCircle/Regulus/internal/automation"
	"github.com/CodexCircle/Regulus/internal/update"
)

// AutomationsIndex is the signed list of a source's automations (#1467).
type AutomationsIndex struct {
	Format      int               `json:"format"`
	Source      string            `json:"source"`
	IssuedAt    time.Time         `json:"issued_at"`
	Expires     time.Time         `json:"expires"`
	Automations []IndexAutomation `json:"automations"`
}

// IndexAutomation is one automation entry in a signed automations index.
type IndexAutomation struct {
	ID              string              `json:"id"`
	Name            string              `json:"name"`
	Description     string              `json:"description"`
	DescriptionI18n *Text               `json:"description_i18n,omitempty"`
	Category        string              `json:"category,omitempty"`
	Homepage        string              `json:"homepage,omitempty"`
	Versions        []AutomationVersion `json:"versions"`
}

// AutomationVersion is one release of a store automation.
type AutomationVersion struct {
	Version     string                `json:"version"`
	Channel     string                `json:"channel"`
	ReleasedAt  string                `json:"released_at,omitempty"`
	Requires    string                `json:"requires,omitempty"`
	Yanked      bool                  `json:"yanked,omitempty"`
	Permissions []string              `json:"permissions,omitempty"`
	Definition  automation.Definition `json:"definition"`
}

// AutomationJSON is an automation as the unified store page shows it (#1467).
type AutomationJSON struct {
	ID              string                `json:"id"`
	Name            string                `json:"name"`
	Description     string                `json:"description"`
	DescriptionI18n *Text                 `json:"description_i18n,omitempty"`
	Source          string                `json:"source"`
	Category        string                `json:"category,omitempty"`
	Homepage        string                `json:"homepage,omitempty"`
	Channel         string                `json:"channel,omitempty"`
	Latest          *string               `json:"latest"`
	Installed       *InstalledJSON        `json:"installed"`
	Permissions     []string              `json:"permissions"`
	Definition      automation.Definition `json:"definition,omitempty"`
}

// ParseAutomationsIndex parses and validates a signed automations index.
func ParseAutomationsIndex(raw []byte, now time.Time) (AutomationsIndex, error) {
	var ix AutomationsIndex
	if err := json.Unmarshal(raw, &ix); err != nil {
		return AutomationsIndex{}, err
	}
	if ix.Format != FormatVersion {
		return AutomationsIndex{}, ErrFormat
	}
	if ix.IssuedAt.After(now.Add(clockSkew)) {
		return AutomationsIndex{}, ErrFormat
	}
	if !ix.Expires.After(now) {
		return AutomationsIndex{}, ErrExpired
	}
	return ix, nil
}

// AutomationsCatalogue turns a verified automations index into store DTOs (#1467).
func AutomationsCatalogue(ix AutomationsIndex, source string, installed map[string]string) []AutomationJSON {
	out := []AutomationJSON{}
	for _, a := range ix.Automations {
		type item struct {
			v   update.Version
			ver AutomationVersion
		}
		var items []item
		for _, v := range a.Versions {
			pv, err := update.ParseVersion(v.Version)
			if err != nil {
				continue
			}
			items = append(items, item{pv, v})
		}
		if len(items) == 0 {
			continue
		}
		sort.SliceStable(items, func(i, j int) bool { return items[i].v.Compare(items[j].v) > 0 })
		var latest *string
		var latestVer AutomationVersion
		for _, it := range items {
			if !it.ver.Yanked {
				l := it.ver.Version
				latest = &l
				latestVer = it.ver
				break
			}
		}
		if latest == nil {
			latestVer = items[0].ver
		}
		perms := latestVer.Permissions
		if perms == nil {
			perms = []string{}
		}
		dto := AutomationJSON{
			ID:              a.ID,
			Name:            a.Name,
			Description:     a.Description,
			DescriptionI18n: a.DescriptionI18n,
			Source:          source,
			Category:        a.Category,
			Homepage:        a.Homepage,
			Channel:         latestVer.Channel,
			Latest:          latest,
			Permissions:     perms,
			Definition:      latestVer.Definition,
		}
		if ver, ok := installed[a.ID]; ok {
			dto.Installed = &InstalledJSON{Version: ver}
		}
		out = append(out, dto)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (s *Service) automationState(ctx context.Context, src Source, now time.Time) *sourceState {
	st := s.st[src.Name]
	if st == nil {
		st = &sourceState{}
		s.st[src.Name] = st
	}
	if !st.tried.IsZero() && now.Sub(st.tried) < s.o.TTL {
		return st
	}
	st.tried = now
	if s.o.Fetch == nil || s.o.Verifier == nil {
		if !st.have {
			st.err = "store fetcher or verifier not configured"
		}
		return st
	}
	raw, err := s.o.Fetch(ctx, src.URL)
	if err != nil {
		st.err = err.Error()
		return st
	}
	bundle, err := s.o.Fetch(ctx, src.URL+bundleSuffix)
	if err != nil {
		st.err = err.Error()
		return st
	}
	if err := s.o.Verifier.Verify(ctx, raw, bundle, src.Signer, src.Issuer); err != nil {
		st.err = err.Error()
		return st
	}
	ix, err := ParseAutomationsIndex(raw, now)
	if err != nil {
		st.err = err.Error()
		return st
	}
	if !st.lastIssue.IsZero() && ix.IssuedAt.Before(st.lastIssue) {
		st.err = ErrOlder.Error()
		return st
	}
	st.automations = ix
	st.raw = raw
	st.bundle = bundle
	st.expires = ix.Expires
	st.lastIssue = ix.IssuedAt
	st.have = true
	st.err = ""
	return st
}
