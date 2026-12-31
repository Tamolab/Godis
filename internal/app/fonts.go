package app

import (
	"embed"
	"sync"

	"github.com/egoist/mygo/ui"
)

// The interface is set in IBM Plex Sans and IBM Plex Mono, bundled with
// the app (SIL Open Font License, see fonts/OFL.txt) so both themes look
// the same on every machine.
//
//go:embed fonts/*.ttf
var fontFiles embed.FS

var registerFontsOnce sync.Once

// registerFonts hands every bundled weight to the text engine under its
// family name; weights of one family are matched by FontWeight.
func registerFonts() {
	registerFontsOnce.Do(func() {
		for _, f := range []struct {
			file   string
			family string
		}{
			{"IBMPlexSans-Regular.ttf", cSans},
			{"IBMPlexSans-Medium.ttf", cSans},
			{"IBMPlexSans-SemiBold.ttf", cSans},
			{"IBMPlexSans-Bold.ttf", cSans},
			{"IBMPlexMono-Regular.ttf", cMono},
			{"IBMPlexMono-Medium.ttf", cMono},
			{"IBMPlexMono-SemiBold.ttf", cMono},
		} {
			data, err := fontFiles.ReadFile("fonts/" + f.file)
			if err != nil {
				continue
			}
			_ = ui.RegisterFont(data, f.family)
		}
	})
}
