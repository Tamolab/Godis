package app

import (
	"fmt"
	"runtime"
	"slices"
	"sort"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"godis/internal/redisx"
)

// Traffic lights and window controls.
var (
	cWinClose  = s.Hex("#F26B64")
	cWinCloseH = s.Hex("#E34F47")
	cWinMin    = s.Hex("#F3BF5B")
	cWinMinH   = s.Hex("#E3A83C")
	cWinMax    = s.Hex("#63C77E")
	cWinMaxH   = s.Hex("#49B165")
)

// windowControlsOnRight is where the window controls go: macOS keeps its
// three traffic lights at the left of the top bar; Windows and Linux expect
// minimize / maximize / close at the right.
var windowControlsOnRight = runtime.GOOS != "darwin"

// shortcutHint writes a shortcut the way the platform does: ⌘R on macOS,
// Ctrl+R elsewhere, matching ui.Cmd.
func shortcutHint(key string) string {
	if runtime.GOOS == "darwin" {
		return "⌘" + key
	}
	return "Ctrl+" + key
}

// ---------------------------------------------------------------------------
// shared tokens of the redesign
// ---------------------------------------------------------------------------

var (
	stFill  = s.Of(s.Width(s.Fill), s.Height(s.Fill))
	stMono  = s.Of(s.Font(cMono))
	paneLbl = s.Of(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(cInk3))
	fldHint = s.Of(s.FontSize(11), s.TextColor(cInk3), s.LineHeight(1.5))
	fldErr  = s.Of(s.FontSize(11), s.TextColor(cAccent))

	// .btn in the design: a 34px filled pill, no outline.
	btnStyle = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center), s.Gap(6),
		s.Height(34), s.Padding(0, 15), s.Radius(9), s.BorderWidth(0),
		s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(cInk2),
		s.NoShrink(true), s.NoWrap(true),
		s.Background(cFill),
		s.Hover(s.Background(cFillHover), s.TextColor(cInk)),
		s.Pressed(s.Background(cFillPressed)),
	)
	primaryBtnStyle = s.Of(
		btnStyle,
		s.Background(cAccent), s.TextColor(s.Hex("#FFFFFF")),
		s.Shadow(s.BoxShadow{Y: 4, Blur: 12, Color: cAccentShadow}),
		s.Hover(s.Background(cAccentHover), s.TextColor(s.Hex("#FFFFFF")),
			s.Shadow(s.BoxShadow{Y: 6, Blur: 16, Color: cAccentShadowHover})),
		s.Pressed(s.Background(cAccentHover)),
		s.Disabled(s.Background(cAccentDisabledBg), s.TextColor(cAccentDisabledInk), s.Shadow(s.BoxShadow{})),
	)
	warnBtnStyle = s.Of(
		btnStyle,
		s.Background(cAmber), s.TextColor(s.Hex("#FFFFFF")),
		s.Shadow(s.BoxShadow{Y: 4, Blur: 12, Color: cAmberGlow}),
		s.Hover(s.Background(cAmber)),
		s.Pressed(s.Background(cAmber)),
	)
	ghostBtnStyle = s.Of(
		btnStyle,
		s.Background(s.Transparent),
		s.Hover(s.Background(cFill), s.TextColor(cInk)),
	)

	// .icon-btn.tinted: 32×32 rounded square on a soft fill.
	iconBtnStyle = s.Of(
		s.Width(32), s.Height(32), s.Padding(0), s.Radius(9),
		s.BorderWidth(0), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
		s.Background(cFill), s.TextColor(cInk2),
		s.Hover(s.Background(cFillHover), s.TextColor(cInk)),
		s.Pressed(s.Background(cFillPressed)),
		s.Disabled(s.Opacity(0.34)),
	)
	iconBtnBarStyle = s.Of(
		s.Width(32), s.Height(32), s.Padding(0), s.Radius(9),
		s.BorderWidth(0), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
		s.Background(s.Transparent), s.TextColor(cInk2),
		s.Hover(s.Background(cFillHover), s.TextColor(cInk)),
		s.Pressed(s.Background(cFillPressed)),
		s.Disabled(s.Opacity(0.34)),
	)
	iconBtnDangerStyle = s.Of(
		iconBtnStyle,
		s.Hover(s.Background(cAccentSoft), s.TextColor(cAccent)),
		s.Pressed(s.Background(cAccentSoft2)),
	)
	iconBtnBareStyle = s.Of(
		s.Width(26), s.Height(26), s.Padding(0), s.Radius(7),
		s.BorderWidth(0), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
		s.Background(s.Transparent), s.TextColor(cInk3),
		s.Hover(s.Background(cFillHover), s.TextColor(cInk)),
	)

	// .input: fill instead of an outline; focus shows a crisp 1px border.
	inputStyle = s.Of(
		s.Width(s.Fill), s.MinWidth(0), s.Height(42), s.Padding(0, 13), s.Radius(10),
		s.BorderWidth(1), s.BorderColor(s.Transparent), s.FontSize(12.5), s.Background(cFill), s.TextColor(cInk),
		s.PlaceholderColor(cPlaceholder),
		s.Hover(s.Background(cFillHover)),
		// Spread shadow focus rings render with corner notches in the native
		// engine; a 1px border keeps focus clearly visible without artifacts.
		s.Focused(s.Background(cSurface), s.BorderColor(cFocusBorder)),
		s.Invalid(s.Background(cAccentSoft), s.BorderColor(cFocusBorderAccent)),
	)
	inputSmStyle = s.Of(inputStyle, s.Height(36), s.Padding(0, 12))
	monoInput    = s.Of(s.Font(cMono), s.FontSize(12))

	// Segmented controls sit on a fill with a raised white choice.
	segmentedStyle = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Stretch), s.Padding(4), s.Gap(2),
		s.Radius(11), s.NoShrink(true), s.Background(cFill), s.BorderWidth(0),
	)
	segmentStyle = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center),
		s.Padding(0, 12), s.Height(32), s.Radius(8), s.NoShrink(true), s.Grow(1),
		s.BorderWidth(0), s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(cInk2),
		s.Hover(s.Background(s.Transparent), s.TextColor(cInk)),
		s.Pressed(s.Background(s.Transparent)),
		s.Checked(s.Background(cSurface), s.TextColor(cInk), s.FontWeight(s.Semibold),
			s.Shadow(s.BoxShadow{Y: 1, Blur: 3, Color: cPillShadow2}),
			s.Shadow(s.BoxShadow{Y: 1, Blur: 3, Color: cPillShadow2}, s.BoxShadow{Y: 4, Blur: 12, Color: cPillShadow})),
	)
	segmentedSmStyle = s.Of(segmentedStyle, s.Padding(3))
	segmentSmStyle   = s.Of(segmentStyle, s.Height(30), s.FontSize(11.5))
	// envSegmentSmStyle packs the three environment choices into a narrow
	// segmented control that shares the Name row.
	envSegmentSmStyle = s.Of(segmentSmStyle, s.Padding(0, 8))

	envTagStyle = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center),
		s.Padding(3, 7), s.Radius(6), s.NoShrink(true),
		s.FontSize(10), s.FontWeight(s.Semibold), s.NoWrap(true),
	)
	countPillStyle = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center),
		s.MinWidth(18), s.Height(18), s.Padding(0, 5), s.Radius(6),
		s.Background(cSidebarRaised), s.TextColor(cInk3), s.Font(cMono), s.FontSize(10), s.NoShrink(true),
	)
	chipStyle = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center),
		s.Padding(3, 6), s.Radius(5), s.NoShrink(true),
		s.Font(cMono), s.FontSize(9.5), s.FontWeight(s.Semibold), s.LetterSpacing(0.02), s.NoWrap(true),
	)

	captionButtonStyle = s.Of(
		s.Width(44), s.Height(32), s.Padding(0), s.Radius(6),
		s.Background(s.Transparent), s.BorderWidth(0),
		s.Align(s.Center), s.Justify(s.Center),
		s.TextColor(cInk3),
		s.Hover(s.Background(cFillHover), s.TextColor(cInk)),
	)
	captionCloseStyle = s.Of(
		captionButtonStyle,
		s.Hover(s.Background(s.Hex("#e81123")), s.TextColor(s.Hex("#ffffff"))),
	)
)

// View is the window's content: install it with ui.View(a.View).
func (a *App) View() {
	registerFonts()
	a.c = ui.Current()
	a.c.SetThemes(lightTheme(), darkTheme())
	if pref := a.themePref.Peek(); pref == "dark" {
		a.c.SetTheme(darkTheme())
	} else if pref == "light" {
		a.c.SetTheme(lightTheme())
	}
	// Read the resolved theme once when the view is built; after that the
	// theme button follows themePref.
	a.darkNow = ui.Untrack(func() bool { return a.c.Theme().Dark })
	a.installWatches()
	if a.startupNotice != "" {
		a.c.AddToast(ui.Toast{
			Type:        "error",
			Title:       "Connections file backed up",
			Description: a.startupNotice,
			Timeout:     10 * time.Second,
		})
		a.startupNotice = ""
	}

	// Window-wide shortcuts.
	ui.Shortcut(ui.Cmd, ui.KeyR, func() {
		if a.connected.Peek() {
			a.refreshTree()
		}
	})
	ui.Shortcut(ui.Cmd, ui.KeyN, a.openNewConn)
	ui.Shortcut(ui.Cmd, ui.KeyJ, func() {
		if a.connected.Peek() {
			a.openConsole()
			if a.focusConsole != nil {
				a.focusConsole()
			}
		}
	})
	ui.Shortcut(ui.Cmd, ui.KeyK, func() {
		if a.connected.Peek() && a.focusFilter != nil {
			a.focusFilter()
		}
	})
	ui.Shortcut(ui.Cmd, ui.KeyEnter, func() {
		v := a.val.Peek()
		if !a.connected.Peek() || !a.writable.Peek() || v == nil || v.Type != "string" || v.Truncated || !editableFormat(a.formatter.Peek()) {
			return
		}
		a.saveString()
	})

	// One surface: top bar, workspace, status bar. The explorer casts a
	// subtle shadow on the inspector, while both share the same surface.
	ui.Column().Style(
		s.Width(s.Fill), s.Height(s.Fill), s.Background(cSurface),
		s.When(func() bool { return a.writable.Get() && a.connected.Get() },
			s.Shadow(s.BoxShadow{Inset: true, Y: 3, Color: cAmber})),
	).Children(func() {
		ui.Show(func() bool { return a.connected.Get() || a.connecting.Get() || a.connErr.Get() != "" },
			a.workspaceTopBar, a.launcherTopBar)
		// Before a session starts, the empty launcher / connection-error
		// background is a window drag handle; clickable children take
		// their own presses. The connected workspace is not a drag handle.
		ui.Show(func() bool { return !a.connected.Get() }, func() {
			ui.Box().DragWindow().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Overflow(s.Clip)).Children(func() {
				ui.Show(func() bool { return a.connErr.Get() != "" }, func() {
					// The failure card is the only thing on screen, so it sits
					// in the middle of the empty workspace instead of hugging
					// the top-left corner.
					ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center),
						s.Padding(24)).Children(a.connectError)
				}, a.launcher)
			})
		}, a.workspace)
		ui.Show(func() bool { return a.connected.Get() || a.connecting.Get() || a.connErr.Get() != "" }, a.statusBar)
	})

	// Cards floating above the status bar.
	ui.Show(a.monitorOpen, a.monitorCardOverlay)
	ui.Show(a.queueOpen, a.queueCardOverlay)
	a.dialogs()
}

// installWatches reacts to selection, to the tree and to concurrency.
func (a *App) installWatches() {
	opened := ui.NewMemoFunc(func() []string {
		ks := append([]string(nil), a.open.Keys()...)
		sort.Strings(ks)
		return ks
	}, slices.Equal)
	ui.WatchFunc(opened.Get, func(cur, prev []string) {
		seen := map[string]bool{}
		for _, id := range prev {
			seen[id] = true
		}
		for _, id := range cur {
			if id == "" || seen[id] {
				continue
			}
			a.onOpened(id)
		}
	}, nil)
	ui.Watch(a.connMenu.Get, func(id, prev string) {
		if id != prev {
			a.connMenuOpen.Set(id != "")
		}
	})
	ui.Watch(a.selNode.Get, func(id, prev string) {
		if id == prev {
			return
		}
		a.selectNode(id)
	})
	ui.Watch(a.selKey.Get, func(key, prev string) {
		if key == prev {
			return
		}
		if key == "" {
			a.clearValue()
			return
		}
		a.loadValue(key)
	})
	ui.Watch(func() int { return int(a.concFlow.Get() + 0.5) }, func(v, prev int) {
		if v == prev || v == 0 {
			return
		}
		a.applyConcurrency(v)
	})
	ui.Watch(a.filter.Get, func(q, prev string) {
		if q != prev {
			a.onFilterChanged()
		}
	})
	ui.Watch(a.searchMode.Get, func(mode, prev string) {
		if mode != prev {
			a.onFilterChanged()
		}
	})
	ui.Watch(a.typeFilter.Get, func(typ, prev string) {
		if typ != prev {
			a.onFilterChanged()
		}
	})
	ui.Watch(a.sideWidth.Get, func(w, prev float32) {
		if w != prev {
			a.scheduleSaveLayout()
		}
	})
	ui.Watch(a.treeWidth.Get, func(w, prev float32) {
		if w != prev {
			a.scheduleSaveLayout()
		}
	})
	ui.Watch(a.keysWidth.Get, func(w, prev float32) {
		if w != prev {
			a.scheduleSaveLayout()
		}
	})
}

// ---------------------------------------------------------------------------
// status bar
// ---------------------------------------------------------------------------

func (a *App) statusBar() {
	ui.Row().Style(
		s.Height(30), s.Width(s.Fill), s.Padding(0, 18), s.Align(s.Center),
		s.Background(cSurface), s.Font(cMono), s.FontSize(10.5), s.TextColor(cInk3),
	).Children(func() {
		ui.Row().Style(s.Gap(7), s.Align(s.Center), s.MinWidth(0)).Children(func() {
			ui.Box().Style(
				s.Width(6), s.Height(6), s.Radius(999), s.NoShrink(true), s.Background(cLive),
				s.When(func() bool { return a.writable.Get() }, s.Background(cAmber), s.Shadow(s.BoxShadow{Blur: 6, Color: cAmberGlow})),
				s.When(func() bool { return a.reconnecting.Get() }, s.Background(cAmber)),
			)
			ui.Text(func() string { return a.connectionStatusText() }).Style(s.Font(cMono), s.FontSize(10.5), s.TextColor(cInk3), s.NoWrap(true))
			ui.Show(func() bool { return !a.reconnecting.Get() }, func() {
				anchor := ui.Button("").Label("Background Load Queue").Tooltip("View the background load queue and adjust scan concurrency").
					Style(
						s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6),
						s.Padding(3, 7), s.Radius(6), s.BorderWidth(0),
						s.Background(s.Transparent), s.TextColor(cInk3),
						s.Hover(s.Background(cFill), s.TextColor(cInk)),
					)
				anchor.OnClick(func() { a.queueOpen.Set(!a.queueOpen.Peek()) })
				anchor.Children(func() {
					ui.Show(func() bool {
						p := a.progress.Get()
						return p.Active+p.Queued > 0 && !p.Done
					}, func() {
						ui.Spinner().Style(s.Width(10), s.Height(10), s.TextColor(cAccent), s.NoShrink(true))
					})
					ui.Text(func() string { return a.statusText() }).Style(s.Font(cMono), s.FontSize(10.5), s.TextColor(cInk3), s.NoWrap(true))
				})
			})
		})
		ui.Spacer()
		trigger := ui.Button("").Label("Open Server Info").Tooltip("Open Server Info").Style(
			s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(5),
			s.Padding(3, 7), s.Radius(6), s.BorderWidth(0),
			s.Background(s.Transparent), s.TextColor(cInk3),
			s.Hover(s.Background(cFill), s.TextColor(cInk)),
		)
		trigger.OnClick(func() {
			a.monitorOpen.Set(!a.monitorOpen.Peek())
			if a.monitorOpen.Peek() {
				a.refreshStats()
			}
		})
		trigger.Children(func() {
			ui.Text(func() string { return a.serverLabel.Get() }).Style(s.Font(cMono), s.FontSize(10.5), s.TextColor(cInk3))
			ui.Text(func() string {
				switch a.mode {
				case redisx.ModeCluster:
					return "Cluster"
				case redisx.ModeSentinel:
					return "Sentinel"
				}
				return "Standalone"
			}).Style(s.Font(cMono), s.FontSize(10.5), s.TextColor(cInk3))
			ui.Icon(iconChevronUp).Style(s.Width(10), s.Height(10), s.TextColor(cInk3))
		})
	})
}

func (a *App) connectionStatusText() string {
	if a.reconnecting.Get() {
		return "Disconnected, reconnecting…"
	}
	if !a.connected.Get() {
		return "Connecting…"
	}
	return fmt.Sprintf("Connected · %s %s", formatCount(a.totalKeys.Get(), false), plural(int64(a.totalKeys.Get()), "key", "keys"))
}

func (a *App) statusText() string {
	p := a.progress.Get()
	if p.Active+p.Queued > 0 && !p.Done {
		layer := p.Layer
		if layer < 1 {
			layer = 1
		}
		return fmt.Sprintf("Loading on demand · level %d · %d scanning · %d queued · %d workers", layer, p.Active, p.Queued, p.Concurrency)
	}
	conc := p.Concurrency
	if conc == 0 {
		conc = a.concurrency
	}
	return fmt.Sprintf("Idle · %d nodes scanned · %d workers", p.Scanned, conc)
}
