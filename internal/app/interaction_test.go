package app

import (
	"context"
	"fmt"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"godis/internal/redisx"
)

// A list element can be deleted from its row, in the middle or at either
// end, and the value pane reloads to the shorter list.
func TestListDeleteElement(t *testing.T) {
	a, tt, addr := connectDemo(t, func(a *App) { a.pageSize = 500 })
	defer tt.Close()
	enableWritable(t, tt, a)
	rc := newClient(t, addr, 0)
	ctx := context.Background()

	// Add one more item so the middle, last and first deletions all act on
	// a non-empty list, leaving a single item for the final removal.
	if err := rc.RPush(ctx, "order:1", "extra").Err(); err != nil {
		t.Fatal(err)
	}
	initial, err := rc.LRange(ctx, "order:1", 0, -1).Result()
	if err != nil || len(initial) < 4 {
		t.Fatalf("seed list = %v, %v", initial, err)
	}
	clickKey(t, tt, a, "order:1")
	pump(t, tt, "list loaded", func() bool {
		v := a.val.Peek()
		return v != nil && v.Key == "order:1" && v.Type == "list" && len(v.Pairs) == len(initial)
	})
	tt.Frame()

	// Delete the second element by its row button: the rest keeps its order.
	if err := tt.Click("Delete item 1"); err != nil {
		t.Fatalf("click delete row: %v", err)
	}
	want := append(append([]string(nil), initial[:1]...), initial[2:]...)
	pump(t, tt, "middle element deleted", func() bool {
		v := a.val.Peek()
		return v != nil && v.Key == "order:1" && v.Type == "list" && len(v.Pairs) == len(want)
	})
	if got, err := rc.LRange(ctx, "order:1", 0, -1).Result(); err != nil || strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("list after deleting index 1 = %v, %v; want %v", got, err, want)
	}

	// Delete the last element (RPOP path).
	last := len(want) - 1
	tt.Frame()
	if err := tt.Click(fmt.Sprintf("Delete item %d", last)); err != nil {
		t.Fatalf("click delete last: %v", err)
	}
	want = want[:last]
	pump(t, tt, "last element deleted", func() bool {
		v := a.val.Peek()
		return v != nil && v.Type == "list" && len(v.Pairs) == len(want)
	})
	if got, _ := rc.LRange(ctx, "order:1", 0, -1).Result(); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("list after deleting last = %v, want %v", got, want)
	}

	// Delete the first element (LPOP path).
	tt.Frame()
	if err := tt.Click("Delete item 0"); err != nil {
		t.Fatalf("click delete first: %v", err)
	}
	want = want[1:]
	pump(t, tt, "first element deleted", func() bool {
		v := a.val.Peek()
		return v != nil && v.Type == "list" && len(v.Pairs) == len(want)
	})
	if got, _ := rc.LRange(ctx, "order:1", 0, -1).Result(); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("list after deleting first = %v, want %v", got, want)
	}

	// Deleting the only element removes the key itself.
	for len(want) > 1 {
		tt.Frame()
		if err := tt.Click("Delete item 0"); err != nil {
			t.Fatalf("click delete: %v", err)
		}
		want = want[1:]
		pump(t, tt, "element deleted", func() bool {
			v := a.val.Peek()
			return v != nil && v.Type == "list" && len(v.Pairs) == len(want)
		})
	}
	tt.Frame()
	if err := tt.Click("Delete item 0"); err != nil {
		t.Fatalf("click delete only: %v", err)
	}
	pump(t, tt, "list emptied", func() bool {
		return !a.valLoading.Peek() && a.val.Peek() == nil
	})
	if n, _ := rc.Exists(ctx, "order:1").Result(); n != 0 {
		t.Errorf("order:1 still exists after deleting its last element")
	}

	// In read-only mode the row delete buttons are gone.
	clickKey(t, tt, a, "order:item:9")
	pump(t, tt, "other list loaded", func() bool {
		v := a.val.Peek()
		return v != nil && v.Key == "order:item:9" && v.Type == "list" && len(v.Pairs) > 0
	})
	if err := tt.Click("Writable"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if _, ok := tt.Find("Delete item 0"); ok {
		t.Errorf("row delete button shown in read-only mode")
	}
}

// Reloading the same collection keeps its scroll position; choosing
// another key starts at the top.
func TestValuePaneKeepsScrollOnReload(t *testing.T) {
	a, tt, addr := connectDemo(t, func(a *App) { a.pageSize = 500 })
	defer tt.Close()
	rc := newClient(t, addr, 0)
	ctx := context.Background()
	for i := 0; i < 120; i++ {
		if err := rc.RPush(ctx, "order:1", fmt.Sprintf("extra-%03d", i)).Err(); err != nil {
			t.Fatal(err)
		}
	}
	clickKey(t, tt, a, "order:1")
	wantN, err := rc.LLen(ctx, "order:1").Result()
	if err != nil || wantN < 120 {
		t.Fatalf("llen = %d, %v", wantN, err)
	}
	pump(t, tt, "long list loaded", func() bool {
		v := a.val.Peek()
		return v != nil && v.Key == "order:1" && v.Type == "list" && int64(len(v.Pairs)) == wantN
	})
	// Collections page their batches; load all of them before testing scroll.
	a.entryLoaded.Set(int(wantN))
	tt.Frame()
	tt.Frame()

	// Scroll down inside the value pane.
	tt.Scroll(ui.Point{X: 1050, Y: 500}, 0, 600)
	tt.Frame()
	before := a.valScroll.Y()
	if before <= 0 {
		t.Fatalf("value pane did not scroll: y=%v", before)
	}

	// Reload the value: the body is rebuilt, the scroll offset stays.
	v0 := a.valVersion.Peek()
	if err := tt.Click("Reload value"); err != nil {
		t.Fatalf("click reload: %v", err)
	}
	pump(t, tt, "value reloaded", func() bool {
		v := a.val.Peek()
		return a.valVersion.Peek() > v0 && !a.valLoading.Peek() && v != nil && int64(len(v.Pairs)) == wantN
	})
	tt.Frame()
	tt.Frame()
	after := a.valScroll.Y()
	if after < before-10 || after > before+10 {
		t.Errorf("scroll offset after reload = %v, want about %v", after, before)
	}

	// Switching to another key and back starts at the top.
	clickKey(t, tt, a, "user:1")
	pump(t, tt, "string loaded", func() bool {
		v := a.val.Peek()
		return v != nil && v.Key == "user:1" && v.Type == "string"
	})
	clickKey(t, tt, a, "order:1")
	pump(t, tt, "list loaded again", func() bool {
		v := a.val.Peek()
		return v != nil && v.Key == "order:1" && v.Type == "list" && int64(len(v.Pairs)) == wantN
	})
	tt.Frame()
	tt.Frame()
	if y := a.valScroll.Y(); y != 0 {
		t.Errorf("scroll offset after switching keys = %v, want 0", y)
	}
}

// Dragging the explorer divider saves the width after the drag settles,
// and the next window starts with it.
func TestLayoutPersistedAcrossSessions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "layout.json")
	addr := startTestRedis(t)
	seedDemo(t, addr)
	a := New([]redisx.Profile{demoProfile(addr)}, func([]redisx.Profile) error { return nil })
	a.SetLayoutSaver(func(l redisx.Layout) error { return redisx.SaveLayoutTo(path, l) })
	tt := ui.NewTester(a.View, 1440, 900)
	defer tt.Close()
	tt.Frame()
	if err := tt.Click("Local dev"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, "connected", func() bool { return a.connected.Peek() })

	// Drag the explorer divider wider.
	tt.Drag(ui.Point{X: 340, Y: 400}, ui.Point{X: 424, Y: 400})
	tt.Frame()
	side := a.sideWidth.Peek()
	if side < 410 || side > 430 {
		t.Fatalf("sidebar width after drag = %v, want about 424", side)
	}

	// The save is debounced: wait for the file to hold the new width.
	pump(t, tt, "layout saved", func() bool {
		l, err := redisx.LoadLayoutFrom(path)
		return err == nil && l.SideWidth == side
	})

	// A new window loads what was saved.
	saved, err := redisx.LoadLayoutFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	b := New(nil, func([]redisx.Profile) error { return nil })
	b.SetLayout(saved)
	tt2 := ui.NewTester(b.View, 1440, 900)
	defer tt2.Close()
	tt2.Frame()
	if b.sideWidth.Peek() != side {
		t.Errorf("restored width = %v, want %v", b.sideWidth.Peek(), side)
	}

	// Out-of-range values are clamped and zero keeps the default.
	b.SetLayout(redisx.Layout{SideWidth: 999})
	if b.sideWidth.Peek() != 440 {
		t.Errorf("clamped width = %v, want 440", b.sideWidth.Peek())
	}
	b.SetLayout(redisx.Layout{SideWidth: 10})
	if b.sideWidth.Peek() != 260 {
		t.Errorf("small sidebar width = %v, want 260", b.sideWidth.Peek())
	}
	c := New(nil, func([]redisx.Profile) error { return nil })
	c.SetLayout(redisx.Layout{})
	if c.sideWidth.Peek() != 340 {
		t.Errorf("zero layout changed default: %v", c.sideWidth.Peek())
	}
}

// The name and type filters search the whole database on the server, not
// just the page of keys already loaded.
func TestFilterSearchesWholeDatabase(t *testing.T) {
	a, tt, _ := connectDemo(t, func(a *App) { a.pageSize = 2 })
	defer tt.Close()
	if listHas(a, "order:1") {
		t.Fatalf("order:1 should not be in the first 2-key page: %v", a.keys.Peek())
	}

	if err := tt.Focus("Filter keys"); err != nil {
		t.Fatal(err)
	}
	tt.Type("order")
	pump(t, tt, "name filter pushed to server", func() bool {
		return a.keysQuery == "order" && !a.keysLoading.Peek() && listHas(a, "order:1") && listHas(a, "order:item:9")
	})
	for _, k := range a.keys.Peek() {
		if !strings.Contains(k.Key, "order") {
			t.Errorf("non-matching key %q in filtered result", k.Key)
		}
	}

	// The type filter reaches the server the same way and covers the
	// whole database: both hashes show up even though the page held 2 keys.
	a.filter.Set("")
	a.typeFilter.Set("hash")
	pump(t, tt, "type filter pushed to server", func() bool {
		return a.keysType == "hash" && !a.keysLoading.Peek() && len(a.keys.Peek()) == 2 &&
			listHas(a, "user:profile:1") && listHas(a, "user:profile:2")
	})
	for _, k := range a.keys.Peek() {
		if k.Type != "hash" {
			t.Errorf("non-hash key %q in hash-filtered result", k.Key)
		}
	}

	// A filter matching nothing shows the empty state, not "no keys in
	// this scope".
	a.typeFilter.Set("")
	a.filter.Set("zzz-no-such-key")
	pump(t, tt, "empty filter result", func() bool {
		return a.keysQuery == "zzz-no-such-key" && !a.keysLoading.Peek() && len(a.keys.Peek()) == 0
	})
	tt.Frame()
	if !tt.HasText("No matching keys") {
		t.Errorf("empty filter state missing: %q", tt.Texts())
	}
}

// Deleting a key takes its node out of the tree and lowers the counts
// above it without a full refresh.
func TestDeleteKeyUpdatesTree(t *testing.T) {
	a, tt, _ := connectDemo(t, func(a *App) { a.pageSize = 500 })
	defer tt.Close()
	enableWritable(t, tt, a)
	expand(t, tt, a, "db0\x00")
	expand(t, tt, a, "db0\x00user")

	if a.nodes["db0\x00user:1"] == nil {
		t.Fatalf("user:1 node missing after expanding its namespace")
	}
	if got := a.nodes["db0\x00user"].count.Peek(); got != "4" {
		t.Fatalf("user count before delete = %q, want 4", got)
	}

	clickKey(t, tt, a, "user:1")
	pump(t, tt, "user:1 loaded", func() bool {
		v := a.val.Peek()
		return v != nil && v.Key == "user:1"
	})
	if err := tt.Click("Delete key"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Delete"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, "key deleted from tree", func() bool {
		return a.selKey.Peek() == "" && a.nodes["db0\x00user:1"] == nil
	})
	if got := a.nodes["db0\x00user"].count.Peek(); got != "3" {
		t.Errorf("user count after delete = %q, want 3", got)
	}
	if listHas(a, "user:1") {
		t.Errorf("deleted key still in the key list")
	}
	tt.Frame()
	if _, ok := tt.Find("user:1"); ok {
		t.Errorf("deleted key still shown in the list")
	}
}

var _ = time.Second

// Clicking another connection while one attempt is still in flight
// interrupts it: the second connection comes up and the late answer of
// the first is dropped.
func TestSwitchConnectionWhileConnecting(t *testing.T) {
	addr := startTestRedis(t)
	// A server that accepts TCP and never answers: the first attempt hangs
	// in its handshake until it is replaced.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	var mu sync.Mutex
	var held []net.Conn
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			held = append(held, c)
			mu.Unlock()
		}
	}()
	defer func() {
		_ = ln.Close()
		mu.Lock()
		defer mu.Unlock()
		for _, c := range held {
			c.Close()
		}
	}()

	slow := redisx.Profile{Name: "Stuck connection", Mode: redisx.ModeStandalone, Addrs: []string{ln.Addr().String()}}
	slow.Normalize()
	good := demoProfile(addr)
	good.Name = "Working connection"
	a := New([]redisx.Profile{slow, good}, func([]redisx.Profile) error { return nil })
	tt := ui.NewTester(a.View, 1360, 860)
	defer tt.Close()
	tt.Frame()

	if err := tt.Click("Stuck connection"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, "first attempt in flight", func() bool { return a.connecting.Peek() })

	if err := tt.Click("Working connection"); err != nil {
		t.Fatalf("click second connection while connecting: %v", err)
	}
	pump(t, tt, "second connection up", func() bool {
		return a.connected.Peek() && a.nameLabel.Peek() == "Working connection"
	})
	if a.connecting.Peek() {
		t.Errorf("still connecting after the second connection came up")
	}
	tt.Frame()
	if !tt.HasText("Working connection") {
		t.Errorf("second connection not shown")
	}
}
