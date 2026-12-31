package app

import (
	"fmt"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"godis/internal/redisx"
	"godis/internal/tree"
)

// ---------------------------------------------------------------------------
// tree
// ---------------------------------------------------------------------------

func (a *App) treeRoots() []*TreeNode {
	return a.roots.Get()
}

func (a *App) treeChildren(n *TreeNode) []*TreeNode {
	if n.flavor.Get() == "scope" && n.scopeID == a.curScope.ID {
		if a.filter.Get() != "" || a.typeFilter.Get() != "" {
			a.syncFilterNodes()
			return a.filterNodes
		}
	}
	return n.Kids
}

// syncFilterNodes builds the flat key rows shown under the active scope
// while a name or type filter is active, just as the design's filtered
// prefix tree does. The result is cached per (scope, filter, type, key
// list revision): the tree asks for children on every repaint, and
// rebuilding thousands of rows and their signals each time is wasteful.
func (a *App) syncFilterNodes() {
	q, typ := a.filter.Get(), a.typeFilter.Get()
	ks := a.keys.Get()
	if (q == "" && typ == "") || a.curScope.ID == "" {
		a.filterNodes = nil
		a.filterByID = map[string]*TreeNode{}
		a.filterCacheKey = ""
		return
	}
	key := a.curScope.ID + "\x00" + q + "\x00" + typ + "\x00" + strconv.Itoa(a.keysRev)
	if key == a.filterCacheKey && a.filterNodes != nil {
		return
	}
	out := make([]*TreeNode, 0, len(ks))
	m := make(map[string]*TreeNode, len(ks))
	for _, k := range ks {
		id := tree.NodeID(a.curScope.ID, k.Key)
		n := &TreeNode{
			id: id, scopeID: a.curScope.ID, path: k.Key, name: k.Key,
			depth: 2, isKey: true, synthetic: true,
			state:   ui.NewSignal(tree.StateLoaded),
			errText: ui.NewSignal(""),
			count:   ui.NewSignal(""),
			more:    ui.NewSignal(false),
			flavor:  ui.NewSignal("key"),
			keyType: ui.NewSignal(k.Type),
		}
		out = append(out, n)
		m[id] = n
	}
	a.filterNodes = out
	a.filterByID = m
	a.filterCacheKey = key
}

func (a *App) treeView() {
	ui.Tree(func() []*TreeNode { return a.treeRoots() },
		func(n *TreeNode) string { return n.id }, a.treeChildren, a.treeRow).
		RowHeight(34).Indent(14).
		Select(a.selNode).Expanded(a.open).
		RowLabel(func(n *TreeNode) string { return n.name }).
		Label("Keyspace tree").
		SelectionColor(cAccentSoft).SelectionTextColor(cInk).
		Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Padding(4, 10, 18, 10))
}

// nodeKeyType returns the Redis type of a key leaf. The lazy tree does not
// issue TYPE commands while scanning prefixes, but the key list already
// carries types for the visible keys, so reuse them for the chips through
// the scope-qualified index (never across scopes).
func (a *App) nodeKeyType(n *TreeNode) string {
	if t := n.keyType.Peek(); t != "" {
		return t
	}
	return a.keyTypes[selKeyID(n.scopeID, n.path)]
}

func (a *App) treeRow(n *TreeNode, r ui.TreeRow) {
	flavor := n.flavor.Peek()
	typ := a.nodeKeyType(n)
	row := ui.Row().Style(
		s.Width(s.Fill), s.Gap(6), s.Align(s.Center), s.Height(34), s.MinWidth(0), s.Padding(0, 9, 0, 0),
	)
	// Handle clicks on the tree's own row element, not the inner row: an
	// OnClick on a descendant takes the pointer press away from the list,
	// which would stop it from choosing the row (and loading its value).
	r.Element().OnClick(func() {
		mods := ui.Current().Modifiers()
		if n.isKey {
			id := selKeyID(n.scopeID, n.path)
			switch {
			case mods&(ui.Cmd|ui.Shift) != 0:
				a.clickKeyRow(n, mods)
			case mods == 0:
				// Start a fresh selection from this key, so a subsequent
				// Cmd/Ctrl-click extends it rather than starting from none.
				a.selKeys.Replace(id)
				a.lastSelRef = id
				if n.hasChildren {
					r.Toggle()
				}
			}
			return
		}
		if mods == 0 {
			a.selKeys.Clear()
			a.lastSelRef = ""
		}
		if n.hasChildren {
			r.Toggle()
		}
	})
	if flavor == "scope" {
		row.Label(n.name + " database")
		a.dbContextMenu(row, n)
	}
	row.Children(func() {
		switch flavor {
		case "scope":
			icon := iconDatabase
			if a.mode == redisx.ModeCluster {
				icon = iconShard
			}
			dim := a.curScope.ID != "" && n.scopeID != a.curScope.ID
			ui.Icon(icon).Style(s.Width(13), s.Height(13), s.TextColor(cAccent),
				s.When(func() bool { return dim }, s.Opacity(0.4)), s.NoShrink(true))
			ui.Text(n.name).Style(s.FontSize(12.5), s.FontWeight(s.Semibold),
				s.When(func() bool { return dim }, s.TextColor(cInk3), s.FontWeight(s.Medium)),
				s.SingleLine(true), s.Grow(1), s.MinWidth(0))
		case "namespace", "both":
			ui.Icon(iconFolder).Style(s.Width(13), s.Height(13), s.TextColor(cFolder), s.NoShrink(true))
			ui.Text(n.name).Style(s.FontSize(12.5), s.TextColor(cInk2), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
		default:
			if typ != "" {
				ui.Box().Style(chipStyle, s.Background(typeTint(typ)), s.TextColor(typeColor(typ))).Children(func() {
					ui.Text(shortType(typ))
				})
			}
			ui.Text(n.path).Style(
				s.Font(cMono), s.FontSize(11.5), s.TextColor(cInk), s.SingleLine(true), s.Grow(1), s.MinWidth(0),
				s.When(func() bool {
					return n.isKey && a.selKeys.Has(selKeyID(n.scopeID, n.path))
				}, s.TextColor(cAccent), s.FontWeight(s.Semibold)),
			)
		}
		ui.Show(func() bool { return n.hasChildren }, func() {
			ui.Row().Style(s.Gap(4), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				ui.Show(func() bool {
					st := n.state.Get()
					return st == tree.StateQueued || st == tree.StateLoading
				}, func() {
					ui.Spinner().Style(s.Width(10), s.Height(10), s.TextColor(cAccent))
				}, func() {
					ui.Show(func() bool { return n.state.Get() == tree.StateError }, func() {
						ui.Icon(iconAlert).Style(s.Width(12), s.Height(12), s.TextColor(cAccent)).Tooltip(n.errText)
					}, func() {
						ui.Show(func() bool { return n.state.Get() == tree.StateStopped }, func() {
							ui.Row().Style(s.Gap(3), s.Align(s.Center), s.NoShrink(true)).Children(func() {
								ui.Show(func() bool { return n.count.Get() != "" }, func() {
									ui.Text(n.count).Style(countPillStyle).Tooltip(n.errText)
								})
								btn := ui.Button("").Label("Scan again").Tooltip(func() string {
									if t := n.errText.Get(); t != "" {
										return t
									}
									return "Scan this node again"
								}).Style(iconBtnBareStyle, s.Width(20), s.Height(20)).OnClick(func() { a.rescanNode(n.id) })
								btn.Children(func() { ui.Icon(iconRefresh).Style(s.Width(11), s.Height(11), s.TextColor(cAccent)) })
							})
						}, func() {
							ui.Show(func() bool { return n.more.Get() }, func() {
								ui.Text(fmt.Sprintf("%d+", tree.DefaultMaxChildren)).Style(s.FontSize(10), s.TextColor(cInk3), s.NoWrap(true))
							}, func() {
								ui.Text(n.count).Style(countPillStyle,
									s.When(func() bool { return r.Selected() }, s.Background(cAccentRing), s.TextColor(cAccent)))
							})
						})
					})
				})
			})
		})
	})
}

// dbContextMenu is the right-click menu of a database row in the tree:
// adding a key lives here instead of a button on the row.
func (a *App) dbContextMenu(anchor ui.Element, n *TreeNode) {
	open := ui.NewSignal(false)
	ui.Watch(open.Get, func(on, prev bool) {
		if !on {
			if a.dbMenuSignal == open {
				a.dbMenuSignal = nil
			}
			return
		}
		// Close any other row's menu before opening this one.
		if a.dbMenuSignal != nil && a.dbMenuSignal != open {
			a.dbMenuSignal.Set(false)
		}
		a.dbMenuSignal = open
	})
	m := ui.ContextMenuBase(anchor, open)
	m.Popup(func(panel ui.Element) {
		panel.Style(s.Width(180), s.Padding(6), s.Radius(12),
			s.Background(cSurface), s.Shadow(s.BoxShadow{Y: 14, Blur: 40, Color: cMenuShadow}))
		it := m.Item().Label("Add key").Tooltip(func() string {
			if !a.writable.Get() {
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
		it.Disabled(func() bool { return !a.writable.Get() })
		it.OnClick(func() {
			// Resolve the scope from the current node registry in case
			// the tree recycled a row while the menu was open.
			cur := a.nodes[n.id]
			if cur == nil {
				return
			}
			if sc, ok := a.scopeByID[cur.scopeID]; ok {
				a.curScope = sc
			}
			a.openNewKey()
		})
		it.Children(func() {
			ui.Icon(iconPlus).Style(s.Width(14), s.Height(14))
			ui.Text("Add key").Style(s.FontSize(12))
		})
	})
}

// treeEmptyState is the message below an expanded but empty database, or
// when a filter matches nothing.
func (a *App) treeEmptyState() {
	ui.Show(func() bool {
		return (a.filter.Get() != "" || a.typeFilter.Get() != "") &&
			!a.keysLoading.Get() && len(a.keys.Get()) == 0 && a.curScope.ID != ""
	}, func() {
		ui.Column().Style(s.Padding(16, 14, 16, 37), s.Gap(3)).Children(func() {
			ui.Text("No matching keys").Style(
				s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(cInk2))
			ui.Text("Try a different name or type.").Style(s.FontSize(12), s.TextColor(cInk3))
		})
	})
	ui.Show(func() bool {
		id := a.curScope.ID
		if id == "" || !a.open.Has(id) || a.filter.Get() != "" || a.typeFilter.Get() != "" {
			return false
		}
		n := a.nodes[id]
		if n == nil {
			return false
		}
		st := n.state.Get()
		return st == tree.StateLoaded && len(n.Kids) == 0
	}, func() {
		ui.Column().Style(s.Padding(16, 14, 16, 37), s.Gap(3)).Children(func() {
			ui.Text(func() string { return a.curScope.Label + " is empty" }).Style(
				s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(cInk2))
			ui.Text("Keys added to this database appear here.").Style(s.FontSize(12), s.TextColor(cInk3))
		})
	})
}
