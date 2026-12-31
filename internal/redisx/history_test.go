package redisx

import (
	"os"
	"path/filepath"
	"testing"
)

func TestHistoryRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cli-history.json")
	h := History{
		"id-a": {"GET user:1", "PING", "  HGETALL h  "},
		"id-b": {"INFO"},
	}
	if err := SaveHistoryTo(path, h); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("history file mode = %o, want 600", info.Mode().Perm())
	}
	got, err := LoadHistoryFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(got["id-a"]) != 3 || got["id-a"][2] != "HGETALL h" || len(got["id-b"]) != 1 {
		t.Fatalf("loaded history = %v", got)
	}
	// Saving does not mutate the caller's map.
	if h["id-a"][2] != "  HGETALL h  " {
		t.Error("SaveHistoryTo changed the input")
	}
}

func TestHistoryCapsAndCorruptFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cli-history.json")
	cmds := make([]string, MaxHistory+25)
	for i := range cmds {
		cmds[i] = "SET k" + string(rune('a'+i%26)) + " 1"
	}
	if err := SaveHistoryTo(path, History{"id-a": cmds, "": {" ignored"}}); err != nil {
		t.Fatal(err)
	}
	got, err := LoadHistoryFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(got["id-a"]) != MaxHistory || got["id-a"][0] != cmds[25] {
		t.Fatalf("len = %d, first = %q, want %d and %q", len(got["id-a"]), got["id-a"][0], MaxHistory, cmds[25])
	}
	if _, ok := got[""]; ok {
		t.Error("empty profile ID should be skipped")
	}

	if err := os.WriteFile(path, []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadHistoryFrom(path); err == nil {
		t.Error("corrupt history file should return an error")
	}
	if got, err := LoadHistoryFrom(filepath.Join(t.TempDir(), "missing.json")); err == nil || len(got) != 0 {
		t.Errorf("missing history = %v, %v; want empty and error", got, err)
	}
}
