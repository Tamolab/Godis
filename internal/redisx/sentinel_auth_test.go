package redisx

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	redis "github.com/redis/go-redis/v9"
)

// TestSentinelAuthIntegration: a sentinel that asks for its own password
// (requirepass) and a master that needs one too (sentinel auth-pass).
func TestSentinelAuthIntegration(t *testing.T) {
	ctx := context.Background()
	masterAddr := startRedis(t, "sentinel-auth-master", "--requirepass", "mpass")
	seed := redis.NewClient(&redis.Options{Addr: masterAddr, Password: "mpass"})
	defer seed.Close()
	if err := seed.Set(ctx, "user:1", "alice", 0).Err(); err != nil {
		t.Fatal(err)
	}
	if err := seed.RPush(ctx, "queue:jobs", "a", "b").Err(); err != nil {
		t.Fatal(err)
	}

	sport := freePort(t)
	sdir := t.TempDir()
	saddr := "127.0.0.1:" + itoa(sport)
	_, mport, ok := strings.Cut(masterAddr, ":")
	if !ok {
		t.Fatal("bad master addr")
	}
	conf := fmt.Sprintf("port %d\nbind 127.0.0.1\ndir %s\nrequirepass spass\nsentinel monitor mymaster 127.0.0.1 %s 1\nsentinel auth-pass mymaster mpass\nsentinel down-after-milliseconds mymaster 3000\nsentinel failover-timeout mymaster 10000\n", sport, sdir, mport)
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

	// The sentinel wants its password: wait with an authenticated client.
	raw := redis.NewClient(&redis.Options{Addr: saddr, Password: "spass"})
	defer raw.Close()
	deadline := time.Now().Add(8 * time.Second)
	for {
		res, err := raw.Do(ctx, "SENTINEL", "get-master-addr-by-name", "mymaster").StringSlice()
		if err == nil && len(res) == 2 && res[1] == mport {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("sentinel did not come up: %v %v", res, err)
		}
		time.Sleep(100 * time.Millisecond)
	}

	p := Profile{Mode: ModeSentinel, Addrs: []string{saddr}, MasterName: "mymaster", Password: "mpass", SentinelPass: "spass"}
	p.Normalize()
	c, err := Connect(ctx, p)
	if err != nil {
		t.Fatalf("sentinel with auth: %v", err)
	}
	defer c.Close()
	if c.Mode() != ModeSentinel {
		t.Fatalf("mode = %s", c.Mode())
	}
	scopes, err := c.Scopes(ctx)
	if err != nil || len(scopes) == 0 || scopes[0].Count != 2 {
		t.Fatalf("scopes = %+v %v", scopes, err)
	}
	keys, _, err := c.ListKeys(ctx, scopes[0], "user:", "", "", 10)
	if err != nil || len(keys) != 1 || keys[0].Key != "user:1" {
		t.Fatalf("ListKeys = %v %v", keys, err)
	}
	c.SetReadOnly(false)
	if err := c.SetString(ctx, scopes[0], "user:2", "bob"); err != nil {
		t.Fatalf("write through the authenticated sentinel: %v", err)
	}
	if got, _ := seed.Get(ctx, "user:2").Result(); got != "bob" {
		t.Errorf("write did not reach the master: %q", got)
	}

	// Without the sentinel's own password the sentinel refuses.
	noSentinelPass := p
	noSentinelPass.SentinelPass = ""
	if _, err := Connect(ctx, noSentinelPass); err == nil {
		t.Errorf("sentinel without its password should fail")
	}
	// Without the master's password the master refuses.
	noMasterPass := p
	noMasterPass.Password = ""
	if _, err := Connect(ctx, noMasterPass); err == nil {
		t.Errorf("master without its password should fail")
	}
	// Auto with a master name resolves to Sentinel and authenticates alike.
	auto := p
	auto.Mode = ModeAuto
	c2, err := Connect(ctx, auto)
	if err != nil {
		t.Fatalf("auto sentinel with auth: %v", err)
	}
	if c2.Mode() != ModeSentinel {
		t.Errorf("auto resolved to %s", c2.Mode())
	}
	_ = c2.Close()

	// Sentinel credentials of a profile that is not sentinel are dropped.
	plain := Profile{Mode: ModeStandalone, Addrs: []string{"127.0.0.1:6379"}, SentinelPass: "spass", SentinelUser: "s"}
	plain.Normalize()
	if plain.SentinelPass != "" || plain.SentinelUser != "" {
		t.Errorf("standalone profile kept sentinel credentials: %+v", plain)
	}
}
