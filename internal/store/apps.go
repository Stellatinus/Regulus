package store

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/CodexCircle/Regulus/internal/plugin"
	"github.com/CodexCircle/Regulus/internal/update"
)

// AppsName and AppsURL name the default source of apps, Regulus-Apps, which
// writes and signs its index with the same workflow and layout as the plugin
// index (docs/plugins/store.md, "Regulus-Apps and Regulus-Automations copy the
// index"). Its signing identity is a constant of its own: the identity of the
// plugin index is not good for it, and the other way round.
const (
	AppsName = "regulus-apps"
	AppsURL  = "https://stellatinus.github.io/Regulus-Apps/index.json"
	// appsSigner is the identity of the workflow that signs the apps index:
	// publish-index.yml of Regulus-Apps at main.
	appsSigner = "https://github.com/Stellatinus/Regulus-Apps/.github/workflows/publish-index.yml@refs/heads/main"
)

// maxManifest bounds the app.yaml read out of a package.
const maxManifest = 1 << 20

// DefaultAppSources is the source of apps a hub uses: the official one.
func DefaultAppSources() []Source {
	return []Source{{Name: AppsName, URL: AppsURL, Trust: TrustOfficial, Issuer: officialIssuer, Signer: appsSigner}}
}

// Text is a text in the two languages of the project.
type Text struct {
	EN string `json:"en"`
	IT string `json:"it"`
}

// AppsIndex is the signed list of the apps of a source: the envelope of a
// plugin index with the key apps (appctl index of Regulus-Apps writes it).
// Fields it does not know are ignored.
type AppsIndex struct {
	Format   int        `json:"format"`
	Source   string     `json:"source"`
	IssuedAt time.Time  `json:"issued_at"`
	Expires  time.Time  `json:"expires"`
	Apps     []IndexApp `json:"apps"`
}

// IndexApp is one app of an index.
type IndexApp struct {
	ID          string            `json:"id"`
	Title       Text              `json:"title"`
	Description Text              `json:"description"`
	Category    string            `json:"category"`
	Suggested   bool              `json:"suggested"`
	Integrated  bool              `json:"integrated,omitempty"`
	Upstream    string            `json:"upstream"`
	Homepage    string            `json:"homepage"`
	Sheet       *AppSheet         `json:"sheet,omitempty"`
	Versions    []IndexAppVersion `json:"versions"`
}

// AppSheet holds the store page metadata from catalog.yaml carried in the
// signed index (#906).
type AppSheet struct {
	Tagline     Text             `json:"tagline,omitempty"`
	Description Text             `json:"description,omitempty"`
	Icon        string           `json:"icon,omitempty"`
	Screenshots []AppScreenshot  `json:"screenshots,omitempty"`
	Internet    *AppInternetInfo `json:"internet,omitempty"`
	Access      *AppAccessInfo   `json:"access,omitempty"`
}

// AppScreenshot is a hub-fetched, SHA-256-verified screenshot reference (#906, SEC-8, SEC-13).
type AppScreenshot struct {
	URL     string `json:"url"`
	SHA256  string `json:"sha256"`
	Caption Text   `json:"caption,omitempty"`
}

// AppInternetInfo describes when and why an app needs internet access.
type AppInternetInfo struct {
	Needed bool `json:"needed"`
	Reason Text `json:"reason,omitempty"`
}

// AppAccessInfo describes how an administrator uses the app (web, API, CLI).
type AppAccessInfo struct {
	WebPanel string `json:"web_panel,omitempty"`
	API      string `json:"api,omitempty"`
	APIDocs  string `json:"api_docs,omitempty"`
	CLI      string `json:"cli,omitempty"`
}

// AppUpdatePolicy is the author's update confirmation policy for an app version
// (Regulus-Apps#30, #845).
type AppUpdatePolicy struct {
	Confirm bool `json:"confirm"`
}

// InstalledAppNode is one server where an app is installed (#892).
type InstalledAppNode struct {
	Node          string `json:"node"`
	Name          string `json:"name"`
	Hub           bool   `json:"hub,omitempty"`
	Version       string `json:"version"`
	ConfirmUpdate bool   `json:"confirm_update,omitempty"`
}

// AppInstallSummary is where apps are installed across the hub and its
// connected servers, plus servers whose state could not be read (#892).
type AppInstallSummary struct {
	ByApp        map[string][]InstalledAppNode
	ReadyNodes   int
	UnknownNodes []string
}

// AppNodesSummaryJSON is the server-readiness summary in GET /api/store.
type AppNodesSummaryJSON struct {
	Ready   int      `json:"ready"`
	Unknown []string `json:"unknown"`
}

// IndexAppVersion is one release of an app. There is one package for every
// architecture: a manifest is text and the program is the image, pulled by
// digest.
type IndexAppVersion struct {
	Version        string           `json:"version"`
	Channel        string           `json:"channel"`
	ReleasedAt     string           `json:"released_at"`
	Regulus        string           `json:"regulus"`
	Images         []string         `json:"images"`
	Permissions    []string         `json:"permissions"`
	Artifact       AppArtifact      `json:"artifact"`
	Yanked         bool             `json:"yanked"`
	YankReason     string           `json:"yank_reason,omitempty"`
	Update         *AppUpdatePolicy `json:"update,omitempty"`
	QuickDeploy    bool             `json:"quick_deploy,omitempty"`
	RequiredInputs []string         `json:"required_inputs,omitempty"`
	Tested         string           `json:"tested,omitempty"`
	TestedOn       string           `json:"tested_on,omitempty"`
}

// AppArtifact is the package of an app version.
type AppArtifact struct {
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// ParseAppsIndex reads and validates an apps index at time now, with the same
// rules as ParseIndex: format 1, a valid lifetime, not expired, not issued in
// the future. It does not check the signature or the rollback rule.
func ParseAppsIndex(data []byte, now time.Time) (AppsIndex, error) {
	if len(data) > MaxIndexSize {
		return AppsIndex{}, fmt.Errorf("the index is larger than %d MiB", MaxIndexSize>>20)
	}
	var ix AppsIndex
	if err := json.Unmarshal(data, &ix); err != nil {
		return AppsIndex{}, fmt.Errorf("the index is not valid JSON: %w", err)
	}
	if ix.Format != FormatVersion {
		return AppsIndex{}, fmt.Errorf("%w (format %d, this one speaks %d)", ErrFormat, ix.Format, FormatVersion)
	}
	if ix.IssuedAt.IsZero() || ix.Expires.IsZero() || !ix.Expires.After(ix.IssuedAt) {
		return AppsIndex{}, errors.New("the index has no valid issued_at and expires")
	}
	if ix.IssuedAt.After(now.Add(clockSkew)) {
		return AppsIndex{}, errors.New("the index is issued in the future")
	}
	if !now.Before(ix.Expires) {
		return AppsIndex{}, fmt.Errorf("%w (%s)", ErrExpired, ix.Expires.UTC().Format(time.RFC3339))
	}
	seen := map[string]bool{}
	for _, a := range ix.Apps {
		if !idRE.MatchString(a.ID) || len(a.ID) < 2 || len(a.ID) > 40 {
			return AppsIndex{}, fmt.Errorf("the index has an app with a bad id %q", a.ID)
		}
		if seen[a.ID] {
			return AppsIndex{}, fmt.Errorf("the index lists %s twice", a.ID)
		}
		seen[a.ID] = true
		for _, v := range a.Versions {
			if _, err := update.ParseVersion(v.Version); err != nil {
				return AppsIndex{}, fmt.Errorf("%s: %w", a.ID, err)
			}
		}
	}
	return ix, nil
}

// AppVersionJSON, AppJSON and the types around them are the apps half of
// GET /api/store.
type AppVersionJSON struct {
	Version            string           `json:"version"`
	Channel            string           `json:"channel"`
	ReleasedAt         string           `json:"released_at"`
	Compatible         bool             `json:"compatible"`
	IncompatibleReason string           `json:"incompatible_reason,omitempty"`
	Images             []string         `json:"images"`
	Permissions        []string         `json:"permissions"`
	Yanked             bool             `json:"yanked"`
	Update             *AppUpdatePolicy `json:"update,omitempty"`
	QuickDeploy        bool             `json:"quick_deploy"`
	RequiredInputs     []string         `json:"required_inputs"`
	Tested             string           `json:"tested,omitempty"`
	TestedOn           string           `json:"tested_on,omitempty"`
	NotTestedNotice    bool             `json:"not_tested_by_project"`
}

// AppJSON is an app as the store page shows it.
type AppJSON struct {
	ID            string             `json:"id"`
	Title         Text               `json:"title"`
	Description   Text               `json:"description"`
	Category      string             `json:"category"`
	Suggested     bool               `json:"suggested"`
	Integrated    bool               `json:"integrated,omitempty"`
	Upstream      string             `json:"upstream,omitempty"`
	Homepage      string             `json:"homepage,omitempty"`
	Source        string             `json:"source"`
	Sheet         *AppSheetView      `json:"sheet,omitempty"`
	Installed     *InstalledJSON     `json:"installed"`
	Installations []InstalledAppNode `json:"installations"`
	Latest        *string            `json:"latest"`
	Versions      []AppVersionJSON   `json:"versions"`
}

// AppSheetView is the browser-safe app sheet returned by the hub API (#906, SEC-13).
// Screenshots point only to the hub's own origin, never third-party URLs.
type AppSheetView struct {
	Tagline     Text                `json:"tagline,omitempty"`
	Description Text                `json:"description,omitempty"`
	Icon        string              `json:"icon,omitempty"`
	Screenshots []AppScreenshotView `json:"screenshots,omitempty"`
	Internet    *AppInternetInfo    `json:"internet,omitempty"`
	Access      *AppAccessInfo      `json:"access,omitempty"`
}

// AppScreenshotView is a hub-origin screenshot entry (#906, SEC-13).
type AppScreenshotView struct {
	Index   int    `json:"index"`
	Src     string `json:"src"`
	Caption Text   `json:"caption,omitempty"`
}

// CheckAppVersion says whether this hub can run a version of an app, and why
// not: its `regulus` range must contain this release (a development build runs
// any), and it must name a package.
func CheckAppVersion(v IndexAppVersion, env Env) (ok bool, reason string) {
	if v.Regulus != "" {
		r, err := plugin.ParseRange(v.Regulus)
		if err != nil {
			return false, "its requirement on Regulus cannot be read: " + err.Error()
		}
		if env.HubKnown && !r.Contains(env.Hub) {
			return false, fmt.Sprintf("it needs Regulus %s; this is %s", v.Regulus, env.Hub)
		}
	}
	if v.Artifact.URL == "" || v.Artifact.SHA256 == "" {
		return false, "it names no package"
	}
	return true, ""
}

// AppsCatalogue turns an apps index into the apps of one source, for a hub that
// follows channel. Every app is listed; a version the channel does not offer is
// listed as not installable, with the reason. latest is the newest version that
// is offered, compatible and not yanked.
func AppsCatalogue(ix AppsIndex, source string, channel update.Channel, env Env) []AppJSON {
	out := []AppJSON{}
	for _, a := range ix.Apps {
		type item struct {
			v   update.Version
			dto AppVersionJSON
		}
		var items []item
		for _, v := range a.Versions {
			pv, err := update.ParseVersion(v.Version)
			if err != nil {
				continue
			}
			ok, why := CheckAppVersion(v, env)
			// An app is always listed, whatever its channel: a version on a
			// less stable channel than the hub follows is shown, with the
			// reason it cannot be installed yet, and is never "latest".
			if !channel.Offers(pv) {
				ok = false
				if why == "" {
					why = fmt.Sprintf("it is a %s version and this hub follows the %s channel; choose the %s channel in Settings to install it", pv.Channel(), channel, pv.Channel())
				}
			}
			dto := AppVersionJSON{
				Version: v.Version, Channel: string(pv.Channel()), ReleasedAt: v.ReleasedAt,
				Compatible: ok && !v.Yanked, IncompatibleReason: why, Yanked: v.Yanked,
				Images: nonNilS(v.Images), Permissions: nonNilS(v.Permissions), Update: v.Update,
				QuickDeploy: v.QuickDeploy, RequiredInputs: nonNilS(v.RequiredInputs),
				Tested: v.Tested, TestedOn: v.TestedOn,
				NotTestedNotice: v.Tested != "pass",
			}
			if v.Yanked && why == "" {
				dto.IncompatibleReason = "this version was withdrawn (yanked)"
			}
			items = append(items, item{pv, dto})
		}
		if len(items) == 0 {
			continue
		}
		sort.SliceStable(items, func(i, j int) bool { return items[i].v.Compare(items[j].v) > 0 })
		aj := AppJSON{
			ID: a.ID, Title: a.Title, Description: a.Description, Category: a.Category, Suggested: a.Suggested,
			Integrated: a.Integrated, Upstream: a.Upstream, Homepage: a.Homepage, Source: source,
			Installations: []InstalledAppNode{}, Versions: []AppVersionJSON{},
		}
		if a.Sheet != nil {
			sv := &AppSheetView{
				Tagline:     a.Sheet.Tagline,
				Description: a.Sheet.Description,
				Icon:        a.Sheet.Icon,
				Internet:    a.Sheet.Internet,
				Access:      a.Sheet.Access,
			}
			for idx, ss := range a.Sheet.Screenshots {
				if idx >= MaxAppScreenshots {
					break
				}
				if ss.SHA256 == "" || ss.URL == "" {
					continue
				}
				sv.Screenshots = append(sv.Screenshots, AppScreenshotView{
					Index:   idx,
					Src:     fmt.Sprintf("/api/store/apps/%s/screenshots/%d", a.ID, idx),
					Caption: ss.Caption,
				})
			}
			aj.Sheet = sv
		}
		for _, it := range items {
			aj.Versions = append(aj.Versions, it.dto)
			if aj.Latest == nil && it.dto.Compatible {
				l := it.dto.Version
				aj.Latest = &l
			}
		}
		if env.InstalledAppsFleet != nil {
			if inst := env.InstalledAppsFleet[a.ID]; len(inst) > 0 {
				aj.Installations = append([]InstalledAppNode(nil), inst...)
				ver := inst[0].Version
				for _, node := range inst {
					if node.Hub {
						ver = node.Version
						break
					}
				}
				aj.Installed = &InstalledJSON{Version: ver}
			}
		} else if v, ok := env.InstalledApps[a.ID]; ok {
			aj.Installed = &InstalledJSON{Version: v}
		}
		out = append(out, aj)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// AppCatalogEntry summarizes what the signed store catalog offers for one app.
type AppCatalogEntry struct {
	Latest         string
	Images         []string
	Permissions    []string
	AuthorConfirm  bool
	VersionImages  map[string][]string
	VersionConfirm map[string]bool
}

// AppCatalogInfo returns the latest compatible offered version and catalog
// metadata for app id from the verified app sources.
func (s *Service) AppCatalogInfo(ctx context.Context, id string) (AppCatalogEntry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.o.Now()
	hub := s.o.HubChannel(ctx)
	env := s.o.Env()
	for _, src := range s.o.AppSources {
		st := s.appState(ctx, src, now)
		if !st.have || !now.Before(st.expires) {
			continue
		}
		ch := hub
		if src.Channel != "" {
			ch = update.Channel(src.Channel)
		}
		for _, a := range st.apps.Apps {
			if a.ID != id {
				continue
			}
			byImg := map[string][]string{}
			byConf := map[string]bool{}
			for _, v := range a.Versions {
				byImg[v.Version] = nonNilS(v.Images)
				if v.Update != nil && v.Update.Confirm {
					byConf[v.Version] = true
				}
			}
			list := AppsCatalogue(AppsIndex{Apps: []IndexApp{a}}, src.Name, ch, env)
			if len(list) == 0 {
				return AppCatalogEntry{}, false
			}
			aj := list[0]
			out := AppCatalogEntry{VersionImages: byImg, VersionConfirm: byConf}
			if aj.Latest != nil {
				out.Latest = *aj.Latest
				for _, v := range aj.Versions {
					if v.Version == out.Latest {
						out.Images = v.Images
						out.Permissions = v.Permissions
						if v.Update != nil && v.Update.Confirm {
							out.AuthorConfirm = true
						}
						break
					}
				}
			} else if len(aj.Versions) > 0 && aj.Versions[0].Update != nil && aj.Versions[0].Update.Confirm {
				out.AuthorConfirm = true
			}
			return out, true
		}
	}
	return AppCatalogEntry{}, false
}

// AppPackage is a downloaded and checked package of an app, together with the
// signed index and bundle so the root helper verifies them again (#807).
type AppPackage struct {
	ID      string
	Version string
	Source  string
	// Manifest is the text of the package's app.yaml, whose bytes were
	// checked against the SHA-256 of the signed index.
	Manifest    string
	IndexJSON   []byte
	IndexBundle []byte
	PackageTGZ  []byte
}

// AppPackage picks a version of an app (version, or the latest compatible one
// when empty), downloads its package, checks its size and SHA-256 against the
// signed index and returns its app.yaml together with the signed index, bundle
// and package bytes for root-helper re-verification (#807).
func (s *Service) AppPackage(ctx context.Context, id, version string) (AppPackage, error) {
	art, source, version, indexJSON, bundle, err := s.pickApp(ctx, id, version)
	if err != nil {
		return AppPackage{}, err
	}
	data, err := s.o.Fetch(ctx, art.URL)
	if err != nil {
		return AppPackage{}, &Error{CodeStr: ErrCodeDownload, Msg: fmt.Sprintf("downloading the package of %s %s: %v", id, version, err)}
	}
	if art.Size > 0 && int64(len(data)) != art.Size {
		return AppPackage{}, &Error{CodeStr: ErrCodeDownload, Msg: fmt.Sprintf("the package of %s %s is %d bytes; the signed index says %d", id, version, len(data), art.Size)}
	}
	sum := sha256.Sum256(data)
	if !strings.EqualFold(hex.EncodeToString(sum[:]), art.SHA256) {
		return AppPackage{}, &Error{CodeStr: ErrCodeDownload, Msg: fmt.Sprintf("the package of %s %s does not match the SHA-256 of the signed index", id, version)}
	}
	text, err := manifestOf(data, id)
	if err != nil {
		return AppPackage{}, &Error{CodeStr: ErrCodeDownload, Msg: fmt.Sprintf("the package of %s %s: %v", id, version, err)}
	}
	return AppPackage{
		ID:          id,
		Version:     version,
		Source:      source,
		Manifest:    text,
		IndexJSON:   indexJSON,
		IndexBundle: bundle,
		PackageTGZ:  append([]byte(nil), data...),
	}, nil
}

// pickApp finds the artifact of an app version in the apps sources that are
// readable and not expired.
func (s *Service) pickApp(ctx context.Context, id, version string) (AppArtifact, string, string, []byte, []byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.o.Now()
	hub := s.o.HubChannel(ctx)
	env := s.o.Env()
	known := false
	for _, src := range s.o.AppSources {
		st := s.appState(ctx, src, now)
		if !st.have || !now.Before(st.expires) {
			continue
		}
		ch := hub
		if src.Channel != "" {
			ch = update.Channel(src.Channel)
		}
		for _, a := range st.apps.Apps {
			if a.ID != id {
				continue
			}
			known = true
			var best *IndexAppVersion
			var bestV update.Version
			for i := range a.Versions {
				v := a.Versions[i]
				pv, err := update.ParseVersion(v.Version)
				if err != nil || !ch.Offers(pv) {
					continue
				}
				if version != "" {
					if v.Version != version {
						continue
					}
					if ok, why := CheckAppVersion(v, env); !ok || v.Yanked {
						if v.Yanked {
							why = "it was withdrawn (yanked)"
						}
						return AppArtifact{}, "", "", nil, nil, &Error{CodeStr: ErrCodeNoCompatible, Msg: fmt.Sprintf("%s %s cannot be installed: %s", id, version, why)}
					}
					return v.Artifact, src.Name, v.Version, append([]byte(nil), st.raw...), append([]byte(nil), st.bundle...), nil
				}
				if ok, _ := CheckAppVersion(v, env); !ok || v.Yanked {
					continue
				}
				if best == nil || pv.Compare(bestV) > 0 {
					best, bestV = &a.Versions[i], pv
				}
			}
			if version != "" {
				return AppArtifact{}, "", "", nil, nil, &Error{CodeStr: ErrCodeVersionNotOffer, Msg: fmt.Sprintf("%s %s is not offered on this hub's channel", id, version)}
			}
			if best != nil {
				return best.Artifact, src.Name, best.Version, append([]byte(nil), st.raw...), append([]byte(nil), st.bundle...), nil
			}
		}
	}
	if known {
		return AppArtifact{}, "", "", nil, nil, &Error{CodeStr: ErrCodeNoCompatible, Msg: fmt.Sprintf("no version of %s can be installed on this hub", id)}
	}
	return AppArtifact{}, "", "", nil, nil, &Error{CodeStr: ErrCodeAppNotFound, Msg: fmt.Sprintf("no source offers an app called %s", id)}
}

// manifestOf reads <id>/app.yaml out of a package (a gzip-compressed tar). It
// reads that one entry and nothing else, and refuses a package without it.
func manifestOf(pkg []byte, id string) (string, error) {
	gz, err := gzip.NewReader(bytes.NewReader(pkg))
	if err != nil {
		return "", fmt.Errorf("it is not gzip: %w", err)
	}
	defer func() { _ = gz.Close() }()
	tr := tar.NewReader(gz)
	want := id + "/app.yaml"
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return "", fmt.Errorf("it holds no %s", want)
		}
		if err != nil {
			return "", fmt.Errorf("reading it: %w", err)
		}
		if h.Name != want || h.Typeflag != tar.TypeReg {
			continue
		}
		if h.Size > maxManifest {
			return "", fmt.Errorf("%s is larger than %d KiB", want, maxManifest>>10)
		}
		b, err := io.ReadAll(io.LimitReader(tr, maxManifest+1))
		if err != nil {
			return "", fmt.Errorf("reading %s: %w", want, err)
		}
		if len(b) > maxManifest {
			return "", fmt.Errorf("%s is larger than %d KiB", want, maxManifest>>10)
		}
		return string(b), nil
	}
}

// AppScreenshot looks up screenshot idx for app id from valid signed app indices (#906).
func (s *Service) AppScreenshot(ctx context.Context, id string, idx int) (AppScreenshot, bool) {
	if idx < 0 || idx >= MaxAppScreenshots {
		return AppScreenshot{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.o.Now()
	for _, src := range s.o.AppSources {
		st := s.appState(ctx, src, now)
		if !st.have || !now.Before(st.expires) {
			continue
		}
		for _, a := range st.apps.Apps {
			if a.ID != id || a.Sheet == nil {
				continue
			}
			if idx < len(a.Sheet.Screenshots) {
				ss := a.Sheet.Screenshots[idx]
				if ss.URL != "" && ss.SHA256 != "" {
					return ss, true
				}
			}
		}
	}
	return AppScreenshot{}, false
}
