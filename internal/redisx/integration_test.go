package redisx

import (
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	redis "github.com/redis/go-redis/v9"
)

func TestSplitAddrsAndNormalize(t *testing.T) {
	p := Profile{Addrs: []string{"127.0.0.1:6379, 127.0.0.1:6379\n127.0.0.1:6380", "", " "}}
	p.Normalize()
	if want := []string{"127.0.0.1:6379", "127.0.0.1:6380"}; !reflect.DeepEqual(p.Addrs, want) {
		t.Errorf("addrs = %v, want %v", p.Addrs, want)
	}
	if p.Name != "127.0.0.1:6379" || p.Concurrency != DefaultConcurrency || p.AutoDepth != DefaultAutoDepth || p.Separator != ":" || p.Mode != ModeAuto {
		t.Errorf("defaults not filled: %+v", p)
	}
	if p.ID == "" {
		t.Errorf("id not set")
	}
	p.Concurrency = 999
	p.AutoDepth = 99
	p.Normalize()
	if p.Concurrency != MaxConcurrency || p.AutoDepth != MaxAutoDepth {
		t.Errorf("limits not clamped: %+v", p)
	}
	if err := (Profile{Addrs: []string{"nohost"}}).Validate(); err == nil {
		t.Errorf("address without port should be invalid")
	}
	if err := (Profile{Addrs: []string{"a:1"}, Mode: ModeSentinel}).Validate(); err == nil {
		t.Errorf("sentinel without master name should be invalid")
	}
}

func TestSaveLoadProfiles(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	ps := []Profile{
		{Name: "local", Mode: ModeStandalone, Addrs: []string{"127.0.0.1:6379"}, Password: "secret"},
		{Name: "cache", Mode: ModeCluster, Addrs: []string{"10.0.0.1:7001", "10.0.0.2:7002"}, Concurrency: 8, AutoDepth: 4, Separator: "|"},
	}
	for i := range ps {
		ps[i].Normalize()
	}
	if err := SaveProfiles(ps); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(ProfilesPath())
	if err != nil {
		t.Fatal(err)
	}
	// Windows reports the file mode as 0666 regardless of the ACL applied
	// by the owner-only write, so the permission bits only mean something
	// on Unix-like systems.
	if perm := st.Mode().Perm(); runtime.GOOS != "windows" && perm&0o077 != 0 {
		t.Errorf("profiles file permissions = %o, want owner only", perm)
	}
	got := LoadProfiles()
	if len(got) != 2 || got[1].Name != "cache" || got[1].Concurrency != MaxConcurrency || got[1].Separator != "|" || got[0].Password != "secret" {
		t.Fatalf("loaded = %+v", got)
	}
	if got[0].ID != ps[0].ID {
		t.Errorf("ids changed across save/load")
	}
}

// TestCorruptProfilesFileIsBackedUp: a connections file that is not valid
// JSON is moved aside (not overwritten by the next save) and reported.
func TestCorruptProfilesFileIsBackedUp(t *testing.T) {
	tempConfig(t)
	if err := os.MkdirAll(ConfigDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	bad := []byte(`[{"name": "keep me", `)
	if err := os.WriteFile(ProfilesPath(), bad, 0o600); err != nil {
		t.Fatal(err)
	}

	ps, warn := LoadProfilesReport()
	if len(ps) != 0 {
		t.Errorf("profiles from a corrupt file = %+v", ps)
	}
	if warn == "" || !strings.Contains(warn, ".corrupt-") {
		t.Fatalf("warning = %q, want the backup path named", warn)
	}
	if _, err := os.Stat(ProfilesPath()); !os.IsNotExist(err) {
		t.Errorf("corrupt file still in place: %v", err)
	}
	matches, err := filepath.Glob(ProfilesPath() + ".corrupt-*")
	if err != nil || len(matches) != 1 {
		t.Fatalf("backups = %v, %v", matches, err)
	}
	if got, err := os.ReadFile(matches[0]); err != nil || string(got) != string(bad) {
		t.Errorf("backup holds %q, %v; want the original bytes", got, err)
	}
	if ps := LoadProfiles(); len(ps) != 0 {
		t.Errorf("LoadProfiles after backup = %+v", ps)
	}

	// A valid file loads without a warning.
	p := Profile{Name: "local", Mode: ModeStandalone, Addrs: []string{"127.0.0.1:6379"}}
	p.Normalize()
	if err := SaveProfiles([]Profile{p}); err != nil {
		t.Fatal(err)
	}
	ps, warn = LoadProfilesReport()
	if warn != "" || len(ps) != 1 || ps[0].Name != "local" {
		t.Errorf("valid file: %+v, warning %q", ps, warn)
	}
}

func TestNewIDDistinct(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 200; i++ {
		id := NewID()
		if id == "" || seen[id] {
			t.Fatalf("duplicate or empty id %q at %d", id, i)
		}
		seen[id] = true
	}
}

func TestTTLSeconds(t *testing.T) {
	cases := map[time.Duration]int64{
		-1:                      -1,
		-2:                      -2,
		5 * time.Minute:         300,
		1500 * time.Millisecond: 1,
		2 * -time.Second:        -2,
	}
	for d, want := range cases {
		if got := ttlSeconds(d); got != want {
			t.Errorf("ttlSeconds(%v) = %d, want %d", d, got, want)
		}
	}
}

// ---- integration helpers ----

func redisBin(t *testing.T, name string) string {
	t.Helper()
	if p := os.Getenv("REDIS_" + map[string]string{"redis-server": "SERVER", "redis-cli": "CLI"}[name]); p != "" {
		return p
	}
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	// Look next to a REDIS_SERVER path.
	if s := os.Getenv("REDIS_SERVER"); s != "" {
		p := filepath.Join(filepath.Dir(s), name)
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	t.Skipf("%s not found; set REDIS_SERVER (and REDIS_CLI) to the Redis binaries", name)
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

func freePortIn(t *testing.T, lo, hi int) int {
	t.Helper()
	start := lo + int(time.Now().UnixNano()%int64(hi-lo))
	for i := 0; i < hi-lo; i++ {
		p := start + i
		if p >= hi {
			p = lo + (p - hi)
		}
		l, err := net.Listen("tcp", "127.0.0.1:"+itoa(p))
		if err == nil {
			l.Close()
			return p
		}
	}
	t.Fatal("no free port")
	return 0
}

// clusterPorts records the data and bus ports handed out to cluster nodes
// in this test binary, so a later node cannot reuse another node's bus port
// as its data port.
var (
	clusterPortMu sync.Mutex
	clusterPorts  = map[int]bool{}
)

// freeClusterPort picks a port whose cluster bus port (10000 above the data
// port) is free as well and not already taken by another cluster node.
func freeClusterPort(t *testing.T) int {
	t.Helper()
	clusterPortMu.Lock()
	defer clusterPortMu.Unlock()
	for tries := 0; tries < 200; tries++ {
		p := freePortIn(t, 20000, 45000)
		if clusterPorts[p] || clusterPorts[p+10000] {
			continue
		}
		l1, err := net.Listen("tcp", "127.0.0.1:"+itoa(p))
		if err != nil {
			continue
		}
		l2, err := net.Listen("tcp", "127.0.0.1:"+itoa(p+10000))
		if err != nil {
			l1.Close()
			continue
		}
		l1.Close()
		l2.Close()
		clusterPorts[p] = true
		clusterPorts[p+10000] = true
		return p
	}
	t.Fatal("no free cluster port")
	return 0
}

func startRedis(t *testing.T, name string, args ...string) string {
	t.Helper()
	port := freePort(t)
	if strings.Contains(strings.Join(args, " "), "cluster-enabled") {
		// A cluster node's bus port is 10000 above its port.
		port = freeClusterPort(t)
	}
	dir := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	all := append([]string{
		"--port", itoa(port),
		"--bind", "127.0.0.1",
		"--dir", dir,
		"--save", "",
		"--appendonly", "no",
		"--protected-mode", "no",
		"--daemonize", "no",
		"--loglevel", "warning",
	}, args...)
	cmd := exec.Command(redisBin(t, "redis-server"), all...)
	var out []byte
	pr, pw, _ := os.Pipe()
	cmd.Stdout, cmd.Stderr = pw, pw
	if err := cmd.Start(); err != nil {
		t.Fatalf("start redis-server: %v", err)
	}
	pw.Close()
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		buf := make([]byte, 4096)
		for {
			n, err := pr.Read(buf)
			if n > 0 {
				out = append(out, buf[:n]...)
			}
			if err != nil {
				return
			}
		}
	}()
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		// The child held the only write end of the pipe, so the reader
		// finishes once it has exited; wait for it before reading out.
		<-readDone
		_ = pr.Close()
		if t.Failed() {
			t.Logf("redis-server %s output:\n%s", name, out)
		}
	})
	addr := "127.0.0.1:" + itoa(port)
	pass := ""
	for i, a := range args {
		if a == "--requirepass" && i+1 < len(args) {
			pass = args[i+1]
		}
	}
	waitPingPass(t, addr, pass, 8*time.Second)
	return addr
}

func itoa(n int) string { return strconv.Itoa(n) }

func newRaw(addr string) *redis.Client {
	return redis.NewClient(&redis.Options{Addr: addr, DialTimeout: 2 * time.Second})
}

func newRawDB(addr string, db int) *redis.Client {
	return redis.NewClient(&redis.Options{Addr: addr, DB: db, DialTimeout: 2 * time.Second})
}

func z(member string, score float64) redis.Z { return redis.Z{Score: score, Member: member} }

func waitPing(t *testing.T, addr string, timeout time.Duration) {
	t.Helper()
	waitPingPass(t, addr, "", timeout)
}

// waitPingPass waits for a server to answer PING, with a password when it
// needs one.
func waitPingPass(t *testing.T, addr, password string, timeout time.Duration) {
	t.Helper()
	ctx := context.Background()
	c := redis.NewClient(&redis.Options{Addr: addr, Password: password, DialTimeout: 2 * time.Second})
	defer c.Close()
	deadline := time.Now().Add(timeout)
	for {
		pctx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
		err := c.Ping(pctx).Err()
		cancel()
		if err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("redis at %s did not answer PING: %v", addr, err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestStandaloneIntegration(t *testing.T) {
	addr := startRedis(t, "standalone")
	ctx := context.Background()

	// Seed data with a plain client.
	seed := newRaw(addr)
	defer seed.Close()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(seed.Set(ctx, "user:1", "alice", 0).Err())
	must(seed.Set(ctx, "user:2", "bob", 0).Err())
	must(seed.HSet(ctx, "user:profile:1", "name", "Alice", "age", "30").Err())
	must(seed.RPush(ctx, "order:1", "a", "b", "c").Err())
	must(seed.RPush(ctx, "order:2", "x").Err())
	must(seed.SAdd(ctx, "tags", "red", "blue").Err())
	must(seed.ZAdd(ctx, "board", z("alice", 3.5), z("bob", 1)).Err())
	must(seed.Set(ctx, "plain", "v", 0).Err())
	must(seed.Expire(ctx, "plain", time.Hour).Err())
	// A separate client bound to db1 holds its own keys.
	seed1 := newRawDB(addr, 1)
	defer seed1.Close()
	must(seed1.Set(ctx, "user:1", "in-db1", 0).Err())

	// Auto mode detects standalone.
	c, err := Connect(ctx, Profile{Mode: ModeAuto, Addrs: []string{addr}})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if c.Mode() != ModeStandalone {
		t.Fatalf("mode = %s, want standalone", c.Mode())
	}
	if c.Info().Version == "" {
		t.Errorf("version missing")
	}
	if !c.IsReadOnly() {
		t.Errorf("a new connection must start read-only")
	}

	// Scopes: every database the server has, empty ones included, with
	// counts; db0 and db1 hold the seeded keys.
	scopes, err := c.Scopes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(scopes) < 2 || scopes[0].ID != "db0" || scopes[0].Count != 8 || scopes[1].ID != "db1" || scopes[1].Count != 1 {
		t.Fatalf("scopes = %+v", scopes)
	}
	for i, s := range scopes[2:] {
		if s.ID != "db"+itoa(i+2) || s.Count != 0 {
			t.Errorf("empty database scope = %+v", s)
		}
	}
	db0, db1 := scopes[0], scopes[1]

	// Read-only guard: every write path refuses.
	if err := c.SetString(ctx, db0, "x", "1"); !errors.Is(err, ErrReadOnly) {
		t.Errorf("SetString in read-only = %v", err)
	}
	if _, err := c.Delete(ctx, db0, "plain"); !errors.Is(err, ErrReadOnly) {
		t.Errorf("Delete in read-only = %v", err)
	}
	if err := c.HSet(ctx, db0, "user:profile:1", "f", "v"); !errors.Is(err, ErrReadOnly) {
		t.Errorf("HSet in read-only = %v", err)
	}
	if err := c.Create(ctx, db0, CreateSpec{Key: "new", Type: "string", Value: "v"}); !errors.Is(err, ErrReadOnly) {
		t.Errorf("Create in read-only = %v", err)
	}
	if err := c.Expire(ctx, db0, "plain", 10); !errors.Is(err, ErrReadOnly) {
		t.Errorf("Expire in read-only = %v", err)
	}
	if err := c.LPush(ctx, db0, "order:1", "z"); !errors.Is(err, ErrReadOnly) {
		t.Errorf("LPush in read-only = %v", err)
	}

	// Key list for prefixes, with types and TTLs.
	keys, more, err := c.ListKeys(ctx, db0, "", "", "", 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 8 || more {
		t.Fatalf("db0 keys = %d more=%v", len(keys), more)
	}
	byKey := map[string]KeySummary{}
	for _, k := range keys {
		byKey[k.Key] = k
	}
	if k := byKey["plain"]; k.Type != "string" || k.TTL <= 0 {
		t.Errorf("plain summary = %+v", k)
	}
	if k := byKey["user:1"]; k.Type != "string" || k.TTL != -1 {
		t.Errorf("user:1 summary = %+v", k)
	}
	// Prefix listing only returns keys under the prefix.
	if keys, _, err := c.ListKeys(ctx, db0, "user:", "", "", 100); err != nil || len(keys) != 3 {
		t.Errorf("user: keys = %v, err %v", keys, err)
	}
	// db1 is a different database.
	if keys, _, err := c.ListKeys(ctx, db1, "", "", "", 100); err != nil || len(keys) != 1 || keys[0].Key != "user:1" {
		t.Errorf("db1 keys = %v err %v", keys, err)
	}
	if kv, err := c.GetValue(ctx, db1, "user:1"); err != nil || kv.Str != "in-db1" {
		t.Errorf("db1 user:1 = %+v err %v", kv, err)
	}

	// Values of every type.
	kv, err := c.GetValue(ctx, db0, "user:profile:1")
	if err != nil {
		t.Fatal(err)
	}
	if kv.Type != "hash" || kv.Size != 2 || len(kv.Pairs) != 2 || kv.Pairs[0].Field != "age" || kv.Pairs[0].Value != "30" {
		t.Errorf("hash value = %+v", kv)
	}
	kv, _ = c.GetValue(ctx, db0, "order:1")
	if kv.Type != "list" || len(kv.Pairs) != 3 || kv.Pairs[0].Value != "a" || kv.Pairs[2].Field != "2" {
		t.Errorf("list value = %+v", kv)
	}
	kv, _ = c.GetValue(ctx, db0, "tags")
	if kv.Type != "set" || len(kv.Pairs) != 2 || kv.Pairs[0].Field != "blue" {
		t.Errorf("set value = %+v", kv)
	}
	kv, _ = c.GetValue(ctx, db0, "board")
	if kv.Type != "zset" || len(kv.Pairs) != 2 || kv.Pairs[0].Field != "bob" || kv.Pairs[0].Score != 1 || kv.Pairs[1].Score != 3.5 {
		t.Errorf("zset value = %+v", kv)
	}
	kv, _ = c.GetValue(ctx, db0, "plain")
	if kv.Type != "string" || kv.Str != "v" || kv.TTL <= 0 {
		t.Errorf("string value = %+v", kv)
	}
	if _, err := c.GetValue(ctx, db0, "missing"); !errors.Is(err, ErrKeyNotFound) {
		t.Errorf("missing key err = %v", err)
	}

	// Open writes and exercise every write path.
	c.SetReadOnly(false)
	if err := c.SetString(ctx, db0, "user:1", "alice2"); err != nil {
		t.Fatal(err)
	}
	if err := c.SetString(ctx, db1, "user:1", "db1-new"); err != nil {
		t.Fatal(err)
	}
	if kv, _ := c.GetValue(ctx, db1, "user:1"); kv.Str != "db1-new" {
		t.Errorf("db1 write went to the wrong db: %+v", kv)
	}
	if err := c.HSet(ctx, db0, "user:profile:1", "city", "Paris"); err != nil {
		t.Fatal(err)
	}
	if ok, err := c.HDel(ctx, db0, "user:profile:1", "age"); err != nil || !ok {
		t.Fatalf("HDel = %v %v", ok, err)
	}
	if err := c.SAdd(ctx, db0, "tags", "green"); err != nil {
		t.Fatal(err)
	}
	if ok, err := c.SRem(ctx, db0, "tags", "red"); err != nil || !ok {
		t.Errorf("SRem = %v, %v", ok, err)
	}
	if err := c.ZAdd(ctx, db0, "board", "carol", 7); err != nil {
		t.Fatal(err)
	}
	if ok, err := c.ZRem(ctx, db0, "board", "alice"); err != nil || !ok {
		t.Errorf("ZRem = %v, %v", ok, err)
	}
	if err := c.RPush(ctx, db0, "order:1", "d"); err != nil {
		t.Fatal(err)
	}
	if err := c.LPush(ctx, db0, "order:1", "z"); err != nil {
		t.Fatal(err)
	}
	if err := c.LSet(ctx, db0, "order:1", 0, "Z"); err != nil {
		t.Fatal(err)
	}
	if kv, _ := c.GetValue(ctx, db0, "order:1"); len(kv.Pairs) != 5 || kv.Pairs[0].Value != "Z" || kv.Pairs[4].Value != "d" {
		t.Errorf("list after push/LSet = %+v", kv.Pairs)
	}
	if err := c.Expire(ctx, db0, "user:1", 100); err != nil {
		t.Fatal(err)
	}
	if kv, _ := c.GetValue(ctx, db0, "user:1"); kv.TTL <= 0 || kv.TTL > 100 {
		t.Errorf("ttl after Expire = %d", kv.TTL)
	}
	if err := c.Persist(ctx, db0, "user:1"); err != nil {
		t.Fatal(err)
	}
	if kv, _ := c.GetValue(ctx, db0, "user:1"); kv.TTL != -1 {
		t.Errorf("ttl after Persist = %d", kv.TTL)
	}
	if err := c.Expire(ctx, db0, "user:1", 0); err == nil {
		t.Errorf("Expire(0) should fail")
	}
	if err := c.Create(ctx, db0, CreateSpec{Key: "fresh:1", Type: "hash", Field: "f", Value: "v", TTL: 60}); err != nil {
		t.Fatal(err)
	}
	if kv, _ := c.GetValue(ctx, db0, "fresh:1"); kv.Type != "hash" || kv.Size != 1 || kv.TTL <= 0 {
		t.Errorf("created hash = %+v", kv)
	}
	if err := c.Create(ctx, db0, CreateSpec{Key: "fresh:1", Type: "string", Value: "v"}); !errors.Is(err, ErrKeyExists) {
		t.Errorf("Create existing = %v", err)
	}
	if ok, err := c.Delete(ctx, db0, "fresh:1"); err != nil || !ok {
		t.Errorf("Delete = %v %v", ok, err)
	}
	if _, err := c.GetValue(ctx, db0, "fresh:1"); !errors.Is(err, ErrKeyNotFound) {
		t.Errorf("deleted key still there: %v", err)
	}

	// Switching back refuses writes again.
	c.SetReadOnly(true)
	if _, err := c.Delete(ctx, db0, "tags"); !errors.Is(err, ErrReadOnly) {
		t.Errorf("read-only again = %v", err)
	}
}

// TestListKeysLimit checks the limit and the sorted order.
func TestStandaloneListLimit(t *testing.T) {
	addr := startRedis(t, "limit")
	ctx := context.Background()
	seed := newRaw(addr)
	defer seed.Close()
	for _, k := range []string{"b", "a", "c", "d", "e"} {
		if err := seed.Set(ctx, k, "1", 0).Err(); err != nil {
			t.Fatal(err)
		}
	}
	c, err := Connect(ctx, Profile{Mode: ModeStandalone, Addrs: []string{addr}})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	scopes, _ := c.Scopes(ctx)
	keys, more, err := c.ListKeys(ctx, scopes[0], "", "", "", 3)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, k := range keys {
		names = append(names, k.Key)
	}
	sort.Strings(names)
	if len(keys) != 3 || !more || names[0] != "a" {
		t.Errorf("keys=%v more=%v", names, more)
	}
}
