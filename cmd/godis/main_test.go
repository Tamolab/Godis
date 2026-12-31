package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInstalledByHomebrew(t *testing.T) {
	old := caskroomDirs
	t.Cleanup(func() { caskroomDirs = old })

	missing := filepath.Join(t.TempDir(), "missing", "godis")
	cask := filepath.Join(t.TempDir(), "Caskroom", "godis")
	if err := os.MkdirAll(cask, 0o755); err != nil {
		t.Fatal(err)
	}

	caskroomDirs = []string{missing}
	if installedByHomebrew() {
		t.Fatal("reported a Homebrew install with no Caskroom entry")
	}

	caskroomDirs = []string{missing, cask}
	if !installedByHomebrew() {
		t.Fatal("did not detect the Homebrew Caskroom entry")
	}
}
