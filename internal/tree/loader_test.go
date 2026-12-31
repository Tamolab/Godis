package tree

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeDB is an in-memory Source: keys per scope, scanned in pages, with a
// delay to let concurrency show.
type fakeDB struct {
	mu        sync.Mutex
	scopes    []Scope
	keys      map[string][]string
	pageSize  int
	delay     time.Duration
	active    int
	maxActive int
	patterns  []string
	order     []string // scopeID + " " + pattern of each Scan call, in order
	failFor   string   // pattern that returns an error
}

func newFakeDB() *fakeDB {
	return &fakeDB{keys: map[string][]string{}, pageSize: 3}
}

func (f *fakeDB) addScope(sc Scope) { f.scopes = append(f.scopes, sc) }

func (f *fakeDB) addKeys(scope string, keys ...string) {
	f.keys[scope] = append(f.keys[scope], keys...)
}

func (f *fakeDB) source() Source {
	return Source{
		Scopes: func(ctx context.Context) ([]Scope, error) {
			return f.scopes, nil
		},
		Scan: func(ctx context.Context, scopeID, pattern string, cursor uint64, count int64) ([]string, uint64, error) {
			f.mu.Lock()
			f.active++
			if f.active > f.maxActive {
				f.maxActive = f.active
			}
			f.order = append(f.order, scopeID+" "+pattern)
			f.patterns = append(f.patterns, pattern)
			delay := f.delay
			fail := f.failFor != "" && f.failFor == pattern
			keys := append([]string(nil), f.keys[scopeID]...)
			f.mu.Unlock()
			defer func() {
				f.mu.Lock()
				f.active--
				f.mu.Unlock()
			}()
			if delay > 0 {
				select {
				case <-ctx.Done():
					return nil, 0, ctx.Err()
				case <-time.After(delay):
				}
			}
			if fail {
				return nil, 0, errors.New("boom")
			}
			sort.Strings(keys)
			var matched []string
			for _, k := range keys {
				if globMatch(pattern, k) {
					matched = append(matched, k)
				}
			}
			start := int(cursor)
			if start > len(matched) {
				start = len(matched)
			}
			page := f.pageSize
			if page <= 0 {
				page = 3
			}
			end := start + page
			if end >= len(matched) {
				return matched[start:], 0, nil
			}
			return matched[start:end], uint64(end), nil
		},
	}
}

// globMatch handles the Redis MATCH subset the loader uses: a literal
// prefix (with backslash escapes) followed by "*".
func globMatch(pattern, key string) bool {
	star := strings.HasSuffix(pattern, "*")
	lit, _ := unescapeGlob(strings.TrimSuffix(pattern, "*"))
	if star {
		return strings.HasPrefix(key, lit)
	}
	return key == lit
}

func unescapeGlob(s string) (string, bool) {
	var b strings.Builder
	esc := false
	for _, r := range s {
		if esc {
			b.WriteRune(r)
			esc = false
			continue
		}
		if r == '\\' {
			esc = true
			continue
		}
		b.WriteRune(r)
	}
	return b.String(), true
}

// collector records events.
type collector struct {
	mu     sync.Mutex
	events []Event
}

func newCollector() *collector { return &collector{} }

func (c *collector) emit(ev Event) {
	c.mu.Lock()
	c.events = append(c.events, ev)
	c.mu.Unlock()
}

func (c *collector) all() []Event {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]Event(nil), c.events...)
}

// snapshot replays the events into the latest state per node and the
// children of each node.
func (c *collector) snapshot() (nodes map[string]NodeInfo, kids map[string][]NodeInfo, progress Progress) {
	nodes = map[string]NodeInfo{}
	kids = map[string][]NodeInfo{}
	for _, ev := range c.all() {
		progress = ev.Progress
		switch ev.Type {
		case EvScopes:
			for _, n := range ev.Scopes {
				nodes[n.ID] = n
			}
		case EvNode:
			nodes[ev.Node.ID] = ev.Node
		case EvChildren:
			nodes[ev.Node.ID] = ev.Node
			if ev.Incremental {
				list := append([]NodeInfo(nil), kids[ev.Node.ID]...)
				for _, n := range ev.Children {
					replaced := false
					for i := range list {
						if list[i].ID == n.ID {
							list[i] = n
							replaced = true
							break
						}
					}
					if !replaced {
						list = append(list, n)
					}
				}
				sort.Slice(list, func(i, j int) bool { return nodeLess(&list[i], &list[j]) })
				kids[ev.Node.ID] = list
			} else {
				kids[ev.Node.ID] = append([]NodeInfo(nil), ev.Children...)
			}
			for _, n := range ev.Children {
				if _, ok := nodes[n.ID]; !ok {
					nodes[n.ID] = n
				}
			}
		}
	}
	return
}

func (c *collector) wait(t *testing.T, timeout time.Duration) (map[string]NodeInfo, map[string][]NodeInfo, Progress) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		nodes, kids, p := c.snapshot()
		if p.Done && p.Scanned >= 0 && len(c.all()) > 0 {
			// Give the workers a moment to see queued follow-ups.
			time.Sleep(30 * time.Millisecond)
			_, _, p2 := c.snapshot()
			if p2.Done && p2.Active == 0 && p2.Queued == 0 {
				return nodes, kids, p2
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("loader did not finish in %v; progress %+v", timeout, p)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func waitIdle(t *testing.T, c *collector, timeout time.Duration) Progress {
	t.Helper()
	_, _, p := c.wait(t, timeout)
	return p
}

func TestLayeredOrderAndAutoDepth(t *testing.T) {
	f := newFakeDB()
	f.addScope(Scope{ID: "db0", Label: "db0", Count: 9})
	f.addKeys("db0",
		"user:1", "user:2", "user:3",
		"user:profile:1", "user:profile:2",
		"order:1", "order:2",
		"plain",
		"order:item:9",
	)
	col := newCollector()
	l := NewLoader(Config{Concurrency: 3, AutoDepth: 3, EmitInterval: time.Millisecond}, f.source(), col.emit)
	if err := l.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	nodes, kids, _ := col.wait(t, 3*time.Second)

	// Loading events must follow layers: all depth-1 loads before any
	// depth-2 load, all depth-2 before any depth-3 load.
	lastDepth := 0
	for _, ev := range col.all() {
		if ev.Type != EvNode || ev.Node.State != StateLoading {
			continue
		}
		// Only auto nodes (depth <= AutoDepth) are loaded automatically.
		if ev.Node.Depth > 3 {
			t.Fatalf("node at depth %d was auto loaded: %s", ev.Node.Depth, ev.Node.Path)
		}
		if ev.Node.Depth < lastDepth {
			t.Fatalf("depth %d started after depth %d", ev.Node.Depth, lastDepth)
		}
		lastDepth = ev.Node.Depth
	}
	if lastDepth != 3 {
		t.Fatalf("expected scans down to depth 3, last %d", lastDepth)
	}

	rootID := NodeID("db0", "")
	if x := nodes[rootID]; x.Kind != KindScope || x.State != StateLoaded || x.Count != 9 {
		t.Errorf("root = %+v", x)
	}
	top := kids[rootID]
	wantNames := []string{"order", "user"}
	var nsNames []string
	for _, n := range top {
		if n.Kind == KindNamespace {
			nsNames = append(nsNames, n.Name)
		}
	}
	if strings.Join(nsNames, ",") != strings.Join(wantNames, ",") {
		t.Errorf("namespaces at layer 2 = %v, want %v", nsNames, wantNames)
	}
	// leaf key "plain" comes after namespaces
	if top[len(top)-1].Name != "plain" || !top[len(top)-1].IsKey {
		t.Errorf("leaf key should be last: %+v", top[len(top)-1])
	}

	user := nodes[NodeID("db0", "user")]
	if user.Kind != KindNamespace || user.Count != 5 || user.Prefix != "user:" {
		t.Errorf("user node = %+v", user)
	}
	if len(kids[user.ID]) == 0 {
		t.Fatalf("user has no children")
	}
	// "user" also exists as a key? No: only user:1 … so IsKey must stay false.
	if user.IsKey {
		t.Errorf("user must not be a key")
	}

	// depth-3 nodes are scanned with AutoDepth=3: user:profile's children
	// are the two leaf keys.
	profile := nodes[NodeID("db0", "user:profile")]
	if profile.State != StateLoaded || len(kids[profile.ID]) != 2 {
		t.Errorf("user:profile = %+v kids %d", profile, len(kids[profile.ID]))
	}
	// depth-4 nodes (keys) are not scanned.
	if d := nodes[NodeID("db0", "user:profile:1")]; d.State != StateLoaded || d.Depth != 4 || !d.IsKey {
		// Leaves report StateLoaded (nothing to scan) only if set so; accept idle for leaves too.
		if d.Depth != 4 || !d.IsKey {
			t.Errorf("leaf depth 4 = %+v", d)
		}
	}
}

func TestConcurrencyLimit(t *testing.T) {
	f := newFakeDB()
	f.pageSize = 2
	f.delay = 15 * time.Millisecond
	var keys []string
	for i := 0; i < 12; i++ {
		keys = append(keys, "ns"+string(rune('a'+i))+":1", "ns"+string(rune('a'+i))+":2")
	}
	f.addScope(Scope{ID: "db0", Label: "db0", Count: len(keys)})
	f.addKeys("db0", keys...)
	f.delay = 8 * time.Millisecond
	col := newCollector()
	l := NewLoader(Config{Concurrency: 3, AutoDepth: 2, EmitInterval: time.Millisecond}, f.source(), col.emit)
	if err := l.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	col.wait(t, 5*time.Second)
	f.mu.Lock()
	max := f.maxActive
	f.mu.Unlock()
	if max > 3 {
		t.Fatalf("max concurrent scans = %d, want <= 3", max)
	}
	if max < 2 {
		t.Fatalf("max concurrent scans = %d, want some parallelism", max)
	}
}

func TestEnsureLoadedOnDemand(t *testing.T) {
	f := newFakeDB()
	f.addScope(Scope{ID: "db0", Label: "db0", Count: 3})
	f.addKeys("db0", "a:b:c:1", "a:b:c:2", "x")
	col := newCollector()
	l := NewLoader(Config{Concurrency: 2, AutoDepth: 1, EmitInterval: time.Millisecond}, f.source(), col.emit)
	if err := l.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	nodes, kids, _ := col.wait(t, 3*time.Second)
	// AutoDepth 1: only db0 is scanned → layer 2 node "a" exists, idle.
	a := nodes[NodeID("db0", "a")]
	if a.HasChildren != true || a.State != StateIdle {
		t.Fatalf("a = %+v, want idle namespace", a)
	}
	if len(kids[a.ID]) != 0 {
		t.Fatalf("a should have no children yet")
	}
	// Not auto loaded at depth 2.
	f.mu.Lock()
	for _, p := range f.patterns {
		if p == "a:*" || p == "a:b:*" {
			t.Fatalf("depth 2 was auto scanned with AutoDepth=1: %q", p)
		}
	}
	f.mu.Unlock()

	// The user opens "a" → its children are loaded.
	col2 := col
	l.EnsureLoaded(a.ID)
	deadline := time.Now().Add(3 * time.Second)
	for {
		_, kids, _ = col2.snapshot()
		if len(kids[a.ID]) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("EnsureLoaded did not produce children")
		}
		time.Sleep(5 * time.Millisecond)
	}
	kidsOfA := kids[a.ID]
	if len(kidsOfA) != 1 || kidsOfA[0].Path != "a:b" {
		t.Fatalf("children of a = %+v", kidsOfA)
	}
	// Opening a:b and then a:b:c walks deeper on demand.
	ab := kidsOfA[0]
	l.EnsureLoaded(ab.ID)
	deadline = time.Now().Add(3 * time.Second)
	for {
		_, kids, _ = col2.snapshot()
		if len(kids[ab.ID]) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("EnsureLoaded(a:b) did not produce children")
		}
		time.Sleep(5 * time.Millisecond)
	}
	abc := kids[ab.ID][0]
	if abc.Path != "a:b:c" || abc.HasChildren != true {
		t.Fatalf("a:b:c = %+v", abc)
	}
}

func TestKeyThatIsAlsoNamespace(t *testing.T) {
	f := newFakeDB()
	f.addScope(Scope{ID: "db0", Label: "db0", Count: 3})
	f.addKeys("db0", "user", "user:name", "user:age")
	col := newCollector()
	l := NewLoader(Config{Concurrency: 2, AutoDepth: 2, EmitInterval: time.Millisecond}, f.source(), col.emit)
	if err := l.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	nodes, kids, _ := col.wait(t, 3*time.Second)
	user := nodes[NodeID("db0", "user")]
	if !user.IsKey || !user.HasChildren || user.Kind != KindNamespace {
		t.Fatalf("user = %+v, want key and namespace", user)
	}
	if user.Count != 3 {
		t.Errorf("user count = %d, want 3", user.Count)
	}
	if len(kids[user.ID]) != 2 {
		t.Errorf("children of user = %+v", kids[user.ID])
	}
}

func TestChildLimitMarksMore(t *testing.T) {
	f := newFakeDB()
	f.pageSize = 10
	var keys []string
	for i := 0; i < 20; i++ {
		keys = append(keys, "k"+string(rune('a'+i)))
	}
	f.addScope(Scope{ID: "db0", Label: "db0", Count: len(keys)})
	f.addKeys("db0", keys...)
	col := newCollector()
	l := NewLoader(Config{Concurrency: 2, AutoDepth: 1, MaxChildren: 5, EmitInterval: time.Millisecond}, f.source(), col.emit)
	if err := l.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	nodes, kids, _ := col.wait(t, 3*time.Second)
	root := nodes[NodeID("db0", "")]
	if !root.More {
		t.Errorf("More should be set: %+v", root)
	}
	if len(kids[root.ID]) != 5 {
		t.Errorf("children = %d, want 5", len(kids[root.ID]))
	}
	if !root.Approx {
		t.Errorf("count should be approximate")
	}
}

// The glob escaping itself is covered in internal/glob; here the loader
// must scan a namespace whose name holds glob characters literally.
func TestGlobEscaping(t *testing.T) {
	f := newFakeDB()
	f.addScope(Scope{ID: "db0", Label: "db0", Count: 3})
	f.addKeys("db0", "a*b:1", "a*b:2", "axb:1")
	col := newCollector()
	l := NewLoader(Config{Concurrency: 2, AutoDepth: 2, EmitInterval: time.Millisecond}, f.source(), col.emit)
	if err := l.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	nodes, kids, _ := col.wait(t, 3*time.Second)
	// The top-level namespace is "a*b" for two keys and "axb" for one.
	ab := nodes[NodeID("db0", "a*b")]
	if !ab.HasChildren || ab.Count != 2 {
		t.Fatalf("a*b node = %+v", ab)
	}
	if len(kids[ab.ID]) != 2 {
		t.Fatalf("children of a*b = %+v", kids[ab.ID])
	}
	if got := nodes[NodeID("db0", "a*b:1")]; !got.IsKey {
		t.Errorf("a*b:1 missing: %+v", got)
	}
}

func TestScanErrorSetsNodeError(t *testing.T) {
	f := newFakeDB()
	f.addScope(Scope{ID: "db0", Label: "db0", Count: 5})
	f.addKeys("db0", "user:1", "user:2", "other:1")
	f.failFor = "user:*"
	col := newCollector()
	l := NewLoader(Config{Concurrency: 3, AutoDepth: 2, EmitInterval: time.Millisecond}, f.source(), col.emit)
	if err := l.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	col.wait(t, 3*time.Second)
	nodes, _, _ := col.snapshot()
	user := nodes[NodeID("db0", "user")]
	if user.State != StateError || user.Err == "" {
		t.Fatalf("user = %+v, want error", user)
	}
	other := nodes[NodeID("db0", "other")]
	if other.State != StateLoaded {
		t.Errorf("other should still load: %+v", other)
	}
	// A retry after the fault clears loads it.
	f.mu.Lock()
	f.failFor = ""
	f.mu.Unlock()
	l.EnsureLoaded(user.ID)
	deadline := time.Now().Add(3 * time.Second)
	for {
		nodes, _, _ = col.snapshot()
		if nodes[user.ID].State == StateLoaded {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("retry did not load user: %+v", nodes[user.ID])
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestEmptyScopeIsNotScanned(t *testing.T) {
	f := newFakeDB()
	f.addScope(Scope{ID: "db0", Label: "db0", Count: 0})
	col := newCollector()
	l := NewLoader(Config{Concurrency: 2, AutoDepth: 3, EmitInterval: time.Millisecond}, f.source(), col.emit)
	if err := l.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	time.Sleep(60 * time.Millisecond)
	f.mu.Lock()
	n := len(f.patterns)
	f.mu.Unlock()
	if n != 0 {
		t.Fatalf("empty scope was scanned %d times", n)
	}
	nodes, _, _ := col.snapshot()
	if root := nodes[NodeID("db0", "")]; root.State != StateLoaded || root.Count != 0 {
		t.Fatalf("root = %+v", root)
	}
}

func TestUnknownCountScopeStaysExpandable(t *testing.T) {
	// A cluster shard whose DBSIZE failed reports Count -1 (unknown). It
	// must not be mistaken for an empty scope: it stays idle so opening it
	// still scans it, and the scan fills in the real count.
	f := newFakeDB()
	f.addScope(Scope{ID: "10.0.0.1:7001", Label: "10.0.0.1:7001", Kind: ScopeShard, Count: -1})
	f.addKeys("10.0.0.1:7001", "user:1", "user:2")
	col := newCollector()
	l := NewLoader(Config{Concurrency: 2, AutoDepth: 0, EmitInterval: time.Millisecond}, f.source(), col.emit)
	if err := l.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	time.Sleep(40 * time.Millisecond)

	nodes, _, _ := col.snapshot()
	root := nodes[NodeID("10.0.0.1:7001", "")]
	if root.State != StateIdle {
		t.Fatalf("root = %+v, want idle so it can be opened", root)
	}
	f.mu.Lock()
	scanned := len(f.patterns)
	f.mu.Unlock()
	if scanned != 0 {
		t.Fatalf("AutoDepth 0 scanned %d times", scanned)
	}

	l.EnsureLoaded(root.ID)
	deadline := time.Now().Add(3 * time.Second)
	for {
		nodes, kids, _ := col.snapshot()
		if len(kids[root.ID]) > 0 {
			if r := nodes[root.ID]; r.State != StateLoaded || r.Count != 2 {
				t.Fatalf("after opening: root = %+v", r)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("opening a scope with unknown count did not scan it")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestCloseCancelsRunningScans(t *testing.T) {
	f := newFakeDB()
	f.delay = 2 * time.Second
	f.addScope(Scope{ID: "db0", Label: "db0", Count: 5})
	f.addKeys("db0", "a:1", "b:1", "c:1")
	col := newCollector()
	l := NewLoader(Config{Concurrency: 2, AutoDepth: 2, EmitInterval: time.Millisecond}, f.source(), col.emit)
	if err := l.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	time.Sleep(40 * time.Millisecond)
	start := time.Now()
	l.Close()
	if d := time.Since(start); d > time.Second {
		t.Fatalf("Close took %v; running scans were not cancelled", d)
	}
	l.Close() // idempotent
}

func TestSetConcurrency(t *testing.T) {
	f := newFakeDB()
	f.pageSize = 1
	f.delay = 10 * time.Millisecond
	var keys []string
	for i := 0; i < 16; i++ {
		keys = append(keys, "n"+string(rune('a'+i))+":x:1", "n"+string(rune('a'+i))+":x:2")
	}
	f.addScope(Scope{ID: "db0", Label: "db0", Count: len(keys)})
	f.addKeys("db0", keys...)
	col := newCollector()
	l := NewLoader(Config{Concurrency: 1, AutoDepth: 2, EmitInterval: time.Millisecond}, f.source(), col.emit)
	if err := l.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if l.Concurrency() != 1 {
		t.Fatalf("concurrency = %d", l.Concurrency())
	}
	l.SetConcurrency(6)
	if l.Concurrency() != MaxConcurrency {
		t.Fatalf("concurrency = %d, want clamped to %d", l.Concurrency(), MaxConcurrency)
	}
	col.wait(t, 5*time.Second)
	f.mu.Lock()
	max := f.maxActive
	f.mu.Unlock()
	if max > MaxConcurrency {
		t.Fatalf("max active = %d > %d", max, MaxConcurrency)
	}
	if max < 3 {
		t.Fatalf("max active = %d, expected the raised limit to be used", max)
	}
}

func TestQueueInfo(t *testing.T) {
	f := newFakeDB()
	f.pageSize = 1
	f.delay = 4 * time.Millisecond
	f.addScope(Scope{ID: "db0", Label: "db0", Count: 6})
	f.addScope(Scope{ID: "db1", Label: "db1", Count: 3})
	f.addKeys("db0", "a:1", "a:2", "b:1", "b:2", "c:1", "d:1")
	f.addKeys("db1", "x:1", "x:2", "y:1")
	col := newCollector()
	l := NewLoader(Config{Concurrency: 2, AutoDepth: 2, EmitInterval: time.Millisecond}, f.source(), col.emit)
	if err := l.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	col.wait(t, 5*time.Second)

	sawActive, sawLayers := false, false
	for _, ev := range col.all() {
		q := ev.Queue
		if len(q.Active) > 0 {
			sawActive = true
			if len(q.Active) > 2 {
				t.Fatalf("queue shows %d active jobs with concurrency 2", len(q.Active))
			}
			for i, j := range q.Active {
				if j.NodeID == "" || j.Name == "" || j.Depth < 1 || j.ScopeID == "" {
					t.Errorf("bad active job %+v", j)
				}
				if i > 0 && q.Active[i-1].Depth > j.Depth {
					t.Errorf("active jobs not sorted by layer: %+v", q.Active)
				}
			}
			if q.Concurrency != 2 {
				t.Errorf("queue concurrency = %d", q.Concurrency)
			}
		}
		for i := 1; i < len(q.Layers); i++ {
			if q.Layers[i-1].Depth >= q.Layers[i].Depth {
				t.Errorf("layers not sorted: %+v", q.Layers)
			}
		}
		if len(q.Layers) > 0 {
			sawLayers = true
			for _, lq := range q.Layers {
				if lq.Count <= 0 || lq.Depth < 1 {
					t.Errorf("bad layer queue %+v", lq)
				}
			}
		}
	}
	if !sawActive || !sawLayers {
		t.Errorf("queue info never showed active=%v layers=%v", sawActive, sawLayers)
	}
	last := col.all()[len(col.all())-1].Queue
	if !last.Done || len(last.Active) != 0 || len(last.Layers) != 0 || last.Scanned < 8 || last.Layer != 0 {
		t.Errorf("final queue = %+v", last)
	}
}

func TestQueueUserPriority(t *testing.T) {
	f := newFakeDB()
	f.pageSize = 10
	f.addScope(Scope{ID: "db0", Label: "db0", Count: 4})
	f.addKeys("db0", "a:b:c:1", "a:b:c:2", "a:b:d:3", "x")
	col := newCollector()
	l := NewLoader(Config{Concurrency: 1, AutoDepth: 1, EmitInterval: time.Millisecond}, f.source(), col.emit)
	if err := l.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	nodes, _, _ := col.wait(t, 3*time.Second)
	a := nodes[NodeID("db0", "a")]
	if a.State != StateIdle {
		t.Fatalf("a = %+v, want idle", a)
	}
	l.EnsureLoaded(a.ID)
	evs := col.all()
	last := evs[len(evs)-1]
	if last.Queue.User != 1 {
		t.Errorf("EnsureLoaded did not queue a user job: %+v", last.Queue)
	}
	queuedFound := false
	for _, lq := range last.Queue.Layers {
		if lq.Depth == 2 && lq.Count >= 1 {
			queuedFound = true
		}
	}
	if !queuedFound {
		t.Errorf("queued layers = %+v, want depth 2", last.Queue.Layers)
	}
	// Wait for the user job to run and produce children.
	deadline := time.Now().Add(3 * time.Second)
	for {
		_, kids, _ := col.snapshot()
		if len(kids[a.ID]) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("user job did not run")
		}
		time.Sleep(5 * time.Millisecond)
	}
	final := col.all()[len(col.all())-1].Queue
	if !final.Done || final.User != 0 {
		t.Errorf("after user job queue = %+v", final)
	}
}

// TestLazyDefault checks the default: after Start only the first layer is
// listed, nothing is scanned, and each layer loads when it is opened.
func TestLazyDefault(t *testing.T) {
	f := newFakeDB()
	f.addScope(Scope{ID: "db0", Label: "db0", Count: 4})
	f.addScope(Scope{ID: "db1", Label: "db1", Count: 1})
	f.addKeys("db0", "user:1", "user:2", "user:profile:1", "order:1")
	f.addKeys("db1", "session:9")
	col := newCollector()
	// No AutoDepth: the default is lazy (0).
	l := NewLoader(Config{Concurrency: 3, EmitInterval: time.Millisecond}, f.source(), col.emit)
	if err := l.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer l.Close()

	nodes, kids, p := col.wait(t, 3*time.Second)
	if !p.Done || p.Scanned != 0 {
		t.Fatalf("after Start progress = %+v, want idle and nothing scanned", p)
	}
	sc, ok := nodes[NodeID("db0", "")]
	if !ok || sc.Kind != KindScope || sc.State != StateIdle || !sc.HasChildren || sc.Count != 4 {
		t.Fatalf("db0 = %+v", sc)
	}
	if len(kids[sc.ID]) != 0 {
		t.Fatalf("db0 children before opening = %v", kids[sc.ID])
	}
	f.mu.Lock()
	if len(f.order) != 0 {
		t.Fatalf("scanned before the user opened anything: %v", f.order)
	}
	f.mu.Unlock()

	// Opening db0 scans only it: its children appear, one layer deeper.
	l.EnsureLoaded(sc.ID)
	deadline := time.Now().Add(3 * time.Second)
	for {
		_, kids, _ = col.snapshot()
		if len(kids[sc.ID]) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("EnsureLoaded(db0) did not produce children")
		}
		time.Sleep(5 * time.Millisecond)
	}
	waitIdle(t, col, 3*time.Second)
	kidsOfDb := kids[sc.ID]
	if len(kidsOfDb) != 2 || kidsOfDb[0].Path != "order" || kidsOfDb[1].Path != "user" {
		t.Fatalf("children of db0 = %+v", kidsOfDb)
	}
	user := kidsOfDb[1]
	if user.State != StateIdle || !user.HasChildren || user.Count != 3 {
		t.Fatalf("user = %+v, want idle namespace with count 3", user)
	}
	if kidsOfDb[0].Kind != KindNamespace || kidsOfDb[0].State != StateIdle || kidsOfDb[0].Count != 1 {
		t.Fatalf("order = %+v, want idle namespace with count 1", kidsOfDb[0])
	}
	nodes, kids, _ = col.snapshot()
	if len(kids[user.ID]) != 0 || nodes[NodeID("db0", "user:profile")].ID != "" {
		t.Fatalf("opening db0 must not scan deeper nodes")
	}
	f.mu.Lock()
	for _, o := range f.order {
		if o != "db0 *" {
			t.Fatalf("scans after opening db0 = %v, want only db0's own layer", f.order)
		}
	}
	if len(f.order) == 0 {
		t.Fatal("opening db0 did not scan it")
	}
	f.mu.Unlock()

	// Opening "user" loads its next layer only.
	l.EnsureLoaded(user.ID)
	deadline = time.Now().Add(3 * time.Second)
	for {
		_, kids, _ = col.snapshot()
		if len(kids[user.ID]) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("EnsureLoaded(user) did not produce children")
		}
		time.Sleep(5 * time.Millisecond)
	}
	waitIdle(t, col, 3*time.Second)
	ku := kids[user.ID]
	if len(ku) != 2 || ku[0].Path != "user:1" || ku[1].Path != "user:2" {
		// "user:profile" is a namespace child too; order: namespaces first.
		if len(ku) != 3 || ku[0].Path != "user:profile" {
			t.Fatalf("children of user = %+v", ku)
		}
	}
	prof := ku[0]
	if prof.State != StateIdle || !prof.HasChildren || prof.Count != 1 {
		t.Fatalf("user:profile = %+v", prof)
	}
	nodes, _, _ = col.snapshot()
	if nodes[NodeID("db0", "user:profile")].State == StateLoaded {
		t.Fatalf("user:profile was scanned without being opened")
	}
	// db1 was never opened: still idle, never scanned.
	f.mu.Lock()
	for _, p := range f.order {
		if strings.HasPrefix(p, "db1 ") {
			t.Fatalf("db1 scanned without being opened: %v", f.order)
		}
		if p == "user:profile:*" {
			t.Fatalf("user:profile scanned without being opened: %v", f.order)
		}
	}
	f.mu.Unlock()
}

// TestScanWarnAndAbort: crossing WarnKeys emits one warning, and Abort
// stops the running scan and leaves the node retryable.
func TestScanWarnAndAbort(t *testing.T) {
	f := newFakeDB()
	f.pageSize = 5
	f.delay = 15 * time.Millisecond
	var keys []string
	for i := 0; i < 100; i++ {
		keys = append(keys, fmt.Sprintf("ns%03d:key", i))
	}
	f.addScope(Scope{ID: "db0", Label: "db0", Count: len(keys)})
	f.addKeys("db0", keys...)
	col := newCollector()
	l := NewLoader(Config{Concurrency: 1, WarnKeys: 20, EmitInterval: time.Millisecond}, f.source(), col.emit)
	if err := l.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	id := NodeID("db0", "")
	l.EnsureLoaded(id)

	deadline := time.Now().Add(3 * time.Second)
	for {
		warnings := 0
		for _, ev := range col.all() {
			if ev.Type == EvWarn && ev.Node.ID == id {
				warnings++
				if ev.WarnKeys < 20 {
					t.Fatalf("warning after %d keys, want >= 20", ev.WarnKeys)
				}
			}
		}
		if warnings > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no EvWarn emitted for a large scan")
		}
		time.Sleep(2 * time.Millisecond)
	}
	l.Abort(id)

	deadline = time.Now().Add(3 * time.Second)
	for {
		nodes, _, _ := col.snapshot()
		if n := nodes[id]; n.State == StateStopped && strings.Contains(n.Err, "stopped") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("aborted node = %+v, want StateStopped with stop note", nodes[id])
		}
		time.Sleep(2 * time.Millisecond)
	}
	warnings := 0
	for _, ev := range col.all() {
		if ev.Type == EvWarn && ev.Node.ID == id {
			warnings++
		}
	}
	if warnings != 1 {
		t.Errorf("warnings = %d, want exactly one per scan", warnings)
	}
	// The aborted scan stopped well before the whole keyspace was read.
	f.mu.Lock()
	scans := len(f.order)
	f.mu.Unlock()
	if scans >= 20 {
		t.Errorf("aborted scan kept running: %d batches", scans)
	}
}

// TestSeenCapEstimatesCount: past WarnKeys the dedupe set stops growing
// (memory stays bounded) and the count is flagged as approximate.
func TestSeenCapEstimatesCount(t *testing.T) {
	f := newFakeDB()
	f.pageSize = 10
	var keys []string
	for i := 0; i < 60; i++ {
		keys = append(keys, fmt.Sprintf("app:cache:%03d", i))
	}
	f.addScope(Scope{ID: "db0", Label: "db0", Count: len(keys)})
	f.addKeys("db0", keys...)
	col := newCollector()
	l := NewLoader(Config{Concurrency: 1, WarnKeys: 10, EmitInterval: time.Millisecond}, f.source(), col.emit)
	if err := l.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	id := NodeID("db0", "")
	l.EnsureLoaded(id)
	nodes, kids, _ := col.wait(t, 3*time.Second)
	root := nodes[id]
	if root.State != StateLoaded || root.Count != 60 || !root.Approx {
		t.Fatalf("db0 = %+v, want loaded, 60 matches, approximate", root)
	}
	ck := kids[id]
	if len(ck) != 1 || ck[0].Path != "app" || ck[0].Count != 60 || !ck[0].Approx {
		t.Fatalf("children of db0 = %+v, want one approximate app namespace with 60", ck)
	}
}

// TestAbortCancelsInFlightScan: Abort cancels the SCAN call in flight, so
// a scan stuck in a slow call ends right away instead of waiting for the
// call's timeout.
func TestAbortCancelsInFlightScan(t *testing.T) {
	f := newFakeDB()
	f.delay = 2 * time.Second
	f.addScope(Scope{ID: "db0", Label: "db0", Count: 10})
	f.addKeys("db0", "a:1", "a:2", "b:1")
	col := newCollector()
	l := NewLoader(Config{Concurrency: 1, EmitInterval: time.Millisecond}, f.source(), col.emit)
	if err := l.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	id := NodeID("db0", "")
	l.EnsureLoaded(id)

	// Wait until the scan is inside its first (slow) SCAN call.
	deadline := time.Now().Add(2 * time.Second)
	for {
		f.mu.Lock()
		started := len(f.order) > 0
		f.mu.Unlock()
		if started {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("scan never started")
		}
		time.Sleep(2 * time.Millisecond)
	}

	start := time.Now()
	l.Abort(id)
	deadline = time.Now().Add(1500 * time.Millisecond)
	for {
		nodes, _, _ := col.snapshot()
		if n := nodes[id]; n.State == StateStopped && strings.Contains(n.Err, "stopped") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("aborted node = %+v, want StateStopped with stop note", nodes[id])
		}
		time.Sleep(2 * time.Millisecond)
	}
	if took := time.Since(start); took > time.Second {
		t.Errorf("Abort took %v to stop a 2s SCAN, want it cancelled right away", took)
	}
}

// TestPartialCommitsAreIncremental: periodic partial commits send only
// children added or changed since the previous partial commit, while the
// final commit still carries the complete child list.
func TestPartialCommitsAreIncremental(t *testing.T) {
	f := newFakeDB()
	f.pageSize = 5
	f.delay = 5 * time.Millisecond
	var keys []string
	for i := 0; i < 30; i++ {
		keys = append(keys, fmt.Sprintf("ns%02d:k", i))
	}
	f.addScope(Scope{ID: "db0", Label: "db0", Count: len(keys)})
	f.addKeys("db0", keys...)
	col := newCollector()
	l := NewLoader(Config{Concurrency: 1, EmitInterval: time.Millisecond}, f.source(), col.emit)
	if err := l.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	id := NodeID("db0", "")
	l.EnsureLoaded(id)
	if _, kids, _ := col.wait(t, 5*time.Second); len(kids[id]) != 30 {
		t.Fatalf("final children = %d, want 30", len(kids[id]))
	}

	partialEvents, incrementalSends := 0, 0
	seenPartial := map[string]int{}
	finalFull := false
	for _, ev := range col.all() {
		if ev.Type != EvChildren || ev.Node.ID != id {
			continue
		}
		if ev.Node.State == StateLoaded {
			if ev.Incremental {
				t.Errorf("final commit marked incremental")
			}
			if len(ev.Children) != 30 {
				t.Errorf("final commit carries %d children, want 30", len(ev.Children))
			}
			finalFull = true
			continue
		}
		if ev.Node.State != StatePartial {
			continue
		}
		partialEvents++
		if !ev.Incremental {
			t.Fatalf("partial commit is not incremental: %+v", ev)
		}
		for _, c := range ev.Children {
			incrementalSends++
			seenPartial[c.Path]++
		}
	}
	if partialEvents == 0 {
		t.Fatal("no partial commits observed; test needs a slower page or smaller EmitInterval")
	}
	if !finalFull {
		t.Fatal("no full final commit observed")
	}
	// Each namespace is one key with a stable count of 1: it should be
	// sent at most once across incremental commits, not repeated per
	// commit. The last page goes straight into the final full commit, so
	// fewer than 30 are sent incrementally.
	if incrementalSends == 0 || incrementalSends > 30 {
		t.Errorf("incremental child sends = %d, want 1..30", incrementalSends)
	}
	for p, n := range seenPartial {
		if n > 1 {
			t.Errorf("child %s sent %d times in incremental commits", p, n)
		}
	}
}

// TestStoppedNodeNeedsExplicitRescan: a stopped scan leaves the node in
// StateStopped and opening it again (EnsureLoaded) is a no-op — it only
// shows what was found. Rescan is what starts a fresh scan.
func TestStoppedNodeNeedsExplicitRescan(t *testing.T) {
	f := newFakeDB()
	f.pageSize = 4
	f.delay = 10 * time.Millisecond
	var keys []string
	for i := 0; i < 40; i++ {
		keys = append(keys, fmt.Sprintf("ns%02d:key", i))
	}
	f.addScope(Scope{ID: "db0", Label: "db0", Count: len(keys)})
	f.addKeys("db0", keys...)
	col := newCollector()
	l := NewLoader(Config{Concurrency: 2, EmitInterval: time.Millisecond}, f.source(), col.emit)
	if err := l.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	id := NodeID("db0", "")
	l.EnsureLoaded(id)

	// Wait for a partial commit with some children, then stop the scan.
	deadline := time.Now().Add(3 * time.Second)
	for {
		nodes, kids, _ := col.snapshot()
		if nodes[id].State == StatePartial && len(kids[id]) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("scan never committed partial children")
		}
		time.Sleep(2 * time.Millisecond)
	}
	l.Abort(id)
	deadline = time.Now().Add(3 * time.Second)
	for {
		nodes, _, _ := col.snapshot()
		if nodes[id].State == StateStopped {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("node after abort = %+v, want stopped", nodes[id])
		}
		time.Sleep(2 * time.Millisecond)
	}
	f.mu.Lock()
	scansAfterStop := len(f.order)
	f.mu.Unlock()

	// Opening a stopped node must not restart the scan.
	l.EnsureLoaded(id)
	time.Sleep(30 * time.Millisecond)
	nodes, kids, _ := col.snapshot()
	if nodes[id].State != StateStopped {
		t.Fatalf("EnsureLoaded restarted a stopped node: %+v", nodes[id])
	}
	if len(kids[id]) == 0 {
		t.Errorf("partial children were dropped when the scan stopped")
	}
	f.mu.Lock()
	scansNow := len(f.order)
	f.mu.Unlock()
	if scansNow != scansAfterStop {
		t.Errorf("EnsureLoaded issued %d new scans on a stopped node", scansNow-scansAfterStop)
	}

	// Rescan starts over and completes with the full child set.
	l.Rescan(id)
	deadline = time.Now().Add(5 * time.Second)
	for {
		nodes, kids, _ = col.snapshot()
		if nodes[id].State == StateLoaded {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("node after rescan = %+v, want loaded", nodes[id])
		}
		time.Sleep(5 * time.Millisecond)
	}
	if len(kids[id]) != 40 {
		t.Errorf("children after rescan = %d, want 40", len(kids[id]))
	}
}

// TestAbortQueuedNodeIsStopped: stopping a job that has not started drops
// it from the queue and leaves the node stopped, rescan-able, not failed.
func TestAbortQueuedNodeIsStopped(t *testing.T) {
	f := newFakeDB()
	f.pageSize = 5
	f.delay = 20 * time.Millisecond
	f.addScope(Scope{ID: "db0", Label: "db0", Count: 10})
	f.addKeys("db0", "a:1", "a:2")
	col := newCollector()
	l := NewLoader(Config{Concurrency: 1, EmitInterval: time.Millisecond}, f.source(), col.emit)
	if err := l.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer l.Close()

	// Queue two namespace scans: db0 occupies the only worker, ns is waiting.
	nsID := NodeID("db0", "ns")
	l.mu.Lock()
	l.nodes[nsID] = &NodeInfo{
		ID: nsID, ScopeID: "db0", Path: "ns", Name: "ns", Depth: 2,
		Kind: KindNamespace, HasChildren: true, Prefix: "ns:", State: StateIdle, Approx: true,
	}
	l.mu.Unlock()
	l.EnsureLoaded(NodeID("db0", ""))
	l.EnsureLoaded(nsID)

	// Wait until ns is queued behind the running db0 scan.
	deadline := time.Now().Add(2 * time.Second)
	for {
		nodes, _, _ := col.snapshot()
		if nodes[nsID].State == StateQueued {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("ns never queued: %+v", nodes[nsID])
		}
		time.Sleep(2 * time.Millisecond)
	}
	l.Abort(nsID)
	nodes, _, _ := col.snapshot()
	if nodes[nsID].State != StateStopped {
		t.Fatalf("queued abort = %+v, want stopped", nodes[nsID])
	}
	l.Rescan(nsID)
	deadline = time.Now().Add(5 * time.Second)
	for {
		nodes, _, _ = col.snapshot()
		if nodes[nsID].State == StateLoaded {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("ns after rescan = %+v, want loaded", nodes[nsID])
		}
		time.Sleep(5 * time.Millisecond)
	}
}
