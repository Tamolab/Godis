package app

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	redis "github.com/redis/go-redis/v9"

	"godis/internal/redisx"
	"godis/internal/tree"
)

func seedDemo(t *testing.T, addr string) {
	t.Helper()
	ctx := context.Background()
	c := redis.NewClient(&redis.Options{Addr: addr})
	defer c.Close()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	// The fake Redis used for local rendering pre-seeds the same demo
	// dataset; clear it first so every test starts from an identical state.
	must(c.Del(ctx, "user:1", "user:2", "user:profile:1", "user:profile:2",
		"order:1", "order:item:9", "tags", "board", "plain", "events").Err())
	must(c.Set(ctx, "user:1", "alice", 0).Err())
	must(c.Set(ctx, "user:2", "bob", 0).Err())
	must(c.HSet(ctx, "user:profile:1", "name", "Alice Chen", "age", "30", "city", "Paris", "role", "admin").Err())
	must(c.HSet(ctx, "user:profile:2", "name", "Bob Li", "age", "26", "city", "Shanghai").Err())
	must(c.RPush(ctx, "order:1", "book", "lamp", "desk").Err())
	must(c.RPush(ctx, "order:item:9", "qty=2", "price=19.9").Err())
	must(c.SAdd(ctx, "tags", "red", "blue", "green").Err())
	must(c.ZAdd(ctx, "board", redis.Z{Score: 3.5, Member: "alice"}, redis.Z{Score: 1, Member: "bob"}, redis.Z{Score: 9.25, Member: "carol"}).Err())
	must(c.Set(ctx, "plain", "hello godis", 0).Err())
	must(c.Expire(ctx, "plain", 3*time.Hour).Err())
	must(c.XAdd(ctx, &redis.XAddArgs{Stream: "events", Values: map[string]any{"type": "login", "user": "alice"}}).Err())
	must(c.XAdd(ctx, &redis.XAddArgs{Stream: "events", Values: map[string]any{"type": "logout", "user": "alice"}}).Err())

	// db1 holds its own small set of keys.
	c1 := redis.NewClient(&redis.Options{Addr: addr, DB: 1})
	defer c1.Close()
	must(c1.Del(ctx, "session:abc", "session:def").Err())
	must(c1.Set(ctx, "session:abc", "1", 0).Err())
	must(c1.Set(ctx, "session:def", "2", 0).Err())
}

func demoProfile(addr string) redisx.Profile {
	p := redisx.Profile{Name: "Local dev", Env: "Local", Mode: redisx.ModeAuto, Addrs: []string{addr}}
	p.Normalize()
	return p
}

// selectKey picks a key in the tree by its full name, the way a click on a
// leaf row does.
func selectKey(t *testing.T, tt *ui.Tester, a *App, key string) {
	t.Helper()
	a.selectNode(tree.NodeID(a.curScope.ID, key))
	tt.Frame()
}

// TestShots renders the main screens to PNGs for visual review
// (GODIS_SHOTS=dir). It needs a redis-server.
func TestShots(t *testing.T) {
	dir := os.Getenv("GODIS_SHOTS")
	if dir == "" {
		t.Skip("set GODIS_SHOTS to a directory to render screenshots")
	}
	addr := startTestRedis(t)
	seedDemo(t, addr)
	p := demoProfile(addr)

	a := New([]redisx.Profile{p}, func([]redisx.Profile) error { return nil })
	tt := ui.NewTester(a.View, 1440, 900)
	defer tt.Close()
	tt.Frame()
	savePNG(t, tt.Image(), dir+"/01-launcher.png")

	if err := tt.Click("Local dev"); err != nil {
		t.Fatalf("click profile: %v", err)
	}
	pump(t, tt, "connected", func() bool { return a.connected.Peek() })
	pumpIdle(t, tt, a)
	pump(t, tt, "keys loaded", func() bool { return !a.keysLoading.Peek() && len(a.keys.Peek()) > 0 })
	tt.Frame()
	savePNG(t, tt.Image(), dir+"/02-workspace.png")
	// Type filter dropdown with the selected item underlined.
	if err := tt.Click("Type filter"); err != nil {
		t.Fatalf("click type filter: %v", err)
	}
	tt.Frame()
	savePNG(t, tt.Image(), dir+"/02b-typefilter.png")
	tt.KeyPress(0, ui.KeyEscape)
	tt.Frame()
	// Title-bar connection switcher.
	if err := tt.Click("Switch connection"); err != nil {
		t.Fatalf("click connection switcher: %v", err)
	}
	tt.Frame()
	savePNG(t, tt.Image(), dir+"/02c-connswitch.png")
	tt.KeyPress(0, ui.KeyEscape)
	tt.Frame()
	// Open a few nodes by hand, as a user would: the tree loads on demand.
	expand(t, tt, a, "db0\x00")
	expand(t, tt, a, "db0\x00user")
	expand(t, tt, a, "db0\x00user:profile")
	tt.Frame()

	// A hash key.
	selectKey(t, tt, a, "user:profile:1")
	pump(t, tt, "value loaded", func() bool { v := a.val.Peek(); return v != nil && v.Type == "hash" })
	tt.Frame()
	savePNG(t, tt.Image(), dir+"/03-collection.png")

	// A string key.
	selectKey(t, tt, a, "user:2")
	pump(t, tt, "string value", func() bool { v := a.val.Peek(); return v != nil && v.Type == "string" })
	tt.Frame()
	savePNG(t, tt.Image(), dir+"/04-string-readonly.png")

	// Ask for writable mode: the confirm shows, then the string becomes editable.
	if err := tt.Click("Writable"); err != nil {
		t.Fatalf("click readonly pill: %v", err)
	}
	tt.Frame()
	savePNG(t, tt.Image(), dir+"/05-confirm-write.png")
	if err := tt.Click("Enable Writable"); err != nil {
		t.Fatalf("click enable: %v", err)
	}
	pump(t, tt, "writable", func() bool { return a.writable.Peek() })
	tt.Frame()
	savePNG(t, tt.Image(), dir+"/06-string-writable.png")

	// Type into the value field and save.
	if err := tt.Focus("String value"); err != nil {
		t.Fatalf("focus value: %v", err)
	}
	tt.KeyPress(ui.Cmd, ui.KeyA)
	tt.Type("bob-updated")
	if err := tt.Click("Save"); err != nil {
		t.Fatalf("click save: %v", err)
	}
	pump(t, tt, "saved", func() bool {
		v := a.val.Peek()
		return v != nil && v.Str == "bob-updated"
	})
	tt.Frame()
	savePNG(t, tt.Image(), dir+"/07-string-saved.png")

	// A list key.
	expand(t, tt, a, "db0\x00order")
	selectKey(t, tt, a, "order:1")
	pump(t, tt, "list value", func() bool { v := a.val.Peek(); return v != nil && v.Type == "list" })
	tt.Frame()
	savePNG(t, tt.Image(), dir+"/08-list.png")

	// A stream key, with its XADD / XDEL editor (writable mode).
	selectKey(t, tt, a, "events")
	pump(t, tt, "stream value", func() bool { v := a.val.Peek(); return v != nil && v.Type == "stream" })
	tt.Frame()
	savePNG(t, tt.Image(), dir+"/08-stream.png")

	// Multi-selection bar.
	a.selKeys.Add(selKeyID("db0", "board"))
	a.selKeys.Add(selKeyID("db0", "tags"))
	a.selKeys.Add(selKeyID("db0", "plain"))
	tt.Frame()
	savePNG(t, tt.Image(), dir+"/08-multiselect.png")
	a.selKeys.Clear()
	tt.Frame()

	// Loading queue card.
	a.queueOpen.Set(true)
	tt.Frame()
	savePNG(t, tt.Image(), dir+"/09-queue.png")
	a.queueOpen.Set(false)
	tt.Frame()

	// CLI drawer with a couple of replies.
	if err := tt.Click("Command Console"); err != nil {
		t.Fatalf("open console: %v", err)
	}
	tt.Frame()
	consoleRun := func(cmd string) {
		t.Helper()
		if err := tt.Focus("Redis command"); err != nil {
			t.Fatal(err)
		}
		if a.consoleInput.Peek() != "" {
			tt.KeyPress(ui.Cmd, ui.KeyA)
		}
		tt.Type(cmd)
		before := len(a.consoleOut.Peek())
		tt.KeyPress(0, ui.KeyEnter)
		pump(t, tt, "console reply "+cmd, func() bool {
			return !a.consoleBusy.Peek() && len(a.consoleOut.Peek()) > before
		})
	}
	consoleRun("GET user:1")
	consoleRun("HGETALL user:profile:1")
	consoleRun("SET console:demo 1")
	tt.Frame()
	savePNG(t, tt.Image(), dir+"/10-cli.png")
	a.consoleOpen.Set(false)
	tt.Frame()

	// Key actions menu (including Export key…).
	if err := tt.Click("More key actions"); err != nil {
		t.Fatalf("open key menu: %v", err)
	}
	tt.Frame()
	savePNG(t, tt.Image(), dir+"/10d-keymenu.png")
	tt.KeyPress(0, ui.KeyEscape)
	tt.Frame()

	// Root context menu and New key dialog.
	if err := tt.RightClick("db0 database"); err != nil {
		t.Fatalf("right-click db0: %v", err)
	}
	tt.Frame()
	savePNG(t, tt.Image(), dir+"/10b-dbmenu.png")
	if a.dbMenuSignal != nil {
		a.dbMenuSignal.Set(false)
	}
	tt.Frame()
	a.moreOpen.Set(true)
	tt.Frame()
	savePNG(t, tt.Image(), dir+"/10c-moremenu.png")
	a.moreOpen.Set(false)
	tt.Frame()
	if err := tt.RightClick("db0 database"); err != nil {
		t.Fatalf("right-click db0 again: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Add key"); err != nil {
		t.Fatalf("click new key: %v", err)
	}
	tt.Frame()
	savePNG(t, tt.Image(), dir+"/11-newkey.png")
	tt.KeyPress(0, ui.KeyEscape)
	tt.Frame()

	// Rename dialog.
	a.askRename()
	tt.Frame()
	savePNG(t, tt.Image(), dir+"/11-rename.png")
	a.renameOpen.Set(false)
	tt.Frame()

	// Connection dialog: edit the profile.
	a.openEditConn(p)
	tt.Frame()
	savePNG(t, tt.Image(), dir+"/12-connect-dialog.png")

	// The same dialog with TLS and an SSH tunnel turned on.
	full := p
	full.TLS = true
	full.TLSCAFile = "/etc/ssl/ca.pem"
	full.SSH = true
	full.SSHHost = "jump.example.com:22"
	full.SSHUser = "ubuntu"
	full.SSHKeyFile = "~/.ssh/id_ed25519"
	a.dlgOpen.Set(false)
	tt.Frame()
	a.openEditConn(full)
	tt.Frame()
	savePNG(t, tt.Image(), dir+"/13-connect-tls-ssh.png")

	// About dialog.
	a.dlgOpen.Set(false)
	a.aboutOpen.Set(true)
	tt.Frame()
	savePNG(t, tt.Image(), dir+"/15-about.png")

	// Support / donation dialog.
	a.aboutOpen.Set(false)
	a.donateOpen.Set(true)
	tt.Frame()
	savePNG(t, tt.Image(), dir+"/16-donate.png")
	a.donateOpen.Set(false)

	// Dark theme overview.
	a.toggleTheme()
	tt.Frame()
	savePNG(t, tt.Image(), dir+"/14-dark.png")
}
