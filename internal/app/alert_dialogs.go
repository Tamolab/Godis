package app

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"godis/internal/version"
)

// ---------------------------------------------------------------------------
// alert dialogs
// ---------------------------------------------------------------------------

func (a *App) alerts() {
	ui.DialogBase(a.confirmWrite, func(back, panel ui.Element) {
		back.Style(dlgBackdropStyle)
		panel.Style(dlgSmallStyle)
		ui.Box().Style(
			s.Width(42), s.Height(42), s.Radius(12), s.Background(cAmberSoft),
			s.TextColor(cAmber), s.Align(s.Center), s.Justify(s.Center), s.Margin(0, 0, 16, 0),
		).Children(func() { ui.Icon(iconAlert).Style(s.Width(20), s.Height(20)) })
		ui.Text("Enable Writable?").Style(dlgTitleStyle)
		ui.Text(func() string {
			return fmt.Sprintf("This allows write operations such as SET, DEL and HSET on “%s” (%s); changes take effect immediately.", a.nameLabel.Get(), a.addrLabel.Get())
		}).Style(dlgDescStyle)
		ui.Row().Style(dlgFootStyle).Children(func() {
			ui.Spacer()
			ui.Button("Cancel").Style(ghostBtnStyle).OnClick(func() { a.confirmWrite.Set(false) })
			ui.Button("Enable Writable").Style(warnBtnStyle).OnClick(func() {
				a.confirmWrite.Set(false)
				a.setWritable(true)
			})
		})
	})

	a.confirmDelete(a.deleteOpen, "Delete key?", func() string {
		return fmt.Sprintf("“%s” will be permanently deleted. This cannot be undone.", a.selKey.Get())
	}, a.deleteCurrentKey)
	a.confirmDelete(a.delProfOpen, "Delete connection?", func() string {
		return fmt.Sprintf("“%s” will be removed from the connection list; data in Redis is not affected.", a.delProfName.Get())
	}, a.deleteProfile)
	a.confirmDelete(a.batchDelOpen, "Delete selected keys?", func() string {
		return fmt.Sprintf("The %d selected keys will be permanently deleted. This cannot be undone.", a.selKeys.Len())
	}, a.deleteSelectedKeys)
}

func (a *App) confirmDelete(open *ui.Signal[bool], title string, desc func() string, onConfirm func()) {
	ui.DialogBase(open, func(back, panel ui.Element) {
		back.Style(dlgBackdropStyle)
		panel.Style(dlgSmallStyle)
		ui.Box().Style(
			s.Width(42), s.Height(42), s.Radius(12), s.Background(cAccentSoft),
			s.TextColor(cAccent), s.Align(s.Center), s.Justify(s.Center), s.Margin(0, 0, 16, 0),
		).Children(func() { ui.Icon(iconTrash).Style(s.Width(20), s.Height(20)) })
		ui.Text(title).Style(dlgTitleStyle)
		ui.Text(desc).Style(dlgDescStyle)
		ui.Row().Style(dlgFootStyle).Children(func() {
			ui.Spacer()
			ui.Button("Cancel").Style(ghostBtnStyle).OnClick(func() { open.Set(false) })
			ui.Button("Delete").Style(primaryBtnStyle).OnClick(func() {
				open.Set(false)
				onConfirm()
			})
		})
	})
}

// ---------------------------------------------------------------------------
// about dialog
// ---------------------------------------------------------------------------

func (a *App) aboutDialogView() {
	a.dlgDialog(a.aboutOpen, dlgSmallStyle, "", "",
		func() {
			ui.Row().Style(s.Gap(12), s.Align(s.Center), s.Margin(0, 0, 18, 0)).Children(func() {
				brandMarkIcon(40)
				ui.Column().Style(s.Gap(3)).Children(func() {
					ui.Text("Godis").Style(s.FontSize(18), s.FontWeight(s.Bold), s.LetterSpacing(-0.02), s.TextColor(cInk))
					ui.Text("Redis Studio · a focused desktop client").Style(s.FontSize(11.5), s.TextColor(cInk3))
				})
			})
			ui.Text("Browse keyspaces, inspect values, and run commands across standalone, Sentinel, and Cluster Redis servers — read-only by default.").Style(
				s.FontSize(12), s.TextColor(cInk2), s.LineHeight(1.6))
			ui.Column().Style(s.Gap(6), s.Margin(14, 0, 18, 0)).Children(func() {
				items := []struct {
					k    string
					rows [][]string
				}{
					{"Version", [][]string{{version.Version}}},
					{"License", [][]string{{"AGPL-3.0-only"}}},
					{"Modes", [][]string{{"Auto / Standalone", "Sentinel / Cluster"}}},
					{"Shortcuts", [][]string{
						{shortcutHint("K") + " search", shortcutHint("J") + " CLI", shortcutHint("↵") + " save"},
						{shortcutHint("N") + " new connection", shortcutHint("R") + " refresh"},
					}},
				}
				for _, item := range items {
					it := item
					ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Padding(9, 12), s.Radius(10), s.Background(cWell)).Children(func() {
						ui.Text(it.k).Style(s.Width(76), s.NoShrink(true), s.FontSize(12), s.TextColor(cInk3))
						ui.Column().Style(s.Gap(3), s.Grow(1)).Children(func() {
							for _, pair := range it.rows {
								ui.Row().Style(s.Gap(16), s.Align(s.Center)).Children(func() {
									for _, v := range pair {
										ui.Text(v).Style(s.Font(cMono), s.FontSize(11.5), s.TextColor(cInk2))
									}
								})
							}
						})
					})
				}
				// Updates: the updater plugin's native window, or a note for
				// installs that a package manager upgrades (Homebrew).
				ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Padding(4, 12, 4, 12)).Children(func() {
					ui.Text("Updates").Style(s.Width(76), s.NoShrink(true), s.FontSize(12), s.TextColor(cInk3))
					if a.updateNote != "" {
						ui.Text(a.updateNote).Style(s.Font(cMono), s.FontSize(10.5), s.TextColor(cInk3), s.Grow(1), s.LineHeight(1.4))
					} else {
						ui.Button("Check for updates").Label("Check for updates").Tooltip("Check for a newer version of Godis").Style(
							s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(7),
							s.Height(28), s.Padding(0, 10), s.Radius(8), s.BorderWidth(0),
							s.Background(cWell), s.TextColor(cInk2), s.FontSize(11.5), s.FontWeight(s.Medium),
							s.Hover(s.Background(cFill), s.TextColor(cInk)),
						).OnClick(func() {
							if a.checkUpdates != nil {
								a.checkUpdates()
							}
						}).Children(func() {
							ui.Icon(iconRefresh).Style(s.Width(12), s.Height(12))
							ui.Text("Check for updates…").Style(s.FontSize(11.5))
						})
					}
				})
			})
		},
		func() {
			ui.Spacer()
			ui.Button("Done").Style(primaryBtnStyle).OnClick(func() { a.aboutOpen.Set(false) })
		},
	)
}
