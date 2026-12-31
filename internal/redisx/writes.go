package redisx

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	redis "github.com/redis/go-redis/v9"
)

// Delete removes a key and reports whether it was there.
func (c *Conn) Delete(ctx context.Context, scope Scope, key string) (bool, error) {
	if err := c.writable(); err != nil {
		return false, err
	}
	cl, err := c.writeClient(scope)
	if err != nil {
		return false, err
	}
	n, err := cl.Del(ctx, key).Result()
	return n > 0, err
}

// HSet sets a hash field.
func (c *Conn) HSet(ctx context.Context, scope Scope, key, field, value string) error {
	if err := c.writable(); err != nil {
		return err
	}
	cl, err := c.writeClient(scope)
	if err != nil {
		return err
	}
	return cl.HSet(ctx, key, field, value).Err()
}

// HDel removes a hash field.
func (c *Conn) HDel(ctx context.Context, scope Scope, key, field string) (bool, error) {
	if err := c.writable(); err != nil {
		return false, err
	}
	cl, err := c.writeClient(scope)
	if err != nil {
		return false, err
	}
	n, err := cl.HDel(ctx, key, field).Result()
	return n > 0, err
}

// SAdd adds a set member.
func (c *Conn) SAdd(ctx context.Context, scope Scope, key, member string) error {
	if err := c.writable(); err != nil {
		return err
	}
	cl, err := c.writeClient(scope)
	if err != nil {
		return err
	}
	return cl.SAdd(ctx, key, member).Err()
}

// SRem removes a set member.
func (c *Conn) SRem(ctx context.Context, scope Scope, key, member string) (bool, error) {
	if err := c.writable(); err != nil {
		return false, err
	}
	cl, err := c.writeClient(scope)
	if err != nil {
		return false, err
	}
	n, err := cl.SRem(ctx, key, member).Result()
	return n > 0, err
}

// ZAdd adds or updates a sorted-set member.
func (c *Conn) ZAdd(ctx context.Context, scope Scope, key, member string, score float64) error {
	if err := c.writable(); err != nil {
		return err
	}
	cl, err := c.writeClient(scope)
	if err != nil {
		return err
	}
	return cl.ZAdd(ctx, key, redis.Z{Score: score, Member: member}).Err()
}

// ZRem removes a sorted-set member.
func (c *Conn) ZRem(ctx context.Context, scope Scope, key, member string) (bool, error) {
	if err := c.writable(); err != nil {
		return false, err
	}
	cl, err := c.writeClient(scope)
	if err != nil {
		return false, err
	}
	n, err := cl.ZRem(ctx, key, member).Result()
	return n > 0, err
}

// LPush pushes a list element at the head.
func (c *Conn) LPush(ctx context.Context, scope Scope, key, value string) error {
	if err := c.writable(); err != nil {
		return err
	}
	cl, err := c.writeClient(scope)
	if err != nil {
		return err
	}
	return cl.LPush(ctx, key, value).Err()
}

// RPush pushes a list element at the tail.
func (c *Conn) RPush(ctx context.Context, scope Scope, key, value string) error {
	if err := c.writable(); err != nil {
		return err
	}
	cl, err := c.writeClient(scope)
	if err != nil {
		return err
	}
	return cl.RPush(ctx, key, value).Err()
}

// LSet replaces a list element at an index.
func (c *Conn) LSet(ctx context.Context, scope Scope, key string, index int64, value string) error {
	if err := c.writable(); err != nil {
		return err
	}
	cl, err := c.writeClient(scope)
	if err != nil {
		return err
	}
	return cl.LSet(ctx, key, index, value).Err()
}

// LDel removes the list element at index (negative counts from the tail).
// Redis has no command for deleting one element by position, so the ends
// go with LPOP/RPOP and a middle element is replaced by a one-off marker
// and removed with LREM 1.
func (c *Conn) LDel(ctx context.Context, scope Scope, key string, index int64) error {
	if err := c.writable(); err != nil {
		return err
	}
	cl, err := c.writeClient(scope)
	if err != nil {
		return err
	}
	n, err := cl.LLen(ctx, key).Result()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrKeyNotFound
	}
	if index < 0 {
		index += n
	}
	if index < 0 || index >= n {
		return fmt.Errorf("index %d is out of range (list has %d items)", index, n)
	}
	if index == 0 {
		if err := cl.LPop(ctx, key).Err(); err != nil && !errors.Is(err, redis.Nil) {
			return err
		}
		return nil
	}
	if index == n-1 {
		if err := cl.RPop(ctx, key).Err(); err != nil && !errors.Is(err, redis.Nil) {
			return err
		}
		return nil
	}
	marker, err := listMarker()
	if err != nil {
		return err
	}
	if err := cl.LSet(ctx, key, index, marker).Err(); err != nil {
		return err
	}
	return cl.LRem(ctx, key, 1, marker).Err()
}

// listMarker makes a value no list is expected to hold, so LREM 1 takes
// back only the element LSET just replaced.
func listMarker() (string, error) {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "__godis_deleted_" + hex.EncodeToString(b[:]), nil
}

// XAdd appends an entry to a stream and returns its ID. id "*" (or "")
// lets the server pick a time-based ID; fields are field, value, field,
// value… in order.
func (c *Conn) XAdd(ctx context.Context, scope Scope, key, id string, fields []string) (string, error) {
	if err := c.writable(); err != nil {
		return "", err
	}
	if len(fields) < 2 || len(fields)%2 != 0 {
		return "", errors.New("at least one field and value is required")
	}
	cl, err := c.writeClient(scope)
	if err != nil {
		return "", err
	}
	if id == "" {
		id = "*"
	}
	vals := make([]interface{}, len(fields))
	for i, f := range fields {
		vals[i] = f
	}
	return cl.XAdd(ctx, &redis.XAddArgs{Stream: key, ID: id, Values: vals}).Result()
}

// XDel removes stream entries by ID and reports how many entries went.
func (c *Conn) XDel(ctx context.Context, scope Scope, key string, ids ...string) (int64, error) {
	if err := c.writable(); err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		return 0, errors.New("no entry ID to delete")
	}
	cl, err := c.writeClient(scope)
	if err != nil {
		return 0, err
	}
	return cl.XDel(ctx, key, ids...).Result()
}

// Expire sets a key's TTL in seconds.
func (c *Conn) Expire(ctx context.Context, scope Scope, key string, seconds int64) error {
	if err := c.writable(); err != nil {
		return err
	}
	if seconds <= 0 {
		return errors.New("TTL must be greater than 0 seconds")
	}
	cl, err := c.writeClient(scope)
	if err != nil {
		return err
	}
	ok, err := cl.Expire(ctx, key, time.Duration(seconds)*time.Second).Result()
	if err != nil {
		return err
	}
	if !ok {
		return ErrKeyNotFound
	}
	return nil
}

// Persist removes a key's expiry and reports a missing key like Expire.
func (c *Conn) Persist(ctx context.Context, scope Scope, key string) error {
	if err := c.writable(); err != nil {
		return err
	}
	cl, err := c.writeClient(scope)
	if err != nil {
		return err
	}
	ok, err := cl.Persist(ctx, key).Result()
	if err != nil {
		return err
	}
	if ok {
		return nil
	}
	// PERSIST also answers 0 for a key that exists without an expiry: only
	// a missing key is an error.
	n, err := cl.Exists(ctx, key).Result()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrKeyNotFound
	}
	return nil
}

// CreateSpec describes a key to create.
type CreateSpec struct {
	Key   string
	Type  string // string, hash, list, set, zset
	Value string // string value, hash field value, list element, set member, zset member
	Field string // hash field
	Score float64
	TTL   int64 // seconds, 0 for none
}

// Create makes a new key and refuses one that exists.
func (c *Conn) Create(ctx context.Context, scope Scope, spec CreateSpec) error {
	if err := c.writable(); err != nil {
		return err
	}
	if spec.Key == "" {
		return errors.New("key name cannot be empty")
	}
	cl, err := c.writeClient(scope)
	if err != nil {
		return err
	}
	n, err := cl.Exists(ctx, spec.Key).Result()
	if err != nil {
		return err
	}
	if n > 0 {
		return ErrKeyExists
	}
	switch spec.Type {
	case "string":
		err = cl.Set(ctx, spec.Key, spec.Value, 0).Err()
	case "hash":
		if spec.Field == "" {
			return errors.New("a hash key needs a field name")
		}
		err = cl.HSet(ctx, spec.Key, spec.Field, spec.Value).Err()
	case "list":
		err = cl.RPush(ctx, spec.Key, spec.Value).Err()
	case "set":
		err = cl.SAdd(ctx, spec.Key, spec.Value).Err()
	case "zset":
		err = cl.ZAdd(ctx, spec.Key, redis.Z{Score: spec.Score, Member: spec.Value}).Err()
	default:
		err = fmt.Errorf("unsupported key type: %s", spec.Type)
	}
	if err != nil {
		return err
	}
	if spec.TTL > 0 {
		if err := cl.Expire(ctx, spec.Key, time.Duration(spec.TTL)*time.Second).Err(); err != nil {
			return err
		}
	}
	return nil
}

// Ping checks the server still answers; the heartbeat uses it.
func (c *Conn) Ping(ctx context.Context) error { return c.rdb.Ping(ctx).Err() }

// execCmd runs a raw command against the right client for the scope: the
// cluster client (which routes by the command's key) or the scope's own
// database client.
func (c *Conn) execCmd(ctx context.Context, scope Scope, args ...interface{}) *redis.Cmd {
	if c.mode == ModeCluster {
		return c.rdb.Do(ctx, args...)
	}
	cl, err := c.scanClient(scope)
	if err != nil {
		cmd := redis.NewCmd(ctx, args...)
		cmd.SetErr(err)
		return cmd
	}
	return cl.Do(ctx, args...)
}

// RenameKey renames oldKey to newKey (RENAME). In a cluster both keys must
// hash to the same slot, as the server demands.
func (c *Conn) RenameKey(ctx context.Context, scope Scope, oldKey, newKey string) error {
	if err := c.writable(); err != nil {
		return err
	}
	if newKey == "" {
		return errors.New("new key name cannot be empty")
	}
	if oldKey == newKey {
		return nil
	}
	return c.execCmd(ctx, scope, "RENAME", oldKey, newKey).Err()
}

// CopyKey copies src to dst (COPY, without REPLACE: an existing dst is an
// error the server reports).
func (c *Conn) CopyKey(ctx context.Context, scope Scope, src, dst string) error {
	if err := c.writable(); err != nil {
		return err
	}
	if dst == "" {
		return errors.New("target key name cannot be empty")
	}
	if src == dst {
		return errors.New("target key name must differ from the source key")
	}
	n, err := c.execCmd(ctx, scope, "COPY", src, dst).Int64()
	if err != nil {
		return err
	}
	if n == 0 {
		return errors.New("target key already exists; not copied (COPY does not overwrite)")
	}
	return nil
}

// deleteManyBatch is how many keys one cluster pipeline carries. A batch
// is spread over the shards in parallel, so deleting hundreds of keys
// takes a few round trips rather than one per key.
const deleteManyBatch = 500

// DeleteMany removes several keys. On a cluster each key lives on its own
// shard: they go out in pipelined batches, the cluster client grouping
// them by node; elsewhere one DEL takes them all.
func (c *Conn) DeleteMany(ctx context.Context, scope Scope, keys []string) (int64, error) {
	if err := c.writable(); err != nil {
		return 0, err
	}
	if len(keys) == 0 {
		return 0, nil
	}
	if c.mode == ModeCluster {
		var total int64
		for start := 0; start < len(keys); start += deleteManyBatch {
			chunk := keys[start:min(start+deleteManyBatch, len(keys))]
			cmds := make([]*redis.IntCmd, 0, len(chunk))
			_, perr := c.rdb.Pipelined(ctx, func(p redis.Pipeliner) error {
				for _, k := range chunk {
					cmds = append(cmds, p.Del(ctx, k))
				}
				return nil
			})
			// Sum what did go through even when a command failed, so the
			// caller can say how many keys are gone.
			var firstErr error
			for _, cmd := range cmds {
				n, err := cmd.Result()
				total += n
				if err != nil && firstErr == nil {
					firstErr = err
				}
			}
			if firstErr == nil {
				firstErr = perr
			}
			if firstErr != nil {
				return total, firstErr
			}
		}
		return total, nil
	}
	cl, err := c.scanClient(scope)
	if err != nil {
		return 0, err
	}
	return cl.Del(ctx, keys...).Result()
}
