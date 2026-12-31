package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"godis/internal/redisx"
)

// The hidden title bar draws its own window controls: macOS keeps three
// traffic lights at the left of the sidebar's top row, while Windows and
// Linux get minimize / maximize / close at the right of the top bar.
func TestWindowControlsFollowPlatform(t *testing.T) {
	orig := windowControlsOnRight
	t.Cleanup(func() { windowControlsOnRight = orig })

	for _, right := range []bool{false, true} {
		windowControlsOnRight = right
		a := New(nil, func([]redisx.Profile) error { return nil })
		tt := ui.NewTester(a.View, 1440, 900)
		tt.Frame()

		if !tt.HasExactText("Pick a server to start, or add a new one.") {
			t.Fatalf("right=%v: launcher subtitle missing", right)
		}
		for _, label := range []string{"Close window", "Minimize window", "Maximize window"} {
			r, ok := tt.Find(label)
			if !ok {
				t.Fatalf("right=%v: no %q button", right, label)
			}
			if r.Y > 52 {
				t.Fatalf("right=%v: %q at y=%.0f, want inside the top bar", right, label, r.Y)
			}
			if right && r.X < 1440-160 {
				t.Fatalf("right=true: %q at x=%.0f, want at the right edge of the top bar", label, r.X)
			}
			if !right && r.X > 340 {
				t.Fatalf("right=false: %q at x=%.0f, want at the left of the sidebar", label, r.X)
			}
		}
		// Clicking a control is a no-op in the harness (no window), but the
		// button must be reachable.
		if err := tt.Click("Close window"); err != nil {
			t.Fatalf("right=%v: close button not clickable: %v", right, err)
		}
		tt.Close()
	}
}
