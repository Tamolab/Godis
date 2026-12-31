package redisx

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ExportProfilesJSON marshals saved connections as indented JSON. With
// redact, secrets stay out: the Redis password, the sentinel's password
// and the SSH password and key passphrase are blanked.
func ExportProfilesJSON(ps []Profile, redact bool) ([]byte, error) {
	out := make([]Profile, len(ps))
	copy(out, ps)
	if redact {
		for i := range out {
			out[i].Password = ""
			out[i].SentinelPass = ""
			out[i].SSHPassword = ""
			out[i].SSHKeyPass = ""
		}
	}
	return json.MarshalIndent(out, "", "  ")
}

// ExportProfiles writes saved connections to path as JSON for moving them
// to another machine or keeping a backup. Secrets stay out of the file.
// It returns how many connections went.
func ExportProfiles(path string, ps []Profile) (int, error) {
	data, err := ExportProfilesJSON(ps, true)
	if err != nil {
		return 0, err
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return 0, err
		}
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return 0, err
	}
	return len(ps), nil
}

// ParseProfiles reads connections from JSON text. Each entry is
// normalized; entries that are not valid connections are counted in
// skipped instead of failing the whole text.
func ParseProfiles(data []byte) (profiles []Profile, skipped int, err error) {
	var raw []Profile
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, 0, errors.New("the file is not a valid connection list (JSON)")
	}
	seen := map[string]bool{}
	for _, p := range raw {
		p.Normalize()
		if err := p.validate(false); err != nil {
			skipped++
			continue
		}
		if p.ID == "" || seen[p.ID] {
			p.ID = NewID()
		}
		seen[p.ID] = true
		profiles = append(profiles, p)
	}
	return profiles, skipped, nil
}

// ImportProfiles reads connections from an exported file (or any
// connections.json).
func ImportProfiles(path string) (profiles []Profile, skipped int, err error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to read file: %w", err)
	}
	return ParseProfiles(data)
}

// ExpandHome turns a leading "~/" into the user's home directory.
func ExpandHome(path string) string {
	path = strings.TrimSpace(path)
	if path == "~" || strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			return filepath.Join(home, strings.TrimPrefix(path, "~"))
		}
	}
	return path
}
