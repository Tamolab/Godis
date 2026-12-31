package app

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"godis/internal/redisx"
)

// ---------------------------------------------------------------------------
// key operations: rename, copy, batch delete

// askStreamAdd opens the XADD dialog for the stream on screen.
func (a *App) askStreamAdd() {
	if v := a.val.Peek(); v == nil || v.Type != "stream" {
		return
	}
	a.streamID.Set("*")
	a.streamFields.Set("")
	a.streamAddErr.Set("")
	a.streamAddOpen.Set(true)
}

// parseStreamFields turns "field=value" lines into the flat field, value,
// field, value… list XADD takes.
func parseStreamFields(text string) ([]string, error) {
	var out []string
	n := 0
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		field, value, ok := strings.Cut(line, "=")
		field = strings.TrimSpace(field)
		if !ok || field == "" {
			return nil, fmt.Errorf("Line %d should be field=value", i+1)
		}
		out = append(out, field, strings.TrimSpace(value))
		n++
	}
	if n == 0 {
		return nil, errors.New("Enter at least one field=value")
	}
	return out, nil
}

func (a *App) applyStreamAdd() {
	v := a.val.Peek()
	if v == nil || v.Type != "stream" {
		return
	}
	fields, err := parseStreamFields(a.streamFields.Peek())
	if err != nil {
		a.streamAddErr.Set(err.Error())
		return
	}
	id := strings.TrimSpace(a.streamID.Peek())
	if id == "" {
		id = "*"
	}
	key, scope := v.Key, a.curScope
	runSession(a, a.activeGen, 10*time.Second,
		func(ctx context.Context, conn *redisx.Conn) (string, error) {
			return conn.XAdd(ctx, scope, key, id, fields)
		},
		func(newID string, err error) {
			if err != nil {
				a.streamAddErr.Set(friendlyErr(err))
				return
			}
			a.streamAddOpen.Set(false)
			a.c.Toast("Added entry " + newID)
			a.reloadValue()
		})
}

func (a *App) deleteStreamEntry(id string) {
	v := a.val.Peek()
	if v == nil || v.Type != "stream" {
		return
	}
	key, scope := v.Key, a.curScope
	a.write("Deleted entry "+id, nil, func(ctx context.Context, conn *redisx.Conn) error {
		n, err := conn.XDel(ctx, scope, key, id)
		if err == nil && n == 0 {
			return errors.New("Entry no longer exists")
		}
		return err
	})
}

func (a *App) askRename() {
	key := a.selKey.Peek()
	if key == "" || a.val.Peek() == nil {
		return
	}
	a.renameInput.Set(key)
	a.renameErr.Set("")
	a.renameOpen.Set(true)
}

func (a *App) applyRename() {
	oldKey := a.selKey.Peek()
	newKey := strings.TrimSpace(a.renameInput.Peek())
	if oldKey == "" {
		return
	}
	if newKey == "" {
		a.renameErr.Set("New key name cannot be empty")
		return
	}
	if newKey == oldKey {
		a.renameOpen.Set(false)
		return
	}
	scope := a.curScope
	runSession(a, a.activeGen, 10*time.Second,
		func(ctx context.Context, conn *redisx.Conn) (struct{}, error) {
			return struct{}{}, conn.RenameKey(ctx, scope, oldKey, newKey)
		},
		func(_ struct{}, err error) {
			if err != nil {
				a.renameErr.Set(friendlyErr(err))
				return
			}
			a.renameOpen.Set(false)
			a.c.Toast("Renamed to " + short(newKey))
			if a.loader != nil {
				a.loader.RemoveKey(scope.ID, oldKey)
				a.loader.AddKey(scope.ID, newKey)
			}
			a.loadKeys(a.curScope, a.keysPrefix.Peek())
			a.selKey.Set(newKey)
		})
}

func (a *App) askCopy() {
	key := a.selKey.Peek()
	if key == "" || a.val.Peek() == nil {
		return
	}
	a.copyInput.Set(key + ":copy")
	a.copyErr.Set("")
	a.copyOpen.Set(true)
}

func (a *App) applyCopy() {
	src := a.selKey.Peek()
	dst := strings.TrimSpace(a.copyInput.Peek())
	if src == "" {
		return
	}
	if dst == "" {
		a.copyErr.Set("Target key name cannot be empty")
		return
	}
	if dst == src {
		a.copyErr.Set("Target key name must differ from the current key")
		return
	}
	scope := a.curScope
	runSession(a, a.activeGen, 10*time.Second,
		func(ctx context.Context, conn *redisx.Conn) (struct{}, error) {
			return struct{}{}, conn.CopyKey(ctx, scope, src, dst)
		},
		func(_ struct{}, err error) {
			if err != nil {
				a.copyErr.Set(friendlyErr(err))
				return
			}
			a.copyOpen.Set(false)
			a.c.Toast("Copied to " + short(dst))
			if a.loader != nil {
				a.loader.AddKey(scope.ID, dst)
			}
			a.loadKeys(a.curScope, a.keysPrefix.Peek())
		})
}

func (a *App) askDeleteSelected() {
	if a.selKeys.PeekLen() == 0 {
		return
	}
	a.batchDelOpen.Set(true)
}

func (a *App) deleteSelectedKeys() {
	groups := a.selectedKeyRefsByScope()
	if len(groups) == 0 {
		return
	}
	refs := a.selRefs()
	scopes := map[string]redisx.Scope{}
	for _, sid := range sortedScopeIDs(groups) {
		if sc, ok := a.scopeForID(sid); ok {
			scopes[sid] = sc
		}
	}
	runSession(a, a.activeGen, 15*time.Second,
		func(ctx context.Context, conn *redisx.Conn) (int64, error) {
			var total int64
			for _, sid := range sortedScopeIDs(scopes) {
				sc := scopes[sid]
				keys := groups[sid]
				sort.Strings(keys)
				n, err := conn.DeleteMany(ctx, sc, keys)
				total += n
				if err != nil {
					return total, err
				}
			}
			return total, nil
		},
		func(n int64, err error) {
			if err != nil {
				a.c.AddToast(ui.Toast{Type: "error", Title: "Delete failed", Description: friendlyErr(err)})
				return
			}
			a.c.Toast(fmt.Sprintf("Deleted %d keys", n))
			gone := map[string]map[string]bool{}
			for _, ref := range refs {
				if gone[ref.ScopeID] == nil {
					gone[ref.ScopeID] = map[string]bool{}
				}
				gone[ref.ScopeID][ref.Key] = true
			}
			cur := gone[a.curScope.ID]
			if len(cur) > 0 {
				ks := a.keys.Peek()
				out := make([]redisx.KeySummary, 0, len(ks))
				for _, k := range ks {
					if !cur[k.Key] {
						out = append(out, k)
					}
				}
				a.setKeys(a.curScope, out)
			}
			a.clearMultiSelection()
			if cur != nil && cur[a.selKey.Peek()] {
				a.selKey.Set("")
			}
			if a.loader != nil {
				for _, ref := range refs {
					a.loader.RemoveKey(ref.ScopeID, ref.Key)
				}
			}
		})
}

func sortedScopeIDs[T any](groups map[string]T) []string {
	out := make([]string, 0, len(groups))
	for id := range groups {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}
