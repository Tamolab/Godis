package redisx

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Scopes lists the first level of the tree: the databases that hold keys
// (and the profile's database) for standalone and sentinel, or the cluster
// masters with their DBSIZE.
func (c *Conn) Scopes(ctx context.Context) ([]Scope, error) {
	ictx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	if c.mode == ModeCluster {
		masters, _, _, err := c.clusterTopology(ictx)
		if err != nil {
			return nil, err
		}
		out := make([]Scope, 0, len(masters))
		for _, addr := range masters {
			sc := Scope{ID: addr, Label: addr, Kind: ScopeShard, Addr: addr, Count: -1}
			if cl, err := c.scanClient(sc); err == nil {
				if n, err := cl.DBSize(ictx).Result(); err == nil {
					sc.Count = int(n)
				}
			}
			// A failed DBSIZE leaves Count at -1 (unknown) instead of 0:
			// a shard that is not known to be empty must stay expandable.
			out = append(out, sc)
		}
		return out, nil
	}

	info, err := c.rdb.Info(ictx, "keyspace").Result()
	if err != nil {
		return nil, err
	}
	counts := map[int]int{}
	for _, line := range strings.Split(info, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "db") {
			continue
		}
		name, rest, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		n, err := strconv.Atoi(strings.TrimPrefix(name, "db"))
		if err != nil {
			continue
		}
		count := 0
		for _, field := range strings.Split(rest, ",") {
			fk, fv, ok := strings.Cut(field, "=")
			if ok && fk == "keys" {
				count = atoiSafe(fv)
			}
		}
		counts[n] = count
	}
	if _, ok := counts[c.profile.DB]; !ok {
		counts[c.profile.DB] = 0
	}
	// INFO keyspace only mentions databases that hold keys. The server's
	// configured database count lets the tree list the empty ones too, so
	// the user can open one and create its first key.
	if n, err := c.databaseCount(ictx); err == nil && n <= maxListedDBs {
		for i := 0; i < n; i++ {
			if _, ok := counts[i]; !ok {
				counts[i] = 0
			}
		}
	}
	ids := make([]int, 0, len(counts))
	for n := range counts {
		ids = append(ids, n)
	}
	sort.Ints(ids)
	out := make([]Scope, 0, len(ids))
	for _, n := range ids {
		out = append(out, Scope{
			ID:    "db" + strconv.Itoa(n),
			Label: "db" + strconv.Itoa(n),
			Kind:  ScopeDB,
			DB:    n,
			Count: counts[n],
		})
	}
	return out, nil
}

// maxListedDBs is the most databases Scopes lists when most of them are
// empty: a server configured with thousands of databases keeps only its
// non-empty ones in the tree instead of flooding it.
const maxListedDBs = 32

// databaseCount asks how many databases the server is configured with
// (CONFIG GET databases). A server that forbids CONFIG leaves it unknown.
func (c *Conn) databaseCount(ctx context.Context) (int, error) {
	res, err := c.rdb.ConfigGet(ctx, "databases").Result()
	if err != nil {
		return 0, err
	}
	v, ok := res["databases"]
	if !ok {
		return 0, errors.New("no databases setting")
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("bad databases setting %q", v)
	}
	return n, nil
}

// Scan runs one SCAN call on the scope through the loader's own pool.
func (c *Conn) Scan(ctx context.Context, scope Scope, pattern string, cursor uint64, count int64) ([]string, uint64, error) {
	cl, err := c.loaderClient(scope)
	if err != nil {
		return nil, 0, err
	}
	return cl.Scan(ctx, cursor, pattern, count).Result()
}

// ttlSeconds turns go-redis's TTL duration into seconds: -1 without an
// expiry, -2 when the key is gone.
func ttlSeconds(d time.Duration) int64 {
	if d > -time.Second && d < time.Second {
		return int64(d) // -1 or -2 come through as nanoseconds
	}
	return int64(d / time.Second)
}

// KeySummary is one row of the key list.
type KeySummary struct {
	Key  string
	Type string
	TTL  int64 // seconds; -1 no expiry, -2 gone
}

// ciGlob turns a literal search string into a Redis glob pattern that
// matches it anywhere in a key, ignoring the case of ASCII letters: SCAN
// MATCH has no case folding, so each letter becomes a [xX] class.
func ciGlob(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z':
			b.WriteByte('[')
			b.WriteRune(r)
			b.WriteRune(r - 'a' + 'A')
			b.WriteByte(']')
		case r >= 'A' && r <= 'Z':
			b.WriteByte('[')
			b.WriteRune(r)
			b.WriteRune(r - 'A' + 'a')
			b.WriteByte(']')
		case r == '*' || r == '?' || r == '[' || r == ']' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Search modes of ListKeysWithMode.
const (
	SearchLiteral = "literal" // substring, case-insensitive (escaped for SCAN)
	SearchGlob    = "glob"    // Redis glob pattern, pushed down to SCAN MATCH
	SearchRegex   = "regex"   // Go regular expression, case-insensitive, client-side
)

// ListKeys scans keys under prefix (up to limit) and describes each with
// its type and TTL, using literal substring search. The result is sorted
// by key. Use ListKeysWithMode for glob or regex search.
func (c *Conn) ListKeys(ctx context.Context, scope Scope, prefix, query, typ string, limit int) ([]KeySummary, bool, error) {
	return c.ListKeysWithMode(ctx, scope, prefix, query, typ, SearchLiteral, limit)
}

// ListKeysWithMode scans one scope and returns up to limit matching keys.
// Literal and Glob patterns are pushed down to SCAN MATCH; Regex filters the
// scanned keys on the client because Redis has no regex matching. typ keeps
// keys of that Redis type, pushed down to SCAN TYPE on Redis 6+ and checked
// here as well when the server cannot filter it. It is a thin wrapper over
// KeyScan, which holds the paging/cursor logic shared with the key list.
func (c *Conn) ListKeysWithMode(ctx context.Context, scope Scope, prefix, query, typ, mode string, limit int) ([]KeySummary, bool, error) {
	if limit <= 0 {
		return []KeySummary{}, false, nil
	}
	ks, err := c.NewKeyScan(scope, prefix, query, typ, mode)
	if err != nil {
		return nil, false, err
	}
	out := []KeySummary{}
	seen := map[string]bool{}
	more := false
	for len(out) < limit {
		page, m, err := ks.Next(ctx, limit-len(out))
		if err != nil {
			return nil, false, err
		}
		more = m
		for _, k := range page {
			if seen[k.Key] {
				continue
			}
			seen[k.Key] = true
			out = append(out, k)
		}
		if !m || len(out) >= limit {
			break
		}
	}
	if len(out) > limit {
		out = out[:limit]
		more = true
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, more, nil
}
