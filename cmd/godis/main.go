// Godis is a Redis desktop client drawn by MyGo's native UI: connect to a
// standalone server, a sentinel master or a cluster, watch the key tree
// load layer by layer in the background, browse keys and edit them once
// writable mode is opened.
package main

import (
	"log"
	"os"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	"github.com/egoist/mygo/ui"

	"godis/internal/app"
	"godis/internal/redisx"
	"godis/internal/version"
)

func main() {
	mygo.App.SetName("Godis")
	mygo.App.SetVersion(version.Version)
	// The updater plugin supplies the native update window and background
	// checks against the GitHub releases configured in mygo.json. Homebrew
	// installs skip automatic checks and are upgraded through Homebrew so
	// its Caskroom records stay in step with the app on disk.
	brew := installedByHomebrew()
	mygo.Use(updater.New(updater.Options{DisableAutomaticChecks: brew}))
	// Passwords go to the system's credential store when it takes them;
	// connections.json keeps only the rest of each connection.
	redisx.SetSecretStore(keychain{s: mygo.Secrets})
	// A connections file that could not be parsed was moved aside; tell the
	// user about the backup once the window is up.
	profiles, warning := redisx.LoadProfilesReport()
	a := app.New(profiles, nil)
	a.SetStartupNotice(warning)
	if brew {
		a.SetUpdateChecker(nil, "Homebrew install — run: brew upgrade --cask godis")
	} else {
		a.SetUpdateChecker(updater.CheckForUpdates, "")
	}
	// Pane widths the user dragged last time, saved again as they change.
	a.SetLayout(redisx.LoadLayout())
	a.SetLayoutSaver(redisx.SaveLayout)
	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{
			Title: "Godis",
			// The view draws its own 58px top bar with traffic lights and
			// drags the window from there.
			TitleBarStyle:     mygo.TitleBarHidden,
			HideWindowButtons: true,
			Width:             1280,
			Height:            800,
			MinWidth:          960,
			MinHeight:         640,
			StateKey:          "main",
			Content:           ui.View(a.View),
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

// caskroomDirs are the Homebrew Caskroom locations checked by
// installedByHomebrew; tests replace them with temporary directories.
var caskroomDirs = []string{
	"/opt/homebrew/Caskroom/godis",
	"/usr/local/Caskroom/godis",
	"/home/linuxbrew/.linuxbrew/Caskroom/godis",
}

// installedByHomebrew reports whether Homebrew's Caskroom holds a Godis
// install. Such copies should be upgraded with `brew upgrade --cask godis`
// rather than through the in-app updater.
func installedByHomebrew() bool {
	for _, dir := range caskroomDirs {
		if _, err := os.Stat(dir); err == nil {
			return true
		}
	}
	return false
}
