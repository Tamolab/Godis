package redisx

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	redis "github.com/redis/go-redis/v9"
)

// SplitArgs splits a command line into arguments the way a shell does:
// spaces separate, single and double quotes group, backslash escapes.
func SplitArgs(line string) ([]string, error) {
	var (
		args    []string
		cur     strings.Builder
		inArg   bool
		quote   rune
		escaped bool
	)
	for _, r := range line {
		switch {
		case escaped:
			cur.WriteRune(r)
			escaped = false
			inArg = true
		case r == '\\' && quote != '\'':
			escaped = true
			inArg = true
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
			inArg = true
		case r == '\'' || r == '"':
			quote = r
			inArg = true
		case r == ' ' || r == '\t' || r == '\n':
			if inArg {
				args = append(args, cur.String())
				cur.Reset()
				inArg = false
			}
		default:
			cur.WriteRune(r)
			inArg = true
		}
	}
	if quote != 0 {
		return nil, errors.New("unterminated quote")
	}
	if escaped {
		cur.WriteRune('\\')
	}
	if inArg {
		args = append(args, cur.String())
	}
	return args, nil
}

// readOnlyCommands are the commands the console runs while the connection
// is read-only. Commands with subcommands are checked in isReadOnlyCommand.
var readOnlyCommands = map[string]bool{
	// strings
	"GET": true, "MGET": true, "STRLEN": true, "GETRANGE": true, "SUBSTR": true, "LCS": true,
	// keys and keyspace
	"EXISTS": true, "TYPE": true, "TTL": true, "PTTL": true, "EXPIRETIME": true, "PEXPIRETIME": true,
	"SCAN": true, "KEYS": true, "RANDOMKEY": true, "DBSIZE": true, "OBJECT": true, "DUMP": true,
	// hashes
	"HGET": true, "HMGET": true, "HGETALL": true, "HKEYS": true, "HVALS": true, "HLEN": true,
	"HEXISTS": true, "HSTRLEN": true, "HRANDFIELD": true, "HSCAN": true,
	// lists
	"LLEN": true, "LRANGE": true, "LINDEX": true, "LPOS": true,
	// sets
	"SMEMBERS": true, "SCARD": true, "SISMEMBER": true, "SMISMEMBER": true, "SRANDMEMBER": true,
	"SINTER": true, "SUNION": true, "SDIFF": true, "SINTERCARD": true, "SSCAN": true,
	// sorted sets
	"ZCARD": true, "ZRANGE": true, "ZREVRANGE": true, "ZRANGEBYSCORE": true, "ZREVRANGEBYSCORE": true,
	"ZRANGEBYLEX": true, "ZREVRANGEBYLEX": true, "ZSCORE": true, "ZMSCORE": true, "ZRANK": true,
	"ZREVRANK": true, "ZCOUNT": true, "ZLEXCOUNT": true, "ZRANDMEMBER": true, "ZSCAN": true,
	"ZDIFF": true, "ZINTER": true, "ZUNION": true,
	// streams
	"XLEN": true, "XRANGE": true, "XREVRANGE": true, "XINFO": true, "XPENDING": true,
	// sets and strings over ranges
	"BITCOUNT": true, "BITPOS": true, "GETBIT": true, "BITFIELD_RO": true, "PFCOUNT": true,
	// server
	"INFO": true, "PING": true, "ECHO": true, "TIME": true, "LASTSAVE": true, "ROLE": true,
	"COMMAND": true, "PUBSUB": true, "FUNCTION": true, "SCRIPT": true,
}

// isReadOnlyCommand reports whether the console may run the command while
// the connection refuses writes.
func isReadOnlyCommand(args []string) bool {
	if len(args) == 0 {
		return false
	}
	name := strings.ToUpper(args[0])
	sub := ""
	if len(args) > 1 {
		sub = strings.ToUpper(args[1])
	}
	switch name {
	case "CONFIG":
		return sub == "GET"
	case "CLUSTER":
		switch sub {
		case "INFO", "SLOTS", "SHARDS", "NODES", "KEYSLOT", "COUNTKEYSINSLOT", "GETKEYSINSLOT", "MYID", "LINKS":
			return true
		}
		return false
	case "CLIENT":
		switch sub {
		case "ID", "INFO", "LIST", "GETNAME":
			return true
		}
		return false
	case "MEMORY":
		switch sub {
		case "USAGE", "STATS", "DOCTOR", "MALLOC-STATS":
			return true
		}
		return false
	case "SLOWLOG":
		return sub == "GET" || sub == "LEN"
	case "ACL":
		switch sub {
		case "WHOAMI", "LIST", "GETUSER", "CAT", "DRYRUN", "USERS":
			return true
		}
		return false
	case "SCRIPT":
		return sub == "EXISTS"
	case "FUNCTION":
		return sub == "LIST" || sub == "STATS"
	case "LATENCY":
		switch sub {
		case "HISTORY", "LATEST", "GRAPH", "DOCTOR", "HISTOGRAM":
			return true
		}
		return false
	case "PUBSUB":
		return true
	}
	return readOnlyCommands[name]
}

// blockedCommands never run from the console: they would change the pooled
// connection's state, block a connection, or are too dangerous to type.
var blockedCommands = map[string]string{
	"SELECT":     "use the db nodes in the tree to switch databases",
	"AUTH":       "authentication is handled by the connection settings",
	"HELLO":      "protocol negotiation is handled by the client",
	"QUIT":       "connections are managed by the client",
	"RESET":      "connection state is managed by the client",
	"SUBSCRIBE":  "subscription commands are not supported",
	"PSUBSCRIBE": "subscription commands are not supported",
	"SSUBSCRIBE": "subscription commands are not supported",
	"MONITOR":    "blocking / debugging commands are not supported",
	"SYNC":       "replication commands are not supported",
	"PSYNC":      "replication commands are not supported",
	"REPLCONF":   "replication commands are not supported",
	"MULTI":      "transactions are not supported",
	"EXEC":       "transactions are not supported",
	"DISCARD":    "transactions are not supported",
	"WATCH":      "transactions are not supported",
	"UNWATCH":    "transactions are not supported",
	"SHUTDOWN":   "dangerous command, disabled",
	"DEBUG":      "dangerous command, disabled",
	"SWAPDB":     "dangerous command, disabled",
	"BLPOP":      "blocking commands are not supported",
	"BRPOP":      "blocking commands are not supported",
	"BLMOVE":     "blocking commands are not supported",
	"BRPOPLPUSH": "blocking commands are not supported",
	"BZPOPMIN":   "blocking commands are not supported",
	"BZPOPMAX":   "blocking commands are not supported",
	"BZMPOP":     "blocking commands are not supported",
	"BLMPOP":     "blocking commands are not supported",
	"XREAD":      "view blocking / stream reads in the value pane",
	"XREADGROUP": "blocking / stream reads are not supported",
	"WAIT":       "blocking commands are not supported",
}

// Exec runs one console command. While the connection is read-only only
// reading commands run; everything else needs writes opened first.
func (c *Conn) Exec(ctx context.Context, scope Scope, args []string) (string, error) {
	if len(args) == 0 {
		return "", errors.New("empty command")
	}
	name := strings.ToUpper(args[0])
	ro := isReadOnlyCommand(args)
	if name == "CLIENT" && !ro {
		return "", errors.New("CLIENT is not available: connection-level commands are not supported (except CLIENT INFO / ID / LIST / GETNAME)")
	}
	if why, bad := blockedCommands[name]; bad && !ro {
		return "", fmt.Errorf("%s is not available: %s", name, why)
	}
	if !ro {
		if err := c.writable(); err != nil {
			return "", fmt.Errorf("%w: %s is a write or admin command; enable writable mode in the top bar first", ErrReadOnly, name)
		}
	}
	argv := make([]interface{}, len(args))
	for i, a := range args {
		argv[i] = a
	}
	var (
		res interface{}
		err error
	)
	if c.mode == ModeCluster {
		// The cluster client routes commands that name a key.
		res, err = c.rdb.Do(ctx, argv...).Result()
	} else {
		cl, cerr := c.scanClient(scope)
		if cerr != nil {
			return "", cerr
		}
		res, err = cl.Do(ctx, argv...).Result()
	}
	if err != nil {
		if errors.Is(err, redis.Nil) {
			// A missing key or an empty reply: print it as redis-cli does.
			return FormatReply(nil), nil
		}
		return "", err
	}
	return FormatReply(res), nil
}

// FormatReply prints a reply the short way redis-cli does: one line per
// scalar, numbered items for arrays, "field: value" for maps.
func FormatReply(v interface{}) string {
	var b strings.Builder
	writeReply(&b, v, 0)
	return strings.TrimRight(b.String(), "\n")
}

func isScalarReply(v interface{}) bool {
	switch v.(type) {
	case nil, string, []byte, int, int64, uint64, float64, bool:
		return true
	}
	return false
}

func writeScalar(b *strings.Builder, v interface{}) {
	switch x := v.(type) {
	case nil:
		b.WriteString("(nil)\n")
	case string:
		b.WriteString(x + "\n")
	case []byte:
		b.WriteString(string(x) + "\n")
	case int:
		fmt.Fprintf(b, "(integer) %d\n", x)
	case int64:
		fmt.Fprintf(b, "(integer) %d\n", x)
	case uint64:
		fmt.Fprintf(b, "(integer) %d\n", x)
	case float64:
		b.WriteString(strconv.FormatFloat(x, 'f', -1, 64) + "\n")
	case bool:
		if x {
			b.WriteString("OK\n")
		} else {
			b.WriteString("(nil)\n")
		}
	default:
		fmt.Fprintf(b, "%v\n", x)
	}
}

func writeReply(b *strings.Builder, v interface{}, indent int) {
	pad := strings.Repeat("  ", indent)
	switch x := v.(type) {
	case []interface{}:
		if len(x) == 0 {
			b.WriteString(pad + "(empty array)\n")
			return
		}
		for i, item := range x {
			fmt.Fprintf(b, "%s%d) ", pad, i+1)
			if isScalarReply(item) {
				writeScalar(b, item)
			} else {
				b.WriteString("\n")
				writeReply(b, item, indent+1)
			}
		}
	case map[string]interface{}:
		if len(x) == 0 {
			b.WriteString(pad + "(empty hash)\n")
			return
		}
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Fprintf(b, "%s%s: ", pad, k)
			if isScalarReply(x[k]) {
				writeScalar(b, x[k])
			} else {
				b.WriteString("\n")
				writeReply(b, x[k], indent+1)
			}
		}
	case map[string]string:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Fprintf(b, "%s%s: %s\n", pad, k, x[k])
		}
	case map[interface{}]interface{}:
		// go-redis's Do returns map replies as a generic map.
		if len(x) == 0 {
			b.WriteString(pad + "(empty hash)\n")
			return
		}
		keys := make([]interface{}, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool { return fmt.Sprint(keys[i]) < fmt.Sprint(keys[j]) })
		for _, k := range keys {
			fmt.Fprintf(b, "%s%v: ", pad, k)
			if isScalarReply(x[k]) {
				writeScalar(b, x[k])
			} else {
				b.WriteString("\n")
				writeReply(b, x[k], indent+1)
			}
		}
	default:
		b.WriteString(pad)
		writeScalar(b, v)
	}
}
