// github.go brings the Docker files of a public GitHub repository to
// Analyze (automated apps, docs/apps.md, #811). It speaks only to GitHub's
// API and to raw.githubusercontent.com, never with a credential, so a private
// repository looks like a missing one. It reads files and runs none.

package apps

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Codes of an AnalyzeError, stable for the dashboard (apps.error.<code>).
const (
	ErrGitHubURL       = "github_url_invalid"
	ErrGitHubNotFound  = "github_not_found"
	ErrGitHubRate      = "github_rate_limited"
	ErrGitHubDown      = "github_unavailable"
	ErrGitHubNoDocker  = "github_no_docker_files"
	ErrGitHubTooLarge  = "github_too_large"
	ErrGitHubCompose   = "github_compose_invalid"
	ErrGitHubBadRender = "automated_render_invalid"
)

// Limits of one reading.
const (
	maxRepoFile  = 256 << 10
	maxRepoFiles = 8
	maxDockerfs  = 5
	githubAPI    = "https://api.github.com"
	githubRaw    = "https://raw.githubusercontent.com"
	githubWait   = 20 * time.Second
)

// AnalyzeError is a refusal to read a repository, with a stable code.
type AnalyzeError struct {
	Code string
	Msg  string
}

func (e *AnalyzeError) Error() string { return e.Msg }

func aerr(code, format string, a ...any) *AnalyzeError {
	return &AnalyzeError{Code: code, Msg: fmt.Sprintf(format, a...)}
}

// GitHub reads public repositories. The zero value talks to GitHub.
type GitHub struct {
	Client  *http.Client
	APIBase string
	RawBase string
	// Images resolves the image of each service to a digest (#1183). Nil
	// reads the real registries.
	Images ImageResolver
}

var nameRE = regexp.MustCompile(`^[A-Za-z0-9_.\-]{1,100}$`)

// RepoRef is what an address of a repository names.
type RepoRef struct {
	Owner, Repo, Ref, Path string
}

// ParseGitHubURL accepts https://github.com/<owner>/<repo>, optionally
// followed by /tree/<branch or tag>/<folder>. Any other host, a user name or
// a port in the address, or a path that climbs out is refused.
func ParseGitHubURL(raw string) (RepoRef, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 500 {
		return RepoRef{}, aerr(ErrGitHubURL, "give the address of a repository, such as https://github.com/owner/project")
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return RepoRef{}, aerr(ErrGitHubURL, "give an https address of a GitHub repository, such as https://github.com/owner/project")
	}
	if h := strings.ToLower(u.Hostname()); h != "github.com" && h != "www.github.com" {
		return RepoRef{}, aerr(ErrGitHubURL, "only repositories on github.com are supported")
	}
	var segs []string
	for _, s := range strings.Split(strings.Trim(u.Path, "/"), "/") {
		if s == "" {
			continue
		}
		if s == ".." || s == "." {
			return RepoRef{}, aerr(ErrGitHubURL, "the address has a path that is not allowed")
		}
		segs = append(segs, s)
	}
	if len(segs) < 2 {
		return RepoRef{}, aerr(ErrGitHubURL, "the address must name an owner and a repository: https://github.com/owner/project")
	}
	r := RepoRef{Owner: segs[0], Repo: strings.TrimSuffix(segs[1], ".git")}
	if !nameRE.MatchString(r.Owner) || !nameRE.MatchString(r.Repo) || r.Repo == "." || r.Repo == ".." {
		return RepoRef{}, aerr(ErrGitHubURL, "the owner or the repository has a name GitHub does not use")
	}
	if len(segs) > 2 {
		if (segs[2] != "tree" && segs[2] != "blob") || len(segs) < 4 {
			return RepoRef{}, aerr(ErrGitHubURL, "give the address of the repository, or of a branch or folder of it (…/tree/<branch>/<folder>)")
		}
		r.Ref = segs[3]
		r.Path = strings.Join(segs[4:], "/")
		if segs[2] == "blob" {
			r.Path = path.Dir(r.Path)
			if r.Path == "." {
				r.Path = ""
			}
		}
	}
	return r, nil
}

func (g *GitHub) client() *http.Client {
	if g.Client != nil {
		return g.Client
	}
	return &http.Client{
		Timeout: githubWait,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > 3 || req.URL.Host != via[0].URL.Host {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
}

func (g *GitHub) api() string {
	if g.APIBase != "" {
		return strings.TrimRight(g.APIBase, "/")
	}
	return githubAPI
}

func (g *GitHub) raw() string {
	if g.RawBase != "" {
		return strings.TrimRight(g.RawBase, "/")
	}
	return githubRaw
}

// get reads one address, at most limit bytes (more is an error).
func (g *GitHub) get(ctx context.Context, u string, limit int64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, githubWait)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, aerr(ErrGitHubDown, "GitHub could not be asked")
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Regulus")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	resp, err := g.client().Do(req)
	if err != nil {
		return nil, aerr(ErrGitHubDown, "GitHub did not answer")
	}
	defer func() { _ = resp.Body.Close() }()
	switch {
	case resp.StatusCode == http.StatusOK:
	case resp.StatusCode == http.StatusNotFound:
		return nil, aerr(ErrGitHubNotFound, "the repository, branch or file was not found; only public repositories are supported")
	case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusForbidden && resp.Header.Get("X-RateLimit-Remaining") == "0":
		return nil, aerr(ErrGitHubRate, "GitHub's limit of requests without an account was reached: try again later")
	default:
		return nil, aerr(ErrGitHubDown, "GitHub answered %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, aerr(ErrGitHubDown, "GitHub's answer was cut off")
	}
	if int64(len(body)) > limit {
		return nil, aerr(ErrGitHubTooLarge, "a file of the repository is larger than %d KiB", limit>>10)
	}
	return body, nil
}

type treeEntry struct {
	Path string `json:"path"`
	Type string `json:"type"`
	Size int64  `json:"size"`
}

var (
	composeNames = []string{"compose.yaml", "compose.yml", "docker-compose.yaml", "docker-compose.yml"}
	envNames     = []string{".env.example", ".env.sample", ".env.template", "env.example", "example.env", "sample.env"}
)

func inDir(p, dir string) bool { return dir == "" || p == dir || strings.HasPrefix(p, dir+"/") }

func depth(p string) int { return strings.Count(p, "/") }

func isDockerfile(base string) bool {
	return base == "Dockerfile" || strings.HasPrefix(base, "Dockerfile.") || strings.HasSuffix(base, ".Dockerfile")
}

func (g *GitHub) rawURL(r RepoRef, p string) string {
	segs := append(strings.Split(r.Ref, "/"), strings.Split(p, "/")...)
	for i, s := range segs {
		segs[i] = url.PathEscape(s)
	}
	return g.raw() + "/" + url.PathEscape(r.Owner) + "/" + url.PathEscape(r.Repo) + "/" + strings.Join(segs, "/")
}

// Analyze reads the repository at rawURL and returns what Analyze finds in its
// Docker files.
func (g *GitHub) Analyze(ctx context.Context, rawURL string) (*Analysis, error) {
	r, err := ParseGitHubURL(rawURL)
	if err != nil {
		return nil, err
	}
	api := g.api() + "/repos/" + url.PathEscape(r.Owner) + "/" + url.PathEscape(r.Repo)
	if r.Ref == "" {
		body, err := g.get(ctx, api, 1<<20)
		if err != nil {
			return nil, err
		}
		var repo struct {
			DefaultBranch string `json:"default_branch"`
			Private       bool   `json:"private"`
		}
		if json.Unmarshal(body, &repo) != nil || repo.DefaultBranch == "" || repo.Private {
			return nil, aerr(ErrGitHubNotFound, "the repository was not found; only public repositories are supported")
		}
		r.Ref = repo.DefaultBranch
	}
	body, err := g.get(ctx, api+"/git/trees/"+url.PathEscape(r.Ref)+"?recursive=1", 16<<20)
	if err != nil {
		return nil, err
	}
	var tree struct {
		Tree []treeEntry `json:"tree"`
	}
	if json.Unmarshal(body, &tree) != nil {
		return nil, aerr(ErrGitHubDown, "GitHub's answer could not be read")
	}
	files := map[string]treeEntry{}
	for _, e := range tree.Tree {
		if e.Type == "blob" && inDir(e.Path, r.Path) {
			files[e.Path] = e
		}
	}

	// The Compose file: the shallowest, in the order of composeNames.
	var composes []string
	for p := range files {
		for _, n := range composeNames {
			if path.Base(p) == n {
				composes = append(composes, p)
			}
		}
	}
	sort.Slice(composes, func(i, j int) bool {
		if depth(composes[i]) != depth(composes[j]) {
			return depth(composes[i]) < depth(composes[j])
		}
		return composes[i] < composes[j]
	})
	in := Input{Source: AnalysisSource{URL: "https://github.com/" + r.Owner + "/" + r.Repo, Owner: r.Owner, Repo: r.Repo, Ref: r.Ref, Path: r.Path, Files: []string{}}, Dockerfiles: map[string]string{}}
	fetch := func(p string) (string, error) {
		if len(in.Source.Files) >= maxRepoFiles {
			return "", aerr(ErrGitHubTooLarge, "the repository needs more than %d files", maxRepoFiles)
		}
		if e := files[p]; e.Size > maxRepoFile {
			return "", aerr(ErrGitHubTooLarge, "%s is larger than %d KiB", p, maxRepoFile>>10)
		}
		b, err := g.get(ctx, g.rawURL(r, p), maxRepoFile)
		if err != nil {
			var ae *AnalyzeError
			if errors.As(err, &ae) && ae.Code == ErrGitHubNotFound {
				return "", aerr(ErrGitHubDown, "%s could not be read", p)
			}
			return "", err
		}
		in.Source.Files = append(in.Source.Files, p)
		return string(b), nil
	}
	if len(composes) > 0 {
		in.Source.ComposePath = composes[0]
		in.ComposeDir = path.Dir(composes[0])
		if in.Compose, err = fetch(composes[0]); err != nil {
			return nil, err
		}
		// The Dockerfiles the file builds.
		for _, p := range buildDockerfiles(in.Compose, in.ComposeDir, files) {
			if len(in.Dockerfiles) >= maxDockerfs {
				break
			}
			if in.Dockerfiles[p], err = fetch(p); err != nil {
				return nil, err
			}
		}
	} else {
		var dfs []string
		for p := range files {
			if isDockerfile(path.Base(p)) {
				dfs = append(dfs, p)
			}
		}
		if len(dfs) == 0 {
			return nil, aerr(ErrGitHubNoDocker, "the repository has no Compose file and no Dockerfile (looked in %s)", where(r))
		}
		sort.Slice(dfs, func(i, j int) bool {
			if depth(dfs[i]) != depth(dfs[j]) {
				return depth(dfs[i]) < depth(dfs[j])
			}
			return dfs[i] < dfs[j]
		})
		in.ComposeDir = path.Dir(dfs[0])
		if in.Dockerfiles[dfs[0]], err = fetch(dfs[0]); err != nil {
			return nil, err
		}
	}
	// An env example next to the Compose file, else the shallowest.
	var envPath string
	for p := range files {
		sc := envScore(p, in.ComposeDir)
		if sc == 1<<20 {
			continue
		}
		if envPath == "" || sc < envScore(envPath, in.ComposeDir) || sc == envScore(envPath, in.ComposeDir) && p < envPath {
			envPath = p
		}
	}
	if envPath != "" {
		if in.Env, err = fetch(envPath); err != nil {
			return nil, err
		}
		in.Source.EnvPath = envPath
	}
	a, err := Analyze(in)
	if err != nil {
		return nil, aerr(ErrGitHubCompose, "%s", err.Error())
	}
	var images ImageResolver = &Registry{}
	if g.Images != nil {
		images = g.Images
	}
	ResolveAnalysis(ctx, a, images)
	if len(composes) > 1 {
		other := strings.Join(composes[1:], ", ")
		a.Notes = append(a.Notes, Note{Level: LevelInfo, Code: NoteOtherCompose, Message: "other Compose files were not read: " + other, Args: map[string]string{"files": other, "used": composes[0]}})
	}
	return a, nil
}

func envScore(p, composeDir string) int {
	for i, n := range envNames {
		if path.Base(p) == n {
			if path.Dir(p) == composeDir {
				return i
			}
			return depth(p)*10 + i
		}
	}
	return 1 << 20
}

func where(r RepoRef) string {
	if r.Path != "" {
		return r.Path
	}
	return "the whole repository"
}

// buildDockerfiles lists the Dockerfiles a Compose file builds that exist in
// the repository, in the order of the services.
func buildDockerfiles(compose, dir string, files map[string]treeEntry) []string {
	var doc struct {
		Services yaml.Node `yaml:"services"`
	}
	if yaml.Unmarshal([]byte(compose), &doc) != nil || doc.Services.Kind != yaml.MappingNode {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for i := 0; i+1 < len(doc.Services.Content); i += 2 {
		svc := doc.Services.Content[i+1]
		_, b := mapGet(svc, "build")
		if b == nil {
			continue
		}
		ctx, df := buildPaths(b)
		if ctx == "" {
			ctx = "."
		}
		if df == "" {
			df = "Dockerfile"
		}
		if strings.Contains(ctx, "$") || strings.Contains(df, "$") || strings.Contains(ctx, "://") {
			continue
		}
		p := path.Clean(path.Join(dir, ctx, df))
		if _, ok := files[p]; ok && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}
