package app

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"godis/internal/redisx"
)

// workspace is the resizable explorer plus the inspector surface.
func (a *App) workspace() {
	ui.Split(a.sideWidth, a.explorer, a.inspector).
		Reset(340).Gap(0).
		Limits(ui.SplitLimits{FirstMin: 260, FirstMax: 440, SecondMin: 640}).
		Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(cSurface))
}

// ---------------------------------------------------------------------------
// explorer
// ---------------------------------------------------------------------------

func (a *App) explorer() {
	ui.Column().Style(
		s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.Background(cSidebar),
		s.Shadow(s.BoxShadow{X: -10, Blur: 26, Spread: -24, Color: cExplorerShadow}),
	).Children(func() {
		ui.Column().Style(s.Padding(20, 18, 14)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text("Keyspace").Style(paneLbl)
				ui.Spacer()
				ui.Text(func() string { return a.dbCountText() }).Style(s.Font(cMono), s.FontSize(10.5), s.TextColor(cInk3), s.NoWrap(true))
			})
			ui.Row().Style(s.Gap(8), s.Margin(14, 0, 0, 0), s.Align(s.Center)).Children(func() {
				ui.Box().Style(s.Grow(1), s.MinWidth(0), s.Height(36), s.Padding(0, 11), s.Gap(7),
					s.Direction(s.Horizontal), s.Align(s.Center), s.Radius(10), s.Background(cSidebarRaised),
					s.BorderWidth(1), s.BorderColor(cBorder),
					s.FocusWithin(s.BorderColor(cFocusBorder))).Children(func() {
					ui.Icon(iconSearch).Style(s.Width(13), s.Height(13), s.TextColor(cInk3), s.NoShrink(true))
					inp := ui.TextInput(a.filter).Placeholder("Filter keys…").Label("Filter keys").Style(
						s.Grow(1), s.MinWidth(0), s.Height(30), s.Padding(0), s.BorderWidth(0),
						s.Background(s.Transparent), s.FontSize(12), s.PlaceholderColor(cInk3),
						s.Hover(s.BorderWidth(0), s.Background(s.Transparent)),
						s.Focused(s.BorderWidth(0), s.Background(s.Transparent)),
					)
					a.focusFilter = func() { inp.Focus() }
					a.searchModeSelect()
					ui.Box().Style(s.Padding(2, 5), s.Radius(4), s.Background(cSidebarChip), s.NoShrink(true)).Children(func() {
						ui.Text(shortcutHint("K")).Style(s.Font(cMono), s.FontSize(9.5), s.TextColor(cInk3), s.NoWrap(true))
					})
				})
				a.typeFilterSelect()
			})
			ui.Show(func() bool { return a.keysErr.Get() != "" }, func() {
				ui.Text(a.keysErr).Style(s.FontSize(11), s.TextColor(cAccent), s.Margin(8, 0, 0, 0), s.LineHeight(1.4))
			})
		})
		ui.Show(func() bool { return a.selKeys.Len() > 1 }, a.selectionBar)
		ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Overflow(s.Clip)).Children(func() {
			a.treeView()
			a.treeEmptyState()
		})
		// The scan warning and the key-list pager sit below the tree, not
		// in the header: when either appears or goes away the tree keeps
		// its top edge instead of shifting with the header's height.
		ui.Show(func() bool { return a.warnOpen.Get() }, a.scanWarnBar)
		ui.Show(func() bool { return a.keysMore.Get() && !a.keysLoading.Get() }, func() {
			ui.Row().Style(s.Padding(4, 18, 12), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text(func() string {
					return fmt.Sprintf("%d keys loaded — more available", len(a.keys.Get()))
				}).Style(s.FontSize(11), s.TextColor(cInk3), s.Grow(1), s.MinWidth(0))
				ui.Button("Load more").Label("Load more keys").Tooltip("Continue the key scan from where it stopped").
					Style(btnStyle, s.Height(24), s.Padding(0, 9), s.FontSize(11),
						s.Background(cSurface), s.TextColor(cAccent)).OnClick(a.loadMoreKeys)
			})
		})
	})
}

func (a *App) dbCountText() string {
	info := a.connInfo()
	switch a.mode {
	case redisx.ModeCluster:
		return fmt.Sprintf("%d master shards", max(info.Masters, len(a.roots.Get())))
	case redisx.ModeSentinel:
		return fmt.Sprintf("Master · %d replicas", info.Replicas)
	}
	n := info.Databases
	if n <= 0 {
		n = len(a.roots.Get())
	}
	return fmt.Sprintf("%d databases", n)
}

func (a *App) connInfo() redisx.ServerInfo {
	if a.conn == nil {
		return redisx.ServerInfo{}
	}
	return a.conn.Info()
}

// searchModeSelect chooses how the keyspace filter interprets the query:
// literal substring, Redis glob, or Go regular expression.
func (a *App) searchModeSelect() ui.Element {
	modes := []string{redisx.SearchLiteral, redisx.SearchGlob, redisx.SearchRegex}
	sel := ui.SelectBase(a.searchMode)
	sel.Trigger.Label("Search mode").Tooltip("Search mode: Literal, Glob or Regex").Style(
		s.NoShrink(true), s.Padding(0, 5), s.Radius(5), s.BorderWidth(0),
		s.Background(cSidebarChip), s.FontSize(10), s.FontWeight(s.Semibold), s.TextColor(cInk3),
		s.Align(s.Center), s.Direction(s.Horizontal),
		s.Hover(s.Background(cFillHover), s.TextColor(cInk2)),
		s.Focused(s.BorderWidth(0)),
	).Children(func() {
		ui.Text(func() string { return searchModeLabel(a.searchMode.Get()) }).Style(
			s.FontSize(10), s.FontWeight(s.Semibold), s.TextColor(cInk3), s.NoWrap(true))
	})
	sel.Popup(func(panel ui.Element) {
		panel.Style(s.Width(60), s.Padding(5), s.Radius(10),
			s.Background(cSurface), s.Shadow(s.BoxShadow{Y: 14, Blur: 40, Color: cMenuShadow}))
		ui.Column().Style(s.Gap(2), s.Width(s.Fill)).Children(func() {
			for _, v := range modes {
				opt := v
				sel.Item(opt).Label(searchModeLabel(opt)).Tooltip(searchModeTip(opt)).Style(
					s.Width(s.Fill), s.Padding(6, 6), s.Radius(7), s.BorderWidth(0),
					s.Background(s.Transparent), s.FontSize(10.5),
					s.Hover(s.Background(cFill)), s.Focused(s.Background(cFill)),
				).Children(func() {
					ui.Text(searchModeLabel(opt)).Style(
						s.FontSize(10.5), s.TextColor(cInk2),
						s.Underline(func() bool { return a.searchMode.Get() == opt }),
					)
				})
			}
		})
	}, ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: 6})
	return sel.Trigger
}

func searchModeLabel(mode string) string {
	switch mode {
	case redisx.SearchGlob:
		return "Glob"
	case redisx.SearchRegex:
		return "Regex"
	}
	return "Literal"
}

func searchModeTip(mode string) string {
	switch mode {
	case redisx.SearchGlob:
		return "Glob — Redis pattern, e.g. user:*:profile"
	case redisx.SearchRegex:
		return "Regex — Go regular expression, e.g. ^user:[0-9]+$"
	}
	return "Literal — plain substring, case-insensitive"
}

// typeFilterSelect is the keyspace type dropdown. The chosen option is
// underlined rather than marked with a check.
func (a *App) typeFilterSelect() ui.Element {
	sel := ui.SelectBase(a.typeFilter)
	sel.Trigger.Label("Type filter").Style(
		s.Height(36), s.NoShrink(true), s.Padding(0, 10), s.Gap(4),
		s.Radius(10), s.BorderWidth(1), s.BorderColor(cBorder), s.Background(cSidebarRaised),
		s.FontSize(11.5), s.TextColor(cInk2),
		s.Align(s.Center), s.Direction(s.Horizontal),
		s.Hover(s.Background(cFillHover)),
		s.Focused(s.BorderColor(cFocusBorder)),
	).Children(func() {
		ui.Text(func() string { return keyTypeName(a.typeFilter.Get()) }).Style(
			s.FontSize(11.5), s.TextColor(cInk2), s.SingleLine(true))
		ui.Icon(iconChevronDown).Style(s.Width(11), s.Height(11), s.TextColor(cInk3), s.NoShrink(true))
	})
	sel.Popup(func(panel ui.Element) {
		panel.Style(s.Padding(5), s.Radius(12),
			s.Background(cSurface), s.Shadow(s.BoxShadow{Y: 14, Blur: 40, Color: cMenuShadow}))
		ui.Column().Style(s.Gap(2), s.Width(s.Fill)).Children(func() {
			for _, v := range keyTypeFilters {
				opt := v
				sel.Item(opt).Label(keyTypeName(opt)).Style(
					s.Width(s.Fill), s.Padding(7, 8), s.Radius(8), s.BorderWidth(0),
					s.Background(s.Transparent), s.FontSize(12),
					s.Hover(s.Background(cFill)), s.Focused(s.Background(cFill)),
				).Children(func() {
					ui.Text(keyTypeName(opt)).Style(
						s.FontSize(12), s.TextColor(cInk2),
						s.Underline(func() bool { return a.typeFilter.Get() == opt }),
					)
				})
			}
		})
	}, ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: 6})
	return sel.Trigger
}

func (a *App) selectionBar() {
	ui.Row().Style(
		s.Margin(8, 12, 2, 12), s.Padding(7, 10), s.Gap(8), s.Align(s.Center),
		s.Radius(10), s.Background(cAccentSoft),
	).Children(func() {
		ui.Text(func() string { return fmt.Sprintf("%d keys selected", a.selKeys.Len()) }).Style(
			s.FontSize(11.5), s.FontWeight(s.Semibold), s.TextColor(cAccent), s.Grow(1))
		ui.Button("Clear").Style(btnStyle, s.Height(28), s.Padding(0, 9), s.FontSize(11),
			s.Background(cSurface), s.TextColor(cInk2)).OnClick(a.clearMultiSelection)
		ui.Button("Copy").Style(btnStyle, s.Height(28), s.Padding(0, 9), s.FontSize(11),
			s.Background(cSurface), s.TextColor(cInk2)).Tooltip("Copy selected key names").
			OnClick(a.copySelectedKeyNames)
		ui.Button("Delete").Style(btnStyle, s.Height(28), s.Padding(0, 9), s.FontSize(11),
			s.Background(cSurface), s.TextColor(cAccent),
			s.Hover(s.Background(cAccentSoft2), s.TextColor(cAccent)),
		).Disabled(func() bool { return !a.writable.Get() }).Tooltip("Delete the selected keys").
			OnClick(a.askDeleteSelected)
	})
}

// scanWarnBar warns that a node scan is walking a large keyspace and
// offers to stop it: the scan keeps running until Stop is clicked.
func (a *App) scanWarnBar() {
	ui.Row().Style(
		s.Margin(4, 12, 8, 12), s.Padding(8, 9), s.Gap(7), s.Align(s.Center),
		s.Radius(10), s.Background(cAccentSoft),
	).Children(func() {
		ui.Icon(iconAlert).Style(s.Width(13), s.Height(13), s.TextColor(cAccent), s.NoShrink(true))
		ui.Text(func() string {
			action := "matched"
			if a.warnKind.Get() == "keys" {
				action = "scanned"
			}
			msg := fmt.Sprintf("%s %s %s keys — large scans are slow", a.warnName.Get(), action, groupDigits(a.warnCount.Get()))
			if n := a.warnMore.Get(); n > 0 {
				msg += fmt.Sprintf(" (+%d more)", n)
			}
			return msg
		}).Style(s.FontSize(11), s.TextColor(cInk2), s.Grow(1), s.MinWidth(0), s.LineHeight(1.4))
		ui.Button("Stop").Label("Stop scan").Tooltip("Stop this scan").Style(
			btnStyle, s.Height(26), s.Padding(0, 9), s.FontSize(11),
			s.Background(cSurface), s.TextColor(cAccent)).OnClick(a.stopWarnedScan)
		ui.Button("").Label("Keep scanning").Tooltip("Keep scanning").Style(iconBtnBareStyle).OnClick(a.dismissScanWarn).
			Children(func() { ui.Icon(iconX).Style(s.Width(11), s.Height(11)) })
	})
}
