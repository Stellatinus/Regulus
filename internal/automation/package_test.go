package automation

import (
	"strings"
	"testing"
)

const validPackageYAML = `id: app-auto-update
version: 0.1.0-alpha.1
title:
  en: App auto-update
  it: Le app si aggiornano da sole
description:
  en: Updates the apps you chose, inside the maintenance window you chose.
  it: Aggiorna le app che hai scelto, nella finestra di manutenzione che hai scelto.
regulus: ">=0.5.0"
parameters:
  apps:
    type: app-list
    description:
      en: The apps to update automatically.
      it: Le app da aggiornare automaticamente.
  window:
    type: schedule
    default: "0 4 * * 0"
    description:
      en: When updates may be applied.
      it: Quando si possono applicare gli aggiornamenti.
requires:
  - kind: app
    id: "{{ param.apps }}"
    when-off: keep-state
trigger:
  schedule: "{{ param.window }}"
actions:
  - do: apps.update
    with:
      apps: "{{ param.apps }}"
permissions:
  - id: apps.update
    description:
      en: Update the apps you chose.
      it: Aggiornare le app che hai scelto.
`

func TestParseAndValidatePackage(t *testing.T) {
	if !IsPackageManifest([]byte(validPackageYAML)) {
		t.Fatal("IsPackageManifest = false for store automation.yaml")
	}
	if IsPackageManifest([]byte("id: a1\nname: test\nversion: 1\n")) {
		t.Fatal("IsPackageManifest = true for runtime Definition")
	}

	m, err := ParsePackage([]byte(validPackageYAML))
	if err != nil {
		t.Fatalf("ParsePackage: %v", err)
	}
	if errs := ValidatePackage(m, validPackageYAML); len(errs) != 0 {
		t.Fatalf("ValidatePackage unexpected errors: %+v", errs)
	}

	bad := strings.Replace(validPackageYAML, "it: Le app si aggiornano da sole", "", 1)
	mBad, err := ParsePackage([]byte(bad))
	if err != nil {
		t.Fatalf("ParsePackage(bad): %v", err)
	}
	if errs := ValidatePackage(mBad, bad); len(errs) == 0 {
		t.Fatal("expected missing_translation error")
	}
}

// The package format takes versions and ranges as the rest of Regulus does
// (update.ParseVersion, plugin.ParseRange): one rule, not a second copy (ARCH-6).
func TestValidatePackageVersions(t *testing.T) {
	for _, tc := range []struct {
		version, regulus, code string
	}{
		{"0.1.0", ">=0.5.0, <1.0.0", ""},
		{"0.1.0", ">=0.5.0 <1.0.0", ""},
		{"v0.1.0", ">=0.5.0", "invalid_version"},
		{"0.1.0-a..b", ">=0.5.0", "invalid_version"},
		{"0.1.0-rc.01", ">=0.5.0", "invalid_version"},
		{"0.1.0", ">=01.0.0", "invalid_regulus_range"},
		{"0.1.0", ">=-1.0.0", "invalid_regulus_range"},
		{"0.1.0", "0.5.0", "invalid_regulus_range"},
	} {
		raw := strings.Replace(validPackageYAML, "version: 0.1.0-alpha.1", "version: "+tc.version, 1)
		raw = strings.Replace(raw, `regulus: ">=0.5.0"`, `regulus: "`+tc.regulus+`"`, 1)
		m, err := ParsePackage([]byte(raw))
		if err != nil {
			t.Fatalf("ParsePackage(%q, %q): %v", tc.version, tc.regulus, err)
		}
		var codes []string
		for _, e := range ValidatePackage(m, raw) {
			codes = append(codes, e.Code)
		}
		if got := strings.Join(codes, ","); got != tc.code {
			t.Errorf("version %q, regulus %q: codes %q, want %q", tc.version, tc.regulus, got, tc.code)
		}
	}
}
