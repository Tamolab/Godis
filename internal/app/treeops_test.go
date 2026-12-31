package app

import (
	"testing"

	"godis/internal/redisx"
	"godis/internal/tree"
)

// TestApplyEventIncrementalChildren: partial EvChildren events carry only
// changed/new children, and the app merges them into the parent's child
// list (updating counts, adding rows and keeping loader order).
func TestApplyEventIncrementalChildren(t *testing.T) {
	a := New([]redisx.Profile{{Name: "p", Mode: redisx.ModeStandalone, Addrs: []string{"127.0.0.1:1"}}}, func([]redisx.Profile) error { return nil })
	parent := tree.NodeInfo{
		ID: tree.NodeID("db0", "user"), ScopeID: "db0", Path: "user", Name: "user",
		Depth: 2, Kind: tree.KindNamespace, HasChildren: true, Prefix: "user:",
	}
	a.applyEvent(tree.Event{Type: tree.EvNode, Node: parent})

	keyA := tree.NodeInfo{ID: tree.NodeID("db0", "user:b"), ScopeID: "db0", Path: "user:b", Name: "b", Depth: 3, Kind: tree.KindKey, IsKey: true, Count: 1}
	ns := tree.NodeInfo{ID: tree.NodeID("db0", "user:a"), ScopeID: "db0", Path: "user:a", Name: "a", Depth: 3, Kind: tree.KindNamespace, HasChildren: true, Prefix: "user:a:", Count: 1}
	a.applyEvent(tree.Event{Type: tree.EvChildren, Node: parent, Children: []tree.NodeInfo{keyA, ns}, Incremental: true})

	p := a.nodes[parent.ID]
	if len(p.Kids) != 2 {
		t.Fatalf("kids after first incremental = %d, want 2", len(p.Kids))
	}
	// Namespace sorts before keys.
	if p.Kids[0].name != "a" || p.Kids[1].name != "b" {
		t.Fatalf("order = %q, %q; want a, b", p.Kids[0].name, p.Kids[1].name)
	}

	// Update keyA and add another key; only these two arrive.
	keyA.More = true
	keyZ := tree.NodeInfo{ID: tree.NodeID("db0", "user:z"), ScopeID: "db0", Path: "user:z", Name: "z", Depth: 3, Kind: tree.KindKey, IsKey: true, Count: 1}
	a.applyEvent(tree.Event{Type: tree.EvChildren, Node: parent, Children: []tree.NodeInfo{keyA, keyZ}, Incremental: true})

	if len(p.Kids) != 3 {
		t.Fatalf("kids after second incremental = %d, want 3", len(p.Kids))
	}
	if p.Kids[0].name != "a" || p.Kids[1].name != "b" || p.Kids[2].name != "z" {
		t.Fatalf("order = %q, %q, %q; want a, b, z", p.Kids[0].name, p.Kids[1].name, p.Kids[2].name)
	}
	if !a.nodes[keyA.ID].more.Peek() {
		t.Errorf("updated child should have been merged in place")
	}
}
