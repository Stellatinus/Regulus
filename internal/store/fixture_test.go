package store

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/sigstore/sigstore-go/pkg/testing/ca"

	"github.com/CodexCircle/Regulus/internal/update"
)

// The fixture is made by `pluginctl index` of regulus-plugins (see
// testdata/README.md). It was issued at 2026-12-01T09:00:00Z and expires 21
// days later.
var (
	fixtureNow     = time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	fixtureIssued  = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	fixtureExpires = time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
)

func fixtureIndex(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/index.json")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestTheIndexOfRegulusPluginsIsAccepted(t *testing.T) {
	ix, err := ParseIndex(fixtureIndex(t), fixtureNow)
	if err != nil {
		t.Fatal(err)
	}
	if ix.Format != 1 || ix.Source != "regulus-plugins" || !ix.IssuedAt.Equal(fixtureIssued) || !ix.Expires.Equal(fixtureExpires) || len(ix.Plugins) != 2 {
		t.Fatalf("header = %+v", ix)
	}
	guest, world := ix.Plugins[0], ix.Plugins[1]
	if guest.ID != "hello-guest" || guest.Kind != "integration" || guest.Audience != "admin" || world.ID != "hello-world" || world.Audience != "admin" {
		t.Fatalf("plugins = %+v / %+v", guest, world)
	}
	if world.Homepage != "https://github.com/Stellatinus/Regulus-Plugins/tree/main/plugins/hello-world" {
		t.Errorf("homepage = %q", world.Homepage)
	}

	// Versions, newest first, with their channel and the yanked flag.
	var got []string
	for _, v := range world.Versions {
		got = append(got, v.Version+"/"+v.Channel)
		if v.Yanked != (v.Version == "0.1.0-alpha.1") {
			t.Errorf("%s: yanked = %v", v.Version, v.Yanked)
		}
		if v.API != 1 || v.Requires != ">=0.4.0-alpha.1" || strings.Join(v.Components, ",") != "agent,hub" {
			t.Errorf("%s: api %d, requires %q, components %v", v.Version, v.API, v.Requires, v.Components)
		}
		if len(v.Permissions) != 1 || v.Permissions[0].ID != "hello-world.greet" || v.Permissions[0].Description != "Say hello." {
			t.Errorf("%s: permissions = %+v", v.Version, v.Permissions)
		}
	}
	if strings.Join(got, ",") != "0.1.0/stable,0.1.0-alpha.1/alpha" {
		t.Fatalf("versions = %v", got)
	}
	stable := world.Versions[0]
	if len(stable.Provides) != 1 || stable.Provides[0] != "hello.greet@1" {
		t.Errorf("provides = %v", stable.Provides)
	}

	// Artifacts with their checksum, size and address.
	if len(stable.Artifacts) != 2 {
		t.Fatalf("artifacts = %+v", stable.Artifacts)
	}
	amd, arm := stable.Artifacts[0], stable.Artifacts[1]
	if amd.OS != "linux" || amd.Arch != "amd64" || arm.Arch != "arm64" ||
		amd.SHA256 != strings.Repeat("c", 64) || arm.SHA256 != strings.Repeat("d", 64) ||
		amd.Size != 2048 || arm.Size != 2064 ||
		amd.URL != "https://github.com/Stellatinus/Regulus-Plugins/releases/download/plugin/hello-world/v0.1.0/hello-world_0.1.0_linux_amd64.tar.gz" {
		t.Errorf("artifacts = %+v", stable.Artifacts)
	}

	// Needs, one required and one optional.
	needs := guest.Versions[0].Needs
	if guest.Versions[0].Channel != "beta" || len(needs) != 2 || needs[0] != (Need{Capability: "hello.greet@1"}) || needs[1] != (Need{Capability: "mail.send@1", Optional: true}) {
		t.Errorf("guest = %+v", guest.Versions[0])
	}
}

// What the page offers from the fixture: compatibility, channels and yanking
// work on what the tool wrote, not on a test's own idea of an index.
func TestTheCatalogueOfTheFixtureFollowsTheRules(t *testing.T) {
	ix, err := ParseIndex(fixtureIndex(t), fixtureNow)
	if err != nil {
		t.Fatal(err)
	}
	byID := func(env Env, ch update.Channel) map[string]PluginJSON {
		out := map[string]PluginJSON{}
		for _, p := range Catalogue(ix, OfficialName, ch, env) {
			out[p.ID] = p
		}
		return out
	}
	stable := byID(hub(t, "0.4.1"), update.Stable)
	if w := stable["hello-world"]; w.Latest == nil || *w.Latest != "0.1.0" || w.Source != OfficialName || len(w.Versions) != 1 {
		t.Errorf("hello-world = %+v", w)
	}
	if g, ok := stable["hello-guest"]; ok && g.Latest != nil {
		t.Errorf("a beta is offered on the stable channel: %+v", g)
	}
	if g := byID(hub(t, "0.4.1"), update.Beta)["hello-guest"]; g.Latest == nil || *g.Latest != "0.1.0-beta.1" || len(g.Versions[0].Needs) != 2 {
		t.Errorf("beta channel: %+v", g)
	}
	// The yanked alpha is never offered as the latest, whatever the channel.
	if w := byID(hub(t, "0.4.1"), update.Alpha)["hello-world"]; w.Latest == nil || *w.Latest != "0.1.0" || len(w.Versions) != 2 || !w.Versions[1].Yanked {
		t.Errorf("alpha channel: %+v", w)
	}
	// A hub before 0.4.0-alpha.1, and one on another machine, cannot run it.
	if w := byID(hub(t, "0.3.0"), update.Stable)["hello-world"]; w.Latest != nil || w.Versions[0].Compatible || !strings.Contains(w.Versions[0].IncompatibleReason, "needs Regulus") {
		t.Errorf("old hub: %+v", w.Versions[0])
	}
	env := hub(t, "0.4.1")
	env.Machine = Machine{"linux", "riscv64"}
	if w := byID(env, update.Stable)["hello-world"]; w.Latest != nil || !strings.Contains(w.Versions[0].IncompatibleReason, "no package for linux/riscv64") {
		t.Errorf("riscv64: %+v", w.Versions[0])
	}
}

// virtualVerifier is a Verifier whose signatures are made in the test with the
// virtual Sigstore of sigstore-go: the identity rules are the real ones
// (SigstoreVerifier.verifyEntity, the code of the hub); only the trusted root
// and the bundle are the test's. A bundle is the name of a signature the test
// made, and nothing else is a bundle.
type virtualVerifier struct {
	sigstore *ca.VirtualSigstore
	entities map[string]*ca.TestEntity
}

func newVirtualVerifier(t *testing.T) *virtualVerifier {
	t.Helper()
	v, err := ca.NewVirtualSigstore()
	if err != nil {
		t.Fatal(err)
	}
	return &virtualVerifier{sigstore: v, entities: map[string]*ca.TestEntity{}}
}

// sign signs data as identity and returns the bundle that stands for it.
func (v *virtualVerifier) sign(t *testing.T, identity, issuer string, data []byte) []byte {
	t.Helper()
	e, err := v.sigstore.Sign(identity, issuer, data)
	if err != nil {
		t.Fatal(err)
	}
	name := "bundle-" + string(rune('a'+len(v.entities)))
	v.entities[name] = e
	return []byte(name)
}

func (v *virtualVerifier) Verify(_ context.Context, index, bundle []byte, signer, issuer string) error {
	e, ok := v.entities[string(bundle)]
	if !ok {
		return errors.New("the signature file is not a Sigstore bundle")
	}
	return SigstoreVerifier{withoutSCT: true}.verifyEntity(v.sigstore, e, index, signer, issuer)
}

// officialService is a Service for the official source (so with the identity
// the client pins) that reads the index and its bundle from a map.
func officialService(t *testing.T, v Verifier, now time.Time, index, bundle []byte) (*Service, *clock, map[string][]byte) {
	t.Helper()
	src := DefaultSources()[0]
	c := &clock{now}
	files := map[string][]byte{src.URL: index, src.URL + bundleSuffix: bundle}
	return newService(t, files, v, c, src), c, files
}

func TestTheSignedFixtureIsOfferedAndEverythingElseIsRefused(t *testing.T) {
	src := DefaultSources()[0]
	good := fixtureIndex(t)
	v := newVirtualVerifier(t)
	signed := v.sign(t, officialSigner, officialIssuer, good)

	read := func(t *testing.T, s *Service) (SourceJSON, int) {
		t.Helper()
		cat := s.Catalogue(context.Background())
		if len(cat.Sources) != 1 {
			t.Fatalf("cat = %+v", cat)
		}
		return cat.Sources[0], len(cat.Plugins)
	}

	t.Run("signed by the pinned identity", func(t *testing.T) {
		s, _, _ := officialService(t, v, fixtureNow, good, signed)
		sj, n := read(t, s)
		if sj.State != StateOK || sj.Error != "" || n != 1 {
			t.Fatalf("source = %+v, %d plugins", sj, n)
		}
	})

	altered := func(from, to string) []byte {
		out := strings.Replace(string(good), from, to, 1)
		if out == string(good) {
			t.Fatalf("the fixture has no %q", from)
		}
		return []byte(out)
	}
	formatTwo := altered(`"format": 1`, `"format": 2`)
	refused := map[string]struct {
		index, bundle []byte
		now           time.Time
		want          string
	}{
		"a changed checksum":         {altered(strings.Repeat("c", 64), strings.Repeat("0", 64)), signed, fixtureNow, "signature of the index is not valid"},
		"a changed version":          {altered(`"version": "0.1.0"`, `"version": "0.1.1"`), signed, fixtureNow, "signature of the index is not valid"},
		"an index with no signature": {good, []byte("{}"), fixtureNow, "signature of the index is not valid"},
		"an expired index":           {good, signed, fixtureExpires.Add(time.Hour), "expired"},
		"an unknown format":          {formatTwo, v.sign(t, officialSigner, officialIssuer, formatTwo), fixtureNow, "format"},
		"a signature of another identity": {good,
			v.sign(t, "https://github.com/evil/Regulus-Plugins/.github/workflows/publish-index.yml@refs/heads/main", officialIssuer, good),
			fixtureNow, ErrWrongSigner.Error()},
	}
	for name, c := range refused {
		t.Run(name, func(t *testing.T) {
			s, _, _ := officialService(t, v, c.now, c.index, c.bundle)
			sj, n := read(t, s)
			if sj.State != StateError || !strings.Contains(sj.Error, c.want) || n != 0 {
				t.Fatalf("source = %+v, %d plugins; want an error mentioning %q and no plugin", sj, n, c.want)
			}
		})
	}

	t.Run("a replay of an older index", func(t *testing.T) {
		s, c, files := officialService(t, v, fixtureNow, good, signed)
		if sj, _ := read(t, s); sj.State != StateOK {
			t.Fatalf("source = %+v", sj)
		}
		// An older index, validly signed by the pinned identity, is what a
		// replay is: it would bring back what the newer one withdrew.
		older := altered(`"issued_at": "2026-12-01T09:00:00Z"`, `"issued_at": "2026-11-24T09:00:00Z"`)
		files[src.URL], files[src.URL+bundleSuffix] = older, v.sign(t, officialSigner, officialIssuer, older)
		c.now = fixtureNow.Add(time.Hour)
		sj, n := read(t, s)
		if sj.State != StateError || !strings.Contains(sj.Error, "older") || n != 1 {
			t.Fatalf("source = %+v, %d plugins (the last good index stays)", sj, n)
		}
	})
}
