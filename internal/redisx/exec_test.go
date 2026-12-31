package redisx

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestSplitArgs(t *testing.T) {
	ok := []struct {
		in   string
		want []string
	}{
		{`GET user:1`, []string{"GET", "user:1"}},
		{`SET k "hello world"`, []string{"SET", "k", "hello world"}},
		{`  ECHO   'a b'  `, []string{"ECHO", "a b"}},
		{`SET k "a \"b\" c"`, []string{"SET", "k", `a "b" c`}},
		{`SET k 'a "b" c'`, []string{"SET", "k", `a "b" c`}},
		{`SET k "a\\b"`, []string{"SET", "k", `a\b`}},
		{`SET k 'a\b'`, []string{"SET", "k", `a\b`}},
		{`SET k ""`, []string{"SET", "k", ""}},
		{``, nil},
		{`   `, nil},
	}
	for _, c := range ok {
		got, err := SplitArgs(c.in)
		if err != nil {
			t.Errorf("SplitArgs(%q) error: %v", c.in, err)
			continue
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("SplitArgs(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	for _, bad := range []string{`GET "x y`, `SET k 'oops`} {
		if _, err := SplitArgs(bad); err == nil {
			t.Errorf("SplitArgs(%q) should fail on the open quote", bad)
		}
	}
}

func TestIsReadOnlyCommand(t *testing.T) {
	cases := []struct {
		args []string
		want bool
	}{
		{[]string{"GET", "k"}, true},
		{[]string{"get", "k"}, true},
		{[]string{"HGETALL", "h"}, true},
		{[]string{"ZRANGE", "z", "0", "-1", "WITHSCORES"}, true},
		{[]string{"SCAN", "0"}, true},
		{[]string{"INFO"}, true},
		{[]string{"CONFIG", "GET", "maxmemory"}, true},
		{[]string{"CONFIG", "SET", "maxmemory", "0"}, false},
		{[]string{"CLUSTER", "INFO"}, true},
		{[]string{"CLUSTER", "FAILOVER"}, false},
		{[]string{"CLIENT", "INFO"}, true},
		{[]string{"CLIENT", "SETNAME", "x"}, false},
		{[]string{"MEMORY", "USAGE", "k"}, true},
		{[]string{"SLOWLOG", "GET"}, true},
		{[]string{"SLOWLOG", "RESET"}, false},
		{[]string{"LATENCY", "LATEST"}, true},
		{[]string{"LATENCY", "HISTORY", "command"}, true},
		{[]string{"LATENCY", "RESET"}, false},
		{[]string{"LATENCY"}, false},
		{[]string{"SET", "k", "v"}, false},
		{[]string{"TOUCH", "k"}, false},
		{[]string{"DEL", "k"}, false},
		{[]string{"HSET", "h", "f", "v"}, false},
		{[]string{"FLUSHDB"}, false},
		{[]string{"EVAL", "return 1", "0"}, false},
		{[]string{"SELECT", "1"}, false},
		{[]string{}, false},
	}
	for _, c := range cases {
		if got := isReadOnlyCommand(c.args); got != c.want {
			t.Errorf("isReadOnlyCommand(%v) = %v, want %v", c.args, got, c.want)
		}
	}
}

func TestFormatReply(t *testing.T) {
	cases := []struct {
		in   interface{}
		want string
	}{
		{nil, "(nil)"},
		{"alice", "alice"},
		{int64(3), "(integer) 3"},
		{float64(1.5), "1.5"},
		{[]interface{}{}, "(empty array)"},
		{[]interface{}{"a", "b"}, "1) a\n2) b"},
		{[]interface{}{int64(1), []interface{}{"x", "y"}}, "1) (integer) 1\n2) \n  1) x\n  2) y"},
		{map[string]interface{}{"name": "Alice", "age": "30"}, "age: 30\nname: Alice"},
		{map[string]string{"b": "2", "a": "1"}, "a: 1\nb: 2"},
		{map[interface{}]interface{}{"name": "Alice", "age": int64(30), "n": nil}, "age: (integer) 30\nn: (nil)\nname: Alice"},
		{map[interface{}]interface{}{}, "(empty hash)"},
	}
	for _, c := range cases {
		if got := FormatReply(c.in); got != c.want {
			t.Errorf("FormatReply(%#v) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestExecIntegration(t *testing.T) {
	addr := startRedis(t, "console")
	ctx := context.Background()
	seed := newRaw(addr)
	defer seed.Close()
	if err := seed.Set(ctx, "user:1", "alice", 0).Err(); err != nil {
		t.Fatal(err)
	}
	if err := seed.HSet(ctx, "user:profile:1", "name", "Alice", "city", "Paris").Err(); err != nil {
		t.Fatal(err)
	}
	c, err := Connect(ctx, Profile{Mode: ModeStandalone, Addrs: []string{addr}})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	scopes, err := c.Scopes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	db0 := scopes[0]

	// Reads run while read-only.
	if out, err := c.Exec(ctx, db0, []string{"GET", "user:1"}); err != nil || out != "alice" {
		t.Errorf("GET = %q, %v", out, err)
	}
	if out, err := c.Exec(ctx, db0, []string{"HGETALL", "user:profile:1"}); err != nil || !strings.Contains(out, "name: Alice") || !strings.Contains(out, "city: Paris") {
		t.Errorf("HGETALL = %q, %v", out, err)
	}
	if out, err := c.Exec(ctx, db0, []string{"SCAN", "0", "COUNT", "100"}); err != nil || !strings.Contains(out, "user:1") {
		t.Errorf("SCAN = %q, %v", out, err)
	}
	if out, err := c.Exec(ctx, db0, []string{"CONFIG", "GET", "maxmemory"}); err != nil || !strings.Contains(out, "maxmemory") {
		t.Errorf("CONFIG GET = %q, %v", out, err)
	}
	if out, err := c.Exec(ctx, db0, []string{"CLIENT", "INFO"}); err != nil || out == "" {
		t.Errorf("CLIENT INFO = %q, %v", out, err)
	}

	// Writes and admin commands are refused read-only.
	for _, args := range [][]string{
		{"SET", "user:2", "bob"},
		{"DEL", "user:1"},
		{"HSET", "h", "f", "v"},
		{"CONFIG", "SET", "maxmemory", "0"},
		{"FLUSHDB"},
		{"EVAL", "return 1", "0"},
		{"TOUCH", "user:1"},
	} {
		if _, err := c.Exec(ctx, db0, args); !errors.Is(err, ErrReadOnly) {
			t.Errorf("Exec(%v) in read-only = %v, want ErrReadOnly", args, err)
		}
	}
	// Unsafe and stateful commands are blocked in every mode.
	for _, args := range [][]string{
		{"SELECT", "1"},
		{"MULTI"},
		{"SHUTDOWN"},
		{"SUBSCRIBE", "ch"},
		{"BLPOP", "l", "0"},
		{"CLIENT", "SETNAME", "x"},
	} {
		if _, err := c.Exec(ctx, db0, args); err == nil {
			t.Errorf("Exec(%v) should be blocked", args)
		}
	}
	if got, _ := seed.Get(ctx, "user:2").Result(); got == "bob" {
		t.Errorf("a read-only console command reached the server")
	}

	// With writes opened the console writes too (and still blocks SELECT).
	c.SetReadOnly(false)
	if out, err := c.Exec(ctx, db0, []string{"SET", "console:1", "hello world"}); err != nil || out != "OK" {
		t.Errorf("SET writable = %q, %v", out, err)
	}
	if got, _ := seed.Get(ctx, "console:1").Result(); got != "hello world" {
		t.Errorf("console:1 = %q", got)
	}
	if _, err := c.Exec(ctx, db0, []string{"SELECT", "1"}); err == nil || errors.Is(err, ErrReadOnly) {
		t.Errorf("SELECT after writable = %v, want blocked error", err)
	}
	if _, err := c.Exec(ctx, db0, []string{"CLIENT", "SETNAME", "x"}); err == nil {
		t.Error("CLIENT SETNAME should stay blocked when writable")
	}
	if out, err := c.Exec(ctx, db0, []string{"CLIENT", "INFO"}); err != nil || out == "" {
		t.Errorf("CLIENT INFO when writable = %q, %v", out, err)
	}
	// A server error comes back as an error.
	if _, err := c.Exec(ctx, db0, []string{"GET"}); err == nil {
		t.Errorf("wrong arity should fail")
	}
}
