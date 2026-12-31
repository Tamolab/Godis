package app

import (
	"context"
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"

	"godis/internal/redisx"
	"godis/internal/tree"
)

func (a *App) clearValue() {
	a.valSeq++
	a.valScroll.ScrollTo(0, 0)
	a.val.Set(nil)
	a.valVersion.Set(a.valVersion.Peek() + 1)
	a.valErr.Set("")
	a.valLoading.Set(false)
	a.curKey = ""
}

func (a *App) loadValue(key string) {
	conn := a.conn
	if conn == nil || a.sessionCtx == nil {
		return
	}
	a.valSeq++
	seq := a.valSeq
	if a.curKey != key {
		// Another key starts at the top; a reload of the same key keeps
		// its place through valScroll.
		a.valScroll.ScrollTo(0, 0)
	}
	a.curKey = key
	scope, ctx, c := a.curScope, a.sessionCtx, a.c
	a.valLoading.Set(true)
	a.valErr.Set("")
	go func() {
		vctx, cancel := context.WithTimeout(ctx, 12*time.Second)
		defer cancel()
		kv, err := conn.GetValue(vctx, scope, key)
		c.Post(func() {
			if seq != a.valSeq || a.conn != conn {
				return
			}
			a.valLoading.Set(false)
			if err != nil {
				a.valErr.Set(friendlyErr(err))
				a.val.Set(nil)
				a.valVersion.Set(a.valVersion.Peek() + 1)
				return
			}
			a.valErr.Set("")
			if kv.Key != a.fmtKey {
				a.fmtKey = kv.Key
				mode := "raw"
				if kv.Type == "string" {
					mode = detectFormat(kv.Str)
				}
				a.formatter.Set(mode)
				a.entryFilter.Set("")
				a.entryLoaded.Set(10)
			}
			if kv.Type == "string" {
				a.strDraft.Set(formatStringValue(kv.Str, a.formatter.Peek()))
			} else {
				a.strDraft.Set("")
			}
			a.formA.Set("")
			a.formB.Set("")
			a.formC.Set("")
			a.focusEditor = nil
			a.val.Set(kv)
			a.valVersion.Set(a.valVersion.Peek() + 1)
			// The tree leaf, when it is on screen, now knows its type.
			if n := a.nodes[tree.NodeID(scope.ID, key)]; n != nil && n.isKey {
				n.keyType.Set(kv.Type)
			}
		})
	}()
}

func (a *App) reloadValue() {
	if key := a.selKey.Peek(); key != "" {
		a.loadValue(key)
	}
}

// maxStringEdit is the largest string the value pane loads whole for
// editing: a text area lays out its whole text on every change, so past
// a megabyte each keystroke would stall, and the value is better read
// with the console or an export.
const maxStringEdit = 1 << 20

// loadFullString fetches the rest of a string value that GetValue cut at
// ValueBytes, so it can be read and edited whole.
func (a *App) loadFullString() {
	v := a.val.Peek()
	if v == nil || v.Type != "string" || !v.Truncated {
		return
	}
	c := a.c
	if v.Size > maxStringEdit {
		c.AddToast(ui.Toast{Type: "error", Title: "Value too large", Description: fmt.Sprintf("%s in total, over the %s limit; not loaded here. Use the command console or export to inspect it.", formatBytes(v.Size), formatBytes(maxStringEdit))})
		return
	}
	if a.conn == nil || a.sessionCtx == nil {
		return
	}
	conn, scope, ctx := a.conn, a.curScope, a.sessionCtx
	key, seq := v.Key, a.valSeq
	a.valLoading.Set(true)
	go func() {
		fctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		full, err := conn.GetString(fctx, scope, key)
		c.Post(func() {
			if seq != a.valSeq || a.conn != conn {
				return
			}
			a.valLoading.Set(false)
			if err != nil {
				c.AddToast(ui.Toast{Type: "error", Title: "Failed to load full value", Description: friendlyErr(err)})
				return
			}
			cur := a.val.Peek()
			if cur == nil || cur.Key != key {
				return
			}
			nv := *cur
			nv.Str = full
			nv.Size = int64(len(full))
			nv.Truncated = false
			a.strDraft.Set(formatStringValue(full, a.formatter.Peek()))
			a.val.Set(&nv)
			a.valVersion.Set(a.valVersion.Peek() + 1)
		})
	}()
}

// write runs a write off the main thread and reports it: a toast on
// failure, ok on success followed by onOK or a value reload.
func (a *App) write(ok string, onOK func(), fn func(ctx context.Context, conn *redisx.Conn) error) {
	runSession(a, a.activeGen, 10*time.Second,
		func(ctx context.Context, conn *redisx.Conn) (struct{}, error) {
			return struct{}{}, fn(ctx, conn)
		},
		func(_ struct{}, err error) {
			if err != nil {
				a.c.AddToast(ui.Toast{Type: "error", Title: "Operation failed", Description: friendlyErr(err)})
				return
			}
			if ok != "" {
				a.c.Toast(ok)
			}
			if onOK != nil {
				onOK()
			} else {
				a.reloadValue()
			}
		})
}

// ---------------------------------------------------------------------------
// value edits
