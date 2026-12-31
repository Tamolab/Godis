package redisx

import (
	"context"
	"errors"
	"testing"
)

func TestKeyOpsIntegration(t *testing.T) {
	addr := startRedis(t, "keyops")
	ctx := context.Background()
	seed := newRaw(addr)
	defer seed.Close()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(seed.Set(ctx, "a", "1", 0).Err())
	must(seed.Set(ctx, "b", "2", 0).Err())
	must(seed.Set(ctx, "c", "3", 0).Err())
	must(seed.HSet(ctx, "h", "f", "v").Err())

	c, err := Connect(ctx, Profile{Mode: ModeStandalone, Addrs: []string{addr}})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	scopes, err := c.Scopes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	db0 := scopes[0]
	if err := c.Ping(ctx); err != nil {
		t.Fatalf("Ping: %v", err)
	}

	// Read-only refuses every key operation.
	if err := c.RenameKey(ctx, db0, "a", "a2"); !errors.Is(err, ErrReadOnly) {
		t.Errorf("RenameKey read-only = %v", err)
	}
	if err := c.CopyKey(ctx, db0, "h", "h2"); !errors.Is(err, ErrReadOnly) {
		t.Errorf("CopyKey read-only = %v", err)
	}
	if _, err := c.DeleteMany(ctx, db0, []string{"b", "c"}); !errors.Is(err, ErrReadOnly) {
		t.Errorf("DeleteMany read-only = %v", err)
	}

	c.SetReadOnly(false)
	if err := c.RenameKey(ctx, db0, "a", "a2"); err != nil {
		t.Fatal(err)
	}
	if n, _ := seed.Exists(ctx, "a").Result(); n != 0 {
		t.Errorf("old key still exists after RENAME")
	}
	if got, _ := seed.Get(ctx, "a2").Result(); got != "1" {
		t.Errorf("a2 = %q", got)
	}
	if err := c.RenameKey(ctx, db0, "a2", ""); err == nil {
		t.Errorf("empty target name should fail")
	}
	if err := c.RenameKey(ctx, db0, "a2", "a2"); err != nil {
		t.Errorf("rename to itself should be a no-op: %v", err)
	}
	if err := c.RenameKey(ctx, db0, "missing", "x"); err == nil {
		t.Errorf("renaming a missing key should fail")
	}

	if err := c.CopyKey(ctx, db0, "h", "h2"); err != nil {
		t.Fatal(err)
	}
	if kv, err := c.GetValue(ctx, db0, "h2"); err != nil || kv.Type != "hash" || kv.Size != 1 {
		t.Errorf("copied hash = %+v, %v", kv, err)
	}
	if err := c.CopyKey(ctx, db0, "h", "h2"); err == nil {
		t.Errorf("COPY onto an existing key should fail")
	}
	if err := c.CopyKey(ctx, db0, "h", "h"); err == nil {
		t.Errorf("COPY to itself should fail")
	}

	n, err := c.DeleteMany(ctx, db0, []string{"b", "c", "missing"})
	if err != nil || n != 2 {
		t.Errorf("DeleteMany = %d, %v", n, err)
	}
	if n, err := c.DeleteMany(ctx, db0, nil); err != nil || n != 0 {
		t.Errorf("DeleteMany(nil) = %d, %v", n, err)
	}
	if left, _ := seed.Exists(ctx, "b", "c").Result(); left != 0 {
		t.Errorf("DeleteMany left keys behind")
	}

	// After closing, Ping reports the loss instead of panicking.
	c2, err := Connect(ctx, Profile{Mode: ModeStandalone, Addrs: []string{addr}})
	if err != nil {
		t.Fatal(err)
	}
	_ = c2.Close()
	if err := c2.Ping(ctx); err == nil {
		t.Errorf("Ping on a closed connection should fail")
	}
}

func TestStreamWrites(t *testing.T) {
	addr := startRedis(t, "stream")
	ctx := context.Background()
	c, err := Connect(ctx, Profile{Mode: ModeStandalone, Addrs: []string{addr}})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	sc, err := c.Scopes(ctx)
	if err != nil || len(sc) == 0 {
		t.Fatalf("scopes: %v %v", sc, err)
	}
	scope := sc[0]

	// Read-only refuses XADD.
	if _, err := c.XAdd(ctx, scope, "events", "*", []string{"type", "login"}); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("XADD in read-only = %v", err)
	}
	if _, err := c.XDel(ctx, scope, "events", "1-1"); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("XDel in read-only = %v", err)
	}
	c.SetReadOnly(false)

	// XADD creates the stream and returns the server-chosen ID; field
	// order is kept by the reply map regardless.
	id1, err := c.XAdd(ctx, scope, "events", "", []string{"type", "login", "user", "alice"})
	if err != nil || id1 == "" || id1 == "*" {
		t.Fatalf("XAdd = %q %v", id1, err)
	}
	id2, err := c.XAdd(ctx, scope, "events", "*", []string{"type", "logout"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.XAdd(ctx, scope, "events", "*", []string{"lonely"}); err == nil {
		t.Errorf("odd field list should be refused")
	}
	// An explicit, unclaimed ID is accepted; an old one is refused.
	id3, err := c.XAdd(ctx, scope, "events", "9999999999999-0", []string{"type", "manual"})
	if err != nil || id3 != "9999999999999-0" {
		t.Fatalf("XAdd with explicit id = %q %v", id3, err)
	}

	raw := newRaw(addr)
	defer raw.Close()
	msgs, err := raw.XRange(ctx, "events", "-", "+").Result()
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 3 {
		t.Fatalf("stream entries = %d, want 3", len(msgs))
	}
	if msgs[0].Values["type"] != "login" || msgs[0].Values["user"] != "alice" {
		t.Errorf("first entry = %+v", msgs[0])
	}

	// XDel removes by ID and reports the count.
	n, err := c.XDel(ctx, scope, "events", id1)
	if err != nil || n != 1 {
		t.Fatalf("XDel = %d %v", n, err)
	}
	if n, err = c.XDel(ctx, scope, "events", id1, id2); err != nil || n != 1 {
		t.Fatalf("XDel of a gone id = %d %v, want 1", n, err)
	}
	if length := raw.XLen(ctx, "events").Val(); length != 1 {
		t.Errorf("stream length after deleting = %d, want 1", length)
	}
}
