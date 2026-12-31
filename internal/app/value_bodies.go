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
// string inspector
// ---------------------------------------------------------------------------

func formatterName(v string) string {
	switch v {
	case "json":
		return "JSON"
	case "hex":
		return "Hex"
	case "base64":
		return "Base64"
	case "gzip":
		return "Gzip"
	}
	return "Raw"
}

func (a *App) stringBody(v *redisx.KeyValue) {
	dirty := ui.NewMemo(func() bool {
		cur := a.val.Get()
		if cur == nil || cur.Type != "string" || cur.Truncated {
			return false
		}
		return a.strDraft.Get() != formatStringValue(cur.Str, a.formatter.Get())
	})
	editable := func() bool {
		return a.writable.Get() && !v.Truncated && editableFormat(a.formatter.Get())
	}
	a.keyHeader(v, nil)
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Padding(4, 28, 18)).Children(func() {
		ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Radius(16),
			s.Background(cWell), s.BorderWidth(1), s.BorderColor(s.Transparent), s.Overflow(s.Clip),
			s.FocusWithin(s.BorderColor(cFocusBorderSheet))).Children(func() {
			ui.Row().Style(s.Padding(14, 18, 6, 22), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(10)).Children(func() {
				ui.Text("Value").Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(cInk2))
				ui.Row().Style(s.Gap(9), s.Align(s.Center)).Children(func() {
					ui.Text(func() string {
						mode := a.formatter.Get()
						if mode != "raw" {
							return "UTF-8 · string · " + strings.ToUpper(mode)
						}
						return "UTF-8 · string"
					}).Style(s.Font(cMono), s.FontSize(10.5), s.TextColor(cInk3), s.NoWrap(true))
					sel := ui.SelectNamed(a.formatter, []string{"raw", "json", "hex", "base64", "gzip"}, formatterName).
						Label("Value formatter").Tooltip("Value formatter").Style(
						s.Height(26), s.Radius(7), s.Padding(0, 6, 0, 9), s.Gap(3),
						s.BorderWidth(0), s.Background(cSurface), s.MinWidth(0),
						s.FontSize(10.5), s.TextColor(cInk2),
						s.Shadow(s.BoxShadow{Y: 1, Blur: 3, Color: cPillShadow2}, s.BoxShadow{Y: 4, Blur: 12, Color: cPillShadow}),
					)
					sel.OnChange(func() { a.setFormatter(a.formatter.Peek()) })
					copyBtn := ui.Button("").Label("Copy value").Tooltip("Copy value").Style(sheetCopyStyle).
						OnClick(a.copyValue)
					copyBtn.Children(func() {
						ui.Show(a.copyDone, func() {
							ui.Icon(iconCheck).Style(s.Width(13), s.Height(13), s.TextColor(cLive))
						}, func() {
							ui.Icon(iconCopy).Style(s.Width(13), s.Height(13))
						})
					})
				})
			})
			ui.Show(func() bool { return v.Truncated }, func() {
				ui.Row().Style(s.Margin(2, 18, 10, 22), s.Padding(9, 12), s.Gap(9), s.Align(s.Center),
					s.Radius(10), s.Background(cAmberSoft), s.TextColor(cInk)).Children(func() {
					ui.Icon(iconAlert).Style(s.Width(14), s.Height(14), s.TextColor(cAmber), s.NoShrink(true))
					ui.Text(func() string {
						return fmt.Sprintf("Large value (%s) · showing first %s · not editable yet",
							formatBytes(v.Size), formatBytes(int64(len(v.Str))))
					}).Style(s.FontSize(11.5), s.LineHeight(1.45), s.Grow(1))
					ui.Button("Load all").Style(btnStyle, s.Height(30), s.Padding(0, 11), s.FontSize(11)).
						Disabled(func() bool { return a.valLoading.Get() }).OnClick(a.loadFullString)
				})
			})
			ui.Row().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
				ui.Text("1").Style(s.Width(42), s.Padding(8, 6, 16, 22), s.Font(cMono), s.FontSize(12.5),
					s.LineHeight(1.7), s.TextColor(cGutter), s.NoShrink(true))
				editor := ui.TextArea(a.strDraft).Label("String value").Placeholder("Empty value").
					ReadOnly(func() bool { return !editable() }).Style(
					s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.MinHeight(0),
					s.Font(cMono), s.FontSize(12.5), s.LineHeight(1.7), s.TextColor(cInk),
					s.Background(s.Transparent), s.BorderWidth(0), s.Padding(8, 22, 18, 0),
					s.PlaceholderColor(cGutter), s.BreakAll(true),
					s.Focused(s.BorderWidth(0)), s.Hover(s.BorderWidth(0)),
					s.Disabled(s.TextColor(cInk2)),
				)
				a.focusEditor = func() { editor.Focus() }
				ui.OnCleanup(func() {
					if a.focusEditor != nil {
						a.focusEditor = nil
					}
				})
			})
		})
		ui.Row().Style(s.MinHeight(58), s.Padding(10, 28, 16), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(12)).Children(func() {
			ui.Row().Style(s.Gap(7), s.Align(s.Center), s.MinWidth(0)).Children(func() {
				ui.Show(func() bool { return v.Truncated }, func() {
					ui.Text(func() string {
						return fmt.Sprintf("Showing first %s of %s · click Load all to edit",
							formatBytes(int64(len(v.Str))), formatBytes(v.Size))
					}).Style(s.FontSize(11.5), s.TextColor(cInk3))
				}, func() {
					ui.Show(func() bool { return !a.writable.Get() }, func() {
						ui.Text("Read-only mode · ").Style(s.FontSize(11.5), s.TextColor(cInk3))
						ui.Button("Switch to Writable").Style(
							s.FontSize(11.5), s.FontWeight(s.Semibold), s.TextColor(cAccent),
							s.Padding(0), s.BorderWidth(0), s.Background(s.Transparent),
							s.Underline(true), s.UnderlineOffset(2),
						).OnClick(a.requestWritable)
						ui.Text(" to edit").Style(s.FontSize(11.5), s.TextColor(cInk3))
					}, func() {
						ui.Show(func() bool { return !editableFormat(a.formatter.Get()) }, func() {
							ui.Text(func() string {
								return strings.ToUpper(a.formatter.Get()) + " preview · switch to Raw to edit"
							}).Style(s.FontSize(11.5), s.TextColor(cInk3))
						}, func() {
							ui.Show(dirty.Get, func() {
								ui.Text("Unsaved changes").Style(s.FontSize(11.5), s.TextColor(cWarn))
								ui.Text(" · press ").Style(s.FontSize(11.5), s.TextColor(cInk3))
								ui.Box().Style(s.Padding(2, 5), s.Radius(4), s.Background(cFill)).Children(func() {
									ui.Text(shortcutHint("↵")).Style(s.Font(cMono), s.FontSize(9.5), s.TextColor(cInk3))
								})
								ui.Text(" to save").Style(s.FontSize(11.5), s.TextColor(cInk3))
							}, func() {
								ui.Text("Writable mode · changes are saved explicitly").Style(s.FontSize(11.5), s.TextColor(cInk3))
							})
						})
					})
				})
			})
			ui.Row().Style(s.Gap(8), s.NoShrink(true)).Children(func() {
				canSave := func() bool { return dirty.Get() && editable() }
				ui.Button("Reset").Style(ghostBtnStyle).Disabled(func() bool { return !canSave() }).OnClick(a.resetString)
				ui.Button("Save").Style(primaryBtnStyle).Disabled(func() bool { return !canSave() }).OnClick(a.saveString)
			})
		})
	})
}

// ---------------------------------------------------------------------------
// collection inspector
// ---------------------------------------------------------------------------

var scanCmd = map[string]string{
	"hash":   "HSCAN",
	"list":   "LRANGE",
	"set":    "SSCAN",
	"zset":   "ZSCAN",
	"stream": "XRANGE",
}

func (a *App) collectionBody(v *redisx.KeyValue) {
	unit := "elements"
	if v.Type == "hash" {
		unit = "fields"
	} else if v.Type == "stream" {
		unit = "entries"
	}
	a.keyHeader(v, func() {
		ui.Text(fmt.Sprintf("%d %s", len(v.Pairs), unit)).Style(s.Font(cMono), s.FontSize(11), s.TextColor(cInk3))
	})
	matched := ui.NewMemoFunc(func() []redisx.Pair {
		q := strings.ToLower(strings.TrimSpace(a.entryFilter.Get()))
		out := make([]redisx.Pair, 0, len(v.Pairs))
		for _, p := range v.Pairs {
			if q == "" || strings.Contains(strings.ToLower(p.Field), q) || strings.Contains(strings.ToLower(p.Value), q) {
				out = append(out, p)
			}
		}
		return out
	}, func(x, y []redisx.Pair) bool { return len(x) == len(y) && (len(x) == 0 || &x[0] == &y[0]) })

	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Padding(4, 28, 18), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Radius(16),
			s.Background(cWell), s.BorderWidth(1), s.BorderColor(s.Transparent), s.Overflow(s.Clip),
			s.FocusWithin(s.BorderColor(cFocusBorderSheet))).Children(func() {
			// toolbar
			ui.Row().Style(s.Padding(12, 16), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Height(30), s.Padding(0, 10), s.Gap(6),
					s.Align(s.Center), s.Radius(8), s.Background(cSurface)).Children(func() {
					ui.Icon(iconSearch).Style(s.Width(12), s.Height(12), s.TextColor(cInk3), s.NoShrink(true))
					ui.TextInput(a.entryFilter).Label("Filter entries").Placeholder("Filter "+v.Type+" entries…").Style(
						s.Grow(1), s.MinWidth(0), s.Padding(0), s.BorderWidth(0), s.Background(s.Transparent),
						s.FontSize(11.5), s.PlaceholderColor(cInk3),
						s.Hover(s.BorderWidth(0), s.Background(s.Transparent)),
						s.Focused(s.BorderWidth(0), s.Background(s.Transparent)),
					)
				})
				ui.Text(func() string {
					return fmt.Sprintf("Loaded %d / %d", min(a.entryLoaded.Get(), len(matched.Get())), len(matched.Get()))
				}).Style(s.Font(cMono), s.FontSize(10.5), s.TextColor(cInk3), s.NoWrap(true))
				copyBtn := ui.Button("").Label("Copy entries").Tooltip("Copy entries").Style(sheetCopyStyle).
					OnClick(a.copyValue)
				copyBtn.Children(func() {
					ui.Show(a.copyDone, func() {
						ui.Icon(iconCheck).Style(s.Width(13), s.Height(13), s.TextColor(cLive))
					}, func() {
						ui.Icon(iconCopy).Style(s.Width(13), s.Height(13))
					})
				})
			})
			ui.Show(func() bool { return a.writable.Get() }, func() { a.collectionForm(v) })
			// table
			ui.ScrollView().TrackScroll(a.valScroll).Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0),
				s.Padding(0, 16, 8)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(0)).Children(func() {
					ui.Dynamic(func() {
						ms := matched.Get()
						limit := a.entryLoaded.Get()
						shown := ms[:min(limit, len(ms))]
						if len(shown) == 0 {
							ui.Text("No entries match this filter.").Style(
								s.Padding(24, 14), s.FontSize(12), s.TextColor(cInk3), s.TextAlign(s.Center))
							return
						}
						tracks := func() s.TrackList {
							// A list's second column is just its index (0, 1, 2…),
							// so give it a fixed narrow track instead of a share
							// of the width; otherwise the value is pushed far right.
							if v.Type == "list" {
								if a.writable.Get() {
									return s.Tracks(s.Fixed(36), s.Fixed(64), s.Fr(1).Min(160), s.Fixed(28))
								}
								return s.Tracks(s.Fixed(36), s.Fixed(64), s.Fr(1).Min(160))
							}
							if a.writable.Get() {
								return s.Tracks(s.Fixed(36), s.Fr(1).Min(120), s.Fr(1.6).Min(140), s.Fixed(28))
							}
							return s.Tracks(s.Fixed(36), s.Fr(1).Min(120), s.Fr(1.6).Min(140))
						}
						for i, p := range shown {
							a.entryRow(v, i, p, tracks)
						}
					})
				})
			})
			// footer
			ui.Row().Style(s.Padding(10, 16, 14), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(10)).Children(func() {
				ui.Text(func() string {
					ms := matched.Get()
					done := a.entryLoaded.Get() >= len(ms)
					cur := "0 (done)"
					if !done {
						cur = itoa64(int64(a.entryLoaded.Get()))
					}
					return fmt.Sprintf("%s · batch size 10 · cursor %s", scanCmd[v.Type], cur)
				}).Style(s.Font(cMono), s.FontSize(10), s.TextColor(cInk3), s.SingleLine(true))
				done := func() bool { return a.entryLoaded.Get() >= len(matched.Get()) }
				ui.Button(func() string {
					if done() {
						return "All loaded"
					}
					return "Load next batch"
				}).Style(btnStyle, s.Height(30), s.FontSize(11.5), s.Padding(0, 12)).
					Disabled(done).OnClick(func() { a.entryLoaded.Set(a.entryLoaded.Peek() + 10) })
			})
		})
		ui.Row().Style(s.MinHeight(58), s.Padding(10, 28, 16), s.Align(s.Center)).Children(func() {
			ui.Text(func() string {
				if a.writable.Get() {
					return "Writable mode · add, update and delete entries on the right"
				}
				return "Cursor pagination avoids loading large collections at once. Searches stay client-side on loaded batches."
			}).Style(s.FontSize(11.5), s.TextColor(cInk3))
		})
	})
}

// openEntry shows one collection entry's full value in a modal: the table
// only keeps one line per row, so clicking a value cell opens the whole text.
func (a *App) openEntry(v *redisx.KeyValue, p redisx.Pair) {
	title, meta := "Value", "Entry "+p.Field
	switch v.Type {
	case "list":
		title, meta = "List item "+p.Field, "List index "+p.Field
	case "hash":
		title, meta = "Hash field "+short(p.Field), "Field "+p.Field
	case "set":
		title, meta = "Set member "+short(p.Field), "Member "+p.Field
	case "zset":
		title, meta = "Sorted set member "+short(p.Field), "Member "+p.Field
	case "stream":
		title, meta = "Stream entry "+p.Field, "Entry ID "+p.Field
	}
	a.entryTitle.Set(title)
	a.entryMeta.Set(fmt.Sprintf("%s · %d bytes", meta, len(p.Value)))
	a.entryValue.Set(p.Value)
	a.entryOpen.Set(true)
}

func (a *App) entryRow(v *redisx.KeyValue, i int, p redisx.Pair, tracks func() s.TrackList) {
	trailing := a.writable.Get()
	delLabel := "Delete field " + p.Field
	switch v.Type {
	case "set", "zset":
		delLabel = "Remove member " + p.Field
	case "list":
		delLabel = "Delete item " + p.Field
	case "stream":
		delLabel = "Delete entry " + p.Field
	}
	row := ui.Row().Style(
		s.Columns(tracks), s.Gap(10), s.Align(s.Center), s.MinHeight(36), s.Padding(0, 10), s.Radius(8),
		s.When(func() bool { return i%2 == 0 }, s.Background(cStripe)),
	).Children(func() {
		ui.Text(itoa64(int64(i+1))).Style(s.Font(cMono), s.FontSize(11.5), s.TextColor(cGutter), s.NoWrap(true))
		keyCol := s.Of(s.Font(cMono), s.FontSize(11.5), s.SingleLine(true), s.MinWidth(0), s.TextColor(cInk))
		if v.Type == "stream" {
			keyCol = s.Of(keyCol, s.TextColor(cAccent), s.FontWeight(s.Semibold))
		}
		ui.Text(p.Field).Style(keyCol).Tooltip(p.Field)
		ui.Text(p.Value).Label("View value").Tooltip("Click to view the full value").Style(
			s.Font(cMono), s.FontSize(11.5), s.SingleLine(true), s.MinWidth(0), s.TextColor(cInk2),
			s.Cursor(s.CursorPointer), s.Hover(s.TextColor(cAccent)),
		).OnClick(func() { a.openEntry(v, p) })
		if trailing {
			b := ui.Button("").Label(delLabel).Tooltip("Delete entry").Style(miniBtnStyle).OnClick(func() {
				switch v.Type {
				case "hash":
					a.deleteHashField(p.Field)
				case "set":
					a.removeSetMember(p.Field)
				case "zset":
					a.removeZSetMember(p.Field)
				case "list":
					idx, _ := strconv.ParseInt(p.Field, 10, 64)
					a.deleteListIndex(idx)
				case "stream":
					a.deleteStreamEntry(p.Field)
				}
			})
			b.Children(func() { ui.Icon(iconX).Style(s.Width(13), s.Height(13)) })
		}
	})
	_ = row
}

func entryInput(sig *ui.Signal[string], label, tip string, number bool, onEnter func()) ui.Element {
	inp := ui.TextInput(sig).Placeholder(tip)
	if number {
		inp.Keyboard(ui.KeyboardNumber)
	}
	if onEnter != nil {
		inp.OnSubmit(onEnter)
	}
	el := inp.Style(
		s.Grow(1), s.MinWidth(0), s.Height(34), s.Padding(0, 10), s.Radius(8),
		s.BorderWidth(1), s.BorderColor(s.Transparent), s.Background(cSurface), s.Font(cMono), s.FontSize(11.5),
		s.PlaceholderColor(cInk3),
		s.Hover(s.Background(cSurface)),
		s.Focused(s.BorderColor(cFocusBorder)),
	)
	el.Label(label)
	return el
}

func (a *App) collectionForm(v *redisx.KeyValue) {
	ui.Column().Style(s.Padding(0, 16, 10), s.Gap(6)).Children(func() {
		switch v.Type {
		case "hash":
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				entryInput(a.formA, "Field", "Field", false, nil)
				entryInput(a.formB, "Value", "Value", false, a.saveHashField)
				ui.Button("Save field").Style(btnStyle, s.Height(32), s.Padding(0, 12), s.FontSize(11.5)).OnClick(a.saveHashField)
			})
			ui.Text("An existing field is overwritten (HSET)").Style(s.FontSize(10.5), s.TextColor(cInk3))
		case "set":
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				entryInput(a.formA, "Member", "Member", false, a.addSetMember)
				ui.Button("Add member").Style(btnStyle, s.Height(32), s.Padding(0, 12), s.FontSize(11.5)).OnClick(a.addSetMember)
			})
		case "zset":
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				entryInput(a.formA, "Member", "Member", false, nil)
				entryInput(a.formB, "Score", "Score, e.g. 1.5", true, a.saveZSetMember).Style(s.Grow(0.6))
				ui.Button("Save member").Style(btnStyle, s.Height(32), s.Padding(0, 12), s.FontSize(11.5)).OnClick(a.saveZSetMember)
			})
			ui.Text("An existing member's score is updated (ZADD)").Style(s.FontSize(10.5), s.TextColor(cInk3))
		case "list":
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				entryInput(a.formA, "New element", "New element", false, nil)
				ui.Button("Push left").Style(btnStyle, s.Height(32), s.Padding(0, 12), s.FontSize(11.5)).OnClick(func() { a.pushList(true) })
				ui.Button("Push right").Style(btnStyle, s.Height(32), s.Padding(0, 12), s.FontSize(11.5)).OnClick(func() { a.pushList(false) })
			})
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				entryInput(a.formB, "Index", "Index", true, a.setListIndex).Style(s.Grow(0), s.Width(76))
				entryInput(a.formC, "New value", "New value", false, a.setListIndex)
				ui.Button("Update item").Style(btnStyle, s.Height(32), s.Padding(0, 12), s.FontSize(11.5)).OnClick(a.setListIndex)
			})
			ui.Text("Indices start at 0; the first row pushes an element (LPUSH / RPUSH), the second updates by index (LSET)").Style(
				s.FontSize(10.5), s.TextColor(cInk3))
		case "stream":
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text("Newest first; add entries (XADD) or delete one by ID (XDEL)").Style(
					s.FontSize(10.5), s.TextColor(cInk3), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
				ui.Button("Add entry").Label("Add Stream Entry").Style(btnStyle, s.Height(32), s.Padding(0, 12), s.FontSize(11.5)).
					OnClick(a.askStreamAdd)
			})
		}
	})
}

var _ = redisx.Pair{}
