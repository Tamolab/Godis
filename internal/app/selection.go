package app

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"godis/internal/redisx"
)

// keyRef identifies one key inside one scope (a database or a cluster
// shard). Bare key names are ambiguous across scopes; selections and
// batch operations carry both.
type keyRef struct {
	ScopeID string
	Key     string
}

// selKeyID encodes a key reference for ui.Set[string]. Length-prefixing
// the scope makes the encoding unambiguous for any key bytes.
func selKeyID(scopeID, key string) string {
	return fmt.Sprintf("%d:%s:%s", len(scopeID), scopeID, key)
}

func parseSelKeyID(id string) (keyRef, bool) {
	i := strings.IndexByte(id, ':')
	if i <= 0 {
		return keyRef{}, false
	}
	n, err := strconv.Atoi(id[:i])
	if err != nil || n < 0 || len(id) < i+1+n+1 || id[i+1+n] != ':' {
		return keyRef{}, false
	}
	return keyRef{ScopeID: id[i+1 : i+1+n], Key: id[i+2+n:]}, true
}

// decodeSelKey accepts both encoded IDs and bare key names, which tests
// and legacy callers put into selKeys.
func (a *App) decodeSelKey(s string) keyRef {
	if ref, ok := parseSelKeyID(s); ok {
		return ref
	}
	return keyRef{ScopeID: a.curScope.ID, Key: s}
}

func (a *App) selRefs() []keyRef {
	ids := a.selKeys.PeekKeys()
	out := make([]keyRef, 0, len(ids))
	for _, id := range ids {
		out = append(out, a.decodeSelKey(id))
	}
	return out
}

func (a *App) clearMultiSelection() {
	a.selKeys.Clear()
	a.lastSelRef = ""
}

// visibleKeyRefs lists the key rows currently visible in the tree, in
// display order, including keys from every expanded database or namespace.
func (a *App) visibleKeyRefs() []keyRef {
	var out []keyRef
	var walk func(n *TreeNode)
	walk = func(n *TreeNode) {
		if n.isKey {
			out = append(out, keyRef{ScopeID: n.scopeID, Key: n.path})
		}
		if !n.hasChildren || !a.open.PeekHas(n.id) {
			return
		}
		for _, kid := range a.treeChildren(n) {
			walk(kid)
		}
	}
	for _, root := range a.treeRoots() {
		walk(root)
	}
	return out
}

// clickKeyRow applies Cmd/Ctrl-click toggle and Shift-click range
// selection on a key row. Plain clicks are left to the tree's single
// selection and row handler.
func (a *App) clickKeyRow(n *TreeNode, mods ui.Modifiers) {
	id := selKeyID(n.scopeID, n.path)
	ref := keyRef{ScopeID: n.scopeID, Key: n.path}
	switch {
	case mods&ui.Cmd != 0:
		a.selKeys.Toggle(id)
		a.lastSelRef = id
	case mods&ui.Shift != 0:
		visible := a.visibleKeyRefs()
		to := -1
		for i, v := range visible {
			if v == ref {
				to = i
				break
			}
		}
		if to < 0 {
			a.selKeys.Add(id)
			a.lastSelRef = id
			return
		}
		from := 0
		for i, v := range visible {
			if selKeyID(v.ScopeID, v.Key) == a.lastSelRef {
				from = i
				break
			}
		}
		if from > to {
			from, to = to, from
		}
		for _, v := range visible[from : to+1] {
			a.selKeys.Add(selKeyID(v.ScopeID, v.Key))
		}
		a.lastSelRef = id
	default:
		a.lastSelRef = id
	}
}

func (a *App) copySelectedKeyNames() {
	if a.c == nil || a.selKeys.PeekLen() == 0 {
		return
	}
	names := make([]string, 0, a.selKeys.PeekLen())
	for _, ref := range a.selRefs() {
		names = append(names, ref.Key)
	}
	a.c.Clipboard().SetText(strings.Join(names, "\n"))
	a.c.Toast(fmt.Sprintf("Copied %d key names", len(names)))
}

// selectedKeyRefsByScope groups the multi-selection by scope so batch
// operations can run in each database or shard with the right client.
func (a *App) selectedKeyRefsByScope() map[string][]string {
	groups := map[string][]string{}
	for _, ref := range a.selRefs() {
		groups[ref.ScopeID] = append(groups[ref.ScopeID], ref.Key)
	}
	return groups
}

func (a *App) scopeForID(id string) (redisx.Scope, bool) {
	if sc, ok := a.scopeByID[id]; ok {
		return sc, true
	}
	if id == a.curScope.ID && id != "" {
		return a.curScope, true
	}
	return redisx.Scope{}, false
}
