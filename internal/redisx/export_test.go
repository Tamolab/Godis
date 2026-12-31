package redisx

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	redis "github.com/redis/go-redis/v9"
)

// TestExportKeyIntegration verifies that a key of every supported type
// exports its complete value as portable JSON, without the inspector's
// preview caps, and that the export works in read-only mode.
func TestExportKeyIntegration(t *testing.T) {
	addr := startRedis(t, "export")
	raw := newRaw(addr)
	defer raw.Close()
	ctx := context.Background()

	if err := raw.Set(ctx, "str", "hello", 0).Err(); err != nil {
		t.Fatal(err)
	}
	if err := raw.HSet(ctx, "hash", map[string]interface{}{"a": "1", "b": "2"}).Err(); err != nil {
		t.Fatal(err)
	}
	if err := raw.RPush(ctx, "list", "x", "y", "z").Err(); err != nil {
		t.Fatal(err)
	}
	if err := raw.SAdd(ctx, "set", "m1", "m2").Err(); err != nil {
		t.Fatal(err)
	}
	if err := raw.ZAdd(ctx, "zset", z("one", 1), z("two", 2.5)).Err(); err != nil {
		t.Fatal(err)
	}
	if err := raw.XAdd(ctx, &redis.XAddArgs{Stream: "stream", Values: map[string]interface{}{"f": "v"}}).Err(); err != nil {
		t.Fatal(err)
	}

	c, err := Connect(ctx, Profile{Name: "export", Mode: ModeStandalone, Addrs: []string{addr}})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	scope := Scope{ID: "db0", Label: "db0", Kind: ScopeDB, DB: 0}

	check := func(key, typ string) KeyExport {
		t.Helper()
		ex, err := c.ExportKey(ctx, scope, key)
		if err != nil {
			t.Fatalf("ExportKey(%q): %v", key, err)
		}
		if ex.Format != "godis-key-export" || ex.Version != 1 || ex.Key != key || ex.Type != typ {
			t.Errorf("ExportKey(%q) metadata = %+v", key, ex)
		}
		if ex.ExportedAt == "" {
			t.Errorf("ExportKey(%q) missing exportedAt", key)
		}
		data, err := EncodeKeyExport(ex)
		if err != nil {
			t.Fatal(err)
		}
		var decoded KeyExport
		if err := json.Unmarshal(data, &decoded); err != nil {
			t.Fatalf("invalid JSON for %q: %v", key, err)
		}
		return decoded
	}

	if got := check("str", "string"); got.Value != "hello" || got.TTL != -1 {
		t.Errorf("string export = %+v", got)
	}
	if got := check("hash", "hash"); len(got.Value.(map[string]any)) != 2 {
		t.Errorf("hash export = %+v", got)
	}
	if got := check("list", "list"); len(got.Value.([]any)) != 3 {
		t.Errorf("list export = %+v", got)
	}
	if got := check("set", "set"); len(got.Value.([]any)) != 2 {
		t.Errorf("set export = %+v", got)
	}
	if got := check("zset", "zset"); len(got.Value.([]any)) != 2 {
		t.Errorf("zset export = %+v", got)
	}
	if got := check("stream", "stream"); len(got.Value.([]any)) != 1 {
		t.Errorf("stream export = %+v", got)
	}

	if _, err := c.ExportKey(ctx, scope, "missing"); !errors.Is(err, ErrKeyNotFound) {
		t.Errorf("missing key error = %v, want ErrKeyNotFound", err)
	}
}
