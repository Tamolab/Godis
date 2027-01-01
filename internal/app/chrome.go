package app

import (
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"godis/internal/redisx"
)

// ---------------------------------------------------------------------------
// top bars
// ---------------------------------------------------------------------------

// trafficLights are the three custom window buttons of the hidden title bar.
func (a *App) trafficLights() {
	ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Padding(0, 4, 0, 0), s.NoShrink(true)).Children(func() {
		a.windowButton("Close window", "Close", cWinClose, cWinCloseH, func(w *mygo.Window) { w.Close() })
		a.windowButton("Minimize window", "Minimize", cWinMin, cWinMinH, func(w *mygo.Window) { w.Minimize() })
		btn := a.windowButton("Maximize window", "Maximize / Restore", cWinMax, cWinMaxH, func(w *mygo.Window) {
			if w.IsMaximized() {
				w.Unmaximize()
			} else {
				w.Maximize()
			}
		})
		btn.MaximizeButton()
	})
}

func (a *App) windowButton(label, tip string, base, hover s.Color, fn func(*mygo.Window)) ui.Element {
	active := a.c.WindowActive()
	el := ui.Button("").Label(label).Tooltip(tip).Style(
		s.Width(11), s.Height(11), s.Padding(0), s.Radius(999),
		s.BorderWidth(0), s.Background(base),
		s.Hover(s.Background(hover)), s.Pressed(s.Background(hover)),
		s.When(func() bool { return !active.Get() }, s.Opacity(0.45)),
	)
	el.OnClick(func() {
		if w := mygo.CurrentWindow(); w != nil {
			fn(w)
		}
	})
	return el
}

func (a *App) windowCaptionButtons() {
	ui.Row().Style(s.Gap(2), s.Align(s.Center), s.NoShrink(true),
		s.When(func() bool { return !a.c.WindowActive().Get() }, s.Opacity(0.45)),
	).Children(func() {
		a.captionButton("Minimize window", "Minimize", iconMinimize, captionButtonStyle, func(w *mygo.Window) { w.Minimize() })
		btn := a.captionButton("Maximize window", "Maximize / Restore", iconMaximize, captionButtonStyle, func(w *mygo.Window) {
			if w.IsMaximized() {
				w.Unmaximize()
			} else {
				w.Maximize()
			}
		})
		btn.MaximizeButton()
		a.captionButton("Close window", "Close", iconX, captionCloseStyle, func(w *mygo.Window) { w.Close() })
	})
}

func (a *App) captionButton(label, tip string, icon *ui.SVG, style s.Attr, fn func(*mygo.Window)) ui.Element {
	el := ui.Button("").Label(label).Tooltip(tip).Style(style)
	el.OnClick(func() {
		if w := mygo.CurrentWindow(); w != nil {
			fn(w)
		}
	})
	el.Children(func() { ui.Icon(icon).Style(s.Width(14), s.Height(14)) })
	return el
}

// brandMarkIcon draws the coral tile with three white bars and a dot using
// native boxes: MyGo's SVG renderer is monochrome, so a multi-fill SVG would
// come out as a solid rounded square.
func brandMarkIcon(size float32) ui.Element {
	return ui.Image(brandLogoSVG).Style(s.Width(size), s.Height(size), s.NoShrink(true))
}

// brandMark is the 26px mark, name and subtitle of the top bar.
func (a *App) brandMark() {
	ui.Row().Style(s.Gap(9), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		brandMarkIcon(26)
		ui.Text("Godis").Style(s.FontSize(15), s.FontWeight(s.Bold), s.LetterSpacing(-0.02), s.NoWrap(true))
		ui.Text("Redis Studio").Style(s.FontSize(10.5), s.TextColor(cInk3), s.NoWrap(true))
	})
}

// donateButton opens the support dialog; it sits right before the theme
// toggle in both top bars.
func (a *App) donateButton() {
	// Keep the brand accent at rest so the support entry is visible without
	// adding width to the top bar or looking like an unread notification.
	st := s.Of(iconBtnStyle,
		s.Background(cAccentSoft), s.TextColor(cAccent),
		s.Hover(s.Background(cAccentSoft2), s.TextColor(cAccentHover)),
		s.Pressed(s.Background(cAccentDisabledBg)),
	)
	iconBtn(iconHeart, "Support Godis", "Support Godis", st, func() { a.donateOpen.Set(true) })
}

func (a *App) themeButton() {
	ui.Dynamic(func() {
		dark := a.darkNow
		switch a.themePref.Get() {
		case "dark":
			dark = true
		case "light":
			dark = false
		}
		icon, tip, label := iconMoon, "Dark mode", "Dark mode"
		if dark {
			icon, tip, label = iconSun, "Light mode", "Light mode"
		}
		iconBtn(icon, label, tip, iconBtnStyle, a.toggleTheme)
	})
}

// envTagBadge renders a colored environment tag.
func (a *App) envTagBadge(env string) {
	ui.Box().Style(envTagStyle, s.Background(envBg(env)), s.TextColor(envInk(env))).Children(func() {
		ui.Text(envLabel(env)).Style(s.FontSize(10), s.FontWeight(s.Semibold), s.NoWrap(true))
	})
}

// iconBtn makes a 32×32 icon button with an accessible label and tooltip.
func iconBtn(icon *ui.SVG, label, tip string, style s.Attr, fn func()) ui.Element {
	el := ui.Button("").Label(label).Tooltip(tip).Style(style)
	el.OnClick(fn)
	el.Children(func() { ui.Icon(icon).Style(s.Width(14), s.Height(14)) })
	return el
}

func (a *App) launcherTopBar() {
	ui.Row().DragWindow().Style(
		s.Height(58), s.Width(s.Fill), s.Padding(0, 18, 0, 16), s.Gap(14), s.Align(s.Center),
	).Children(func() {
		ui.Show(func() bool { return !windowControlsOnRight }, a.trafficLights)
		a.brandMark()
		ui.Box().Style(s.Grow(1))
		ui.Row().Style(s.Gap(9), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			ui.Button("New connection").Style(primaryBtnStyle, s.Height(32), s.Padding(0, 15)).OnClick(a.openNewConn)
			a.donateButton()
			a.themeButton()
		})
		ui.Show(func() bool { return windowControlsOnRight }, a.windowCaptionButtons)
	})
}

func (a *App) workspaceTopBar() {
	ui.Row().DragWindow().Style(
		s.Height(58), s.Width(s.Fill), s.Padding(0, 18, 0, 16), s.Gap(14), s.Align(s.Center),
	).Children(func() {
		ui.Show(func() bool { return !windowControlsOnRight }, a.trafficLights)
		a.brandMark()
		// Connection context: clicking opens the saved connections menu.
		connBtn := ui.Button("").Label("Switch connection").Tooltip("Switch connection").
			OnClick(func() { a.connSwitchOpen.Set(!a.connSwitchOpen.Peek()) }).
			Style(
				s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(9), s.Padding(6, 10),
				s.Margin(0, 0, 0, 4), s.Radius(8), s.MinWidth(0), s.BorderWidth(0),
				s.Background(s.Transparent),
				s.Hover(s.Background(cFill)),
			)
		connBtn.Children(func() {
			ui.Text(a.nameLabel).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.NoWrap(true))
			ui.Dynamic(func() { a.envTagBadge(a.envTag.Peek()) })
			ui.Text(a.addrLabel).Style(s.Font(cMono), s.FontSize(11.5), s.TextColor(cInk3), s.SingleLine(true), s.MinWidth(0))
			ui.Icon(iconChevronDown).Style(s.Width(12), s.Height(12), s.TextColor(cInk3), s.NoShrink(true))
		})
		a.connSwitchMenu(connBtn)
		ui.Show(func() bool { return a.writable.Get() }, func() {
			ui.Row().Style(
				s.Gap(6), s.Align(s.Center), s.Padding(5, 10), s.Radius(8),
				s.Background(cAmberSoft), s.TextColor(cAmber),
				s.Shadow(s.BoxShadow{Blur: 6, Color: cAmberGlow}), s.NoShrink(true),
			).Children(func() {
				ui.Box().Style(s.Width(6), s.Height(6), s.Radius(999), s.Background(cAmber))
				ui.Text("Writable").Style(s.FontSize(11), s.FontWeight(s.Bold), s.NoWrap(true))
			})
		})
		ui.Show(func() bool { return a.reconnecting.Get() }, func() {
			ui.Row().Style(
				s.Gap(6), s.Align(s.Center), s.Padding(4, 9), s.Radius(7),
				s.Background(cAmberSoft), s.TextColor(cWarn), s.NoShrink(true),
			).Children(func() {
				ui.Spinner().Style(s.Width(10), s.Height(10), s.TextColor(cAmber))
				ui.Text("Disconnected · reconnecting").Style(s.FontSize(10.5), s.FontWeight(s.Semibold), s.NoWrap(true))
			})
		})
		ui.Box().Style(s.Grow(1), s.MinWidth(0))
		// top-actions
		ui.Row().Style(s.Gap(9), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			// perm-switch
			ui.Row().Style(s.Align(s.Center), s.Background(cFill), s.Radius(10), s.Padding(3), s.Gap(2)).Children(func() {
				permBtn := func(label string, icon *ui.SVG, pressed func() bool, activeColor s.Color, click func()) {
					el := ui.Button("").Label(label).Tooltip(label).Style(
						s.Width(34), s.Height(30), s.Padding(0), s.Radius(8),
						s.BorderWidth(0), s.Background(s.Transparent), s.TextColor(cInk3),
						s.Align(s.Center), s.Justify(s.Center),
						s.Hover(s.TextColor(cInk)),
						s.When(pressed, s.Background(cSurface), s.TextColor(activeColor),
							s.Shadow(s.BoxShadow{Y: 1, Blur: 3, Color: cPillShadow2}, s.BoxShadow{Y: 4, Blur: 12, Color: cPillShadow})),
					)
					el.OnClick(click)
					el.Children(func() { ui.Icon(icon).Style(s.Width(13), s.Height(13)) })
				}
				permBtn("Read-only", iconLock, func() bool { return !a.writable.Get() }, cAccent, func() {
					if a.writable.Peek() {
						a.setWritable(false)
					}
				})
				permBtn("Writable", iconPencil, func() bool { return a.writable.Get() }, cAmber, func() {
					if !a.writable.Peek() {
						a.confirmWrite.Set(true)
					} else {
						a.setWritable(false)
					}
				})
			})
			iconBtn(iconRefresh, "Refresh keyspace", "Refresh keyspace ("+shortcutHint("R")+")", iconBtnStyle, a.refreshTree)
			cli := iconBtn(iconCLI, "Command Console", "Redis CLI ("+shortcutHint("J")+")", iconBtnStyle, a.openConsole)
			cli.Style(s.When(a.consoleOpen, s.Background(cFillHover), s.TextColor(cInk)))
			iconBtn(iconPower, "Disconnect", "Disconnect", iconBtnStyle, a.disconnect)
			more := iconBtn(iconMore, "More actions", "More actions", iconBtnStyle, func() { a.moreOpen.Set(!a.moreOpen.Peek()) })
			a.moreMenu(more)
			a.donateButton()
			a.themeButton()
		})
		ui.Show(func() bool { return windowControlsOnRight }, a.windowCaptionButtons)
	})
}

// moreMenu is the top-right actions popover.
func (a *App) moreMenu(anchor ui.Element) {
	ui.PopoverBase(anchor, a.moreOpen, func(panel ui.Element) {
		panel.Style(s.Width(216), s.Padding(6), s.Radius(12), s.Background(cSurface),
			s.Shadow(s.BoxShadow{Y: 14, Blur: 40, Color: cMenuShadow}))
		item := func(label string, icon *ui.SVG, danger bool, fn func()) {
			st := s.Of(
				s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Start), s.Gap(9), s.Width(s.Fill),
				s.Padding(9, 11), s.Radius(8), s.BorderWidth(0), s.Background(s.Transparent),
				s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(cInk2),
				s.Hover(s.Background(cFill), s.TextColor(cInk)),
			)
			if danger {
				st = s.Of(st, s.Hover(s.Background(cAccentSoft), s.TextColor(cAccent)))
			}
			b := ui.Button("").Label(label).Style(st)
			b.OnClick(func() { a.moreOpen.Set(false); fn() })
			b.Children(func() { ui.Icon(icon).Style(s.Width(14), s.Height(14)); ui.Text(label).Style(s.FontSize(12)) })
		}
		item("Import JSON", iconImport, false, a.askImport)
		item("Export JSON", iconExport, false, a.askExport)
		ui.Box().Style(s.Height(6))
		item("Connect to another server", iconPlus, false, a.openNewConn)
		ui.Box().Style(s.Height(6))
		item("Reconnect", iconRefresh, false, a.retryConnect)
		ui.Box().Style(s.Height(6))
		item("About Godis", iconInfo, false, func() { a.aboutOpen.Set(true) })
	}, ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: 6})
}

// connSwitchMenu lists saved connections from the title bar; choosing one
// switches the session, and the last row opens the new-connection dialog.
func (a *App) connSwitchMenu(anchor ui.Element) {
	ui.PopoverBase(anchor, a.connSwitchOpen, func(panel ui.Element) {
		panel.Style(s.Width(268), s.MaxHeight(360), s.Padding(6), s.Radius(12),
			s.Background(cSurface), s.Shadow(s.BoxShadow{Y: 14, Blur: 40, Color: cMenuShadow}))
		ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(344)).Children(func() {
			ui.Column().Style(s.Gap(2), s.Width(s.Fill)).Children(func() {
				ui.For(a.profiles, func(p redisx.Profile) string { return p.ID }, func(p redisx.Profile) {
					pr := p
					active := func() bool { return pr.ID == a.activeID.Get() }
					b := ui.Button("").Label(pr.Name).Style(
						s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.Width(s.Fill),
						s.Padding(8, 10), s.Radius(8), s.BorderWidth(0),
						s.Background(s.Transparent), s.TextColor(cInk2),
						s.Hover(s.Background(cFill), s.TextColor(cInk)),
						s.When(active, s.Background(cAccentSoft), s.TextColor(cInk)),
					)
					b.OnClick(func() {
						a.connSwitchOpen.Set(false)
						if !active() {
							a.activate(pr)
						}
					})
					b.Children(func() {
						ui.Icon(iconDatabase).Style(s.Width(13), s.Height(13), s.TextColor(cAccent), s.NoShrink(true))
						ui.Text(pr.Name).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
						a.envTagBadge(envOf(pr))
						ui.Show(active, func() {
							ui.Icon(iconCheck).Style(s.Width(13), s.Height(13), s.TextColor(cAccent), s.NoShrink(true))
						})
					})
				})
				ui.Box().Style(s.Height(6))
				ui.Button("").Label("New connection").Style(
					s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Start), s.Gap(9), s.Width(s.Fill),
					s.Padding(9, 11), s.Radius(8), s.BorderWidth(0), s.Background(s.Transparent),
					s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(cInk2),
					s.Hover(s.Background(cFill), s.TextColor(cInk)),
				).OnClick(func() {
					a.connSwitchOpen.Set(false)
					a.openNewConn()
				}).Children(func() {
					ui.Icon(iconPlus).Style(s.Width(14), s.Height(14))
					ui.Text("New connection").Style(s.FontSize(12))
				})
			})
		})
	}, ui.Placement{Side: ui.SideBottom, Align: s.Start, Offset: 6})
}
