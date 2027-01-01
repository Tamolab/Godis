package app

import (
	"image/color"
	"testing"
)

// The main window is drawn without outlines: the explorer and the right
// workspace share one white surface separated by a soft shadow alone, and
// the top bar, status bar and inspector have no divider rules. Content is
// grouped by soft fills (#F0F3F7 / #F6F8FB) instead of lines.
func TestMainWindowHasNoOutlines(t *testing.T) {
	a, tt, _ := connectDemo(t, func(a *App) { a.pageSize = 500 })
	defer tt.Close()
	expand(t, tt, a, "db0\x00")
	clickKey(t, tt, a, "order:1")
	pump(t, tt, "list loaded", func() bool {
		v := a.val.Peek()
		return v != nil && v.Key == "order:1" && v.Type == "list" && len(v.Pairs) > 0
	})
	tt.Frame()
	tt.Frame()

	img := tt.Image()
	white := color.RGBA{0xff, 0xff, 0xff, 0xff}
	well := color.RGBA{0xf6, 0xf8, 0xfb, 0xff}
	border := color.RGBA{0xe3, 0xe8, 0xef, 0xff}
	oldSide := color.RGBA{0xf1, 0xf3, 0xf6, 0xff}
	at := func(x, y int) color.RGBA {
		c := img.RGBAAt(x, y)
		return color.RGBA{c.R, c.G, c.B, c.A}
	}
	hasColor := func(target color.RGBA, x0, x1, y0, y1, step int) (int, int, bool) {
		for y := y0; y <= y1; y += step {
			for x := x0; x <= x1; x += step {
				if at(x, y) == target {
					return x, y, true
				}
			}
		}
		return 0, 0, false
	}

	// The explorer / inspector seam is plain white, no rule and no
	// leftover gray sidebar fill (the sidebar is 340 wide).
	for _, x := range []int{340, 341, 342, 343, 344} {
		for _, y := range []int{520, 600, 700, 780} {
			if got := at(x, y); got != white {
				t.Errorf("seam pixel (%d,%d) = %v, want white", x, y, got)
			}
		}
	}
	if bx, by, ok := hasColor(oldSide, 0, 440, 60, 840, 11); ok {
		t.Errorf("old sidebar gray left at (%d,%d)", bx, by)
	}
	if bx, by, ok := hasColor(border, 330, 350, 60, 840, 3); ok {
		t.Errorf("divider rule left at (%d,%d)", bx, by)
	}

	// Top bar and status bar have no horizontal rules.
	for _, y := range []int{57, 58, 59, 869, 870, 871} {
		if bx, by, ok := hasColor(border, 500, 1300, y, y, 7); ok {
			t.Errorf("horizontal rule left at (%d,%d)", bx, by)
		}
	}

	// The inspector sheet is a soft fill with rounded corners, not an
	// outlined box: its well shows in the stat cards and table rows.
	if bx, by, ok := hasColor(well, 400, 1400, 80, 820, 17); !ok {
		t.Errorf("inspector well fill not found (last check %d,%d)", bx, by)
	}
}
