package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"godis/internal/redisx"
)

// askExportKey opens a native save dialog and writes the selected key's
// full value as a JSON file. It is read-only on the Redis server.
func (a *App) askExportKey() {
	key := a.selKey.Peek()
	if key == "" || a.conn == nil {
		return
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		home = "."
	}
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Title:       "Export key",
		DefaultPath: filepath.Join(home, exportKeyFilename(key)),
		Filters:     []mygo.FileFilter{{Name: "JSON", Extensions: []string{"json"}}},
	})
	if err != nil || strings.TrimSpace(path) == "" {
		return
	}
	a.exportKeyTo(path, a.curScope, key)
}

// exportKeyTo reads the key through the active session and writes its
// JSON export to path. Kept separate from the native dialog so tests can
// exercise the whole export with a temporary file.
func (a *App) exportKeyTo(path string, scope redisx.Scope, key string) {
	if a.conn == nil || key == "" {
		return
	}
	runSession(a, a.activeGen, 15*time.Second,
		func(ctx context.Context, conn *redisx.Conn) ([]byte, error) {
			ex, err := conn.ExportKey(ctx, scope, key)
			if err != nil {
				return nil, err
			}
			return redisx.EncodeKeyExport(ex)
		},
		func(data []byte, err error) {
			if err != nil {
				if a.c != nil {
					a.c.AddToast(ui.Toast{Type: "error", Title: "Export failed", Description: friendlyErr(err)})
				}
				return
			}
			path = redisx.ExpandHome(path)
			if dir := filepath.Dir(path); dir != "" && dir != "." {
				if err := os.MkdirAll(dir, 0o700); err != nil {
					a.exportKeyError(err)
					return
				}
			}
			if err := os.WriteFile(path, data, 0o600); err != nil {
				a.exportKeyError(err)
				return
			}
			if a.c != nil {
				a.c.Toast("Exported " + short(key))
			}
		})
}

func (a *App) exportKeyError(err error) {
	if a.c != nil {
		a.c.AddToast(ui.Toast{Type: "error", Title: "Export failed", Description: friendlyErr(err)})
	}
}

// exportKeyFilename turns a Redis key into a safe, recognizable .json name.
func exportKeyFilename(key string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(key) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' || r == '.':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	name := strings.Trim(b.String(), "_.")
	if len(name) > 60 {
		name = strings.TrimRight(name[:60], "_.")
	}
	if name == "" {
		name = "key"
	}
	return fmt.Sprintf("godis-%s.json", name)
}
