package app

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"godis/internal/redisx"
)

// Connection dialog geometry. connContentW is the form column: the panel
// width less its horizontal padding. The scroll view is wider by a gutter so
// its scrollbar rides in the panel padding instead of covering the fields.
// connValueInset is where the value column starts (label column plus gap);
// rows without a label (the switches, the advanced fields) pad by it.
const (
	connPanelW       = dlgPanelW
	connPanelPadX    = 28
	connContentW     = connPanelW - 2*connPanelPadX
	connScrollGutter = 16
	connEnvSegW      = 186
	connFieldH       = 36
	connLabelW       = 72
	connLabelGap     = 8
	connValueInset   = connLabelW + connLabelGap
)

var dlgConnStyle = s.Of(dlgPanelStyle, s.Width(connPanelW), s.Padding(24, connPanelPadX, 20))

// connFormRow is the tighter .form-row used in the connection dialog.
// The label is centred on the control's first line (connFieldH tall), not on
// the whole column, so rows with a hint under the input stay aligned.
func connFormRow(label string, control func()) ui.Element {
	return ui.Row().Style(s.Align(s.Start), s.Gap(connLabelGap), s.Margin(0, 0, 10)).Children(func() {
		ui.Box().Style(s.Width(connLabelW), s.Height(connFieldH), s.Direction(s.Horizontal), s.Align(s.Center)).Children(func() {
			ui.Text(label).Style(dlgRowLabel)
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(0)).Children(control)
	})
}

// ---------------------------------------------------------------------------
// connection dialog
// ---------------------------------------------------------------------------

func (a *App) connDialogView() {
	ui.DialogBase(a.dlgOpen, func(back, panel ui.Element) {
		back.Style(dlgBackdropStyle)
		panel.Style(dlgConnStyle)

		editing := a.dlgEdit != nil
		seed := redisx.Profile{
			Mode:        redisx.ModeAuto,
			Env:         "Local",
			Separator:   redisx.DefaultSeparator,
			Concurrency: redisx.DefaultConcurrency,
			AutoDepth:   redisx.DefaultAutoDepth,
			ScanCount:   redisx.DefaultScanCount,
		}
		if a.dlgEdit != nil {
			seed = *a.dlgEdit
		}
		modeIdx := 0
		switch seed.Mode {
		case redisx.ModeStandalone:
			modeIdx = 1
		case redisx.ModeSentinel:
			modeIdx = 2
		case redisx.ModeCluster:
			modeIdx = 3
		}
		modes := []redisx.Mode{redisx.ModeAuto, redisx.ModeStandalone, redisx.ModeSentinel, redisx.ModeCluster}
		envIdx := 0
		switch envOf(seed) {
		case "staging":
			envIdx = 1
		case "prod":
			envIdx = 2
		}
		envs := []string{"local", "staging", "prod"}

		name := ui.NewSignal(seed.Name)
		mode := ui.NewSignal(modeIdx)
		env := ui.NewSignal(envIdx)
		addrs := ui.NewSignal(seed.AddrsText())
		master := ui.NewSignal(seed.MasterName)
		user := ui.NewSignal(seed.Username)
		pass := ui.NewSignal(seed.Password)
		db := ui.NewSignal(strconv.Itoa(seed.DB))
		sep := ui.NewSignal(seed.Separator)
		concText := ui.NewSignal(strconv.Itoa(seed.Concurrency))
		depthText := ui.NewSignal(strconv.Itoa(seed.AutoDepth))
		scanText := ui.NewSignal(strconv.Itoa(redisx.NormalizeScanCount(seed.ScanCount)))
		parseNumber := func(sig *ui.Signal[string], fallback, lo, hi int) int {
			n, err := strconv.Atoi(strings.TrimSpace(sig.Peek()))
			if err != nil {
				return fallback
			}
			return min(max(n, lo), hi)
		}
		tlsOn := ui.NewSignal(seed.TLS)
		tlsSkip := ui.NewSignal(seed.TLSSkipVerify)
		caFile := ui.NewSignal(seed.TLSCAFile)
		certFile := ui.NewSignal(seed.TLSCertFile)
		keyFile := ui.NewSignal(seed.TLSKeyFile)
		sshOn := ui.NewSignal(seed.SSH)
		sshHost := ui.NewSignal(seed.SSHHost)
		sshUser := ui.NewSignal(seed.SSHUser)
		sshPass := ui.NewSignal(seed.SSHPassword)
		sshKeyFile := ui.NewSignal(seed.SSHKeyFile)
		sshKeyPass := ui.NewSignal(seed.SSHKeyPass)
		sshKnown := ui.NewSignal(seed.SSHKnownHosts)
		sshAgent := ui.NewSignal(seed.SSHAgent)
		sentUser := ui.NewSignal(seed.SentinelUser)
		sentPass := ui.NewSignal(seed.SentinelPass)
		errText := ui.NewSignal("")

		build := func() (redisx.Profile, error) {
			m := modes[mode.Peek()]
			p := redisx.Profile{
				ID:          seed.ID,
				Name:        strings.TrimSpace(name.Peek()),
				Env:         envLabel(envs[env.Peek()]),
				Mode:        m,
				Addrs:       redisx.SplitAddrs([]string{addrs.Peek()}),
				Username:    strings.TrimSpace(user.Peek()),
				Password:    pass.Peek(),
				Separator:   strings.TrimSpace(sep.Peek()),
				Concurrency: parseNumber(concText, seed.Concurrency, 1, redisx.MaxConcurrency),
				AutoDepth:   parseNumber(depthText, seed.AutoDepth, 0, redisx.MaxAutoDepth),
				ScanCount:   parseNumber(scanText, redisx.NormalizeScanCount(seed.ScanCount), redisx.MinScanCount, redisx.MaxScanCount),
				TLS:         tlsOn.Peek(),
			}
			if tlsOn.Peek() {
				p.TLSSkipVerify = tlsSkip.Peek()
				p.TLSCAFile = strings.TrimSpace(caFile.Peek())
				p.TLSCertFile = strings.TrimSpace(certFile.Peek())
				p.TLSKeyFile = strings.TrimSpace(keyFile.Peek())
			}
			if sshOn.Peek() {
				p.SSH = true
				p.SSHHost = strings.TrimSpace(sshHost.Peek())
				p.SSHUser = strings.TrimSpace(sshUser.Peek())
				p.SSHPassword = sshPass.Peek()
				p.SSHKeyFile = strings.TrimSpace(sshKeyFile.Peek())
				p.SSHKeyPass = sshKeyPass.Peek()
				p.SSHKnownHosts = strings.TrimSpace(sshKnown.Peek())
				p.SSHAgent = sshAgent.Peek()
			}
			if m == redisx.ModeSentinel {
				p.MasterName = strings.TrimSpace(master.Peek())
				p.SentinelUser = strings.TrimSpace(sentUser.Peek())
				p.SentinelPass = sentPass.Peek()
			}
			if m != redisx.ModeCluster {
				if t := strings.TrimSpace(db.Peek()); t != "" {
					n, err := strconv.Atoi(t)
					if err != nil || n < 0 {
						return p, errors.New("Database number must be a non-negative integer")
					}
					p.DB = n
				}
			}
			p.Normalize()
			if err := p.Validate(); err != nil {
				return p, err
			}
			return p, nil
		}

		save := func() {
			p, err := build()
			if err != nil {
				errText.Set(err.Error())
				return
			}
			errText.Set("")
			a.dlgOpen.Set(false)
			a.upsertProfile(p, true)
		}
		probe := func() {
			p, err := build()
			if err != nil {
				errText.Set(err.Error())
				return
			}
			errText.Set("")
			a.probeProfile(p)
		}

		title := "New connection"
		if editing {
			title = "Edit connection"
		}
		ui.Row().Style(s.Align(s.Start), s.Gap(12)).Children(func() {
			ui.Text(title).Style(dlgTitleStyle, s.Grow(1))
			dlgButtonClose(func() { a.dlgOpen.Set(false) })
		})
		ui.Text("Connect to a standalone, Sentinel, or cluster Redis server. New connections start read-only.").Style(
			s.FontSize(12), s.TextColor(cInk2), s.LineHeight(1.6), s.Margin(6, 0, 16))

		ui.ScrollView().Style(s.Width(connContentW+connScrollGutter), s.Grow(1), s.MinHeight(0), s.PaddingRight(connScrollGutter)).Children(func() {
			ui.Column().Style(s.Gap(0), s.Width(s.Fill)).Children(func() {
				connFormRow("Name", func() {
					ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Width(s.Fill), s.MinWidth(0)).Children(func() {
						ui.TextInput(name).Placeholder("e.g. Local dev / Production cache").AutoFocus().
							Style(inputSmStyle, s.Grow(1)).Label("Connection name")
						seg := segmentRow(env, "Local", "Staging", "Prod")
						seg.Style(segmentedSmStyle, s.Width(connEnvSegW))
						for i := range envs {
							seg.Choice(i).Style(envSegmentSmStyle)
						}
						seg.Choice(1).Style(s.Dynamic(func() s.Attr {
							return s.Checked(s.TextColor(cAmber))
						}))
						seg.Choice(2).Style(s.Dynamic(func() s.Attr {
							return s.Checked(s.TextColor(cAccent))
						}))
						seg.Label("Environment tag")
					})
				})
				connFormRow("Mode", func() {
					segmentRow(mode, "Auto", "Standalone", "Sentinel", "Cluster").Label("Connection mode")
				})
				connFormRow("Address", func() {
					ui.TextInput(addrs).Placeholder("127.0.0.1:6379, separate with commas").
						Style(inputSmStyle, monoInput).Label("Server address")
					ui.Show(func() bool { return mode.Get() == 2 || mode.Get() == 3 }, func() {
						ui.Text(func() string {
							if mode.Get() == 2 {
								return "Sentinel address, e.g. 127.0.0.1:26379"
							}
							return "Any seed node works; the other shards are discovered automatically"
						}).Style(fldHint, s.Margin(4, 0, 0, 0))
					})
				})
				ui.Show(func() bool { return mode.Get() == 2 }, func() {
					connFormRow("Master name", func() {
						ui.TextInput(master).Placeholder("mymaster").Style(inputSmStyle).Label("Sentinel master name")
						ui.Text("Required for Sentinel mode; the master name in sentinel.conf.").Style(fldHint, s.Margin(4, 0, 0, 0))
					})
					ui.Row().Style(s.Gap(12), s.Align(s.Start), s.Margin(0, 0, 10)).Children(func() {
						dlgFieldSm("Sentinel username (optional)", func() {
							ui.TextInput(sentUser).Placeholder("Empty means default").Style(inputSmStyle).Label("Sentinel username")
						}).Style(s.Grow(1))
						dlgFieldSm("Sentinel password (optional)", func() {
							ui.TextInput(sentPass).Password(true).Placeholder("The Sentinel's own requirepass").Style(inputSmStyle).Label("Sentinel password")
						}).Style(s.Grow(1))
					})
					ui.Text("The username and password above connect to the Redis master; these are the Sentinel's own credentials (requirepass or ACL in sentinel.conf).").Style(
						fldHint, s.Margin(0, 0, 14, 0))
				})
				connFormRow("Username", func() {
					ui.TextInput(user).Placeholder("ACL username (optional)").Style(inputSmStyle).Label("Redis username")
				})
				connFormRow("Password", func() {
					dlgPasswordInput(pass, "requirepass / ACL password (optional)", "Redis password")
				})

				ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Margin(14, 0, 12, 0)).Children(func() {
					// Switches sit in the value column, not under the labels.
					ui.Box().Style(s.Width(connLabelW), s.Height(1), s.NoShrink(true))
					ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Center), s.Gap(8)).Children(func() {
						ui.Switch(tlsOn, "TLS connection").Label("TLS connection")
					})
					ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Center), s.Gap(8)).Children(func() {
						ui.Switch(sshOn, "Connect through an SSH tunnel").Label("Connect through an SSH tunnel")
					})
				})
				ui.Show(func() bool { return tlsOn.Get() }, func() {
					ui.Column().Style(s.PaddingLeft(connValueInset), s.Width(s.Fill)).Children(func() {
						ui.Row().Style(s.Align(s.Center), s.Gap(11), s.Margin(2, 0, 0, 0)).Children(func() {
							ui.Switch(tlsSkip, "Skip certificate verification").Label("Skip certificate verification")
						})
						ui.Row().Style(s.Gap(12), s.Align(s.Start), s.Margin(10, 0, 0, 0)).Children(func() {
							dlgFieldSm("CA certificate (optional)", func() {
								ui.TextInput(caFile).Placeholder("/path/ca.pem").Style(inputSmStyle, monoInput).Label("CA certificate")
							}).Style(s.Grow(1))
							dlgFieldSm("Client certificate (optional)", func() {
								ui.TextInput(certFile).Placeholder("/path/client.crt").Style(inputSmStyle, monoInput).Label("Client certificate")
							}).Style(s.Grow(1))
						})
						ui.Row().Style(s.Gap(12), s.Align(s.Start), s.Margin(0, 0, 0, 0)).Children(func() {
							dlgFieldSm("Client private key (optional)", func() {
								ui.TextInput(keyFile).Placeholder("/path/client.key").Style(inputSmStyle, monoInput).Label("Client private key")
							}).Style(s.Grow(1))
						})
						ui.Text("TLS (rediss): the certificate is verified against the first address's hostname. For self-signed certificates, skip verification or provide a CA file.").Style(
							fldHint, s.Margin(0, 0, 14, 0))
					})
				})
				ui.Show(func() bool { return sshOn.Get() }, func() {
					ui.Column().Style(s.PaddingLeft(connValueInset), s.Width(s.Fill)).Children(func() {
						ui.Row().Style(s.Gap(12), s.Align(s.Start), s.Margin(0, 0, 0, 0)).Children(func() {
							dlgFieldSm("SSH host", func() {
								ui.TextInput(sshHost).Placeholder("bastion.example.com:22").Style(inputSmStyle, monoInput).Label("SSH jump host")
							}).Style(s.Grow(1))
							dlgFieldSm("SSH user", func() {
								ui.TextInput(sshUser).Placeholder("deploy").Style(inputSmStyle).Label("SSH username")
							}).Style(s.Grow(1))
						})
						ui.Row().Style(s.Gap(12), s.Align(s.Start), s.Margin(0, 0, 0, 0)).Children(func() {
							dlgFieldSm("SSH password (optional)", func() {
								ui.TextInput(sshPass).Password(true).Placeholder("SSH login password").Style(inputSmStyle).Label("SSH password")
							}).Style(s.Grow(1))
							dlgFieldSm("Private key file (optional)", func() {
								ui.TextInput(sshKeyFile).Placeholder("~/.ssh/id_ed25519").Style(inputSmStyle, monoInput).Label("SSH private key file")
							}).Style(s.Grow(1))
						})
						ui.Row().Style(s.Gap(12), s.Align(s.Start), s.Margin(0, 0, 10, 0)).Children(func() {
							dlgFieldSm("Key passphrase (optional)", func() {
								ui.TextInput(sshKeyPass).Password(true).Placeholder("passphrase of the key").Style(inputSmStyle).Label("SSH key passphrase")
							}).Style(s.Grow(1))
							dlgFieldSm("known_hosts file (optional)", func() {
								ui.TextInput(sshKnown).Placeholder("~/.ssh/known_hosts").Style(inputSmStyle, monoInput).Label("known_hosts file")
							}).Style(s.Grow(1))
						})
						ui.Row().Style(s.Align(s.Center), s.Gap(11), s.Margin(4, 0, 10, 0)).Children(func() {
							ui.Switch(sshAgent, "Authenticate with ssh-agent").Label("Use ssh-agent authentication")
						})
						ui.Text("Redis traffic goes through the jump host (standalone, Sentinel and cluster alike). A private key takes precedence over ssh-agent and password. With a known_hosts file the jump host's fingerprint is verified; empty skips the check.").Style(
							fldHint, s.Margin(0, 0, 14, 0))
					})
				})

				ui.Row().Style(s.Gap(12), s.Align(s.Start), s.Margin(0, 0, 12, 0), s.PaddingLeft(connValueInset)).Children(func() {
					ui.Show(func() bool { return mode.Get() != 3 }, func() {
						dlgFieldSm("Database", func() {
							ui.TextInput(db).Keyboard(ui.KeyboardNumber).Style(inputSmStyle, monoInput).Label("Database number")
						}).Style(s.Grow(1))
					})
					dlgFieldSm("Key separator", func() {
						ui.TextInput(sep).Placeholder(":").Style(inputSmStyle, monoInput).Label("Separator")
					}).Style(s.Grow(1))
					dlgFieldSm("Scan workers", func() {
						ui.TextInput(concText).Keyboard(ui.KeyboardNumber).Style(inputSmStyle, monoInput).Label("Scan workers")
					}).Style(s.Grow(1))
				})
				ui.Row().Style(s.Gap(12), s.Align(s.Start), s.Margin(0, 0, 12, 0), s.PaddingLeft(connValueInset)).Children(func() {
					dlgFieldSm("Pre-expand depth", func() {
						ui.TextInput(depthText).Keyboard(ui.KeyboardNumber).Style(inputSmStyle, monoInput).Label("Pre-expand depth")
					}).Style(s.Grow(1))
					dlgFieldSm("Scan batch size", func() {
						ui.TextInput(scanText).Keyboard(ui.KeyboardNumber).Style(inputSmStyle, monoInput).
							Label("SCAN COUNT hint per call").Tooltip(fmt.Sprintf("%d–%d; default %d", redisx.MinScanCount, redisx.MaxScanCount, redisx.DefaultScanCount))
					}).Style(s.Grow(1))
				})

				ui.Row().Style(dlgNoteStyle, s.Margin(0, 0, 14, 0)).Children(func() {
					ui.Icon(iconInfo).Style(s.Width(14), s.Height(14), s.TextColor(cInk3), s.NoShrink(true))
					ui.Text(func() string {
						if parseNumber(depthText, seed.AutoDepth, 0, redisx.MaxAutoDepth) < 1 {
							return fmt.Sprintf("Keys load on demand: only level 1 (databases / shards) is listed on connect; opening a node scans its next level. Up to %d scans run at once.", int(parseNumber(concText, seed.Concurrency, 1, redisx.MaxConcurrency)))
						}
						return fmt.Sprintf("On connect the tree pre-expands to level %d (level 1 is databases / shards); deeper levels load when opened. Up to %d scans run at once.", parseNumber(depthText, seed.AutoDepth, 0, redisx.MaxAutoDepth), int(parseNumber(concText, seed.Concurrency, 1, redisx.MaxConcurrency)))
					}).Style(s.Grow(1))
				})
			})
		})

		ui.Show(func() bool { return a.dlgProbeText.Get() != "" }, func() {
			ui.Text(a.dlgProbeText).Style(s.FontSize(11.5), s.MaxLines(2), s.Dynamic(func() s.Attr {
				if a.dlgProbeOK.Get() {
					return s.Of(s.TextColor(cLive))
				}
				return s.Of(s.TextColor(cAccent))
			}))
		})
		dlgError(errText)
		ui.Row().Style(dlgFootStyle, s.Margin(2, 0, 0, 0)).Children(func() {
			ui.Button("Test connection").OnClick(probe)
			ui.Spacer()
			ui.Button("Cancel").Style(ghostBtnStyle).OnClick(func() { a.dlgOpen.Set(false) })
			ui.Button("Save & connect").Style(primaryBtnStyle).OnClick(save)
		})
	})
}

// probeProfile tests the form's connection settings without saving them.
func (a *App) probeProfile(p redisx.Profile) {
	a.probeSeq++
	seq := a.probeSeq
	a.dlgProbeText.Set("Connecting…")
	a.dlgProbeOK.Set(false)
	c := a.c
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		conn, err := redisx.Connect(ctx, p)
		if err != nil {
			msg := friendlyErr(err)
			c.Post(func() { a.probeResult(seq, false, msg) })
			return
		}
		mode, info := conn.Mode(), conn.Info()
		_ = conn.Close()
		var label string
		switch mode {
		case redisx.ModeCluster:
			label = fmt.Sprintf("Cluster · %d masters", info.Masters)
		case redisx.ModeSentinel:
			label = "Sentinel · master " + p.MasterName
		default:
			label = "Standalone"
			if info.Role == "slave" || info.Role == "replica" {
				label += " · replica"
			}
		}
		msg := fmt.Sprintf("Connected · Redis %s · %s", info.Version, label)
		c.Post(func() { a.probeResult(seq, true, msg) })
	}()
}

// probeResult shows a probe's outcome unless a newer probe has started
// since (or the dialog was reopened): a slow first attempt must not
// overwrite the answer of the second.
func (a *App) probeResult(seq int, ok bool, text string) {
	if seq != a.probeSeq {
		return
	}
	a.dlgProbeOK.Set(ok)
	a.dlgProbeText.Set(text)
}
