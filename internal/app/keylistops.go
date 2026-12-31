package app

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"

	"godis/internal/redisx"
)

// setKeys replaces the visible key list of sc and refreshes the key type
// index and filter-row cache generation that depend on it.
func (a *App) setKeys(sc redisx.Scope, keys []redisx.KeySummary) {
	a.keys.Set(keys)
	a.keysRev++
	idx := make(map[string]string, len(keys))
	for _, k := range keys {
		idx[selKeyID(sc.ID, k.Key)] = k.Type
	}
	a.keyTypes = idx
}

// clearKeys empties the key list and the indexes derived from it.
func (a *App) clearKeys() {
	a.keys.Set([]redisx.KeySummary{})
	a.keysRev++
	a.keyTypes = map[string]string{}
}

func (a *App) loadKeys(sc redisx.Scope, prefix string) {
	if a.conn == nil || a.sessionCtx == nil {
		return
	}
	// A load now carries whatever a pending filter reload would have.
	if a.filterTimer != nil {
		a.filterTimer.Stop()
	}
	a.keysSeq++
	seq := a.keysSeq
	conn, ctx, c := a.conn, a.sessionCtx, a.c
	a.abortKeyScan()
	a.keysLoading.Set(true)
	a.keysErr.Set("")
	limit := a.keysLimit
	if limit <= 0 {
		limit = a.pageSize
	}
	query, mode, typ := a.filter.Peek(), a.searchMode.Peek(), a.typeFilter.Peek()
	a.keysQuery, a.keysMode, a.keysType = query, mode, typ
	ks, err := conn.NewKeyScan(sc, prefix, query, typ, mode)
	if err != nil {
		a.keysLoading.Set(false)
		a.keysErr.Set(friendlyErr(err))
		a.clearKeys()
		a.keysMore.Set(false)
		return
	}
	a.keyScan = ks
	ks.OnWarn(a.keyScanWarnHandler(c, conn, ks, keyScanLabel(prefix, query)))
	go func() {
		kctx, cancel := context.WithTimeout(ctx, keyScanTimeout)
		defer cancel()
		keys, more, err := ks.Next(kctx, limit)
		c.Post(func() {
			if seq != a.keysSeq || a.conn != conn || a.keyScan != ks {
				return
			}
			a.keysLoading.Set(false)
			a.dropScanWarn("keys", keyWarnID)
			if err != nil {
				if errors.Is(err, context.DeadlineExceeded) && !ks.Aborted() {
					// Keep the scan: its cursor and buffer let Load more
					// pick up where this page stopped.
					a.keysErr.Set(keyScanTimeoutMsg)
					a.clearKeys()
					a.keysMore.Set(true)
					return
				}
				a.keyScan = nil
				a.keysErr.Set(friendlyErr(err))
				a.clearKeys()
				a.keysMore.Set(false)
				return
			}
			if keys == nil {
				keys = []redisx.KeySummary{}
			}
			a.setKeys(sc, keys)
			a.keysMore.Set(more)
			a.pruneSelectionTo(sc, keys)
		})
	}()
}

// pruneSelectionTo drops keys of the current scope that are gone from the
// key list (renamed, deleted elsewhere) from the multi-selection.
// Selections in other scopes stay, so selecting across nodes survives
// navigation.
func (a *App) pruneSelectionTo(sc redisx.Scope, keys []redisx.KeySummary) {
	if a.selKeys.PeekLen() == 0 {
		return
	}
	present := make(map[string]bool, len(keys))
	for _, k := range keys {
		present[k.Key] = true
	}
	for _, sk := range a.selKeys.PeekKeys() {
		ref := a.decodeSelKey(sk)
		if ref.ScopeID == sc.ID && !present[ref.Key] {
			a.selKeys.Delete(sk)
		}
	}
}

// loadMoreKeys continues the open key scan by another page: the scan
// keeps its cursor and dedupe set, so "load more" no longer restarts the
// full keyspace scan from cursor 0. Without an open scan (for example
// after a refresh) it falls back to a fresh load.
func (a *App) loadMoreKeys() {
	if a.conn == nil || a.sessionCtx == nil {
		return
	}
	if a.keysLimit >= maxKeysPage {
		if a.c != nil {
			a.c.Toast(fmt.Sprintf("%d keys loaded — try a filter or a narrower namespace", maxKeysPage))
		}
		return
	}
	a.keysLimit += a.pageSize
	ks := a.keyScan
	if ks == nil {
		a.loadKeys(a.curScope, a.keysPrefix.Peek())
		return
	}
	a.keysSeq++
	seq := a.keysSeq
	conn, ctx, c := a.conn, a.sessionCtx, a.c
	sc := a.curScope
	page := a.pageSize
	if page <= 0 {
		page = 1
	}
	a.keysLoading.Set(true)
	a.keysErr.Set("")
	go func() {
		kctx, cancel := context.WithTimeout(ctx, keyScanTimeout)
		defer cancel()
		next, more, err := ks.Next(kctx, page)
		c.Post(func() {
			if seq != a.keysSeq || a.conn != conn || a.keyScan != ks {
				return
			}
			a.keysLoading.Set(false)
			a.dropScanWarn("keys", keyWarnID)
			if err != nil {
				if errors.Is(err, context.DeadlineExceeded) && !ks.Aborted() {
					a.keysErr.Set(keyScanTimeoutMsg)
					return
				}
				a.keysErr.Set(friendlyErr(err))
				return
			}
			// The scan may repeat a key once its dedupe set is capped;
			// merge the new page into the sorted list in linear time
			// instead of rebuilding and re-sorting the whole list.
			all := mergeKeySummaries(a.keys.Peek(), next)
			a.setKeys(sc, all)
			a.keysMore.Set(more)
			a.pruneSelectionTo(sc, all)
		})
	}()
}

// mergeKeySummaries merges two key lists sorted by name into one sorted
// slice with one row per key name. The newer page wins on duplicates.
func mergeKeySummaries(prev, next []redisx.KeySummary) []redisx.KeySummary {
	sort.SliceStable(next, func(i, j int) bool { return next[i].Key < next[j].Key })
	out := make([]redisx.KeySummary, 0, len(prev)+len(next))
	i, j := 0, 0
	for i < len(prev) || j < len(next) {
		var k redisx.KeySummary
		switch {
		case j >= len(next) || (i < len(prev) && prev[i].Key < next[j].Key):
			k = prev[i]
			i++
		case i >= len(prev) || next[j].Key < prev[i].Key:
			k = next[j]
			j++
		default:
			// Same key on both sides: keep the fresh summary.
			k = next[j]
			i++
			j++
		}
		if n := len(out); n > 0 && out[n-1].Key == k.Key {
			continue
		}
		out = append(out, k)
	}
	return out
}

// keyWarnID identifies the key list's scan in the warning queue.
const keyWarnID = "keys"

// keyScanLabel names the key list scan in a warning banner.
func keyScanLabel(prefix, query string) string {
	if prefix != "" {
		return prefix
	}
	if q := strings.TrimSpace(query); q != "" {
		return "Keys matching " + q
	}
	return "All keys"
}

// keyScanWarnHandler posts key-list scan warnings onto the UI thread for
// the currently open scan only.
func (a *App) keyScanWarnHandler(c *ui.Context, conn *redisx.Conn, ks *redisx.KeyScan, name string) func(int) {
	return func(scanned int) {
		if c == nil {
			return
		}
		c.Post(func() {
			if a.conn != conn || a.keyScan != ks {
				return
			}
			a.addScanWarn(scanWarn{Kind: "keys", ID: keyWarnID, Name: name, Count: scanned})
		})
	}
}

// abortKeyScan stops the open key-list scan, if any, and drops its
// warning. A replacement load or a node change calls it so a long scan in
// the background does not keep running unseen.
func (a *App) abortKeyScan() {
	if a.keyScan != nil {
		a.keyScan.Abort()
		a.keyScan = nil
	}
	a.dropScanWarn("keys", keyWarnID)
}

// addScanWarn queues a large-scan warning, replacing an existing one for
// the same scan with the fresher count.
func (a *App) addScanWarn(w scanWarn) {
	for i := range a.warns {
		if a.warns[i].Kind == w.Kind && a.warns[i].ID == w.ID {
			a.warns[i] = w
			a.refreshScanWarn()
			return
		}
	}
	a.warns = append(a.warns, w)
	a.refreshScanWarn()
}

// dropScanWarn removes the warning of one scan, e.g. once it finished or
// was stopped.
func (a *App) dropScanWarn(kind, id string) {
	if len(a.warns) == 0 {
		return
	}
	out := make([]scanWarn, 0, len(a.warns))
	removed := false
	for _, w := range a.warns {
		if w.Kind == kind && w.ID == id {
			removed = true
			continue
		}
		out = append(out, w)
	}
	if !removed {
		return
	}
	a.warns = out
	a.refreshScanWarn()
}

// refreshScanWarn mirrors the head of the warning queue into the signals
// the banner reads.
func (a *App) refreshScanWarn() {
	if len(a.warns) == 0 {
		setIfChanged(a.warnOpen, false)
		setIfChanged(a.warnKind, "")
		setIfChanged(a.warnName, "")
		setIfChanged(a.warnCount, 0)
		setIfChanged(a.warnMore, 0)
		return
	}
	w := a.warns[0]
	setIfChanged(a.warnKind, w.Kind)
	setIfChanged(a.warnName, w.Name)
	setIfChanged(a.warnCount, w.Count)
	setIfChanged(a.warnMore, len(a.warns)-1)
	setIfChanged(a.warnOpen, true)
}

// clearScanWarn hides every large-scan warning, e.g. when the session ends.
func (a *App) clearScanWarn() {
	a.warns = nil
	a.refreshScanWarn()
}

// stopWarnedScan stops the scan the warning banner belongs to and moves
// on to the next pending warning, if any.
func (a *App) stopWarnedScan() {
	if len(a.warns) == 0 {
		return
	}
	w := a.warns[0]
	a.warns = a.warns[1:]
	a.refreshScanWarn()
	switch w.Kind {
	case "tree":
		a.stopJob(w.ID)
	case "keys":
		a.keysSeq++
		a.abortKeyScan()
		a.keysLoading.Set(false)
	}
	if a.c != nil && w.Name != "" {
		a.c.Toast("Scan stopped: " + w.Name)
	}
}

// dismissScanWarn closes the banner for the first warning and lets that
// scan go on; the next warning, if any, takes its place.
func (a *App) dismissScanWarn() {
	if len(a.warns) == 0 {
		a.refreshScanWarn()
		return
	}
	a.warns = a.warns[1:]
	a.refreshScanWarn()
}

// stopJob aborts one background tree scan; the queue popover calls it per
// running job and stopping a warned scan goes through it too.
func (a *App) stopJob(id string) {
	if a.loader != nil && id != "" {
		a.loader.Abort(id)
	}
	a.dropScanWarn("tree", id)
}
