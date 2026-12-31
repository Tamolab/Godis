package redisx

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExportImportProfiles(t *testing.T) {
	dir := t.TempDir()
	ps := []Profile{
		{Name: "local", Mode: ModeStandalone, Addrs: []string{"127.0.0.1:6379"}, Password: "pw1", SSH: true, SSHHost: "jump:22", SSHUser: "u", SSHPassword: "pw2", SSHKeyPass: "kp"},
		{Name: "cache", Mode: ModeSentinel, Addrs: []string{"10.0.0.1:26379"}, MasterName: "mymaster", SentinelPass: "pw3", SentinelUser: "s"},
	}
	for i := range ps {
		ps[i].Normalize()
	}
	out := filepath.Join(dir, "sub", "conns.json")
	n, err := ExportProfiles(out, ps)
	if err != nil || n != 2 {
		t.Fatalf("ExportProfiles = %d %v", n, err)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"pw1", "pw2", "pw3", "kp"} {
		if strings.Contains(string(data), secret) {
			t.Errorf("exported file holds the secret %q", secret)
		}
	}
	if st, _ := os.Stat(out); st.Mode().Perm()&0o077 != 0 {
		t.Errorf("exported file permissions = %o, want owner only", st.Mode().Perm())
	}

	got, skipped, err := ImportProfiles(out)
	if err != nil || skipped != 0 || len(got) != 2 {
		t.Fatalf("ImportProfiles = %d %d %v", len(got), skipped, err)
	}
	if got[0].Name != "local" || got[0].ID != ps[0].ID || got[0].Password != "" {
		t.Errorf("imported[0] = %+v", got[0])
	}
	if got[0].SSHHost != "jump:22" || got[0].SSHUser != "u" || !got[0].SSH {
		t.Errorf("imported SSH fields = %+v", got[0])
	}
	if got[1].Mode != ModeSentinel || got[1].MasterName != "mymaster" || got[1].SentinelUser != "s" {
		t.Errorf("imported[1] = %+v", got[1])
	}

	// Invalid entries are skipped, valid ones still import.
	mixed := filepath.Join(dir, "mixed.json")
	body := `[{"name":"ok","addrs":["127.0.0.1:6379"]},{"name":"bad","addrs":[]},{"name":"nosentinel","mode":"sentinel","addrs":["10.0.0.1:26379"]},{"name":"dup","addrs":["10.0.0.2:6379"]},{"name":"dup2","addrs":["10.0.0.3:6379"]}]`
	if err := os.WriteFile(mixed, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	got, skipped, err = ImportProfiles(mixed)
	if err != nil || len(got) != 3 || skipped != 2 {
		t.Fatalf("mixed import = %d imported, %d skipped, %v", len(got), skipped, err)
	}
	// An empty file or a non-list gives a clear error.
	junk := filepath.Join(dir, "junk.json")
	if err := os.WriteFile(junk, []byte(`{"not":"a list"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ImportProfiles(junk); err == nil || !strings.Contains(err.Error(), "connection list") {
		t.Errorf("junk file error = %v", err)
	}
	if _, _, err := ImportProfiles(filepath.Join(dir, "nope.json")); err == nil || !strings.Contains(err.Error(), "failed to read file") {
		t.Errorf("missing file error = %v", err)
	}
}

func TestExpandHome(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		t.Skip("no home directory")
	}
	if got := ExpandHome("~/godis.json"); got != filepath.Join(home, "godis.json") {
		t.Errorf("ExpandHome(~/godis.json) = %q", got)
	}
	if got := ExpandHome("  ~  "); got != home {
		t.Errorf("ExpandHome(~) = %q", got)
	}
	if got := ExpandHome("/tmp/x.json"); got != "/tmp/x.json" {
		t.Errorf("absolute path changed: %q", got)
	}
	if got := ExpandHome("rel/x.json"); got != "rel/x.json" {
		t.Errorf("relative path changed: %q", got)
	}
	if got := ExpandHome("~other/x"); got != "~other/x" {
		t.Errorf("a different user's home should stay as is: %q", got)
	}
}
