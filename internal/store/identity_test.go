package store

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// The identity of the official index is written once, in service.go, and is
// pinned here: changing it (a move or a rename of the regulus-plugins
// repository or of the workflow) must be done on purpose, together with the
// bridge release that docs/plugins/store.md, "The pin", describes.
func TestTheOfficialSigningIdentityIsPinned(t *testing.T) {
	const (
		signer = "https://github.com/Stellatinus/Regulus-Plugins/.github/workflows/publish-index.yml@refs/heads/main"
		issuer = "https://token.actions.githubusercontent.com"
	)
	if officialSigner != signer || officialIssuer != issuer {
		t.Fatalf("the official identity changed to %q (issuer %q): this is a change of who may sign for every hub; see docs/plugins/store.md, \"The pin\", before updating this test", officialSigner, officialIssuer)
	}
	src := DefaultSources()
	if len(src) != 1 || src[0].Name != OfficialName || src[0].Trust != TrustOfficial || src[0].Signer != signer || src[0].Issuer != issuer {
		t.Fatalf("the built-in source = %+v", src)
	}
	// No configuration can replace or shadow it.
	if err := ValidateSources([]Source{{Name: OfficialName, URL: "https://x/index.json", Trust: TrustCustom, Signer: "x"}}); err == nil {
		t.Error("a custom source named like the official one was accepted")
	}
	if err := ValidateSources([]Source{{Name: "mine", URL: "https://x/index.json", Trust: TrustOfficial}}); err == nil {
		t.Error("a configured source claimed the official trust level")
	}
}

func TestAnIndexSignedByAnotherIdentityIsRefusedNamingBoth(t *testing.T) {
	good := fixtureIndex(t)
	v := newVirtualVerifier(t)
	const other = "https://github.com/evil/Regulus-Plugins/.github/workflows/publish-index.yml@refs/heads/main"

	// The official source: a signature of the identity of anyone else.
	err := v.Verify(context.Background(), good, v.sign(t, other, officialIssuer, good), officialSigner, officialIssuer)
	if !errors.Is(err, ErrWrongSigner) || !strings.Contains(err.Error(), other) || !strings.Contains(err.Error(), officialSigner) {
		t.Fatalf("err = %v, want one that names %s and %s", err, other, officialSigner)
	}
	// The same workflow, another branch: the name of the branch is part of the pin.
	branch := strings.Replace(officialSigner, "refs/heads/main", "refs/heads/feature", 1)
	if err := v.Verify(context.Background(), good, v.sign(t, branch, officialIssuer, good), officialSigner, officialIssuer); !errors.Is(err, ErrWrongSigner) {
		t.Errorf("another branch: %v", err)
	}
	// The right identity from another issuer is not the right identity.
	if err := v.Verify(context.Background(), good, v.sign(t, officialSigner, "https://accounts.example.com", good), officialSigner, officialIssuer); err == nil {
		t.Error("the official identity from another issuer was accepted")
	}

	// A custom source carries its own identity: the official one is not good for it.
	const mine = "https://github.com/me/my-plugins/.github/workflows/index.yml@refs/heads/main"
	custom := Source{Name: "mine", URL: "https://mine.example/index.json", Trust: TrustCustom, Signer: mine, Issuer: officialIssuer}
	if err := v.Verify(context.Background(), good, v.sign(t, mine, officialIssuer, good), custom.Signer, custom.Issuer); err != nil {
		t.Fatalf("a custom source signed by its own identity: %v", err)
	}
	signedOfficial := v.sign(t, officialSigner, officialIssuer, good)
	err = v.Verify(context.Background(), good, signedOfficial, custom.Signer, custom.Issuer)
	if !errors.Is(err, ErrWrongSigner) || !strings.Contains(err.Error(), officialSigner) || !strings.Contains(err.Error(), mine) {
		t.Fatalf("the official identity on a custom source: %v", err)
	}

	// Through the service the page shows the message.
	files := map[string][]byte{custom.URL: good, custom.URL + bundleSuffix: signedOfficial}
	cat := newService(t, files, v, &clock{fixtureNow}, custom).Catalogue(context.Background())
	if cat.Sources[0].State != StateError || !strings.Contains(cat.Sources[0].Error, officialSigner) || !strings.Contains(cat.Sources[0].Error, mine) || len(cat.Plugins) != 0 {
		t.Fatalf("cat = %+v", cat)
	}
}
