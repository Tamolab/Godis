package redisx

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"godis/internal/tree"
)

func TestSentinelIntegration(t *testing.T) {
	ctx := context.Background()
	masterAddr := startRedis(t, "sentinel-master")
	seed := newRaw(masterAddr)
	defer seed.Close()
	if err := seed.Set(ctx, "user:1", "alice", 0).Err(); err != nil {
		t.Fatal(err)
	}
	if err := seed.Set(ctx, "user:2", "bob", 0).Err(); err != nil {
		t.Fatal(err)
	}
	if err := seed.RPush(ctx, "queue:jobs", "a", "b").Err(); err != nil {
		t.Fatal(err)
	}

	// A sentinel watching the master.
	sport := freePort(t)
	sdir := t.TempDir()
	saddr := "127.0.0.1:" + itoa(sport)
	_, mport, ok := strings.Cut(masterAddr, ":")
	if !ok {
		t.Fatal("bad master addr")
	}
	conf := fmt.Sprintf("port %d\nbind 127.0.0.1\ndir %s\nsentinel monitor mymaster 127.0.0.1 %s 1\nsentinel down-after-milliseconds mymaster 3000\nsentinel failover-timeout mymaster 10000\n", sport, sdir, mport)
	confPath := filepath.Join(sdir, "sentinel.conf")
	if err := os.WriteFile(confPath, []byte(conf), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(redisBin(t, "redis-server"), confPath, "--sentinel")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	waitPing(t, saddr, 8*time.Second)

	// Wait until the sentinel knows the master.
	raw := newRaw(saddr)
	defer raw.Close()
	deadline := time.Now().Add(8 * time.Second)
	for {
		res, err := raw.Do(ctx, "SENTINEL", "get-master-addr-by-name", "mymaster").StringSlice()
		if err == nil && len(res) == 2 && res[1] == mport {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("sentinel did not discover the master: %v %v", res, err)
		}
		time.Sleep(100 * time.Millisecond)
	}

	// Sentinel mode.
	c, err := Connect(ctx, Profile{Mode: ModeSentinel, Addrs: []string{saddr}, MasterName: "mymaster"})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if c.Mode() != ModeSentinel {
		t.Fatalf("mode = %s", c.Mode())
	}
	if c.Info().Role != "master" {
		t.Errorf("role = %q, want master", c.Info().Role)
	}
	if !c.IsReadOnly() {
		t.Errorf("sentinel connection should start read-only")
	}
	scopes, err := c.Scopes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(scopes) == 0 || scopes[0].Count != 3 {
		t.Fatalf("scopes = %+v", scopes)
	}
	keys, _, err := c.ListKeys(ctx, scopes[0], "user:", "", "", 10)
	if err != nil || len(keys) != 2 {
		t.Fatalf("ListKeys via sentinel = %v, %v", keys, err)
	}
	kv, err := c.GetValue(ctx, scopes[0], "queue:jobs")
	if err != nil || kv.Type != "list" || len(kv.Pairs) != 2 {
		t.Fatalf("GetValue via sentinel = %+v, %v", kv, err)
	}
	if err := c.SetString(ctx, scopes[0], "user:3", "carol"); !errors.Is(err, ErrReadOnly) {
		t.Errorf("sentinel write in read-only = %v", err)
	}
	c.SetReadOnly(false)
	if err := c.SetString(ctx, scopes[0], "user:3", "carol"); err != nil {
		t.Fatal(err)
	}
	if got, _ := seed.Get(ctx, "user:3").Result(); got != "carol" {
		t.Errorf("write through sentinel did not reach the master: %q", got)
	}

	// Auto with a master name is Sentinel.
	c2, err := Connect(ctx, Profile{Mode: ModeAuto, Addrs: []string{saddr}, MasterName: "mymaster"})
	if err != nil {
		t.Fatal(err)
	}
	defer c2.Close()
	if c2.Mode() != ModeSentinel {
		t.Errorf("auto+sentinel resolved to %s", c2.Mode())
	}
}

func startCluster(t *testing.T, n int) []string {
	t.Helper()
	var addrs []string
	for i := 0; i < n; i++ {
		addrs = append(addrs, startRedis(t, fmt.Sprintf("cluster%d", i),
			"--cluster-enabled", "yes",
			"--cluster-config-file", "nodes.conf",
			"--cluster-node-timeout", "2000",
		))
	}
	args := []string{"--cluster", "create"}
	args = append(args, addrs...)
	args = append(args, "--cluster-replicas", "0", "--cluster-yes")
	cctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, redisBin(t, "redis-cli"), args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("cluster create: %v\n%s", err, out)
	}
	raw := newRaw(addrs[0])
	defer raw.Close()
	deadline := time.Now().Add(15 * time.Second)
	for {
		info, err := raw.Do(context.Background(), "CLUSTER", "INFO").Text()
		if err == nil && strings.Contains(info, "cluster_state:ok") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("cluster not ok: %v %q", err, info)
		}
		time.Sleep(100 * time.Millisecond)
	}
	return addrs
}

// waitClusterUp waits until the freshly created cluster accepts writes
// (CLUSTERDOWN until the nodes finish gossiping).
func waitClusterUp(t *testing.T, ctx context.Context, c *Conn) {
	t.Helper()
	scopes, err := c.Scopes(ctx)
	if err != nil || len(scopes) == 0 {
		t.Fatalf("scopes: %v %v", scopes, err)
	}
	probe := Scope{ID: scopes[0].ID, Label: scopes[0].Label, Kind: scopes[0].Kind, Addr: scopes[0].Addr}
	deadline := time.Now().Add(15 * time.Second)
	for {
		err := c.Create(ctx, probe, CreateSpec{Key: "__godis:probe", Type: "string", Value: "1"})
		if err == nil {
			_, _ = c.Delete(ctx, probe, "__godis:probe")
			return
		}
		if !strings.Contains(strings.ToUpper(err.Error()), "CLUSTERDOWN") {
			t.Fatalf("cluster probe: %v", err)
		}
		if time.Now().After(deadline) {
			t.Fatalf("cluster stayed down: %v", err)
		}
		time.Sleep(150 * time.Millisecond)
	}
}

func TestClusterIntegration(t *testing.T) {
	ctx := context.Background()
	addrs := startCluster(t, 3)

	// Auto detects a cluster.
	c, err := Connect(ctx, Profile{Mode: ModeAuto, Addrs: addrs[:1]})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if c.Mode() != ModeCluster {
		t.Fatalf("auto mode = %s, want cluster", c.Mode())
	}
	c.SetReadOnly(false)
	waitClusterUp(t, ctx, c)

	// Writes go through the cluster client, which routes each key.
	scopes, err := c.Scopes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(scopes) != 3 {
		t.Fatalf("scopes = %+v", scopes)
	}
	for _, s := range scopes {
		if s.Kind != ScopeShard || s.Addr == "" {
			t.Errorf("bad shard scope %+v", s)
		}
	}
	// Create keys of every type; they land on different shards by slot.
	var created []string
	for i := 0; i < 12; i++ {
		k := fmt.Sprintf("user:%d", i)
		if err := c.Create(ctx, scopes[0], CreateSpec{Key: k, Type: "string", Value: fmt.Sprintf("v%d", i)}); err != nil {
			t.Fatalf("create %s: %v", k, err)
		}
		created = append(created, k)
	}
	orders := []string{"order:1", "order:2", "order:3"}
	for i, k := range orders {
		if err := c.Create(ctx, scopes[0], CreateSpec{Key: k, Type: "list", Value: fmt.Sprintf("item%d", i)}); err != nil {
			t.Fatalf("create %s: %v", k, err)
		}
		created = append(created, k)
	}
	if err := c.Create(ctx, scopes[0], CreateSpec{Key: "hash:1", Type: "hash", Field: "f", Value: "v"}); err != nil {
		t.Fatal(err)
	}
	created = append(created, "hash:1")
	if err := c.Create(ctx, scopes[0], CreateSpec{Key: "set:1", Type: "set", Value: "m"}); err != nil {
		t.Fatal(err)
	}
	created = append(created, "set:1")
	if err := c.Create(ctx, scopes[0], CreateSpec{Key: "zset:1", Type: "zset", Value: "m", Score: 2}); err != nil {
		t.Fatal(err)
	}
	created = append(created, "zset:1")

	// Each key is listed by exactly one shard's scan.
	found := map[string]Scope{}
	for _, s := range scopes {
		keys, _, err := c.ListKeys(ctx, s, "", "", "", 1000)
		if err != nil {
			t.Fatalf("list %s: %v", s.ID, err)
		}
		for _, k := range keys {
			if _, dup := found[k.Key]; dup {
				t.Errorf("key %s listed by two shards", k.Key)
			}
			found[k.Key] = s
		}
	}
	for _, k := range created {
		if _, ok := found[k]; !ok {
			t.Errorf("key %s not listed by any shard", k)
		}
	}
	// Reading the value through the shard that listed it works.
	kv, err := c.GetValue(ctx, found["hash:1"], "hash:1")
	if err != nil || kv.Type != "hash" || len(kv.Pairs) != 1 {
		t.Errorf("hash value = %+v, %v", kv, err)
	}
	// Writes through a scope still route (cluster client).
	if err := c.HSet(ctx, found["hash:1"], "hash:1", "g", "w"); err != nil {
		t.Fatal(err)
	}
	if kv, _ := c.GetValue(ctx, found["hash:1"], "hash:1"); kv.Size != 2 || kv.Pairs[1].Field != "g" {
		t.Errorf("hash after HSet = %+v", kv)
	}
	if ok, err := c.Delete(ctx, found["zset:1"], "zset:1"); err != nil || !ok {
		t.Errorf("delete on cluster = %v %v", ok, err)
	}

	// RENAME, COPY and multi-key delete route on a cluster too (same hash
	// tag keeps the two keys in one slot).
	if err := c.Create(ctx, scopes[0], CreateSpec{Key: "{rk}:a", Type: "string", Value: "v"}); err != nil {
		t.Fatal(err)
	}
	if err := c.RenameKey(ctx, scopes[0], "{rk}:a", "{rk}:b"); err != nil {
		t.Fatalf("cluster rename: %v", err)
	}
	if out, err := c.Exec(ctx, scopes[0], []string{"GET", "{rk}:b"}); err != nil || out != "v" {
		t.Errorf("cluster GET after rename = %q, %v", out, err)
	}
	if err := c.CopyKey(ctx, scopes[0], "{rk}:b", "{rk}:c"); err != nil {
		t.Fatalf("cluster copy: %v", err)
	}
	if out, err := c.Exec(ctx, scopes[0], []string{"GET", "{rk}:c"}); err != nil || out != "v" {
		t.Errorf("cluster GET after copy = %q, %v", out, err)
	}
	if n, err := c.DeleteMany(ctx, scopes[0], []string{"{rk}:b", "{rk}:c"}); err != nil || n != 2 {
		t.Errorf("cluster DeleteMany = %d, %v", n, err)
	}

	// A batch of keys spread over several shards is deleted in pipelined
	// batches, not one round trip per key; every shard ends up empty.
	var batch []string
	for _, k := range created {
		if k != "zset:1" { // deleted above
			batch = append(batch, k)
		}
	}
	if n, err := c.DeleteMany(ctx, scopes[0], batch); err != nil || n != int64(len(batch)) {
		t.Errorf("cluster DeleteMany(%d keys) = %d, %v", len(batch), n, err)
	}
	for _, s := range scopes {
		left, _, err := c.ListKeys(ctx, s, "", "", "", 1000)
		if err != nil {
			t.Fatalf("list %s after batch delete: %v", s.ID, err)
		}
		if len(left) != 0 {
			t.Errorf("shard %s still holds %d keys after batch delete: %v", s.ID, len(left), left)
		}
	}
	// Deleting the same batch again removes nothing and is not an error.
	if n, err := c.DeleteMany(ctx, scopes[0], batch); err != nil || n != 0 {
		t.Errorf("cluster DeleteMany on gone keys = %d, %v", n, err)
	}

	// Read-only guard holds on a cluster too.
	c.SetReadOnly(true)
	if err := c.Create(ctx, scopes[0], CreateSpec{Key: "nope", Type: "string", Value: "x"}); !errors.Is(err, ErrReadOnly) {
		t.Errorf("cluster read-only guard = %v", err)
	}
}

// TestClusterLayeredLoad runs the tree loader against a real cluster.
func TestClusterLayeredLoad(t *testing.T) {
	ctx := context.Background()
	addrs := startCluster(t, 3)
	c, err := Connect(ctx, Profile{Mode: ModeCluster, Addrs: addrs})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetReadOnly(false)
	waitClusterUp(t, ctx, c)
	scopes0, err := c.Scopes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	const total = 12
	for i := 0; i < 6; i++ {
		if err := c.Create(ctx, scopes0[0], CreateSpec{Key: fmt.Sprintf("user:%d:profile", i), Type: "string", Value: "x"}); err != nil {
			t.Fatal(err)
		}
		if err := c.Create(ctx, scopes0[0], CreateSpec{Key: fmt.Sprintf("order:%d", i), Type: "string", Value: "x"}); err != nil {
			t.Fatal(err)
		}
	}

	byID := map[string]Scope{}
	src := tree.Source{
		Scopes: func(ctx context.Context) ([]tree.Scope, error) {
			ss, err := c.Scopes(ctx)
			if err != nil {
				return nil, err
			}
			out := make([]tree.Scope, 0, len(ss))
			for _, s := range ss {
				byID[s.ID] = s
				out = append(out, tree.Scope{ID: s.ID, Label: s.Label, Kind: tree.ScopeShard, Addr: s.Addr, Count: s.Count})
			}
			return out, nil
		},
		Scan: func(ctx context.Context, scopeID, pattern string, cursor uint64, count int64) ([]string, uint64, error) {
			s, ok := byID[scopeID]
			if !ok {
				return nil, 0, fmt.Errorf("unknown scope %q", scopeID)
			}
			return c.Scan(ctx, s, pattern, cursor, count)
		},
	}

	var mu sync.Mutex
	nodes := map[string]tree.NodeInfo{}
	var prog tree.Progress
	l := tree.NewLoader(tree.Config{Concurrency: 3, AutoDepth: 3, EmitInterval: 20 * time.Millisecond}, src, func(ev tree.Event) {
		mu.Lock()
		defer mu.Unlock()
		prog = ev.Progress
		switch ev.Type {
		case tree.EvScopes:
			for _, n := range ev.Scopes {
				nodes[n.ID] = n
			}
		case tree.EvNode:
			nodes[ev.Node.ID] = ev.Node
		case tree.EvChildren:
			nodes[ev.Node.ID] = ev.Node
			for _, n := range ev.Children {
				if _, ok := nodes[n.ID]; !ok {
					nodes[n.ID] = n
				}
			}
		}
	})
	if err := l.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer l.Close()

	deadline := time.Now().Add(20 * time.Second)
	for {
		mu.Lock()
		p := prog
		mu.Unlock()
		if p.Done && p.Scanned > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("loader did not finish: %+v", p)
		}
		time.Sleep(50 * time.Millisecond)
	}

	mu.Lock()
	defer mu.Unlock()
	leaves, namespaces, roots := 0, 0, 0
	for _, n := range nodes {
		switch {
		case n.Depth == 1:
			roots++
		case n.Kind == tree.KindKey:
			leaves++
		case n.Kind == tree.KindNamespace:
			namespaces++
		}
	}
	if roots != 3 {
		t.Errorf("roots = %d, want 3 shards", roots)
	}
	if leaves != total {
		t.Errorf("leaves = %d, want %d", leaves, total)
	}
	if namespaces < 2 {
		t.Errorf("namespaces = %d, want user and order", namespaces)
	}
	// The user namespace holds the six user:* keys of its shard.
	for _, n := range nodes {
		if n.Kind == tree.KindNamespace && n.Name == "user" && n.Depth == 2 {
			if n.State != tree.StateLoaded || n.Count < 1 {
				t.Errorf("user namespace %s = %+v", n.ID, n)
			}
		}
	}
}
