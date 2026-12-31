package redisx

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	redis "github.com/redis/go-redis/v9"
)

// Pair is one row of a collection value.
type Pair struct {
	Field string // hash field, list index (as decimal), set member, zset member, stream id
	Value string
	Score float64
}

// KeyValue is what the value panel shows for one key.
type KeyValue struct {
	Key       string
	Type      string
	TTL       int64
	Size      int64
	Str       string
	Pairs     []Pair
	Truncated bool
}

// ValueRows is the most rows GetValue returns for a collection.
const ValueRows = 500

// ValueBytes is the most of a string value GetValue returns; a longer
// value comes back cut to its first ValueBytes bytes and says so with
// Truncated. GetString reads one whole when the user asks for it.
const ValueBytes = 256 << 10

// GetValue reads a key's value. Collections are cut at ValueRows entries,
// strings at ValueBytes bytes, and both say so with Truncated. Independent
// commands are pipelined so a click on a remote server costs two round
// trips instead of three to five; optional metadata keeps its old
// best-effort behavior.
func (c *Conn) GetValue(ctx context.Context, scope Scope, key string) (*KeyValue, error) {
	cl, err := c.scanClient(scope)
	if err != nil {
		return nil, err
	}
	var typeCmd *redis.StatusCmd
	var ttlCmd *redis.DurationCmd
	// Inspect individual command errors below: TTL is best-effort.
	_, _ = cl.Pipelined(ctx, func(pipe redis.Pipeliner) error {
		typeCmd = pipe.Type(ctx, key)
		ttlCmd = pipe.TTL(ctx, key)
		return nil
	})
	typ, err := typeCmd.Result()
	if err != nil {
		return nil, err
	}
	if typ == "none" {
		return nil, ErrKeyNotFound
	}
	kv := &KeyValue{Key: key, Type: typ}
	if d, err := ttlCmd.Result(); err == nil {
		kv.TTL = ttlSeconds(d)
	}

	switch typ {
	case "string":
		var lenCmd *redis.IntCmd
		var headCmd *redis.StringCmd
		_, _ = cl.Pipelined(ctx, func(pipe redis.Pipeliner) error {
			lenCmd = pipe.StrLen(ctx, key)
			// GETRANGE returns the whole value for small keys and only the
			// head for blobs: one RTT either way.
			headCmd = pipe.GetRange(ctx, key, 0, ValueBytes-1)
			return nil
		})
		n, err := lenCmd.Result()
		if err != nil {
			return nil, err
		}
		s, err := headCmd.Result()
		if err != nil {
			return nil, err
		}
		kv.Size = n
		if n > ValueBytes {
			// The cut may fall inside a multi-byte character.
			kv.Str = strings.ToValidUTF8(s, "")
			kv.Truncated = true
		} else {
			kv.Str = s
		}
	case "hash":
		var scanCmd *redis.ScanCmd
		var lenCmd *redis.IntCmd
		_, _ = cl.Pipelined(ctx, func(pipe redis.Pipeliner) error {
			scanCmd = pipe.HScan(ctx, key, 0, "", 500)
			lenCmd = pipe.HLen(ctx, key)
			return nil
		})
		items, cursor, err := scanCmd.Result()
		if err != nil {
			return nil, err
		}
		seen := map[string]string{}
		for i := 0; i+1 < len(items); i += 2 {
			seen[items[i]] = items[i+1]
		}
		for cursor != 0 && len(seen) < ValueRows {
			items, cursor, err = cl.HScan(ctx, key, cursor, "", 500).Result()
			if err != nil {
				return nil, err
			}
			for i := 0; i+1 < len(items); i += 2 {
				seen[items[i]] = items[i+1]
			}
		}
		fields := make([]string, 0, len(seen))
		for f := range seen {
			fields = append(fields, f)
		}
		sort.Strings(fields)
		for i, f := range fields {
			if i >= ValueRows {
				kv.Truncated = true
				break
			}
			kv.Pairs = append(kv.Pairs, Pair{Field: f, Value: seen[f]})
		}
		if n, err := lenCmd.Result(); err == nil {
			kv.Size = n
			if n > int64(len(kv.Pairs)) {
				kv.Truncated = true
			}
		}
	case "list":
		var rangeCmd *redis.StringSliceCmd
		var lenCmd *redis.IntCmd
		_, _ = cl.Pipelined(ctx, func(pipe redis.Pipeliner) error {
			rangeCmd = pipe.LRange(ctx, key, 0, ValueRows-1)
			lenCmd = pipe.LLen(ctx, key)
			return nil
		})
		vals, err := rangeCmd.Result()
		if err != nil {
			return nil, err
		}
		for i, v := range vals {
			kv.Pairs = append(kv.Pairs, Pair{Field: strconv.Itoa(i), Value: v})
		}
		if n, err := lenCmd.Result(); err == nil {
			kv.Size = n
			if n > int64(len(kv.Pairs)) {
				kv.Truncated = true
			}
		}
	case "set":
		var scanCmd *redis.ScanCmd
		var lenCmd *redis.IntCmd
		_, _ = cl.Pipelined(ctx, func(pipe redis.Pipeliner) error {
			scanCmd = pipe.SScan(ctx, key, 0, "", 500)
			lenCmd = pipe.SCard(ctx, key)
			return nil
		})
		items, cursor, err := scanCmd.Result()
		if err != nil {
			return nil, err
		}
		seen := map[string]struct{}{}
		for _, m := range items {
			seen[m] = struct{}{}
		}
		for cursor != 0 && len(seen) < ValueRows {
			items, cursor, err = cl.SScan(ctx, key, cursor, "", 500).Result()
			if err != nil {
				return nil, err
			}
			for _, m := range items {
				seen[m] = struct{}{}
			}
		}
		members := make([]string, 0, len(seen))
		for m := range seen {
			members = append(members, m)
		}
		sort.Strings(members)
		if len(members) > ValueRows {
			members = members[:ValueRows]
			kv.Truncated = true
		}
		for _, m := range members {
			kv.Pairs = append(kv.Pairs, Pair{Field: m, Value: m})
		}
		if n, err := lenCmd.Result(); err == nil {
			kv.Size = n
			if n > int64(len(kv.Pairs)) {
				kv.Truncated = true
			}
		}
	case "zset":
		var rangeCmd *redis.ZSliceCmd
		var lenCmd *redis.IntCmd
		_, _ = cl.Pipelined(ctx, func(pipe redis.Pipeliner) error {
			rangeCmd = pipe.ZRangeWithScores(ctx, key, 0, ValueRows-1)
			lenCmd = pipe.ZCard(ctx, key)
			return nil
		})
		zs, err := rangeCmd.Result()
		if err != nil {
			return nil, err
		}
		for _, z := range zs {
			member, _ := z.Member.(string)
			kv.Pairs = append(kv.Pairs, Pair{Field: member, Value: formatScore(z.Score), Score: z.Score})
		}
		if n, err := lenCmd.Result(); err == nil {
			kv.Size = n
			if n > int64(len(kv.Pairs)) {
				kv.Truncated = true
			}
		}
	case "stream":
		var rangeCmd *redis.XMessageSliceCmd
		var lenCmd *redis.IntCmd
		_, _ = cl.Pipelined(ctx, func(pipe redis.Pipeliner) error {
			rangeCmd = pipe.XRevRangeN(ctx, key, "+", "-", 100)
			lenCmd = pipe.XLen(ctx, key)
			return nil
		})
		msgs, err := rangeCmd.Result()
		if err != nil {
			return nil, err
		}
		for _, m := range msgs {
			fields := make([]string, 0, len(m.Values))
			for f := range m.Values {
				fields = append(fields, f)
			}
			sort.Strings(fields)
			var b strings.Builder
			for i, f := range fields {
				if i > 0 {
					b.WriteByte('\n')
				}
				fmt.Fprintf(&b, "%s=%v", f, m.Values[f])
			}
			kv.Pairs = append(kv.Pairs, Pair{Field: m.ID, Value: b.String()})
		}
		if n, err := lenCmd.Result(); err == nil {
			kv.Size = n
			if n > int64(len(kv.Pairs)) {
				kv.Truncated = true
			}
		}
	default:
		return nil, fmt.Errorf("%w：%s", ErrUnsupportedType, typ)
	}
	return kv, nil
}

func formatScore(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

// GetString reads a string key whole, however long it is: the way to see
// the rest of a value GetValue cut at ValueBytes.
func (c *Conn) GetString(ctx context.Context, scope Scope, key string) (string, error) {
	cl, err := c.scanClient(scope)
	if err != nil {
		return "", err
	}
	s, err := cl.Get(ctx, key).Result()
	if errors.Is(err, redis.Nil) {
		return "", ErrKeyNotFound
	}
	return s, err
}

// SetString writes a string key. The key's expiry, when it has one, is
// kept: a plain SET would make it permanent.
func (c *Conn) SetString(ctx context.Context, scope Scope, key, value string) error {
	if err := c.writable(); err != nil {
		return err
	}
	cl, err := c.writeClient(scope)
	if err != nil {
		return err
	}
	if c.supportsKeepTTL() {
		return cl.SetArgs(ctx, key, value, redis.SetArgs{KeepTTL: true}).Err()
	}
	// Redis before 6.0 has no KEEPTTL: read the expiry first, then put the
	// remaining time back after the write.
	pttl, err := cl.PTTL(ctx, key).Result()
	if err != nil {
		return err
	}
	if err := cl.Set(ctx, key, value, 0).Err(); err != nil {
		return err
	}
	if pttl > 0 {
		return cl.PExpire(ctx, key, pttl).Err()
	}
	return nil
}

// majorVersion is the server's Redis major version, or 0 when it did not
// say (a proxy or a test server).
func (c *Conn) majorVersion() int {
	major, _, _ := strings.Cut(c.info.Version, ".")
	n, err := strconv.Atoi(major)
	if err != nil {
		return 0
	}
	return n
}

// supportsKeepTTL reports whether the server is Redis 6.0 or newer, where
// SET takes KEEPTTL. An unknown version (a proxy or a test server that
// does not say) takes the slower path that works on every version.
func (c *Conn) supportsKeepTTL() bool { return c.majorVersion() >= 6 }

// supportsScanType reports whether SCAN takes a TYPE filter (Redis 6+).
func (c *Conn) supportsScanType() bool { return c.majorVersion() >= 6 }
