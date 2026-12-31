package app

import (
	"context"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"godis/internal/redisx"
)

func TestQueuePopoverAndConcurrency(t *testing.T) {
	addr := startTestRedis(t)
	seedDemo(t, addr)
	p := demoProfile(addr)
	var saved [][]redisx.Profile
	a := New([]redisx.Profile{p}, func(ps []redisx.Profile) error {
		saved = append(saved, append([]redisx.Profile(nil), ps...))
		return nil
	})
	tt := ui.NewTester(a.View, 1360, 860)
	defer tt.Close()
	tt.Frame()
	if err := tt.Click("Local dev"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, "connected", func() bool { return a.connected.Peek() })
	pumpIdle(t, tt, a)
	pump(t, tt, "keys loaded", func() bool { return !a.keysLoading.Peek() && len(a.keys.Peek()) > 0 })
	// Opening db0 scans it on demand; the popover then reports that scan.
	expand(t, tt, a, "db0\x00")
	pump(t, tt, "queue idle after opening", func() bool { return a.progress.Peek().Done && a.queue.Peek().Scanned == 1 })

	// The status bar anchor opens the loading queue popover.
	if err := tt.Click("Background Load Queue"); err != nil {
		t.Fatalf("click status anchor: %v", err)
	}
	tt.Frame()
	if !a.queueOpen.Peek() {
		t.Fatalf("queue popover did not open")
	}
	if !tt.HasText("Background Load Queue") {
		t.Errorf("popover title missing: %q", tt.Texts())
	}
	// Done state: the popover says so and shows the count and concurrency.
	q := a.queue.Peek()
	if q.Concurrency != 2 || !q.Done || q.Scanned != 1 {
		t.Errorf("queue after load = %+v", q)
	}
	if !tt.HasText("No background jobs right now") ||
		!tt.HasText(func() string {
			return itoa(q.Scanned) + " scans done · 2 workers"
		}()) {
		t.Errorf("popover done text missing: %q", tt.Texts())
	}

	// Changing the concurrency signal (what the stepper writes) is applied
	// live to the loader and remembered on the profile; the save is
	// debounced, so it lands a moment after the change.
	a.concFlow.Set(3)
	pump(t, tt, "concurrency applied", func() bool { return a.loader != nil && a.loader.Concurrency() == 3 })
	pump(t, tt, "queue shows new concurrency", func() bool { return a.queue.Peek().Concurrency == 3 })
	if got := a.profiles.Peek()[0].Concurrency; got != 3 {
		t.Errorf("profile concurrency = %d, want 3", got)
	}
	pump(t, tt, "concurrency saved", func() bool {
		return len(saved) > 0 && saved[len(saved)-1][0].Concurrency == 3
	})
	// A refresh rebuilds the loader with the new limit too.
	a.refreshTree()
	pumpIdle(t, tt, a)
	if pr := a.progress.Peek(); pr.Scanned != 0 {
		t.Errorf("a refresh starts lazy again, scanned = %d", pr.Scanned)
	}
	if a.loader.Concurrency() != 3 {
		t.Errorf("rebuilt loader concurrency = %d, want 3", a.loader.Concurrency())
	}
	// A drag fires several changes in a row: they coalesce into one save
	// carrying the last value.
	n := len(saved)
	a.concFlow.Set(1)
	tt.Frame()
	a.concFlow.Set(2)
	tt.Frame()
	a.concFlow.Set(4)
	tt.Frame()
	pump(t, tt, "last concurrency saved", func() bool {
		return len(saved) > n && saved[len(saved)-1][0].Concurrency == 4
	})
	if len(saved) != n+1 {
		t.Errorf("a stepper drag saved %d times, want 1", len(saved)-n)
	}
	if got := a.profiles.Peek()[0].Concurrency; got != 4 {
		t.Errorf("profile concurrency after drag = %d, want 4", got)
	}
	// Close the popover.
	a.queueOpen.Set(false)
	tt.Frame()
}

func TestConsoleFlow(t *testing.T) {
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

	// Open the console from the top bar.
	if err := tt.Click("Command Console"); err != nil {
		t.Fatalf("open console: %v", err)
	}
	tt.Frame()
	if !a.consoleOpen.Peek() {
		t.Fatalf("console dialog did not open")
	}
	if !tt.HasText("Read-only · read commands only") {
		t.Errorf("read-only badge missing: %q", tt.Texts())
	}

	run := func(cmd string) {
		t.Helper()
		if err := tt.Focus("Redis command"); err != nil {
			t.Fatalf("focus console input: %v", err)
		}
		if a.consoleInput.Peek() != "" {
			tt.KeyPress(ui.Cmd, ui.KeyA)
		}
		tt.Type(cmd)
		before := len(a.consoleOut.Peek())
		tt.KeyPress(0, ui.KeyEnter)
		pump(t, tt, "console reply for "+cmd, func() bool {
			return !a.consoleBusy.Peek() && len(a.consoleOut.Peek()) > before
		})
	}
	last := func() consoleEntry {
		es := a.consoleOut.Peek()
		return es[len(es)-1]
	}

	run("GET user:1")
	if e := last(); e.Err || e.Out != "alice" || e.Cmd != "GET user:1" {
		t.Errorf("GET reply = %+v", e)
	}
	run("HGETALL user:profile:1")
	if e := last(); e.Err || !strings.Contains(e.Out, "name") || !strings.Contains(e.Out, "Paris") {
		t.Errorf("HGETALL reply = %+v", e)
	}
	// Writes are refused read-only, and the message says so.
	run("SET console:1 hello")
	if e := last(); !e.Err || !strings.Contains(e.Out, "Read-only") {
		t.Errorf("write in read-only = %+v", e)
	}
	// Missing key prints (nil).
	run("GET nope:1")
	if e := last(); e.Err || e.Out != "(nil)" {
		t.Errorf("GET nope = %+v", e)
	}
	// Unclosed quote is a parse error in the output, nothing sent.
	run(`GET "unclosed`)
	if e := last(); !e.Err || !strings.Contains(e.Out, "Cannot parse command") {
		t.Errorf("parse error = %+v", e)
	}
	// Up arrow recalls the previous command.
	if err := tt.Focus("Redis command"); err != nil {
		t.Fatal(err)
	}
	tt.KeyPress(0, ui.KeyUp)
	tt.Frame()
	if got := a.consoleInput.Peek(); got != `GET "unclosed` {
		t.Errorf("history up = %q", got)
	}

	// Close, open writes, reopen: the console badge is gone and SET works.
	a.consoleOpen.Set(false)
	tt.Frame()
	if err := tt.Click("Writable"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Enable Writable"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, "writable", func() bool { return a.writable.Peek() })
	if err := tt.Click("Command Console"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("Read-only · read commands only") {
		t.Errorf("read-only badge still shown when writable")
	}
	run("SET console:1 hello")
	if e := last(); e.Err || e.Out != "OK" {
		t.Errorf("SET writable = %+v", e)
	}
	if e := last(); e.Cmd != "SET console:1 hello" {
		t.Errorf("entry cmd = %q", e.Cmd)
	}
	run("SELECT 1")
	if e := last(); !e.Err || !strings.Contains(e.Out, "SELECT is not available") {
		t.Errorf("SELECT should be blocked: %+v", e)
	}
	// The write landed in redis.
	cc := newClient(t, addr, 0)
	if got, _ := cc.Get(context.Background(), "console:1").Result(); got != "hello" {
		t.Errorf("console:1 = %q, want hello", got)
	}
	// Disconnect clears the console output and history.
	a.consoleOpen.Set(false)
	a.disconnect()
	tt.Frame()
	if len(a.consoleOut.Peek()) != 0 || len(a.consoleHist) != 0 || a.consoleInput.Peek() != "" {
		t.Errorf("console not cleared on disconnect")
	}
}

func TestKeyPagingLoadMore(t *testing.T) {
	addr := startTestRedis(t)
	seedDemo(t, addr) // 10 keys in db0
	p := demoProfile(addr)
	a := New([]redisx.Profile{p}, func([]redisx.Profile) error { return nil })
	a.pageSize = 4
	tt := ui.NewTester(a.View, 1360, 860)
	defer tt.Close()
	tt.Frame()
	if err := tt.Click("Local dev"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, "connected", func() bool { return a.connected.Peek() })
	pumpIdle(t, tt, a)
	pump(t, tt, "first page", func() bool { return !a.keysLoading.Peek() && len(a.keys.Peek()) > 0 })
	if got := len(a.keys.Peek()); got != 4 {
		t.Fatalf("first page = %d keys, want 4", got)
	}
	if !a.keysMore.Peek() {
		t.Fatalf("more should be true after a truncated page")
	}
	// The redesigned tree loads namespaces on demand instead of showing a
	// "Load more" button in a separate key list; the key loader itself
	// still pages in increments of pageSize.
	a.loadMoreKeys()
	pump(t, tt, "second page", func() bool { return !a.keysLoading.Peek() && len(a.keys.Peek()) == 8 })
	if !a.keysMore.Peek() {
		t.Errorf("more should still be true at 8 of 10")
	}
	a.loadMoreKeys()
	pump(t, tt, "last page", func() bool { return !a.keysLoading.Peek() && len(a.keys.Peek()) == 10 })
	tt.Frame()
	if a.keysMore.Peek() {
		t.Errorf("more should be false once everything is loaded")
	}
	// Selecting another node starts at the first page again.
	expand(t, tt, a, "db0\x00")
	expand(t, tt, a, "db0\x00user")
	a.selectNode("db0\x00user")
	pump(t, tt, "user keys", func() bool { return !a.keysLoading.Peek() && a.keysPrefix.Peek() == "user:" })
	if got := len(a.keys.Peek()); got > 4 {
		t.Errorf("new selection should page from %d, got %d", a.pageSize, got)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}
