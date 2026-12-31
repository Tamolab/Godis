package app

import (
	"fmt"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"godis/internal/redisx"
)

// ---------------------------------------------------------------------------
// new key dialog
// ---------------------------------------------------------------------------

func (a *App) newKeyDialogView() {
	ui.DialogBase(a.newKeyOpen, func(back, panel ui.Element) {
		back.Style(dlgBackdropStyle)
		panel.Style(dlgSmallStyle)
		ui.Row().Style(s.Align(s.Start), s.Gap(12)).Children(func() {
			ui.Text("New key").Style(dlgTitleStyle, s.Grow(1))
			dlgButtonClose(func() { a.newKeyOpen.Set(false) })
		})
		ui.Text(fmt.Sprintf("Add a key to %s.", a.newKeyScope.Label)).Style(dlgDescStyle)

		typ := ui.NewSignal("string")
		name := ui.NewSignal("")
		v1 := ui.NewSignal("")
		v2 := ui.NewSignal("")
		ttl := ui.NewSignal("")

		create := func() {
			key := strings.TrimSpace(name.Peek())
			if key == "" {
				a.newKeyErr.Set("Enter a key name.")
				return
			}
			spec := redisx.CreateSpec{Key: key, Type: typ.Peek()}
			switch spec.Type {
			case "string", "list", "set", "stream":
				spec.Value = v1.Peek()
			case "hash":
				spec.Field = v1.Peek()
				spec.Value = v2.Peek()
				if spec.Field == "" {
					a.newKeyErr.Set("A hash key needs a field name")
					return
				}
			case "zset":
				spec.Value = v1.Peek()
				if t := strings.TrimSpace(v2.Peek()); t != "" {
					score, err := strconv.ParseFloat(t, 64)
					if err != nil {
						a.newKeyErr.Set("Score must be a number")
						return
					}
					spec.Score = score
				}
			}
			if t := strings.TrimSpace(ttl.Peek()); t != "" {
				n, err := strconv.ParseInt(t, 10, 64)
				if err != nil || n <= 0 {
					a.newKeyErr.Set("TTL must be a positive number of seconds, or empty")
					return
				}
				spec.TTL = n
			}
			a.newKeyErr.Set("")
			a.createKey(spec)
		}

		dlgField("Key name", func() {
			ui.TextInput(name).Placeholder("e.g. user:test:0002").AutoFocus().
				Style(inputStyle, monoInput).Label("New key name")
			dlgError(a.newKeyErr)
		})
		dlgField("Type", func() {
			ui.SelectNamed(typ, []string{"string", "hash", "list", "set", "zset", "stream"}, func(v string) string {
				switch v {
				case "string":
					return "String"
				case "hash":
					return "Hash"
				case "list":
					return "List"
				case "set":
					return "Set"
				case "zset":
					return "Sorted set"
				default:
					return "Stream"
				}
			}).Style(inputStyle).Label("Key type")
		})
		ui.Show(func() bool {
			switch typ.Get() {
			case "string", "list", "set", "stream":
				return true
			}
			return false
		}, func() {
			dlgField("Value", func() {
				ui.TextArea(v1).Placeholder("wang").Style(dlgTextAreaStyle, s.MinHeight(72)).Label("Key value")
			})
		})
		ui.Show(func() bool { return typ.Get() == "hash" }, func() {
			ui.Row().Style(s.Gap(12), s.Align(s.Start), s.Margin(0, 0, 15)).Children(func() {
				dlgField("Field", func() {
					ui.TextInput(v1).Placeholder("field").Style(inputStyle).Label("Hash field")
				}).Style(s.Grow(1))
				dlgField("Value", func() {
					ui.TextInput(v2).Placeholder("value").Style(inputStyle).Label("Field value")
				}).Style(s.Grow(1))
			})
		})
		ui.Show(func() bool { return typ.Get() == "zset" }, func() {
			ui.Row().Style(s.Gap(12), s.Align(s.Start), s.Margin(0, 0, 15)).Children(func() {
				dlgField("Member", func() {
					ui.TextInput(v1).Placeholder("Member").Style(inputStyle).Label("Sorted set member")
				}).Style(s.Grow(1))
				dlgField("Score", func() {
					ui.TextInput(v2).Placeholder("0").Keyboard(ui.KeyboardNumber).Style(inputStyle).Label("Score value")
				}).Style(s.Grow(1))
			})
		})
		dlgField("TTL (seconds, optional)", func() {
			ui.TextInput(ttl).Placeholder("Empty means no expiry").Keyboard(ui.KeyboardNumber).
				Style(inputStyle, monoInput, s.Width(180)).Label("TTL")
		})
		ui.Row().Style(dlgFootStyle, s.Margin(16, 0, 0, 0)).Children(func() {
			ui.Spacer()
			ui.Button("Cancel").Style(ghostBtnStyle).OnClick(func() { a.newKeyOpen.Set(false) })
			ui.Button("Create key").Style(primaryBtnStyle).OnClick(create)
		})
	})
}

// ---------------------------------------------------------------------------
// rename and copy dialogs
// ---------------------------------------------------------------------------

func (a *App) keyOpsDialogs() {
	a.dlgDialog(a.renameOpen, dlgSmallStyle, "Rename Key",
		"Current key: "+short(a.selKey.Peek()),
		func() {
			dlgField("New full key name", func() {
				ui.TextInput(a.renameInput).Placeholder("e.g. user:1001:new").OnSubmit(a.applyRename).AutoFocus().
					Style(inputStyle, monoInput).Label("New key name")
				dlgError(a.renameErr)
			})
			ui.Text("Renames in place (RENAME). In cluster mode the old and new keys must be in the same slot (use the same {hash tag}).").Style(
				fldHint, s.Margin(-6, 0, 0, 0))
		},
		func() {
			ui.Spacer()
			ui.Button("Cancel").Style(ghostBtnStyle).OnClick(func() { a.renameOpen.Set(false) })
			ui.Button("Rename").Style(primaryBtnStyle).OnClick(a.applyRename)
		},
	)

	a.dlgDialog(a.copyOpen, dlgSmallStyle, "Copy Key",
		"Current key: "+short(a.selKey.Peek()),
		func() {
			dlgField("Copy to (full key name)", func() {
				ui.TextInput(a.copyInput).Placeholder("Full name of the new key").OnSubmit(a.applyCopy).AutoFocus().
					Style(inputStyle, monoInput).Label("Target key name")
				dlgError(a.copyErr)
			})
			ui.Text("Copies to a new key (COPY) without overwriting an existing key. In cluster mode both keys must be in the same slot.").Style(
				fldHint, s.Margin(-6, 0, 0, 0))
		},
		func() {
			ui.Spacer()
			ui.Button("Cancel").Style(ghostBtnStyle).OnClick(func() { a.copyOpen.Set(false) })
			ui.Button("Copy").Style(primaryBtnStyle).OnClick(a.applyCopy)
		},
	)
}

// ---------------------------------------------------------------------------
// stream entry dialog (XADD)
// ---------------------------------------------------------------------------

func (a *App) streamAddDialogView() {
	a.dlgDialog(a.streamAddOpen, dlgSmallStyle, "Add Stream Entry",
		"Key: "+short(a.selKey.Peek())+" · XADD",
		func() {
			dlgField("Entry ID", func() {
				ui.TextInput(a.streamID).Placeholder("* lets the server assign a time-based ID").AutoFocus().
					Style(inputStyle, monoInput, s.Width(200)).Label("Stream entry ID")
			})
			dlgField("Fields and values (one field=value per line)", func() {
				ui.TextArea(a.streamFields).Placeholder("type=login\nuser=alice").
					Style(dlgTextAreaStyle, s.MinHeight(96)).Label("Fields and values")
				dlgError(a.streamAddErr)
			})
			ui.Text("Appended to the end of the stream. With ID *, the server generates a time-based ID (an explicit ID such as 0-0 also works).").Style(
				fldHint, s.Margin(-6, 0, 0, 0))
		},
		func() {
			ui.Spacer()
			ui.Button("Cancel").Style(ghostBtnStyle).OnClick(func() { a.streamAddOpen.Set(false) })
			ui.Button("Add").Style(primaryBtnStyle).OnClick(a.applyStreamAdd)
		},
	)
}

// ---------------------------------------------------------------------------
// import / export JSON dialogs
// ---------------------------------------------------------------------------

func (a *App) transferDialogs() {
	a.dlgDialog(a.exportOpen, dlgPanelStyle, "Export connections",
		"Download saved connections as JSON, or copy the text to your clipboard. Passwords are excluded when redacted.",
		func() {
			ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Background(cWell), s.Padding(11, 13),
				s.Radius(10), s.Margin(0, 0, 14)).Children(func() {
				ui.Checkbox(a.ioRedact, "Exclude passwords & SSH passphrases").
					OnChange(func() { a.setRedact(a.ioRedact.Get()) }).
					Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(cInk2))
			})
			ui.TextArea(a.ioText).ReadOnly(true).Style(dlgJSONStyle).Label("Export JSON")
			dlgError(a.ioErr)
		},
		func() {
			ui.Spacer()
			ui.Button("Cancel").Style(ghostBtnStyle).OnClick(func() { a.exportOpen.Set(false) })
			ui.Button("Copy JSON").OnClick(a.copyExportJSON)
			ui.Button("Download .json").Style(primaryBtnStyle).OnClick(a.downloadExport)
		},
	)

	a.dlgDialog(a.importOpen, dlgPanelStyle, "Import connections",
		"Paste connection JSON or choose a .json file. Entries with the same ID are updated, missing passwords are kept, and the rest are appended.",
		func() {
			ui.TextArea(a.ioText).Placeholder(`[{"name":"Local dev","address":"127.0.0.1:6379","mode":"Auto","env":"Local"}]`).
				Style(dlgJSONStyle).Label("Import JSON")
			dlgError(a.ioErr)
			ui.Button("Choose .json file").Style(
				s.Gap(6), s.Padding(0), s.Radius(0), s.BorderWidth(0), s.Background(s.Transparent),
				s.FontSize(11.5), s.FontWeight(s.Semibold), s.TextColor(cAccent),
				s.Hover(s.Background(s.Transparent), s.TextColor(cAccentHover)),
				s.Margin(12, 0, 0, 0),
			).OnClick(a.chooseImportFile).Children(func() {
				ui.Icon(iconImport).Style(s.Width(13), s.Height(13))
				ui.Text("Choose .json file")
			})
		},
		func() {
			ui.Spacer()
			ui.Button("Cancel").Style(ghostBtnStyle).OnClick(func() { a.importOpen.Set(false) })
			ui.Button("Import connections").Style(primaryBtnStyle).OnClick(a.applyImport)
		},
	)
}

// ---------------------------------------------------------------------------
// collection entry preview dialog
// ---------------------------------------------------------------------------

// entryDialogView shows the full text of a collection entry when its value
// cell is clicked in the table, which only has room for one line per row.
func (a *App) entryDialogView() {
	ui.DialogBase(a.entryOpen, func(back, panel ui.Element) {
		back.Style(dlgBackdropStyle)
		panel.Style(dlgEntryStyle)
		ui.Row().Style(s.Align(s.Start), s.Gap(12)).Children(func() {
			ui.Text(a.entryTitle).Style(dlgTitleStyle, s.Grow(1), s.SingleLine(true), s.MinWidth(0))
			dlgButtonClose(func() { a.entryOpen.Set(false) })
		})
		ui.Text(a.entryMeta).Style(dlgDescStyle)
		ui.TextArea(a.entryValue).ReadOnly(true).Style(dlgEntryArea).Label("Entry value")
		ui.Row().Style(dlgFootStyle, s.Margin(16, 0, 0, 0)).Children(func() {
			ui.Spacer()
			ui.Button("Copy value").Style(ghostBtnStyle).OnClick(func() {
				if a.c == nil {
					return
				}
				a.c.Clipboard().SetText(a.entryValue.Peek())
				a.c.Toast("Value copied")
			})
			ui.Button("Close").Style(primaryBtnStyle).OnClick(func() { a.entryOpen.Set(false) })
		})
	})
}
