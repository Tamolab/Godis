package app

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"godis/internal/redisx"
	"godis/internal/version"
)

// ---------------------------------------------------------------------------
// connecting / connection failure
// ---------------------------------------------------------------------------

func (a *App) connectingText() string {
	id := a.activeID.Get()
	for _, p := range a.profiles.Get() {
		if p.ID == id {
			return "Connecting to " + p.Name + "…"
		}
	}
	return "Connecting…"
}

func (a *App) connectError() {
	ui.Column().Style(s.Width(s.Fill), s.MaxWidth(480), s.Align(s.Center), s.Gap(10),
		s.Padding(24), s.Radius(14), s.Background(cAccentSoft)).Children(func() {
		ui.Icon(iconAlert).Style(s.Width(24), s.Height(24), s.TextColor(cAccent))
		ui.Text("Connection failed").Style(s.FontSize(15), s.FontWeight(s.Semibold))
		ui.Text(a.connErr).Style(s.FontSize(12), s.TextColor(cInk2), s.TextAlign(s.Center))
		ui.Row().Style(s.Gap(8), s.Padding(8, 0, 0, 0)).Children(func() {
			ui.Button("Retry").Style(primaryBtnStyle, s.Padding(0, 18)).OnClick(a.retryConnect)
			ui.Button("Edit connection…").Style(btnStyle, s.Padding(0, 18)).OnClick(func() {
				id := a.activeID.Peek()
				for _, p := range a.profiles.Peek() {
					if p.ID == id {
						a.openEditConn(p)
						return
					}
				}
			})
			ui.Button("Cancel").Tooltip("Back to saved connections").
				Style(ghostBtnStyle, s.Padding(0, 14)).OnClick(a.cancelConnect)
		})
	})
}

// ---------------------------------------------------------------------------
// launcher
// ---------------------------------------------------------------------------

func (a *App) savedConnections() {
	ui.Column().Style(s.Gap(9), s.Width(s.Fill)).Children(func() {
		ui.For(a.profiles, func(p redisx.Profile) string { return p.ID }, a.savedConnectionCard)
		ui.Button("").Label("New connection").OnClick(a.openNewConn).Style(
			s.Width(s.Fill), s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(13),
			s.Padding(14, 18), s.Radius(14), s.BorderWidth(0),
			s.Background(cAccentSoft), s.TextColor(cAccent),
			s.Hover(s.Background(cAccentSoft2)),
		).Children(func() {
			ui.Icon(iconPlus).Style(s.Width(16), s.Height(16), s.TextColor(cAccent))
			ui.Text("New connection").Style(s.FontSize(13.5), s.FontWeight(s.Semibold), s.TextColor(cAccent))
		})
	})
}

func (a *App) savedConnectionCard(p redisx.Profile) {
	env := envOf(p)
	card := ui.Row().Style(
		s.Width(s.Fill), s.Align(s.Center), s.Gap(13), s.Padding(14, 18), s.Radius(14),
		s.Background(cWell), s.Cursor(s.CursorPointer),
		s.Hover(s.Background(cFill)),
	).OnClick(func() { a.activate(p) })
	card.Children(func() {
		ui.Box().Style(s.Width(8), s.Height(8), s.Radius(999), s.Background(cLive), s.NoShrink(true))
		ui.Column().Style(s.Grow(1), s.Gap(3), s.MinWidth(0)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.MinWidth(0)).Children(func() {
				ui.Text(p.Name).Style(s.FontSize(13.5), s.FontWeight(s.Semibold), s.SingleLine(true))
				a.envTagBadge(env)
			})
			ui.Text(profileSub(p)).Style(s.Font(cMono), s.FontSize(11), s.TextColor(cInk3), s.SingleLine(true))
		})
		ui.Box().Style(
			s.Padding(3, 7), s.Radius(6), s.Background(cSurface),
			s.FontSize(10), s.TextColor(cInk3), s.NoWrap(true),
		).Children(func() { ui.Text(p.Mode.Label()) })
		more := ui.Button("").Label("Connection actions").Tooltip("Connection actions").
			Style(iconBtnBareStyle, s.Width(28), s.Height(28), s.FontSize(15)).
			OnClick(func() { a.connMenu.Set(p.ID) })
		more.Children(func() { ui.Icon(iconMore).Style(s.Width(15), s.Height(15)) })
		a.connCardMenu(more, p)
		ui.Icon(iconArrowRight).Style(s.Width(15), s.Height(15), s.TextColor(cInk3), s.NoShrink(true))
	})
}

func (a *App) connCardMenu(anchor ui.Element, p redisx.Profile) {
	ui.Show(func() bool { return a.connMenu.Get() == p.ID }, func() {
		ui.PopoverBase(anchor, a.connMenuOpen, func(panel ui.Element) {
			panel.Style(s.Width(200), s.Padding(6), s.Radius(12), s.Background(cSurface),
				s.Shadow(s.BoxShadow{Y: 14, Blur: 40, Color: cMenuShadow}))
			item := func(label string, icon *ui.SVG, danger bool, fn func()) {
				b := ui.Button("").Label(label).Style(
					s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Start), s.Gap(9), s.Width(s.Fill),
					s.Padding(9, 11), s.Radius(8), s.BorderWidth(0), s.Background(s.Transparent),
					s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(cInk2),
					s.Hover(s.Background(cFill), s.TextColor(cInk)),
				)
				b.OnClick(func() { a.connMenu.Set(""); fn() })
				b.Children(func() {
					ui.Icon(icon).Style(s.Width(14), s.Height(14))
					ui.Text(label).Style(s.FontSize(12))
				})
			}
			item("Edit connection…", iconPencil, false, func() { a.openEditConn(p) })
			ui.Box().Style(s.Height(6))
			item("Delete connection", iconTrash, true, func() { a.askDeleteProfile(p) })
		}, ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: 6})
	})
}

func profileSub(p redisx.Profile) string {
	if len(p.Addrs) == 0 {
		return "No address"
	}
	if len(p.Addrs) == 1 {
		return p.Addrs[0]
	}
	return fmt.Sprintf("%s +%d", p.Addrs[0], len(p.Addrs)-1)
}

// launcher is the centered body of the connection picker.
func (a *App) launcher() {
	ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(36, 24)).Children(func() {
		ui.Column().Style(s.Width(520), s.MaxWidth(520), s.MinWidth(0)).Children(func() {
			ui.Show(a.connecting, func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(9), s.Align(s.Center), s.Padding(9, 13),
					s.Radius(10), s.Background(cFill), s.Margin(0, 0, 16, 0)).Children(func() {
					ui.Spinner().Style(s.Width(12), s.Height(12), s.TextColor(cAccent))
					ui.Text(func() string { return a.connectingText() }).Style(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(cInk2))
					ui.Text("Detecting connection mode and starting the session…").Style(s.FontSize(11), s.TextColor(cInk3), s.Grow(1), s.SingleLine(true))
				})
			})
			brandMarkIcon(48).Style(s.Margin(0, 0, 22, 0))
			ui.Text("Choose a connection").Style(s.FontSize(25), s.FontWeight(s.Bold), s.LetterSpacing(-0.025))
			ui.Text("Pick a server to start, or add a new one.").Style(
				s.FontSize(13), s.TextColor(cInk2), s.LineHeight(1.6), s.Margin(8, 0, 26, 0))
			a.savedConnections()
			ui.Button("").Label("About Godis").OnClick(func() { a.aboutOpen.Set(true) }).Style(
				s.Width(s.Fill), s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(11),
				s.Padding(11, 18), s.Margin(9, 0, 0, 0), s.Radius(14), s.BorderWidth(0),
				s.Background(cWell), s.TextColor(cInk2),
				s.Hover(s.Background(cFill)),
			).Children(func() {
				ui.Icon(iconInfo).Style(s.Width(15), s.Height(15), s.TextColor(cInk3))
				ui.Text("About Godis").Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(cInk2))
				ui.Text("v"+version.Version).Style(s.Font(cMono), s.FontSize(10.5), s.TextColor(cInk3),
					s.Margin(0, 0, 0, 0), s.Grow(1), s.TextAlign(s.End))
			})
			ui.Text("Connections start read-only. Enable Writable explicitly when you intend to change data; production connections ask for confirmation first.").Style(
				s.Width(s.Fill), s.FontSize(11.5), s.TextColor(cInk3), s.LineHeight(1.6), s.Margin(24, 0, 0, 0))
			ui.Button("Import connections from JSON").Style(
				s.Align(s.Start), s.Justify(s.Start), s.FontSize(11.5), s.FontWeight(s.Semibold), s.TextColor(cInk3),
				s.Background(s.Transparent), s.BorderWidth(0), s.Padding(0),
				s.Margin(16, 0, 0, 0), s.Hover(s.TextColor(cAccent)),
			).OnClick(a.askImport)
		})
	})
}
