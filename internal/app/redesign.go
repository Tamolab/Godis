package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"godis/internal/redisx"
)

// ---------------------------------------------------------------------------
// string formatter (raw / JSON / hex / base64 / gzip)

// detectFormat guesses how a string is best shown: pretty-printed JSON for
// JSON text, decoded base64 for base64 of readable text, a gzip notice for
// base64 of a gzip stream, raw otherwise.
func detectFormat(raw string) string {
	t := strings.TrimSpace(raw)
	if t != "" && (strings.HasPrefix(t, "{") || strings.HasPrefix(t, "[")) && json.Valid([]byte(t)) {
		return "json"
	}
	if strings.HasPrefix(raw, "H4sI") {
		return "gzip"
	}
	if len(raw) >= 8 && isBase64Text(raw) {
		if dec, err := base64.StdEncoding.DecodeString(raw); err == nil && len(dec) > 0 && isPrintableText(dec) &&
			(bytes.ContainsRune(dec, '{') || bytes.ContainsRune(dec, ':')) {
			return "base64"
		}
	}
	return "raw"
}

func isBase64Text(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '+' || c == '/' || c == '=' {
			continue
		}
		return false
	}
	return true
}

func isPrintableText(b []byte) bool {
	if !utf8.Valid(b) {
		return false
	}
	for _, r := range string(b) {
		if r == '\n' || r == '\r' || r == '\t' {
			continue
		}
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

// editableFormat reports whether the formatter shows the raw text that can
// be edited and written back.
func editableFormat(mode string) bool { return mode == "raw" || mode == "json" }

// formatStringValue shows raw in the given formatter.
func formatStringValue(raw, mode string) string {
	switch mode {
	case "json":
		if pretty, err := prettyJSON(raw); err == nil {
			return pretty
		}
		return raw
	case "hex":
		return hexDump(raw)
	case "base64":
		if detectFormat(raw) == "base64" {
			if dec, err := base64.StdEncoding.DecodeString(raw); err == nil {
				return string(dec)
			}
			return "(invalid base64)"
		}
		return base64.StdEncoding.EncodeToString([]byte(raw))
	case "gzip":
		if strings.HasPrefix(raw, "H4sI") {
			return "(gzip payload · decompress available on full server)"
		}
		return "(not gzip encoded)"
	}
	return raw
}

func prettyJSON(raw string) (string, error) {
	var buf bytes.Buffer
	if err := json.Indent(&buf, []byte(strings.TrimSpace(raw)), "", "  "); err != nil {
		return "", err
	}
	return buf.String(), nil
}

func compactJSON(text string) (string, error) {
	var buf bytes.Buffer
	if err := json.Compact(&buf, []byte(text)); err != nil {
		return "", err
	}
	return buf.String(), nil
}

func hexDump(raw string) string {
	b := []byte(raw)
	if len(b) == 0 {
		return ""
	}
	var sb strings.Builder
	for i, c := range b {
		if i > 0 {
			sb.WriteByte(' ')
		}
		sb.WriteString(hex.EncodeToString([]byte{c}))
	}
	return sb.String()
}

// setFormatter switches how the string inspector shows the value and
// resets the draft to the formatted value.
func (a *App) setFormatter(mode string) {
	a.formatter.Set(mode)
	if v := a.val.Peek(); v != nil && v.Type == "string" {
		a.strDraft.Set(formatStringValue(v.Str, mode))
	}
}

// displayText is the text of the value on screen: the string draft (as
// formatted), or the entries of a collection as "field : value" lines.
func (a *App) displayText() string {
	v := a.val.Peek()
	if v == nil {
		return ""
	}
	if v.Type == "string" {
		return a.strDraft.Peek()
	}
	lines := make([]string, 0, len(v.Pairs))
	for _, p := range v.Pairs {
		lines = append(lines, p.Field+" : "+p.Value)
	}
	return strings.Join(lines, "\n")
}

// copyValue copies the value on screen to the clipboard.
func (a *App) copyValue() {
	if a.c == nil {
		return
	}
	if a.val.Peek() == nil {
		return
	}
	a.c.Clipboard().SetText(a.displayText())
	a.c.Toast("Value copied")
	a.flashCopyDone()
}

func (a *App) flashCopyDone() {
	c := a.c
	if c == nil {
		return
	}
	a.copyDone.Set(true)
	time.AfterFunc(1400*time.Millisecond, func() {
		c.Post(func() { a.copyDone.Set(false) })
	})
}

// copyKeyName copies the selected key's name to the clipboard.
func (a *App) copyKeyName() {
	key := a.selKey.Peek()
	if key == "" || a.c == nil {
		return
	}
	a.c.Clipboard().SetText(key)
	a.c.Toast("Key name copied")
}

// editValue is the header's pencil action: it turns on writable mode (with
// the usual confirmation) and puts the caret in the value editor.
func (a *App) editValue() {
	if a.val.Peek() == nil {
		return
	}
	if !a.writable.Peek() {
		a.confirmWrite.Set(true)
		return
	}
	if a.focusEditor != nil {
		a.focusEditor()
	}
}

// refreshStats reads INFO and the slow log for the overview and the server
// info card.
func (a *App) refreshStats() {
	if a.conn == nil {
		return
	}
	conn, version := a.conn, a.conn.Info().Version
	a.statsBusy.Set(true)
	runSession(a, a.activeGen, 6*time.Second,
		func(ctx context.Context, conn *redisx.Conn) (redisx.Stats, error) {
			return conn.Stats(ctx), nil
		},
		func(st redisx.Stats, _ error) {
			if a.conn != conn {
				return
			}
			a.statsBusy.Set(false)
			a.stats.Set(serverStats{
				Version:          version,
				UsedMemory:       st.UsedMemory,
				ConnectedClients: st.ConnectedClients,
				Uptime:           st.Uptime,
				TCPPort:          st.TCPPort,
				OpsPerSec:        st.OpsPerSec,
				Slowlog:          st.Slowlog,
				Updated:          time.Now(),
			})
		})
}

// toggleTheme pins the opposite appearance for the session.
func (a *App) toggleTheme() {
	if a.c == nil {
		return
	}
	dark := a.c.Theme().Dark
	if dark {
		a.themePref.Set("light")
		a.c.SetTheme(lightTheme())
	} else {
		a.themePref.Set("dark")
		a.c.SetTheme(darkTheme())
	}
	a.darkNow = !dark
}

// requestWritable turns on writable mode: local connections switch at
// once, staging and production ask first (the design's safety rule).
func (a *App) requestWritable() {
	if a.writable.Peek() {
		return
	}
	a.confirmWrite.Set(true)
}

// setTTLPreset fills the TTL field from a preset button.
func (a *App) setTTLPreset(sec int64) {
	a.ttlInput.Set(itoa64(sec))
}

// ttlPreviewText is the live preview under the TTL input.
func (a *App) ttlPreviewText() string {
	v := a.val.Peek()
	cur := "No expiry"
	if v != nil && v.TTL > 0 {
		cur = "Current expiry: " + fmtTTL(v.TTL)
	}
	text := strings.TrimSpace(a.ttlInput.Peek())
	if text == "" {
		return cur + " · no expiry"
	}
	var n int64
	for _, r := range text {
		if r < '0' || r > '9' {
			return "Enter a whole number of seconds"
		}
		n = n*10 + int64(r-'0')
		if n > 1<<40 {
			break
		}
	}
	if n <= 0 {
		return "Enter a number of seconds greater than 0"
	}
	return cur + " · will expire in " + fmtTTL(n)
}

func itoa64(n int64) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [24]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

// refreshKeyAfterReload is used after a value reload triggered by the
// header's reload button: a toast confirms the refresh.
func (a *App) reloadValueWithToast() {
	if a.selKey.Peek() == "" {
		return
	}
	a.reloadValue()
	if a.c != nil {
		a.c.Toast("Value reloaded")
	}
}

var _ = redisx.SlowEntry{}
