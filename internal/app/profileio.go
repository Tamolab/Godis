package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"godis/internal/redisx"
)

func (a *App) openNewConn() {
	a.dlgEdit = nil
	a.probeSeq++
	a.dlgProbeText.Set("")
	a.dlgProbeOK.Set(false)
	a.dlgOpen.Set(true)
}

func (a *App) openEditConn(p redisx.Profile) {
	cp := p
	a.dlgEdit = &cp
	a.probeSeq++
	a.dlgProbeText.Set("")
	a.dlgProbeOK.Set(false)
	a.dlgOpen.Set(true)
}

func (a *App) askDeleteProfile(p redisx.Profile) {
	cp := p
	a.pendingDel = &cp
	a.delProfName.Set(p.Name)
	a.delProfOpen.Set(true)
}

func (a *App) deleteProfile() {
	p := a.pendingDel
	a.pendingDel = nil
	if p == nil {
		return
	}
	if a.activeID.Peek() == p.ID {
		a.disconnect()
	}
	ps := a.profiles.Peek()
	out := make([]redisx.Profile, 0, len(ps))
	for _, x := range ps {
		if x.ID != p.ID {
			out = append(out, x)
		}
	}
	a.profiles.Set(out)
	a.persist()
	if a.c != nil {
		a.c.Toast("Deleted connection " + p.Name)
	}
}

// askExport opens the export dialog with the JSON preview of the saved
// connections (passwords redacted by default).
func (a *App) askExport() {
	a.ioRedact.Set(true)
	a.ioErr.Set("")
	a.refreshExportText()
	a.exportOpen.Set(true)
}

// refreshExportText rebuilds the JSON preview from the saved connections
// and the redaction switch.
func (a *App) refreshExportText() {
	data, err := redisx.ExportProfilesJSON(a.profiles.Peek(), a.ioRedact.Peek())
	if err != nil {
		a.ioErr.Set(friendlyErr(err))
		return
	}
	a.ioErr.Set("")
	a.ioText.Set(string(data))
}

// setRedact toggles whether the export leaves secrets out.
func (a *App) setRedact(on bool) {
	a.ioRedact.Set(on)
	a.refreshExportText()
}

// copyExportJSON puts the JSON preview on the clipboard.
func (a *App) copyExportJSON() {
	if a.c == nil {
		return
	}
	a.c.Clipboard().SetText(a.ioText.Peek())
	a.c.Toast("JSON copied")
}

// downloadExport asks where to save the JSON and writes it there.
func (a *App) downloadExport() {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		home = "."
	}
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Title:       "Export connections",
		DefaultPath: filepath.Join(home, "godis-connections.json"),
		Filters:     []mygo.FileFilter{{Name: "JSON", Extensions: []string{"json"}}},
	})
	if err != nil || strings.TrimSpace(path) == "" {
		return
	}
	a.exportToFile(path)
}

// exportToFile writes the connections (as redacted in the dialog) to path.
func (a *App) exportToFile(path string) {
	path = redisx.ExpandHome(path)
	data, err := redisx.ExportProfilesJSON(a.profiles.Peek(), a.ioRedact.Peek())
	if err != nil {
		a.ioErr.Set(friendlyErr(err))
		return
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			a.ioErr.Set(friendlyErr(err))
			return
		}
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		a.ioErr.Set(friendlyErr(err))
		return
	}
	a.exportOpen.Set(false)
	if a.c != nil {
		a.c.Toast(fmt.Sprintf("Exported %d connections", len(a.profiles.Peek())))
	}
}

func (a *App) askImport() {
	a.ioText.Set("")
	a.ioErr.Set("")
	a.importOpen.Set(true)
}

// chooseImportFile loads a .json file into the import box.
func (a *App) chooseImportFile() {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Title:   "Import connections",
		Filters: []mygo.FileFilter{{Name: "JSON", Extensions: []string{"json"}}},
	})
	if err != nil || len(paths) == 0 || strings.TrimSpace(paths[0]) == "" {
		return
	}
	path := paths[0]
	data, err := os.ReadFile(path)
	if err != nil {
		a.ioErr.Set("failed to read file: " + err.Error())
		return
	}
	a.ioErr.Set("")
	a.ioText.Set(string(data))
}

// applyImport reads the connections in the import box: entries with the
// same ID are updated (passwords missing from the text are kept), the
// rest are appended.
func (a *App) applyImport() {
	text := strings.TrimSpace(a.ioText.Peek())
	if text == "" {
		a.ioErr.Set("Paste connection JSON or choose a .json file")
		return
	}
	in, skipped, err := redisx.ParseProfiles([]byte(text))
	if err != nil {
		a.ioErr.Set(err.Error())
		return
	}
	if len(in) == 0 {
		a.ioErr.Set(fmt.Sprintf("No usable connections in the file (%d invalid skipped)", skipped))
		return
	}
	added, updated := a.mergeProfiles(in)
	a.importOpen.Set(false)
	if a.c != nil {
		n := added + updated
		noun := "connections"
		if n == 1 {
			noun = "connection"
		}
		msg := fmt.Sprintf("Imported %d %s", n, noun)
		if updated > 0 {
			msg += fmt.Sprintf(" (%d updated)", updated)
		}
		if skipped > 0 {
			msg += fmt.Sprintf(", %d invalid skipped", skipped)
		}
		a.c.Toast(msg)
	}
}

// mergeProfiles folds imported connections into the saved list and writes
// it: a connection with the same ID is updated (secrets the exported file
// does not carry are kept from the old one), any other is appended.
func (a *App) mergeProfiles(in []redisx.Profile) (added, updated int) {
	list := append([]redisx.Profile(nil), a.profiles.Peek()...)
	for _, p := range in {
		idx := -1
		for i := range list {
			if list[i].ID == p.ID {
				idx = i
				break
			}
		}
		if idx < 0 {
			list = append(list, p)
			added++
			continue
		}
		old := list[idx]
		if p.Password == "" {
			p.Password = old.Password
		}
		if p.SentinelPass == "" {
			p.SentinelPass = old.SentinelPass
		}
		if p.SSHPassword == "" {
			p.SSHPassword = old.SSHPassword
		}
		if p.SSHKeyPass == "" {
			p.SSHKeyPass = old.SSHKeyPass
		}
		list[idx] = p
		updated++
	}
	a.profiles.Set(list)
	a.persist()
	return added, updated
}

func (a *App) persist() {
	// A save now carries whatever a pending debounced one would have.
	if a.concTimer != nil {
		a.concTimer.Stop()
	}
	if err := a.save(a.profiles.Peek()); err != nil && a.c != nil {
		a.c.AddToast(ui.Toast{Type: "error", Title: "Failed to save connections", Description: err.Error()})
	}
}

// upsertProfile saves a new or edited connection. thenConnect opens it.
func (a *App) upsertProfile(p redisx.Profile, thenConnect bool) {
	ps := append([]redisx.Profile(nil), a.profiles.Peek()...)
	replaced := false
	for i := range ps {
		if ps[i].ID == p.ID {
			ps[i] = p
			replaced = true
		}
	}
	if !replaced {
		ps = append(ps, p)
	}
	a.profiles.Set(ps)
	a.persist()
	if thenConnect {
		a.activate(p)
	}
}
