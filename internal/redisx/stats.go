package redisx

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Stats is the live picture of the server behind a connection, read
// from INFO and SLOWLOG GET for the overview and the server info card.
type Stats struct {
	UsedMemory       string
	ConnectedClients string
	Uptime           string
	TCPPort          string
	OpsPerSec        string
	Slowlog          []SlowEntry
}

// SlowEntry is one entry of the server's slow log.
type SlowEntry struct {
	Micros  int64
	Command string
	At      string
}

// Stats reads INFO and the last few slow log entries. Errors leave the
// matching fields empty: the overview still shows what it could read.
func (c *Conn) Stats(ctx context.Context) Stats {
	var st Stats
	info, err := c.rdb.Do(ctx, "INFO").Text()
	if err == nil {
		fields := map[string]string{}
		for _, line := range strings.Split(info, "\n") {
			line = strings.TrimSpace(line)
			if k, v, ok := strings.Cut(line, ":"); ok {
				fields[k] = v
			}
		}
		st.UsedMemory = fields["used_memory_human"]
		st.ConnectedClients = fields["connected_clients"]
		st.TCPPort = fields["tcp_port"]
		st.OpsPerSec = fields["instantaneous_ops_per_sec"]
		if sec, err := strconv.ParseInt(fields["uptime_in_seconds"], 10, 64); err == nil {
			st.Uptime = formatUptime(sec)
		}
	}
	if rows, err := c.rdb.Do(ctx, "SLOWLOG", "GET", 8).Slice(); err == nil {
		for _, r := range rows {
			parts, ok := r.([]interface{})
			if !ok || len(parts) < 4 {
				continue
			}
			e := SlowEntry{}
			if us, ok := parts[2].(int64); ok {
				e.Micros = us / 1000
			}
			if ts, ok := parts[1].(int64); ok {
				e.At = time.Unix(ts, 0).Format("15:04:05")
			}
			if argv, ok := parts[3].([]interface{}); ok {
				words := make([]string, 0, len(argv))
				for _, a := range argv {
					words = append(words, fmt.Sprint(a))
				}
				e.Command = strings.Join(words, " ")
			}
			if e.Command != "" {
				st.Slowlog = append(st.Slowlog, e)
			}
		}
	}
	return st
}

func formatUptime(sec int64) string {
	if sec < 0 {
		sec = 0
	}
	d := sec / 86400
	h := (sec % 86400) / 3600
	m := (sec % 3600) / 60
	switch {
	case d > 0:
		return fmt.Sprintf("%dd %dh", d, h)
	case h > 0:
		return fmt.Sprintf("%dh %dm", h, m)
	default:
		return fmt.Sprintf("%dm %ds", m, sec%60)
	}
}
