// registry.go resolves the image of an automated app to a digest (#1183, the
// decision of #815): the hub asks the image's registry, anonymously, for the
// manifest of the tag and takes the sha256 of the bytes it got back. It reads
// a registry and runs nothing, and it never writes a digest it did not read:
// when the registry cannot be reached or answers what is not a manifest, the
// answer is "not resolved" with the reason (ECO-3, SEC-8, UX-2, ENG-6).

package apps

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"syscall"
	"time"
)

// Statuses of an ImageResolution, stable for the dashboard.
const (
	ImageResolved    = "resolved"     // a tag was read from its registry: Digest is the digest of what it pointed to
	ImageChecked     = "checked"      // a digest was given and the registry has exactly those bytes
	ImageNotResolved = "not_resolved" // the registry could not be read: Reason says why, Digest is empty
	ImageNone        = "no_image"     // the project publishes no image: it only builds
)

// Reasons of a resolution that is not one (apps.automated.image.reason.<code>).
const (
	ReasonNoImage    = "no_image"
	ReasonBadRef     = "bad_reference"
	ReasonBlocked    = "address_not_allowed"
	ReasonUnreach    = "unreachable"
	ReasonNotFound   = "not_found"
	ReasonAuth       = "auth_required"
	ReasonTooLarge   = "too_large"
	ReasonUnreadable = "unreadable"
	ReasonMismatch   = "digest_mismatch"
	ReasonTooMany    = "too_many_images"
)

// Limits of the reader (ENG-6).
const (
	registryWait     = 10 * time.Second // one request
	registryTotal    = 45 * time.Second // all the images of one analysis
	maxManifestBytes = 4 << 20          // the registries cap a manifest at 4 MiB
	maxTokenBytes    = 64 << 10
	maxImageRefLen   = 300
	maxImagesPerRead = 20
	maxRegistryHops  = 3
)

// ImageResolution is what the hub read about one image.
type ImageResolution struct {
	Status string `json:"status"`
	// Image is the reference as the Compose file or the person gave it.
	Image      string `json:"image,omitempty"`
	Registry   string `json:"registry,omitempty"`
	Repository string `json:"repository,omitempty"`
	Tag        string `json:"tag,omitempty"`
	// Digest is sha256:<64 hex>, computed from the manifest bytes read; empty
	// unless Status is resolved or checked.
	Digest string `json:"digest,omitempty"`
	// Pinned is what gets installed: registry/repository@digest.
	Pinned string `json:"pinned,omitempty"`
	// ReadAt is when the registry was read (RFC 3339, UTC).
	ReadAt string `json:"read_at,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// ImageResolver reads one image reference. *Registry implements it.
type ImageResolver interface {
	ResolveImage(ctx context.Context, image string) ImageResolution
}

// Registry reads OCI and Docker registries (Docker Hub, ghcr.io, quay.io and any
// other that speaks the registry API over https) without any credential. The
// zero value talks to the real registries and refuses addresses on the hub's own
// network.
type Registry struct {
	// Client is used as it is when set (tests); otherwise a client that
	// refuses loopback, private and link-local addresses and caps redirects.
	Client *http.Client
	// Now gives the time of the reading; nil is time.Now.
	Now func() time.Time
}

type imageRef struct {
	registry   string // host[:port] as given, "docker.io" when absent
	host       string // where to connect
	repository string
	tag        string
	digest     string
}

var (
	registryHostRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]{0,251}[a-z0-9])?(:[0-9]{1,5})?$`)
	repoPartRE     = regexp.MustCompile(`^[a-z0-9]+(?:(?:[._]|__|-+)[a-z0-9]+)*$`)
	tagRE          = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$`)
	digestFullRE   = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
)

// parseImage splits a reference the way Docker does.
func parseImage(s string) (imageRef, string) {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > maxImageRefLen || strings.ContainsAny(s, " \t\r\n${}") {
		return imageRef{}, ReasonBadRef
	}
	var r imageRef
	if i := strings.IndexByte(s, '@'); i >= 0 {
		r.digest, s = s[i+1:], s[:i]
		if !digestFullRE.MatchString(r.digest) {
			return imageRef{}, ReasonBadRef
		}
	}
	first, rest, found := strings.Cut(s, "/")
	if found && (strings.ContainsAny(first, ".:") || first == "localhost") {
		r.registry, s = strings.ToLower(first), rest
	} else {
		r.registry = "docker.io"
	}
	if !registryHostRE.MatchString(r.registry) {
		return imageRef{}, ReasonBadRef
	}
	if i := strings.LastIndexByte(s, ':'); i >= 0 && !strings.Contains(s[i:], "/") {
		r.tag, s = s[i+1:], s[:i]
		if !tagRE.MatchString(r.tag) {
			return imageRef{}, ReasonBadRef
		}
	}
	if s == "" {
		return imageRef{}, ReasonBadRef
	}
	for _, p := range strings.Split(s, "/") {
		if !repoPartRE.MatchString(p) {
			return imageRef{}, ReasonBadRef
		}
	}
	r.repository = s
	r.host = r.registry
	if r.registry == "docker.io" || r.registry == "index.docker.io" {
		r.registry, r.host = "docker.io", "registry-1.docker.io"
		if !strings.Contains(r.repository, "/") {
			r.repository = "library/" + r.repository
		}
	}
	if r.tag == "" && r.digest == "" {
		r.tag = "latest"
	}
	return r, ""
}

// name is registry/repository, the way the image is written in the file.
func (r imageRef) name() string {
	if r.registry == "docker.io" {
		return strings.TrimPrefix(r.repository, "library/")
	}
	return r.registry + "/" + r.repository
}

func (g *Registry) now() time.Time {
	if g.Now != nil {
		return g.Now().UTC()
	}
	return time.Now().UTC()
}

// publicDialer refuses to connect to an address that is not public: the hub
// must not be a way to reach its own network through a registry address.
func publicDialer() *net.Dialer {
	return &net.Dialer{
		Timeout: registryWait,
		Control: func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return errBlockedAddress
			}
			ip := net.ParseIP(host)
			if ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
				return errBlockedAddress
			}
			return nil
		},
	}
}

var errBlockedAddress = errors.New("address not allowed")

func (g *Registry) client() *http.Client {
	if g.Client != nil {
		return g.Client
	}
	return &http.Client{
		Timeout:   registryWait,
		Transport: &http.Transport{DialContext: publicDialer().DialContext, TLSHandshakeTimeout: registryWait, ResponseHeaderTimeout: registryWait, MaxIdleConns: 2, DisableKeepAlives: true},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > maxRegistryHops || req.URL.Scheme != "https" {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
}

var manifestAccept = strings.Join([]string{
	"application/vnd.oci.image.index.v1+json",
	"application/vnd.docker.distribution.manifest.list.v2+json",
	"application/vnd.oci.image.manifest.v1+json",
	"application/vnd.docker.distribution.manifest.v2+json",
}, ", ")

var manifestTypes = map[string]bool{
	"application/vnd.oci.image.index.v1+json":                   true,
	"application/vnd.docker.distribution.manifest.list.v2+json": true,
	"application/vnd.oci.image.manifest.v1+json":                true,
	"application/vnd.docker.distribution.manifest.v2+json":      true,
}

// ResolveImage reads the image from its registry. It always answers: a
// reference it cannot read is "not resolved" with the reason, and the digest
// is empty (UX-2).
func (g *Registry) ResolveImage(ctx context.Context, image string) ImageResolution {
	out := ImageResolution{Image: strings.TrimSpace(image)}
	ref, bad := parseImage(image)
	if bad != "" {
		out.Status, out.Reason = ImageNotResolved, bad
		return out
	}
	out.Registry, out.Repository, out.Tag = ref.registry, ref.repository, ref.tag
	out.ReadAt = g.now().Format(time.RFC3339)
	reference := ref.tag
	if ref.digest != "" {
		reference = ref.digest
	}
	body, reason := g.manifest(ctx, ref, reference)
	if reason != "" {
		out.Status, out.Reason = ImageNotResolved, reason
		return out
	}
	sum := sha256.Sum256(body)
	digest := "sha256:" + hex.EncodeToString(sum[:])
	if ref.digest != "" && digest != ref.digest {
		out.Status, out.Reason = ImageNotResolved, ReasonMismatch
		return out
	}
	out.Digest = digest
	out.Pinned = ref.name() + "@" + digest
	out.Status = ImageResolved
	if ref.digest != "" {
		out.Status = ImageChecked
		out.Tag = ""
	}
	return out
}

// manifest reads the manifest of reference, following the token challenge of
// the registry once, and returns its bytes (at most maxManifestBytes).
func (g *Registry) manifest(ctx context.Context, ref imageRef, reference string) ([]byte, string) {
	u := "https://" + ref.host + "/v2/" + ref.repository + "/manifests/" + url.PathEscape(reference)
	token := ""
	for attempt := 0; attempt < 2; attempt++ {
		body, resp, reason := g.fetch(ctx, u, token, manifestAccept, maxManifestBytes)
		if reason != "" {
			return nil, reason
		}
		switch resp.StatusCode {
		case http.StatusOK:
			ct := strings.TrimSpace(strings.SplitN(resp.Header.Get("Content-Type"), ";", 2)[0])
			if !manifestTypes[ct] || len(body) == 0 {
				return nil, ReasonUnreadable
			}
			if h := resp.Header.Get("Docker-Content-Digest"); h != "" {
				sum := sha256.Sum256(body)
				if h != "sha256:"+hex.EncodeToString(sum[:]) {
					return nil, ReasonMismatch
				}
			}
			return body, ""
		case http.StatusNotFound:
			return nil, ReasonNotFound
		case http.StatusUnauthorized, http.StatusForbidden:
			if attempt == 0 && resp.StatusCode == http.StatusUnauthorized {
				if tok, ok := g.token(ctx, resp.Header.Get("Www-Authenticate"), ref); ok {
					token = tok
					continue
				}
			}
			return nil, ReasonAuth
		default:
			return nil, ReasonUnreach
		}
	}
	return nil, ReasonAuth
}

// fetch makes one GET with a timeout, and reads at most limit bytes (more is
// ReasonTooLarge). The response is returned with its body already read.
func (g *Registry) fetch(ctx context.Context, u, token, accept string, limit int64) ([]byte, *http.Response, string) {
	ctx, cancel := context.WithTimeout(ctx, registryWait)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, nil, ReasonBadRef
	}
	req.Header.Set("User-Agent", "Regulus")
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := g.client().Do(req)
	if err != nil {
		if errors.Is(err, errBlockedAddress) {
			return nil, nil, ReasonBlocked
		}
		return nil, nil, ReasonUnreach
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, nil, ReasonUnreach
	}
	if int64(len(body)) > limit {
		return nil, nil, ReasonTooLarge
	}
	return body, resp, ""
}

var challengeParamRE = regexp.MustCompile(`([a-zA-Z]+)="([^"]*)"`)

// token asks the realm of a Bearer challenge for an anonymous pull token.
func (g *Registry) token(ctx context.Context, challenge string, ref imageRef) (string, bool) {
	scheme, params, _ := strings.Cut(strings.TrimSpace(challenge), " ")
	if !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	kv := map[string]string{}
	for _, m := range challengeParamRE.FindAllStringSubmatch(params, -1) {
		kv[strings.ToLower(m[1])] = m[2]
	}
	realm, err := url.Parse(kv["realm"])
	if err != nil || realm.Scheme != "https" || realm.Host == "" || realm.User != nil {
		return "", false
	}
	q := realm.Query()
	if kv["service"] != "" {
		q.Set("service", kv["service"])
	}
	scope := kv["scope"]
	if scope == "" {
		scope = "repository:" + ref.repository + ":pull"
	}
	q.Set("scope", scope)
	realm.RawQuery = q.Encode()
	body, resp, reason := g.fetch(ctx, realm.String(), "", "application/json", maxTokenBytes)
	if reason != "" || resp.StatusCode != http.StatusOK {
		return "", false
	}
	var t struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
	}
	if json.Unmarshal(body, &t) != nil {
		return "", false
	}
	if t.Token == "" {
		t.Token = t.AccessToken
	}
	if t.Token == "" || strings.ContainsAny(t.Token, " \r\n") {
		return "", false
	}
	return t.Token, true
}

// ResolveAnalysis reads the image of every component of a repository's
// analysis, puts what it read on the component (ImageInfo) and, when an image
// was resolved or checked, makes the image field hold name@digest, which is
// what gets installed. A service with no image gets the status "no image": the
// project publishes none and Regulus does not build (decision of #815).
func ResolveAnalysis(ctx context.Context, a *Analysis, r ImageResolver) {
	ctx, cancel := context.WithTimeout(ctx, registryTotal)
	defer cancel()
	read := 0
	for i := range a.Components {
		c := &a.Components[i]
		if c.Image == "" {
			c.ImageInfo = &ImageResolution{Status: ImageNone, Reason: ReasonNoImage}
			continue
		}
		var res ImageResolution
		if read >= maxImagesPerRead || ctx.Err() != nil {
			res = ImageResolution{Status: ImageNotResolved, Image: c.Image, Reason: ReasonTooMany}
		} else {
			read++
			res = r.ResolveImage(ctx, c.Image)
		}
		c.ImageInfo = &res
		if res.Pinned == "" || res.Digest == "" {
			continue
		}
		for j := range a.Fields {
			f := &a.Fields[j]
			if f.Kind == FieldImage && f.Service == c.Service {
				f.Value = res.Pinned
			}
		}
	}
}
