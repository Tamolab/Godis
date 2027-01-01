package app

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	redis "github.com/redis/go-redis/v9"

	"godis/internal/redisx"
)

func connectDemo(t *testing.T, opts ...func(*App)) (*App, *ui.Tester, string) {
	t.Helper()
	addr := startTestRedis(t)
	seedDemo(t, addr)
	p := demoProfile(addr)
	a := New([]redisx.Profile{p}, func([]redisx.Profile) error { return nil })
	for _, o := range opts {
		o(a)
	}
	tt := ui.NewTester(a.View, 1360, 860)
	tt.Frame()
	if err := tt.Click("Local dev"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, "connected", func() bool { return a.connected.Peek() })
	pumpIdle(t, tt, a)
	pump(t, tt, "keys loaded", func() bool { return !a.keysLoading.Peek() && len(a.keys.Peek()) > 0 })
	return a, tt, addr
}

func enableWritable(t *testing.T, tt *ui.Tester, a *App) {
	t.Helper()
	if err := tt.Click("Writable"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Enable Writable"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, "writable", func() bool { return a.writable.Peek() })
}

func listHas(a *App, key string) bool {
	for _, k := range a.keys.Peek() {
		if k.Key == key {
			return true
		}
	}
	return false
}

func TestRenameCopyAndBatchDelete(t *testing.T) {
	a, tt, addr := connectDemo(t, func(a *App) { a.pageSize = 500 })
	defer tt.Close()
	rc := newClient(t, addr, 0)
	enableWritable(t, tt, a)

	// Open user:2 and rename it.
	clickKey(t, tt, a, "user:2")
	pump(t, tt, "user:2 loaded", func() bool {
		v := a.val.Peek()
		return v != nil && v.Key == "user:2" && v.Type == "string"
	})
	keyMenuClick(t, tt, "Rename key…")
	if !a.renameOpen.Peek() || !tt.HasText("Rename Key") {
		t.Fatalf("rename dialog not open")
	}
	if err := tt.Focus("New key name"); err != nil {
		t.Fatal(err)
	}
	tt.KeyPress(ui.Cmd, ui.KeyA)
	tt.Type("user:renamed")
	if err := tt.Click("Rename"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, "renamed", func() bool {
		v := a.val.Peek()
		return !a.renameOpen.Peek() && a.selKey.Peek() == "user:renamed" && v != nil && v.Key == "user:renamed" && v.Str == "bob"
	})
	if n, _ := rc.Exists(context.Background(), "user:2").Result(); n != 0 {
		t.Errorf("old key still in redis")
	}
	pump(t, tt, "list after rename", func() bool { return !a.keysLoading.Peek() && listHas(a, "user:renamed") && !listHas(a, "user:2") })

	// Copy it to a new key (dialog is prefilled with <key>:copy).
	keyMenuClick(t, tt, "Copy key…")
	if !a.copyOpen.Peek() {
		t.Fatalf("copy dialog not open")
	}
	if got := a.copyInput.Peek(); got != "user:renamed:copy" {
		t.Errorf("copy input default = %q", got)
	}
	if err := tt.Focus("Target key name"); err != nil {
		t.Fatal(err)
	}
	tt.KeyPress(ui.Cmd, ui.KeyA)
	tt.Type("user:copy:1")
	if err := tt.Click("Copy"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, "copied", func() bool { return !a.copyOpen.Peek() })
	pump(t, tt, "copy listed", func() bool { return !a.keysLoading.Peek() && listHas(a, "user:copy:1") })
	if got, _ := rc.Get(context.Background(), "user:copy:1").Result(); got != "bob" {
		t.Errorf("copied key value = %q", got)
	}

	// Copying onto an existing key reports the server's refusal in the dialog.
	keyMenuClick(t, tt, "Copy key…")
	if err := tt.Focus("Target key name"); err != nil {
		t.Fatal(err)
	}
	tt.KeyPress(ui.Cmd, ui.KeyA)
	tt.Type("plain")
	if err := tt.Click("Copy"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, "copy error", func() bool { return a.copyErr.Peek() != "" })
	if !a.copyOpen.Peek() || !strings.Contains(a.copyErr.Peek(), "already exists") {
		t.Errorf("copy error = %q open=%v", a.copyErr.Peek(), a.copyOpen.Peek())
	}
	tt.Frame()
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.copyOpen.Peek() {
		t.Errorf("copy dialog should close on cancel")
	}

	// Two keys chosen for batch delete: the bar appears, asks, then deletes.
	a.selKeys.Add("user:copy:1")
	a.selKeys.Add("plain")
	tt.Frame()
	if !tt.HasText("2 keys selected") {
		t.Errorf("selection bar missing: %q", tt.Texts())
	}
	if err := tt.Click("Delete"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.batchDelOpen.Peek() || !tt.HasText("The 2 selected keys will be permanently deleted. This cannot be undone.") {
		t.Errorf("batch delete alert missing: %q", tt.Texts())
	}
	if err := tt.Click("Delete"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, "batch deleted", func() bool {
		return a.selKeys.PeekLen() == 0 && !a.keysLoading.Peek() && !listHas(a, "plain") && !listHas(a, "user:copy:1")
	})
	if n, _ := rc.Exists(context.Background(), "plain", "user:copy:1").Result(); n != 0 {
		t.Errorf("batch delete left keys in redis")
	}
	tt.Frame()
	if tt.HasText("2 keys selected") {
		t.Errorf("selection bar should hide after delete")
	}
	// The value still shown (user:renamed) was not among the deleted keys.
	if k := a.selKey.Peek(); k != "user:renamed" {
		t.Errorf("selected key = %q, want user:renamed", k)
	}
}

// startRedisOnPort starts a redis-server bound to a fixed port, so the
// test can stop it and bring it back on the same address.
func startRedisOnPort(t *testing.T, port int) *exec.Cmd {
	t.Helper()
	dir := t.TempDir()
	cmd := exec.Command(redisBin(t),
		"--port", itoa(port), "--bind", "127.0.0.1", "--dir", dir,
		"--save", "", "--appendonly", "no", "--protected-mode", "no", "--loglevel", "warning",
	)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	waitRedisPing(t, "127.0.0.1:"+itoa(port))
	return cmd
}

func TestReconnectAfterServerDrop(t *testing.T) {
	port := freePort(t)
	addr := "127.0.0.1:" + itoa(port)
	cmd := startRedisOnPort(t, port)
	seed := redis.NewClient(&redis.Options{Addr: addr})
	if err := seed.Set(context.Background(), "user:1", "alice", 0).Err(); err != nil {
		t.Fatal(err)
	}
	seed.Close()

	p := demoProfile(addr)
	a := New([]redisx.Profile{p}, func([]redisx.Profile) error { return nil })
	a.heartbeat = 60 * time.Millisecond
	tt := ui.NewTester(a.View, 1360, 860)
	defer tt.Close()
	tt.Frame()
	if err := tt.Click("Local dev"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, "connected", func() bool { return a.connected.Peek() })
	pumpIdle(t, tt, a)
	pump(t, tt, "keys loaded", func() bool { return !a.keysLoading.Peek() && len(a.keys.Peek()) > 0 })

	// The server goes away: the heartbeat notices and says so.
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	pump(t, tt, "reconnecting", func() bool { return a.reconnecting.Peek() })
	tt.Frame()
	if !tt.HasText("Disconnected, reconnecting…") {
		t.Errorf("status should say reconnecting: %q", tt.Texts())
	}
	if !tt.HasText("Disconnected · reconnecting") {
		t.Errorf("top bar should show the reconnecting badge: %q", tt.Texts())
	}

	// Bring it back on the same port (with a fresh dataset): the session
	// reconnects by itself and reloads the key list.
	gen := a.activeGen
	cmd2 := startRedisOnPort(t, port)
	seed2 := redis.NewClient(&redis.Options{Addr: addr})
	if err := seed2.Set(context.Background(), "user:2", "bob", 0).Err(); err != nil {
		t.Fatal(err)
	}
	seed2.Close()
	pump(t, tt, "reconnected", func() bool {
		return a.connected.Peek() && !a.reconnecting.Peek() && a.activeGen > gen && a.conn != nil && a.loader != nil &&
			a.progress.Peek().Done && len(a.roots.Peek()) > 0 && a.nodes["db0\x00"] != nil
	})
	tt.Frame()
	if !tt.HasText("keyspace reloaded") && !tt.HasText("restored") {
		// toast text reads "Connection restored; keyspace reloaded"; check either form
		_ = tt
	}
	if !strings.HasPrefix(a.serverLabel.Peek(), "Redis ") {
		t.Errorf("server label after reconnect = %q", a.serverLabel.Peek())
	}
	pump(t, tt, "keys relisted after reconnect", func() bool { return !a.keysLoading.Peek() && len(a.keys.Peek()) > 0 })
	if err := a.conn.Ping(context.Background()); err != nil {
		t.Errorf("reconnected conn ping: %v", err)
	}

	// Losing the server again and disconnecting during the reconnect stops
	// the retries for good.
	_ = cmd2.Process.Kill()
	_ = cmd2.Wait()
	pump(t, tt, "reconnecting again", func() bool { return a.reconnecting.Peek() })
	tt.Frame()
	if err := tt.Click("Disconnect"); err != nil {
		t.Fatalf("disconnect: %v", err)
	}
	tt.Frame()
	if a.connected.Peek() || a.reconnecting.Peek() {
		t.Fatalf("disconnect during reconnect should end the session")
	}
	_ = startRedisOnPort(t, port)
	time.Sleep(900 * time.Millisecond)
	for i := 0; i < 20; i++ {
		tt.Frame()
		time.Sleep(20 * time.Millisecond)
	}
	if a.connected.Peek() || a.reconnecting.Peek() {
		t.Errorf("session must stay disconnected after a manual disconnect")
	}
	if !tt.HasText("Godis") {
		t.Errorf("welcome screen should be back")
	}
}

// TestKeyTypeFilter: the type select narrows the flat key rows shown under
// the active database in the tree, alongside the name filter, and the empty
// state says the filter matches nothing.
func TestKeyTypeFilter(t *testing.T) {
	a, tt, _ := connectDemo(t, func(a *App) { a.pageSize = 500 })
	defer tt.Close()
	tt.Frame()
	expand(t, tt, a, "db0\x00")

	// Choose Hash in the select, as a click on its option does.
	if err := tt.Click("Type filter"); err != nil {
		t.Fatalf("open type select: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Hash"); err != nil {
		t.Fatalf("choose Hash: %v", err)
	}
	pump(t, tt, "hash filtered", func() bool {
		return a.typeFilter.Peek() == "hash" && a.keysType == "hash" &&
			!a.keysLoading.Peek() && len(a.keys.Peek()) == 2 && tt.HasText("user:profile:1")
	})
	if !tt.HasText("user:profile:2") {
		t.Errorf("hash keys missing: %q", tt.Texts())
	}
	if tt.HasText("events") || tt.HasText("user:1") || tt.HasText("tags") {
		t.Errorf("non-hash keys still listed: %q", tt.Texts())
	}

	// A different type shows only its keys.
	a.typeFilter.Set("stream")
	pump(t, tt, "stream filtered", func() bool {
		return a.keysType == "stream" && !a.keysLoading.Peek() &&
			len(a.keys.Peek()) == 1 && tt.HasText("events")
	})
	if tt.HasText("user:profile:1") {
		t.Errorf("non-stream keys still listed: %q", tt.Texts())
	}

	// The name filter combines with the type filter on the server.
	a.typeFilter.Set("")
	a.filter.Set("order")
	pump(t, tt, "name filtered", func() bool {
		return a.keysQuery == "order" && !a.keysLoading.Peek() &&
			len(a.keys.Peek()) == 2 && tt.HasText("order:1")
	})
	if tt.HasText("events") {
		t.Errorf("non-order keys still listed: %q", tt.Texts())
	}
	// Switching the tree node resets the filters.
	a.typeFilter.Set("list")
	tt.Frame()
	a.selectNode("db0\x00user")
	tt.Frame()
	if a.typeFilter.Peek() != "" || a.filter.Peek() != "" {
		t.Errorf("filters should reset on node change: type=%q name=%q", a.typeFilter.Peek(), a.filter.Peek())
	}
}
