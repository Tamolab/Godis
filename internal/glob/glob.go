// Package glob holds the Redis glob helpers shared by the tree loader and
// the Redis client, so both escape literal names the same way.
package glob

import "strings"

// Escape escapes Redis glob characters so a literal string can start a
// MATCH pattern or be part of one.
func Escape(s string) string {
	if !strings.ContainsAny(s, `*?[]\`) {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '*', '?', '[', ']', '\\':
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}
