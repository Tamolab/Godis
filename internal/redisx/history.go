package redisx

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// MaxHistory is how many recent console commands are kept per connection.
const MaxHistory = 100

// maxHistoryProfiles caps how many connections the history file remembers.
const maxHistoryProfiles = 200

// HistoryPath is the file that keeps per-connection CLI command history.
func HistoryPath() string { return filepath.Join(ConfigDir(), "cli-history.json") }

// History maps connection IDs to their most recent commands, oldest first.
type History map[string][]string

// LoadHistory reads the saved console history. A missing, unreadable or
// corrupt file returns an empty History: history is best-effort.
func LoadHistory() History { h, _ := LoadHistoryFrom(HistoryPath()); return h }

// LoadHistoryFrom is LoadHistory from an explicit path. Entries are trimmed
// and capped so a hand-edited file cannot grow without bound.
func LoadHistoryFrom(path string) (History, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return History{}, err
	}
	var raw map[string][]string
	if err := json.Unmarshal(data, &raw); err != nil {
		return History{}, err
	}
	out := make(History, len(raw))
	for id, cmds := range raw {
		if id == "" || len(out) >= maxHistoryProfiles {
			continue
		}
		kept := make([]string, 0, min(len(cmds), MaxHistory))
		for _, cmd := range cmds {
			cmd = strings.TrimSpace(cmd)
			if cmd != "" {
				kept = append(kept, cmd)
			}
		}
		if n := len(kept); n > MaxHistory {
			kept = append([]string(nil), kept[n-MaxHistory:]...)
		}
		if len(kept) > 0 {
			out[id] = kept
		}
	}
	return out, nil
}

// SaveHistory writes the console history with owner-only permissions.
func SaveHistory(h History) error { return SaveHistoryTo(HistoryPath(), h) }

// SaveHistoryTo is SaveHistory to an explicit path, written atomically.
func SaveHistoryTo(path string, h History) error {
	if h == nil {
		h = History{}
	}
	clean := make(History, min(len(h), maxHistoryProfiles))
	for id, cmds := range h {
		if id == "" {
			continue
		}
		kept := append([]string(nil), cmds...)
		if n := len(kept); n > MaxHistory {
			kept = kept[n-MaxHistory:]
		}
		if len(kept) > 0 && len(clean) < maxHistoryProfiles {
			clean[id] = kept
		}
	}
	data, err := json.MarshalIndent(clean, "", "  ")
	if err != nil {
		return err
	}
	return writeJSONAtomic(path, append(data, '\n'), "cli-history-*.tmp")
}
