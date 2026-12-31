package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"godis/internal/redisx"
)

// TestExportImportConnections: the connection actions menu exports the
// saved connections as JSON (without secrets when redacted) and the import
// dialog reads JSON back into the list, updating by ID rather than
// duplicating.
func TestExportImportConnections(t *testing.T) {
	var saves [][]redisx.Profile
	one := redisx.Profile{ID: "a1", Name: "one", Mode: redisx.ModeStandalone, Addrs: []string{"127.0.0.1:6379"}, Password: "s3cret",
		SSH: true, SSHHost: "jump.example.com:22", SSHUser: "u", SSHPassword: "sshpass", SSHAgent: true}
	one.Normalize()
	a := New([]redisx.Profile{one}, func(ps []redisx.Profile) error {
		saves = append(saves, append([]redisx.Profile(nil), ps...))
		return nil
	})
	tt := ui.NewTester(a.View, 1440, 900)
	defer tt.Close()
	tt.Frame()

	dir := t.TempDir()
	file := filepath.Join(dir, "export.json")

	// Export from the top-right menu (available once connected); here we
	// open the same dialog directly from the launcher. It previews the
	// redacted JSON and can copy it or write it to a file.
	a.askExport()
	tt.Frame()
	if !a.exportOpen.Peek() || !tt.HasText("Export connections") {
		t.Fatalf("export dialog not open")
	}
	preview := a.ioText.Peek()
	if !strings.Contains(preview, "jump.example.com:22") || !strings.Contains(preview, `"a1"`) {
		t.Errorf("export preview misses the connection:\n%s", preview)
	}
	for _, secret := range []string{"s3cret", "sshpass"} {
		if strings.Contains(preview, secret) {
			t.Errorf("export preview holds the secret %q", secret)
		}
	}
	// Unchecking redaction includes the secrets in the preview.
	a.setRedact(false)
	tt.Frame()
	if !strings.Contains(a.ioText.Peek(), "s3cret") || !strings.Contains(a.ioText.Peek(), "sshpass") {
		t.Errorf("unredacted export misses secrets:\n%s", a.ioText.Peek())
	}
	a.setRedact(true)
	a.exportToFile(file)
	pump(t, tt, "exported", func() bool { return !a.exportOpen.Peek() && fileExists(file) })
	data, _ := os.ReadFile(file)
	if !strings.Contains(string(data), "jump.example.com:22") || !strings.Contains(string(data), `"a1"`) {
		t.Errorf("exported file misses the connection:\n%s", data)
	}
	for _, secret := range []string{"s3cret", "sshpass"} {
		if strings.Contains(string(data), secret) {
			t.Errorf("exported file holds the secret %q", secret)
		}
	}

	// A bad export path shows the error inside the dialog.
	a.askExport()
	tt.Frame()
	a.exportToFile(filepath.Join(file, "child.json"))
	tt.Frame()
	if !a.exportOpen.Peek() || a.ioErr.Peek() == "" {
		t.Fatalf("export dialog should stay open with an error: %q", a.ioErr.Peek())
	}
	_ = tt.Click("Cancel")
	tt.Frame()

	// Import with a bad JSON string: an inline error, nothing changes.
	if err := tt.Click("Import connections from JSON"); err != nil {
		t.Fatalf("click import: %v", err)
	}
	tt.Frame()
	if !a.importOpen.Peek() || !tt.HasText("Import connections") {
		t.Fatalf("import dialog not open")
	}
	if err := tt.Focus("Import JSON"); err != nil {
		t.Fatal(err)
	}
	tt.Type("{not json")
	if err := tt.Click("Import connections"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.importOpen.Peek() || a.ioErr.Peek() == "" {
		t.Fatalf("bad JSON error = %q open=%v", a.ioErr.Peek(), a.importOpen.Peek())
	}

	// Importing the exported file's JSON: same ID → updated, no duplicate.
	if err := tt.Focus("Import JSON"); err != nil {
		t.Fatal(err)
	}
	tt.KeyPress(ui.Cmd, ui.KeyA)
	tt.Type(string(data))
	if err := tt.Click("Import connections"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, "imported", func() bool { return !a.importOpen.Peek() })
	ps := a.profiles.Peek()
	if len(ps) != 1 || ps[0].Name != "one" || ps[0].SSHHost != "jump.example.com:22" {
		t.Fatalf("profiles after import = %+v", ps)
	}
	// The secrets the file did not carry were kept from the existing one.
	if ps[0].Password != "s3cret" || ps[0].SSHPassword != "sshpass" || !ps[0].SSHAgent {
		t.Errorf("import should keep existing secrets: %+v", ps[0])
	}
	tt.Frame()
	if !tt.HasText("Imported 1 connection (1 updated)") {
		t.Errorf("import toast missing: %q", tt.Texts())
	}
	if len(saves) == 0 || len(saves[len(saves)-1]) != 1 {
		t.Errorf("import was not saved: %v", saves)
	}

	// A second file with a new connection adds it beside the first.
	other := filepath.Join(dir, "other.json")
	body := `[{"id":"a1","name":"one","addrs":["127.0.0.1:6379"],"ssh":true,"sshHost":"jump.example.com:22","sshUser":"u","sshAgent":true},` +
		`{"name":"two","mode":"cluster","addrs":["10.0.0.1:7001","10.0.0.2:7002"],"concurrency":9},` +
		`{"name":"broken","addrs":[]}]`
	if err := os.WriteFile(other, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	a.askImport()
	tt.Frame()
	if err := tt.Focus("Import JSON"); err != nil {
		t.Fatal(err)
	}
	tt.KeyPress(ui.Cmd, ui.KeyA)
	raw, err := os.ReadFile(other)
	if err != nil {
		t.Fatal(err)
	}
	tt.Type(string(raw))
	if err := tt.Click("Import connections"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, "imported more", func() bool { return !a.importOpen.Peek() })
	ps = a.profiles.Peek()
	if len(ps) != 2 || ps[1].Name != "two" || ps[1].Concurrency != redisx.MaxConcurrency || ps[1].Mode != redisx.ModeCluster {
		t.Fatalf("profiles after second import = %+v", ps)
	}
	tt.Frame()
	if !tt.HasText("Imported 2 connections (1 updated), 1 invalid skipped") {
		t.Errorf("second import toast missing: %q", tt.Texts())
	}
	if !tt.HasText("two") {
		t.Errorf("imported connection not listed: %q", tt.Texts())
	}
}
