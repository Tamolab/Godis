package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"godis/internal/redisx"
	"godis/internal/tree"
)

// The key type index is scope-qualified: a key in one database must not
// take the type of a same-named key from another database.
func TestKeyTypeIndexIsScoped(t *testing.T) {
	a := New(nil, func([]redisx.Profile) error { return nil })
	a.setKeys(redisx.Scope{ID: "db0\x00"}, []redisx.KeySummary{{Key: "foo", Type: "string"}})

	db0 := &TreeNode{scopeID: "db0\x00", path: "foo", keyType: ui.NewSignal("")}
	if got := a.nodeKeyType(db0); got != "string" {
		t.Fatalf("db0 foo type = %q, want string", got)
	}
	db1 := &TreeNode{scopeID: "db1\x00", path: "foo", keyType: ui.NewSignal("")}
	if got := a.nodeKeyType(db1); got != "" {
		t.Fatalf("db1 foo type = %q, want empty (not db0's type)", got)
	}
	// A type filled in by the loader (e.g. after opening the value) wins.
	db1.keyType.Set("hash")
	if got := a.nodeKeyType(db1); got != "hash" {
		t.Fatalf("db1 foo type after load = %q, want hash", got)
	}
}

func TestMergeKeySummaries(t *testing.T) {
	prev := []redisx.KeySummary{{Key: "a", Type: "string"}, {Key: "c", Type: "list"}}
	next := []redisx.KeySummary{{Key: "c", Type: "hash"}, {Key: "b", Type: "set"}, {Key: "b", Type: "zset"}}
	got := mergeKeySummaries(prev, next)
	want := []redisx.KeySummary{{Key: "a", Type: "string"}, {Key: "b", Type: "set"}, {Key: "c", Type: "hash"}}
	if len(got) != len(want) {
		t.Fatalf("merged %d keys, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("merged[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
}

// syncFilterNodes reuses the built rows until the filter, scope or key
// list actually changes.
func TestFilterNodesCached(t *testing.T) {
	a := New(nil, func([]redisx.Profile) error { return nil })
	a.curScope = redisx.Scope{ID: "db0\x00"}
	a.filter.Set("user")
	a.setKeys(a.curScope, []redisx.KeySummary{{Key: "user:1", Type: "string"}, {Key: "user:2", Type: "string"}})

	a.syncFilterNodes()
	first := a.filterNodes
	if len(first) != 2 {
		t.Fatalf("filter rows = %d, want 2", len(first))
	}
	a.syncFilterNodes()
	if len(a.filterNodes) != 2 || a.filterNodes[0] != first[0] {
		t.Fatal("filter rows were rebuilt although nothing changed")
	}
	a.setKeys(a.curScope, []redisx.KeySummary{{Key: "user:1", Type: "string"}})
	a.syncFilterNodes()
	if len(a.filterNodes) != 1 {
		t.Fatalf("filter rows after keys change = %d, want 1", len(a.filterNodes))
	}
	if a.filterNodes[0].id != tree.NodeID("db0\x00", "user:1") {
		t.Fatalf("unexpected filter row id %q", a.filterNodes[0].id)
	}
}

// Toggling the theme updates the button's icon and label.
func TestThemeButtonFollowsToggle(t *testing.T) {
	a := New(nil, func([]redisx.Profile) error { return nil })
	tt := ui.NewTester(a.View, 1200, 800)
	defer tt.Close()
	tt.Frame()
	if err := tt.Click("Dark mode"); err != nil {
		t.Fatalf("click dark mode: %v", err)
	}
	tt.Frame()
	if _, ok := tt.Find("Light mode"); !ok {
		t.Fatal("after toggle, Light mode button missing")
	}
}

func TestAboutCheckForUpdates(t *testing.T) {
	a := New(nil, func([]redisx.Profile) error { return nil })
	called := false
	a.SetUpdateChecker(func() { called = true }, "")
	tt := ui.NewTester(a.View, 1200, 800)
	defer tt.Close()
	tt.Frame()
	a.aboutOpen.Set(true)
	tt.Frame()
	if err := tt.Click("Check for updates"); err != nil {
		t.Fatalf("click Check for updates: %v", err)
	}
	if !called {
		t.Fatal("Check for updates did not invoke the update checker")
	}
}

func TestAboutShowsHomebrewNote(t *testing.T) {
	a := New(nil, func([]redisx.Profile) error { return nil })
	const note = "Homebrew install — run: brew upgrade --cask godis"
	a.SetUpdateChecker(nil, note)
	tt := ui.NewTester(a.View, 1200, 800)
	defer tt.Close()
	tt.Frame()
	a.aboutOpen.Set(true)
	tt.Frame()
	if _, ok := tt.Find(note); !ok {
		t.Fatal("Homebrew update note missing from About")
	}
	if _, ok := tt.Find("Check for updates"); ok {
		t.Fatal("Check for updates button should be hidden for Homebrew installs")
	}
}
