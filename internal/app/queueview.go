package app

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"godis/internal/redisx"
	"godis/internal/tree"
)

// queueCardOverlay is the floating "Background Load Queue" card above the
// status bar, matching the design's bottom-left dialog.
func (a *App) queueCardOverlay() {
	ui.Overlay(func() {
		ui.Box().Style(
			s.Position(s.Absolute), s.Left(18), s.Bottom(38), s.Width(360),
			s.Padding(16), s.Radius(14), s.Background(cSurface),
			s.Shadow(s.BoxShadow{Y: 18, Blur: 50, Color: cCardShadow}),
		).Role(ui.RoleDialog).Label("Background Load Queue").Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Margin(0, 0, 8, 0)).Children(func() {
				ui.Text("Background Load Queue").Style(s.FontSize(12.5), s.FontWeight(s.Bold), s.Grow(1))
				ui.Button("").Label("Close").Tooltip("Close").Style(iconBtnBareStyle).OnClick(func() { a.queueOpen.Set(false) }).
					Children(func() { ui.Icon(iconX).Style(s.Width(12), s.Height(12)) })
			})
			ui.Text("Load on demand: opening a node scans its next level, up to the set number of workers at once. Jobs in the same level run in parallel; queued jobs run first-come, first-served.").Style(
				s.FontSize(11.5), s.TextColor(cInk2), s.LineHeight(1.55), s.Margin(0, 0, 12, 0))
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Margin(0, 0, 12, 0)).Children(func() {
				ui.Text("Workers").Style(s.FontSize(11.5), s.TextColor(cInk2), s.Grow(1))
				ui.Row().Style(s.Align(s.Center), s.Background(cFill), s.Radius(8), s.Padding(2), s.Gap(2)).Children(func() {
					minus := ui.Button("−").Label("Fewer workers").Tooltip("Fewer workers").Style(
						s.Width(26), s.Height(26), s.Padding(0), s.Radius(6), s.BorderWidth(0),
						s.Background(s.Transparent), s.TextColor(cInk2), s.FontSize(14), s.FontWeight(s.Semibold),
						s.Hover(s.Background(cSurface), s.TextColor(cInk),
							s.Shadow(s.BoxShadow{Y: 1, Blur: 3, Color: cPillShadow2}, s.BoxShadow{Y: 4, Blur: 12, Color: cPillShadow})),
					).Disabled(func() bool { return a.concFlow.Get() <= 1 })
					minus.OnClick(func() {
						a.concFlow.Set(max(1, a.concFlow.Peek()-1))
					})
					ui.Text(func() string { return itoa64(int64(a.concFlow.Get() + 0.5)) }).Style(
						s.MinWidth(26), s.Font(cMono), s.FontSize(11.5), s.FontWeight(s.Semibold), s.TextAlign(s.Center))
					plus := ui.Button("+").Label("More workers").Tooltip("More workers").Style(
						s.Width(26), s.Height(26), s.Padding(0), s.Radius(6), s.BorderWidth(0),
						s.Background(s.Transparent), s.TextColor(cInk2), s.FontSize(14), s.FontWeight(s.Semibold),
						s.Hover(s.Background(cSurface), s.TextColor(cInk),
							s.Shadow(s.BoxShadow{Y: 1, Blur: 3, Color: cPillShadow2}, s.BoxShadow{Y: 4, Blur: 12, Color: cPillShadow})),
					).Disabled(func() bool { return a.concFlow.Get() >= float64(redisx.MaxConcurrency) })
					plus.OnClick(func() {
						a.concFlow.Set(min(float64(redisx.MaxConcurrency), a.concFlow.Peek()+1))
					})
				})
			})
			ui.Dynamic(a.queueBody)
		})
	})
}

func (a *App) queueConcurrency(q tree.QueueInfo) int {
	if q.Concurrency > 0 {
		return q.Concurrency
	}
	if c := int(a.concFlow.Get() + 0.5); c > 0 {
		return c
	}
	return a.concurrency
}

func (a *App) queueBody() {
	q := a.queue.Get()
	conc := a.queueConcurrency(q)
	if q.Done || (len(q.Active) == 0 && len(q.Layers) == 0) {
		ui.Text("No background jobs right now").Style(s.FontSize(11.5), s.TextColor(cInk3))
		ui.Text(fmt.Sprintf("%d scans done · %d workers", q.Scanned, conc)).Style(
			s.Font(cMono), s.FontSize(10), s.TextColor(cInk3), s.Margin(10, 0, 0, 0))
		return
	}
	ui.Column().Style(s.Width(s.Fill)).Children(func() {
		ui.Text("Scanning").Style(s.FontSize(10), s.FontWeight(s.Semibold), s.TextColor(cInk3), s.Margin(0, 0, 5, 0))
		if len(q.Active) == 0 {
			ui.Text("(waiting for earlier levels)").Style(s.FontSize(11), s.TextColor(cInk3))
		}
		for _, j := range q.Active {
			label := j.Name
			if j.Path != "" {
				label = j.Path
			}
			ui.Row().Style(s.Gap(7), s.Align(s.Center), s.Padding(4, 0), s.Width(s.Fill)).Children(func() {
				ui.Spinner().Style(s.Width(9), s.Height(9), s.TextColor(cAccent), s.NoShrink(true))
				ui.Text(short(label)).Style(s.Font(cMono), s.FontSize(10.5), s.TextColor(cInk2),
					s.SingleLine(true), s.Grow(1), s.MinWidth(0))
				ui.Text(fmt.Sprintf("Level %d", j.Depth)).Style(s.FontSize(10), s.TextColor(cInk3), s.NoWrap(true))
				ui.Button("Stop").Label("Stop scan").Tooltip("Stop this scan").Style(
					btnStyle, s.Height(22), s.Padding(0, 7), s.FontSize(10),
					s.Background(cSurface), s.TextColor(cAccent),
				).OnClick(func() { a.stopJob(j.NodeID) })
			})
		}
		if len(q.Layers) > 0 {
			ui.Text("Queued").Style(s.FontSize(10), s.FontWeight(s.Semibold), s.TextColor(cInk3),
				s.Margin(10, 0, 5, 0))
			for _, lq := range q.Layers {
				ui.Row().Style(s.Gap(7), s.Align(s.Center), s.Padding(4, 0), s.Width(s.Fill)).Children(func() {
					ui.Box().Style(s.Width(6), s.Height(6), s.Radius(999), s.Background(cAccent), s.NoShrink(true))
					ui.Text(fmt.Sprintf("Level %d", lq.Depth)).Style(s.Font(cMono), s.FontSize(10.5),
						s.TextColor(cInk2), s.Grow(1))
					ui.Text(fmt.Sprintf("%d job(s)", lq.Count)).Style(s.FontSize(10), s.TextColor(cInk3), s.NoWrap(true))
				})
			}
			if q.User > 0 {
				ui.Text(fmt.Sprintf("%d of them were prioritized because you opened a node", q.User)).Style(
					s.FontSize(10.5), s.TextColor(cInk3), s.Margin(4, 0, 0, 0))
			}
		}
		ui.Text(fmt.Sprintf("%d scans done · %d workers · current level %d", q.Scanned, conc, q.Layer)).Style(
			s.Font(cMono), s.FontSize(10), s.TextColor(cInk3), s.Margin(10, 0, 0, 0))
	})
}

// ---------------------------------------------------------------------------
// server info card
// ---------------------------------------------------------------------------

func (a *App) monitorCardOverlay() {
	ui.Overlay(func() {
		ui.Box().Style(
			s.Position(s.Absolute), s.Right(18), s.Bottom(38), s.Width(340),
			s.Padding(16), s.Radius(14), s.Background(cSurface),
			s.Shadow(s.BoxShadow{Y: 18, Blur: 50, Color: cCardShadow}),
		).Role(ui.RoleDialog).Label("Server Info").Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Margin(0, 0, 14, 0)).Children(func() {
				ui.Box().Style(s.Width(6), s.Height(6), s.Radius(999), s.Background(cLive), s.NoShrink(true))
				ui.Text("Server Info").Style(s.FontSize(12.5), s.FontWeight(s.Bold), s.Grow(1))
				ui.Button("").Label("Refresh").Tooltip("Refresh").Style(iconBtnBareStyle).OnClick(func() {
					a.refreshStats()
					if a.c != nil {
						a.c.Toast("Server Info refreshed")
					}
				}).Children(func() { ui.Icon(iconRefresh).Style(s.Width(12), s.Height(12)) })
				ui.Button("").Label("Close").Tooltip("Close").Style(iconBtnBareStyle).OnClick(func() { a.monitorOpen.Set(false) }).
					Children(func() { ui.Icon(iconX).Style(s.Width(12), s.Height(12)) })
			})
			// Stats arrive after the card opens (and again on Refresh), so
			// the metrics and slow log rebuild whenever the snapshot changes.
			ui.Dynamic(func() {
				st := a.stats.Get()
				metrics := []struct{ label, value string }{
					{"QPS · ops/sec", orDash(st.OpsPerSec)},
					{"Used memory", orDash(st.UsedMemory)},
					{"Connected clients", orDash(st.ConnectedClients)},
					{"Uptime", orDash(st.Uptime)},
				}
				ui.Box().Style(s.Columns(s.Repeat(2, s.Fr(1))), s.Gap(8)).Children(func() {
					for _, m := range metrics {
						m := m
						ui.Column().Style(s.Padding(10, 12), s.Radius(9), s.Background(cWell), s.MinWidth(0)).Children(func() {
							ui.Text(m.label).Style(s.FontSize(10), s.TextColor(cInk3), s.NoWrap(true))
							ui.Text(m.value).Style(s.Font(cMono), s.FontSize(15), s.FontWeight(s.Semibold),
								s.Margin(3, 0, 0, 0), s.SingleLine(true))
						})
					}
				})
				if nodes := a.connInfo().Nodes; len(nodes) > 0 {
					ui.Text(fmt.Sprintf("Cluster nodes · %d", len(nodes))).Style(s.FontSize(11), s.FontWeight(s.Semibold),
						s.TextColor(cInk2), s.Margin(16, 0, 8, 0))
					ui.Column().Style(s.Gap(4), s.Width(s.Fill)).Children(func() {
						for _, n := range nodes {
							n := n
							role, roleColor, detail := "replica", cInk3, "replica of "+n.Master
							if n.Role == "master" {
								role, roleColor, detail = "master", cLive, fmt.Sprintf("%d slots", n.Slots)
							}
							ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Padding(6, 9), s.Radius(7),
								s.Background(cWell), s.Width(s.Fill), s.MinWidth(0)).Children(func() {
								ui.Text(role).Style(s.Font(cMono), s.FontSize(9.5), s.FontWeight(s.Semibold),
									s.TextColor(roleColor), s.Width(46), s.NoShrink(true))
								ui.Text(n.Addr).Style(s.Font(cMono), s.FontSize(10), s.TextColor(cInk2),
									s.SingleLine(true), s.Grow(1), s.MinWidth(0)).Tooltip(n.Addr + " · " + detail)
							})
						}
					})
				}
			})
			ui.Text("Slow log · SLOWLOG GET").Style(s.FontSize(11), s.FontWeight(s.Semibold),
				s.TextColor(cInk2), s.Margin(16, 0, 8, 0))
			ui.ScrollView().Style(s.MaxHeight(130), s.Width(s.Fill)).Children(func() {
				ui.Dynamic(func() {
					st := a.stats.Get()
					ui.Column().Style(s.Gap(5), s.Width(s.Fill)).Children(func() {
						if len(st.Slowlog) == 0 {
							ui.Text("No slow log entries").Style(s.FontSize(11), s.TextColor(cInk3), s.Padding(6, 0, 0, 0))
							return
						}
						for _, e := range st.Slowlog {
							e := e
							ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Padding(6, 9), s.Radius(7),
								s.Background(cWell), s.Width(s.Fill), s.MinWidth(0)).Children(func() {
								ui.Text(fmt.Sprintf("%dms", e.Micros)).Style(s.Font(cMono), s.FontSize(10),
									s.FontWeight(s.Semibold), s.TextColor(cAmber), s.NoShrink(true))
								ui.Text(e.Command).Style(s.Font(cMono), s.FontSize(10), s.TextColor(cInk2),
									s.SingleLine(true), s.Grow(1), s.MinWidth(0))
							})
						}
					})
				})
			})
			ui.Row().Style(s.Margin(10, 0, 0, 0), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				ui.Text(func() string {
					if st := a.stats.Get(); !st.Updated.IsZero() {
						return "Updated " + st.Updated.Format("15:04:05")
					}
					return "Refreshing…"
				}).Style(s.Font(cMono), s.FontSize(10), s.TextColor(cInk3))
				ui.Text(a.addrLabel).Style(s.Font(cMono), s.FontSize(10), s.TextColor(cInk3), s.SingleLine(true))
			})
		})
	})
}

func orDash(v string) string {
	if v == "" {
		return "—"
	}
	return v
}

var _ = tree.QueueInfo{}
