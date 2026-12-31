package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"godis/internal/redisx"
	"godis/internal/tree"
)

// TestTreeExpandsByKeyboard: with the lazy default the tree has only the
// first layer; moving into a node with the Right arrow (or a click on its
// arrow) loads its children on demand.
func TestTreeExpandsByKeyboard(t *testing.T) {
	addr := startTestRedis(t)
	seedDemo(t, addr)
	p := demoProfile(addr)
	a := New([]redisx.Profile{p}, func([]redisx.Profile) error { return nil })
	tt := ui.NewTester(a.View, 1360, 860)
	defer tt.Close()
	tt.Frame()
	if err := tt.Click("Local dev"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, "connected", func() bool { return a.connected.Peek() })
	pumpIdle(t, tt, a)
	tt.Frame()

	// The tree starts with the database list; nothing is selected and
	// db0 has not been scanned yet.
	if got := a.selNode.Peek(); got != "" {
		t.Fatalf("selected = %q, want none", got)
	}
	if a.nodes["db0\x00"].state.Peek() != tree.StateIdle {
		t.Fatalf("db0 should be idle before opening")
	}
	if err := tt.Focus("Keyspace tree"); err != nil {
		t.Fatalf("focus tree: %v", err)
	}
	// Down selects db0, then Right scans it.
	tt.KeyPress(0, ui.KeyDown)
	tt.Frame()
	if got := a.selNode.Peek(); got != "db0\x00" {
		t.Fatalf("selected = %q, want db0", got)
	}
	tt.KeyPress(0, ui.KeyRight)
	pump(t, tt, "db0 children after Right arrow", func() bool {
		n := a.nodes["db0\x00"]
		return n != nil && n.state.Peek() == tree.StateLoaded && len(n.Kids) > 0 && a.progress.Peek().Done
	})
	tt.Frame()
	parent := a.nodes["db0\x00"]
	if a.nodes["db0\x00"].state.Peek() != tree.StateLoaded {
		t.Fatalf("db0 after arrow: %v", parent.state.Peek())
	}
	if a.progress.Peek().Scanned != 1 {
		t.Errorf("scanned = %d, want only db0", a.progress.Peek().Scanned)
	}
	// Down moves to the first child (order / user …): still closed, idle.
	tt.KeyPress(0, ui.KeyDown)
	tt.Frame()
	sel := a.selNode.Peek()
	if sel == "db0\x00" || a.nodes[sel] == nil || a.nodes[sel].depth != 2 {
		t.Fatalf("selection after Down = %q, want a depth-2 child", sel)
	}
	if a.nodes[sel].state.Peek() != tree.StateIdle || len(a.nodes[sel].Kids) != 0 {
		t.Fatalf("child %q loaded before being opened", sel)
	}
	// Right on the child loads its layer too.
	tt.KeyPress(0, ui.KeyRight)
	pump(t, tt, "child children after Right arrow", func() bool {
		n := a.nodes[sel]
		return n != nil && n.state.Peek() == tree.StateLoaded && len(n.Kids) > 0 && a.progress.Peek().Done
	})
	if a.nodes["db1\x00"].state.Peek() != tree.StateIdle {
		t.Errorf("db1 must stay idle")
	}
}

// TestTreeRowTogglesAndContextMenu: database rows start at the root of
// the tree, toggle on a full-row click, and carry the right-click Add key
// menu; deeper trunks toggle the same way.
func TestTreeRowTogglesAndContextMenu(t *testing.T) {
	a, tt, _ := connectDemo(t)
	defer tt.Close()
	tt.Frame()
	if a.open.Has("db0\x00") {
		t.Fatal("db0 should start collapsed")
	}
	if err := tt.Click("db0"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.open.Has("db0\x00") {
		t.Fatal("clicking db0 row should expand it")
	}
	if err := tt.Click("db0"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.open.Has("db0\x00") {
		t.Fatal("clicking db0 row again should collapse it")
	}
	// Right-click on a database row opens the Add key menu.
	if err := tt.RightClick("db0 database"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.dbMenuSignal == nil || !tt.HasText("Add key") {
		t.Fatalf("db context menu missing: %q", tt.Texts())
	}
	tt.KeyPress(0, ui.KeyEscape)
	tt.Frame()
	// Key rows do not have the database context menu.
	if err := tt.RightClick("user"); err == nil {
		tt.Frame()
		if a.dbMenuSignal != nil {
			t.Fatal("namespace row should not open the db context menu")
		}
	}
	// Repeated right-clicks must show exactly one Add key menu.
	for i := 1; i <= 4; i++ {
		if err := tt.RightClick("db0 database"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if a.dbMenuSignal == nil {
			t.Fatalf("right-click %d did not open the menu", i)
		}
		n := 0
		for _, s := range tt.Texts() {
			if s == "Add key" {
				n++
			}
		}
		if n != 1 {
			t.Fatalf("right-click %d: %d Add key menus, want 1", i, n)
		}
		tt.KeyPress(0, ui.KeyEscape)
		tt.Frame()
	}
	// Right-clicking another db while a menu is open replaces it.
	if err := tt.RightClick("db0 database"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if r, ok := tt.Find("db1 database"); ok {
		tt.RightClickAt(ui.Point{X: r.X + 30, Y: r.Y + r.H/2})
	} else {
		t.Fatal("db1 row not found")
	}
	tt.Frame()
	n := 0
	for _, s := range tt.Texts() {
		if s == "Add key" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("right-click on another db: %d Add key menus, want 1", n)
	}
}
