package redisx

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	redis "github.com/redis/go-redis/v9"
)

// KeyExport is the portable JSON representation of one Redis key, with
// its complete value (never truncated to the inspector's preview caps).
type KeyExport struct {
	Format     string `json:"format"`
	Version    int    `json:"version"`
	ExportedAt string `json:"exportedAt"`
	Scope      string `json:"scope"`
	Key        string `json:"key"`
	Type       string `json:"type"`
	TTL        int64  `json:"ttl"` // -1: no expiry; >0: seconds remaining
	Value      any    `json:"value"`
}

// ZSetEntry is one member of an exported sorted set.
type ZSetEntry struct {
	Member string  `json:"member"`
	Score  float64 `json:"score"`
}

// StreamEntry is one message of an exported stream.
type StreamEntry struct {
	ID     string            `json:"id"`
	Fields map[string]string `json:"fields"`
}

// ExportKey reads one key in full and describes it as JSON-ready data.
// It is a read-only operation, so it works while the session is read-only.
func (c *Conn) ExportKey(ctx context.Context, scope Scope, key string) (*KeyExport, error) {
	cl, err := c.scanClient(scope)
	if err != nil {
		return nil, err
	}
	var typeCmd *redis.StatusCmd
	var ttlCmd *redis.DurationCmd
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
	out := &KeyExport{
		Format:     "godis-key-export",
		Version:    1,
		ExportedAt: time.Now().UTC().Format(time.RFC3339),
		Scope:      scope.ID,
		Key:        key,
		Type:       typ,
		TTL:        -1,
	}
	if d, err := ttlCmd.Result(); err == nil {
		out.TTL = ttlSeconds(d)
	}

	switch typ {
	case "string":
		s, err := cl.Get(ctx, key).Result()
		if err != nil {
			return nil, err
		}
		out.Value = s
	case "hash":
		m, err := cl.HGetAll(ctx, key).Result()
		if err != nil {
			return nil, err
		}
		out.Value = m
	case "list":
		list, err := cl.LRange(ctx, key, 0, -1).Result()
		if err != nil {
			return nil, err
		}
		out.Value = list
	case "set":
		members, err := cl.SMembers(ctx, key).Result()
		if err != nil {
			return nil, err
		}
		sort.Strings(members)
		out.Value = members
	case "zset":
		zs, err := cl.ZRangeWithScores(ctx, key, 0, -1).Result()
		if err != nil {
			return nil, err
		}
		entries := make([]ZSetEntry, 0, len(zs))
		for _, z := range zs {
			member, _ := z.Member.(string)
			entries = append(entries, ZSetEntry{Member: member, Score: z.Score})
		}
		out.Value = entries
	case "stream":
		msgs, err := cl.XRange(ctx, key, "-", "+").Result()
		if err != nil {
			return nil, err
		}
		entries := make([]StreamEntry, 0, len(msgs))
		for _, m := range msgs {
			fields := make(map[string]string, len(m.Values))
			for f, v := range m.Values {
				fields[f] = fmt.Sprint(v)
			}
			entries = append(entries, StreamEntry{ID: m.ID, Fields: fields})
		}
		out.Value = entries
	default:
		return nil, fmt.Errorf("%w：%s", ErrUnsupportedType, typ)
	}
	return out, nil
}

// EncodeKeyExport formats an exported key as indented JSON.
func EncodeKeyExport(e *KeyExport) ([]byte, error) {
	data, err := json.MarshalIndent(e, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}
