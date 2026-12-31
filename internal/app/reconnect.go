package app

import (
	"context"
	"time"

	"godis/internal/redisx"
)

// ---------------------------------------------------------------------------
// tree events

func (a *App) heartbeatInterval() time.Duration {
	if a.heartbeat > 0 {
		return a.heartbeat
	}
	return 5 * time.Second
}

// heartbeatLoop pings the server; when it stops answering, the session
// moves into reconnecting.
func (a *App) heartbeatLoop(ctx context.Context, gen int, conn *redisx.Conn, iv time.Duration) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(iv):
		}
		pctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		err := conn.Ping(pctx)
		cancel()
		if err == nil {
			continue
		}
		if ctx.Err() != nil {
			return
		}
		a.reconnect(ctx, gen, conn)
		return
	}
}

// reconnect retries the connection with a growing delay until the server
// is back (then the session restarts with a fresh loader) or the session
// ends (disconnect, another profile).
func (a *App) reconnect(ctx context.Context, gen int, old *redisx.Conn) {
	c := a.c
	profile := old.Profile()
	c.Post(func() {
		if gen != a.activeGen {
			return
		}
		a.reconnecting.Set(true)
	})
	delay := 400 * time.Millisecond
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		if delay < 3*time.Second {
			delay += 400 * time.Millisecond
			if delay > 3*time.Second {
				delay = 3 * time.Second
			}
		}
		actx, cancel := context.WithTimeout(ctx, 6*time.Second)
		nc, err := redisx.Connect(actx, profile)
		cancel()
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			continue
		}
		c.Post(func() {
			if gen != a.activeGen {
				_ = nc.Close()
				return
			}
			if a.loaderCancel != nil {
				a.loaderCancel()
				a.loaderCancel = nil
			}
			if a.loader != nil {
				a.loader.Close()
				a.loader = nil
			}
			if a.sessionCancel != nil {
				a.sessionCancel()
				a.sessionCancel = nil
			}
			if a.conn != nil {
				_ = a.conn.Close()
				a.conn = nil
			}
			a.startSession(nc)
			a.c.Toast("Connection restored; keyspace reloaded")
		})
		return
	}
}

// applyConcurrency makes a new worker limit live and remembers it on the
// active profile.
func (a *App) applyConcurrency(v int) {
	if v < 1 {
		v = 1
	}
	if v > redisx.MaxConcurrency {
		v = redisx.MaxConcurrency
	}
	a.concurrency = v
	if a.loader != nil && a.loader.Concurrency() != v {
		a.loader.SetConcurrency(v)
	}
	id := a.activeID.Peek()
	ps := append([]redisx.Profile(nil), a.profiles.Peek()...)
	changed := false
	for i := range ps {
		if ps[i].ID == id && ps[i].Concurrency != v {
			ps[i].Concurrency = v
			changed = true
		}
	}
	if changed {
		a.profiles.Set(ps)
		a.schedulePersist()
	}
}

// concPersistDelay is how long a concurrency change waits for another
// before the profiles are written: dragging the stepper changes it many
// times a second, and each save touches the file and the secret store.
const concPersistDelay = 400 * time.Millisecond

// schedulePersist saves the profiles once the user stops changing the
// concurrency, replacing any save still waiting.
func (a *App) schedulePersist() {
	if a.concTimer != nil {
		a.concTimer.Stop()
	}
	c := a.c
	if c == nil {
		a.persist()
		return
	}
	a.concTimer = time.AfterFunc(concPersistDelay, func() { c.Post(a.persist) })
}
