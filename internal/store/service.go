package store

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/sigstore/sigstore-go/pkg/bundle"
	"github.com/sigstore/sigstore-go/pkg/root"
	"github.com/sigstore/sigstore-go/pkg/verify"

	"github.com/CodexCircle/Regulus/internal/update"
)

// Trust levels of a source.
const (
	TrustOfficial = "official"
	TrustCustom   = "custom"
)

// OfficialName and OfficialURL name the default source, regulus-plugins. The
// URL is where its publish-index workflow is meant to serve the index (GitHub
// Pages); that workflow has not run yet, so nothing answers there today.
const (
	OfficialName = "regulus-plugins"
	OfficialURL  = "https://stellatinus.github.io/Regulus-Plugins/index.json"
	// officialSigner is the identity of the workflow that signs the official
	// index: publish-index.yml at main (docs/plugins/store.md, "The index").
	officialSigner = "https://github.com/Stellatinus/Regulus-Plugins/.github/workflows/publish-index.yml@refs/heads/main"
	officialIssuer = "https://token.actions.githubusercontent.com"
	// bundleSuffix: the Sigstore bundle of index.json is index.json.sigstore.json.
	bundleSuffix = ".sigstore.json"
)

// Source is one place plugins come from: an index address and who must have
// signed it.
type Source struct {
	Name  string `yaml:"name" json:"name"`
	URL   string `yaml:"url" json:"url"`
	Trust string `yaml:"trust" json:"trust"`
	// Channel is the channel followed for this source; empty follows the hub's.
	Channel string `yaml:"channel" json:"channel"`
	// Signer and Issuer pin the signing identity of a custom source (the
	// certificate's subject and the OIDC issuer). A custom source with no
	// Signer is refused: an unverifiable index is never offered.
	Signer string `yaml:"signer" json:"signer"`
	Issuer string `yaml:"issuer" json:"issuer"`
}

// DefaultSources is what a hub with no configuration uses: the official one.
func DefaultSources() []Source {
	return []Source{{Name: OfficialName, URL: OfficialURL, Trust: TrustOfficial, Issuer: officialIssuer, Signer: officialSigner}}
}

// ValidateSources checks a configured list; the official source is not a
// configuration entry and cannot be shadowed.
func ValidateSources(list []Source) error {
	names := map[string]bool{OfficialName: true, AppsName: true}
	for i, s := range list {
		switch {
		case s.Name == "" || !idRE.MatchString(s.Name):
			return fmt.Errorf("plugin_sources[%d]: name %q must be lower-case letters, digits and hyphens", i, s.Name)
		case names[s.Name]:
			return fmt.Errorf("plugin_sources[%d]: name %q is used already", i, s.Name)
		case s.URL == "":
			return fmt.Errorf("plugin_sources[%d]: url is empty", i)
		case s.Trust != TrustCustom:
			return fmt.Errorf("plugin_sources[%d]: trust must be %q (the official source is built in)", i, TrustCustom)
		case s.Signer == "":
			return fmt.Errorf("plugin_sources[%d]: a custom source must pin the signing identity (signer)", i)
		case s.Channel != "" && !update.Channel(s.Channel).Valid():
			return fmt.Errorf("plugin_sources[%d]: unknown channel %q", i, s.Channel)
		}
		names[s.Name] = true
	}
	return nil
}

// Verifier checks the Sigstore bundle of an index, made by signer.
type Verifier interface {
	Verify(ctx context.Context, index, bundle []byte, signer, issuer string) error
}

// ErrWrongSigner is what Verify returns, wrapped, when the index is signed
// with a valid signature by an identity other than the one pinned for its
// source. The page shows the message, which names both identities.
var ErrWrongSigner = errors.New("the index is signed by another identity than the one pinned for its source")

// SigstoreVerifier is the real Verifier: the code of the core's releases
// (update.SigstoreVerifier), with the identity of the source in place of the
// release workflow's. It has verified one real signed index (2026-11-26, the
// official one, which lists no plugin); an index with plugins is not tried yet.
type SigstoreVerifier struct {
	Trust update.TrustSource
	// withoutSCT is for the tests, which sign with the virtual Sigstore.
	withoutSCT bool
}

// Verify implements Verifier.
func (v SigstoreVerifier) Verify(ctx context.Context, index, bundleJSON []byte, signer, issuer string) error {
	var b bundle.Bundle
	if err := b.UnmarshalJSON(bundleJSON); err != nil {
		return fmt.Errorf("the signature file is not a Sigstore bundle: %w", err)
	}
	trust := v.Trust
	if trust == nil {
		trust = update.PublicTrust("")
	}
	material, err := trust(ctx)
	if err != nil {
		return err
	}
	return v.verifyEntity(material, &b, index, signer, issuer)
}

// verifyEntity checks that entity is a signature of index made by exactly
// signer (issued by issuer). When a signature is valid for the data but made by
// another identity, the error says which one signed and which one was pinned.
func (v SigstoreVerifier) verifyEntity(material root.TrustedMaterial, entity verify.SignedEntity, index []byte, signer, issuer string) error {
	sv := &update.SigstoreVerifier{Trust: v.Trust, Issuer: issuer, Signer: func(string) string { return signer }, WithoutSCT: v.withoutSCT}
	err := sv.VerifyEntity(material, entity, "", index)
	if err == nil {
		return nil
	}
	if got := signerOf(entity); got != "" && got != signer {
		return fmt.Errorf("%w: it is signed by %s, and this source pins %s", ErrWrongSigner, got, signer)
	}
	return err
}

// signerOf is the identity (the subject alternative name of the signing
// certificate) a bundle claims, or "" when it cannot be read. It is only used
// to word an error: the decision is the verifier's, never this.
func signerOf(entity verify.SignedEntity) string {
	content, err := entity.VerificationContent()
	if err != nil || content == nil {
		return ""
	}
	cert := content.Certificate()
	if cert == nil {
		return ""
	}
	if len(cert.URIs) > 0 {
		return cert.URIs[0].String()
	}
	if len(cert.EmailAddresses) > 0 {
		return cert.EmailAddresses[0]
	}
	return ""
}

// Fetcher reads a URL.
type Fetcher func(ctx context.Context, url string) ([]byte, error)

// HTTPFetcher reads over HTTPS (HTTP only for a loopback address, for tests
// and a local mirror) with a size limit.
func HTTPFetcher(c *http.Client) Fetcher {
	if c == nil {
		c = &http.Client{Timeout: 20 * time.Second}
	}
	return func(ctx context.Context, url string) ([]byte, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", "regulus-hub-store")
		resp, err := c.Do(req)
		if err != nil {
			return nil, err
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("%s answered %s", url, resp.Status)
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, MaxIndexSize+1))
		if err != nil {
			return nil, err
		}
		if len(data) > MaxIndexSize {
			return nil, errors.New("the index is too large")
		}
		return data, nil
	}
}

// Source states of the contract.
const (
	StateOK      = "ok"
	StateError   = "error"
	StateExpired = "expired"
)

// SourceJSON is a source's state in GET /api/store.
type SourceJSON struct {
	Name string `json:"name"`
	// Type is what the source offers: "plugins" or "apps".
	Type     string `json:"type"`
	Trust    string `json:"trust"`
	State    string `json:"state"`
	Error    string `json:"error,omitempty"`
	IssuedAt string `json:"issued_at,omitempty"`
	Expires  string `json:"expires,omitempty"`
}

// CatalogueJSON is the answer of GET /api/store.
type CatalogueJSON struct {
	Sources []SourceJSON `json:"sources"`
	Plugins []PluginJSON `json:"plugins"`
	// Apps are the apps of the sources of apps (#774).
	Apps []AppJSON `json:"apps"`
	// Automations are the automations of the sources of automations (#1467).
	Automations []AutomationJSON `json:"automations"`
	// AppNodes summarizes server readiness for app installations across the
	// fleet (#892). Absent when not reported.
	AppNodes *AppNodesSummaryJSON `json:"app_nodes,omitempty"`
	// Installer says whether an install can work on this hub at all, so the
	// page does not offer a button that cannot (#524). Absent when the hub has
	// no installer.
	Installer *Readiness `json:"installer,omitempty"`
}

// Options of a Service.
type Options struct {
	Sources []Source
	// AppSources are the sources of apps (DefaultAppSources); none when empty.
	AppSources []Source
	// AutomationSources are the sources of automations (#1467); none when empty.
	AutomationSources []Source
	Verifier          Verifier
	Fetch             Fetcher
	Now               func() time.Time
	// HubChannel returns the channel the hub follows.
	HubChannel func(context.Context) update.Channel
	// Env returns what versions are checked against; Installed is filled per call.
	Env func() Env
	// Installed returns the installed plugins by id: their version and the
	// source they came from ("" for one put there by hand).
	Installed func() map[string]InstalledInfo
	// InstalledApps returns the apps installed on this machine by id, with
	// their version.
	InstalledApps func() map[string]string
	// InstalledAppsFleet returns where each app is installed across the hub
	// and connected servers (#892). When set, it supersedes InstalledApps.
	InstalledAppsFleet func(ctx context.Context) AppInstallSummary
	// InstalledAutomations returns installed automations by id (#1467).
	InstalledAutomations func(ctx context.Context) map[string]string
	// TTL is how long a read index is reused; default 15 minutes.
	TTL time.Duration
}

// InstalledInfo is an installed plugin as the catalogue needs it.
type InstalledInfo struct {
	Version  string
	Source   string
	Previous string
	Pinned   bool
	Provides []string
	Needs    []Need
}

type sourceState struct {
	index       Index
	apps        AppsIndex        // the index of an apps source
	automations AutomationsIndex // the index of an automations source (#1467)
	expires     time.Time
	raw       []byte // the signed bytes of index, and its signature bundle,
	bundle    []byte // kept for the helper, which verifies them again
	have      bool
	lastIssue time.Time // issued_at of the last verified index: never go back
	err       string
	tried     time.Time
}

// Service reads the indexes of its sources and keeps the last good one.
type Service struct {
	o  Options
	mu sync.Mutex
	st map[string]*sourceState
}

// New returns a Service. Sources empty means DefaultSources.
func New(o Options) *Service {
	if len(o.Sources) == 0 {
		o.Sources = DefaultSources()
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.TTL == 0 {
		o.TTL = 15 * time.Minute
	}
	if o.Fetch == nil {
		o.Fetch = HTTPFetcher(nil)
	}
	if o.HubChannel == nil {
		o.HubChannel = func(context.Context) update.Channel { return update.Stable }
	}
	return &Service{o: o, st: map[string]*sourceState{}}
}

// refresh reads one source; it keeps the previous good index on failure. An
// apps source is parsed as an apps index, any other as a plugin index.
func (s *Service) refresh(ctx context.Context, src Source, st *sourceState, apps bool) {
	now := s.o.Now()
	st.tried = now
	fail := func(err error) { st.err = err.Error() }
	if s.o.Verifier == nil {
		fail(errors.New("no signature verifier is configured: an index is never offered unverified"))
		return
	}
	data, err := s.o.Fetch(ctx, src.URL)
	if err != nil {
		fail(err)
		return
	}
	bundle, err := s.o.Fetch(ctx, src.URL+bundleSuffix)
	if err != nil {
		fail(fmt.Errorf("the signature of the index: %w", err))
		return
	}
	if err := s.o.Verifier.Verify(ctx, data, bundle, src.Signer, src.Issuer); err != nil {
		fail(fmt.Errorf("the signature of the index is not valid: %w", err))
		return
	}
	var issued, expires time.Time
	var ix Index
	var aix AppsIndex
	if apps {
		aix, err = ParseAppsIndex(data, now)
		issued, expires = aix.IssuedAt, aix.Expires
	} else {
		ix, err = ParseIndex(data, now)
		issued, expires = ix.IssuedAt, ix.Expires
	}
	if err == nil && !st.lastIssue.IsZero() && issued.Before(st.lastIssue) {
		err = fmt.Errorf("%w (issued %s, last verified %s)", ErrOlder, issued.UTC().Format(time.RFC3339), st.lastIssue.UTC().Format(time.RFC3339))
	}
	if err != nil {
		fail(err)
		return
	}
	st.index, st.apps, st.expires = ix, aix, expires
	st.raw, st.bundle, st.have, st.lastIssue, st.err = data, bundle, true, issued, ""
}

// state returns the state of a source, reading it again when its last read is
// older than the TTL. The caller holds s.mu.
func (s *Service) state(ctx context.Context, src Source, now time.Time, apps bool) *sourceState {
	st := s.st[src.Name]
	if st == nil {
		st = &sourceState{}
		s.st[src.Name] = st
	}
	if st.tried.IsZero() || now.Sub(st.tried) >= s.o.TTL {
		s.refresh(ctx, src, st, apps)
	}
	return st
}

func (s *Service) appState(ctx context.Context, src Source, now time.Time) *sourceState {
	return s.state(ctx, src, now, true)
}

// sourceJSON is how a source's state is shown.
func sourceJSON(src Source, kind string, st *sourceState, now time.Time) SourceJSON {
	sj := SourceJSON{Name: src.Name, Type: kind, Trust: src.Trust, State: StateOK, Error: st.err}
	if st.have {
		sj.IssuedAt, sj.Expires = st.lastIssue.UTC().Format(time.RFC3339), st.expires.UTC().Format(time.RFC3339)
		if !now.Before(st.expires) {
			sj.State = StateExpired
			if sj.Error == "" {
				sj.Error = ErrExpired.Error()
			}
		}
	}
	if st.err != "" && sj.State == StateOK {
		sj.State = StateError
	}
	return sj
}

// Catalogue returns the plugins of every source, reading a source again when
// its last read is older than the TTL. A source that cannot be read is shown
// with its error; its last good index is still used while it has not expired.
func (s *Service) Catalogue(ctx context.Context) CatalogueJSON {
	var fleetSummary *AppInstallSummary
	if s.o.InstalledAppsFleet != nil {
		sum := s.o.InstalledAppsFleet(ctx)
		if sum.ByApp == nil {
			sum.ByApp = map[string][]InstalledAppNode{}
		}
		fleetSummary = &sum
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.o.Now()
	hub := s.o.HubChannel(ctx)
	out := CatalogueJSON{Sources: []SourceJSON{}, Plugins: []PluginJSON{}, Apps: []AppJSON{}, Automations: []AutomationJSON{}}
	if fleetSummary != nil {
		out.AppNodes = &AppNodesSummaryJSON{Ready: fleetSummary.ReadyNodes, Unknown: nonNilS(fleetSummary.UnknownNodes)}
	}
	installed := map[string]string{}
	from := map[string]string{}
	meta := map[string]InstalledInfo{}
	if s.o.Installed != nil {
		meta = s.o.Installed()
		for id, in := range meta {
			installed[id], from[id] = in.Version, in.Source
		}
	}
	taken := map[string]bool{}
	for _, src := range s.o.Sources {
		st := s.state(ctx, src, now, false)
		sj := sourceJSON(src, "plugins", st, now)
		out.Sources = append(out.Sources, sj)
		if !st.have || sj.State == StateExpired {
			continue
		}
		ch := hub
		if src.Channel != "" {
			ch = update.Channel(src.Channel)
		}
		env := s.o.Env()
		env.Installed, env.InstalledFrom, env.InstalledMeta = installed, from, meta
		for _, p := range Catalogue(st.index, src.Name, ch, env) {
			// An installed plugin remembers the source it came from and is
			// shown as installed only there. One put there by hand has no
			// source: the first source in the list that offers the id owns it.
			if taken[p.ID] && from[p.ID] == "" {
				p.Installed = nil
			}
			taken[p.ID] = true
			out.Plugins = append(out.Plugins, p)
		}
	}
	var installedApps map[string]string
	if fleetSummary == nil && s.o.InstalledApps != nil {
		installedApps = s.o.InstalledApps()
	}
	seenApp := map[string]bool{}
	for _, src := range s.o.AppSources {
		st := s.appState(ctx, src, now)
		sj := sourceJSON(src, "apps", st, now)
		out.Sources = append(out.Sources, sj)
		if !st.have || sj.State == StateExpired {
			continue
		}
		ch := hub
		if src.Channel != "" {
			ch = update.Channel(src.Channel)
		}
		env := s.o.Env()
		env.InstalledApps = installedApps
		if fleetSummary != nil {
			env.InstalledAppsFleet = fleetSummary.ByApp
		}
		for _, a := range AppsCatalogue(st.apps, src.Name, ch, env) {
			if seenApp[a.ID] {
				a.Installed = nil
				a.Installations = []InstalledAppNode{}
			}
			seenApp[a.ID] = true
			out.Apps = append(out.Apps, a)
		}
	}
	var installedAutos map[string]string
	if s.o.InstalledAutomations != nil {
		installedAutos = s.o.InstalledAutomations(ctx)
	}
	seenAuto := map[string]bool{}
	for _, src := range s.o.AutomationSources {
		st := s.automationState(ctx, src, now)
		sj := sourceJSON(src, "automations", st, now)
		out.Sources = append(out.Sources, sj)
		if !st.have || sj.State == StateExpired {
			continue
		}
		for _, a := range AutomationsCatalogue(st.automations, src.Name, installedAutos) {
			if seenAuto[a.ID] {
				a.Installed = nil
			}
			seenAuto[a.ID] = true
			out.Automations = append(out.Automations, a)
		}
	}
	return out
}
