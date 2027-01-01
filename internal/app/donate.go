package app

import (
	_ "embed"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// paypalURL is the developer's PayPal.me donation page.
const paypalURL = "https://www.paypal.com/paypalme/wanjun0"

// wechatQRData is the WeChat 赞赏 (donation) QR code shown in the support
// dialog and in the README, cropped from images/wechat-like.jpg.
//
//go:embed assets/wechat-donate.png
var wechatQRData []byte

var wechatQRBitmap = func() *ui.Bitmap {
	b, err := ui.DecodeBitmap(wechatQRData)
	if err != nil {
		return nil
	}
	return b
}()

// donateDialogView lets the user support Godis through WeChat Pay or PayPal.
func (a *App) donateDialogView() {
	a.dlgDialog(a.donateOpen, s.Of(dlgSmallStyle, s.Width(480)),
		"Support Godis",
		"If Godis saves you time, consider buying the developer a coffee — every contribution helps keep it free and maintained.",
		func() {
			ui.Row().Style(s.Gap(12), s.Align(s.Start), s.Margin(0, 0, 18, 0)).Children(func() {
				// WeChat Pay: scan the embedded 赞赏 QR code.
				ui.Column().Style(
					s.Grow(1), s.MinWidth(0), s.Gap(9), s.Align(s.Center),
					s.Padding(14, 12, 16), s.Radius(14), s.Background(cWell),
				).Children(func() {
					ui.Text("WeChat Pay").Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(cInk))
					ui.Show(wechatQRBitmap != nil, func() {
						ui.Box().Style(
							s.Width(184), s.Height(184), s.Padding(6), s.Radius(10),
							s.Background(cSurface), s.Align(s.Center), s.Justify(s.Center),
						).Children(func() {
							ui.Image(wechatQRBitmap).Style(s.Width(s.Fill), s.Height(s.Fill))
						})
					})
					ui.Text("Scan with WeChat").Style(s.FontSize(11), s.TextColor(cInk3), s.Align(s.Center))
				})
				// PayPal: open the donation page in the system browser.
				ui.Column().Style(
					s.Grow(1), s.MinWidth(0), s.Gap(10), s.Padding(14, 12, 16),
					s.Radius(14), s.Background(cWell),
				).Children(func() {
					ui.Text("PayPal").Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(cInk))
					ui.Text("Prefer PayPal? Open the donation page in your browser to send a one-time contribution.").Style(
						s.FontSize(11.5), s.TextColor(cInk2), s.LineHeight(1.55))
					ui.Box().Style(s.Grow(1))
					ui.Button("Open PayPal").Style(primaryBtnStyle, s.Width(s.Fill), s.Height(32), s.FontSize(12)).
						OnClick(func() {
							a.donateOpen.Set(false)
							if a.c != nil {
								a.c.OpenURL(paypalURL)
							}
						})
				})
			})
		},
		func() {
			ui.Spacer()
			ui.Button("Close").Style(ghostBtnStyle).OnClick(func() { a.donateOpen.Set(false) })
		},
	)
}
