package app

import (
	"context"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	redis "github.com/redis/go-redis/v9"

	"godis/internal/redisx"
)

// A probe that was already in flight must not overwrite the answer of a
// newer one when it comes back late.
func TestProbeResultIgnoresStale(t *testing.T) {
	a := New(nil, func([]redisx.Profile) error { return nil })

	a.probeSeq = 2
	a.probeResult(1, true, "old result")
	if a.dlgProbeText.Peek() != "" || a.dlgProbeOK.Peek() {
		t.Fatalf("stale probe result shown: %q ok=%v", a.dlgProbeText.Peek(), a.dlgProbeOK.Peek())
	}
	a.probeResult(2, true, "connected")
	if a.dlgProbeText.Peek() != "connected" || !a.dlgProbeOK.Peek() {
		t.Fatalf("current probe result = %q ok=%v", a.dlgProbeText.Peek(), a.dlgProbeOK.Peek())
	}

	// A new attempt resets the hint; the previous attempt's late failure
	// is dropped, the new one's result shows.
	a.dlgProbeText.Set("Connecting…")
	a.dlgProbeOK.Set(false)
	a.probeSeq++
	a.probeResult(2, false, "failure")
	if a.dlgProbeText.Peek() != "Connecting…" || a.dlgProbeOK.Peek() {
		t.Fatalf("stale result overwrote the new probe: %q", a.dlgProbeText.Peek())
	}
	a.probeResult(3, false, "connection timed out")
	if a.dlgProbeText.Peek() != "connection timed out" || a.dlgProbeOK.Peek() {
		t.Fatalf("new probe result = %q ok=%v", a.dlgProbeText.Peek(), a.dlgProbeOK.Peek())
	}
}

// Console replies are capped: a KEYS * on a big database is cut to
// consoleOutMax bytes with a note saying so, on a character boundary.
func TestConsoleOutputTruncated(t *testing.T) {
	a := New(nil, func([]redisx.Profile) error { return nil })
	big := strings.Repeat("键", consoleOutMax) // 3 bytes each
	a.appendConsole("KEYS *", big, false)
	a.appendConsole("PING", "PONG", false)
	es := a.consoleOut.Peek()
	if len(es) != 2 {
		t.Fatalf("entries = %d, want 2", len(es))
	}
	out := es[0].Out
	if !utf8.ValidString(out) {
		t.Errorf("truncated output is not valid UTF-8")
	}
	if len(out) > consoleOutMax+200 {
		t.Errorf("stored output = %d bytes, want about %d", len(out), consoleOutMax)
	}
	if !strings.Contains(out, "truncated") || !strings.Contains(out, "showing first 200.0 KB") || !strings.Contains(out, "600.0 KB") {
		t.Errorf("truncation note missing: %q", out[max(0, len(out)-120):])
	}
	if es[1].Out != "PONG" {
		t.Errorf("small reply = %q, want PONG", es[1].Out)
	}
}

// A string larger than ValueBytes is shown as a preview that cannot be
// edited; "Load all" fetches the rest and makes it editable.
func TestLargeStringTruncatedThenLoaded(t *testing.T) {
	addr := startTestRedis(t)
	ctx := context.Background()
	rc := redis.NewClient(&redis.Options{Addr: addr})
	defer rc.Close()
	big := strings.Repeat("x", redisx.ValueBytes+5000)
	if err := rc.Set(ctx, "blob", big, 0).Err(); err != nil {
		t.Fatal(err)
	}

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
	pump(t, tt, "keys loaded", func() bool { return !a.keysLoading.Peek() && len(a.keys.Peek()) > 0 })

	clickKey(t, tt, a, "blob")
	pump(t, tt, "blob loaded truncated", func() bool {
		v := a.val.Peek()
		return v != nil && v.Key == "blob" && v.Truncated
	})
	tt.Frame()
	v := a.val.Peek()
	if len(v.Str) != redisx.ValueBytes || v.Size != int64(len(big)) {
		t.Fatalf("preview = %d bytes of %d, want %d of %d", len(v.Str), v.Size, redisx.ValueBytes, len(big))
	}
	if !tt.HasText("Large value") || !tt.HasText("Load all") || !tt.HasText("showing first 256.0 KB") {
		t.Errorf("truncation hints missing: %q", tt.Texts())
	}

	// Saving the preview must not overwrite the key with its own head.
	a.strDraft.Set("changed")
	a.saveString()
	if got, err := rc.Get(ctx, "blob").Result(); err != nil || got != big {
		t.Fatalf("saving a truncated value changed the key (len %d, err %v)", len(got), err)
	}
	a.resetString()
	tt.Frame()

	if err := tt.Click("Load all"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, "full value loaded", func() bool {
		cur := a.val.Peek()
		return cur != nil && cur.Key == "blob" && !cur.Truncated && len(cur.Str) == len(big)
	})
	tt.Frame()
	if a.strDraft.Peek() != big {
		t.Errorf("draft after load all = %d bytes, want %d", len(a.strDraft.Peek()), len(big))
	}
	if tt.HasText("Large value") || tt.HasText("Load all") {
		t.Errorf("truncation banner still shown after loading all")
	}
}

// A string too big to load into the text area says so instead of
// freezing the window.
func TestLoadAllRefusesHugeValue(t *testing.T) {
	a := New(nil, func([]redisx.Profile) error { return nil })
	tt := ui.NewTester(a.View, 1360, 860)
	defer tt.Close()
	tt.Frame()

	a.val.Set(&redisx.KeyValue{Key: "huge", Type: "string", Str: "x", Size: maxStringEdit + 1, Truncated: true})
	a.loadFullString()
	tt.Frame()
	if !tt.HasText("Value too large") {
		t.Errorf("no refusal toast for a huge value: %q", tt.Texts())
	}
	if !a.val.Peek().Truncated {
		t.Errorf("value marked loaded although nothing was fetched")
	}
}
