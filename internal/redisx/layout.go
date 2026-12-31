package redisx

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// Layout is what the window remembers about how its panes are sized
// between sessions: the widths of the sidebar, the tree pane and the key
// list, in DIPs. A zero width means "not set" and keeps the default.
type Layout struct {
	SideWidth float32 `json:"sideWidth,omitempty"`
	TreeWidth float32 `json:"treeWidth,omitempty"`
	KeysWidth float32 `json:"keysWidth,omitempty"`
}

// LayoutPath is the file that keeps the pane widths.
func LayoutPath() string { return filepath.Join(ConfigDir(), "layout.json") }

// LoadLayout reads the saved pane widths. A missing or unreadable file is
// the zero Layout, which leaves every pane at its default.
func LoadLayout() Layout {
	l, _ := LoadLayoutFrom(LayoutPath())
	return l
}

// SaveLayout writes the pane widths with owner-only permissions.
func SaveLayout(l Layout) error { return SaveLayoutTo(LayoutPath(), l) }

// LoadLayoutFrom is LoadLayout from an explicit path.
func LoadLayoutFrom(path string) (Layout, error) {
	var l Layout
	data, err := os.ReadFile(path)
	if err != nil {
		return l, err
	}
	if err := json.Unmarshal(data, &l); err != nil {
		return Layout{}, err
	}
	return l, nil
}

// SaveLayoutTo is SaveLayout to an explicit path. The file is written
// beside its target and renamed into place, so a crash mid-write leaves
// the previous widths intact.
func SaveLayoutTo(path string, l Layout) error {
	data, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	return writeJSONAtomic(path, data, "layout-*.tmp")
}

// writeJSONAtomic writes data beside path and renames it into place, with
// owner-only permissions, so a crash mid-write leaves the previous file
// intact.
func writeJSONAtomic(path string, data []byte, pattern string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		_ = tmp.Close()
		_ = os.Remove(name)
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		_ = os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		_ = os.Remove(name)
		return err
	}
	return nil
}
