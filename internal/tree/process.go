// Package tree is Godis's layered key-space loader: after a connection it
// lists the first layer (databases or cluster shards), and from there
// loads one layer at a time on demand: a node's direct children are
// scanned when the user opens it (or, with AutoDepth, a few layers ahead
// of time), with a bounded, adjustable worker pool (5 scans at once by
// default), and what it finds is streamed as immutable events for the UI.
package tree

import (
	"context"
	"errors"
	"strings"
	"time"

	"godis/internal/glob"
)

// process scans one node to its end, committing (and emitting) partial
// children as they arrive. The dedupe set is capped at WarnKeys: past that
// point counts are estimates and the scan warns the UI, which may Abort it.
func (l *Loader) process(id string) {
	l.mu.Lock()
	n := l.nodes[id]
	if n == nil || l.closed || l.ctx == nil {
		l.mu.Unlock()
		return
	}
	ctx := l.ctx
	scopeID, prefix, depth := n.ScopeID, n.Prefix, n.Depth
	n.State = StateLoading
	n.Err = ""
	snap := *n
	l.emitLocked(Event{Type: EvNode, Node: snap, Progress: l.progressLocked()})
	l.mu.Unlock()

	// A per-scan context that Abort can cancel: an in-flight SCAN returns
	// immediately instead of waiting for the batch or ScanTimeout.
	scanCtx, scanCancel := context.WithCancel(ctx)
	defer scanCancel()
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return
	}
	l.cancels[id] = scanCancel
	l.mu.Unlock()

	pattern := glob.Escape(prefix) + "*"
	seen := map[string]struct{}{}
	children := map[string]*NodeInfo{}
	matched := 0
	more := false
	overflow := false // seen stopped growing: counts are estimates
	warned := false
	aborted := false
	cursor := uint64(0)
	lastEmit := time.Now()
	dirty := false
	// sent keeps the child snapshot last committed, so partial commits
	// only send children that changed since the previous one.
	sent := map[string]NodeInfo{}
	var scanErr error
	for {
		if l.isAborted(id) {
			aborted = true
			break
		}
		sctx, cancel := context.WithTimeout(scanCtx, l.cfg.ScanTimeout)
		keys, next, err := l.src.Scan(sctx, scopeID, pattern, cursor, l.cfg.ScanCount)
		cancel()
		if err != nil {
			if l.isAborted(id) {
				aborted = true
				break
			}
			scanErr = err
			break
		}
		for _, k := range keys {
			if prefix != "" && !strings.HasPrefix(k, prefix) {
				continue
			}
			if _, dup := seen[k]; dup {
				continue
			}
			if len(seen) < l.cfg.WarnKeys {
				seen[k] = struct{}{}
			} else {
				// Past the cap a key is not remembered; SCAN may return it
				// again, so the count becomes an estimate (Approx).
				overflow = true
			}
			matched++
			dirty = true
			path, name, isNS := splitChild(prefix, k, l.cfg.Separator)
			c, ok := children[path]
			if !ok {
				if len(children) >= l.cfg.MaxChildren {
					more = true
					continue
				}
				c = &NodeInfo{
					ID:      NodeID(scopeID, path),
					ScopeID: scopeID,
					Path:    path,
					Name:    name,
					Depth:   depth + 1,
					State:   StateIdle,
				}
				children[path] = c
			}
			if isNS {
				c.Kind = KindNamespace
				c.HasChildren = true
				c.Prefix = path + l.cfg.Separator
			} else {
				c.IsKey = true
				if c.Kind != KindNamespace {
					c.Kind = KindKey
				}
			}
			c.Count++
		}
		cursor = next
		if !warned && matched >= l.cfg.WarnKeys {
			warned = true
			l.emitWarn(id, matched)
		}
		if cursor == 0 || more {
			break
		}
		if dirty && time.Since(lastEmit) >= l.cfg.EmitInterval {
			l.commit(id, scopeID, depth, children, matched, more, overflow, StatePartial, sent)
			dirty = false
			lastEmit = time.Now()
		}
	}
	if scanErr != nil {
		l.mu.Lock()
		delete(l.cancels, id)
		delete(l.aborted, id)
		if n := l.nodes[id]; n != nil && !l.closed {
			if errors.Is(scanErr, context.Canceled) || ctx.Err() != nil {
				n.State = StateIdle
			} else {
				n.State = StateError
				n.Err = scanErr.Error()
			}
			snap := *n
			l.emitLocked(Event{Type: EvNode, Node: snap, Progress: l.progressLocked()})
		}
		l.mu.Unlock()
		return
	}
	if !aborted && l.isAborted(id) {
		// Abort arrived just as the scan finished: honour it rather than
		// reporting a fully loaded node.
		aborted = true
	}
	if aborted {
		l.commit(id, scopeID, depth, children, matched, more, overflow, StatePartial, nil)
		l.finishAborted(id, matched)
		l.mu.Lock()
		delete(l.cancels, id)
		l.mu.Unlock()
		return
	}
	l.commit(id, scopeID, depth, children, matched, more, overflow, StateLoaded, nil)
	l.mu.Lock()
	delete(l.cancels, id)
	delete(l.aborted, id)
	l.mu.Unlock()
}

// splitChild turns a scanned key into its child node under the parent
// whose keys start with prefix: a namespace when a separator follows the
// first segment, the key itself otherwise.
func splitChild(prefix, key, sep string) (path, name string, isNS bool) {
	rest := key
	if prefix != "" {
		rest = key[len(prefix):]
	}
	if sep != "" {
		if i := strings.Index(rest, sep); i > 0 {
			name = rest[:i]
			return prefix + name, name, true
		}
	}
	return key, rest, false
}
