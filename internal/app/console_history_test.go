package app

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"godis/internal/redisx"
)

// Console history is saved per connection and restored by a fresh App
// instance, while up/down recall works on the loaded commands.
func TestConsoleHistoryPersists(t *testing.T) {
	addr := startTestRedis(t)
	seedDemo(t, addr)
	path := filepath.Join(t.TempDir(), "cli-history.json")
	p1 := demoProfile(addr)
	p2 := demoProfile(addr)
	p2.ID = "second"
	p2.Name = "Second server"

	start := func(ps []redisx.Profile, profile redisx.Profile) (*App, *ui.Tester) {
		t.Helper()
		a := New(ps, func([]redisx.Profile) error { return nil })
		a.consoleHistPath = path
		tt := ui.NewTester(a.View, 1360, 860)
		tt.Frame()
		if err := tt.Click(profile.Name); err != nil {
			t.Fatal(err)
		}
		pump(t, tt, "connected", func() bool { return a.connected.Peek() })
		pumpIdle(t, tt, a)
		a.consoleOpen.Set(true)
		tt.Frame()
		return a, tt
	}
	run := func(a *App, tt *ui.Tester, cmd string) {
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
	up := func(a *App, tt *ui.Tester) string {
		t.Helper()
		if err := tt.Focus("Redis command"); err != nil {
			t.Fatal(err)
		}
		tt.KeyPress(0, ui.KeyUp)
		tt.Frame()
		return a.consoleInput.Peek()
	}

	a1, tt1 := start([]redisx.Profile{p1}, p1)
	run(a1, tt1, "GET user:1")
	run(a1, tt1, "PING")
	// The debounced save writes the file while the session is still live.
	pump(t, tt1, "history saved", func() bool {
		h, err := redisx.LoadHistoryFrom(path)
		return err == nil && len(h[p1.ID]) == 2
	})
	a1.disconnect()
	tt1.Close()

	// A brand new App on the same file recalls the commands for p1.
	a2, tt2 := start([]redisx.Profile{p1, p2}, p1)
	if got := up(a2, tt2); got != "PING" {
		t.Fatalf("history up = %q, want PING", got)
	}
	tt2.KeyPress(0, ui.KeyUp)
	tt2.Frame()
	if got := a2.consoleInput.Peek(); got != "GET user:1" {
		t.Fatalf("history up again = %q, want GET user:1", got)
	}
	tt2.KeyPress(0, ui.KeyDown)
	tt2.Frame()
	if got := a2.consoleInput.Peek(); got != "PING" {
		t.Fatalf("history down = %q, want PING", got)
	}

	// Switching to another connection gives it its own empty history.
	if err := tt2.Click("Switch connection"); err != nil {
		t.Fatal(err)
	}
	tt2.Frame()
	if err := tt2.Click("Second server"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt2, "switched", func() bool { return a2.activeID.Peek() == p2.ID && a2.connected.Peek() })
	tt2.Frame()
	if len(a2.consoleHist) != 0 {
		t.Fatalf("second connection inherited history: %v", a2.consoleHist)
	}
	a2.consoleOpen.Set(true)
	tt2.Frame()
	run(a2, tt2, "INFO")
	a2.disconnect()

	// p1's history is untouched.
	a3, tt3 := start([]redisx.Profile{p1, p2}, p1)
	defer tt3.Close()
	if got := up(a3, tt3); got != "PING" {
		t.Fatalf("p1 history after switch = %q, want PING", got)
	}
}
