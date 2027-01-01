package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	redis "github.com/redis/go-redis/v9"

	"godis/internal/redisx"
)

func TestClusterSession(t *testing.T) {
	ctx := context.Background()
	addrs := startClusterUI(t, 3)

	// Seed keys of a few namespaces across the cluster's slots.
	rc := redis.NewClusterClient(&redis.ClusterOptions{Addrs: addrs})
	defer rc.Close()
	keys := []string{"user:1", "user:2", "user:3", "user:profile:1", "order:1", "order:2", "order:3", "tags", "plain", "board", "events:1", "session:abc"}
	deadline := time.Now().Add(20 * time.Second)
	for _, k := range keys {
		for {
			err := rc.Set(ctx, k, "v-"+k, 0).Err()
			if err == nil {
				break
			}
			if !strings.Contains(strings.ToUpper(err.Error()), "CLUSTERDOWN") || time.Now().After(deadline) {
				t.Fatalf("seed %s: %v", k, err)
			}
			time.Sleep(150 * time.Millisecond)
		}
	}

	p := redisx.Profile{Name: "Test cluster", Mode: redisx.ModeCluster, Addrs: addrs}
	p.Normalize()
	// Read-only connections cannot seed; no matter, keys are in already.
	a := New([]redisx.Profile{p}, func([]redisx.Profile) error { return nil })
	tt := ui.NewTester(a.View, 1360, 860)
	defer tt.Close()
	tt.Frame()

	if err := tt.Click("Test cluster"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, "cluster connected", func() bool { return a.connected.Peek() })
	if a.mode != redisx.ModeCluster {
		t.Fatalf("mode = %s, want cluster", a.mode)
	}
	if a.modeLabel.Peek() != "Cluster · 3 shards" {
		t.Errorf("mode badge = %q", a.modeLabel.Peek())
	}
	if !a.conn.IsReadOnly() || a.writable.Peek() {
		t.Errorf("cluster session must start read-only")
	}
	pumpIdle(t, tt, a)
	tt.Frame()
	if !tt.HasText("3 master shards") {
		t.Errorf("tree summary missing: %q", tt.Texts())
	}
	roots := a.roots.Peek()
	if len(roots) != 3 {
		t.Fatalf("roots = %d, want 3 shards", len(roots))
	}
	// On demand: nothing is scanned until a shard is opened.
	if pr := a.progress.Peek(); pr.Scanned != 0 {
		t.Fatalf("scanned %d nodes before opening a shard", pr.Scanned)
	}
	shard := expand(t, tt, a, roots[0].id)
	if len(shard.Kids) == 0 {
		t.Fatalf("opening shard %s listed no children", shard.name)
	}

	// Every shard lists its own keys; together they cover every seeded key.
	seen := map[string]bool{}
	for _, n := range roots {
		a.selectNode(n.id)
		pump(t, tt, "keys of "+n.name, func() bool { return !a.keysLoading.Peek() && len(a.keys.Peek()) > 0 })
		for _, k := range a.keys.Peek() {
			seen[k.Key] = true
		}
	}
	for _, k := range keys {
		if !seen[k] {
			t.Errorf("cluster listing missed %q", k)
		}
	}

	// Reading a value through the shard that listed it works.
	a.selectNode(roots[0].id)
	pump(t, tt, "first shard relisted", func() bool { return !a.keysLoading.Peek() })
	found := ""
	for _, n := range roots {
		a.selectNode(n.id)
		pump(t, tt, "relist", func() bool { return !a.keysLoading.Peek() })
		for _, k := range a.keys.Peek() {
			if k.Key == "tags" {
				found = n.id
			}
		}
	}
	if found == "" {
		t.Fatalf("tags not listed by any shard")
	}
	a.selectNode(found)
	a.selKey.Set("tags")
	pump(t, tt, "cluster value", func() bool {
		v := a.val.Peek()
		return v != nil && v.Key == "tags" && v.Str == "v-tags"
	})
}

func TestSentinelSession(t *testing.T) {
	ctx := context.Background()
	masterAddr, sentinelAddr := startSentinelUI(t)
	raw := redis.NewClient(&redis.Options{Addr: masterAddr})
	defer raw.Close()
	if err := raw.Set(ctx, "user:1", "alice", 0).Err(); err != nil {
		t.Fatal(err)
	}
	if err := raw.RPush(ctx, "order:1", "a", "b").Err(); err != nil {
		t.Fatal(err)
	}

	p := redisx.Profile{Name: "Sentinel cache", Mode: redisx.ModeSentinel, Addrs: []string{sentinelAddr}, MasterName: "mymaster"}
	p.Normalize()
	a := New([]redisx.Profile{p}, func([]redisx.Profile) error { return nil })
	tt := ui.NewTester(a.View, 1360, 860)
	defer tt.Close()
	tt.Frame()

	if err := tt.Click("Sentinel cache"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, "sentinel connected", func() bool { return a.connected.Peek() })
	if a.mode != redisx.ModeSentinel {
		t.Fatalf("mode = %s, want sentinel", a.mode)
	}
	if a.modeLabel.Peek() != "Sentinel · mymaster" {
		t.Errorf("mode badge = %q", a.modeLabel.Peek())
	}
	pumpIdle(t, tt, a)
	pump(t, tt, "sentinel keys loaded", func() bool { return !a.keysLoading.Peek() && len(a.keys.Peek()) > 0 })
	// The database row is listed; its namespaces load when opened.
	expand(t, tt, a, "db0\x00")
	if a.nodes["db0\x00user"] == nil || a.nodes["db0\x00order"] == nil {
		t.Errorf("db0 children missing after opening it: %v", a.nodes)
	}
	names := map[string]bool{}
	for _, k := range a.keys.Peek() {
		names[k.Key] = true
	}
	if !names["user:1"] || !names["order:1"] {
		t.Errorf("keys via sentinel = %v", names)
	}
	clickKey(t, tt, a, "user:1")
	pump(t, tt, "sentinel value", func() bool {
		v := a.val.Peek()
		return v != nil && v.Key == "user:1" && v.Str == "alice"
	})
	if !a.conn.IsReadOnly() {
		t.Errorf("sentinel session must start read-only")
	}
}
