package app

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"godis/internal/redisx"
)

var (
	miniBtnStyle = s.Of(
		s.Width(26), s.Height(26), s.Padding(0), s.Radius(7),
		s.BorderWidth(0), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
		s.Background(s.Transparent), s.TextColor(cInk3),
		s.Hover(s.Background(cAccentSoft), s.TextColor(cAccent)),
	)
	sheetCopyStyle = s.Of(
		iconBtnBareStyle,
		s.Background(cSurface), s.TextColor(cInk2),
		s.Shadow(s.BoxShadow{Y: 1, Blur: 3, Color: cPillShadow2}, s.BoxShadow{Y: 4, Blur: 12, Color: cPillShadow}),
		s.Hover(s.Background(cFillHover), s.TextColor(cInk)),
	)
)

// inspector is the right-hand surface: server overview, key inspector and
// the CLI drawer docked at the bottom.
func (a *App) inspector() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.Background(cSurface)).Children(func() {
		ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Overflow(s.Clip)).Children(func() {
			ui.Show(func() bool { return a.selKey.Get() == "" }, a.serverView, func() {
				ui.Show(func() bool { return a.val.Get() == nil && a.valErr.Get() == "" }, a.valueEmpty, func() {
					ui.Show(func() bool { return a.valErr.Get() != "" }, a.valueError, a.valueBody)
				})
			})
		})
		a.cliDrawer()
	})
}

// ---------------------------------------------------------------------------
// server overview
// ---------------------------------------------------------------------------

func (a *App) serverView() {
	ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(30, 28)).Children(func() {
			ui.Row().Style(s.Gap(14), s.Align(s.Center), s.MinWidth(0)).Children(func() {
				ui.Box().Style(s.Width(44), s.Height(44), s.Radius(12), s.Background(cLiveSoft),
					s.TextColor(cLive), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
					ui.Icon(iconServer).Style(s.Width(20), s.Height(20))
				})
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
					ui.Row().Style(s.Gap(8), s.Align(s.Center), s.MinWidth(0)).Children(func() {
						ui.Text(a.nameLabel).Style(s.FontSize(17), s.FontWeight(s.Bold), s.LetterSpacing(-0.015), s.SingleLine(true))
						ui.Dynamic(func() { a.envTagBadge(a.envTag.Peek()) })
					})
					ui.Text(a.addrLabel).Style(s.Font(cMono), s.FontSize(11.5), s.TextColor(cInk3), s.SingleLine(true))
				})
				ui.Row().Style(
					s.Gap(6), s.Align(s.Center), s.Padding(6, 10), s.Radius(8), s.NoShrink(true),
					s.When(func() bool { return a.reconnecting.Get() },
						s.Background(cAmberSoft), s.TextColor(cAmber)),
					s.When(func() bool { return !a.reconnecting.Get() },
						s.Background(cLiveSoft), s.TextColor(cLive)),
				).Children(func() {
					ui.Box().Style(s.Width(6), s.Height(6), s.Radius(999),
						s.When(func() bool { return a.reconnecting.Get() }, s.Background(cAmber)),
						s.When(func() bool { return !a.reconnecting.Get() }, s.Background(cLive)))
					ui.Text(func() string {
						if a.reconnecting.Get() {
							return "Reconnecting…"
						}
						return "Connected"
					}).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.NoWrap(true))
				})
			})
			ui.Box().Style(
				s.Columns(s.Repeat(3, s.Fr(1))), s.Gap(10), s.Margin(26, 0, 0, 0), s.Width(s.Fill),
			).Children(func() {
				// The tiles read stats and totalKeys, both filled after the
				// first frame; Dynamic rebuilds them when either changes.
				ui.Dynamic(func() {
					for _, tile := range a.serverTiles() {
						tile := tile
						ui.Column().Style(s.Padding(14, 16), s.Radius(12), s.Background(cWell), s.MinWidth(0)).Children(func() {
							ui.Text(tile.label).Style(s.FontSize(11), s.TextColor(cInk3), s.NoWrap(true))
							ui.Text(tile.value).Style(s.Font(cMono), s.FontSize(15), s.FontWeight(s.Semibold),
								s.TextColor(cInk), s.SingleLine(true), s.Margin(6, 0, 0, 0)).Tooltip(tile.value)
						})
					}
				})
			})
			if nodes := a.connInfo().Nodes; len(nodes) > 0 {
				a.clusterNodesSection(nodes)
			}
			ui.Text("Select a key in the keyspace to inspect its value, or open the CLI from the top bar to run Redis commands.").Style(
				s.FontSize(11.5), s.TextColor(cInk3), s.LineHeight(1.6), s.Margin(24, 0, 0, 0))
		})
	})
}

// clusterNodesSection lists every node of a cluster with its address, role
// and slots (or master for a replica). The profile may hold only one seed
// address; the rest is discovered from CLUSTER SLOTS when connecting.
func (a *App) clusterNodesSection(nodes []redisx.ClusterNode) {
	ui.Column().Style(s.Margin(26, 0, 0, 0), s.Gap(6)).Children(func() {
		ui.Text(fmt.Sprintf("Cluster nodes · %d", len(nodes))).Style(
			s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(cInk3))
		for _, n := range nodes {
			n := n
			role, roleStyle := "replica", s.Of(chipStyle, s.Background(cFill), s.TextColor(cInk3))
			detail := "replica of " + n.Master
			if n.Role == "master" {
				role, roleStyle = "master", s.Of(chipStyle, s.Background(cLiveSoft), s.TextColor(cLive))
				detail = fmt.Sprintf("%d slots", n.Slots)
			}
			ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Padding(9, 12), s.Radius(10),
				s.Background(cWell), s.Width(s.Fill), s.MinWidth(0)).Children(func() {
				ui.Box().Style(roleStyle).Children(func() { ui.Text(role) })
				ui.Text(n.Addr).Style(s.Font(cMono), s.FontSize(11.5), s.TextColor(cInk),
					s.SingleLine(true), s.Grow(1), s.MinWidth(0)).Tooltip(n.Addr)
				ui.Text(detail).Style(s.Font(cMono), s.FontSize(10.5), s.TextColor(cInk3), s.NoShrink(true))
			})
		}
	})
}

type statTile struct{ label, value string }

func (a *App) serverTiles() []statTile {
	st := a.stats.Get()
	info := a.connInfo()
	v := st.Version
	if v == "" {
		v = info.Version
	}
	if v == "" {
		v = "—"
	}
	dash := func(s string) string {
		if s == "" {
			return "—"
		}
		return s
	}
	keys := itoa64(int64(a.totalKeys.Get()))
	clients := dash(st.ConnectedClients)
	mem := dash(st.UsedMemory)
	uptime := dash(st.Uptime)
	addr := a.addrLabel.Peek()
	port := dash(st.TCPPort)
	if port == "—" {
		parts := strings.Split(addr, ",")
		if idx := strings.LastIndex(parts[0], ":"); idx >= 0 {
			port = parts[0][idx+1:]
		}
	}
	switch a.mode {
	case redisx.ModeCluster:
		return []statTile{
			{"Redis version", v}, {"Mode", "Cluster"},
			{"Master shards", itoa64(int64(max(info.Masters, len(a.roots.Get()))))}, {"Hash slots", "16384"},
			{"Keys", keys}, {"Address", addr},
			{"Connected clients", clients}, {"Used memory", mem}, {"Uptime", uptime},
		}
	case redisx.ModeSentinel:
		return []statTile{
			{"Redis version", v}, {"Mode", "Sentinel"},
			{"Master", a.conn.Profile().MasterName}, {"Replicas", itoa64(int64(info.Replicas))},
			{"Databases", itoa64(int64(info.Databases))}, {"Keys", keys},
			{"Address", addr}, {"Connected clients", clients}, {"Uptime", uptime},
		}
	}
	mode := "Standalone"
	if a.conn != nil {
		mode = a.modeLabel.Peek()
	}
	return []statTile{
		{"Redis version", v}, {"Connection mode", mode}, {"Address", addr},
		{"Databases", itoa64(int64(info.Databases))}, {"Keys", keys}, {"Connected clients", clients},
		{"Used memory", mem}, {"Uptime", uptime}, {"TCP port", port},
	}
}

func (a *App) valueEmpty() {
	ui.Column().Style(stFill, s.Align(s.Center), s.Justify(s.Center), s.Padding(30), s.Gap(10)).Children(func() {
		ui.Box().Style(s.Width(34), s.Height(34), s.Radius(10), s.Background(cAccentSoft),
			s.TextColor(cAccent), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Icon(iconKey).Style(s.Width(18), s.Height(18))
		})
		ui.Text(func() string {
			if a.valLoading.Get() || a.selKey.Get() != "" {
				return "Loading…"
			}
			return "Select a key"
		}).Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(cInk2))
		ui.Text("Choose a key from the keyspace to inspect its value.").Style(
			s.FontSize(12), s.TextColor(cInk3), s.LineHeight(1.6), s.MaxWidth(280), s.TextAlign(s.Center))
	})
}

func (a *App) valueError() {
	ui.Column().Style(stFill, s.Align(s.Center), s.Justify(s.Center), s.Gap(10), s.Padding(24)).Children(func() {
		ui.Box().Style(s.Width(48), s.Height(48), s.Radius(14), s.Background(cAccentSoft),
			s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Icon(iconAlert).Style(s.Width(22), s.Height(22), s.TextColor(cAccent))
		})
		ui.Text(a.valErr).Style(s.FontSize(12), s.TextColor(cInk2), s.TextAlign(s.Center))
		ui.Button("Retry").Style(btnStyle).OnClick(a.reloadValue)
	})
}

func (a *App) valueBody() {
	ui.DynamicOn(func() string {
		v := a.val.Get()
		typ := ""
		if v != nil {
			typ = v.Type
		}
		return fmt.Sprintf("%d|%s", a.valVersion.Get(), typ)
	}, func(key string) {
		v := a.val.Peek()
		if v == nil {
			return
		}
		switch v.Type {
		case "string":
			a.stringBody(v)
		case "hash", "list", "set", "zset", "stream":
			a.collectionBody(v)
		default:
			ui.Column().Style(stFill, s.Align(s.Center), s.Justify(s.Center), s.Padding(24)).Children(func() {
				ui.Text("This view cannot show "+v.Type+" keys yet").Style(s.FontSize(12), s.TextColor(cInk3))
			})
		}
	})
}

// ---------------------------------------------------------------------------
// key header
// ---------------------------------------------------------------------------

func (a *App) keyHeader(v *redisx.KeyValue, extraMeta func()) {
	ui.Row().Style(s.Padding(22, 28, 14), s.Gap(16), s.Align(s.Start)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.Row().Style(s.Gap(11), s.Align(s.Center), s.MinWidth(0)).Children(func() {
				ui.Box().Style(s.Width(34), s.Height(34), s.Radius(10), s.Background(cAccentSoft),
					s.TextColor(cAccent), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
					ui.Icon(iconKey).Style(s.Width(15), s.Height(15))
				})
				// Click the key name in the inspector header to copy it.
				ui.Text(v.Key).Label("Copy key name").Tooltip(v.Key+" (click to copy)").Style(
					s.Font(cMono), s.FontSize(15.5), s.FontWeight(s.Semibold),
					s.LetterSpacing(-0.015), s.SingleLine(true), s.Grow(1), s.MinWidth(0),
					s.Cursor(s.CursorPointer), s.Hover(s.TextColor(cAccent)),
				).OnClick(a.copyKeyName)
			})
			ui.Row().Style(s.Gap(14), s.Margin(10, 0, 0, 45), s.Wrap(true), s.Align(s.Center)).Children(func() {
				ui.Box().Style(chipStyle, s.Background(typeTint(v.Type)), s.TextColor(typeColor(v.Type))).Children(func() {
					ui.Text(shortType(v.Type))
				})
				metaItem(iconClock, func() string {
					if v.TTL > 0 {
						return fmt.Sprintf("Expires in %ds", v.TTL)
					}
					return "No expiry"
				}, false)
				mem := v.Size
				if mem == 0 && v.Type == "string" {
					mem = int64(len(v.Str))
				}
				big := mem >= 1024
				metaItem(iconMemory, func() string {
					if big {
						return fmt.Sprintf("%d bytes · big key", mem)
					}
					return fmt.Sprintf("%d bytes", mem)
				}, true, big)
				if extraMeta != nil {
					extraMeta()
				}
			})
		})
		ui.Row().Style(s.Gap(4), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			keyAction(iconPencil, "Edit value", "Edit value", a.editValue, false)
			keyAction(iconCopy, "Copy value", "Copy value", a.copyValue, false)
			keyAction(iconRefresh, "Reload value", "Reload value", a.reloadValueWithToast, false)
			ttlBtn := keyAction(iconClock, "Time to live", "Time to live", a.askTTL, false)
			a.ttlPopover(ttlBtn)
			moreBtn := keyAction(iconMore, "More key actions", "More key actions",
				func() { a.keyMenuOpen.Set(!a.keyMenuOpen.Peek()) }, false)
			a.keyMenu(moreBtn)
			keyAction(iconTrash, "Delete key", "Delete key", a.askDeleteKey, true).
				Disabled(func() bool { return !a.writable.Get() })
		})
	})
}

func metaItem(icon *ui.SVG, text func() string, mono bool, big ...bool) {
	st := s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(5),
		s.FontSize(11.5), s.TextColor(cInk3), s.NoWrap(true),
	)
	if mono {
		st = s.Of(st, s.Font(cMono), s.FontSize(11))
	}
	if len(big) > 0 && big[0] {
		st = s.Of(st, s.TextColor(cAccent), s.FontWeight(s.Semibold))
	}
	ui.Row().Style(st).Children(func() {
		ui.Icon(icon).Style(s.Width(12), s.Height(12))
		ui.Text(text)
	})
}

func keyAction(icon *ui.SVG, label, tip string, fn func(), danger bool) ui.Element {
	st := iconBtnStyle
	if danger {
		st = iconBtnDangerStyle
	}
	b := ui.Button("").Label(label).Tooltip(tip).Style(st)
	b.OnClick(fn)
	b.Children(func() { ui.Icon(icon).Style(s.Width(15), s.Height(15)) })
	return b
}

// keyMenu is the ⋯ popover of key operations.
func (a *App) keyMenu(anchor ui.Element) {
	ui.PopoverBase(anchor, a.keyMenuOpen, func(panel ui.Element) {
		panel.Style(s.Width(216), s.Padding(6), s.Radius(12), s.Background(cSurface),
			s.Shadow(s.BoxShadow{Y: 14, Blur: 40, Color: cMenuShadow}))
		item := func(label string, icon *ui.SVG, disabled func() bool, fn func()) {
			b := ui.Button("").Label(label).Tooltip(func() string {
				if disabled != nil && disabled() {
					return "Switch to Writable first"
				}
				return ""
			}).Style(
				s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Start), s.Gap(9), s.Width(s.Fill),
				s.Padding(9, 11), s.Radius(8), s.BorderWidth(0), s.Background(s.Transparent),
				s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(cInk2),
				s.Hover(s.Background(cFill), s.TextColor(cInk)),
				s.Disabled(s.Opacity(0.4)),
			)
			if disabled != nil {
				b.Disabled(disabled)
			}
			b.OnClick(func() { a.keyMenuOpen.Set(false); fn() })
			b.Children(func() { ui.Icon(icon).Style(s.Width(14), s.Height(14)); ui.Text(label).Style(s.FontSize(12)) })
		}
		ro := func() bool { return !a.writable.Get() }
		item("Rename key…", iconPencil, ro, a.askRename)
		item("Copy key…", iconCopy, ro, a.askCopy)
		ui.Box().Style(s.Height(6))
		item("Copy value", iconCopy, nil, a.copyValue)
		item("Copy key name", iconKey, nil, a.copyKeyName)
		ui.Box().Style(s.Height(6))
		item("Export key…", iconExport, nil, a.askExportKey)
	}, ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: 6})
}

// ttlPopover is the time-to-live popover anchored on the clock action.
func (a *App) ttlPopover(anchor ui.Element) {
	ui.PopoverBase(anchor, a.ttlOpen, func(panel ui.Element) {
		panel.Style(s.Width(252), s.Padding(14, 16), s.Radius(12), s.Background(cSurface),
			s.Shadow(s.BoxShadow{Y: 14, Blur: 40, Color: cMenuShadow}))
		ui.Text("Time to live").Style(s.FontSize(11.5), s.FontWeight(s.Semibold), s.Margin(0, 0, 6, 0))
		ui.Text(func() string {
			v := a.val.Get()
			if v != nil && v.TTL > 0 {
				return fmt.Sprintf("Expires in %d seconds.", v.TTL)
			}
			return "No expiry — this key stays until deleted."
		}).Style(s.FontSize(11.5), s.TextColor(cInk2), s.LineHeight(1.5), s.Margin(0, 0, 10, 0))
		ui.Row().Style(s.Gap(6), s.Margin(0, 0, 12, 0)).Children(func() {
			for _, p := range []struct {
				label string
				sec   int64
			}{{"1m", 60}, {"1h", 3600}, {"24h", 86400}, {"7d", 604800}} {
				p := p
				ui.Button(p.label).Style(
					s.Grow(1), s.Height(28), s.Padding(0), s.Radius(7), s.BorderWidth(0),
					s.Font(cMono), s.FontSize(11), s.FontWeight(s.Semibold),
					s.Background(cFill), s.TextColor(cInk2),
					s.Hover(s.Background(cFillHover), s.TextColor(cInk)),
					s.When(func() bool { return a.ttlInput.Get() == itoa64(p.sec) },
						s.Background(cAccentSoft), s.TextColor(cAccent)),
				).OnClick(func() { a.setTTLPreset(p.sec) })
			}
		})
		ui.Text("Expire in seconds").Style(paneLbl, s.Margin(0, 0, 6, 0))
		ttlInp := ui.TextInput(a.ttlInput).Placeholder("e.g. 3600").Keyboard(ui.KeyboardNumber).
			OnSubmit(a.applyTTL).Style(inputSmStyle, s.Height(36), s.Font(cMono), s.FontSize(11.5))
		ttlInp.Label("TTL seconds")
		ui.Text(func() string { return a.ttlPreviewText() }).Style(
			s.Font(cMono), s.FontSize(10.5), s.TextColor(cInk3), s.Margin(8, 0, 0, 0), s.LineHeight(1.5))
		ui.Row().Style(s.Gap(6), s.Margin(10, 0, 0, 0)).Children(func() {
			ui.Button("Cancel").Style(btnStyle, s.Height(30), s.Padding(0, 12), s.FontSize(11)).
				OnClick(func() { a.ttlOpen.Set(false) })
			ui.Button("Set TTL").Style(primaryBtnStyle, s.Height(30), s.Padding(0, 13), s.FontSize(11)).
				OnClick(a.applyTTL)
		})
	}, ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: 8})
}
