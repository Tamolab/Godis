package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"godis/internal/redisx"
)

// Font families bundled with the app (fonts.go).
const (
	cSans = "IBM Plex Sans"
	cMono = "IBM Plex Mono"
)

// Palette of the redesign (docs/godis-redesign.html): one white surface,
// soft gray fills and wells, three ink levels, and one coral accent.
// Every token is a LightDark pair so the same style serves both themes.
var (
	cSurface           = s.Palette.Background
	cFill              = s.Palette.Surface
	cFillHover         = s.Palette.SurfaceHover
	cFillPressed       = s.Palette.SurfacePressed
	cWell              = s.LightDark(s.Hex("#F6F8FB"), s.Hex("#1B2433"))
	cInk               = s.Palette.Text
	cInk2              = s.LightDark(s.Hex("#526077"), s.Hex("#A9B7CA"))
	cInk3              = s.Palette.TextMuted
	cAccent            = s.Palette.Accent
	cAccentHover       = s.Palette.AccentHover
	cAccentSoft        = s.LightDark(s.Hex("#FDECEE"), s.Hex("#3A2229"))
	cAccentSoft2       = s.LightDark(s.Hex("#FADCDD"), s.Hex("#4A2A32"))
	cAccentDisabledBg  = s.LightDark(s.Hex("#F3D5D7"), s.Hex("#3A2529"))
	cAccentDisabledInk = s.LightDark(s.Hex("#C09A9C"), s.Hex("#8A656B"))
	cAmber             = s.LightDark(s.Hex("#D9822B"), s.Hex("#F0A84A"))
	cAmberSoft         = s.LightDark(s.Hex("#FDF1E3"), s.Hex("#3B2C18"))
	cAmberGlow         = s.LightDark(s.RGBA(217, 130, 43, 0.16), s.RGBA(240, 168, 74, 0.18))
	cLive              = s.LightDark(s.Hex("#1FA57E"), s.Hex("#3BC49B"))
	cLiveSoft          = s.LightDark(s.Hex("#E6F5EF"), s.Hex("#1C3A33"))
	cWarn              = s.LightDark(s.Hex("#A66A17"), s.Hex("#E0A44E"))
	cGutter            = s.LightDark(s.Hex("#BCC6D4"), s.Hex("#52627A"))
	cPlaceholder       = s.LightDark(s.Hex("#A4B0C0"), s.Hex("#63748C"))
	cSwitchOff         = s.LightDark(s.Hex("#DDE3EC"), s.Hex("#334055"))
	cToastBg           = s.LightDark(s.Hex("#18212F"), s.Hex("#2A3546"))
	cOverlayBg         = s.LightDark(s.RGBA(20, 28, 42, 0.30), s.RGBA(0, 0, 0, 0.55))
	cFolder            = s.LightDark(s.Hex("#93A1B5"), s.Hex("#7C8DA6"))
	cStripe            = s.LightDark(s.RGBA(127, 142, 164, 0.05), s.RGBA(127, 142, 164, 0.06))
	cAccentRing        = s.LightDark(s.RGBA(217, 58, 66, 0.10), s.RGBA(240, 90, 98, 0.16))
	// Native focus indicator: a crisp 1px border instead of a spread shadow,
	// which the renderer draws with corner notches on rounded inputs.
	cFocusBorder       = s.LightDark(s.Hex("#9DB3D0"), s.Hex("#557095"))
	cFocusBorderSheet  = s.LightDark(s.Hex("#D4DFEC"), s.Hex("#354760"))
	cFocusBorderAccent = s.LightDark(s.Hex("#E9939A"), s.Hex("#A9525C"))
	cAccentShadow      = s.RGBA(217, 58, 66, 0.22)
	cAccentShadowHover = s.RGBA(217, 58, 66, 0.28)
	cPillShadow        = s.LightDark(s.RGBA(24, 33, 47, 0.07), s.RGBA(0, 0, 0, 0.35))
	cPillShadow2       = s.LightDark(s.RGBA(24, 33, 47, 0.05), s.RGBA(0, 0, 0, 0.22))
	cMenuShadow        = s.LightDark(s.RGBA(24, 33, 47, 0.16), s.RGBA(0, 0, 0, 0.50))
	cCardShadow        = s.LightDark(s.RGBA(24, 33, 47, 0.18), s.RGBA(0, 0, 0, 0.55))
	cDialogShadow      = s.LightDark(s.RGBA(15, 23, 38, 0.24), s.RGBA(0, 0, 0, 0.60))
	cDialogShadow2     = s.LightDark(s.RGBA(15, 23, 38, 0.08), s.RGBA(0, 0, 0, 0.30))
	cExplorerShadow    = s.LightDark(s.RGBA(24, 33, 47, 0.22), s.RGBA(0, 0, 0, 0.40))
	cKnobShadow        = s.RGBA(24, 33, 47, 0.20)

	// The explorer rail is tinted so it reads apart from the white
	// inspector; its controls sit on raised fields with a hairline border.
	cSidebar       = s.LightDark(s.Hex("#F3F6FA"), s.Hex("#101722"))
	cSidebarRaised = s.LightDark(s.Hex("#FFFFFF"), s.Hex("#222C3C"))
	cSidebarChip   = s.LightDark(s.Hex("#EEF2F7"), s.Hex("#2C384B"))
	cBorder        = s.Palette.Border
)

// lightTheme and darkTheme hand the window its two themes; the window
// follows the desktop appearance until the theme toggle pins one.
func lightTheme() *ui.Theme {
	t := *ui.LightTheme()
	t.Background = s.Hex("#FFFFFF")
	t.Surface = s.Hex("#F0F3F7")
	t.SurfaceHover = s.Hex("#E6EBF2")
	t.SurfacePressed = s.Hex("#DDE3EC")
	t.Border = s.Hex("#E3E8EF")
	t.BorderStrong = s.Hex("#BCC6D4")
	t.Text = s.Hex("#18212F")
	t.TextMuted = s.Hex("#8B98AB")
	t.Accent = s.Hex("#D93A42")
	t.AccentHover = s.Hex("#C22E36")
	t.AccentPressed = s.Hex("#B3282F")
	t.AccentText = s.Hex("#FFFFFF")
	t.InactiveAccent = s.Hex("#8B98AB")
	t.Danger = s.Hex("#D93A42")
	t.Warning = s.Hex("#D9822B")
	t.Success = s.Hex("#1FA57E")
	t.Selection = s.RGBA(217, 58, 66, 0.16)
	t.Focus = s.RGBA(217, 58, 66, 0.45)
	t.FocusRingWidth = 2
	t.FocusRingOffset = 1
	t.Scrollbar = s.RGBA(24, 33, 47, 0.18)
	t.Inverse = s.Hex("#18212F")
	t.InverseText = s.Hex("#FFFFFF")
	t.Radius = 9
	t.FontSize = 12.5
	t.Font = cSans
	t.Spacing = 4
	return &t
}

func darkTheme() *ui.Theme {
	t := *ui.DarkTheme()
	t.Background = s.Hex("#151C28")
	t.Surface = s.Hex("#222C3C")
	t.SurfaceHover = s.Hex("#2C384B")
	t.SurfacePressed = s.Hex("#364459")
	t.Border = s.Hex("#2A3648")
	t.BorderStrong = s.Hex("#52627A")
	t.Text = s.Hex("#EDF2F8")
	t.TextMuted = s.Hex("#73839A")
	t.Accent = s.Hex("#F05A62")
	t.AccentHover = s.Hex("#DC464F")
	t.AccentPressed = s.Hex("#C93E47")
	t.AccentText = s.Hex("#FFFFFF")
	t.InactiveAccent = s.Hex("#73839A")
	t.Danger = s.Hex("#F05A62")
	t.Warning = s.Hex("#F0A84A")
	t.Success = s.Hex("#3BC49B")
	t.Selection = s.RGBA(240, 90, 98, 0.26)
	t.Focus = s.RGBA(240, 90, 98, 0.55)
	t.FocusRingWidth = 2
	t.FocusRingOffset = 1
	t.Scrollbar = s.RGBA(255, 255, 255, 0.20)
	t.Inverse = s.Hex("#2A3546")
	t.InverseText = s.Hex("#FFFFFF")
	t.Radius = 9
	t.FontSize = 12.5
	t.Font = cSans
	t.Spacing = 4
	return &t
}

// Type chips: one tinted chip per Redis type, in both themes.
var (
	chipStrBg     = s.LightDark(s.Hex("#E5EFFB"), s.Hex("#1E3047"))
	chipStrInk    = s.LightDark(s.Hex("#3C6BA5"), s.Hex("#8AB8F0"))
	chipHashBg    = s.LightDark(s.Hex("#FBF0DD"), s.Hex("#3A2E1B"))
	chipHashInk   = s.LightDark(s.Hex("#9B671C"), s.Hex("#E8BD77"))
	chipListBg    = s.LightDark(s.Hex("#F0E9FA"), s.Hex("#2E2445"))
	chipListInk   = s.LightDark(s.Hex("#6F52A6"), s.Hex("#BBA4EE"))
	chipSetBg     = s.LightDark(s.Hex("#E1F4EC"), s.Hex("#18382F"))
	chipSetInk    = s.LightDark(s.Hex("#1D7A61"), s.Hex("#7AD4B4"))
	chipZSetBg    = s.LightDark(s.Hex("#FDE8E9"), s.Hex("#3D2328"))
	chipZSetInk   = s.LightDark(s.Hex("#B3444B"), s.Hex("#F0989E"))
	chipStreamBg  = s.LightDark(s.Hex("#E8EDF6"), s.Hex("#222E45"))
	chipStreamInk = s.LightDark(s.Hex("#4D5F82"), s.Hex("#9BB0D6"))
	chipOtherBg   = s.LightDark(s.RGBA(127, 142, 164, 0.12), s.RGBA(127, 142, 164, 0.18))
	chipOtherInk  = s.LightDark(s.Hex("#526077"), s.Hex("#A9B7CA"))
)

func typeColor(typ string) s.Color {
	switch typ {
	case "string":
		return chipStrInk
	case "hash":
		return chipHashInk
	case "list":
		return chipListInk
	case "set":
		return chipSetInk
	case "zset":
		return chipZSetInk
	case "stream":
		return chipStreamInk
	}
	return chipOtherInk
}

func typeTint(typ string) s.Color {
	switch typ {
	case "string":
		return chipStrBg
	case "hash":
		return chipHashBg
	case "list":
		return chipListBg
	case "set":
		return chipSetBg
	case "zset":
		return chipZSetBg
	case "stream":
		return chipStreamBg
	}
	return chipOtherBg
}

// shortType is the name a type chip shows.
func shortType(typ string) string {
	switch typ {
	case "string":
		return "str"
	case "hash", "list", "set", "zset", "stream":
		return typ
	case "":
		return "…"
	}
	return typ
}

// ---------------------------------------------------------------------------
// environment tags

// envOf returns the normalised environment of a profile: "local",
// "staging" or "prod".
func envOf(p redisx.Profile) string {
	switch p.Env {
	case "staging", "Staging", "STAGING":
		return "staging"
	case "prod", "Prod", "PROD", "production", "Production":
		return "prod"
	}
	return "local"
}

// envLabel is the text of an environment tag.
func envLabel(env string) string {
	switch env {
	case "staging":
		return "Staging"
	case "prod":
		return "Prod"
	}
	return "Local"
}

func envBg(env string) s.Color {
	switch env {
	case "staging":
		return cAmberSoft
	case "prod":
		return cAccentSoft
	}
	return cLiveSoft
}

func envInk(env string) s.Color {
	switch env {
	case "staging":
		return cAmber
	case "prod":
		return cAccent
	}
	return cLive
}
