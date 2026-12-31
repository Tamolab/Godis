package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	redis "github.com/redis/go-redis/v9"

	"godis/internal/redisx"
	"godis/internal/tree"
)

func newClient(t *testing.T, addr string, db int) *redis.Client {
	t.Helper()
	c := redis.NewClient(&redis.Options{Addr: addr, DB: db})
	t.Cleanup(func() { _ = c.Close() })
	return c
}

// TestStartupNoticeShownOnce: a warning handed to the app before the
// window exists (a corrupt connections file) shows as a toast when the
// view is built.
func TestStartupNoticeShownOnce(t *testing.T) {
	a := New(nil, func([]redisx.Profile) error { return nil })
	a.SetStartupNotice("cannot parse connections file; backed up to /tmp/connections.json.corrupt-20261224-230000")
	tt := ui.NewTester(a.View, 1360, 860)
	defer tt.Close()
	tt.Frame()
	if !tt.HasText("Connections file backed up") || !tt.HasText("backed up to /tmp/connections.json.corrupt-20261224-230000") {
		t.Fatalf("startup toast missing: %q", tt.Texts())
	}
	if a.startupNotice != "" {
		t.Errorf("startup notice should be cleared after showing")
	}

	// Without a notice no toast is shown.
	b := New(nil, func([]redisx.Profile) error { return nil })
	tt2 := ui.NewTester(b.View, 1360, 860)
	defer tt2.Close()
	tt2.Frame()
	if tt2.HasText("Connections file backed up") {
		t.Errorf("unexpected startup toast: %q", tt2.Texts())
	}
}

func TestWelcomeAndNewConnectionValidation(t *testing.T) {
	var saved [][]redisx.Profile
	a := New(nil, func(ps []redisx.Profile) error {
		saved = append(saved, append([]redisx.Profile(nil), ps...))
		return nil
	})
	tt := ui.NewTester(a.View, 1360, 860)
	defer tt.Close()
	tt.Frame()

	if !tt.HasText("Godis") || !tt.HasText("New connection") {
		t.Fatalf("welcome missing texts: %q", tt.Texts())
	}
	if err := tt.Click("New connection"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Save & connect") {
		t.Fatalf("dialog did not open: %q", tt.Texts())
	}

	// Saving with no address reports the validation error, saves nothing.
	if err := tt.Click("Save & connect"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Enter at least one address (host:port)") {
		t.Errorf("validation error not shown: %q", tt.Texts())
	}
	if len(saved) != 0 || len(a.profiles.Peek()) != 0 {
		t.Errorf("invalid profile saved: %v", a.profiles.Peek())
	}

	// Sentinel without a master name is refused too.
	if err := tt.Click("Sentinel"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Focus("Server address"); err != nil {
		t.Fatal(err)
	}
	tt.Type("127.0.0.1:26379")
	_ = tt.Click("Save & connect")
	tt.Frame()
	if !tt.HasText("Sentinel mode needs a master name") {
		t.Errorf("sentinel validation missing: %q", tt.Texts())
	}

	// Switch to Standalone and fill an unreachable address: probe fails, save works.
	if err := tt.Click("Standalone"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Focus("Connection name"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Test connection")
	if err := tt.Focus("Server address"); err != nil {
		t.Fatal(err)
	}
	tt.KeyPress(ui.Cmd, ui.KeyA)
	tt.Type("127.0.0.1:1")
	if err := tt.Click("Test connection"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, "probe finished", func() bool {
		s := a.dlgProbeText.Peek()
		return s != "" && s != "Connecting…"
	})
	if a.dlgProbeOK.Peek() {
		t.Errorf("probe of 127.0.0.1:1 succeeded? %q", a.dlgProbeText.Peek())
	}
	if err := tt.Click("Save & connect"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, "connect error shown", func() bool { return a.connErr.Peek() != "" })
	tt.Frame()
	if !tt.HasText("Connection failed") {
		t.Errorf("connect error card missing: %q", tt.Texts())
	}
	if len(a.profiles.Peek()) != 1 {
		t.Fatalf("profile not saved: %+v", a.profiles.Peek())
	}
	p := a.profiles.Peek()[0]
	if p.Name != "Test connection" || p.Mode != redisx.ModeStandalone || len(p.Addrs) != 1 || p.Addrs[0] != "127.0.0.1:1" {
		t.Errorf("saved profile = %+v", p)
	}
	if p.Concurrency != redisx.DefaultConcurrency || p.AutoDepth != redisx.DefaultAutoDepth || p.DB != 0 || p.Separator != ":" {
		t.Errorf("defaults wrong: %+v", p)
	}
	if len(saved) == 0 {
		t.Errorf("save callback not called")
	}
	if !a.connecting.Peek() == false {
		t.Errorf("connecting should have ended")
	}
	if a.connected.Peek() {
		t.Errorf("connected should be false")
	}
	// Cancel leaves the failure card and returns to the connection picker.
	if err := tt.Click("Cancel"); err != nil {
		t.Fatalf("click Cancel: %v", err)
	}
	pump(t, tt, "launcher restored", func() bool { return a.connErr.Peek() == "" && a.activeID.Peek() == "" })
	tt.Frame()
	if !tt.HasText("Choose a connection") {
		t.Errorf("launcher missing after cancel: %q", tt.Texts())
	}
}

func TestSessionFlow(t *testing.T) {
	addr := startTestRedis(t)
	seedDemo(t, addr)
	p := demoProfile(addr)

	var savedN int
	a := New([]redisx.Profile{p}, func([]redisx.Profile) error { savedN++; return nil })
	tt := ui.NewTester(a.View, 1360, 860)
	defer tt.Close()
	tt.Frame()

	if err := tt.Click("Local dev"); err != nil {
		t.Fatalf("click profile: %v", err)
	}
	pump(t, tt, "connected", func() bool { return a.connected.Peek() })

	// A connection starts read-only.
	if a.writable.Peek() || !a.conn.IsReadOnly() {
		t.Fatalf("session must start read-only")
	}
	wctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	_, err := a.conn.Delete(wctx, a.scopeByID["db0"], "plain")
	cancel()
	if err == nil {
		t.Fatalf("backend allowed a write while read-only")
	}

	// The tree loads on demand: after connecting only the first layer (the
	// databases) is listed, and nothing is scanned yet.
	pumpIdle(t, tt, a)
	if pr := a.progress.Peek(); pr.Scanned != 0 {
		t.Fatalf("scanned %d nodes before anything was opened", pr.Scanned)
	}
	if len(a.nodes) < 2 || a.nodes["db0\x00"] == nil || a.nodes["db1\x00"] == nil {
		t.Fatalf("nodes after connect = %d, want at least db0 and db1", len(a.nodes))
	}
	if a.nodes["db0\x00"].Kids == nil {
		t.Errorf("db0 should carry an (empty) child list so its expand arrow shows")
	}
	pump(t, tt, "keys loaded", func() bool { return !a.keysLoading.Peek() && len(a.keys.Peek()) > 0 })
	tt.Frame()
	if !tt.HasText("db0") || !tt.HasText("db1") {
		t.Errorf("first layer missing: %q", tt.Texts())
	}

	// The first scope is active for the key list, without selecting a tree row.
	if got := a.curScope.ID; got != "db0" {
		t.Errorf("active scope = %q", got)
	}
	if got := a.selNode.Peek(); got != "" {
		t.Errorf("selected node = %q, want empty on connect", got)
	}
	if got := len(a.keys.Peek()); got != 10 {
		t.Errorf("keys in db0 = %d, want 10", got)
	}

	// Opening db0 scans only its layer: the namespaces under it appear,
	// deeper layers stay untouched.
	expand(t, tt, a, "db0\x00")
	tt.Frame()
	for _, want := range []string{"user", "order"} {
		if !tt.HasText(want) {
			t.Errorf("tree missing %q: %q", want, tt.Texts())
		}
	}
	if a.nodes["db0\x00user:profile:1"] != nil {
		t.Errorf("depth-4 key loaded before its parents were opened")
	}
	if a.nodes["db1\x00"].state.Peek() != tree.StateIdle {
		t.Errorf("db1 should still be idle, got %v", a.nodes["db1\x00"].state.Peek())
	}
	// Opening user lists profile (a namespace) and the keys user:1, user:2.
	expand(t, tt, a, "db0\x00user")
	tt.Frame()
	if !tt.HasText("profile") {
		t.Errorf("user's children missing: %q", tt.Texts())
	}
	if a.nodes["db0\x00user:profile:1"] != nil {
		t.Errorf("user:profile was scanned without being opened")
	}
	// Opening profile lists the depth-4 key leaves.
	expand(t, tt, a, "db0\x00user:profile")
	if n := a.nodes["db0\x00user:profile:1"]; n == nil || !n.isKey || n.depth != 4 {
		t.Errorf("user:profile:1 node = %+v", n)
	}
	if pr := a.progress.Peek(); pr.Scanned != 3 {
		t.Errorf("scanned = %d, want the three opened nodes", pr.Scanned)
	}

	// Pick the hash key from the list and read it.
	clickKey(t, tt, a, "user:profile:1")
	pump(t, tt, "hash loaded", func() bool {
		v := a.val.Peek()
		return v != nil && v.Type == "hash" && len(v.Pairs) == 4
	})
	tt.Frame()
	if !tt.HasText("Alice Chen") || !tt.HasText("Paris") {
		t.Errorf("hash fields not shown: %q", tt.Texts())
	}

	// Read-only: the delete action is disabled and the string is not editable.
	clickKey(t, tt, a, "user:2")
	pump(t, tt, "string loaded", func() bool {
		v := a.val.Peek()
		return v != nil && v.Type == "string" && v.Str == "bob"
	})
	tt.Frame()
	if !tt.HasText("Read-only mode · ") || !tt.HasText("Switch to Writable") {
		t.Errorf("read-only hint missing: %q", tt.Texts())
	}

	// Turning writable asks first; cancel keeps read-only.
	if err := tt.Click("Writable"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.confirmWrite.Peek() {
		t.Fatalf("confirm dialog not asked")
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.writable.Peek() {
		t.Fatalf("cancel should keep read-only")
	}
	if err := tt.Click("Writable"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Enable Writable"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, "writable", func() bool { return a.writable.Peek() })
	if a.conn.IsReadOnly() {
		t.Errorf("conn stayed read-only")
	}

	// Edit the string in place and save it.
	if err := tt.Focus("String value"); err != nil {
		t.Fatal(err)
	}
	tt.KeyPress(ui.Cmd, ui.KeyA)
	tt.Type("bob-updated")
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, "string saved", func() bool {
		v := a.val.Peek()
		return v != nil && v.Str == "bob-updated"
	})
	if got, _ := newClient(t, addr, 0).Get(context.Background(), "user:2").Result(); got != "bob-updated" {
		t.Errorf("redis has %q, want bob-updated", got)
	}

	// Delete a hash field from its row button.
	clickKey(t, tt, a, "user:profile:1")
	pump(t, tt, "hash loaded again", func() bool {
		v := a.val.Peek()
		return v != nil && v.Type == "hash"
	})
	if err := tt.Click("Delete field age"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, "field deleted", func() bool {
		v := a.val.Peek()
		return v != nil && v.Type == "hash" && v.Size == 3
	})
	if n := newClient(t, addr, 0).HExists(context.Background(), "user:profile:1", "age").Val(); n {
		t.Errorf("age field still in redis")
	}

	// TTL popover changes the expiry.
	clickKey(t, tt, a, "user:1")
	pump(t, tt, "user:1 loaded", func() bool {
		v := a.val.Peek()
		return v != nil && v.Key == "user:1" && v.Type == "string"
	})
	if err := tt.Click("Time to live"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Focus("TTL seconds"); err != nil {
		t.Fatal(err)
	}
	tt.Type("600")
	if err := tt.Click("Set TTL"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, "ttl applied", func() bool {
		v := a.val.Peek()
		return v != nil && v.Key == "user:1" && v.TTL > 0 && v.TTL <= 600
	})

	// Delete the key through the confirm alert.
	if err := tt.Click("Delete key"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.deleteOpen.Peek() {
		t.Fatalf("delete alert did not open")
	}
	if err := tt.Click("Delete"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, "key deleted", func() bool { return a.selKey.Peek() == "" })
	if n := newClient(t, addr, 0).Exists(context.Background(), "user:1").Val(); n != 0 {
		t.Errorf("user:1 still in redis")
	}
	found := false
	for _, k := range a.keys.Peek() {
		if k.Key == "user:1" {
			found = true
		}
	}
	if found {
		t.Errorf("deleted key still in the list")
	}

	// A new key from the root's right-click menu lands in redis and in the list.
	if err := tt.RightClick("db0 database"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Add key"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.newKeyOpen.Peek() {
		t.Fatalf("new key dialog not open")
	}
	if err := tt.Focus("New key name"); err != nil {
		t.Fatal(err)
	}
	tt.Type("fresh:1")
	if err := tt.Focus("Key value"); err != nil {
		t.Fatal(err)
	}
	tt.Type("new value")
	if err := tt.Click("Create key"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, "key created", func() bool { return !a.newKeyOpen.Peek() })
	pump(t, tt, "new key listed", func() bool {
		for _, k := range a.keys.Peek() {
			if k.Key == "fresh:1" {
				return true
			}
		}
		return false
	})
	if got, _ := newClient(t, addr, 0).Get(context.Background(), "fresh:1").Result(); got != "new value" {
		t.Errorf("fresh:1 = %q", got)
	}

	// Filter narrows the list.
	if err := tt.Focus("Filter keys"); err != nil {
		t.Fatal(err)
	}
	tt.Type("fresh")
	tt.Frame()
	if a.filter.Peek() != "fresh" {
		t.Errorf("filter = %q", a.filter.Peek())
	}
	if !tt.HasText("fresh:1") {
		t.Errorf("filtered list lost fresh:1")
	}

	// Refresh reloads the tree from scratch.
	if err := tt.Click("Refresh keyspace"); err != nil {
		t.Fatal(err)
	}
	pumpIdle(t, tt, a)
	if pr := a.progress.Peek(); pr.Scanned != 0 || len(a.roots.Peek()) < 2 || len(a.nodes) < 2 || a.nodes["db1\x00"] == nil {
		t.Errorf("refresh should start over with just the first layer: scanned=%d roots=%d nodes=%d", pr.Scanned, len(a.roots.Peek()), len(a.nodes))
	}
	pump(t, tt, "keys reloaded after refresh", func() bool {
		return !a.keysLoading.Peek() && len(a.keys.Peek()) > 0
	})

	// Disconnect clears the workspace.
	if err := tt.Click("Disconnect"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.connected.Peek() {
		t.Fatalf("still connected after disconnect")
	}
	if len(a.roots.Peek()) != 0 {
		t.Errorf("tree not cleared")
	}
	if !tt.HasText("Godis") {
		t.Errorf("welcome not back")
	}
	if savedN != 0 {
		t.Errorf("connecting should not rewrite the profile file")
	}
}

func TestDeleteProfileAndEditDialog(t *testing.T) {
	var saved [][]redisx.Profile
	a := New([]redisx.Profile{
		{ID: "a1", Name: "one", Mode: redisx.ModeStandalone, Addrs: []string{"127.0.0.1:6379"}},
		{ID: "b2", Name: "two", Mode: redisx.ModeCluster, Addrs: []string{"10.0.0.1:7001", "10.0.0.2:7002"}, Concurrency: 9, AutoDepth: 2, Separator: "|"},
	}, func(ps []redisx.Profile) error {
		saved = append(saved, append([]redisx.Profile(nil), ps...))
		return nil
	})
	tt := ui.NewTester(a.View, 1360, 860)
	defer tt.Close()
	tt.Frame()

	// Edit dialog opens prefilled from the profile.
	ps := a.profiles.Peek()
	ps[1].Normalize()
	a.openEditConn(ps[1])
	tt.Frame()
	if !tt.HasText("Edit connection") || !tt.HasText("On connect the tree pre-expands to level 1 (level 1 is databases / shards); deeper levels load when opened. Up to 4 scans run at once.") {
		t.Errorf("edit dialog not prefilled: %q", tt.Texts())
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	// Delete asks first, then removes and saves.
	a.askDeleteProfile(ps[0])
	tt.Frame()
	if !tt.HasText("Delete connection?") {
		t.Errorf("delete alert missing: %q", tt.Texts())
	}
	if err := tt.Click("Delete"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if left := a.profiles.Peek(); len(left) != 1 || left[0].ID != "b2" {
		t.Errorf("profiles after delete = %+v", left)
	}
	if len(saved) == 0 || len(saved[len(saved)-1]) != 1 {
		t.Errorf("delete not saved: %v", saved)
	}
}

func TestFilteredListMemo(t *testing.T) {
	a := New(nil, func([]redisx.Profile) error { return nil })
	a.keys.Set([]redisx.KeySummary{
		{Key: "user:1", Type: "string", TTL: -1},
		{Key: "user:2", Type: "string", TTL: -1},
		{Key: "order:1", Type: "list", TTL: -1},
	})
	a.filter.Set("ord")
	tt := ui.NewTester(a.View, 1360, 860)
	defer tt.Close()
	tt.Frame()
	// Without a connection the workspace is not shown; just check the app
	// state helpers instead.
	if !strings.HasPrefix(relativeKey("user:", "user:1"), "1") {
		t.Errorf("relativeKey broken")
	}
	if got := formatCount(1208, false); got != "1,208" {
		t.Errorf("formatCount = %q", got)
	}
	if got := formatCount(1208, true); got != "≈1,208" {
		t.Errorf("formatCount approx = %q", got)
	}
	if got := fmtTTL(90061); got != "1 day" {
		t.Errorf("fmtTTL = %q", got)
	}
}

// TestTLSFormSwitches: the connection dialog's TLS switches end up in the
// saved profile, and the edit dialog shows them again.
func TestTLSFormSwitches(t *testing.T) {
	var saved [][]redisx.Profile
	a := New(nil, func(ps []redisx.Profile) error {
		saved = append(saved, append([]redisx.Profile(nil), ps...))
		return nil
	})
	tt := ui.NewTester(a.View, 1360, 860)
	defer tt.Close()
	tt.Frame()
	if err := tt.Click("New connection"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("TLS connection") {
		t.Fatalf("TLS switch missing: %q", tt.Texts())
	}
	if tt.HasText("Skip certificate verification") {
		t.Fatalf("skip-verify switch should appear only after TLS is on")
	}
	if err := tt.Focus("Server address"); err != nil {
		t.Fatal(err)
	}
	tt.Type("redis.example.com:6380")
	if err := tt.Click("TLS connection"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Skip certificate verification") {
		t.Fatalf("skip-verify switch missing after TLS is on: %q", tt.Texts())
	}
	if err := tt.Click("Skip certificate verification"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Save & connect"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, "saved", func() bool { return len(a.profiles.Peek()) == 1 })
	p := a.profiles.Peek()[0]
	if !p.TLS || !p.TLSSkipVerify {
		t.Fatalf("saved profile TLS flags = %+v", p)
	}
	if len(saved) == 0 || !saved[len(saved)-1][0].TLS {
		t.Errorf("TLS flags not saved: %v", saved)
	}

	// Editing shows the switches on again; turning TLS off drops the skip.
	a.dlgOpen.Set(false)
	tt.Frame()
	a.openEditConn(p)
	tt.Frame()
	if !tt.HasText("Edit connection") || !tt.HasText("Skip certificate verification") {
		t.Fatalf("edit dialog should show TLS on: %q", tt.Texts())
	}
	if err := tt.Click("TLS connection"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Save & connect"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, "edited", func() bool {
		ps := a.profiles.Peek()
		return len(ps) == 1 && !ps[0].TLS && !ps[0].TLSSkipVerify
	})
	if err := tt.Click("Cancel"); err == nil {
		tt.Frame()
	}
	// Leave the (failing) connect attempt: disconnect so the test ends clean.
	a.disconnect()
	tt.Frame()
}

// TestTitleBarConnectionSwitcher: clicking the connection name in the
// title bar shows configured connections plus a New connection row, and
// choosing one switches the active session.
func TestTitleBarConnectionSwitcher(t *testing.T) {
	addr := startTestRedis(t)
	seedDemo(t, addr)
	p1 := demoProfile(addr)
	p2 := demoProfile(addr)
	p2.ID = "second"
	p2.Name = "Second server"

	a := New([]redisx.Profile{p1, p2}, func([]redisx.Profile) error { return nil })
	tt := ui.NewTester(a.View, 1360, 860)
	defer tt.Close()
	tt.Frame()
	if err := tt.Click("Local dev"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, "connected", func() bool { return a.connected.Peek() })
	pumpIdle(t, tt, a)
	tt.Frame()

	if err := tt.Click("Switch connection"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.connSwitchOpen.Peek() || !tt.HasText("Local dev") || !tt.HasText("Second server") || !tt.HasText("New connection") {
		t.Fatalf("connection switcher missing entries: %q", tt.Texts())
	}
	if err := tt.Click("Second server"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, "switched", func() bool { return a.activeID.Peek() == p2.ID && a.connected.Peek() })
	tt.Frame()
	if a.connSwitchOpen.Peek() {
		t.Error("switcher should close after choosing a connection")
	}

	if err := tt.Click("Switch connection"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("New connection"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.dlgOpen.Peek() {
		t.Fatal("New connection row should open the connection dialog")
	}
}

// Every row in the top-right "More actions" popover must be wired to a real
// action, including the About dialog at the bottom of the menu.
func TestMoreMenuActions(t *testing.T) {
	a, tt, _ := connectDemo(t)
	defer tt.Close()

	openMenu := func() {
		t.Helper()
		if err := tt.Click("More actions"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if !a.moreOpen.Peek() {
			t.Fatal("more menu did not open")
		}
	}

	openMenu()
	for _, label := range []string{
		"Import JSON", "Export JSON", "Connect to another server",
		"Reconnect", "About Godis",
	} {
		if !tt.HasText(label) {
			t.Errorf("more menu missing %q: %q", label, tt.Texts())
		}
	}

	if err := tt.Click("About Godis"); err != nil {
		t.Fatalf("click About Godis: %v", err)
	}
	tt.Frame()
	if !a.aboutOpen.Peek() || a.moreOpen.Peek() {
		t.Fatalf("About Godis should open the About dialog and close the menu (about=%v menu=%v)",
			a.aboutOpen.Peek(), a.moreOpen.Peek())
	}
	a.aboutOpen.Set(false)
	tt.Frame()

	openMenu()
	if err := tt.Click("Export JSON"); err != nil {
		t.Fatalf("click Export JSON via menu: %v", err)
	}
	tt.Frame()
	if !a.exportOpen.Peek() || a.moreOpen.Peek() {
		t.Fatal("Export JSON should open the export dialog and close the menu")
	}
	a.exportOpen.Set(false)
	tt.Frame()

	openMenu()
	if err := tt.Click("Import JSON"); err != nil {
		t.Fatalf("click Import JSON via menu: %v", err)
	}
	tt.Frame()
	if !a.importOpen.Peek() || a.moreOpen.Peek() {
		t.Fatal("Import JSON should open the import dialog and close the menu")
	}
	a.importOpen.Set(false)
	tt.Frame()

	openMenu()
	if err := tt.Click("Connect to another server"); err != nil {
		t.Fatalf("click Connect to another server via menu: %v", err)
	}
	tt.Frame()
	if !a.dlgOpen.Peek() || a.moreOpen.Peek() {
		t.Fatal("Connect to another server should open the connection dialog and close the menu")
	}
	a.dlgOpen.Set(false)
	tt.Frame()

	gen := a.activeGen
	openMenu()
	if err := tt.Click("Reconnect"); err != nil {
		t.Fatalf("click Reconnect via menu: %v", err)
	}
	pump(t, tt, "reconnected", func() bool {
		return a.activeGen > gen && a.connected.Peek()
	})
	if a.moreOpen.Peek() {
		t.Fatal("Reconnect should close the menu")
	}
}
