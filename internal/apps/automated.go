// automated.go reads the Docker files of a repository and turns them into what
// the dashboard's builder shows: the components, and one field for every
// variable (docs/apps.md, "Automated apps", #810). Nothing is run and nothing is
// fetched here: github.go brings the files, registry.go resolves the images,
// this file only reads them.
//
// The result is a template, a Compose file in which every value the person may
// change is the placeholder {{ field.<id> }}, and a list of fields. Render puts
// the person's values into the template. The file that comes out is then an
// ordinary custom app: the same validator checks it and the same helper
// installs it.

package apps

import (
	"bytes"
	"errors"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// LevelInfo is a Note that only tells what the reading changed.
const LevelInfo Level = "info"

// Kinds of a Field.
const (
	FieldImage  = "image"  // the image of a service
	FieldPort   = "port"   // the host side of a published port
	FieldVolume = "volume" // the source of a mount (a named volume or a directory of the app)
	FieldEnv    = "env"    // an environment variable of a service
	FieldVar    = "var"    // a ${VAR} of the file used anywhere else
)

// Codes of a Note, stable for the dashboard (apps.automated.note.<code>).
const (
	NoteBuildRemoved     = "build_removed"
	NoteBuildOnly        = "build_only"
	NoteContainerName    = "container_name_removed"
	NoteDeployRemoved    = "deploy_removed"
	NoteNetworksRemoved  = "networks_removed"
	NoteLinksRemoved     = "links_removed"
	NoteHostPathRewrote  = "host_path_rewritten"
	NoteSocketRemoved    = "socket_removed"
	NoteEnvFileMerged    = "env_file_merged"
	NoteEnvFileMissing   = "env_file_missing"
	NoteAnonymousVolume  = "anonymous_volume"
	NoteOtherCompose     = "other_compose_files"
	NoteDockerfileOnly   = "dockerfile_only"
	NoteXKeysRemoved     = "x_keys_removed"
	NoteTopNetworksGone  = "top_networks_removed"
	maxAnalysisNodes     = 20000
	maxAnalysisFields    = 300
	placeholderFormat    = "{{ field.%s }}"
	synthesizedServiceID = "app"
)

// Source says where the files came from.
type AnalysisSource struct {
	URL         string   `json:"url"`
	Owner       string   `json:"owner"`
	Repo        string   `json:"repo"`
	Ref         string   `json:"ref"`
	Path        string   `json:"path,omitempty"`
	ComposePath string   `json:"compose_path,omitempty"`
	EnvPath     string   `json:"env_path,omitempty"`
	Files       []string `json:"files"`
}

// Component is one service of the file.
type Component struct {
	Service    string   `json:"service"`
	Image      string   `json:"image,omitempty"`
	Build      string   `json:"build,omitempty"`
	Dockerfile string   `json:"dockerfile,omitempty"`
	Ports      []string `json:"ports"`
	Volumes    []string `json:"volumes"`
	Networks   []string `json:"networks"`
	DependsOn  []string `json:"depends_on"`
	// ImageInfo is what the registry said about Image (#1183). Nil when the
	// analysis was not asked to read registries (Analyze alone reads nothing).
	ImageInfo *ImageResolution `json:"image_resolution,omitempty"`
}

// Field is one thing the person can set.
type Field struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Service string `json:"service,omitempty"`
	// Key is the variable's name, or what the field is about (the container
	// path of a volume, container/protocol of a port, "image").
	Key   string `json:"key"`
	Value string `json:"value"`
	// Required is a variable the file insists on (${NAME:?message}) or an image
	// that has to be given because the repository only builds one.
	Required bool `json:"required,omitempty"`
	// PrivateHint is true when the name or the value looks private; the person
	// decides (docs/apps.md, "Offering an app to the Store").
	PrivateHint bool `json:"private_hint,omitempty"`
}

// Note is something the reading changed or could not do, with a stable code.
type Note struct {
	Level   Level             `json:"level"`
	Code    string            `json:"code"`
	Service string            `json:"service,omitempty"`
	Message string            `json:"message"`
	Args    map[string]string `json:"args,omitempty"`
}

// DockerfileInfo is what was read from one Dockerfile.
type DockerfileInfo struct {
	Path    string   `json:"path"`
	Expose  []string `json:"expose"`
	Env     []string `json:"env"`
	Volumes []string `json:"volumes"`
}

// Analysis is what the builder gets.
type Analysis struct {
	Source      AnalysisSource   `json:"source"`
	Components  []Component      `json:"components"`
	Fields      []Field          `json:"fields"`
	Notes       []Note           `json:"notes"`
	Dockerfiles []DockerfileInfo `json:"dockerfiles"`
	Template    string           `json:"template"`
}

// Input is the files of a repository, read.
type Input struct {
	Source  AnalysisSource
	Compose string // empty when the repository has only a Dockerfile
	Env     string // a .env.example, or empty
	// Dockerfiles by their path in the repository.
	Dockerfiles map[string]string
	// ComposeDir is the directory of the Compose file (or of the Dockerfile),
	// where the build contexts are relative to.
	ComposeDir string
}

var (
	interpRE      = regexp.MustCompile(`\$\$|\$\{([A-Za-z_][A-Za-z0-9_]*)(?:(:?[-+?])([^}]*))?\}|\$([A-Za-z_][A-Za-z0-9_]*)`)
	placeholderRE = regexp.MustCompile(`\{\{ field\.([A-Za-z0-9_.\-]+) \}\}`)
	secretNameRE  = regexp.MustCompile(`(?i)(PASSWORD|PASSWD|SECRET|TOKEN|API_?KEY|PRIVATE_?KEY|CREDENTIAL|SALT|AUTH|COOKIE|SESSION_?KEY|DSN)`)
	emailRE       = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)
	ipRE          = regexp.MustCompile(`\b\d{1,3}\.\d{1,3}\.\d{1,3}\.\d{1,3}\b`)
	urlCredRE     = regexp.MustCompile(`://[^/\s:@]+:[^/\s@]+@`)
	idCleanRE     = regexp.MustCompile(`[^A-Za-z0-9_.\-]`)
)

// LooksPrivate says whether a variable's name or value looks private: a
// secret, an address of a person's machine, an e-mail address, an address with
// a password in it, a path of the host.
func LooksPrivate(key, value string) bool {
	if secretNameRE.MatchString(key) && value != "" {
		return true
	}
	return emailRE.MatchString(value) || ipRE.MatchString(value) || urlCredRE.MatchString(value)
}

// builder holds what one reading collects.
type builder struct {
	in    Input
	out   *Analysis
	env   map[string]string
	ids   map[string]bool
	vars  map[string]bool
	nodes int
}

func (b *builder) note(level Level, code, service, msg string, kv ...string) {
	n := Note{Level: level, Code: code, Service: service, Message: msg}
	if len(kv) > 0 {
		n.Args = map[string]string{}
		for i := 0; i+1 < len(kv); i += 2 {
			n.Args[kv[i]] = kv[i+1]
		}
	}
	b.out.Notes = append(b.out.Notes, n)
}

// Analyze reads the files and builds the template, the components and the
// fields. It returns an error only for a Compose file it cannot read at all.
func Analyze(in Input) (*Analysis, error) {
	b := &builder{in: in, out: &Analysis{Source: in.Source, Components: []Component{}, Fields: []Field{}, Notes: []Note{}, Dockerfiles: []DockerfileInfo{}}, ids: map[string]bool{}, vars: map[string]bool{}}
	b.env = parseDotenv(in.Env)
	if b.out.Source.Files == nil {
		b.out.Source.Files = []string{}
	}
	compose := in.Compose
	if strings.TrimSpace(compose) == "" {
		var dfPath string
		for p := range in.Dockerfiles {
			if dfPath == "" || len(p) < len(dfPath) || (len(p) == len(dfPath) && p < dfPath) {
				dfPath = p
			}
		}
		if dfPath == "" {
			return nil, errors.New("no Compose file and no Dockerfile")
		}
		compose = b.synthesize(dfPath)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(compose), &doc); err != nil {
		return nil, fmt.Errorf("the Compose file is not valid YAML: %s", firstLine(err.Error()))
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 {
		return nil, errors.New("the Compose file is empty")
	}
	root, err := b.expand(doc.Content[0], 0)
	if err != nil {
		return nil, err
	}
	if root.Kind != yaml.MappingNode {
		return nil, errors.New("the Compose file must be a mapping")
	}
	_, services := mapGet(root, "services")
	if services == nil || services.Kind != yaml.MappingNode || len(services.Content) == 0 {
		return nil, errors.New("the Compose file has no services")
	}
	for i := 0; i+1 < len(services.Content); i += 2 {
		if services.Content[i+1].Kind == yaml.MappingNode {
			b.service(services.Content[i].Value, services.Content[i+1])
		}
	}
	// Top level: only what Regulus accepts; volumes are rebuilt by Render.
	var keep []*yaml.Node
	var xs []string
	for i := 0; i+1 < len(root.Content); i += 2 {
		k := root.Content[i].Value
		switch {
		case k == "services":
			keep = append(keep, root.Content[i], root.Content[i+1])
		case k == "networks":
			b.note(LevelWarning, NoteTopNetworksGone, "", "the networks of the file were left out: Regulus makes the networks of apps")
		case strings.HasPrefix(k, "x-"):
			xs = append(xs, k)
		}
	}
	if len(xs) > 0 {
		sort.Strings(xs)
		b.note(LevelInfo, NoteXKeysRemoved, "", "extension keys were left out: "+strings.Join(xs, ", "), "keys", strings.Join(xs, ", "))
	}
	root.Content = keep
	if len(b.out.Fields) > maxAnalysisFields {
		return nil, fmt.Errorf("the file has more than %d settings", maxAnalysisFields)
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(root); err != nil {
		return nil, err
	}
	_ = enc.Close()
	b.out.Template = buf.String()
	for p, text := range in.Dockerfiles {
		b.out.Dockerfiles = append(b.out.Dockerfiles, dockerfileInfo(p, text))
	}
	sort.Slice(b.out.Dockerfiles, func(i, j int) bool { return b.out.Dockerfiles[i].Path < b.out.Dockerfiles[j].Path })
	return b.out, nil
}

// synthesize writes a Compose file for a repository that has only a
// Dockerfile: one service that builds it (the person gives the image), the
// ports of EXPOSE, the ENV and the VOLUMEs.
func (b *builder) synthesize(dfPath string) string {
	info := dockerfileInfo(dfPath, b.in.Dockerfiles[dfPath])
	name := idCleanRE.ReplaceAllString(strings.ToLower(b.in.Source.Repo), "-")
	if name == "" {
		name = synthesizedServiceID
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "services:\n  %s:\n    build: %s\n", name, yamlQuote(b.relDir(dfPath)))
	if len(info.Expose) > 0 {
		sb.WriteString("    ports:\n")
		for _, p := range info.Expose {
			num, proto, _ := strings.Cut(p, "/")
			item := num + ":" + num
			if proto != "" && proto != "tcp" {
				item += "/" + proto
			}
			fmt.Fprintf(&sb, "      - %s\n", yamlQuote(item))
		}
	}
	if len(info.Env) > 0 {
		sb.WriteString("    environment:\n")
		for _, kv := range info.Env {
			k, v, _ := strings.Cut(kv, "=")
			fmt.Fprintf(&sb, "      %s: %s\n", yamlQuote(k), yamlQuote(v))
		}
	}
	if len(info.Volumes) > 0 {
		sb.WriteString("    volumes:\n")
		for _, v := range info.Volumes {
			fmt.Fprintf(&sb, "      - %s\n", yamlQuote(v))
		}
	}
	b.note(LevelWarning, NoteDockerfileOnly, name, "the repository has a Dockerfile and no Compose file: the service was written from it", "service", name)
	return sb.String()
}

func (b *builder) relDir(dfPath string) string {
	d := path.Dir(dfPath)
	if d == "." || d == "" {
		return "."
	}
	return d
}

func yamlQuote(s string) string {
	out, _ := yaml.Marshal(s)
	return strings.TrimRight(string(out), "\n")
}

// ---- the services ----

func (b *builder) service(name string, svc *yaml.Node) {
	comp := Component{Service: name, Ports: []string{}, Volumes: []string{}, Networks: []string{}, DependsOn: []string{}}

	// image
	_, img := mapGet(svc, "image")
	_, build := mapGet(svc, "build")
	image := ""
	if img != nil && img.Kind == yaml.ScalarNode {
		image, _ = b.resolve(img.Value)
	}
	if build != nil {
		ctx, df := buildPaths(build)
		comp.Build, comp.Dockerfile = ctx, df
		if image == "" {
			b.note(LevelWarning, NoteBuildOnly, name, fmt.Sprintf("service %s is built from source and has no image: give the image to run", name), "service", name)
		} else {
			b.note(LevelInfo, NoteBuildRemoved, name, fmt.Sprintf("service %s has a build section: Regulus runs the image %s and never builds", name, image), "service", name, "image", image)
		}
		mapDel(svc, "build")
	}
	comp.Image = image
	f := b.field(FieldImage, name, "image", "image."+cleanID(name), image)
	f.Required = image == ""
	f.PrivateHint = false
	b.add(f)
	ph := placeholderNode(f.ID)
	if i, _ := mapGet(svc, "image"); i >= 0 {
		svc.Content[i+1] = ph
	} else {
		svc.Content = append(svc.Content, scalarNodePlain("image"), ph)
	}

	b.ports(name, svc, &comp)
	b.volumes(name, svc, &comp)
	b.environment(name, svc)

	if _, v := mapGet(svc, "networks"); v != nil {
		switch v.Kind {
		case yaml.SequenceNode:
			for _, n := range v.Content {
				comp.Networks = append(comp.Networks, n.Value)
			}
		case yaml.MappingNode:
			for j := 0; j+1 < len(v.Content); j += 2 {
				comp.Networks = append(comp.Networks, v.Content[j].Value)
			}
		}
		mapDel(svc, "networks")
		b.note(LevelInfo, NoteNetworksRemoved, name, fmt.Sprintf("the networks of service %s were left out: Regulus makes the networks of apps", name), "service", name)
	}
	if _, v := mapGet(svc, "depends_on"); v != nil {
		switch v.Kind {
		case yaml.SequenceNode:
			for _, n := range v.Content {
				comp.DependsOn = append(comp.DependsOn, n.Value)
			}
		case yaml.MappingNode:
			for j := 0; j+1 < len(v.Content); j += 2 {
				comp.DependsOn = append(comp.DependsOn, v.Content[j].Value)
			}
		}
	}
	for _, drop := range []struct{ key, code, why string }{
		{"container_name", NoteContainerName, "Regulus chooses container names"},
		{"deploy", NoteDeployRemoved, "orchestrator settings are not used"},
		{"links", NoteLinksRemoved, "services reach each other by name"},
	} {
		if mapDel(svc, drop.key) {
			b.note(LevelInfo, drop.code, name, fmt.Sprintf("%s of service %s was left out: %s", drop.key, name, drop.why), "service", name)
		}
	}

	// Every other ${VAR} of the service becomes a field of its own.
	for j := 0; j+1 < len(svc.Content); j += 2 {
		switch svc.Content[j].Value {
		case "image", "ports", "volumes", "environment":
			continue
		}
		b.varize(svc.Content[j+1])
	}
	b.out.Components = append(b.out.Components, comp)
}

func buildPaths(build *yaml.Node) (ctx, dockerfile string) {
	switch build.Kind {
	case yaml.ScalarNode:
		return build.Value, ""
	case yaml.MappingNode:
		if _, c := mapGet(build, "context"); c != nil {
			ctx = c.Value
		}
		if _, d := mapGet(build, "dockerfile"); d != nil {
			dockerfile = d.Value
		}
	}
	return ctx, dockerfile
}

// splitPort reads a short port; ok is false for a form it leaves alone.
func splitPort(s string) (bind, host, container, proto string, ok bool) {
	if i := strings.LastIndexByte(s, '/'); i >= 0 {
		proto, s = s[i+1:], s[:i]
	}
	parts := strings.Split(s, ":")
	switch len(parts) {
	case 1:
		return "", "", parts[0], proto, true
	case 2:
		return "", parts[0], parts[1], proto, true
	case 3:
		return parts[0], parts[1], parts[2], proto, true
	}
	return "", "", "", "", false
}

func (b *builder) ports(name string, svc *yaml.Node, comp *Component) {
	_, ports := mapGet(svc, "ports")
	if ports == nil || ports.Kind != yaml.SequenceNode {
		return
	}
	for idx, item := range ports.Content {
		id := fmt.Sprintf("port.%s.%d", cleanID(name), idx)
		switch item.Kind {
		case yaml.ScalarNode:
			text, _ := b.resolve(item.Value)
			bind, host, container, proto, ok := splitPort(text)
			if !ok || container == "" {
				continue
			}
			f := b.field(FieldPort, name, containerKey(container, proto), id, host)
			b.add(f)
			t := placeholder(f.ID) + ":" + container
			if bind != "" {
				t = bind + ":" + t
			}
			if proto != "" {
				t += "/" + proto
			}
			ports.Content[idx] = scalarNode(t)
			comp.Ports = append(comp.Ports, portText(host, container, proto))
		case yaml.MappingNode:
			_, tgt := mapGet(item, "target")
			_, pub := mapGet(item, "published")
			_, pr := mapGet(item, "protocol")
			container, host, proto := "", "", ""
			if tgt != nil {
				container, _ = b.resolve(tgt.Value)
			}
			if pub != nil {
				host, _ = b.resolve(pub.Value)
			}
			if pr != nil {
				proto = pr.Value
			}
			if container == "" {
				continue
			}
			f := b.field(FieldPort, name, containerKey(container, proto), id, host)
			b.add(f)
			if j, _ := mapGet(item, "published"); j >= 0 {
				item.Content[j+1] = placeholderNode(f.ID)
			} else {
				item.Content = append(item.Content, scalarNodePlain("published"), placeholderNode(f.ID))
			}
			comp.Ports = append(comp.Ports, portText(host, container, proto))
		}
	}
}

func portText(host, container, proto string) string {
	if proto == "" {
		proto = "tcp"
	}
	if host == "" {
		return container + "/" + proto
	}
	return host + "→" + container + "/" + proto
}

func containerKey(container, proto string) string {
	if proto == "" {
		proto = "tcp"
	}
	return container + "/" + proto
}

func (b *builder) volumes(name string, svc *yaml.Node, comp *Component) {
	_, vols := mapGet(svc, "volumes")
	if vols == nil || vols.Kind != yaml.SequenceNode {
		return
	}
	var kept []*yaml.Node
	for idx, item := range vols.Content {
		id := fmt.Sprintf("volume.%s.%d", cleanID(name), idx)
		switch item.Kind {
		case yaml.ScalarNode:
			text, _ := b.resolve(item.Value)
			parts := strings.Split(text, ":")
			var src, target, mode string
			switch len(parts) {
			case 1:
				target = parts[0]
			case 2:
				src, target = parts[0], parts[1]
			case 3:
				src, target, mode = parts[0], parts[1], parts[2]
			default:
				kept = append(kept, item)
				continue
			}
			def, how := b.volumeDefault(name, src, target)
			if how == "drop" {
				continue
			}
			f := b.field(FieldVolume, name, target, id, def)
			b.add(f)
			t := placeholder(f.ID) + ":" + target
			if mode != "" {
				t += ":" + mode
			}
			kept = append(kept, scalarNode(t))
			comp.Volumes = append(comp.Volumes, strings.TrimSuffix(src+":"+target, ":"))
		case yaml.MappingNode:
			_, ty := mapGet(item, "type")
			if ty != nil && ty.Value == "tmpfs" {
				kept = append(kept, item)
				continue
			}
			_, sr := mapGet(item, "source")
			_, tg := mapGet(item, "target")
			src, target := "", ""
			if sr != nil {
				src, _ = b.resolve(sr.Value)
			}
			if tg != nil {
				target, _ = b.resolve(tg.Value)
			}
			def, how := b.volumeDefault(name, src, target)
			if how == "drop" {
				continue
			}
			f := b.field(FieldVolume, name, target, id, def)
			b.add(f)
			if j, _ := mapGet(item, "source"); j >= 0 {
				item.Content[j+1] = placeholderNode(f.ID)
			} else {
				item.Content = append(item.Content, scalarNodePlain("source"), placeholderNode(f.ID))
			}
			kept = append(kept, item)
			comp.Volumes = append(comp.Volumes, strings.TrimSuffix(src+":"+target, ":"))
		}
	}
	vols.Content = kept
	if len(kept) == 0 {
		mapDel(svc, "volumes")
	}
}

// volumeDefault is the value a mount's source gets: a named volume and a
// directory inside the app's own directory stay; a path of the host is turned
// into one inside the app's directory (an app mounts only its own files); the
// runtime's socket is dropped.
func (b *builder) volumeDefault(service, src, target string) (value, how string) {
	switch {
	case src != "" && isSocketPath(src):
		b.note(LevelWarning, NoteSocketRemoved, service, fmt.Sprintf("service %s mounted %s: the runtime's socket is never given to an app, so the mount was left out", service, src), "service", service, "value", src)
		return "", "drop"
	case src == "":
		to := "./" + safeBase(target, "data")
		b.note(LevelInfo, NoteAnonymousVolume, service, fmt.Sprintf("service %s has an unnamed volume for %s: it is kept in %s", service, target, to), "service", service, "target", target, "to", to)
		return to, "rewrite"
	case strings.HasPrefix(src, "/") || strings.HasPrefix(src, "~"):
		to := "./" + safeBase(src, safeBase(target, "data"))
		b.note(LevelInfo, NoteHostPathRewrote, service, fmt.Sprintf("service %s mounted the host path %s: it is kept in %s inside the app's directory", service, src, to), "service", service, "from", src, "to", to)
		return to, "rewrite"
	case strings.HasPrefix(src, ".") || strings.Contains(src, "/"):
		if cleanRel(src) == "" {
			to := "./" + safeBase(target, "data")
			b.note(LevelInfo, NoteHostPathRewrote, service, fmt.Sprintf("service %s mounted %s, outside the app's directory: it is kept in %s", service, src, to), "service", service, "from", src, "to", to)
			return to, "rewrite"
		}
		return "./" + cleanRel(src), "keep"
	}
	return src, "keep"
}

func safeBase(p, fallback string) string {
	base := path.Base(strings.TrimRight(p, "/"))
	base = strings.Trim(idCleanRE.ReplaceAllString(base, "-"), "-.")
	if base == "" || base == "." {
		return fallback
	}
	return base
}

func (b *builder) environment(name string, svc *yaml.Node) {
	type kv struct{ k, v string }
	var list []kv
	have := map[string]bool{}
	add := func(k, v string) {
		if have[k] {
			return
		}
		have[k] = true
		list = append(list, kv{k, v})
	}
	_, env := mapGet(svc, "environment")
	if env != nil {
		switch env.Kind {
		case yaml.MappingNode:
			for j := 0; j+1 < len(env.Content); j += 2 {
				v := ""
				if env.Content[j+1].Kind == yaml.ScalarNode && env.Content[j+1].Tag != "!!null" {
					v = env.Content[j+1].Value
				}
				add(env.Content[j].Value, v)
			}
		case yaml.SequenceNode:
			for _, n := range env.Content {
				k, v, _ := strings.Cut(n.Value, "=")
				add(k, v)
			}
		}
	}
	if _, ef := mapGet(svc, "env_file"); ef != nil {
		if len(b.env) > 0 {
			keys := make([]string, 0, len(b.env))
			for k := range b.env {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				add(k, "${"+k+"}")
			}
			b.note(LevelInfo, NoteEnvFileMerged, name, fmt.Sprintf("service %s reads an env file: the variables of %s are listed as fields", name, b.in.Source.EnvPath), "service", name, "file", b.in.Source.EnvPath)
		} else {
			b.note(LevelWarning, NoteEnvFileMissing, name, fmt.Sprintf("service %s reads an env file that was not found in the repository: add its variables by hand", name), "service", name)
		}
		mapDel(svc, "env_file")
	}
	if len(list) == 0 {
		mapDel(svc, "environment")
		return
	}
	m := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	for _, e := range list {
		val, required := b.resolve(e.v)
		f := b.field(FieldEnv, name, e.k, "env."+cleanID(name)+"."+cleanID(e.k), val)
		f.Required = required
		f.PrivateHint = LooksPrivate(e.k, val)
		b.add(f)
		m.Content = append(m.Content, scalarNodePlain(e.k), placeholderNode(f.ID))
	}
	if j, _ := mapGet(svc, "environment"); j >= 0 {
		svc.Content[j+1] = m
	} else {
		svc.Content = append(svc.Content, scalarNodePlain("environment"), m)
	}
}

// varize turns every ${VAR} inside a node into a placeholder and a field.
func (b *builder) varize(n *yaml.Node) {
	if n.Kind == yaml.ScalarNode {
		if n.Tag != "!!str" && n.Tag != "" || !strings.Contains(n.Value, "$") {
			return
		}
		n.Value = interpRE.ReplaceAllStringFunc(n.Value, func(m string) string {
			if m == "$$" {
				return m
			}
			sm := interpRE.FindStringSubmatch(m)
			name, op, arg := sm[1], sm[2], sm[3]
			if name == "" {
				name = sm[4]
			}
			id := "var." + cleanID(name)
			if !b.vars[name] {
				b.vars[name] = true
				val, req := b.expr(name, op, arg)
				f := b.field(FieldVar, "", name, id, val)
				f.Required = req
				f.PrivateHint = LooksPrivate(name, val)
				b.add(f)
			}
			return placeholder(id)
		})
		n.Style = yaml.DoubleQuotedStyle
		n.Tag = "!!str"
		return
	}
	for _, c := range n.Content {
		b.varize(c)
	}
}

// expr is the value of ${name op arg}, from the env file first, then the
// default; required is true for ${name:?…}.
func (b *builder) expr(name, op, arg string) (value string, required bool) {
	v, set := b.env[name]
	if set && (v != "" || !strings.HasPrefix(op, ":")) {
		return v, false
	}
	switch strings.TrimPrefix(op, ":") {
	case "-":
		return arg, false
	case "?":
		return "", true
	}
	return "", false
}

// resolve replaces every ${VAR} of a text by its value (env file, then the
// default) and $$ by $. required says that a ${VAR:?} had no value.
func (b *builder) resolve(s string) (string, bool) {
	required := false
	out := interpRE.ReplaceAllStringFunc(s, func(m string) string {
		if m == "$$" {
			return "$"
		}
		sm := interpRE.FindStringSubmatch(m)
		name, op, arg := sm[1], sm[2], sm[3]
		if name == "" {
			name = sm[4]
		}
		v, req := b.expr(name, op, arg)
		if req {
			required = true
		}
		return v
	})
	return out, required
}

func (b *builder) field(kind, service, key, id, value string) Field {
	id = cleanID(id)
	base := id
	for n := 2; b.ids[id]; n++ {
		id = fmt.Sprintf("%s-%d", base, n)
	}
	b.ids[id] = true
	return Field{ID: id, Kind: kind, Service: service, Key: key, Value: value}
}

func (b *builder) add(f Field) { b.out.Fields = append(b.out.Fields, f) }

func cleanID(s string) string { return idCleanRE.ReplaceAllString(s, "_") }

func placeholder(id string) string { return fmt.Sprintf(placeholderFormat, id) }

func placeholderNode(id string) *yaml.Node { return scalarNode(placeholder(id)) }

func scalarNode(v string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v, Style: yaml.DoubleQuotedStyle}
}

// ---- yaml helpers ----

func mapGet(m *yaml.Node, key string) (int, *yaml.Node) {
	if m == nil || m.Kind != yaml.MappingNode {
		return -1, nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return i, m.Content[i+1]
		}
	}
	return -1, nil
}

func mapDel(m *yaml.Node, key string) bool {
	i, _ := mapGet(m, key)
	if i < 0 {
		return false
	}
	m.Content = append(m.Content[:i], m.Content[i+2:]...)
	return true
}

// expand returns a copy of the node with the aliases and the merge keys
// (<<) resolved, so that the template holds no anchor of a key that is left
// out. It refuses a file that expands to an unreasonable size.
func (b *builder) expand(n *yaml.Node, depth int) (*yaml.Node, error) {
	b.nodes++
	if depth > 64 || b.nodes > maxAnalysisNodes {
		return nil, errors.New("the Compose file is too deeply nested or expands too much")
	}
	if n.Kind == yaml.AliasNode {
		return b.expand(n.Alias, depth+1)
	}
	c := *n
	c.Anchor = ""
	c.Content = nil
	for _, ch := range n.Content {
		e, err := b.expand(ch, depth+1)
		if err != nil {
			return nil, err
		}
		c.Content = append(c.Content, e)
	}
	if c.Kind == yaml.MappingNode {
		mergeKeys(&c)
	}
	return &c, nil
}

func mergeKeys(m *yaml.Node) {
	var out []*yaml.Node
	var merges []*yaml.Node
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == "<<" && m.Content[i].Tag == "!!merge" {
			v := m.Content[i+1]
			switch v.Kind {
			case yaml.MappingNode:
				merges = append(merges, v)
			case yaml.SequenceNode:
				merges = append(merges, v.Content...)
			}
			continue
		}
		out = append(out, m.Content[i], m.Content[i+1])
	}
	m.Content = out
	for _, mm := range merges {
		if mm.Kind != yaml.MappingNode {
			continue
		}
		for i := 0; i+1 < len(mm.Content); i += 2 {
			if j, _ := mapGet(m, mm.Content[i].Value); j < 0 {
				m.Content = append(m.Content, mm.Content[i], mm.Content[i+1])
			}
		}
	}
}

// ---- the env file and Dockerfiles ----

// parseDotenv reads KEY=value lines of an env file (comments, export, quotes).
func parseDotenv(text string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		k, v, ok := strings.Cut(line, "=")
		k = strings.TrimSpace(k)
		if !ok || k == "" || idCleanRE.MatchString(k) {
			continue
		}
		v = strings.TrimSpace(v)
		if len(v) >= 2 && (v[0] == '"' && v[len(v)-1] == '"' || v[0] == '\'' && v[len(v)-1] == '\'') {
			v = v[1 : len(v)-1]
		} else if i := strings.Index(v, " #"); i >= 0 {
			v = strings.TrimSpace(v[:i])
		}
		out[k] = v
	}
	return out
}

// dockerfileInfo reads EXPOSE, ENV and VOLUME of a Dockerfile.
func dockerfileInfo(p, text string) DockerfileInfo {
	info := DockerfileInfo{Path: p, Expose: []string{}, Env: []string{}, Volumes: []string{}}
	var lines []string
	var cur string
	for _, l := range strings.Split(text, "\n") {
		l = strings.TrimRight(l, " \t\r")
		if strings.HasPrefix(strings.TrimSpace(l), "#") && cur == "" {
			continue
		}
		if strings.HasSuffix(l, "\\") {
			cur += strings.TrimSuffix(l, "\\") + " "
			continue
		}
		lines = append(lines, cur+l)
		cur = ""
	}
	for _, l := range lines {
		word, rest, _ := strings.Cut(strings.TrimSpace(l), " ")
		rest = strings.TrimSpace(rest)
		switch strings.ToUpper(word) {
		case "EXPOSE":
			for _, t := range strings.Fields(rest) {
				if !strings.Contains(t, "$") {
					info.Expose = appendUnique(info.Expose, t)
				}
			}
		case "VOLUME":
			rest = strings.Trim(rest, "[] ")
			for _, t := range strings.FieldsFunc(rest, func(r rune) bool { return r == ' ' || r == ',' }) {
				t = strings.Trim(t, `"'`)
				if strings.HasPrefix(t, "/") {
					info.Volumes = appendUnique(info.Volumes, t)
				}
			}
		case "ENV":
			toks := splitQuoted(rest)
			if len(toks) >= 2 && !strings.Contains(toks[0], "=") {
				info.Env = appendUnique(info.Env, toks[0]+"="+strings.Join(toks[1:], " "))
				break
			}
			for _, t := range toks {
				if k, v, ok := strings.Cut(t, "="); ok && k != "" {
					info.Env = appendUnique(info.Env, k+"="+v)
				}
			}
		}
	}
	return info
}

// splitQuoted splits on blanks, keeping quoted parts together.
func splitQuoted(s string) []string {
	var out []string
	var cur strings.Builder
	var q rune
	has := false
	for _, r := range s {
		switch {
		case q != 0:
			if r == q {
				q = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '"' || r == '\'':
			q, has = r, true
		case r == ' ' || r == '\t':
			if has || cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
				has = false
			}
		default:
			cur.WriteRune(r)
		}
	}
	if has || cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

// ---- render ----

// ExtraEnv is a variable the person added by hand.
type ExtraEnv struct {
	Service string `json:"service"`
	Key     string `json:"key"`
	Value   string `json:"value"`
}

// RenderInput is a template and what the person chose.
type RenderInput struct {
	// Name is the app id (the Compose project name).
	Name     string
	Template string
	// Values is the value of every field by id; Removed are the fields the
	// person took out, which leave the file.
	Values  map[string]string
	Removed []string
	Extra   []ExtraEnv
	// Source is written in the comment at the head of the file.
	Source string
	// WebPort and WebPath emit x-regulus.publish for the Apps page Open button (#893).
	WebPort int
	WebPath string
}

// RenderAutomated puts the values into the template and returns the Compose file. A $
// in a value is escaped, so that Compose does not read it as a variable; a
// field that is empty or removed leaves its port or volume out; the top-level
// volumes are the named volumes the services use.
func RenderAutomated(in RenderInput) (string, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(in.Template), &doc); err != nil || doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 {
		return "", errors.New("the template is not a Compose file")
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return "", errors.New("the template is not a Compose file")
	}
	removed := map[string]bool{}
	for _, id := range in.Removed {
		removed[id] = true
	}
	r := &renderer{values: in.Values, removed: removed}
	r.walk(root, "", false)
	if r.err != nil {
		return "", r.err
	}
	_, services := mapGet(root, "services")
	for _, e := range in.Extra {
		if e.Key == "" || idCleanRE.MatchString(e.Key) {
			return "", fmt.Errorf("%q cannot be the name of a variable", e.Key)
		}
		var svc *yaml.Node
		if services != nil && len(services.Content) >= 2 {
			svc = services.Content[1]
			if e.Service != "" {
				if _, s := mapGet(services, e.Service); s != nil {
					svc = s
				}
			}
		}
		if svc == nil || svc.Kind != yaml.MappingNode {
			return "", errors.New("the template has no service")
		}
		_, env := mapGet(svc, "environment")
		if env == nil {
			env = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
			svc.Content = append(svc.Content, scalarNodePlain("environment"), env)
		}
		if j, _ := mapGet(env, e.Key); j >= 0 {
			env.Content[j+1] = scalarNodePlain(escapeDollar(e.Value))
		} else {
			env.Content = append(env.Content, scalarNodePlain(e.Key), scalarNodePlain(escapeDollar(e.Value)))
		}
	}
	// Top-level volumes: the named ones the services use.
	named := map[string]bool{}
	if services != nil {
		for i := 0; i+1 < len(services.Content); i += 2 {
			if _, vols := mapGet(services.Content[i+1], "volumes"); vols != nil && vols.Kind == yaml.SequenceNode {
				for _, v := range vols.Content {
					if src := namedSource(v); src != "" {
						named[src] = true
					}
				}
			}
		}
	}
	mapDel(root, "volumes")
	if len(named) > 0 {
		names := make([]string, 0, len(named))
		for n := range named {
			names = append(names, n)
		}
		sort.Strings(names)
		vm := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		for _, n := range names {
			vm.Content = append(vm.Content, scalarNodePlain(n), &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Style: yaml.FlowStyle})
		}
		root.Content = append(root.Content, scalarNodePlain("volumes"), vm)
	}
	if in.WebPort != 0 {
		if in.WebPort < 1 || in.WebPort > 65535 {
			return "", fmt.Errorf("web_port %d must be between 1 and 65535", in.WebPort)
		}
		wp := strings.TrimSpace(in.WebPath)
		if wp != "" && (!strings.HasPrefix(wp, "/") || strings.ContainsAny(wp, " ?#")) {
			return "", fmt.Errorf("web_path %q must start with / and hold no space, ? or #", wp)
		}
		host := strings.Trim(strings.ReplaceAll(strings.ToLower(in.Name), "_", "-"), "-")
		if !hostRE.MatchString(host) {
			host = "app"
		}
		_, reg := mapGet(root, "x-regulus")
		if reg == nil {
			reg = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
			root.Content = append(root.Content, scalarNodePlain("x-regulus"), reg)
		}
		if reg.Kind == yaml.MappingNode {
			pub := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
			pub.Content = append(pub.Content,
				scalarNodePlain("host"), scalarNodePlain(host),
				scalarNodePlain("port"), &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.Itoa(in.WebPort)},
			)
			if wp != "" {
				pub.Content = append(pub.Content, scalarNodePlain("path"), scalarNodePlain(wp))
			}
			mapDel(reg, "publish")
			reg.Content = append(reg.Content, scalarNodePlain("publish"), pub)
		}
	}
	mapDel(root, "name")
	root.Content = append([]*yaml.Node{scalarNodePlain("name"), scalarNodePlain(in.Name)}, root.Content...)
	if in.Source != "" {
		doc.HeadComment = "Automated app from " + strings.NewReplacer("\n", " ", "\r", " ").Replace(in.Source)
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return "", err
	}
	_ = enc.Close()
	return buf.String(), nil
}

func scalarNodePlain(v string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v}
}

func escapeDollar(s string) string { return strings.ReplaceAll(s, "$", "$$") }

// namedSource is the source of a mount when it is a named volume.
func namedSource(v *yaml.Node) string {
	var src string
	switch v.Kind {
	case yaml.ScalarNode:
		src, _, _ = strings.Cut(v.Value, ":")
	case yaml.MappingNode:
		if _, t := mapGet(v, "type"); t != nil && t.Value == "tmpfs" {
			return ""
		}
		if _, t := mapGet(v, "type"); t != nil && t.Value == "bind" {
			return ""
		}
		if _, s := mapGet(v, "source"); s != nil {
			src = s.Value
		}
	}
	if src == "" || strings.HasPrefix(src, ".") || strings.HasPrefix(src, "/") || strings.HasPrefix(src, "~") || strings.Contains(src, "/") {
		return ""
	}
	return src
}

type renderer struct {
	values  map[string]string
	removed map[string]bool
	err     error
}

// Results of walking a node: whether a field of it was removed or empty.
const (
	keepNode = iota
	removedNode
	emptyNode
)

func (r *renderer) walk(n *yaml.Node, ctx string, item bool) int {
	switch n.Kind {
	case yaml.ScalarNode:
		if !strings.Contains(n.Value, "{{ field.") {
			return keepNode
		}
		res := keepNode
		n.Value = placeholderRE.ReplaceAllStringFunc(n.Value, func(m string) string {
			id := placeholderRE.FindStringSubmatch(m)[1]
			if r.removed[id] {
				res = removedNode
				return ""
			}
			v, ok := r.values[id]
			if !ok {
				if r.err == nil {
					r.err = fmt.Errorf("no value for the field %s", id)
				}
				return ""
			}
			if v == "" && res == keepNode {
				res = emptyNode
			}
			return escapeDollar(v)
		})
		// Plain unless the text needs quotes: the encoder decides.
		n.Style, n.Tag = 0, "!!str"
		if ctx == "ports" || ctx == "volumes" {
			n.Style = yaml.DoubleQuotedStyle // 8080:80 must stay a string
		}
		return res
	case yaml.MappingNode:
		var kept []*yaml.Node
		res := keepNode
		for i := 0; i+1 < len(n.Content); i += 2 {
			k, v := n.Content[i], n.Content[i+1]
			got := r.walk(v, k.Value, false)
			if item {
				if got != keepNode && res == keepNode {
					res = got
				}
				kept = append(kept, k, v)
				continue
			}
			if got == removedNode && v.Kind == yaml.ScalarNode {
				continue
			}
			kept = append(kept, k, v)
		}
		n.Content = kept
		return res
	case yaml.SequenceNode:
		var kept []*yaml.Node
		for _, c := range n.Content {
			got := r.walk(c, ctx, true)
			if got == removedNode || got == emptyNode && (ctx == "ports" || ctx == "volumes") {
				continue
			}
			kept = append(kept, c)
		}
		n.Content = kept
		return keepNode
	}
	return keepNode
}
