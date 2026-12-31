package app

import (
	"context"
	"fmt"
	"image"
	"image/png"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	redis "github.com/redis/go-redis/v9"

	"godis/internal/redisx"
	"godis/internal/tree"
)

// redisBin finds redis-server (REDIS_SERVER) or skips the test.
func redisBin(t *testing.T) string {
	t.Helper()
	if p := os.Getenv("REDIS_SERVER"); p != "" {
		return p
	}
	if p, err := exec.LookPath("redis-server"); err == nil {
		return p
	}
	t.Skip("redis-server not found; set REDIS_SERVER")
	return ""
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// startTestRedis starts a standalone redis-server with no persistence.
func startTestRedis(t *testing.T) string {
	t.Helper()
	port := freePort(t)
	dir := t.TempDir()
	cmd := exec.Command(redisBin(t),
		"--port", fmt.Sprint(port), "--bind", "127.0.0.1", "--dir", dir,
		"--save", "", "--appendonly", "no", "--protected-mode", "no", "--loglevel", "warning",
	)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	deadline := time.Now().Add(8 * time.Second)
	for {
		c, err := redisx.Connect(context.Background(), redisx.Profile{Mode: redisx.ModeStandalone, Addrs: []string{addr}})
		if err == nil {
			c.Close()
			return addr
		}
		if time.Now().After(deadline) {
			t.Fatalf("redis at %s did not come up: %v", addr, err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// pump runs frames until cond holds (the tester runs posted work on each
// frame), failing the test on timeout.
func pump(t *testing.T, tt *ui.Tester, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		tt.Frame()
		if cond() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// pumpIdle waits until the loader lists the first layer and has nothing
// running or queued: the state right after a connect, or once whatever
// the test opened is scanned.
func pumpIdle(t *testing.T, tt *ui.Tester, a *App) {
	t.Helper()
	pump(t, tt, "loader idle", func() bool {
		return a.connected.Peek() && a.loader != nil && a.progress.Peek().Done && len(a.roots.Peek()) > 0
	})
}

// expand opens a node the way a click on its arrow does, and waits for the
// loader to finish scanning the layer under it.
func expand(t *testing.T, tt *ui.Tester, a *App, id string) *TreeNode {
	t.Helper()
	n := a.nodes[id]
	if n == nil {
		t.Fatalf("expand: no node %q", id)
	}
	a.open.Add(id)
	pump(t, tt, "children of "+n.name, func() bool {
		cur := a.nodes[id]
		return cur != nil && cur.state.Peek() == tree.StateLoaded && len(cur.Kids) > 0 && a.progress.Peek().Done
	})
	return a.nodes[id]
}

// clickKey opens the tree down to key and selects it, the way clicking its
// leaf row does in the redesigned prefix tree.
func clickKey(t *testing.T, tt *ui.Tester, a *App, key string) {
	t.Helper()
	scope := a.curScope.ID
	sep := a.sep
	if sep == "" {
		sep = ":"
	}
	rootID := tree.NodeID(scope, "")
	if n := a.nodes[rootID]; n != nil && n.hasChildren {
		expand(t, tt, a, rootID)
	}
	parts := strings.Split(key, sep)
	for i := 1; i <= len(parts); i++ {
		prefix := strings.Join(parts[:i], sep)
		if a.nodes[tree.NodeID(scope, prefix)] != nil {
			continue
		}
		parent := rootID
		if i > 1 {
			parent = tree.NodeID(scope, strings.Join(parts[:i-1], sep))
		}
		if n := a.nodes[parent]; n != nil && n.hasChildren {
			expand(t, tt, a, parent)
		}
	}
	id := tree.NodeID(scope, key)
	if a.nodes[id] == nil {
		t.Fatalf("clickKey: no node for %q", key)
	}
	a.selectNode(id)
	tt.Frame()
}

// keyMenuClick opens the key's ⋯ menu and chooses one of its actions.
func keyMenuClick(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click("More key actions"); err != nil {
		t.Fatalf("open key menu: %v", err)
	}
	tt.Frame()
	if err := tt.Click(label); err != nil {
		t.Fatalf("key menu action %q: %v", label, err)
	}
	tt.Frame()
}

func savePNG(t *testing.T, img *image.RGBA, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func redisCLI(t *testing.T) string {
	t.Helper()
	if p := os.Getenv("REDIS_CLI"); p != "" {
		return p
	}
	if p := filepath.Join(filepath.Dir(redisBin(t)), "redis-cli"); fileExists(p) {
		return p
	}
	if p, err := exec.LookPath("redis-cli"); err == nil {
		return p
	}
	t.Skip("redis-cli not found; set REDIS_CLI")
	return ""
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func freePortInRange(t *testing.T, lo, hi int) int {
	t.Helper()
	start := lo + int(time.Now().UnixNano()%int64(hi-lo))
	for i := 0; i < hi-lo; i++ {
		p := start + i
		if p >= hi {
			p = lo + (p - hi)
		}
		l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p))
		if err == nil {
			l.Close()
			return p
		}
	}
	t.Fatal("no free port")
	return 0
}

func waitRedisPing(t *testing.T, addr string) {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for {
		c := redis.NewClient(&redis.Options{Addr: addr, DialTimeout: 300 * time.Millisecond, MaxRetries: -1})
		ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
		err := c.Ping(ctx).Err()
		cancel()
		c.Close()
		if err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("redis at %s did not answer PING: %v", addr, err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// startClusterUI starts n masters and forms a cluster with redis-cli.
func startClusterUI(t *testing.T, n int) []string {
	t.Helper()
	var addrs []string
	for i := 0; i < n; i++ {
		port := freePortInRange(t, 20000, 45000)
		dir := t.TempDir()
		cmd := exec.Command(redisBin(t),
			"--port", fmt.Sprint(port), "--bind", "127.0.0.1", "--dir", dir,
			"--save", "", "--appendonly", "no", "--protected-mode", "no", "--loglevel", "warning",
			"--cluster-enabled", "yes", "--cluster-config-file", "nodes.conf", "--cluster-node-timeout", "2000",
		)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
		addr := fmt.Sprintf("127.0.0.1:%d", port)
		waitRedisPing(t, addr)
		addrs = append(addrs, addr)
	}
	args := append([]string{"--cluster", "create"}, addrs...)
	args = append(args, "--cluster-replicas", "0", "--cluster-yes")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(ctx, redisCLI(t), args...).CombinedOutput(); err != nil {
		t.Fatalf("cluster create: %v\n%s", err, out)
	}
	rc := redis.NewClient(&redis.Options{Addr: addrs[0]})
	defer rc.Close()
	deadline := time.Now().Add(15 * time.Second)
	for {
		info, err := rc.Do(context.Background(), "CLUSTER", "INFO").Text()
		if err == nil && strings.Contains(info, "cluster_state:ok") {
			return addrs
		}
		if time.Now().After(deadline) {
			t.Fatalf("cluster not ok: %v %q", err, info)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// startSentinelUI starts a master and a sentinel watching it as "mymaster".
func startSentinelUI(t *testing.T) (masterAddr, sentinelAddr string) {
	t.Helper()
	if strings.Contains(strings.ToLower(redisBin(t)), "fake") {
		t.Skip("fake redis-server does not support Sentinel mode")
	}
	port := freePort(t)
	dir := t.TempDir()
	cmd := exec.Command(redisBin(t),
		"--port", fmt.Sprint(port), "--bind", "127.0.0.1", "--dir", dir,
		"--save", "", "--appendonly", "no", "--protected-mode", "no", "--loglevel", "warning",
	)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	masterAddr = fmt.Sprintf("127.0.0.1:%d", port)
	waitRedisPing(t, masterAddr)

	sport := freePort(t)
	sdir := t.TempDir()
	sentinelAddr = fmt.Sprintf("127.0.0.1:%d", sport)
	conf := fmt.Sprintf("port %d\nbind 127.0.0.1\ndir %s\nsentinel monitor mymaster 127.0.0.1 %d 1\nsentinel down-after-milliseconds mymaster 3000\nsentinel failover-timeout mymaster 10000\n", sport, sdir, port)
	confPath := filepath.Join(sdir, "sentinel.conf")
	if err := os.WriteFile(confPath, []byte(conf), 0o600); err != nil {
		t.Fatal(err)
	}
	scmd := exec.Command(redisBin(t), confPath, "--sentinel")
	if err := scmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = scmd.Process.Kill(); _ = scmd.Wait() })
	waitRedisPing(t, sentinelAddr)

	raw := redis.NewClient(&redis.Options{Addr: sentinelAddr})
	defer raw.Close()
	deadline := time.Now().Add(8 * time.Second)
	for {
		res, err := raw.Do(context.Background(), "SENTINEL", "get-master-addr-by-name", "mymaster").StringSlice()
		if err == nil && len(res) == 2 && res[0] == "127.0.0.1" && res[1] == fmt.Sprint(port) {
			return masterAddr, sentinelAddr
		}
		if time.Now().After(deadline) {
			t.Fatalf("sentinel did not find the master: %v %v", res, err)
		}
		time.Sleep(100 * time.Millisecond)
	}
}
