package app

import (
	"context"
	"strings"
	"time"

	"godis/internal/redisx"
)

// ---------------------------------------------------------------------------
// new key

func (a *App) openNewKey() {
	sc, ok := a.scopeByID[a.curScope.ID]
	if !ok {
		for _, n := range a.rootNodes {
			if s, found := a.scopeByID[n.scopeID]; found {
				sc, ok = s, true
				break
			}
		}
	}
	if !ok {
		return
	}
	a.newKeyScope = sc
	a.newKeyErr.Set("")
	a.newKeyOpen.Set(true)
}

func (a *App) createKey(spec redisx.CreateSpec) {
	if a.conn == nil {
		return
	}
	scope := a.newKeyScope
	runSession(a, a.activeGen, 10*time.Second,
		func(ctx context.Context, conn *redisx.Conn) (struct{}, error) {
			return struct{}{}, conn.Create(ctx, scope, spec)
		},
		func(_ struct{}, err error) {
			if err != nil {
				a.newKeyErr.Set(friendlyErr(err))
				return
			}
			a.newKeyOpen.Set(false)
			a.c.Toast("Created key " + short(spec.Key))
			if a.loader != nil {
				a.loader.AddKey(scope.ID, spec.Key)
			}
			if a.curScope.ID == scope.ID {
				pref := a.keysPrefix.Peek()
				if !strings.HasPrefix(spec.Key, pref) {
					// The new key lies outside the current namespace list;
					// widen the list so it is visible right away.
					pref = ""
					a.keysPrefix.Set(pref)
				}
				a.loadKeys(a.curScope, pref)
				a.selKey.Set(spec.Key)
			}
		})
}
