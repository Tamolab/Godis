package app

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"godis/internal/redisx"
)

func friendlyErr(err error) string {
	switch {
	case errors.Is(err, redisx.ErrReadOnly):
		return "Read-only mode; enable writable mode and try again"
	case errors.Is(err, redisx.ErrKeyExists):
		return "Key already exists"
	case errors.Is(err, redisx.ErrKeyNotFound):
		return "Key does not exist"
	case errors.Is(err, context.DeadlineExceeded):
		return "Operation timed out; check the network or server"
	}
	return err.Error()
}

func formatCount(n int, approx bool) string {
	s := groupDigits(n)
	if approx {
		return "≈" + s
	}
	return s
}

func groupDigits(n int) string {
	s := strconv.Itoa(n)
	neg := strings.HasPrefix(s, "-")
	if neg {
		s = s[1:]
	}
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}

// formatBytes renders a byte count for hints: exact below 1 KB, then KB
// or MB with one decimal.
func formatBytes(n int64) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d bytes", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	default:
		return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
	}
}

func fmtTTL(sec int64) string {
	switch {
	case sec == -1:
		return "No expiry"
	case sec < 0:
		return "Expired"
	case sec < 60:
		return fmt.Sprintf("%d %s", sec, plural(sec, "second", "seconds"))
	case sec < 3600:
		n := sec / 60
		return fmt.Sprintf("%d %s", n, plural(n, "minute", "minutes"))
	case sec < 86400:
		n := sec / 3600
		return fmt.Sprintf("%d %s", n, plural(n, "hour", "hours"))
	default:
		n := sec / 86400
		return fmt.Sprintf("%d %s", n, plural(n, "day", "days"))
	}
}

// plural picks the singular or plural noun for a count.
func plural(n int64, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func short(s string) string {
	const max = 28
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}

// relativeKey strips the listing prefix from a key for display.
func relativeKey(prefix, key string) string {
	if prefix != "" && strings.HasPrefix(key, prefix) {
		return key[len(prefix):]
	}
	return key
}
