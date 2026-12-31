package app

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"godis/internal/redisx"
)

// writeTestCert writes a self-signed cert and its key, so the dialog's TLS
// fields can point at real files.
func writeTestCert(t *testing.T, dir string) (certFile, keyFile string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "localhost"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		IsCA:         true,
		DNSNames:     []string{"localhost"},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	certFile = filepath.Join(dir, "cert.pem")
	keyFile = filepath.Join(dir, "key.pem")
	if err := os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		t.Fatal(err)
	}
	return certFile, keyFile
}

// TestSSHAndTLSCertForm: the new switches and fields of the connection
// dialog reach the saved profile and show again when edited.
func TestSSHAndTLSCertForm(t *testing.T) {
	saved := make([][]redisx.Profile, 0)
	a := New(nil, func(ps []redisx.Profile) error {
		saved = append(saved, append([]redisx.Profile(nil), ps...))
		return nil
	})
	certFile, keyFile := writeTestCert(t, t.TempDir())
	tt := ui.NewTester(a.View, 1360, 860)
	defer tt.Close()
	tt.Frame()
	if err := tt.Click("New connection"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("SSH username") || tt.HasText("CA certificate") {
		t.Fatalf("TLS / SSH details should hide while their switches are off: %q", tt.Texts())
	}
	if err := tt.Focus("Server address"); err != nil {
		t.Fatal(err)
	}
	tt.Type("127.0.0.1:6379")
	if err := tt.Focus("Connection name"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Jump host test")

	// TLS with a CA file and a client certificate.
	if err := tt.Click("TLS connection"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Focus("CA certificate"); err != nil {
		t.Fatalf("CA field: %v", err)
	}
	tt.Type(certFile)
	if err := tt.Focus("Client certificate"); err != nil {
		t.Fatal(err)
	}
	tt.Type(certFile)
	// A certificate without its key is refused.
	if err := tt.Click("Save & connect"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("a client certificate needs a client key file too") {
		t.Errorf("missing key error not shown: %q", tt.Texts())
	}
	if err := tt.Focus("Client private key"); err != nil {
		t.Fatal(err)
	}
	tt.Type(keyFile)

	// SSH tunnel on, without a user yet: refused with a clear message.
	if err := tt.Click("Connect through an SSH tunnel"); err != nil {
		t.Fatalf("SSH switch: %v", err)
	}
	tt.Frame()
	if !tt.HasText("SSH username") {
		t.Fatalf("SSH fields missing after the switch: %q", tt.Texts())
	}
	if err := tt.Focus("SSH jump host"); err != nil {
		t.Fatal(err)
	}
	tt.Type("127.0.0.1:1")
	if err := tt.Click("Save & connect"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("SSH tunnel needs a jump host username") {
		t.Errorf("SSH validation missing: %q", tt.Texts())
	}
	if err := tt.Focus("SSH username"); err != nil {
		t.Fatal(err)
	}
	tt.Type("ubuntu")
	if err := tt.Focus("SSH password"); err != nil {
		t.Fatal(err)
	}
	tt.Type("hunter2")
	// Key file and its passphrase, plus a known_hosts file to pin the jump host.
	if err := tt.Focus("SSH private key file"); err != nil {
		t.Fatal(err)
	}
	tt.Type("~/.ssh/id_ed25519")
	if err := tt.Focus("SSH key passphrase"); err != nil {
		t.Fatal(err)
	}
	tt.Type("keypass")
	if err := tt.Focus("known_hosts file"); err != nil {
		t.Fatal(err)
	}
	tt.Type("/home/u/.ssh/known_hosts")
	// The switch sits at the bottom of the scrolling form: wheel down over
	// something inside it (the SSH switch), then flip the agent switch.
	anchor, ok := tt.Find("Connect through an SSH tunnel")
	if !ok || anchor.Empty() {
		t.Fatalf("SSH switch has no box: %v %v", anchor, ok)
	}
	tt.Scroll(anchor.Center(), 0, 600)
	tt.Frame()
	if err := tt.Click("Use ssh-agent authentication"); err != nil {
		t.Fatalf("click ssh-agent switch after scrolling: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Save & connect"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, "saved", func() bool { return len(a.profiles.Peek()) == 1 })
	p := a.profiles.Peek()[0]
	if !p.TLS || p.TLSCAFile != certFile || p.TLSCertFile != certFile || p.TLSKeyFile != keyFile {
		t.Errorf("TLS fields of saved profile: %+v", p)
	}
	if !p.SSH || p.SSHHost != "127.0.0.1:1" || p.SSHUser != "ubuntu" || p.SSHPassword != "hunter2" ||
		p.SSHKeyFile != "~/.ssh/id_ed25519" || p.SSHKeyPass != "keypass" || p.SSHKnownHosts != "/home/u/.ssh/known_hosts" || !p.SSHAgent {
		t.Errorf("SSH fields of saved profile: %+v", p)
	}
	// The SSH dial fails fast at 127.0.0.1:1; the error names the tunnel.
	pump(t, tt, "tunnel error", func() bool { return a.connErr.Peek() != "" })
	if e := a.connErr.Peek(); !strings.Contains(e, "SSH tunnel") {
		t.Errorf("connect error = %q, want it to mention the SSH tunnel", e)
	}
	if len(saved) == 0 || !saved[len(saved)-1][0].SSH {
		t.Errorf("SSH not saved: %v", saved)
	}
	a.disconnect()
	tt.Frame()

	// Editing shows everything again: TLS fields and SSH fields are on.
	a.openEditConn(p)
	tt.Frame()
	for _, want := range []string{"Edit connection", "CA certificate", "Client certificate", "Client private key", "SSH username", "SSH password", "SSH key passphrase", "known_hosts file"} {
		if !tt.HasText(want) {
			t.Errorf("edit dialog missing %q: %q", want, tt.Texts())
		}
	}
	// Switching SSH off drops its fields, and saving clears them.
	if err := tt.Click("Connect through an SSH tunnel"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Save & connect"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, "edited", func() bool {
		ps := a.profiles.Peek()
		return len(ps) == 1 && !ps[0].SSH && ps[0].SSHHost == "" && ps[0].SSHUser == "" && ps[0].SSHPassword == ""
	})
	if got := a.profiles.Peek()[0]; got.SSHHost != "" || got.SSHPassword != "" || got.SSHKeyPass != "" || got.SSHKnownHosts != "" || got.SSHAgent {
		t.Errorf("SSH details should clear when switched off: %+v", got)
	}
	a.disconnect()
}

// TestSentinelCredentialForm: the sentinel's own user / password fields
// show only in sentinel mode and reach the saved profile.
func TestSentinelCredentialForm(t *testing.T) {
	var saved [][]redisx.Profile
	a := New(nil, func(ps []redisx.Profile) error {
		saved = append(saved, append([]redisx.Profile(nil), ps...))
		return nil
	})
	tt := ui.NewTester(a.View, 1360, 860)
	defer tt.Close()
	tt.Frame()
	if err := tt.Click("New connection"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("Sentinel password") {
		t.Fatalf("sentinel credential fields should hide outside sentinel mode: %q", tt.Texts())
	}
	if err := tt.Focus("Server address"); err != nil {
		t.Fatal(err)
	}
	tt.Type("127.0.0.1:26379")
	if err := tt.Click("Sentinel"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Sentinel username") || !tt.HasText("Sentinel password") {
		t.Fatalf("sentinel credential fields missing: %q", tt.Texts())
	}
	if err := tt.Focus("Sentinel master name"); err != nil {
		t.Fatal(err)
	}
	tt.Type("mymaster")
	if err := tt.Focus("Sentinel username"); err != nil {
		t.Fatal(err)
	}
	tt.Type("sentinel")
	if err := tt.Focus("Sentinel password"); err != nil {
		t.Fatal(err)
	}
	tt.Type("spass")
	if err := tt.Focus("Redis password"); err != nil {
		t.Fatal(err)
	}
	tt.Type("mpass")
	if err := tt.Click("Save & connect"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, "saved", func() bool { return len(a.profiles.Peek()) == 1 })
	p := a.profiles.Peek()[0]
	if p.Mode != redisx.ModeSentinel || p.MasterName != "mymaster" || p.Password != "mpass" ||
		p.SentinelUser != "sentinel" || p.SentinelPass != "spass" {
		t.Errorf("saved sentinel profile: %+v", p)
	}
	if len(saved) == 0 || saved[len(saved)-1][0].SentinelPass != "spass" {
		t.Errorf("sentinel credentials not saved: %v", saved)
	}
	a.disconnect()
	tt.Frame()

	// Switching to another mode hides the fields and clears the values.
	a.openEditConn(a.profiles.Peek()[0])
	tt.Frame()
	if !tt.HasText("Sentinel password") {
		t.Fatalf("edit dialog should show the sentinel fields again: %q", tt.Texts())
	}
	if err := tt.Click("Standalone"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Save & connect"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, "saved without sentinel", func() bool {
		ps := a.profiles.Peek()
		return len(ps) == 1 && ps[0].Mode == redisx.ModeStandalone && ps[0].SentinelPass == "" && ps[0].SentinelUser == ""
	})
	a.disconnect()
}
