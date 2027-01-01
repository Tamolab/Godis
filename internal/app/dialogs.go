package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// dialogs installs the modal dialogs of the window. They are made here,
// at the root of the view, and their content is built each time they open.
func (a *App) dialogs() {
	a.connDialogView()
	a.newKeyDialogView()
	a.keyOpsDialogs()
	a.streamAddDialogView()
	a.transferDialogs()
	a.alerts()
	a.aboutDialogView()
	a.donateDialogView()
	a.updateDialogView()
	a.entryDialogView()
}

// ---------------------------------------------------------------------------
// shared dialog tokens
// ---------------------------------------------------------------------------

// dlgPanelW is the width shared by the standard modal panel; dialogs that
// need a different width derive it with s.Of(dlgPanelStyle, s.Width(...)).
const dlgPanelW = 630

var (
	dlgBackdropStyle = s.Of(s.Background(cOverlayBg))

	dlgPanelStyle = s.Of(
		s.Width(dlgPanelW), s.MaxHeight(840), s.Radius(20), s.Padding(28, 30, 24),
		s.Background(cSurface),
		s.Shadow(
			s.BoxShadow{Y: 30, Blur: 90, Color: cDialogShadow},
			s.BoxShadow{Y: 6, Blur: 20, Color: cDialogShadow2},
		),
	)
	dlgSmallStyle = s.Of(dlgPanelStyle, s.Width(440))
	dlgEntryStyle = s.Of(dlgPanelStyle, s.Width(560), s.MaxHeight(560))
	dlgEntryArea  = s.Of(
		s.Width(s.Fill), s.MinWidth(0), s.Height(240),
		s.Padding(12, 14), s.Radius(10), s.BorderWidth(1), s.BorderColor(s.Transparent),
		s.Font(cMono), s.FontSize(12), s.LineHeight(1.6),
		s.Background(cFill), s.TextColor(cInk), s.BreakAll(true),
	)
	dlgTitleStyle   = s.Of(s.FontSize(20), s.FontWeight(s.Bold), s.LetterSpacing(-0.02), s.TextColor(cInk))
	dlgDescStyle    = s.Of(s.FontSize(12), s.TextColor(cInk2), s.LineHeight(1.6), s.Margin(8, 0, 22))
	dlgFieldLabel   = s.Of(s.FontSize(11.5), s.FontWeight(s.Semibold), s.TextColor(cInk2), s.Margin(0, 0, 7))
	dlgFieldLabelSm = s.Of(dlgFieldLabel, s.Margin(0, 0, 5))
	dlgRowLabel     = s.Of(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(cInk2), s.NoShrink(true))
	dlgFootStyle    = s.Of(s.Align(s.Center), s.Gap(10), s.Padding(4, 0, 0, 0))
	dlgNoteStyle    = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Start), s.Gap(10),
		s.Padding(12, 14), s.Radius(12), s.Background(cFill),
		s.FontSize(11.5), s.TextColor(cInk2), s.LineHeight(1.55),
	)
	dlgTextAreaStyle = s.Of(
		s.Width(s.Fill), s.MinWidth(0), s.MinHeight(84), s.MaxHeight(200),
		s.Padding(10, 13), s.Radius(10), s.BorderWidth(1), s.BorderColor(s.Transparent),
		s.Font(cMono), s.FontSize(12.5), s.Background(cFill), s.TextColor(cInk),
		s.PlaceholderColor(cPlaceholder), s.BreakAll(true),
		s.Hover(s.Background(cFillHover)),
		s.Focused(s.Background(cSurface), s.BorderColor(cFocusBorder)),
	)
	dlgJSONStyle = s.Of(
		s.Width(s.Fill), s.MinWidth(0), s.Height(200),
		s.Padding(12, 14), s.Radius(10), s.BorderWidth(1), s.BorderColor(s.Transparent),
		s.Font(cMono), s.FontSize(11), s.LineHeight(1.65),
		s.Background(cFill), s.TextColor(cInk2),
		s.Hover(s.Background(cFillHover)),
		s.Focused(s.Background(cSurface), s.BorderColor(cFocusBorder)),
	)
)

// dlgButtonClose is the small x in the top right of a dialog head.
func dlgButtonClose(close func()) ui.Element {
	return ui.Button("").Label("Close").Tooltip("Close").Style(iconBtnBareStyle).
		OnClick(close).Children(func() { ui.Icon(iconX).Style(s.Width(16), s.Height(16)) })
}

// dlgDialog builds a modal with the design's head, description and foot.
func (a *App) dlgDialog(open *ui.Signal[bool], panelStyle s.Attr, title, desc string, body, foot func()) {
	ui.DialogBase(open, func(back, panel ui.Element) {
		back.Style(dlgBackdropStyle)
		panel.Style(panelStyle)
		ui.Row().Style(s.Align(s.Start), s.Gap(12)).Children(func() {
			ui.Text(title).Style(dlgTitleStyle, s.Grow(1))
			dlgButtonClose(func() { open.Set(false) })
		})
		if desc != "" {
			ui.Text(desc).Style(dlgDescStyle)
		}
		body()
		ui.Row().Style(dlgFootStyle).Children(foot)
	})
}

// formRow places a 124px label beside a control, matching .form-row.
func formRow(label string, control func()) ui.Element {
	return ui.Row().Style(s.Align(s.Center), s.Gap(14), s.Margin(0, 0, 14)).Children(func() {
		ui.Text(label).Style(s.Width(124), dlgRowLabel)
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(0)).Children(control)
	})
}

// dlgField is a stacked label + control, matching .field.
func dlgField(label string, control func()) ui.Element {
	return ui.Column().Style(s.Gap(0), s.MinWidth(0), s.Margin(0, 0, 15)).Children(func() {
		ui.Text(label).Style(dlgFieldLabel)
		control()
	})
}

// dlgFieldSm is the tighter .field used in the connection dialog.
func dlgFieldSm(label string, control func()) ui.Element {
	return ui.Column().Style(s.Gap(0), s.MinWidth(0), s.Margin(0, 0, 11)).Children(func() {
		ui.Text(label).Style(dlgFieldLabelSm)
		control()
	})
}

// dlgError shows an inline error under a field.
func dlgError(err *ui.Signal[string]) {
	ui.Show(func() bool { return err.Get() != "" }, func() {
		ui.Text(err).Style(fldErr, s.Margin(4, 0, 0, 0))
	})
}

// segmentRow is a full-width segmented control with equal-sized choices.
func segmentRow(sig *ui.Signal[int], labels ...string) *ui.ChoiceElement {
	seg := ui.Segmented(sig, labels...)
	seg.Style(segmentedSmStyle)
	for i := range labels {
		seg.Choice(i).Style(segmentSmStyle)
	}
	return seg
}

// dlgPasswordInput is a password field with the eye toggle on the right.
func dlgPasswordInput(v *ui.Signal[string], placeholder, label string) ui.Element {
	shown := ui.NewSignal(false)
	return ui.Box().Style(s.Width(s.Fill), s.Height(36), s.Position(s.Relative)).Children(func() {
		ui.TextInput(v).Password(func() bool { return !shown.Get() }).Placeholder(placeholder).
			Style(inputSmStyle, s.Padding(0, 42, 0, 12)).Label(label)
		ui.Button("").Label("Show password").Tooltip("Show password").
			Style(
				s.Position(s.Absolute), s.Right(3), s.Top(3), s.Width(30), s.Height(30),
				s.Padding(0), s.Radius(7), s.BorderWidth(0), s.Background(s.Transparent),
				s.TextColor(cInk3), s.Align(s.Center), s.Justify(s.Center),
				s.Hover(s.Background(cFillHover), s.TextColor(cInk)),
			).OnClick(func() { shown.Set(!shown.Get()) }).
			Children(func() {
				ui.Icon(func() *ui.SVG {
					if shown.Get() {
						return iconEyeOff
					}
					return iconEye
				}).Style(s.Width(14), s.Height(14))
			})
	})
}
