package app

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"godis/internal/redisx"
	"godis/internal/tree"
)

// runSession runs fn off the UI thread against the current session's
// connection, bounded by timeout (or the session context when timeout <= 0),
// and calls onDone on the UI thread only if generation gen is still current.
// All one-shot Redis operations go through here so no call can forget the
// generation check or leak work from a connection that was switched away.
func runSession[T any](a *App, gen int, timeout time.Duration,
	fn func(context.Context, *redisx.Conn) (T, error),
	onDone func(T, error)) {
	if a.conn == nil || a.sessionCtx == nil || a.c == nil {
		return
	}
	ctx, conn, c := a.sessionCtx, a.conn, a.c
	go func() {
		rctx := ctx
		if timeout > 0 {
			var cancel context.CancelFunc
			rctx, cancel = context.WithTimeout(ctx, timeout)
			defer cancel()
		}
		v, err := fn(rctx, conn)
		c.Post(func() {
			if gen != a.activeGen {
				return
			}
			onDone(v, err)
		})
	}()
}

func (a *App) activate(p redisx.Profile) {
	// A click on another connection interrupts the attempt in flight:
	// disconnect bumps activeGen, so the late answer of the old one is
	// dropped (and its socket closed) when it arrives.
	a.disconnect()
	a.concurrency = p.Concurrency
	a.activeID.Set(p.ID)
	a.connecting.Set(true)
	a.connErr.Set("")
	gen := a.activeGen
	c := a.c
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		conn, err := redisx.Connect(ctx, p)
		c.Post(func() {
			if gen != a.activeGen {
				if conn != nil {
					conn.Close()
				}
				return
			}
			if err != nil {
				a.connecting.Set(false)
				a.connErr.Set(err.Error())
				return
			}
			a.startSession(conn)
		})
	}()
}

func (a *App) retryConnect() {
	id := a.activeID.Peek()
	if id == "" {
		return
	}
	for _, p := range a.profiles.Peek() {
		if p.ID == id {
			a.activate(p)
			return
		}
	}
}

// cancelConnect leaves the connection-failure card and returns to the
// launcher, so the saved connections are reachable again without editing
// or retrying the failed profile. A connect attempt still in flight is
// dropped by disconnect bumping activeGen.
func (a *App) cancelConnect() {
	a.disconnect()
}

// disconnect closes the session and clears what the window showed of it.
func (a *App) disconnect() {
	a.activeGen++
	if a.sessionCancel != nil {
		a.sessionCancel()
		a.sessionCancel = nil
	}
	if a.loader != nil {
		a.loader.Close()
		a.loader = nil
	}
	a.loaderCancel = nil
	if a.conn != nil {
		_ = a.conn.Close()
		a.conn = nil
	}
	a.connected.Set(false)
	a.connecting.Set(false)
	a.writable.Set(false)
	a.connErr.Set("")
	a.loadErr.Set("")
	a.activeID.Set("")
	a.nameLabel.Set("")
	a.modeLabel.Set("")
	a.addrLabel.Set("")
	a.serverLabel.Set("")
	a.progress.Set(tree.Progress{})
	a.totalKeys.Set(0)
	a.scopeByID = map[string]redisx.Scope{}
	a.nodes = map[string]*TreeNode{}
	a.rootNodes = nil
	a.roots.Set([]*TreeNode{})
	a.open.Clear()
	a.selNode.Set("")
	a.selKey.Set("")
	a.keysSeq++
	a.clearKeys()
	a.keysLoading.Set(false)
	a.keysErr.Set("")
	a.keysTitle.Set("")
	a.keysPrefix.Set("")
	a.abortKeyScan()
	a.clearScanWarn()
	a.filter.Set("")
	a.searchMode.Set(redisx.SearchLiteral)
	a.typeFilter.Set("")
	a.keysLimit = a.pageSize
	a.queue.Set(tree.QueueInfo{})
	a.queueOpen.Set(false)
	a.concFlow.Set(0)
	a.clearMultiSelection()
	a.reconnecting.Set(false)
	a.resetConsole()
	a.clearValue()
	a.envTag.Set("local")
	a.formatter.Set("raw")
	a.fmtKey = ""
	a.entryFilter.Set("")
	a.entryLoaded.Set(10)
	if a.filterTimer != nil {
		a.filterTimer.Stop()
		a.filterTimer = nil
	}
	a.entryOpen.Set(false)
	a.keyMenuOpen.Set(false)
	if a.dbMenuSignal != nil {
		a.dbMenuSignal.Set(false)
		a.dbMenuSignal = nil
	}
	a.connSwitchOpen.Set(false)
	a.connMenu.Set("")
	a.connMenuOpen.Set(false)
	a.monitorOpen.Set(false)
	a.moreOpen.Set(false)
	a.copyDone.Set(false)
	a.focusEditor = nil
	a.focusConsole = nil
	a.focusFilter = nil
	a.filterNodes = nil
	a.filterByID = map[string]*TreeNode{}
	a.consoleOpen.Set(false)
	a.stats.Set(serverStats{})
}

// startSession wires a fresh connection into the window and starts the
// layered loader.
func (a *App) startSession(conn *redisx.Conn) {
	a.activeGen++
	gen := a.activeGen
	p := conn.Profile()
	a.conn = conn
	a.mode = conn.Mode()
	a.autoDepth = p.AutoDepth
	a.sep = p.Separator
	a.concurrency = p.Concurrency
	a.sessionCtx, a.sessionCancel = context.WithCancel(context.Background())

	a.nameLabel.Set(p.Name)
	a.modeLabel.Set(modeBadge(conn))
	a.addrLabel.Set(strings.Join(p.Addrs, ", "))
	a.serverLabel.Set("Redis " + conn.Info().Version)
	a.envTag.Set(envOf(p))
	a.stats.Set(serverStats{Version: conn.Info().Version})
	a.monitorOpen.Set(false)
	a.queueOpen.Set(false)
	a.consoleOpen.Set(false)
	a.keyMenuOpen.Set(false)
	a.entryOpen.Set(false)
	a.moreOpen.Set(false)
	a.copyDone.Set(false)
	a.filterNodes = nil
	a.filterByID = map[string]*TreeNode{}
	a.entryFilter.Set("")
	a.entryLoaded.Set(10)
	a.formatter.Set("raw")
	a.fmtKey = ""
	a.writable.Set(false)
	a.connErr.Set("")
	a.loadErr.Set("")
	a.connecting.Set(false)
	a.connected.Set(true)
	a.reconnecting.Set(false)
	a.clearMultiSelection()

	a.nodes = map[string]*TreeNode{}
	a.rootNodes = nil
	a.scopeByID = map[string]redisx.Scope{}
	a.roots.Set([]*TreeNode{})
	a.open.Clear()
	a.selNode.Set("")
	a.selKey.Set("")
	a.keysSeq++
	a.clearKeys()
	a.keysTitle.Set("")
	a.keysPrefix.Set("")
	a.abortKeyScan()
	a.clearScanWarn()
	a.filter.Set("")
	a.searchMode.Set(redisx.SearchLiteral)
	a.typeFilter.Set("")
	a.keysLimit = a.pageSize
	a.queue.Set(tree.QueueInfo{})
	a.queueOpen.Set(false)
	a.resetConsole()
	a.loadConsoleHistory(p.ID)
	a.clearValue()
	a.totalKeys.Set(0)
	a.progress.Set(tree.Progress{})
	conc := a.concurrency
	if conc <= 0 {
		conc = p.Concurrency
	}
	a.concFlow.Set(float64(concOf(conc)))

	a.startLoader(gen)
	go a.heartbeatLoop(a.sessionCtx, gen, conn, a.heartbeatInterval())
	a.refreshStats()
}

// concOf keeps a concurrency in the loader's range.
func concOf(v int) int {
	if v < 1 {
		return 1
	}
	if v > redisx.MaxConcurrency {
		return redisx.MaxConcurrency
	}
	return v
}

func modeBadge(c *redisx.Conn) string {
	info := c.Info()
	switch c.Mode() {
	case redisx.ModeCluster:
		if info.Masters > 0 {
			return fmt.Sprintf("Cluster · %d shards", info.Masters)
		}
		return "Cluster"
	case redisx.ModeSentinel:
		if mn := c.Profile().MasterName; mn != "" {
			return "Sentinel · " + mn
		}
		return "Sentinel"
	default:
		if info.Role == "slave" || info.Role == "replica" {
			return "Standalone · replica"
		}
		return "Standalone"
	}
}

// startLoader runs the layered key-space loader for the current session.
// gen is the session generation its events belong to.
func (a *App) startLoader(gen int) {
	conn := a.conn
	if conn == nil {
		return
	}
	lctx, lcancel := context.WithCancel(a.sessionCtx)
	a.loaderCancel = lcancel
	p := conn.Profile()

	// The loader calls Scopes and Scan from its goroutines; the scopes it
	// listed there are looked up under this lock.
	var mu sync.Mutex
	lookup := map[string]redisx.Scope{}
	src := tree.Source{
		Scopes: func(ctx context.Context) ([]tree.Scope, error) {
			ss, err := conn.Scopes(ctx)
			if err != nil {
				return nil, err
			}
			mu.Lock()
			for _, s := range ss {
				lookup[s.ID] = s
			}
			mu.Unlock()
			out := make([]tree.Scope, 0, len(ss))
			for _, s := range ss {
				out = append(out, tree.Scope{ID: s.ID, Label: s.Label, Kind: tree.ScopeKind(s.Kind), DB: s.DB, Addr: s.Addr, Count: s.Count})
			}
			return out, nil
		},
		Scan: func(ctx context.Context, scopeID, pattern string, cursor uint64, count int64) ([]string, uint64, error) {
			mu.Lock()
			sc, ok := lookup[scopeID]
			mu.Unlock()
			if !ok {
				return nil, 0, fmt.Errorf("unknown scope %q", scopeID)
			}
			return conn.Scan(ctx, sc, pattern, cursor, count)
		},
	}
	conc := a.concurrency
	if conc <= 0 {
		conc = p.Concurrency
	}
	cfg := tree.Config{
		Separator:   p.Separator,
		Concurrency: conc,
		AutoDepth:   p.AutoDepth,
		ScanCount:   int64(redisx.NormalizeScanCount(p.ScanCount)),
	}
	c := a.c
	var ld *tree.Loader
	ld = tree.NewLoader(cfg, src, func(ev tree.Event) {
		c.Post(func() {
			if gen != a.activeGen || a.loader != ld {
				return
			}
			a.applyEvent(ev)
		})
	})
	a.loader = ld
	go func() {
		if err := ld.Start(lctx); err != nil {
			c.Post(func() {
				if gen != a.activeGen || a.loader != ld {
					return
				}
				a.loadErr.Set(err.Error())
			})
		}
	}()
}

// refreshTree reloads the key space from scratch.
func (a *App) refreshTree() {
	if a.conn == nil {
		return
	}
	if a.loaderCancel != nil {
		a.loaderCancel()
	}
	if a.loader != nil {
		a.loader.Close()
		a.loader = nil
	}
	a.nodes = map[string]*TreeNode{}
	a.rootNodes = nil
	a.roots.Set([]*TreeNode{})
	a.open.Clear()
	a.selNode.Set("")
	a.selKey.Set("")
	a.clearMultiSelection()
	a.keysSeq++
	a.clearKeys()
	a.keysLoading.Set(false)
	a.keysErr.Set("")
	a.keysTitle.Set("")
	a.keysPrefix.Set("")
	a.abortKeyScan()
	a.clearScanWarn()
	a.filter.Set("")
	a.searchMode.Set(redisx.SearchLiteral)
	a.typeFilter.Set("")
	a.keysLimit = a.pageSize
	a.clearValue()
	a.progress.Set(tree.Progress{})
	a.loadErr.Set("")
	gen := a.activeGen
	a.startLoader(gen)
}

// setWritable opens or closes writes on the live connection.
func (a *App) setWritable(on bool) {
	if a.conn == nil {
		return
	}
	a.conn.SetReadOnly(!on)
	a.writable.Set(on)
	if a.c != nil {
		if on {
			a.c.Toast("Writable mode enabled")
		} else {
			a.c.Toast("Switched to read-only mode")
		}
	}
}
