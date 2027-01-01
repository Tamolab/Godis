package app

import (
	_ "embed"

	"github.com/egoist/mygo/ui"
)

// Icons are small stroke SVGs in the Lucide style, taken from the
// redesign mockup: MyGo tints them with the text color, so one icon
// serves light and dark themes alike.
func mustSVG(body string) *ui.SVG {
	const head = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">`
	return ui.MustParseSVG([]byte(head + body + `</svg>`))
}

func mustSVGStroke(body string, width float64) *ui.SVG {
	const head = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="`
	return ui.MustParseSVG([]byte(head + svgNum(width) + `">` + body + `</svg>`))
}

func svgNum(v float64) string {
	switch v {
	case 1.9:
		return "1.9"
	case 2.2:
		return "2.2"
	case 2.4:
		return "2.4"
	}
	return "2"
}

// brandLogoSVG is the official app mark from docs/brand/godis-logo.svg.
// Use ui.Image (not ui.Icon) so its own red gradient and white emblem
// colors are kept instead of being tinted to the text color.
//
//go:embed brand_logo.svg
var brandLogoData []byte

var brandLogoSVG = ui.MustParseSVG(brandLogoData)

var (
	// brand and navigation
	iconChevronRight = mustSVGStroke(`<path d="m9 6 6 6-6 6"/>`, 2.2)
	iconChevronDown  = mustSVG(`<path d="m6 9 6 6 6-6"/>`)
	iconChevronUp    = mustSVG(`<path d="m18 15-6-6-6 6"/>`)
	iconArrowRight   = mustSVG(`<path d="m9 18 6-6-6-6"/>`)
	iconPlus         = mustSVGStroke(`<path d="M12 5v14M5 12h14"/>`, 2.2)
	iconX            = mustSVG(`<path d="M18 6 6 18"/><path d="m6 6 12 12"/>`)
	iconCheck        = mustSVGStroke(`<path d="m5 13 4 4L19 7"/>`, 2.4)
	iconMore         = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="currentColor"><circle cx="5" cy="12" r="1.8"/><circle cx="12" cy="12" r="1.8"/><circle cx="19" cy="12" r="1.8"/></svg>`))

	// objects
	iconDatabase = mustSVG(`<ellipse cx="12" cy="5" rx="8" ry="3"/><path d="M4 5v14c0 1.7 3.6 3 8 3s8-1.3 8-3V5"/><path d="M4 12c0 1.7 3.6 3 8 3s8-1.3 8-3"/>`)
	iconShard    = mustSVG(`<rect width="20" height="8" x="2" y="2" rx="2"/><rect width="20" height="8" x="2" y="14" rx="2"/><path d="M6 6h.01"/><path d="M6 18h.01"/>`)
	iconServer   = mustSVGStroke(`<rect x="3" y="4" width="18" height="7" rx="2"/><rect x="3" y="13" width="18" height="7" rx="2"/><path d="M7 7.5h.01M7 16.5h.01"/>`, 1.9)
	iconFolder   = mustSVGStroke(`<path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2Z"/>`, 1.9)
	iconKey      = mustSVG(`<circle cx="8" cy="15" r="4"/><path d="m11 12 9-9m-3 0 3 3m-6 0 3 3"/>`)

	// toolbar and inspector actions
	iconSearch  = mustSVG(`<circle cx="11" cy="11" r="7"/><path d="m20 20-3.5-3.5"/>`)
	iconLock    = mustSVG(`<rect x="4" y="11" width="16" height="10" rx="2"/><path d="M8 11V7a4 4 0 0 1 8 0v4"/>`)
	iconUnlock  = iconLock
	iconPencil  = mustSVGStroke(`<path d="M12 20h9"/><path d="M16.5 3.5a2.1 2.1 0 0 1 3 3L7 19l-4 1 1-4Z"/>`, 1.9)
	iconCopy    = mustSVGStroke(`<rect x="9" y="9" width="11" height="11" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/>`, 1.9)
	iconRefresh = mustSVG(`<path d="M21 12a9 9 0 1 1-2.6-6.4"/><path d="M21 3v6h-6"/>`)
	iconClock   = mustSVG(`<circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/>`)
	iconTrash   = mustSVGStroke(`<path d="M3 6h18M8 6V4h8v2m-11 0 1 14h12l1-14"/><path d="M10 11v5m4-5v5"/>`, 1.9)
	iconPower   = mustSVG(`<path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4"/><path d="m16 17 5-5-5-5m5 5H9"/>`)
	iconCLI     = mustSVG(`<rect x="3" y="4" width="18" height="16" rx="2.5"/><path d="m7 9 3 3-3 3m5 0h4"/>`)
	iconMemory  = mustSVG(`<rect x="3" y="7" width="18" height="10" rx="2"/><path d="M7 11h.01M11 11h.01M15 11h.01"/>`)
	iconEye     = mustSVGStroke(`<path d="M2 12s3.6-7 10-7 10 7 10 7-3.6 7-10 7S2 12 2 12Z"/><circle cx="12" cy="12" r="3"/>`, 1.9)
	iconEyeOff  = mustSVGStroke(`<path d="M10.6 5.1A10.7 10.7 0 0 1 12 5c6.4 0 10 7 10 7a17.6 17.6 0 0 1-3.2 4.1M6.6 6.6C3.8 8.4 2 12 2 12s3.6 7 10 7c1.5 0 2.9-.3 4.1-.9"/><path d="M9.9 9.9a3 3 0 0 0 4.2 4.2M2 2l20 20"/>`, 1.9)
	iconInfo    = mustSVG(`<circle cx="12" cy="12" r="9"/><path d="M12 16v-4m0-4h.01"/>`)
	iconAlert   = mustSVG(`<path d="m10.3 3.9-8 14A2 2 0 0 0 4 21h16a2 2 0 0 0 1.7-3.1l-8-14a2 2 0 0 0-3.4 0Z"/><path d="M12 9v4m0 4h.01"/>`)
	iconImport  = mustSVGStroke(`<path d="M12 3v12m0 0-4-4m4 4 4-4"/><path d="M4 17v3h16v-3"/>`, 1.9)
	iconExport  = mustSVGStroke(`<path d="M12 15V3m0 0-4 4m4-4 4 4"/><path d="M4 17v3h16v-3"/>`, 1.9)
	iconMoon    = mustSVG(`<path d="M20.5 14.5A8.5 8.5 0 0 1 9.5 3.5a8.5 8.5 0 1 0 11 11Z"/>`)
	iconSun     = mustSVG(`<circle cx="12" cy="12" r="4"/><path d="M12 2v2m0 16v2M4.9 4.9l1.4 1.4m11.4 11.4 1.4 1.4M2 12h2m16 0h2M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4"/>`)
	iconHeart   = mustSVG(`<path d="M19 14c1.49-1.46 3-3.21 3-5.5A5.5 5.5 0 0 0 16.5 3c-1.76 0-3 .5-4.5 2-1.5-1.5-2.74-2-4.5-2A5.5 5.5 0 0 0 2 8.5c0 2.3 1.5 4.05 3 5.5l7 7Z"/>`)

	// window controls (Windows / Linux)
	iconMinimize = mustSVG(`<path d="M5 12h14"/>`)
	iconMaximize = mustSVG(`<rect width="14" height="14" x="5" y="5" rx="1.5"/>`)
)
