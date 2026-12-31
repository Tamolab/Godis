package app

import (
	"runtime"
	"testing"

	"github.com/egoist/mygo/ui"

	"godis/internal/redisx"
)

// The sidebar is the first pane of a split: its divider drags the width
// and the split's limits bound it.
func TestSidebarDividerResizes(t *testing.T) {
	addr := startTestRedis(t)
	seedDemo(t, addr)
	a := New([]redisx.Profile{demoProfile(addr)}, func([]redisx.Profile) error { return nil })
	tt := ui.NewTester(a.View, 1440, 900)
	defer tt.Close()
	tt.Frame()
	if err := tt.Click("Local dev"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, "connected", func() bool { return a.connected.Peek() })

	if got := a.sideWidth.Peek(); got != 340 {
		t.Fatalf("initial sidebar width = %v, want 340", got)
	}
	// The divider sits at the sidebar's right edge; drag it 84 DIPs right.
	tt.Drag(ui.Point{X: 340, Y: 400}, ui.Point{X: 424, Y: 400})
	tt.Frame()
	got := a.sideWidth.Peek()
	if got < 410 || got > 430 {
		t.Fatalf("sidebar width after drag = %v, want about 424", got)
	}

	// Dragging far past the maximum stops at the limit.
	tt.Drag(ui.Point{X: got, Y: 400}, ui.Point{X: 700, Y: 400})
	tt.Frame()
	if got := a.sideWidth.Peek(); got != 440 {
		t.Fatalf("sidebar width past the maximum = %v, want 440", got)
	}

	// Dragging far past the minimum stops at 260, where the brand row
	// (traffic lights + logo + "Redis Studio") still fits.
	tt.Drag(ui.Point{X: 440, Y: 400}, ui.Point{X: 40, Y: 400})
	tt.Frame()
	if got := a.sideWidth.Peek(); got != 260 {
		t.Fatalf("sidebar width past the minimum = %v, want 260", got)
	}
	if !tt.HasExactText("Godis") || !tt.HasExactText("Redis Studio") {
		t.Errorf("brand row missing at the minimum width")
	}
}

func TestShortcutHintFollowsPlatform(t *testing.T) {
	want := "Ctrl+R"
	if runtime.GOOS == "darwin" {
		want = "⌘R"
	}
	if got := shortcutHint("R"); got != want {
		t.Errorf("shortcutHint(R) = %q, want %q", got, want)
	}
}
