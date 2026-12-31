package redisx

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	redis "github.com/redis/go-redis/v9"
)

// respFake is a tiny RESP server holding string keys with expiries. It
// exists so the write paths that care about TTLs can be tested without a
// redis-server binary; it speaks only the commands those paths use.
type respFake struct {
	mu      sync.Mutex
	ln      net.Listener
	vals    map[string]string
	exp     map[string]time.Time
	version string
	keepTTL bool // a SET carried KEEPTTL
	// databases is what CONFIG GET databases reports; 0 makes CONFIG fail
	// like a server that forbids it.
	databases int
	types     map[string]string // key type; missing means "string"
	lists     map[string][]string
	lastScan  []string // arguments of the last SCAN, for pushdown tests
}

func startRESPFake(t *testing.T, version string) *respFake {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &respFake{ln: ln, vals: map[string]string{}, exp: map[string]time.Time{}, version: version, types: map[string]string{}, lists: map[string][]string{}}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go f.serve(c)
		}
	}()
	t.Cleanup(func() { _ = ln.Close() })
	return f
}

func (f *respFake) addr() string { return f.ln.Addr().String() }

func (f *respFake) serve(c net.Conn) {
	defer c.Close()
	r := bufio.NewReader(c)
	w := bufio.NewWriter(c)
	for {
		args, err := readRESPArray(r)
		if err != nil {
			return
		}
		f.handle(w, args)
		if err := w.Flush(); err != nil {
			return
		}
	}
}

func readRESPArray(r *bufio.Reader) ([]string, error) {
	line, err := r.ReadString('\n')
	if err != nil {
		return nil, err
	}
	line = strings.TrimRight(line, "\r\n")
	if !strings.HasPrefix(line, "*") {
		return nil, fmt.Errorf("bad array header %q", line)
	}
	n, err := strconv.Atoi(line[1:])
	if err != nil {
		return nil, err
	}
	args := make([]string, 0, n)
	for i := 0; i < n; i++ {
		h, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		h = strings.TrimRight(h, "\r\n")
		if !strings.HasPrefix(h, "$") {
			return nil, fmt.Errorf("bad bulk header %q", h)
		}
		size, err := strconv.Atoi(h[1:])
		if err != nil {
			return nil, err
		}
		buf := make([]byte, size+2)
		if _, err := io.ReadFull(r, buf); err != nil {
			return nil, err
		}
		args = append(args, string(buf[:size]))
	}
	return args, nil
}

func writeSimple(w *bufio.Writer, s string) { fmt.Fprintf(w, "+%s\r\n", s) }
func writeErr(w *bufio.Writer, s string)    { fmt.Fprintf(w, "-ERR %s\r\n", s) }
func writeInt(w *bufio.Writer, n int64)     { fmt.Fprintf(w, ":%d\r\n", n) }
func writeBulk(w *bufio.Writer, s string)   { fmt.Fprintf(w, "$%d\r\n%s\r\n", len(s), s) }
func writeNull(w *bufio.Writer)             { fmt.Fprint(w, "$-1\r\n") }

// liveLocked drops key when its expiry passed and reports whether it is
// there.
func (f *respFake) liveLocked(key string, now time.Time) (string, bool) {
	v, ok := f.vals[key]
	if !ok {
		return "", false
	}
	if exp, has := f.exp[key]; has && !now.Before(exp) {
		delete(f.vals, key)
		delete(f.exp, key)
		return "", false
	}
	return v, true
}

func (f *respFake) handle(w *bufio.Writer, args []string) {
	if len(args) == 0 {
		writeErr(w, "empty command")
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	now := time.Now()
	switch strings.ToUpper(args[0]) {
	case "PING":
		writeSimple(w, "PONG")
	case "CLIENT", "SELECT", "QUIT":
		writeSimple(w, "OK")
	case "INFO":
		info := "redis_version:" + f.version + "\r\nrole:master\r\n"
		if len(args) > 1 && strings.EqualFold(args[1], "keyspace") {
			var live, expires int
			live += len(f.lists)
			for k := range f.vals {
				if _, ok := f.liveLocked(k, now); ok {
					live++
					if _, has := f.exp[k]; has {
						expires++
					}
				}
			}
			info = ""
			if live > 0 {
				info = fmt.Sprintf("db0:keys=%d,expires=%d,avg_ttl=0\r\n", live, expires)
			}
		}
		writeBulk(w, info)
	case "CONFIG":
		if len(args) >= 3 && strings.EqualFold(args[1], "GET") && strings.EqualFold(args[2], "databases") && f.databases > 0 {
			fmt.Fprint(w, "*2\r\n")
			writeBulk(w, "databases")
			writeBulk(w, strconv.Itoa(f.databases))
		} else {
			writeErr(w, "unknown config")
		}
	case "SCAN":
		f.lastScan = append([]string(nil), args[1:]...)
		cursor, _ := strconv.Atoi(args[1])
		match := "*"
		typ := ""
		for i := 2; i < len(args); i++ {
			switch strings.ToUpper(args[i]) {
			case "MATCH":
				if i+1 < len(args) {
					match = args[i+1]
					i++
				}
			case "TYPE":
				if i+1 < len(args) {
					typ = strings.ToLower(args[i+1])
					i++
				}
			case "COUNT":
				i++
			}
		}
		keys := make([]string, 0, len(f.vals)+len(f.lists))
		for k := range f.vals {
			if _, ok := f.liveLocked(k, now); !ok {
				continue
			}
			if !globMatch(match, k) {
				continue
			}
			if typ != "" && f.typeOfLocked(k) != typ {
				continue
			}
			keys = append(keys, k)
		}
		for k := range f.lists {
			if !globMatch(match, k) {
				continue
			}
			if typ != "" && f.typeOfLocked(k) != typ {
				continue
			}
			keys = append(keys, k)
		}
		sort.Strings(keys)
		next := 0
		if cursor == 0 && len(keys) > 0 {
			// One page holds everything; a non-zero cursor is never needed.
			next = 0
		}
		fmt.Fprintf(w, "*2\r\n:%d\r\n*%d\r\n", next, len(keys))
		for _, k := range keys {
			writeBulk(w, k)
		}
	case "SET":
		if len(args) < 3 {
			writeErr(w, "wrong number of arguments for 'set' command")
			return
		}
		key, val := args[1], args[2]
		f.liveLocked(key, now)
		oldExp, hadExp := f.exp[key]
		var (
			newExp time.Time
			setExp bool
		)
		for i := 3; i < len(args); i++ {
			switch strings.ToUpper(args[i]) {
			case "KEEPTTL":
				f.keepTTL = true
				if hadExp {
					newExp, setExp = oldExp, true
				}
			case "EX", "PX":
				if i+1 >= len(args) {
					continue
				}
				n, err := strconv.ParseInt(args[i+1], 10, 64)
				if err == nil {
					if strings.EqualFold(args[i], "EX") {
						newExp = now.Add(time.Duration(n) * time.Second)
					} else {
						newExp = now.Add(time.Duration(n) * time.Millisecond)
					}
					setExp = true
				}
				i++
			}
		}
		f.vals[key] = val
		if setExp {
			f.exp[key] = newExp
		} else {
			delete(f.exp, key)
		}
		writeSimple(w, "OK")
	case "GET":
		if v, ok := f.liveLocked(args[1], now); ok {
			writeBulk(w, v)
		} else {
			writeNull(w)
		}
	case "TYPE":
		if f.existsLocked(args[1], now) {
			writeSimple(w, f.typeOfLocked(args[1]))
		} else {
			writeSimple(w, "none")
		}
	case "LPUSH", "RPUSH":
		if len(args) < 3 {
			writeErr(w, "wrong number of arguments")
			return
		}
		key := args[1]
		for _, v := range args[2:] {
			if strings.EqualFold(args[0], "LPUSH") {
				f.lists[key] = append([]string{v}, f.lists[key]...)
			} else {
				f.lists[key] = append(f.lists[key], v)
			}
		}
		writeInt(w, int64(len(f.lists[key])))
	case "LLEN":
		writeInt(w, int64(len(f.lists[args[1]])))
	case "LINDEX":
		idx, _ := strconv.Atoi(args[2])
		l := f.lists[args[1]]
		if idx < 0 {
			idx += len(l)
		}
		if idx < 0 || idx >= len(l) {
			writeNull(w)
		} else {
			writeBulk(w, l[idx])
		}
	case "LSET":
		idx, _ := strconv.Atoi(args[2])
		l := f.lists[args[1]]
		if idx < 0 {
			idx += len(l)
		}
		if idx < 0 || idx >= len(l) {
			writeErr(w, "index out of range")
			return
		}
		l[idx] = args[3]
		writeSimple(w, "OK")
	case "LREM":
		count, _ := strconv.Atoi(args[2])
		val := args[3]
		l := f.lists[args[1]]
		var out []string
		removed := 0
		if count >= 0 {
			for _, x := range l {
				if x == val && (count == 0 || removed < count) {
					removed++
					continue
				}
				out = append(out, x)
			}
		} else {
			for i := len(l) - 1; i >= 0; i-- {
				if l[i] == val && removed < -count {
					removed++
					continue
				}
				out = append(out, l[i])
			}
			for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
				out[i], out[j] = out[j], out[i]
			}
		}
		if len(out) == 0 {
			delete(f.lists, args[1])
		} else {
			f.lists[args[1]] = out
		}
		writeInt(w, int64(removed))
	case "LPOP", "RPOP":
		l := f.lists[args[1]]
		if len(l) == 0 {
			writeNull(w)
			return
		}
		var v string
		if strings.EqualFold(args[0], "LPOP") {
			v, l = l[0], l[1:]
		} else {
			v, l = l[len(l)-1], l[:len(l)-1]
		}
		if len(l) == 0 {
			delete(f.lists, args[1])
		} else {
			f.lists[args[1]] = l
		}
		writeBulk(w, v)
	case "STRLEN":
		if v, ok := f.liveLocked(args[1], now); ok {
			writeInt(w, int64(len(v)))
		} else {
			writeInt(w, 0)
		}
	case "GETRANGE":
		v, ok := f.liveLocked(args[1], now)
		if !ok {
			writeBulk(w, "")
			return
		}
		start, _ := strconv.Atoi(args[2])
		end, _ := strconv.Atoi(args[3])
		if start < 0 {
			start = max(len(v)+start, 0)
		}
		if end < 0 {
			end = len(v) + end
		}
		if end >= len(v) {
			end = len(v) - 1
		}
		if start > end || start >= len(v) {
			writeBulk(w, "")
			return
		}
		writeBulk(w, v[start:end+1])
	case "TTL":
		key := args[1]
		if _, ok := f.liveLocked(key, now); !ok {
			writeInt(w, -2)
			return
		}
		exp, ok := f.exp[key]
		if !ok {
			writeInt(w, -1)
			return
		}
		sec := int64(exp.Sub(now) / time.Second)
		if sec < 0 {
			sec = 0
		}
		writeInt(w, sec)
	case "PTTL":
		key := args[1]
		if _, ok := f.liveLocked(key, now); !ok {
			writeInt(w, -2)
			return
		}
		exp, ok := f.exp[key]
		if !ok {
			writeInt(w, -1)
			return
		}
		ms := exp.Sub(now).Milliseconds()
		if ms < 0 {
			ms = 0
		}
		writeInt(w, ms)
	case "PEXPIRE":
		key := args[1]
		if _, ok := f.liveLocked(key, now); !ok {
			writeInt(w, 0)
			return
		}
		n, _ := strconv.ParseInt(args[2], 10, 64)
		f.exp[key] = now.Add(time.Duration(n) * time.Millisecond)
		writeInt(w, 1)
	case "PERSIST":
		key := args[1]
		if _, ok := f.liveLocked(key, now); !ok {
			writeInt(w, 0)
			return
		}
		if _, ok := f.exp[key]; !ok {
			writeInt(w, 0)
			return
		}
		delete(f.exp, key)
		writeInt(w, 1)
	case "EXISTS":
		var n int64
		for _, k := range args[1:] {
			if _, ok := f.liveLocked(k, now); ok {
				n++
			}
		}
		writeInt(w, n)
	case "DEL":
		var n int64
		for _, k := range args[1:] {
			if _, ok := f.liveLocked(k, now); ok {
				n++
				delete(f.vals, k)
				delete(f.exp, k)
			}
		}
		writeInt(w, n)
	default:
		writeErr(w, "unknown command '"+args[0]+"'")
	}
}

func (f *respFake) typeOfLocked(key string) string {
	if t, ok := f.types[key]; ok {
		return t
	}
	if _, ok := f.lists[key]; ok {
		return "list"
	}
	return "string"
}

func (f *respFake) existsLocked(key string, now time.Time) bool {
	if _, ok := f.liveLocked(key, now); ok {
		return true
	}
	_, ok := f.lists[key]
	return ok
}

// globMatch is a minimal Redis glob matcher: *, ?, [abc]/[aA] classes and
// backslash escapes.
func globMatch(pat, s string) bool {
	for len(pat) > 0 {
		switch pat[0] {
		case '*':
			for len(pat) > 0 && pat[0] == '*' {
				pat = pat[1:]
			}
			if pat == "" {
				return true
			}
			for i := 0; i <= len(s); i++ {
				if globMatch(pat, s[i:]) {
					return true
				}
			}
			return false
		case '?':
			if s == "" {
				return false
			}
			pat, s = pat[1:], s[1:]
		case '[':
			if s == "" {
				return false
			}
			end := strings.IndexByte(pat[1:], ']')
			if end < 0 {
				return false
			}
			class := pat[1 : 1+end]
			pat = pat[1+end+1:]
			neg := strings.HasPrefix(class, "^")
			if neg {
				class = class[1:]
			}
			hit := false
			for i := 0; i < len(class); i++ {
				if i+2 < len(class) && class[i+1] == '-' {
					if s[0] >= class[i] && s[0] <= class[i+2] {
						hit = true
					}
					i += 2
					continue
				}
				if class[i] == s[0] {
					hit = true
				}
			}
			if hit == neg {
				return false
			}
			s = s[1:]
		case '\\':
			pat = pat[1:]
			if pat == "" {
				return false
			}
			fallthrough
		default:
			if s == "" || pat[0] != s[0] {
				return false
			}
			pat, s = pat[1:], s[1:]
		}
	}
	return s == ""
}

// fakeConn wires a Conn straight to a fake server, skipping Connect (the
// fake does not resolve modes); info.Version is what the write paths read.
func fakeConn(t *testing.T, version string) (*Conn, *respFake, Scope) {
	t.Helper()
	f := startRESPFake(t, version)
	p := Profile{Name: "fake", Mode: ModeStandalone, Addrs: []string{f.addr()}}
	p.Normalize()
	c := &Conn{
		profile: p,
		mode:    ModeStandalone,
		rdb:     redis.NewClient(&redis.Options{Addr: f.addr()}),
		clients: map[string]*redis.Client{},
		info:    ServerInfo{Version: version},
	}
	c.SetReadOnly(false)
	t.Cleanup(func() { _ = c.Close() })
	return c, f, Scope{ID: "db0", Label: "db0", Kind: ScopeDB, DB: 0}
}

func TestSetStringKeepsTTL(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name        string
		version     string
		wantKeepTTL bool
	}{
		{"redis 7 uses KEEPTTL", "7.2.4", true},
		{"redis 5 falls back to PTTL + PEXPIRE", "5.0.14", false},
		{"unknown version takes the compatible path", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, f, scope := fakeConn(t, tc.version)
			if err := c.SetString(ctx, scope, "k", "v1"); err != nil {
				t.Fatalf("create: %v", err)
			}
			cl, err := c.scanClient(scope)
			if err != nil {
				t.Fatal(err)
			}
			if err := cl.PExpire(ctx, "k", time.Hour).Err(); err != nil {
				t.Fatal(err)
			}
			if err := c.SetString(ctx, scope, "k", "v2"); err != nil {
				t.Fatalf("edit: %v", err)
			}
			if got, err := cl.Get(ctx, "k").Result(); err != nil || got != "v2" {
				t.Fatalf("value after edit = %q, %v", got, err)
			}
			pttl, err := cl.PTTL(ctx, "k").Result()
			if err != nil {
				t.Fatal(err)
			}
			if pttl <= 0 || pttl > time.Hour {
				t.Errorf("TTL after edit = %v, want it kept (0 < ttl <= 1h)", pttl)
			}
			if f.keepTTL != tc.wantKeepTTL {
				t.Errorf("SET sent KEEPTTL = %v, want %v", f.keepTTL, tc.wantKeepTTL)
			}
			// A key without an expiry stays without one.
			if err := c.SetString(ctx, scope, "fresh", "x"); err != nil {
				t.Fatal(err)
			}
			if pttl, _ := cl.PTTL(ctx, "fresh").Result(); pttl != -1 {
				t.Errorf("fresh key PTTL = %v, want -1", pttl)
			}
		})
	}
}

func TestGetValueTruncatesLargeString(t *testing.T) {
	ctx := context.Background()
	c, f, scope := fakeConn(t, "7.2.4")
	big := strings.Repeat("a", ValueBytes+100)
	// A multi-byte character right at the cut must not come back half.
	utf8AtCut := strings.Repeat("a", ValueBytes-1) + "中" + strings.Repeat("b", 10)
	f.mu.Lock()
	f.vals["big"] = big
	f.vals["cut"] = utf8AtCut
	f.vals["small"] = "hello"
	f.mu.Unlock()

	kv, err := c.GetValue(ctx, scope, "big")
	if err != nil {
		t.Fatal(err)
	}
	if !kv.Truncated {
		t.Error("large value not marked truncated")
	}
	if kv.Size != int64(len(big)) {
		t.Errorf("Size = %d, want the whole length %d", kv.Size, len(big))
	}
	if kv.Str != big[:ValueBytes] {
		t.Errorf("Str has %d bytes, want the first %d", len(kv.Str), ValueBytes)
	}

	// The rest is still there to load on demand.
	full, err := c.GetString(ctx, scope, "big")
	if err != nil {
		t.Fatalf("GetString: %v", err)
	}
	if full != big {
		t.Errorf("GetString returned %d bytes, want %d", len(full), len(big))
	}

	// A cut inside a character leaves valid UTF-8.
	kv, err = c.GetValue(ctx, scope, "cut")
	if err != nil {
		t.Fatal(err)
	}
	if !kv.Truncated || !utf8.ValidString(kv.Str) || len(kv.Str) != ValueBytes-1 {
		t.Errorf("cut value: truncated=%v valid=%v len=%d", kv.Truncated, utf8.ValidString(kv.Str), len(kv.Str))
	}

	// A small value comes back whole and untruncated.
	kv, err = c.GetValue(ctx, scope, "small")
	if err != nil {
		t.Fatal(err)
	}
	if kv.Truncated || kv.Str != "hello" || kv.Size != 5 {
		t.Errorf("small value = %+v", kv)
	}

	if _, err := c.GetString(ctx, scope, "missing"); !errors.Is(err, ErrKeyNotFound) {
		t.Errorf("GetString on a missing key = %v, want ErrKeyNotFound", err)
	}
}

func TestPersistReportsMissingKey(t *testing.T) {
	ctx := context.Background()
	c, _, scope := fakeConn(t, "7.2.4")
	cl, err := c.scanClient(scope)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SetString(ctx, scope, "k", "v"); err != nil {
		t.Fatal(err)
	}
	// A key without an expiry is already permanent: no error.
	if err := c.Persist(ctx, scope, "k"); err != nil {
		t.Errorf("Persist on a permanent key = %v", err)
	}
	if err := cl.PExpire(ctx, "k", time.Hour).Err(); err != nil {
		t.Fatal(err)
	}
	if err := c.Persist(ctx, scope, "k"); err != nil {
		t.Fatalf("Persist: %v", err)
	}
	if pttl, _ := cl.PTTL(ctx, "k").Result(); pttl != -1 {
		t.Errorf("PTTL after Persist = %v, want -1", pttl)
	}
	if err := c.Persist(ctx, scope, "missing"); !errors.Is(err, ErrKeyNotFound) {
		t.Errorf("Persist on a missing key = %v, want ErrKeyNotFound", err)
	}
}

func TestScopesListsEmptyDatabases(t *testing.T) {
	ctx := context.Background()
	c, f, _ := fakeConn(t, "7.2.4")
	f.mu.Lock()
	f.databases = 4
	f.vals["a"] = "1"
	f.mu.Unlock()
	scopes, err := c.Scopes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(scopes) != 4 {
		t.Fatalf("scopes = %+v, want db0..db3", scopes)
	}
	for i, sc := range scopes {
		wantCount := 0
		if i == 0 {
			wantCount = 1
		}
		if sc.ID != "db"+strconv.Itoa(i) || sc.Count != wantCount {
			t.Errorf("scope %d = %+v, want db%d count %d", i, sc, i, wantCount)
		}
	}

	// A server with a huge database count keeps only the non-empty ones.
	f.mu.Lock()
	f.databases = 64
	f.mu.Unlock()
	scopes, err = c.Scopes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(scopes) != 1 || scopes[0].ID != "db0" || scopes[0].Count != 1 {
		t.Errorf("many-database server scopes = %+v, want just db0", scopes)
	}

	// A server that refuses CONFIG still lists the non-empty databases.
	f.mu.Lock()
	f.databases = 0
	f.mu.Unlock()
	scopes, err = c.Scopes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(scopes) != 1 || scopes[0].ID != "db0" {
		t.Errorf("CONFIG-less server scopes = %+v, want just db0", scopes)
	}
}

func TestListKeysPushesFilterToServer(t *testing.T) {
	ctx := context.Background()
	c, f, scope := fakeConn(t, "7.2.4")
	f.mu.Lock()
	f.vals["user:1"] = "x"
	f.vals["User:2"] = "x"
	f.vals["order:1"] = "x"
	f.types["order:1"] = "hash"
	f.vals["axb"] = "x"
	f.vals["a*b"] = "x"
	f.mu.Unlock()

	keys, _, err := c.ListKeys(ctx, scope, "", "user", "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 2 || keys[0].Key != "User:2" || keys[1].Key != "user:1" {
		t.Errorf("query user keys = %+v, want User:2 and user:1", keys)
	}
	f.mu.Lock()
	scanArgs := append([]string(nil), f.lastScan...)
	f.mu.Unlock()
	if !containsArg(scanArgs, "MATCH", "*[uU][sS][eE][rR]*") {
		t.Errorf("SCAN args = %q, want a case-insensitive MATCH", scanArgs)
	}

	// Type filter goes to SCAN TYPE on Redis 6+.
	keys, _, err = c.ListKeys(ctx, scope, "", "", "hash", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 1 || keys[0].Key != "order:1" || keys[0].Type != "hash" {
		t.Errorf("type hash keys = %+v, want just order:1", keys)
	}
	f.mu.Lock()
	scanArgs = append([]string(nil), f.lastScan...)
	f.mu.Unlock()
	if !containsArg(scanArgs, "TYPE", "hash") {
		t.Errorf("SCAN args = %q, want TYPE hash", scanArgs)
	}

	// Glob characters in the search string are literal, not wildcards.
	keys, _, err = c.ListKeys(ctx, scope, "", "a*b", "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 1 || keys[0].Key != "a*b" {
		t.Errorf("query a*b keys = %+v, want just a*b", keys)
	}

	// A server without SCAN TYPE still filters the type here.
	old, f5, scope5 := fakeConn(t, "5.0.14")
	_ = old
	f5.mu.Lock()
	f5.vals["order:1"] = "x"
	f5.types["order:1"] = "hash"
	f5.vals["user:1"] = "x"
	f5.mu.Unlock()
	keys, _, err = old.ListKeys(ctx, scope5, "", "", "hash", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 1 || keys[0].Key != "order:1" {
		t.Errorf("redis 5 type hash keys = %+v, want just order:1", keys)
	}
	f5.mu.Lock()
	scanArgs = append([]string(nil), f5.lastScan...)
	f5.mu.Unlock()
	if containsArg(scanArgs, "TYPE", "hash") {
		t.Errorf("redis 5 SCAN args = %q, should not carry TYPE", scanArgs)
	}
}

func TestListKeysWithMode(t *testing.T) {
	ctx := context.Background()
	c, f, scope := fakeConn(t, "7.2.4")
	f.mu.Lock()
	for _, k := range []string{"user:1", "User:2", "user:10", "order:1", "a*b", "axb"} {
		f.vals[k] = "x"
	}
	f.types["order:1"] = "hash"
	f.mu.Unlock()

	keysOf := func(prefix, query, typ, mode string) []string {
		t.Helper()
		keys, _, err := c.ListKeysWithMode(ctx, scope, prefix, query, typ, mode, 100)
		if err != nil {
			t.Fatalf("ListKeysWithMode(%q, %q, %q, %q): %v", prefix, query, typ, mode, err)
		}
		out := make([]string, 0, len(keys))
		for _, k := range keys {
			out = append(out, k.Key)
		}
		return out
	}
	assertKeys := func(got, want []string, label string) {
		t.Helper()
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("%s = %v, want %v", label, got, want)
		}
	}

	// Literal keeps the case-insensitive substring behavior and respects prefix.
	assertKeys(keysOf("", "user", "", SearchLiteral), []string{"User:2", "user:1", "user:10"}, "literal")
	assertKeys(keysOf("user:", "user", "", SearchLiteral), []string{"user:1", "user:10"}, "literal with prefix")
	assertKeys(keysOf("", "a*b", "", SearchLiteral), []string{"a*b"}, "escaped literal glob")

	// Glob pushes the pattern to SCAN MATCH.
	assertKeys(keysOf("", "user:*", "", SearchGlob), []string{"user:1", "user:10"}, "glob")
	f.mu.Lock()
	scanArgs := append([]string(nil), f.lastScan...)
	f.mu.Unlock()
	if !containsArg(scanArgs, "MATCH", "user:*") {
		t.Errorf("glob SCAN args = %q, want MATCH user:*", scanArgs)
	}
	assertKeys(keysOf("user:", "1*", "string", SearchGlob), []string{"user:1", "user:10"}, "glob with prefix and type")

	// Regex is case-insensitive and client-side.
	assertKeys(keysOf("", `^user:[0-9]+$`, "", SearchRegex), []string{"User:2", "user:1", "user:10"}, "regex")
	assertKeys(keysOf("", `(?i)^user:[0-9]+$`, "string", SearchRegex), []string{"User:2", "user:1", "user:10"}, "regex with type")
	if _, _, err := c.ListKeysWithMode(ctx, scope, "", "[", "", SearchRegex, 10); err == nil || !strings.Contains(err.Error(), "invalid regular expression") {
		t.Errorf("invalid regex error = %v, want invalid regular expression", err)
	}
}

func containsArg(args []string, flag, val string) bool {
	for i := 0; i+1 < len(args); i++ {
		if strings.EqualFold(args[i], flag) && args[i+1] == val {
			return true
		}
	}
	return false
}

func TestCIGlob(t *testing.T) {
	cases := map[string]string{
		"user":     "[uU][sS][eE][rR]",
		"User:1":   "[Uu][sS][eE][rR]:1",
		"a*b":      `[aA]\*[bB]`,
		"x?y[z]\\": `[xX]\?[yY]\[[zZ]\]\\`,
		"中文":       "中文",
	}
	for in, want := range cases {
		if got := ciGlob(in); got != want {
			t.Errorf("ciGlob(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLDel(t *testing.T) {
	ctx := context.Background()
	c, f, scope := fakeConn(t, "7.2.4")
	seed := func() {
		f.mu.Lock()
		f.lists["l"] = []string{"a", "b", "c", "d"}
		f.mu.Unlock()
	}
	got := func() []string {
		f.mu.Lock()
		defer f.mu.Unlock()
		return append([]string(nil), f.lists["l"]...)
	}
	cl, err := c.scanClient(scope)
	if err != nil {
		t.Fatal(err)
	}

	// Middle element: LSET marker + LREM 1 leaves the rest in order.
	seed()
	if err := c.LDel(ctx, scope, "l", 1); err != nil {
		t.Fatalf("LDel middle: %v", err)
	}
	if g := got(); !equalSlice(g, []string{"a", "c", "d"}) {
		t.Errorf("after deleting index 1 = %v, want [a c d]", g)
	}
	// First element goes with LPOP.
	if err := c.LDel(ctx, scope, "l", 0); err != nil {
		t.Fatalf("LDel first: %v", err)
	}
	if g := got(); !equalSlice(g, []string{"c", "d"}) {
		t.Errorf("after deleting index 0 = %v, want [c d]", g)
	}
	// Last element goes with RPOP, and the empty key disappears.
	if err := c.LDel(ctx, scope, "l", 1); err != nil {
		t.Fatalf("LDel last: %v", err)
	}
	if g := got(); !equalSlice(g, []string{"c"}) {
		t.Errorf("after deleting index 1 = %v, want [c]", g)
	}
	// Negative index counts from the tail.
	seed()
	if err := c.LDel(ctx, scope, "l", -1); err != nil {
		t.Fatalf("LDel -1: %v", err)
	}
	if g := got(); !equalSlice(g, []string{"a", "b", "c"}) {
		t.Errorf("after deleting index -1 = %v, want [a b c]", g)
	}
	// Out of range and missing keys are reported, not silently ignored.
	seed()
	if err := c.LDel(ctx, scope, "l", 9); err == nil || !strings.Contains(err.Error(), "out of range") {
		t.Errorf("LDel out of range = %v, want an out-of-range error", err)
	}
	if err := c.LDel(ctx, scope, "missing", 0); !errors.Is(err, ErrKeyNotFound) {
		t.Errorf("LDel missing key = %v, want ErrKeyNotFound", err)
	}
	// Deleting the only element removes the key.
	f.mu.Lock()
	f.lists["one"] = []string{"x"}
	f.mu.Unlock()
	if err := c.LDel(ctx, scope, "one", 0); err != nil {
		t.Fatalf("LDel only element: %v", err)
	}
	if n, _ := cl.Exists(ctx, "one").Result(); n != 0 {
		t.Errorf("key still exists after deleting its only element")
	}

	// Read-only mode refuses the write.
	c.SetReadOnly(true)
	seed()
	if err := c.LDel(ctx, scope, "l", 0); !errors.Is(err, ErrReadOnly) {
		t.Errorf("LDel read-only = %v, want ErrReadOnly", err)
	}
	if g := got(); !equalSlice(g, []string{"a", "b", "c", "d"}) {
		t.Errorf("read-only LDel changed the list to %v", g)
	}
}

func equalSlice(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// TestClusterNodesFromSlots: CLUSTER SLOTS folds into one master entry per
// address (with its total slot count) followed by deduplicated replicas
// carrying their master's address.
func TestClusterNodesFromSlots(t *testing.T) {
	slots := []redis.ClusterSlot{
		{Start: 0, End: 8191, Nodes: []redis.ClusterNode{
			{Addr: "10.0.0.2:7001"}, {Addr: "10.0.0.3:7003"},
		}},
		{Start: 8192, End: 16383, Nodes: []redis.ClusterNode{
			{Addr: "10.0.0.1:7000"}, {Addr: "10.0.0.4:7004"}, {Addr: "10.0.0.3:7003"},
		}},
	}
	masters, nodes, replicas := clusterNodesFromSlots(slots)
	if len(masters) != 2 || masters[0] != "10.0.0.1:7000" || masters[1] != "10.0.0.2:7001" {
		t.Fatalf("masters = %v", masters)
	}
	if replicas != 2 {
		t.Errorf("replicas = %d, want 2", replicas)
	}
	want := []ClusterNode{
		{Addr: "10.0.0.1:7000", Role: "master", Slots: 8192},
		{Addr: "10.0.0.2:7001", Role: "master", Slots: 8192},
		{Addr: "10.0.0.3:7003", Role: "replica", Master: "10.0.0.2:7001"},
		{Addr: "10.0.0.4:7004", Role: "replica", Master: "10.0.0.1:7000"},
	}
	if len(nodes) != len(want) {
		t.Fatalf("nodes = %+v", nodes)
	}
	for i := range want {
		if nodes[i] != want[i] {
			t.Errorf("node[%d] = %+v, want %+v", i, nodes[i], want[i])
		}
	}
}
