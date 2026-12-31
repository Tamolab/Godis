package redisx

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"

	redis "github.com/redis/go-redis/v9"

	"godis/internal/glob"
)

// KeyScanWarnKeys is how many keys one KeyScan inspects before it reports
// the scan as large and caps the keys it keeps for deduplication.
const KeyScanWarnKeys = 100000

// keyScanPattern builds the SCAN MATCH pattern and optional client-side
// regular expression for a key-list search. Literal and Glob filters are
// pushed down to MATCH; Regex filters on the client.
func keyScanPattern(prefix, query, mode string) (pattern string, re *regexp.Regexp, err error) {
	q := strings.TrimSpace(query)
	switch mode {
	case SearchGlob:
		if q != "" {
			if prefix != "" {
				pattern = glob.Escape(prefix) + q
			} else {
				pattern = q
			}
		} else {
			pattern = glob.Escape(prefix) + "*"
		}
	case SearchRegex:
		pattern = glob.Escape(prefix) + "*"
		if q != "" {
			re, err = regexp.Compile("(?i)" + q)
			if err != nil {
				return "", nil, fmt.Errorf("invalid regular expression: %w", err)
			}
		}
	default: // literal: substring anywhere in the key; prefix is enforced below
		if q != "" {
			pattern = "*" + ciGlob(q) + "*"
		} else {
			pattern = glob.Escape(prefix) + "*"
		}
	}
	return pattern, re, nil
}

// KeyScan pages through the keys of one scope without restarting the
// SCAN from cursor 0 on every page: the cursor, the dedupe set and the
// buffered keys live in the scan, so "load more" continues where the
// last page stopped. One KeyScan serves one filter/type combination;
// create a new one when the selection or filter changes.
//
// Like the tree loader, a KeyScan keeps its dedupe set bounded: past
// KeyScanWarnKeys inspected keys it stops storing new keys (so the same
// key may be returned twice), reports the scan through OnWarn and lets
// the caller Abort it.
type KeyScan struct {
	run sync.Mutex // serializes Next calls
	mu  sync.Mutex // guards the state below

	cl         *redis.Client
	prefix     string
	typ        string
	pattern    string
	re         *regexp.Regexp
	serverType bool
	count      int64 // SCAN COUNT hint of one call
	warnKeys   int   // override of KeyScanWarnKeys for tests
	onWarn     func(scanned int)

	cursor   uint64
	done     bool
	aborted  bool
	overflow bool
	scanned  int
	warnNext int // inspected-key count that triggers the next warning
	warned   bool
	seen     map[string]struct{}
	pending  []string           // matched keys not returned yet
	cancel   context.CancelFunc // cancels the SCAN in flight
}

// NewKeyScan prepares a resumable key scan for one scope. The scope's
// interactive client is used, never the loader's scan pool.
func (c *Conn) NewKeyScan(scope Scope, prefix, query, typ, mode string) (*KeyScan, error) {
	cl, err := c.scanClient(scope)
	if err != nil {
		return nil, err
	}
	pattern, re, err := keyScanPattern(prefix, query, mode)
	if err != nil {
		return nil, err
	}
	return &KeyScan{
		cl:         cl,
		prefix:     prefix,
		typ:        typ,
		pattern:    pattern,
		re:         re,
		serverType: typ != "" && c.supportsScanType(),
		count:      int64(NormalizeScanCount(c.profile.ScanCount)),
		seen:       map[string]struct{}{},
	}, nil
}

// OnWarn installs the callback that reports a large scan: it is called
// with the number of keys inspected so far once the scan crosses the
// warning threshold. It runs on the goroutine calling Next, outside the
// scan's lock, so it may call Abort. Call OnWarn before Next.
func (s *KeyScan) OnWarn(fn func(scanned int)) {
	s.mu.Lock()
	s.onWarn = fn
	s.mu.Unlock()
}

// Abort stops the scan: the SCAN in flight is cancelled at once and the
// following Next calls return no keys.
func (s *KeyScan) Abort() {
	s.mu.Lock()
	s.aborted = true
	cancel := s.cancel
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// Aborted reports whether Abort was called.
func (s *KeyScan) Aborted() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.aborted
}

// Overflow reports whether the dedupe set hit its cap: this scan may
// return the same key more than once, so callers that show a single list
// must dedupe.
func (s *KeyScan) Overflow() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.overflow
}

// Scanned reports how many keys the server has returned so far.
func (s *KeyScan) Scanned() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.scanned
}

func (s *KeyScan) warnEvery() int {
	if s.warnKeys > 0 {
		return s.warnKeys
	}
	return KeyScanWarnKeys
}

func (s *KeyScan) isAborted() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.aborted
}

// Next returns up to limit keys not returned before, continuing the SCAN
// from the stored cursor. more reports whether keys are still left (in
// the buffer or unscanned). Type and TTL are fetched in one pipeline for
// just the keys of this page.
func (s *KeyScan) Next(ctx context.Context, limit int) ([]KeySummary, bool, error) {
	if limit <= 0 {
		limit = 1
	}
	s.run.Lock()
	defer s.run.Unlock()

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	s.mu.Lock()
	s.cancel = cancel
	if s.warned {
		// Re-arm for the next page: a scan that was kept going warns
		// again once it has walked another threshold of keys.
		s.warned = false
		s.warnNext = s.scanned + s.warnEvery()
	}
	if s.warnNext <= 0 {
		s.warnNext = s.scanned + s.warnEvery()
	}
	if s.aborted {
		s.cancel = nil
		s.mu.Unlock()
		return []KeySummary{}, false, nil
	}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.cancel = nil
		s.mu.Unlock()
	}()

	warnAt := 0
	for {
		s.mu.Lock()
		enough := len(s.pending) >= limit || s.done
		aborted := s.aborted
		cursor := s.cursor
		warnNext := s.warnNext
		s.mu.Unlock()
		if enough || aborted {
			break
		}

		var (
			keys []string
			next uint64
			err  error
		)
		if s.serverType {
			keys, next, err = s.cl.ScanType(runCtx, cursor, s.pattern, s.count, s.typ).Result()
		} else {
			keys, next, err = s.cl.Scan(runCtx, cursor, s.pattern, s.count).Result()
		}
		if err != nil {
			if s.isAborted() {
				break
			}
			return nil, false, err
		}

		s.mu.Lock()
		for _, k := range keys {
			s.scanned++
			if warnAt == 0 && !s.warned && s.scanned >= warnNext {
				s.warned = true
				warnAt = s.scanned
			}
			if s.prefix != "" && !strings.HasPrefix(k, s.prefix) {
				continue
			}
			if s.re != nil && !s.re.MatchString(k) {
				continue
			}
			if _, dup := s.seen[k]; dup {
				continue
			}
			if len(s.seen) < s.warnEvery() {
				s.seen[k] = struct{}{}
			} else {
				// Past the cap the key is not remembered: SCAN may return
				// it again and callers dedupe what they show.
				s.overflow = true
			}
			s.pending = append(s.pending, k)
		}
		s.cursor = next
		if next == 0 {
			s.done = true
		}
		fn := s.onWarn
		s.mu.Unlock()

		if warnAt > 0 {
			at := warnAt
			warnAt = 0
			if fn != nil {
				fn(at)
			}
		}
		if next == 0 {
			break
		}
	}

	s.mu.Lock()
	if s.aborted {
		s.mu.Unlock()
		return []KeySummary{}, false, nil
	}
	sort.Strings(s.pending)
	n := min(limit, len(s.pending))
	batch := append([]string(nil), s.pending[:n]...)
	s.pending = s.pending[n:]
	more := !s.done || len(s.pending) > 0
	s.mu.Unlock()
	if len(batch) == 0 {
		return []KeySummary{}, false, nil
	}

	pipe := s.cl.Pipeline()
	typeCmds := make([]*redis.StatusCmd, len(batch))
	ttlCmds := make([]*redis.DurationCmd, len(batch))
	for i, k := range batch {
		typeCmds[i] = pipe.Type(runCtx, k)
		ttlCmds[i] = pipe.TTL(runCtx, k)
	}
	if _, err := pipe.Exec(runCtx); err != nil && !errors.Is(err, redis.Nil) {
		if s.isAborted() {
			return []KeySummary{}, false, nil
		}
		// Put the batch back so a retry does not lose these keys.
		s.mu.Lock()
		s.pending = append(batch, s.pending...)
		s.mu.Unlock()
		return nil, false, err
	}
	out := make([]KeySummary, 0, len(batch))
	for i, k := range batch {
		t := typeCmds[i].Val()
		if t == "none" || (s.typ != "" && t != s.typ) {
			continue
		}
		out = append(out, KeySummary{Key: k, Type: t, TTL: ttlSeconds(ttlCmds[i].Val())})
	}
	return out, more, nil
}
