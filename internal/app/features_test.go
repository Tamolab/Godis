package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"godis/internal/redisx"
)

// TestLauncherBackgroundDragsWindow checks that the white area around the
// connection picker moves the window, while cards and buttons still click.
func TestLauncherBackgroundDragsWindow(t *testing.T) {
	addr := startTestRedis(t)
	p := demoProfile(addr)
	a := New([]redisx.Profile{p}, func([]redisx.Profile) error { return nil })
	tt := ui.NewTester(a.View, 1360, 860)
	defer tt.Close()
	tt.Frame()

	for _, pt := range []ui.Point{{X: 30, Y: 200}, {X: 1300, Y: 200}, {X: 680, Y: 120}} {
		if !tt.DragRegionAt(pt) {
			t.Errorf("launcher background %v should drag the window", pt)
		}
	}
	card, ok := tt.Find("Local dev")
	if !ok {
		t.Fatal("connection card not found")
	}
	if tt.DragRegionAt(card.Center()) {
		t.Error("connection card must not drag the window")
	}
	btn, ok := tt.Find("New connection")
	if !ok {
		t.Fatal("New connection button not found")
	}
	if tt.DragRegionAt(btn.Center()) {
		t.Error("button must not drag the window")
	}
	if err := tt.Click("Local dev"); err != nil {
		t.Fatalf("click connection card: %v", err)
	}
	pump(t, tt, "connected", func() bool { return a.connected.Peek() })
	tt.Frame()
	if tt.DragRegionAt(ui.Point{X: 30, Y: 200}) {
		t.Error("connected workspace background should not drag the window")
	}
}

func TestSearchModeUI(t *testing.T) {
	a, tt, _ := connectDemo(t)
	defer tt.Close()

	if !tt.HasText("Literal") {
		t.Errorf("search mode trigger missing: %q", tt.Texts())
	}
	// Switching to Glob via the selector shows the chosen mode.
	if err := tt.Click("Search mode"); err != nil {
		t.Fatalf("open search mode: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Glob"); err != nil {
		t.Fatalf("choose Glob: %v", err)
	}
	tt.Frame()
	if a.searchMode.Peek() != redisx.SearchGlob || !tt.HasText("Glob") {
		t.Errorf("search mode = %q texts = %q", a.searchMode.Peek(), tt.Texts())
	}

	a.filter.Set("user:*")
	pump(t, tt, "glob results", func() bool {
		return !a.keysLoading.Peek() && a.keysErr.Peek() == "" && a.keysQuery == "user:*" &&
			a.keysMode == redisx.SearchGlob && len(a.keys.Peek()) == 4
	})

	// Switch to Regex and check an expression and an invalid pattern.
	a.searchMode.Set(redisx.SearchRegex)
	a.filter.Set(`^user:[0-9]+$`)
	pump(t, tt, "regex results", func() bool {
		return !a.keysLoading.Peek() && a.keysErr.Peek() == "" && a.keysMode == redisx.SearchRegex && len(a.keys.Peek()) == 2
	})
	a.filter.Set("[")
	pump(t, tt, "regex error", func() bool { return a.keysErr.Peek() != "" && !a.keysLoading.Peek() })
	tt.Frame()
	if !strings.Contains(a.keysErr.Peek(), "invalid regular expression") || !tt.HasText("invalid regular expression") {
		t.Errorf("regex error not shown: %q", a.keysErr.Peek())
	}

	// Literal escapes glob characters again.
	a.searchMode.Set(redisx.SearchLiteral)
	a.filter.Set("a*b")
	pump(t, tt, "literal results", func() bool {
		return !a.keysLoading.Peek() && a.keysErr.Peek() == "" && a.keysMode == redisx.SearchLiteral
	})
	if a.keysErr.Peek() != "" {
		t.Fatalf("literal error: %s", a.keysErr.Peek())
	}
}

// TestLeafKeyClickShowsValue guards against a click handler on an inner
// row stealing the pointer press from the tree's row selection.
func TestLeafKeyClickShowsValue(t *testing.T) {
	a, tt, _ := connectDemo(t)
	defer tt.Close()
	expand(t, tt, a, "db0\x00")
	expand(t, tt, a, "db0\x00user")

	// Clicking anywhere on an expandable row toggles it.
	if err := tt.Click("user"); err != nil {
		t.Fatalf("click user namespace: %v", err)
	}
	if a.open.PeekHas("db0\x00user") {
		t.Error("clicking namespace row should collapse it")
	}
	if err := tt.Click("user"); err != nil {
		t.Fatalf("click user namespace again: %v", err)
	}
	if !a.open.PeekHas("db0\x00user") {
		t.Error("clicking namespace row again should expand it")
	}

	if err := tt.Click("user:1"); err != nil {
		t.Fatalf("click user:1: %v", err)
	}
	pump(t, tt, "user:1 value", func() bool {
		v := a.val.Peek()
		return v != nil && v.Key == "user:1" && v.Str == "alice"
	})

	// Cmd-click adds keys from the same or another scope without breaking
	// the inspector's value display.
	tt.HoldModifiers(ui.Cmd)
	if err := tt.Click("user:2"); err != nil {
		t.Fatalf("cmd-click user:2: %v", err)
	}
	tt.HoldModifiers(0)
	tt.Frame()
	pump(t, tt, "user:2 value", func() bool {
		v := a.val.Peek()
		return v != nil && v.Key == "user:2" && v.Str == "bob"
	})
	if a.selKeys.Len() != 2 || !tt.HasText("2 keys selected") {
		t.Errorf("cmd-click selection = %v texts = %q", a.selKeys.PeekKeys(), tt.Texts())
	}

	// A plain click clears multi-selection and shows that key's value.
	if err := tt.Click("user:1"); err != nil {
		t.Fatalf("click user:1: %v", err)
	}
	pump(t, tt, "user:1 value again", func() bool {
		v := a.val.Peek()
		return v != nil && v.Key == "user:1" && a.selKeys.Len() == 1 &&
			a.selKeys.PeekHas(selKeyID("db0", "user:1"))
	})
}

func TestClickKeyNameCopiesIt(t *testing.T) {
	a, tt, _ := connectDemo(t)
	defer tt.Close()
	clickKey(t, tt, a, "user:1")
	pump(t, tt, "user:1 value", func() bool {
		v := a.val.Peek()
		return v != nil && v.Key == "user:1"
	})
	tt.SetClipboard("old")
	if err := tt.Click("Copy key name"); err != nil {
		t.Fatalf("click inspector key name: %v", err)
	}
	tt.Frame()
	if got := tt.Clipboard(); got != "user:1" {
		t.Errorf("clipboard = %q, want user:1", got)
	}
	if !tt.HasText("Key name copied") {
		t.Errorf("copy toast missing: %q", tt.Texts())
	}
}

func TestSelKeyIDEncoding(t *testing.T) {
	cases := []keyRef{
		{ScopeID: "db0", Key: "user:1"},
		{ScopeID: "db12", Key: "a:b:c"},
		{ScopeID: "127.0.0.1:7001", Key: "db0:user:1"},
		{ScopeID: "", Key: ":\x00special"},
	}
	for _, want := range cases {
		id := selKeyID(want.ScopeID, want.Key)
		got, ok := parseSelKeyID(id)
		if !ok || got != want {
			t.Errorf("parseSelKeyID(%q) = %+v, %v; want %+v", id, got, ok, want)
		}
	}
	if _, ok := parseSelKeyID("plain"); ok {
		t.Error("bare key should not parse as an encoded ID")
	}
}

func TestCrossNodeMultiSelectAndDelete(t *testing.T) {
	a, tt, addr := connectDemo(t)
	defer tt.Close()
	enableWritable(t, tt, a)
	rc := newClient(t, addr, 0)
	rc1 := newClient(t, addr, 1)

	// Cmd-click two keys in different scopes.
	expand(t, tt, a, "db0\x00")
	expand(t, tt, a, "db1\x00")
	expand(t, tt, a, "db0\x00user")
	expand(t, tt, a, "db1\x00session")
	n0 := a.nodes["db0\x00user:1"]
	n1 := a.nodes["db1\x00session:abc"]
	if n0 == nil || n1 == nil {
		t.Fatalf("missing nodes: db0/user:1=%v db1/session:abc=%v", n0, n1)
	}
	a.clickKeyRow(n0, ui.Cmd)
	a.clickKeyRow(n1, ui.Cmd)
	tt.Frame()
	if a.selKeys.Len() != 2 || !tt.HasText("2 keys selected") {
		t.Fatalf("cross-node selection = %v texts = %q", a.selKeys.PeekKeys(), tt.Texts())
	}
	// Toggling one off leaves the other selected.
	a.clickKeyRow(n0, ui.Cmd)
	if a.selKeys.Len() != 1 || a.selKeys.PeekHas(selKeyID("db1", "session:abc")) == false {
		t.Fatalf("toggle off failed: %v", a.selKeys.PeekKeys())
	}
	a.clickKeyRow(n0, ui.Cmd)

	// Switching scope and reloading keys must not drop selections from db1.
	a.selectNode("db1\x00")
	pump(t, tt, "db1 keys loaded", func() bool {
		return !a.keysLoading.Peek() && listHas(a, "session:abc")
	})
	if a.selKeys.Len() != 2 {
		t.Fatalf("selection lost on scope switch: %v", a.selKeys.PeekKeys())
	}
	tt.Frame()
	if err := tt.Click("Copy"); err != nil {
		t.Fatalf("copy names: %v", err)
	}

	if err := tt.Click("Delete"); err != nil {
		t.Fatalf("delete selected: %v", err)
	}
	tt.Frame()
	if !a.batchDelOpen.Peek() || !tt.HasText("The 2 selected keys will be permanently deleted. This cannot be undone.") {
		t.Fatalf("batch delete alert missing: %q", tt.Texts())
	}
	if err := tt.Click("Delete"); err != nil {
		t.Fatalf("confirm delete: %v", err)
	}
	pump(t, tt, "cross-node delete", func() bool {
		return a.selKeys.PeekLen() == 0 && !a.keysLoading.Peek()
	})
	if n, _ := rc.Exists(t.Context(), "user:1").Result(); n != 0 {
		t.Error("db0 user:1 was not deleted")
	}
	if n, _ := rc1.Exists(t.Context(), "session:abc").Result(); n != 0 {
		t.Error("db1 session:abc was not deleted")
	}
	if n, _ := rc1.Exists(t.Context(), "session:def").Result(); n != 1 {
		t.Error("db1 session:def should be untouched")
	}
}

func TestExportKeyMenuAndFile(t *testing.T) {
	a, tt, _ := connectDemo(t)
	defer tt.Close()
	clickKey(t, tt, a, "user:profile:1")
	pump(t, tt, "hash value", func() bool {
		v := a.val.Peek()
		return v != nil && v.Key == "user:profile:1" && v.Type == "hash"
	})
	if err := tt.Click("More key actions"); err != nil {
		t.Fatalf("open key menu: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Export key…") {
		t.Fatalf("Export key… missing from key menu: %q", tt.Texts())
	}
	tt.KeyPress(0, ui.KeyEscape)
	tt.Frame()

	path := filepath.Join(t.TempDir(), exportKeyFilename("user:profile:1"))
	if path != filepath.Join(filepath.Dir(path), "godis-user_profile_1.json") {
		t.Errorf("export filename = %q", filepath.Base(path))
	}
	a.exportKeyTo(path, a.curScope, "user:profile:1")
	pump(t, tt, "export written", func() bool {
		_, err := os.Stat(path)
		return err == nil
	})
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var ex redisx.KeyExport
	if err := json.Unmarshal(data, &ex); err != nil {
		t.Fatalf("invalid export JSON: %v", err)
	}
	if ex.Format != "godis-key-export" || ex.Key != "user:profile:1" || ex.Type != "hash" || ex.Scope != "db0" {
		t.Errorf("export metadata = %+v", ex)
	}
	m, ok := ex.Value.(map[string]any)
	if !ok || m["name"] != "Alice Chen" || m["role"] != "admin" {
		t.Errorf("export value = %+v", ex.Value)
	}
	if st, err := os.Stat(path); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("export file mode = %v, err = %v", st.Mode().Perm(), err)
	}
}
