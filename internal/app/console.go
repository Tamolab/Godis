package app

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"godis/internal/redisx"
)

// resetConsole flushes the command history to disk and clears the
// console's in-memory output, as a new session or a disconnect does.
func (a *App) resetConsole() {
	a.flushConsoleHistory()
	a.consoleSeq = 0
	a.consoleHist = nil
	a.consoleIdx = -1
	a.consoleInput.Set("")
	a.consoleBusy.Set(false)
	a.consoleOut.Set([]consoleEntry{})
}

func (a *App) historyPath() string {
	if a.consoleHistPath != "" {
		return a.consoleHistPath
	}
	// Most tests construct App directly; do not write into the developer's
	// real ~/.godis/cli-history.json. Tests that exercise persistence set
	// consoleHistPath explicitly.
	if testing.Testing() {
		return os.DevNull
	}
	return redisx.HistoryPath()
}

// loadConsoleHistory restores the saved commands of profileID for up/down
// recall in the CLI drawer.
func (a *App) loadConsoleHistory(profileID string) {
	a.consoleHistory, _ = redisx.LoadHistoryFrom(a.historyPath())
	if a.consoleHistory == nil {
		a.consoleHistory = redisx.History{}
	}
	a.consoleHistID = profileID
	a.consoleHist = append([]string(nil), a.consoleHistory[profileID]...)
	a.consoleIdx = -1
}

// scheduleConsoleHistorySave debounces the file write so a burst of commands
// does not rewrite the file for every line.
func (a *App) scheduleConsoleHistorySave() {
	if a.consoleHistID == "" {
		return
	}
	if a.consoleHistTmr != nil {
		a.consoleHistTmr.Stop()
	}
	c := a.c
	a.consoleHistTmr = time.AfterFunc(600*time.Millisecond, func() {
		if c != nil {
			c.Post(a.saveConsoleHistory)
		} else {
			a.saveConsoleHistory()
		}
	})
}

// flushConsoleHistory saves pending commands before a session ends.
func (a *App) flushConsoleHistory() {
	if a.consoleHistTmr != nil {
		a.consoleHistTmr.Stop()
		a.consoleHistTmr = nil
	}
	a.saveConsoleHistory()
	a.consoleHistID = ""
}

func (a *App) saveConsoleHistory() {
	if a.consoleHistID == "" {
		return
	}
	if a.consoleHistory == nil {
		a.consoleHistory = redisx.History{}
	}
	cmds := append([]string(nil), a.consoleHist...)
	if len(cmds) > redisx.MaxHistory {
		cmds = cmds[len(cmds)-redisx.MaxHistory:]
	}
	a.consoleHistory[a.consoleHistID] = cmds
	_ = redisx.SaveHistoryTo(a.historyPath(), a.consoleHistory)
}

// openConsole toggles the CLI drawer.
func (a *App) openConsole() {
	if a.conn == nil {
		return
	}
	a.consoleOpen.Set(!a.consoleOpen.Peek())
}

// execConsole runs the typed command off the main thread and appends its
// reply to the output.
func (a *App) execConsole() {
	line := strings.TrimSpace(a.consoleInput.Peek())
	if line == "" || a.consoleBusy.Peek() {
		return
	}
	if a.conn == nil {
		return
	}
	a.consoleInput.Set("")
	if len(a.consoleHist) == 0 || a.consoleHist[len(a.consoleHist)-1] != line {
		a.consoleHist = append(a.consoleHist, line)
		if len(a.consoleHist) > redisx.MaxHistory {
			a.consoleHist = a.consoleHist[len(a.consoleHist)-redisx.MaxHistory:]
		}
		a.scheduleConsoleHistorySave()
	}
	a.consoleIdx = -1
	args, err := redisx.SplitArgs(line)
	if err != nil {
		a.appendConsole(line, "Cannot parse command: "+err.Error(), true)
		return
	}
	if len(args) == 0 {
		return
	}
	a.consoleBusy.Set(true)
	scope, gen := a.curScope, a.activeGen
	runSession(a, gen, 10*time.Second,
		func(ctx context.Context, conn *redisx.Conn) (string, error) {
			return conn.Exec(ctx, scope, args)
		},
		func(out string, err error) {
			a.consoleBusy.Set(false)
			if err != nil {
				a.appendConsole(line, friendlyErr(err), true)
				return
			}
			a.appendConsole(line, out, false)
		})
}

// consoleOutMax is the most of one reply the console keeps and shows: a
// KEYS * on a big database can return megabytes, and laying that out as
// one text would stall the window.
const consoleOutMax = 200 << 10

func (a *App) appendConsole(cmd, out string, isErr bool) {
	if cut, truncated := truncateText(out, consoleOutMax); truncated {
		out = fmt.Sprintf("%s\n… (output too long, truncated: %s total, showing first %s)", cut, formatBytes(int64(len(out))), formatBytes(consoleOutMax))
	}
	a.consoleSeq++
	es := append(append([]consoleEntry(nil), a.consoleOut.Peek()...), consoleEntry{Seq: a.consoleSeq, Cmd: cmd, Out: out, Err: isErr})
	if len(es) > 60 {
		es = es[len(es)-60:]
	}
	a.consoleOut.Set(es)
}

// truncateText cuts s to at most max bytes without splitting a UTF-8
// character, reporting whether it cut.
func truncateText(s string, max int) (string, bool) {
	if len(s) <= max {
		return s, false
	}
	cut := max
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut], true
}

// consoleStep moves through the command history: dir is -1 for older, +1
// for newer. It returns the text to put in the field.
func (a *App) consoleStep(dir int) string {
	if len(a.consoleHist) == 0 {
		return ""
	}
	switch {
	case dir < 0:
		if a.consoleIdx == -1 {
			a.consoleIdx = len(a.consoleHist) - 1
		} else if a.consoleIdx > 0 {
			a.consoleIdx--
		}
		return a.consoleHist[a.consoleIdx]
	default:
		if a.consoleIdx == -1 {
			return ""
		}
		if a.consoleIdx < len(a.consoleHist)-1 {
			a.consoleIdx++
			return a.consoleHist[a.consoleIdx]
		}
		a.consoleIdx = -1
		return ""
	}
}

// ---------------------------------------------------------------------------
// CLI drawer
// ---------------------------------------------------------------------------

func (a *App) cliDrawer() {
	ui.Show(a.consoleOpen, func() {
		ui.Column().Style(
			s.Height(254), s.Margin(0, 28, 16), s.Radius(14), s.Background(cWell),
			s.Overflow(s.Clip),
		).Children(func() {
			ui.Row().Style(s.Height(38), s.Padding(0, 14), s.Gap(9), s.Align(s.Center)).Children(func() {
				ui.Text("CLI").Style(s.FontSize(11.5), s.FontWeight(s.Semibold), s.TextColor(cInk2))
				ui.Text(a.addrLabel).Style(s.Font(cMono), s.FontSize(10.5), s.TextColor(cInk3), s.SingleLine(true), s.MinWidth(0))
				ui.Spacer()
				ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
					ui.Button("Clear").Style(
						s.Padding(4, 8), s.Radius(6), s.BorderWidth(0), s.Background(s.Transparent),
						s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(cInk3),
						s.Hover(s.Background(cFillHover), s.TextColor(cInk)),
					).OnClick(func() { a.consoleOut.Set([]consoleEntry{}) })
					ui.Button("").Label("Close CLI").Tooltip("Close CLI").Style(iconBtnBareStyle).
						OnClick(func() { a.consoleOpen.Set(false) }).Children(func() {
						ui.Icon(iconX).Style(s.Width(12), s.Height(12))
					})
				})
			})
			ui.ScrollView().FollowEnd().Style(
				s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Padding(6, 16, 10),
			).Children(func() {
				ui.Column().Style(s.Gap(4), s.Width(s.Fill)).Children(func() {
					ui.Text("Connected. Try PING, GET user:1, INFO, or HELP.").Style(
						s.Font(cMono), s.FontSize(11.5), s.LineHeight(1.75), s.TextColor(cInk3), s.BreakAll(true))
					ui.Show(func() bool { return !a.writable.Get() }, func() {
						ui.Text("Read-only · read commands only").Style(
							s.Font(cMono), s.FontSize(11.5), s.LineHeight(1.75), s.TextColor(cWarn), s.NoWrap(true))
					})
					ui.For(a.consoleOut, func(e consoleEntry) int { return e.Seq }, a.consoleEntryRow)
				})
			})
			ui.Row().Style(s.Padding(6, 16), s.Gap(6), s.Align(s.Center), s.Background(cSurface)).Children(func() {
				ui.Text("Tab").Style(s.Font(cMono), s.FontSize(10.5), s.TextColor(cInk3), s.NoShrink(true))
				for _, cmd := range []string{"PING", "ECHO", "GET", "MGET", "SET"} {
					cmd := cmd
					ui.Button(cmd).Style(
						s.Padding(2, 7), s.Radius(5), s.BorderWidth(0), s.Background(cFill),
						s.Font(cMono), s.FontSize(10.5), s.TextColor(cInk2),
						s.Hover(s.Background(cFillHover), s.TextColor(cInk)),
					).OnClick(func() { a.consoleInput.Set(cmd); a.focusConsole() })
				}
			})
			ui.Row().Style(s.Height(42), s.Padding(0, 16), s.Gap(9), s.Align(s.Center), s.Background(cSurface)).Children(func() {
				ui.Text(">").Style(s.Font(cMono), s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(cAccent))
				inp := ui.TextInput(a.consoleInput).Placeholder("Enter a Redis command…").
					OnSubmit(a.execConsole).OnTextKey(func(k ui.TextKey) bool {
					if k.Mods != 0 || (k.Key != ui.KeyUp && k.Key != ui.KeyDown) {
						return false
					}
					text := ""
					if k.Key == ui.KeyUp {
						text = a.consoleStep(-1)
					} else {
						text = a.consoleStep(1)
					}
					a.consoleInput.Set(text)
					k.SetText(text)
					return true
				}).Style(
					s.Grow(1), s.MinWidth(0), s.Padding(0), s.BorderWidth(0), s.Background(s.Transparent),
					s.Font(cMono), s.FontSize(12), s.PlaceholderColor(cGutter),
					s.Hover(s.BorderWidth(0), s.Background(s.Transparent)),
					s.Focused(s.BorderWidth(0), s.Background(s.Transparent)),
				)
				inp.Label("Redis command")
				a.focusConsole = func() { inp.Focus() }
				ui.Show(a.consoleBusy, func() {
					ui.Spinner().Style(s.Width(12), s.Height(12), s.TextColor(cAccent))
				})
			})
		})
	})
}

func (a *App) consoleEntryRow(e consoleEntry) {
	col := cInk2
	if e.Err {
		col = cAccent
	} else if strings.HasPrefix(strings.TrimSpace(e.Out), "OK") ||
		strings.HasPrefix(strings.TrimSpace(e.Out), "PONG") ||
		strings.HasPrefix(strings.TrimSpace(e.Out), "(integer)") {
		col = cLive
	}
	ui.Column().Style(s.Gap(1), s.Width(s.Fill), s.MinWidth(0)).Children(func() {
		ui.Text("> "+e.Cmd).Style(s.Font(cMono), s.FontSize(11.5), s.LineHeight(1.75),
			s.TextColor(cAccent), s.FontWeight(s.Semibold), s.BreakAll(true))
		ui.Text(e.Out).Style(s.Font(cMono), s.FontSize(11.5), s.LineHeight(1.75),
			s.TextColor(col), s.BreakAll(true))
	})
}
