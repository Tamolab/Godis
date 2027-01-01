package app

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"godis/internal/updatecheck"
	"godis/internal/version"
)

// updateCheckTimeout bounds one request to GitHub from About.
const updateCheckTimeout = 15 * time.Second

// maxUpdateNotes is how much of the release notes the dialog shows.
const maxUpdateNotes = 1500

// checkForUpdates asks the configured checker for the latest release in the
// background and reports the outcome on the UI thread.
func (a *App) checkForUpdates() {
	if a.checkUpdates == nil || a.updateBusy.Peek() {
		return
	}
	c := a.c
	if c == nil {
		return
	}
	check := a.checkUpdates
	a.updateBusy.Set(true)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), updateCheckTimeout)
		defer cancel()
		res, err := check(ctx, version.Version)
		c.Post(func() {
			a.updateBusy.Set(false)
			a.showUpdateResult(res, err)
		})
	}()
}

// showUpdateResult shows a dialog for a newer release, or a toast when the
// app is up to date or the check failed.
func (a *App) showUpdateResult(res updatecheck.Result, err error) {
	if a.c == nil {
		return
	}
	if err != nil {
		a.c.AddToast(ui.Toast{
			Type:        "error",
			Title:       "Update check failed",
			Description: err.Error(),
			Timeout:     8 * time.Second,
		})
		return
	}
	if !res.Available {
		a.c.AddToast(ui.Toast{
			Title:       "You're up to date",
			Description: fmt.Sprintf("Godis %s is the latest version.", version.Version),
			Timeout:     5 * time.Second,
		})
		return
	}
	a.updateTitle.Set("Update available")
	a.updateDesc.Set(fmt.Sprintf("Godis %s is available — you're on %s. Open the release page to download the installer for your platform.", res.Latest, version.Version))
	a.updateNotes.Set(clipNotes(res.Notes, maxUpdateNotes))
	a.updateURL.Set(res.URL)
	a.aboutOpen.Set(false)
	a.updateOpen.Set(true)
}

// clipNotes trims release notes to at most max bytes without cutting a
// UTF-8 rune.
func clipNotes(s string, max int) string {
	s = strings.TrimSpace(s)
	if len(s) <= max {
		return s
	}
	cut := max
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return strings.TrimRight(s[:cut], " \n\t") + "…"
}
