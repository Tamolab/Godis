package tree

import (
	"context"
	"testing"
	"time"
)

func startTree(t *testing.T, keys ...string) (*Loader, *collector, *fakeDB) {
	t.Helper()
	f := newFakeDB()
	f.addScope(Scope{ID: "db0", Label: "db0", Count: len(keys)})
	f.addKeys("db0", keys...)
	c := newCollector()
	l := NewLoader(Config{}, f.source(), c.emit)
	if err := l.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(l.Close)
	l.EnsureLoaded(NodeID("db0", ""))
	c.wait(t, 2*time.Second)
	return l, c, f
}

func kidNames(nodes map[string]NodeInfo, kids map[string][]NodeInfo, parent string) []string {
	var out []string
	for _, n := range kids[parent] {
		out = append(out, n.Name)
	}
	return out
}

func equalStrings(a, b []string) bool {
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

func TestRemoveKeyUpdatesTree(t *testing.T) {
	l, c, _ := startTree(t, "user:1", "user:2", "order:1", "plain")
	nodes, kids, _ := c.snapshot()
	root := NodeID("db0", "")
	if got := kidNames(nodes, kids, root); !equalStrings(got, []string{"order", "user", "plain"}) {
		t.Fatalf("initial children = %v", got)
	}
	if nodes[root].Count != 4 || nodes[NodeID("db0", "user")].Count != 2 {
		t.Fatalf("initial counts: db0=%d user=%d", nodes[root].Count, nodes[NodeID("db0", "user")].Count)
	}

	// Deleting a key under a namespace drops the counts above it but keeps
	// the namespace, whose other keys still exist on the server.
	l.RemoveKey("db0", "user:1")
	nodes, kids, _ = c.snapshot()
	if nodes[root].Count != 3 || nodes[NodeID("db0", "user")].Count != 1 {
		t.Errorf("after removing user:1: db0=%d user=%d, want 3 and 1", nodes[root].Count, nodes[NodeID("db0", "user")].Count)
	}
	if got := kidNames(nodes, kids, root); !equalStrings(got, []string{"order", "user", "plain"}) {
		t.Errorf("children after removing user:1 = %v", got)
	}

	// Deleting the last key under the namespace takes the namespace with it.
	l.RemoveKey("db0", "user:2")
	nodes, kids, _ = c.snapshot()
	if got := kidNames(nodes, kids, root); !equalStrings(got, []string{"order", "plain"}) {
		t.Errorf("children after removing user:2 = %v, want the empty namespace gone", got)
	}
	if nodes[root].Count != 2 {
		t.Errorf("db0 count = %d, want 2", nodes[root].Count)
	}

	// Removing a key the tree does not hold changes nothing.
	l.RemoveKey("db0", "nope")
	nodes, _, _ = c.snapshot()
	if nodes[root].Count != 2 {
		t.Errorf("count after removing unknown key = %d, want 2", nodes[root].Count)
	}
}

func TestRemoveKeyThatIsAlsoNamespace(t *testing.T) {
	l, c, _ := startTree(t, "user", "user:1", "plain")
	l.EnsureLoaded(NodeID("db0", "user"))
	c.wait(t, 2*time.Second)

	nodes, _, _ := c.snapshot()
	user := NodeID("db0", "user")
	if n := nodes[user]; !n.IsKey || !n.HasChildren || n.Count != 2 {
		t.Fatalf("user node = %+v, want a key that is also a namespace with 2 keys", n)
	}

	// Removing the key under the namespace leaves the key itself, now a
	// plain key since its scanned namespace has no children left.
	l.RemoveKey("db0", "user:1")
	nodes, _, _ = c.snapshot()
	if n := nodes[user]; !n.IsKey || n.HasChildren || n.Kind != KindKey || n.Count != 1 {
		t.Errorf("after removing user:1, user = %+v, want a plain key", n)
	}

	// Removing that key takes the whole node.
	l.RemoveKey("db0", "user")
	nodes, kids, _ := c.snapshot()
	if got := kidNames(nodes, kids, NodeID("db0", "")); !equalStrings(got, []string{"plain"}) {
		t.Errorf("children = %v, want just plain", got)
	}
}

func TestAddKeyBuildsNamespaces(t *testing.T) {
	l, c, _ := startTree(t, "plain")
	root := NodeID("db0", "")
	l.AddKey("db0", "user:1")
	nodes, kids, _ := c.snapshot()
	if got := kidNames(nodes, kids, root); !equalStrings(got, []string{"user", "plain"}) {
		t.Fatalf("children after add = %v, want user then plain", got)
	}
	user := NodeID("db0", "user")
	if n := nodes[user]; n.Kind != KindNamespace || !n.HasChildren || n.Count != 1 {
		t.Errorf("user namespace = %+v", n)
	}
	if got := kidNames(nodes, kids, user); !equalStrings(got, []string{"1"}) {
		t.Errorf("user children = %v, want [1]", got)
	}
	if nodes[root].Count != 2 {
		t.Errorf("db0 count = %d, want 2", nodes[root].Count)
	}

	// Adding the same key again changes nothing.
	l.AddKey("db0", "user:1")
	nodes, _, _ = c.snapshot()
	if nodes[root].Count != 2 || nodes[user].Count != 1 {
		t.Errorf("duplicate add changed counts: db0=%d user=%d", nodes[root].Count, nodes[user].Count)
	}

	// A second key lands in the same namespace in sorted order.
	l.AddKey("db0", "user:2")
	nodes, kids, _ = c.snapshot()
	if got := kidNames(nodes, kids, user); !equalStrings(got, []string{"1", "2"}) {
		t.Errorf("user children = %v, want [1 2]", got)
	}
	if nodes[user].Count != 2 || nodes[root].Count != 3 {
		t.Errorf("counts after second add: db0=%d user=%d", nodes[root].Count, nodes[user].Count)
	}

	// A key named like the namespace upgrades the namespace to a key too.
	l.AddKey("db0", "user")
	nodes, _, _ = c.snapshot()
	if n := nodes[user]; !n.IsKey || n.Kind != KindNamespace || n.Count != 3 {
		t.Errorf("user after adding the bare key = %+v", n)
	}
	if nodes[root].Count != 4 {
		t.Errorf("db0 count = %d, want 4", nodes[root].Count)
	}

	// Removing every key empties the namespace away.
	for _, k := range []string{"user:1", "user:2", "user"} {
		l.RemoveKey("db0", k)
	}
	nodes, kids, _ = c.snapshot()
	if got := kidNames(nodes, kids, root); !equalStrings(got, []string{"plain"}) {
		t.Errorf("children = %v, want just plain", got)
	}
	if nodes[root].Count != 1 {
		t.Errorf("db0 count = %d, want 1", nodes[root].Count)
	}
}

func TestAddKeyUpgradesExistingKeyNode(t *testing.T) {
	l, c, _ := startTree(t, "user")
	root := NodeID("db0", "")
	user := NodeID("db0", "user")
	nodes, _, _ := c.snapshot()
	if n := nodes[user]; n.Kind != KindKey || !n.IsKey || n.HasChildren {
		t.Fatalf("user = %+v, want a plain key", n)
	}

	l.AddKey("db0", "user:1")
	nodes, kids, _ := c.snapshot()
	if n := nodes[user]; n.Kind != KindNamespace || !n.HasChildren || !n.IsKey || n.Count != 2 {
		t.Errorf("user after add = %+v, want a namespace+key with 2 keys", n)
	}
	if got := kidNames(nodes, kids, user); !equalStrings(got, []string{"1"}) {
		t.Errorf("user children = %v, want [1]", got)
	}
	if nodes[root].Count != 2 {
		t.Errorf("db0 count = %d, want 2", nodes[root].Count)
	}

	// Unknown scopes are ignored.
	l.AddKey("db9", "x")
	l.RemoveKey("db9", "x")
	nodes, _, _ = c.snapshot()
	if nodes[root].Count != 2 {
		t.Errorf("unknown scope changed db0 count to %d", nodes[root].Count)
	}
}
