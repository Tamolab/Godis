// Package tree is Godis's layered key-space loader: after a connection it
// lists the first layer (databases or cluster shards), and from there
// loads one layer at a time on demand: a node's direct children are
// scanned when the user opens it (or, with AutoDepth, a few layers ahead
// of time), with a bounded, adjustable worker pool (5 scans at once by
// default), and what it finds is streamed as immutable events for the UI.
package tree

import (
	"sort"
	"strings"
)

// commit merges the children found so far into the registry, queues the
// next layer's automatic jobs and emits the snapshot. overflow marks
// counts as estimates because the dedupe set hit its cap.
//
// When sent is non-nil the commit is incremental: sent holds the child
// snapshots of the previous partial commit, so only children that are new
// or changed are included in the event. Final commits pass nil and send
// the complete child list.
func (l *Loader) commit(parentID, scopeID string, depth int, children map[string]*NodeInfo, count int, more, overflow bool, state State, sent map[string]NodeInfo) {
	incremental := sent != nil
	paths := make([]string, 0, len(children))
	for p := range children {
		paths = append(paths, p)
	}
	sort.Slice(paths, func(i, j int) bool {
		return nodeLess(children[paths[i]], children[paths[j]])
	})

	l.mu.Lock()
	defer l.mu.Unlock()
	p := l.nodes[parentID]
	if p == nil || l.closed {
		return
	}
	ids := make([]string, 0, len(paths))
	snaps := make([]NodeInfo, 0, len(paths))
	for _, path := range paths {
		c := children[path]
		delete(l.created, c.ID)
		ex := l.nodes[c.ID]
		if ex == nil {
			cp := *c
			cp.Approx = state != StateLoaded || more || overflow
			l.nodes[c.ID] = &cp
			ex = &cp
			if cp.HasChildren && cp.Depth <= l.cfg.AutoDepth {
				l.enqueueLocked(cp.ID, false)
			}
		} else {
			if c.IsKey {
				ex.IsKey = true
				if ex.Kind != KindNamespace {
					ex.Kind = KindKey
				}
			}
			if c.HasChildren {
				ex.Kind = KindNamespace
				ex.HasChildren = true
				ex.Prefix = c.Prefix
			}
			if c.Count > 0 && (ex.State == StateIdle || ex.State == StateQueued) {
				ex.Count = c.Count
				ex.Approx = state != StateLoaded || more || overflow
			}
		}
		ids = append(ids, ex.ID)
		snap := *ex
		if incremental {
			if prev, ok := sent[path]; ok && prev == snap {
				continue
			}
			sent[path] = snap
		}
		snaps = append(snaps, snap)
	}
	l.kids[parentID] = ids
	delete(l.created, parentID)
	p.Count = count
	if p.IsKey {
		// The node is a key of its own too; its scan counts only what
		// lies under its prefix.
		p.Count++
	}
	p.Approx = more || overflow || state != StateLoaded
	p.More = more
	p.State = state
	p.Err = ""
	parentSnap := *p
	l.emitLocked(Event{Type: EvChildren, Node: parentSnap, Children: snaps, Incremental: incremental, Progress: l.progressLocked()})
}

// nodeLess is the order of a parent's children: namespaces first, then by
// name, then by path.
func nodeLess(a, b *NodeInfo) bool {
	an, bn := a.Kind == KindNamespace, b.Kind == KindNamespace
	if an != bn {
		return an
	}
	if a.Name != b.Name {
		return a.Name < b.Name
	}
	return a.Path < b.Path
}

// parentPath is the path of the namespace that lists path as a child:
// "" for a node directly under its scope.
func parentPath(path, sep string) string {
	if sep == "" {
		return ""
	}
	if i := strings.LastIndex(path, sep); i > 0 {
		return path[:i]
	}
	return ""
}

// parentLocked is the node that lists n as a child, nil for a scope.
func (l *Loader) parentLocked(n *NodeInfo) *NodeInfo {
	if n.Path == "" {
		return nil
	}
	return l.nodes[NodeID(n.ScopeID, parentPath(n.Path, l.cfg.Separator))]
}

// insertKidLocked puts c among its parent's children, in nodeLess order.
func (l *Loader) insertKidLocked(parentID string, c *NodeInfo) {
	ids := l.kids[parentID]
	pos := len(ids)
	for i, id := range ids {
		if o := l.nodes[id]; o != nil && nodeLess(c, o) {
			pos = i
			break
		}
	}
	ids = append(ids, "")
	copy(ids[pos+1:], ids[pos:])
	ids[pos] = c.ID
	l.kids[parentID] = ids
}

// removeKidLocked drops id from parentID's children.
func (l *Loader) removeKidLocked(parentID, id string) {
	ids := l.kids[parentID]
	out := make([]string, 0, len(ids))
	for _, k := range ids {
		if k != id {
			out = append(out, k)
		}
	}
	l.kids[parentID] = out
}

// emitNodeLocked sends one node's snapshot.
func (l *Loader) emitNodeLocked(n *NodeInfo) {
	snap := *n
	l.emitLocked(Event{Type: EvNode, Node: snap, Progress: l.progressLocked()})
}

// emitChildrenLocked sends a parent with its current children, as commit
// does after a scan.
func (l *Loader) emitChildrenLocked(parentID string) {
	p := l.nodes[parentID]
	if p == nil {
		return
	}
	ids := l.kids[parentID]
	snaps := make([]NodeInfo, 0, len(ids))
	for _, id := range ids {
		if c := l.nodes[id]; c != nil {
			snaps = append(snaps, *c)
		}
	}
	l.emitLocked(Event{Type: EvChildren, Node: *p, Children: snaps, Progress: l.progressLocked()})
}

// bumpLocked adds delta to n's count and to every ancestor up to the
// scope, emitting each node's new snapshot. Counts never go below zero.
func (l *Loader) bumpLocked(n *NodeInfo, delta int) {
	for a := n; a != nil; a = l.parentLocked(a) {
		a.Count = max(a.Count+delta, 0)
		l.emitNodeLocked(a)
	}
}

// RemoveKey takes a key that was deleted from the server out of the tree:
// its node leaves its parent, a namespace left with no keys leaves its
// parent too, and the counts above drop by one. A key the tree does not
// hold is ignored.
func (l *Loader) RemoveKey(scopeID, key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return
	}
	n := l.nodes[NodeID(scopeID, key)]
	if n == nil {
		// The key is not a node of its own yet (its namespace was never
		// expanded): drop one from the nearest namespace that is in the
		// tree and collapse whatever that leaves empty.
		sep := l.cfg.Separator
		p := parentPath(key, sep)
		var anc *NodeInfo
		for {
			if a := l.nodes[NodeID(scopeID, p)]; a != nil && a.HasChildren && a.Path != "" {
				anc = a
				break
			}
			if p == "" {
				break
			}
			p = parentPath(p, sep)
		}
		if anc == nil {
			return
		}
		l.bumpLocked(anc, -1)
		l.collapseLocked(anc)
		return
	}
	if !n.IsKey {
		return
	}
	// A namespace that was scanned and has no children left holds nothing
	// once its own key is gone: the whole node leaves. Otherwise only the
	// key goes and the node stays a namespace.
	scanned := scannedState(n.State)
	if n.HasChildren && !(scanned && len(l.kids[n.ID]) == 0) {
		n.IsKey = false
		n.Kind = KindNamespace
		l.bumpLocked(n, -1)
		l.collapseLocked(n)
		return
	}
	parent := l.parentLocked(n)
	if parent == nil {
		return
	}
	delete(l.nodes, n.ID)
	delete(l.kids, n.ID)
	delete(l.created, n.ID)
	l.removeKidLocked(parent.ID, n.ID)
	l.bumpLocked(parent, -1)
	l.collapseLocked(parent)
}

// collapseLocked walks up from a namespace that may have lost its last
// child: a namespace whose children were never loaded is only removed
// when AddKey made it or its count is known to be exactly zero; a scanned
// one leaves, or turns back into a plain key when it is a key itself.
func (l *Loader) collapseLocked(start *NodeInfo) {
	changed := []string{start.ID}
	cur := start
	for cur.Kind == KindNamespace && len(l.kids[cur.ID]) == 0 {
		scannedCur := scannedState(cur.State)
		exactEmpty := cur.Count == 0 && !cur.Approx
		if !scannedCur && !l.created[cur.ID] && !exactEmpty {
			break
		}
		if cur.IsKey {
			if scannedCur {
				// Its only content left is its own key.
				cur.HasChildren = false
				cur.Kind = KindKey
				cur.Prefix = ""
				l.emitNodeLocked(cur)
			}
			break
		}
		gp := l.parentLocked(cur)
		if gp == nil {
			break
		}
		delete(l.nodes, cur.ID)
		delete(l.kids, cur.ID)
		delete(l.created, cur.ID)
		l.removeKidLocked(gp.ID, cur.ID)
		changed = append(changed, gp.ID)
		cur = gp
	}
	for _, id := range changed {
		l.emitChildrenLocked(id)
	}
}

// AddKey puts a key that now exists (a copy, the target of a rename, a
// key just created) into the tree, creating the namespaces above it when
// they are not there yet. A key the tree already holds is left alone.
func (l *Loader) AddKey(scopeID, key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return
	}
	scope := l.nodes[NodeID(scopeID, "")]
	if scope == nil {
		return
	}
	if n := l.nodes[NodeID(scopeID, key)]; n != nil && n.IsKey {
		return
	}
	sep := l.cfg.Separator
	// Walk down the namespaces above the key, creating the missing ones.
	cur := scope
	for {
		childPath, name, isNS := splitChild(cur.Prefix, key, sep)
		if !isNS {
			break
		}
		childID := NodeID(scopeID, childPath)
		child := l.nodes[childID]
		if child == nil {
			child = &NodeInfo{
				ID: childID, ScopeID: scopeID, Path: childPath, Name: name,
				Depth: cur.Depth + 1, Kind: KindNamespace, HasChildren: true,
				Prefix: childPath + sep, State: StateIdle, Approx: true,
			}
			l.nodes[childID] = child
			l.kids[childID] = nil
			l.created[childID] = true
			l.insertKidLocked(cur.ID, child)
			l.emitChildrenLocked(cur.ID)
		} else if !child.HasChildren {
			// The node was only a key; keys now live under its prefix too.
			child.HasChildren = true
			child.Kind = KindNamespace
			child.Prefix = childPath + sep
			l.emitNodeLocked(child)
		}
		cur = child
	}
	// The key node itself.
	_, name, _ := splitChild(cur.Prefix, key, sep)
	n := l.nodes[NodeID(scopeID, key)]
	if n == nil {
		n = &NodeInfo{
			ID: NodeID(scopeID, key), ScopeID: scopeID, Path: key, Name: name,
			Depth: cur.Depth + 1, Kind: KindKey, IsKey: true,
			State: StateIdle,
		}
		l.nodes[n.ID] = n
		l.kids[n.ID] = nil
		l.insertKidLocked(cur.ID, n)
	} else {
		n.IsKey = true
		if n.Kind != KindNamespace {
			n.Kind = KindKey
		}
	}
	n.Count++
	l.bumpLocked(cur, 1)
	l.emitNodeLocked(n)
	l.emitChildrenLocked(cur.ID)
}
