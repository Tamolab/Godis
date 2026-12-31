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
	"fmt"
	"sort"
	"sync"
)

// Loader walks the key space layer by layer.
//
// Layer order: jobs are kept in a queue per depth. A worker takes from the
// shallowest queue that has work, and only while no job of a shallower
// layer is running, so the whole first layer finishes before the second
// begins, and so on. The user opening a node early puts its job in a
// priority queue that skips ahead.
type Loader struct {
	cfg  Config
	src  Source
	emit func(Event)

	mu      sync.Mutex
	cond    *sync.Cond
	wg      sync.WaitGroup
	ctx     context.Context
	cancel  context.CancelFunc
	started bool
	closed  bool

	nodes    map[string]*NodeInfo
	kids     map[string][]string // parent ID → ordered child IDs
	queues   map[int][]string    // depth → jobs
	userQ    []string            // user-requested jobs, served first
	queued   map[string]bool
	aborted  map[string]bool // running scans the user asked to stop
	running  int
	runningD map[int]int
	active   map[string]bool               // node IDs of the scans running now
	cancels  map[string]context.CancelFunc // cancels the SCAN in flight of a running node
	created  map[string]bool               // namespaces made by AddKey, not by a scan
	scanned  int
}

// NewLoader makes a loader. Call Start to run it.
func NewLoader(cfg Config, src Source, emit func(Event)) *Loader {
	cfg.normalize()
	l := &Loader{
		cfg:      cfg,
		src:      src,
		emit:     emit,
		nodes:    map[string]*NodeInfo{},
		kids:     map[string][]string{},
		queues:   map[int][]string{},
		queued:   map[string]bool{},
		runningD: map[int]int{},
		active:   map[string]bool{},
		created:  map[string]bool{},
		aborted:  map[string]bool{},
		cancels:  map[string]context.CancelFunc{},
	}
	l.cond = sync.NewCond(&l.mu)
	return l
}

// Concurrency reports the current worker limit.
func (l *Loader) Concurrency() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.cfg.Concurrency
}

// SetConcurrency changes how many scans run at once, now and later.
func (l *Loader) SetConcurrency(n int) {
	if n < 1 {
		n = 1
	}
	if n > MaxConcurrency {
		n = MaxConcurrency
	}
	l.mu.Lock()
	if l.cfg.Concurrency != n {
		l.cfg.Concurrency = n
		l.emitProgressLocked()
		l.cond.Broadcast()
	}
	l.mu.Unlock()
}

// Start reads the first layer, emits it, queues its scans and starts the
// workers. It returns the error that kept the first layer from loading.
func (l *Loader) Start(parent context.Context) error {
	scopes, err := l.src.Scopes(parent)
	if err != nil {
		return err
	}
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return context.Canceled
	}
	if l.started {
		l.mu.Unlock()
		return errors.New("loader already started")
	}
	l.started = true
	l.ctx, l.cancel = context.WithCancel(parent)

	roots := make([]NodeInfo, 0, len(scopes))
	for _, sc := range scopes {
		id := NodeID(sc.ID, "")
		n := &NodeInfo{
			ID:          id,
			ScopeID:     sc.ID,
			Name:        sc.Label,
			Depth:       1,
			Kind:        KindScope,
			HasChildren: true,
			Count:       sc.Count,
			State:       StateIdle,
		}
		// Count 0 means the scope is known empty: nothing to scan. Count
		// -1 means unknown (a failed DBSIZE): keep the node idle so the
		// user can still open it and scan it on demand.
		if sc.Count == 0 {
			n.State = StateLoaded
		}
		l.nodes[id] = n
		l.kids[id] = nil
		roots = append(roots, *n)
	}
	// With AutoDepth at least 1 the first layer is scanned right away;
	// with the default 0 only the scopes are listed, and each one is
	// scanned when the user opens it.
	for _, sc := range scopes {
		id := NodeID(sc.ID, "")
		if n := l.nodes[id]; n.Count != 0 && l.cfg.AutoDepth >= 1 {
			l.enqueueLocked(id, false)
		}
	}
	l.emitLocked(Event{Type: EvScopes, Scopes: roots, Progress: l.progressLocked()})
	l.mu.Unlock()

	for i := 0; i < MaxConcurrency; i++ {
		l.wg.Add(1)
		go l.worker()
	}
	return nil
}

// Close stops the workers and cuts running scans short. It waits for every
// worker to leave; call it once.
func (l *Loader) Close() {
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return
	}
	l.closed = true
	if l.cancel != nil {
		l.cancel()
	}
	l.cond.Broadcast()
	l.mu.Unlock()
	l.wg.Wait()
}

// EnsureLoaded asks for a node's children now, ahead of the automatic
// layers: the user opened a node that the background pass has not reached.
// Nodes already queued, loading or loaded are left alone; a failed one is
// retried. A node stopped by the user is not retried here: opening it just
// shows the children already found, and Rescan is the explicit way back.
func (l *Loader) EnsureLoaded(id string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := l.nodes[id]
	if n == nil || !n.HasChildren || l.closed {
		return
	}
	switch n.State {
	case StateIdle, StateError:
		n.State = StateIdle
		n.Err = ""
		l.enqueueLocked(id, true)
		snap := *n
		l.emitLocked(Event{Type: EvNode, Node: snap, Progress: l.progressLocked()})
	}
}

// Rescan scans a node again on the user's request, e.g. one whose scan was
// stopped or failed. The children already known stay visible until the new
// scan commits its first batch. A node that is already queued or scanning
// is left alone.
func (l *Loader) Rescan(id string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := l.nodes[id]
	if n == nil || !n.HasChildren || l.closed || l.queued[id] || l.active[id] {
		return
	}
	switch n.State {
	case StateIdle, StateError, StateStopped:
	default:
		return
	}
	n.State = StateIdle
	n.Err = ""
	l.enqueueLocked(id, true)
	snap := *n
	l.emitLocked(Event{Type: EvNode, Node: snap, Progress: l.progressLocked()})
}

// Abort stops the scan of one node, the escape hatch offered when a scan
// has matched more than WarnKeys keys. A queued job is dropped at once; a
// running scan has its in-flight SCAN cancelled right away and keeps the
// children found so far. The node ends in StateStopped with a note saying
// how many keys matched; opening it shows what was found, and Rescan scans
// it again.
func (l *Loader) Abort(id string) {
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return
	}
	n := l.nodes[id]
	if n == nil {
		l.mu.Unlock()
		return
	}
	if l.queued[id] && !l.active[id] {
		l.dropQueuedLocked(id)
		delete(l.aborted, id)
		n.State = StateStopped
		n.Err = "scan stopped; click Scan again to scan"
		l.emitNodeLocked(n)
		l.emitProgressLocked()
		l.cond.Broadcast()
		l.mu.Unlock()
		return
	}
	var cancel context.CancelFunc
	if l.active[id] {
		l.aborted[id] = true
		cancel = l.cancels[id]
	}
	l.mu.Unlock()
	// Cancel outside the lock: this wakes the in-flight SCAN at once
	// instead of letting it run until its batch or timeout ends.
	if cancel != nil {
		cancel()
	}
}

// dropQueuedLocked takes a waiting job out of the queues.
func (l *Loader) dropQueuedLocked(id string) {
	delete(l.queued, id)
	l.userQ = removeID(l.userQ, id)
	for d, q := range l.queues {
		if len(q) == 0 {
			continue
		}
		if nq := removeID(q, id); len(nq) != len(q) {
			l.queues[d] = nq
		}
	}
}

func removeID(list []string, id string) []string {
	out := list[:0]
	for _, x := range list {
		if x != id {
			out = append(out, x)
		}
	}
	return out
}

func (l *Loader) isAborted(id string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.aborted[id]
}

// emitWarn tells the UI a scan is large enough to warrant a stop option.
func (l *Loader) emitWarn(id string, matched int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := l.nodes[id]
	if n == nil || l.closed {
		return
	}
	snap := *n
	snap.Count = matched
	l.emitLocked(Event{Type: EvWarn, Node: snap, WarnKeys: matched, Progress: l.progressLocked()})
}

// finishAborted ends an aborted running scan: the partial children were
// committed already, the node turns into a stopped node that can be
// rescanned on request.
func (l *Loader) finishAborted(id string, matched int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.aborted, id)
	n := l.nodes[id]
	if n == nil || l.closed {
		return
	}
	n.State = StateStopped
	if matched > 0 {
		n.Err = fmt.Sprintf("scan stopped after %d matched keys; click Scan again to rescan", matched)
	} else {
		n.Err = "scan stopped; click Scan again to rescan"
	}
	l.emitNodeLocked(n)
}

// enqueueLocked puts a node's job in a queue. Auto jobs only take idle
// nodes; user jobs also retry a failed one.
func (l *Loader) enqueueLocked(id string, user bool) {
	if l.closed {
		return
	}
	n := l.nodes[id]
	if n == nil || !n.HasChildren || l.queued[id] {
		return
	}
	switch n.State {
	case StateIdle:
	case StateError:
		if !user {
			return
		}
	default:
		return // queued, loading, partial, loaded
	}
	n.State = StateQueued
	n.Err = ""
	l.queued[id] = true
	delete(l.aborted, id)
	if user {
		l.userQ = append(l.userQ, id)
	} else {
		l.queues[n.Depth] = append(l.queues[n.Depth], id)
	}
	l.cond.Broadcast()
}

// popLocked hands out the next job, or "" when nothing may run now.
func (l *Loader) popLocked() string {
	if len(l.userQ) > 0 {
		id := l.userQ[0]
		l.userQ = l.userQ[1:]
		delete(l.queued, id)
		return id
	}
	dmin := 0
	for d, q := range l.queues {
		if len(q) > 0 && (dmin == 0 || d < dmin) {
			dmin = d
		}
	}
	if dmin == 0 {
		return ""
	}
	// Layer order: never start a deeper layer while a shallower one still
	// has a scan in flight.
	for d := 1; d < dmin; d++ {
		if l.runningD[d] > 0 {
			return ""
		}
	}
	id := l.queues[dmin][0]
	l.queues[dmin] = l.queues[dmin][1:]
	delete(l.queued, id)
	return id
}

// takeLocked reserves a worker slot for a job.
func (l *Loader) takeLocked() (id string, depth int, ok bool) {
	if l.closed {
		return "", 0, false
	}
	if l.running >= l.cfg.Concurrency {
		return "", 0, true
	}
	id = l.popLocked()
	if id == "" {
		return "", 0, true
	}
	n := l.nodes[id]
	l.running++
	l.runningD[n.Depth]++
	l.active[id] = true
	return id, n.Depth, true
}

func (l *Loader) worker() {
	defer l.wg.Done()
	for {
		l.mu.Lock()
		id, depth, ok := l.takeLocked()
		if !ok {
			l.mu.Unlock()
			return
		}
		if id == "" {
			l.cond.Wait()
			l.mu.Unlock()
			continue
		}
		l.mu.Unlock()

		l.process(id)

		l.mu.Lock()
		l.running--
		l.runningD[depth]--
		delete(l.active, id)
		l.scanned++
		l.cond.Broadcast()
		l.emitProgressLocked()
		l.mu.Unlock()
	}
}

// progressLocked describes the queue.
func (l *Loader) progressLocked() Progress {
	p := Progress{Active: l.running, Concurrency: l.cfg.Concurrency, Scanned: l.scanned}
	for _, q := range l.queues {
		p.Queued += len(q)
	}
	p.Queued += len(l.userQ)
	p.Layer = l.layerLocked()
	p.Done = p.Active == 0 && p.Queued == 0
	return p
}

func (l *Loader) emitProgressLocked() {
	l.emitLocked(Event{Type: EvProgress, Progress: l.progressLocked()})
}

func (l *Loader) emitLocked(ev Event) {
	if l.emit != nil {
		ev.Queue = l.queueLocked()
		l.emit(ev)
	}
}

// queueLocked describes the running scans and the waiting layers.
func (l *Loader) queueLocked() QueueInfo {
	q := QueueInfo{Concurrency: l.cfg.Concurrency, Scanned: l.scanned}
	if len(l.active) > 0 {
		ids := make([]string, 0, len(l.active))
		for id := range l.active {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool {
			a, b := l.nodes[ids[i]], l.nodes[ids[j]]
			if a.Depth != b.Depth {
				return a.Depth < b.Depth
			}
			if a.Name != b.Name {
				return a.Name < b.Name
			}
			return ids[i] < ids[j]
		})
		for _, id := range ids {
			if n := l.nodes[id]; n != nil {
				q.Active = append(q.Active, ActiveJob{NodeID: id, Name: n.Name, Path: n.Path, ScopeID: n.ScopeID, Depth: n.Depth})
			}
		}
	}
	counts := map[int]int{}
	for d, list := range l.queues {
		if len(list) > 0 {
			counts[d] += len(list)
		}
	}
	if len(l.userQ) > 0 {
		q.User = len(l.userQ)
		for _, id := range l.userQ {
			if n := l.nodes[id]; n != nil {
				counts[n.Depth]++
			}
		}
	}
	depths := make([]int, 0, len(counts))
	for d := range counts {
		depths = append(depths, d)
	}
	sort.Ints(depths)
	for _, d := range depths {
		q.Layers = append(q.Layers, LayerQueue{Depth: d, Count: counts[d]})
	}
	q.Layer = l.layerLocked()
	q.Done = len(q.Active) == 0 && len(q.Layers) == 0
	return q
}

// layerLocked is the shallowest layer with work: queued or running.
func (l *Loader) layerLocked() int {
	layer := 0
	note := func(d int) {
		if d > 0 && (layer == 0 || d < layer) {
			layer = d
		}
	}
	for d, q := range l.queues {
		if len(q) > 0 {
			note(d)
		}
	}
	for _, id := range l.userQ {
		if n := l.nodes[id]; n != nil {
			note(n.Depth)
		}
	}
	for d, c := range l.runningD {
		if c > 0 {
			note(d)
		}
	}
	return layer
}
