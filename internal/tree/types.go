package tree

import (
	"context"
	"time"
)

// State is where a node is in the loading lifecycle.
type State int

const (
	// StateIdle: not scanned yet; waits for the user to open it.
	StateIdle State = iota
	// StateQueued: for a job in the queue.
	StateQueued
	// StateLoading: a worker is scanning it and nothing is shown yet.
	StateLoading
	// StatePartial: some children are showing, the scan goes on.
	StatePartial
	// StateLoaded: the scan finished.
	StateLoaded
	// StateError: the scan failed; Err says why.
	StateError
	// StateStopped: the user stopped the scan. The children found so far
	// stay on the node and are shown when it is opened, but opening it
	// does not scan again; Rescan asks for that explicitly.
	StateStopped
)

func (s State) String() string {
	switch s {
	case StateIdle:
		return "idle"
	case StateQueued:
		return "queued"
	case StateLoading:
		return "loading"
	case StatePartial:
		return "partial"
	case StateLoaded:
		return "loaded"
	case StateError:
		return "error"
	case StateStopped:
		return "stopped"
	}
	return "unknown"
}

// scannedState reports whether a node has children from a scan of its
// own, complete or not: a stopped scan counts so its results are treated
// like any other scanned children when keys are removed.
func scannedState(s State) bool {
	return s == StateLoaded || s == StatePartial || s == StateStopped
}

// NodeKind classifies a node of the tree.
type NodeKind int

const (
	// KindScope is the first layer: a database or a cluster shard.
	KindScope NodeKind = iota
	// KindNamespace is a key prefix that holds other keys.
	KindNamespace
	// KindKey is a leaf key.
	KindKey
)

// NodeInfo is everything the UI and the engine know about one node. It is
// passed by value, so a snapshot can travel in an Event.
type NodeInfo struct {
	ID          string
	ScopeID     string
	Path        string // "" for a scope, "user:profile" for a namespace, the key itself for a key
	Name        string // label shown on the row: "db0", "user", "1001"
	Depth       int    // 1 for scopes
	Kind        NodeKind
	Prefix      string // what keys under this node start with; "" for a scope
	IsKey       bool   // this exact key exists (it may also hold children)
	HasChildren bool   // scopes and namespaces: can be scanned for children
	Count       int    // keys under this node
	Approx      bool   // the scan stopped early: Count is a lower bound
	More        bool   // children hit MaxChildren
	State       State
	Err         string
}

// NodeID builds the node identifier from its scope and path.
func NodeID(scopeID, path string) string { return scopeID + "\x00" + path }

// ScopeKind tells a database from a cluster shard.
type ScopeKind int

const (
	ScopeDB ScopeKind = iota
	ScopeShard
)

// Scope is a first-layer node source: a database or a cluster master.
type Scope struct {
	ID    string
	Label string
	Kind  ScopeKind
	DB    int
	Addr  string
	Count int
}

// Source is what the loader reads from.
type Source struct {
	// Scopes lists the first layer.
	Scopes func(ctx context.Context) ([]Scope, error)
	// Scan runs one SCAN call on the scope, matching pattern from cursor,
	// returning keys and the next cursor.
	Scan func(ctx context.Context, scopeID, pattern string, cursor uint64, count int64) ([]string, uint64, error)
}

// Config tunes a Loader. Zero fields take the defaults below.
type Config struct {
	Separator    string        // namespace separator, default ":"
	Concurrency  int           // scans in flight at once, default 2, 1–4
	AutoDepth    int           // layers scanned without the user opening them, default 0: only the first layer is listed; nodes with Depth <= AutoDepth are scanned in the background
	MaxChildren  int           // children kept per node, default 500
	WarnKeys     int           // matched keys before a Warn event and the dedupe set cap, default 100000
	ScanCount    int64         // SCAN COUNT hint, default 1000
	EmitInterval time.Duration // how often partial children are emitted, default 120ms
	ScanTimeout  time.Duration // timeout of one SCAN call, default 6s
}

// Defaults of a Config.
const (
	DefaultConcurrency = 2
	// DefaultAutoDepth 0: nothing is scanned in the background after the
	// first layer; every deeper layer loads when the user opens its node.
	DefaultAutoDepth   = 0
	DefaultSeparator   = ":"
	DefaultMaxChildren = 500
	DefaultScanCount   = 1000
	// DefaultWarnKeys is how many matched keys one node scan keeps in its
	// dedupe set before it warns the UI and switches to estimated counts.
	DefaultWarnKeys = 100000
	// MaxConcurrency is the most worker slots a loader opens; it matches
	// the per-scope scan connection pool size in redisx.
	MaxConcurrency = 4
)

func (c *Config) normalize() {
	if c.Separator == "" {
		c.Separator = DefaultSeparator
	}
	if c.Concurrency <= 0 {
		c.Concurrency = DefaultConcurrency
	}
	if c.Concurrency > MaxConcurrency {
		c.Concurrency = MaxConcurrency
	}
	if c.AutoDepth < 0 {
		c.AutoDepth = DefaultAutoDepth
	}
	if c.MaxChildren <= 0 {
		c.MaxChildren = DefaultMaxChildren
	}
	if c.WarnKeys <= 0 {
		c.WarnKeys = DefaultWarnKeys
	}
	if c.ScanCount <= 0 {
		c.ScanCount = DefaultScanCount
	}
	if c.EmitInterval <= 0 {
		c.EmitInterval = 120 * time.Millisecond
	}
	if c.ScanTimeout <= 0 {
		c.ScanTimeout = 6 * time.Second
	}
}

// EventType says what an Event carries.
type EventType int

const (
	// EvScopes: the first layer is ready (Scopes).
	EvScopes EventType = iota
	// EvNode: one node's state changed, no children (Node).
	EvNode
	// EvChildren: a node's children snapshot changed (Node, Children).
	EvChildren
	// EvProgress: only the queue moved (Progress).
	EvProgress
	// EvWarn: a node's scan matched more than WarnKeys keys; the scan is
	// still running and the user may Abort it.
	EvWarn
)

// Progress is the loader's queue as the status line shows it.
type Progress struct {
	Layer       int // shallowest layer with work: queued or running
	Active      int // scans running now
	Queued      int // jobs waiting
	Concurrency int
	Scanned     int // jobs finished
	Done        bool
}

// ActiveJob is one scan running now.
type ActiveJob struct {
	NodeID  string
	Name    string // the node's label: "db0", "user"…
	Path    string // "" for a scope, the key prefix for a namespace
	ScopeID string
	Depth   int
}

// LayerQueue is the jobs waiting at one layer.
type LayerQueue struct {
	Depth int
	Count int
}

// QueueInfo is the loader's queue in detail: what is running where, and
// how many jobs wait at each layer. It is the status popover's data.
type QueueInfo struct {
	Active      []ActiveJob  // running scans, sorted by layer then name
	Layers      []LayerQueue // waiting jobs per layer, sorted by depth
	User        int          // of the waiting jobs, those the user asked for by opening a node
	Concurrency int
	Scanned     int
	Layer       int
	Done        bool
}

// Event is an immutable snapshot sent to the UI.
type Event struct {
	Type     EventType
	Node     NodeInfo
	Children []NodeInfo
	Scopes   []NodeInfo
	Progress Progress
	Queue    QueueInfo
	// WarnKeys is the number of matched keys when Type is EvWarn.
	WarnKeys int
	// Incremental marks an EvChildren that lists only children added or
	// changed since the previous commit of the same parent scan. Full
	// commits (a finished, failed or stopped scan) leave it false and
	// carry the complete child list.
	Incremental bool
}
