package redisx

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLayoutRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sub", "layout.json")

	// Nothing saved yet: zero layout, error from the explicit loader.
	l, err := LoadLayoutFrom(path)
	if err == nil || l != (Layout{}) {
		t.Errorf("LoadLayoutFrom missing = %+v, %v; want zero and an error", l, err)
	}

	want := Layout{SideWidth: 260, TreeWidth: 340, KeysWidth: 300}
	if err := SaveLayoutTo(path, want); err != nil {
		t.Fatalf("SaveLayoutTo: %v", err)
	}
	got, err := LoadLayoutFrom(path)
	if err != nil {
		t.Fatalf("LoadLayoutFrom: %v", err)
	}
	if got != want {
		t.Errorf("layout = %+v, want %+v", got, want)
	}
	if fi, err := os.Stat(path); err != nil {
		t.Fatal(err)
	} else if fi.Mode().Perm() != 0o600 {
		t.Errorf("layout file mode = %v, want 0600", fi.Mode().Perm())
	}

	// Saving again replaces the file atomically, leaving no temp files.
	want.SideWidth = 300
	if err := SaveLayoutTo(path, want); err != nil {
		t.Fatalf("second SaveLayoutTo: %v", err)
	}
	if got, _ := LoadLayoutFrom(path); got != want {
		t.Errorf("layout after rewrite = %+v, want %+v", got, want)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "layout.json" {
		t.Errorf("leftover files in config dir: %v", entries)
	}

	// A corrupt file is reported and reads as zero instead of crashing.
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if l, err := LoadLayoutFrom(path); err == nil || l != (Layout{}) {
		t.Errorf("LoadLayoutFrom corrupt = %+v, %v; want zero and an error", l, err)
	}
}
