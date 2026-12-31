package app

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"godis/internal/redisx"
)

func (a *App) saveString() {
	v := a.val.Peek()
	if v == nil || v.Type != "string" {
		return
	}
	if v.Truncated {
		// Saving the preview would overwrite the key with its own head.
		a.c.Toast("Value is not fully loaded; cannot save")
		return
	}
	mode := a.formatter.Peek()
	if mode != "raw" && mode != "json" {
		return
	}
	key := v.Key
	value := a.strDraft.Peek()
	if mode == "json" {
		if compact, err := compactJSON(value); err == nil {
			value = compact
		}
	}
	scope := a.curScope
	a.write("Saved", nil, func(ctx context.Context, conn *redisx.Conn) error {
		return conn.SetString(ctx, scope, key, value)
	})
}

func (a *App) resetString() {
	if v := a.val.Peek(); v != nil {
		a.strDraft.Set(formatStringValue(v.Str, a.formatter.Peek()))
	}
}

func (a *App) saveHashField() {
	v := a.val.Peek()
	if v == nil {
		return
	}
	field, value := a.formA.Peek(), a.formB.Peek()
	if field == "" {
		a.c.Toast("Field name cannot be empty")
		return
	}
	key, scope := v.Key, a.curScope
	a.write("Saved field "+short(field), func() {
		a.formA.Set("")
		a.formB.Set("")
	}, func(ctx context.Context, conn *redisx.Conn) error {
		return conn.HSet(ctx, scope, key, field, value)
	})
}

func (a *App) deleteHashField(field string) {
	v := a.val.Peek()
	if v == nil {
		return
	}
	key, scope := v.Key, a.curScope
	a.write("Deleted field "+short(field), nil, func(ctx context.Context, conn *redisx.Conn) error {
		ok, err := conn.HDel(ctx, scope, key, field)
		if err == nil && !ok {
			return errors.New("Field no longer exists")
		}
		return err
	})
}

func (a *App) addSetMember() {
	v := a.val.Peek()
	if v == nil {
		return
	}
	member := a.formA.Peek()
	if member == "" {
		a.c.Toast("Member cannot be empty")
		return
	}
	key, scope := v.Key, a.curScope
	a.write("Member added", func() { a.formA.Set("") }, func(ctx context.Context, conn *redisx.Conn) error {
		return conn.SAdd(ctx, scope, key, member)
	})
}

func (a *App) removeSetMember(member string) {
	v := a.val.Peek()
	if v == nil {
		return
	}
	key, scope := v.Key, a.curScope
	a.write("Member removed", nil, func(ctx context.Context, conn *redisx.Conn) error {
		ok, err := conn.SRem(ctx, scope, key, member)
		if err == nil && !ok {
			return errors.New("Member no longer exists")
		}
		return err
	})
}

func (a *App) saveZSetMember() {
	v := a.val.Peek()
	if v == nil {
		return
	}
	member := a.formA.Peek()
	if member == "" {
		a.c.Toast("Member cannot be empty")
		return
	}
	score, err := strconv.ParseFloat(strings.TrimSpace(a.formB.Peek()), 64)
	if err != nil {
		a.c.Toast("Score must be a number")
		return
	}
	key, scope := v.Key, a.curScope
	a.write("Member saved", func() {
		a.formA.Set("")
		a.formB.Set("")
	}, func(ctx context.Context, conn *redisx.Conn) error {
		return conn.ZAdd(ctx, scope, key, member, score)
	})
}

func (a *App) removeZSetMember(member string) {
	v := a.val.Peek()
	if v == nil {
		return
	}
	key, scope := v.Key, a.curScope
	a.write("Member removed", nil, func(ctx context.Context, conn *redisx.Conn) error {
		ok, err := conn.ZRem(ctx, scope, key, member)
		if err == nil && !ok {
			return errors.New("Member no longer exists")
		}
		return err
	})
}

func (a *App) pushList(left bool) {
	v := a.val.Peek()
	if v == nil {
		return
	}
	value := a.formA.Peek()
	key, scope := v.Key, a.curScope
	label := "Appended element on the right"
	if left {
		label = "Inserted element on the left"
	}
	a.write(label, func() { a.formA.Set("") }, func(ctx context.Context, conn *redisx.Conn) error {
		if left {
			return conn.LPush(ctx, scope, key, value)
		}
		return conn.RPush(ctx, scope, key, value)
	})
}

func (a *App) setListIndex() {
	v := a.val.Peek()
	if v == nil {
		return
	}
	idx, err := strconv.ParseInt(strings.TrimSpace(a.formB.Peek()), 10, 64)
	if err != nil {
		a.c.Toast("Index must be an integer (starting at 0)")
		return
	}
	value := a.formC.Peek()
	key, scope := v.Key, a.curScope
	a.write(fmt.Sprintf("Updated item %d", idx), func() { a.formB.Set(""); a.formC.Set("") }, func(ctx context.Context, conn *redisx.Conn) error {
		return conn.LSet(ctx, scope, key, idx, value)
	})
}

func (a *App) deleteListIndex(index int64) {
	v := a.val.Peek()
	if v == nil || v.Type != "list" {
		return
	}
	key, scope := v.Key, a.curScope
	a.write(fmt.Sprintf("Deleted item %d", index), nil, func(ctx context.Context, conn *redisx.Conn) error {
		return conn.LDel(ctx, scope, key, index)
	})
}

func (a *App) askDeleteKey() {
	if a.val.Peek() == nil || a.selKey.Peek() == "" {
		return
	}
	a.deleteOpen.Set(true)
}

func (a *App) deleteCurrentKey() {
	key := a.selKey.Peek()
	v := a.val.Peek()
	if key == "" || v == nil {
		return
	}
	scope := a.curScope
	runSession(a, a.activeGen, 8*time.Second,
		func(ctx context.Context, conn *redisx.Conn) (bool, error) {
			return conn.Delete(ctx, scope, key)
		},
		func(ok bool, err error) {
			if err != nil {
				a.c.AddToast(ui.Toast{Type: "error", Title: "Delete failed", Description: friendlyErr(err)})
				return
			}
			if !ok {
				a.c.AddToast(ui.Toast{Type: "error", Title: "Delete failed", Description: "Key no longer exists"})
			} else {
				a.c.Toast("Deleted key " + short(key))
			}
			a.removeKeyFromList(key)
			if a.loader != nil {
				a.loader.RemoveKey(scope.ID, key)
			}
			a.selKey.Set("")
		})
}

func (a *App) removeKeyFromList(key string) {
	ks := a.keys.Peek()
	if len(ks) == 0 {
		return
	}
	out := make([]redisx.KeySummary, 0, len(ks))
	for _, k := range ks {
		if k.Key != key {
			out = append(out, k)
		}
	}
	a.setKeys(a.curScope, out)
}

func (a *App) askTTL() {
	v := a.val.Peek()
	if v == nil || a.selKey.Peek() == "" {
		return
	}
	if v.TTL > 0 {
		a.ttlInput.Set(strconv.FormatInt(v.TTL, 10))
	} else {
		a.ttlInput.Set("")
	}
	a.ttlOpen.Set(true)
}

func (a *App) applyTTL() {
	key := a.selKey.Peek()
	v := a.val.Peek()
	if key == "" || v == nil {
		return
	}
	secs, err := strconv.ParseInt(strings.TrimSpace(a.ttlInput.Peek()), 10, 64)
	if err != nil || secs <= 0 {
		a.c.Toast("Enter a number of seconds greater than 0")
		return
	}
	a.ttlOpen.Set(false)
	scope := a.curScope
	a.write(fmt.Sprintf("Expiry set: %s", fmtTTL(secs)), nil, func(ctx context.Context, conn *redisx.Conn) error {
		return conn.Expire(ctx, scope, key, secs)
	})
}

func (a *App) persistKey() {
	key := a.selKey.Peek()
	if key == "" {
		return
	}
	a.ttlOpen.Set(false)
	scope := a.curScope
	a.write("Expiry removed", nil, func(ctx context.Context, conn *redisx.Conn) error {
		return conn.Persist(ctx, scope, key)
	})
}
