package hostsync

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
)

func TestHostSyncMarksUpdatesAndRefusesAdminEdits(t *testing.T) {
	dir := t.TempDir()
	pkgDir := filepath.Join(dir, "pkg")
	writeDir := filepath.Join(dir, "etc")
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(writeDir, 0o755); err != nil {
		t.Fatal(err)
	}

	v1 := []byte("[Unit]\nDescription=v1\n")
	v2 := []byte("[Unit]\nDescription=v2\n")
	if err := os.WriteFile(filepath.Join(pkgDir, "regulus-apt.service"), v1, 0o644); err != nil {
		t.Fatal(err)
	}

	unitsFS := fstest.MapFS{
		"regulus-apt.service": {Data: v2},
	}
	o := Options{
		UnitDirs:    []string{writeDir, pkgDir},
		WriteDir:    writeDir,
		PackageDirs: []string{pkgDir},
		Units:       unitsFS,
		Run:         func(context.Context, string, ...string) error { return nil },
	}
	sc := scope{all: true}

	// 1. Fresh write of a changed package unit writes marker + hash.
	var notes []string
	var errs []error
	syncChangedUnits(context.Background(), o, sc, true, false,
		func(f string, a ...any) { notes = append(notes, f) },
		func(e error) { errs = append(errs, e) },
	)
	if len(errs) != 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	written, err := os.ReadFile(filepath.Join(writeDir, "regulus-apt.service"))
	if err != nil {
		t.Fatal(err)
	}
	body, ok := ParseManagedUnit(written)
	if !ok || !bytes.Equal(body, v2) {
		t.Fatalf("expected marked v2 unit, got ok=%v body=%q", ok, body)
	}
	if unitCompare(o, "regulus-apt.service") != cmpSame {
		t.Fatal("unitCompare should report cmpSame after update")
	}

	// 2. Subsequent release (v3) updates the unmodified host-sync copy.
	v3 := []byte("[Unit]\nDescription=v3\n")
	unitsFS["regulus-apt.service"] = &fstest.MapFile{Data: v3}
	if unitCompare(o, "regulus-apt.service") != cmpDiffers {
		t.Fatal("unitCompare should report cmpDiffers for v3")
	}
	syncChangedUnits(context.Background(), o, sc, true, false,
		func(string, ...any) {},
		func(e error) { t.Fatal(e) },
	)
	written3, err := os.ReadFile(filepath.Join(writeDir, "regulus-apt.service"))
	if err != nil {
		t.Fatal(err)
	}
	if body3, ok := ParseManagedUnit(written3); !ok || !bytes.Equal(body3, v3) {
		t.Fatalf("expected marked v3 unit, got ok=%v body=%q", ok, body3)
	}

	// 3. Admin-edited unit (modified body, or marker removed) is refused (UPD-6).
	adminEdited := append(written3, []byte("# admin tweak\n")...)
	if err := os.WriteFile(filepath.Join(writeDir, "regulus-apt.service"), adminEdited, 0o644); err != nil {
		t.Fatal(err)
	}
	v4 := []byte("[Unit]\nDescription=v4\n")
	unitsFS["regulus-apt.service"] = &fstest.MapFile{Data: v4}
	if unitCompare(o, "regulus-apt.service") != cmpSame {
		t.Fatal("admin-edited unit must be left alone by unitCompare")
	}
	syncChangedUnits(context.Background(), o, sc, true, false,
		func(string, ...any) {},
		func(e error) { t.Fatal(e) },
	)
	gotAfter, _ := os.ReadFile(filepath.Join(writeDir, "regulus-apt.service"))
	if !bytes.Equal(gotAfter, adminEdited) {
		t.Fatalf("admin-edited unit was overwritten: %q", gotAfter)
	}
}
