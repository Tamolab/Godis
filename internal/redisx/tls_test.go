package redisx

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// writeSelfSigned makes a certificate for localhost and 127.0.0.1, and
// writes cert.pem and key.pem into dir.
func writeSelfSigned(t *testing.T, dir string) (certFile, keyFile string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "localhost"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
		DNSNames:              []string{"localhost"},
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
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

// startTLSRedis runs a TLS-only redis-server with the self-signed cert.
func startTLSRedis(t *testing.T, dir string) string {
	t.Helper()
	cert, key := writeSelfSigned(t, dir)
	port := freePortIn(t, 30000, 45000)
	cmd := exec.Command(redisBin(t, "redis-server"),
		"--port", "0",
		"--tls-port", itoa(port),
		"--bind", "127.0.0.1",
		"--tls-cert-file", cert,
		"--tls-key-file", key,
		"--tls-ca-cert-file", cert,
		"--tls-auth-clients", "no",
		"--dir", dir,
		"--save", "",
		"--appendonly", "no",
		"--protected-mode", "no",
		"--logfile", filepath.Join(dir, "redis.log"),
	)
	var out []byte
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		if t.Failed() {
			if b, err := os.ReadFile(filepath.Join(dir, "redis.log")); err == nil {
				out = b
			}
			t.Logf("tls redis-server output:\n%s", out)
		}
	})
	addr := "127.0.0.1:" + itoa(port)
	// Wait until it accepts TLS connections.
	deadline := time.Now().Add(8 * time.Second)
	for {
		c, err := Connect(context.Background(), Profile{Mode: ModeStandalone, Addrs: []string{addr}, TLS: true, TLSSkipVerify: true})
		if err == nil {
			_ = c.Close()
			return addr
		}
		if strings.Contains(err.Error(), "unknown option") || strings.Contains(err.Error(), "tls-port") && strings.Contains(err.Error(), "config") {
			t.Skipf("this redis-server has no TLS support: %v", err)
		}
		if time.Now().After(deadline) {
			t.Fatalf("TLS redis at %s did not come up: %v", addr, err)
		}
		time.Sleep(80 * time.Millisecond)
	}
}

func TestTLSIntegration(t *testing.T) {
	ctx := context.Background()
	addr := startTLSRedis(t, t.TempDir())

	// TLS + skip verify connects and works.
	p := Profile{Mode: ModeStandalone, Addrs: []string{addr}, TLS: true, TLSSkipVerify: true}
	p.Normalize()
	c, err := Connect(ctx, p)
	if err != nil {
		t.Fatalf("TLS connect: %v", err)
	}
	c.SetReadOnly(false)
	if _, err := c.scanClient(Scope{ID: "db0"}); err != nil {
		t.Fatalf("scan client over TLS: %v", err)
	}
	sc, err := c.Scopes(ctx)
	if err != nil || len(sc) == 0 {
		t.Fatalf("scopes over TLS: %v %v", sc, err)
	}
	if err := c.SetString(ctx, sc[0], "tls:1", "ok"); err != nil {
		t.Fatalf("write over TLS: %v", err)
	}
	v, err := c.GetValue(ctx, sc[0], "tls:1")
	if err != nil || v.Str != "ok" {
		t.Fatalf("read over TLS: %+v %v", v, err)
	}
	if err := c.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	// Verifying the certificate (no skip) reaches the host-name check: the
	// self-signed cert is not in the system's trust store, so it is refused
	// with an x509 error rather than a connection error.
	local := "localhost:" + strings.TrimPrefix(addr, "127.0.0.1:")
	if _, err := Connect(ctx, Profile{Mode: ModeStandalone, Addrs: []string{local}, TLS: true}); err == nil ||
		!strings.Contains(err.Error(), "x509") {
		t.Fatalf("TLS without skip verify should reject the self-signed cert: %v", err)
	}

	// Without TLS the handshake fails, which shows TLS is really used.
	if _, err := Connect(ctx, Profile{Mode: ModeStandalone, Addrs: []string{addr}}); err == nil {
		t.Fatalf("plain connection to a TLS-only port should fail")
	}

	// Auto mode detects the standalone server over TLS too.
	auto, err := Connect(ctx, Profile{Mode: ModeAuto, Addrs: []string{addr}, TLS: true, TLSSkipVerify: true})
	if err != nil || auto.Mode() != ModeStandalone {
		t.Fatalf("auto over TLS: %v %v", auto, err)
	}
	_ = auto.Close()
}

func TestTLSConfigFor(t *testing.T) {
	if cfg, err := tlsConfigFor(Profile{Addrs: []string{"127.0.0.1:6379"}}); cfg != nil || err != nil {
		t.Errorf("TLS off should give no tls.Config: %v %v", cfg, err)
	}
	cfg, err := tlsConfigFor(Profile{Addrs: []string{"redis.internal:6380"}, TLS: true})
	if err != nil || cfg == nil || cfg.ServerName != "redis.internal" || cfg.InsecureSkipVerify {
		t.Errorf("cfg = %+v %v", cfg, err)
	}
	cfg, err = tlsConfigFor(Profile{Addrs: []string{"redis.internal:6380"}, TLS: true, TLSSkipVerify: true})
	if err != nil || cfg == nil || !cfg.InsecureSkipVerify {
		t.Errorf("skip verify cfg = %+v %v", cfg, err)
	}
	if cfg == nil || cfg.MinVersion == 0 {
		t.Errorf("MinVersion should be set")
	}

	// CA file: loaded into RootCAs; a missing or garbage file is an error.
	dir := t.TempDir()
	certFile, keyFile := writeSelfSigned(t, dir)
	cfg, err = tlsConfigFor(Profile{Addrs: []string{"localhost:6380"}, TLS: true, TLSCAFile: certFile})
	if err != nil || cfg == nil || cfg.RootCAs == nil {
		t.Fatalf("CA file not loaded: %+v %v", cfg, err)
	}
	if _, err := tlsConfigFor(Profile{Addrs: []string{"localhost:6380"}, TLS: true, TLSCAFile: filepath.Join(dir, "missing.pem")}); err == nil {
		t.Errorf("missing CA file should be an error")
	}
	junk := filepath.Join(dir, "junk.pem")
	if err := os.WriteFile(junk, []byte("not a certificate"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := tlsConfigFor(Profile{Addrs: []string{"localhost:6380"}, TLS: true, TLSCAFile: junk}); err == nil {
		t.Errorf("garbage CA file should be an error")
	}
	// Client certificate and key for mutual TLS.
	cfg, err = tlsConfigFor(Profile{Addrs: []string{"localhost:6380"}, TLS: true, TLSCertFile: certFile, TLSKeyFile: keyFile})
	if err != nil || len(cfg.Certificates) != 1 {
		t.Fatalf("client cert not loaded: %+v %v", cfg, err)
	}
	if _, err := tlsConfigFor(Profile{Addrs: []string{"localhost:6380"}, TLS: true, TLSCertFile: certFile, TLSKeyFile: junk}); err == nil {
		t.Errorf("bad client key should be an error")
	}
}

// TestTLSConfigForExpandsHome: CA, client certificate and key paths
// starting with ~/ are read from the user's home directory.
func TestTLSConfigForExpandsHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	certFile, keyFile := writeSelfSigned(t, home)
	cfg, err := tlsConfigFor(Profile{
		Addrs:       []string{"localhost:6380"},
		TLS:         true,
		TLSCAFile:   filepath.Join("~", filepath.Base(certFile)),
		TLSCertFile: filepath.Join("~", filepath.Base(certFile)),
		TLSKeyFile:  filepath.Join("~", filepath.Base(keyFile)),
	})
	if err != nil {
		t.Fatalf("tlsConfigFor with ~/ paths: %v", err)
	}
	if cfg.RootCAs == nil || len(cfg.Certificates) != 1 {
		t.Errorf("CA or client cert not loaded from home: %+v", cfg)
	}
}
