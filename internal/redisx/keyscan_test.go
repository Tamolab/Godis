package redisx

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// TestKeyScanPages: Next continues from the stored cursor/buffer, so
// paging neither repeats keys nor restarts the SCAN.
func TestKeyScanPages(t *testing.T) {
	ctx := context.Background()
	c, f, scope := fakeConn(t, "7.2.4")
	f.mu.Lock()
	for _, k := range []string{"user:1", "user:2", "user:3", "user:4", "user:5", "order:1"} {
		f.vals[k] = "x"
	}
	f.mu.Unlock()

	ks, err := c.NewKeyScan(scope, "user:", "", "", SearchLiteral)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for page := 0; ; page++ {
		keys, more, err := ks.Next(ctx, 2)
		if err != nil {
			t.Fatalf("page %d: %v", page, err)
		}
		for _, k := range keys {
			got = append(got, k.Key)
		}
		if !more {
			break
		}
		if page > 5 {
			t.Fatal("paging did not terminate")
		}
	}
	if strings.Join(got, ",") != "user:1,user:2,user:3,user:4,user:5" {
		t.Errorf("paged keys = %v", got)
	}

	// Literal search pushes the case-insensitive pattern to SCAN MATCH and
	// enforces the prefix on the client (the query may overlap the prefix).
	ks2, err := c.NewKeyScan(scope, "user:", "3", "", SearchLiteral)
	if err != nil {
		t.Fatal(err)
	}
	keys, more, err := ks2.Next(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 1 || keys[0].Key != "user:3" || more {
		t.Errorf("literal prefix page = %+v, more=%v", keys, more)
	}
	f.mu.Lock()
	scanArgs := append([]string(nil), f.lastScan...)
	f.mu.Unlock()
	if !containsArg(scanArgs, "MATCH", "*3*") {
		t.Errorf("SCAN args = %q, want MATCH *3*", scanArgs)
	}

	if _, err := c.NewKeyScan(scope, "", "[", "", SearchRegex); err == nil || !strings.Contains(err.Error(), "invalid regular expression") {
		t.Errorf("invalid regex error = %v", err)
	}
}

// TestKeyScanWarnAndCap: past the warning threshold the scan reports
// itself once and stops growing its dedupe set (flagging overflow), while
// still returning the keys of the page.
func TestKeyScanWarnAndCap(t *testing.T) {
	ctx := context.Background()
	c, f, scope := fakeConn(t, "7.2.4")
	f.mu.Lock()
	for i := 0; i < 250; i++ {
		f.vals[fmt.Sprintf("item:%03d", i)] = "x"
	}
	f.mu.Unlock()

	ks, err := c.NewKeyScan(scope, "item:", "", "", SearchLiteral)
	if err != nil {
		t.Fatal(err)
	}
	ks.warnKeys = 100
	var warnings []int
	ks.OnWarn(func(scanned int) { warnings = append(warnings, scanned) })

	keys, more, err := ks.Next(ctx, 300)
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 250 || more {
		t.Errorf("page = %d keys, more=%v; want 250, false", len(keys), more)
	}
	if len(warnings) != 1 || warnings[0] < 100 || warnings[0] > 250 {
		t.Errorf("warnings = %v, want one at >= 100 scanned keys", warnings)
	}
	if !ks.Overflow() {
		t.Error("overflow should be true once the dedupe cap is reached")
	}
	if got := ks.Scanned(); got != 250 {
		t.Errorf("scanned = %d, want 250", got)
	}
	// Everything was already drained: another page is empty.
	if keys, more, err := ks.Next(ctx, 10); err != nil || len(keys) != 0 || more {
		t.Errorf("after done: %v keys, more=%v, err=%v", len(keys), more, err)
	}
}

// TestKeyScanAbortFromWarn: the warning callback runs outside the scan's
// lock, so it may Abort the scan; Next then returns no keys and further
// calls stay empty.
func TestKeyScanAbortFromWarn(t *testing.T) {
	ctx := context.Background()
	c, f, scope := fakeConn(t, "7.2.4")
	f.mu.Lock()
	for i := 0; i < 200; i++ {
		f.vals[fmt.Sprintf("row:%03d", i)] = "x"
	}
	f.mu.Unlock()

	ks, err := c.NewKeyScan(scope, "row:", "", "", SearchLiteral)
	if err != nil {
		t.Fatal(err)
	}
	ks.warnKeys = 50
	warned := false
	ks.OnWarn(func(scanned int) {
		warned = true
		ks.Abort()
	})
	keys, more, err := ks.Next(ctx, 5)
	if err != nil {
		t.Fatal(err)
	}
	if !warned {
		t.Fatal("warning callback was not called")
	}
	if len(keys) != 0 || more {
		t.Errorf("aborted Next = %d keys, more=%v; want none", len(keys), more)
	}
	if !ks.Aborted() {
		t.Error("Aborted() should be true")
	}
	if keys, more, err := ks.Next(ctx, 5); err != nil || len(keys) != 0 || more {
		t.Errorf("after abort: %v keys, more=%v, err=%v", len(keys), more, err)
	}
}

// TestKeyScanUsesProfileScanCount: the profile's SCAN COUNT hint is used
// for both the tree loader config and key-list scans, and Normalize clamps
// it into range.
func TestKeyScanUsesProfileScanCount(t *testing.T) {
	ctx := context.Background()
	c, f, scope := fakeConn(t, "7.2.4")
	c.profile.ScanCount = 2500
	f.mu.Lock()
	f.vals["a:1"] = "x"
	f.mu.Unlock()
	ks, err := c.NewKeyScan(scope, "a:", "", "", SearchLiteral)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := ks.Next(ctx, 1); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	args := append([]string(nil), f.lastScan...)
	f.mu.Unlock()
	if !containsArg(args, "COUNT", "2500") {
		t.Errorf("SCAN args = %q, want COUNT 2500", args)
	}

	cases := []struct{ in, want int }{
		{0, DefaultScanCount},
		{-1, MinScanCount},
		{50, MinScanCount},
		{1000, 1000},
		{99999, MaxScanCount},
	}
	for _, tc := range cases {
		if got := NormalizeScanCount(tc.in); got != tc.want {
			t.Errorf("NormalizeScanCount(%d) = %d, want %d", tc.in, got, tc.want)
		}
	}
}
