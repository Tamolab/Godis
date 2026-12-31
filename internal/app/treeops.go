package app

import (
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"godis/internal/redisx"
	"godis/internal/tree"
)

// keyScanTimeout bounds one page request of the key list. On timeout the
// KeyScan is kept, so "Load more" resumes from its saved cursor.
const keyScanTimeout = 20 * time.Second

const keyScanTimeoutMsg = "Scan is taking long — click Load more to continue"

func (a *App) scopeFromInfo(info tree.NodeInfo) redisx.Scope {
	if a.mode == redisx.ModeCluster {
		return redisx.Scope{ID: info.ScopeID, Label: info.Name, Kind: redisx.ScopeShard, Addr: info.ScopeID, Count: info.Count}
	}
	db := 0
	if n, err := strconv.Atoi(strings.TrimPrefix(info.ScopeID, "db")); err == nil {
		db = n
	}
	return redisx.Scope{ID: info.ScopeID, Label: info.Name, Kind: redisx.ScopeDB, DB: db, Count: info.Count}
}

func (a *App) nodeFor(info tree.NodeInfo) *TreeNode {
	if n, ok := a.nodes[info.ID]; ok {
		a.applyInfo(n, info)
		return n
	}
	n := &TreeNode{
		id:      info.ID,
		state:   ui.NewSignal(info.State),
		errText: ui.NewSignal(""),
		count:   ui.NewSignal(""),
		more:    ui.NewSignal(false),
		flavor:  ui.NewSignal("namespace"),
		keyType: ui.NewSignal(""),
	}
	a.nodes[info.ID] = n
	a.applyInfo(n, info)
	return n
}

func (a *App) applyInfo(n *TreeNode, info tree.NodeInfo) {
	// A node that may hold children gets an empty (not nil) child list:
	// the tree shows its arrow and the rows load when it is opened.
	if info.HasChildren && n.Kids == nil {
		n.Kids = []*TreeNode{}
	}
	n.scopeID = info.ScopeID
	n.path = info.Path
	n.name = info.Name
	n.depth = info.Depth
	n.prefix = info.Prefix
	n.hasChildren = info.HasChildren
	n.isKey = info.IsKey
	setIfChanged(n.state, info.State)
	setIfChanged(n.errText, info.Err)
	setIfChanged(n.more, info.More)

	flavor := "key"
	switch {
	case info.Kind == tree.KindScope:
		flavor = "scope"
	case info.HasChildren && info.IsKey:
		flavor = "both"
	case info.HasChildren:
		flavor = "namespace"
	}
	setIfChanged(n.flavor, flavor)

	txt := ""
	if info.HasChildren {
		switch {
		case info.Count < 0:
			// Unknown count (e.g. DBSIZE failed): show "?" and keep the
			// node openable so its scan can fill the real number in.
			txt = "?"
		case info.Count > 0 || (info.Kind == tree.KindScope && info.State != tree.StateStopped) || info.State == tree.StateLoaded || info.State == tree.StatePartial:
			// A scope with no keys still says 0, so an empty database is
			// known to be empty rather than just unopened.
			txt = formatCount(info.Count, info.Approx)
		}
	}
	setIfChanged(n.count, txt)
}

func (a *App) applyEvent(ev tree.Event) {
	setIfChanged(a.progress, ev.Progress)
	if !queueEqual(a.queue.Peek(), ev.Queue) {
		a.queue.Set(ev.Queue)
	}
	switch ev.Type {
	case tree.EvScopes:
		a.nodes = map[string]*TreeNode{}
		a.scopeByID = map[string]redisx.Scope{}
		a.scopeCounts = map[string]int{}
		roots := make([]*TreeNode, 0, len(ev.Scopes))
		for _, info := range ev.Scopes {
			n := a.nodeFor(info)
			roots = append(roots, n)
			a.scopeByID[info.ScopeID] = a.scopeFromInfo(info)
			a.scopeCounts[info.ScopeID] = info.Count
		}
		a.rootNodes = roots
		a.roots.Set(append([]*TreeNode(nil), roots...))
		a.updateTotalKeys()
		for _, n := range roots {
			if n.depth <= a.autoDepth {
				a.open.Add(n.id)
			}
		}
		// Keep the first database active for the inspector and key list,
		// without selecting or expanding it in the tree.
		if len(roots) > 0 {
			if sc, ok := a.scopeByID[roots[0].scopeID]; ok {
				a.curScope = sc
				a.keysPrefix.Set("")
				a.loadKeys(sc, "")
			}
		}
	case tree.EvNode:
		n := a.nodeFor(ev.Node)
		if n.depth == 1 {
			a.noteScopeCount(ev.Node)
		}
		if ev.Node.State == tree.StateLoaded || ev.Node.State == tree.StateError || ev.Node.State == tree.StateIdle || ev.Node.State == tree.StateStopped {
			a.dropScanWarn("tree", ev.Node.ID)
		}
	case tree.EvWarn:
		a.addScanWarn(scanWarn{Kind: "tree", ID: ev.Node.ID, Name: ev.Node.Name, Count: ev.WarnKeys})
	case tree.EvChildren:
		p := a.nodeFor(ev.Node)
		if p.depth == 1 {
			a.noteScopeCount(ev.Node)
		}
		if ev.Node.State == tree.StateLoaded || ev.Node.State == tree.StateError || ev.Node.State == tree.StateStopped {
			a.dropScanWarn("tree", ev.Node.ID)
		}
		if ev.Incremental {
			// Partial commit: merge the changed/new children into the
			// parent's list instead of rebuilding the whole row set.
			kids := p.Kids
			if kids == nil {
				kids = []*TreeNode{}
			}
			byID := make(map[string]*TreeNode, len(kids)+len(ev.Children))
			pos := make(map[string]int, len(kids)+len(ev.Children))
			for i, k := range kids {
				byID[k.id] = k
				pos[k.id] = i
			}
			changed := false
			for _, ci := range ev.Children {
				k := a.nodeFor(ci)
				if old, ok := byID[k.id]; ok {
					if old == k {
						continue
					}
					if i, ok := pos[k.id]; ok && i < len(kids) && kids[i] == old {
						kids[i] = k
					} else {
						for i, x := range kids {
							if x == old {
								kids[i] = k
								break
							}
						}
					}
				} else {
					pos[k.id] = len(kids)
					kids = append(kids, k)
				}
				byID[k.id] = k
				changed = true
			}
			if changed {
				sort.SliceStable(kids, func(i, j int) bool { return nodeLessApp(kids[i], kids[j]) })
				p.Kids = kids
				a.roots.Set(append([]*TreeNode(nil), a.rootNodes...))
			}
			for _, ci := range ev.Children {
				if k := a.nodes[ci.ID]; k != nil && k.hasChildren && k.depth <= a.autoDepth {
					a.open.Add(k.id)
				}
			}
			return
		}
		kids := make([]*TreeNode, 0, len(ev.Children))
		for _, ci := range ev.Children {
			kids = append(kids, a.nodeFor(ci))
		}
		if !sameNodes(p.Kids, kids) {
			// Nodes that left the parent (a deleted key, a namespace that
			// emptied) are dropped from the registry too.
			for _, old := range p.Kids {
				if !hasNode(kids, old) {
					a.pruneNode(old)
				}
			}
			p.Kids = kids
			a.roots.Set(append([]*TreeNode(nil), a.rootNodes...))
		}
		for _, k := range kids {
			if k.hasChildren && k.depth <= a.autoDepth {
				a.open.Add(k.id)
			}
		}
	}
}

// nodeLessApp mirrors the loader's child order: namespaces first, then by
// name, then by path.
func nodeLessApp(a, b *TreeNode) bool {
	if a.hasChildren != b.hasChildren {
		return a.hasChildren
	}
	if a.name != b.name {
		return a.name < b.name
	}
	return a.path < b.path
}

// queueEqual compares two queue snapshots so unchanged queue info does
// not re-render the popover on every loader event.
func queueEqual(a, b tree.QueueInfo) bool {
	if a.User != b.User || a.Concurrency != b.Concurrency || a.Scanned != b.Scanned ||
		a.Layer != b.Layer || a.Done != b.Done ||
		len(a.Active) != len(b.Active) || len(a.Layers) != len(b.Layers) {
		return false
	}
	for i := range a.Active {
		if a.Active[i] != b.Active[i] {
			return false
		}
	}
	for i := range a.Layers {
		if a.Layers[i] != b.Layers[i] {
			return false
		}
	}
	return true
}

// noteScopeCount remembers a scope's new key count and refreshes the
// total the status bar shows (a delete or a new key changes both).
func (a *App) noteScopeCount(info tree.NodeInfo) {
	if a.scopeCounts == nil {
		a.scopeCounts = map[string]int{}
	}
	if a.scopeCounts[info.ScopeID] == info.Count {
		return
	}
	a.scopeCounts[info.ScopeID] = info.Count
	a.updateTotalKeys()
}

func (a *App) updateTotalKeys() {
	total := 0
	for _, c := range a.scopeCounts {
		if c > 0 {
			total += c
		}
	}
	a.totalKeys.Set(total)
}

// pruneNode forgets a node that is no longer in the tree, with the
// descendants it carried.
func (a *App) pruneNode(n *TreeNode) {
	for _, k := range n.Kids {
		a.pruneNode(k)
	}
	delete(a.nodes, n.id)
	a.open.Delete(n.id)
}

func hasNode(list []*TreeNode, n *TreeNode) bool {
	for _, x := range list {
		if x == n {
			return true
		}
	}
	return false
}

func sameNodes(a, b []*TreeNode) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// onOpened runs when the user opens a node: Godis loads the tree on
// demand, so this asks the loader for the node's children. Nodes queued,
// loading or already loaded are left alone; a failed one is retried. A
// stopped node only shows the children it already found — rescanning it
// takes the explicit Scan again action.
func (a *App) onOpened(id string) {
	n := a.nodes[id]
	if n == nil || a.loader == nil {
		return
	}
	if n.hasChildren && n.state.Peek() != tree.StateStopped {
		a.loader.EnsureLoaded(id)
	}
}

// rescanNode scans one node again on request, e.g. after it was stopped.
func (a *App) rescanNode(id string) {
	if a.loader == nil || id == "" {
		return
	}
	a.loader.Rescan(id)
}

// ---------------------------------------------------------------------------
// selection → key list → value

func parentPrefix(path, sep string) string {
	if sep == "" {
		return ""
	}
	if i := strings.LastIndex(path, sep); i >= 0 {
		return path[:i+len(sep)]
	}
	return ""
}

func (a *App) selectNode(id string) {
	if id == "" {
		a.clearMultiSelection()
		a.keysSeq++
		a.abortKeyScan()
		a.clearKeys()
		a.keysErr.Set("")
		a.keysLoading.Set(false)
		a.keysTitle.Set("")
		a.keysPrefix.Set("")
		a.filter.Set("")
		a.searchMode.Set(redisx.SearchLiteral)
		a.typeFilter.Set("")
		a.keysLimit = a.pageSize
		a.selKey.Set("")
		return
	}
	n := a.nodes[id]
	if n == nil {
		n = a.filterByID[id]
	}
	if n == nil {
		return
	}
	if a.selNode.Peek() != id {
		a.selNode.Set(id)
	}
	if n.synthetic {
		sc, ok := a.scopeByID[n.scopeID]
		if !ok {
			return
		}
		a.curScope = sc
		a.selKey.Set(n.path)
		return
	}
	sc, ok := a.scopeByID[n.scopeID]
	if !ok {
		return
	}
	a.curScope = sc
	scopeLabel := sc.Label
	var prefix, title string
	switch {
	case n.depth == 1:
		prefix = ""
		title = scopeLabel
	case n.hasChildren:
		prefix = n.prefix
		title = scopeLabel + "  ›  " + strings.TrimSuffix(n.prefix, a.sep)
	default:
		prefix = parentPrefix(n.path, a.sep)
		title = scopeLabel
		if p := strings.TrimSuffix(prefix, a.sep); p != "" {
			title += "  ›  " + p
		}
	}
	a.keysPrefix.Set(prefix)
	a.keysTitle.Set(title)
	a.filter.Set("")
	a.searchMode.Set(redisx.SearchLiteral)
	a.typeFilter.Set("")
	a.keysLimit = a.pageSize
	if n.isKey {
		a.selKey.Set(n.path)
	} else {
		a.selKey.Set("")
	}
	a.loadKeys(sc, prefix)
}

// filterDelay is how long a filter change waits before the server is
// asked again: typing a name should not start a SCAN per keystroke.
const filterDelay = 250 * time.Millisecond

// onFilterChanged reloads the key list when the filter, mode or type differs
// from what the list on screen was loaded with.
func (a *App) onFilterChanged() {
	if a.conn == nil || a.sessionCtx == nil || a.curScope.ID == "" {
		return
	}
	if a.filter.Peek() == a.keysQuery && a.searchMode.Peek() == a.keysMode && a.typeFilter.Peek() == a.keysType {
		return
	}
	// A new filter starts from the first page again.
	a.keysLimit = a.pageSize
	if a.filterTimer != nil {
		a.filterTimer.Stop()
	}
	c := a.c
	if c == nil {
		return
	}
	a.filterTimer = time.AfterFunc(filterDelay, func() {
		c.Post(func() {
			if a.conn == nil || a.sessionCtx == nil || a.curScope.ID == "" {
				return
			}
			a.loadKeys(a.curScope, a.keysPrefix.Peek())
		})
	})
}
