package redisx

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/crypto/ssh/knownhosts"
)

// sshProxy is a tiny SSH jump host, in process: password or public-key
// login, and direct-tcpip channels dialled to wherever they ask, which
// is all a TCP tunnel needs. tunnels counts the channels it opened.
type sshProxy struct {
	addr    string
	hostKey ssh.PublicKey
	mu      sync.Mutex
	tunnels int
}

func (p *sshProxy) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.tunnels
}

func startSSHProxy(t *testing.T, user, password string, keys ...ssh.PublicKey) *sshProxy {
	t.Helper()
	hostKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(hostKey)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{}
	if password != "" {
		cfg.PasswordCallback = func(c ssh.ConnMetadata, pass []byte) (*ssh.Permissions, error) {
			if c.User() == user && string(pass) == password {
				return nil, nil
			}
			return nil, errors.New("wrong user or password")
		}
	}
	if len(keys) > 0 {
		cfg.PublicKeyCallback = func(c ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if c.User() == user {
				for _, k := range keys {
					if bytes.Equal(k.Marshal(), key.Marshal()) {
						return nil, nil
					}
				}
			}
			return nil, errors.New("key not allowed")
		}
	}
	cfg.AddHostKey(signer)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	px := &sshProxy{addr: ln.Addr().String(), hostKey: signer.PublicKey()}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go px.serve(conn, cfg)
		}
	}()
	return px
}

func (p *sshProxy) serve(conn net.Conn, cfg *ssh.ServerConfig) {
	sconn, chans, reqs, err := ssh.NewServerConn(conn, cfg)
	if err != nil {
		_ = conn.Close()
		return
	}
	go ssh.DiscardRequests(reqs)
	go func() {
		for newCh := range chans {
			if newCh.ChannelType() != "direct-tcpip" {
				_ = newCh.Reject(ssh.UnknownChannelType, "only direct-tcpip here")
				continue
			}
			var msg struct {
				DestAddr   string
				DestPort   uint32
				OriginAddr string
				OriginPort uint32
			}
			if err := ssh.Unmarshal(newCh.ExtraData(), &msg); err != nil {
				_ = newCh.Reject(ssh.ConnectionFailed, "bad payload")
				continue
			}
			target := net.JoinHostPort(msg.DestAddr, strconv.Itoa(int(msg.DestPort)))
			upstream, err := net.DialTimeout("tcp", target, 2*time.Second)
			if err != nil {
				_ = newCh.Reject(ssh.ConnectionFailed, err.Error())
				continue
			}
			ch, chReqs, err := newCh.Accept()
			if err != nil {
				_ = upstream.Close()
				continue
			}
			go ssh.DiscardRequests(chReqs)
			p.mu.Lock()
			p.tunnels++
			p.mu.Unlock()
			go func() {
				done := make(chan struct{}, 2)
				go func() { _, _ = io.Copy(ch, upstream); done <- struct{}{} }()
				go func() { _, _ = io.Copy(upstream, ch); done <- struct{}{} }()
				<-done
				_ = ch.Close()
				_ = upstream.Close()
			}()
		}
		_ = sconn.Close()
	}()
}

func TestSSHTunnelIntegration(t *testing.T) {
	ctx := context.Background()
	addr := startRedis(t, "ssh-redis")
	px := startSSHProxy(t, "tunnel", "s3cret")

	p := Profile{Mode: ModeAuto, Addrs: []string{addr}, SSH: true, SSHHost: px.addr, SSHUser: "tunnel", SSHPassword: "s3cret"}
	p.Normalize()
	if p.SSHHost != px.addr {
		t.Fatalf("SSHHost = %q", p.SSHHost)
	}
	c, err := Connect(ctx, p)
	if err != nil {
		t.Fatalf("connect through SSH: %v", err)
	}
	if c.Mode() != ModeStandalone {
		t.Errorf("auto mode through tunnel = %s", c.Mode())
	}
	if px.count() == 0 {
		t.Errorf("no tunnel channel was opened: traffic did not go through SSH")
	}
	scopes, err := c.Scopes(ctx)
	if err != nil || len(scopes) < 1 {
		t.Fatalf("scopes through tunnel: %v %v", scopes, err)
	}
	c.SetReadOnly(false)
	scope := scopes[0]
	if err := c.SetString(ctx, scope, "ssh:key", "via tunnel"); err != nil {
		t.Fatalf("write through tunnel: %v", err)
	}
	v, err := c.GetValue(ctx, scope, "ssh:key")
	if err != nil || v.Str != "via tunnel" {
		t.Fatalf("read through tunnel: %+v %v", v, err)
	}
	keys, _, err := c.ListKeys(ctx, scope, "", "", "", 10)
	if err != nil || len(keys) != 1 {
		t.Fatalf("list through tunnel: %v %v", keys, err)
	}
	if out, err := c.Exec(ctx, scope, []string{"DBSIZE"}); err != nil || out == "" {
		t.Fatalf("console through tunnel: %q %v", out, err)
	}
	_ = c.Close()

	// Wrong SSH password is refused with the tunnel named in the error.
	bad := p
	bad.SSHPassword = "wrong"
	if _, err := Connect(ctx, bad); err == nil || !strings.Contains(err.Error(), "SSH tunnel") {
		t.Fatalf("wrong SSH password error = %v", err)
	}
	// Missing SSH user is a validation error.
	noUser := p
	noUser.SSHUser = ""
	if err := noUser.Validate(); err == nil || !strings.Contains(err.Error(), "username") {
		t.Errorf("missing SSH user should fail validation: %v", err)
	}
	// No password and no key: refused.
	noAuth := p
	noAuth.SSHPassword = ""
	if err := noAuth.Validate(); err == nil {
		t.Errorf("SSH without password or key should fail validation")
	}
}

func TestSSHKeyFileAndNormalize(t *testing.T) {
	ctx := context.Background()
	addr := startRedis(t, "ssh-key-redis")

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sshPub, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKey(priv, "godis test")
	if err != nil {
		t.Fatal(err)
	}
	keyFile := filepath.Join(t.TempDir(), "id_ed25519")
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(block), 0o600); err != nil {
		t.Fatal(err)
	}
	px := startSSHProxy(t, "keyuser", "", sshPub)

	p := Profile{Mode: ModeStandalone, Addrs: []string{addr}, SSH: true, SSHHost: px.addr, SSHUser: "keyuser", SSHKeyFile: keyFile}
	p.Normalize()
	c, err := Connect(ctx, p)
	if err != nil {
		t.Fatalf("connect with key file: %v", err)
	}
	if err := c.Ping(ctx); err != nil {
		t.Fatalf("ping through key-file tunnel: %v", err)
	}
	_ = c.Close()

	// A passphrase-protected key says so instead of a cryptic parse error.
	enc, err := ssh.MarshalPrivateKeyWithPassphrase(priv, "godis test", []byte("passphrase"))
	if err != nil {
		t.Fatal(err)
	}
	encFile := filepath.Join(t.TempDir(), "id_enc")
	if err := os.WriteFile(encFile, pem.EncodeToMemory(enc), 0o600); err != nil {
		t.Fatal(err)
	}
	locked := p
	locked.SSHKeyFile = encFile
	if _, err := Connect(ctx, locked); err == nil || !strings.Contains(err.Error(), "passphrase") {
		t.Fatalf("encrypted key error = %v", err)
	}

	// A jump host written without a port gets 22; TLS/SSH details clear
	// when their switches are off.
	n := Profile{SSH: true, SSHHost: "jump.example.com", SSHUser: "u", SSHPassword: "p"}
	n.Normalize()
	if n.SSHHost != "jump.example.com:22" {
		t.Errorf("SSHHost normalized to %q", n.SSHHost)
	}
	off := Profile{TLS: false, TLSCAFile: "/x.pem", TLSSkipVerify: true, SSH: false, SSHHost: "h:22", SSHUser: "u", SSHPassword: "p"}
	off.Normalize()
	if off.TLSCAFile != "" || off.TLSSkipVerify || off.SSHHost != "" || off.SSHUser != "" || off.SSHPassword != "" {
		t.Errorf("details of off switches should be cleared: %+v", off)
	}
}

// TestProfileFilesExpandHome: an SSH key or known_hosts file written with
// a leading ~/ is read from the user's home directory, as the form's
// placeholder suggests.
func TestProfileFilesExpandHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	sshDir := filepath.Join(home, ".ssh")
	if err := os.MkdirAll(sshDir, 0o700); err != nil {
		t.Fatal(err)
	}

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sshPub, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKey(priv, "godis test")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sshDir, "id_test"), pem.EncodeToMemory(block), 0o600); err != nil {
		t.Fatal(err)
	}
	px := startSSHProxy(t, "keyuser", "", sshPub)

	client, err := dialSSH(Profile{SSHHost: px.addr, SSHUser: "keyuser", SSHKeyFile: "~/.ssh/id_test"})
	if err != nil {
		t.Fatalf("dialSSH with ~/ key file: %v", err)
	}
	_ = client.Close()

	line := knownhosts.Line([]string{knownhosts.Normalize(px.addr)}, px.hostKey)
	if err := os.WriteFile(filepath.Join(sshDir, "known_hosts"), []byte(line+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	check, err := sshHostKeyCallback(Profile{SSHKnownHosts: "~/.ssh/known_hosts"})
	if err != nil {
		t.Fatalf("known_hosts with ~/: %v", err)
	}
	remote := &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 22}
	if err := check(px.addr, remote, px.hostKey); err != nil {
		t.Errorf("pinned host key rejected: %v", err)
	}
}

// TestSSHKnownHostsAndPassphrase: the jump host's own key can be pinned
// with a known_hosts file, and an encrypted private key unlocks with its
// passphrase.
func TestSSHKnownHostsAndPassphrase(t *testing.T) {
	ctx := context.Background()
	addr := startRedis(t, "ssh-pinned")
	px := startSSHProxy(t, "tunnel", "s3cret")

	p := Profile{Mode: ModeStandalone, Addrs: []string{addr}, SSH: true, SSHHost: px.addr, SSHUser: "tunnel", SSHPassword: "s3cret"}
	p.Normalize()

	// The right host key in known_hosts lets the connection through.
	dir := t.TempDir()
	good := filepath.Join(dir, "known_hosts")
	line := knownhosts.Line([]string{knownhosts.Normalize(px.addr)}, px.hostKey)
	if err := os.WriteFile(good, []byte(line+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	pinned := p
	pinned.SSHKnownHosts = good
	c, err := Connect(ctx, pinned)
	if err != nil {
		t.Fatalf("connect with pinned host key: %v", err)
	}
	_ = c.Close()

	// A different key recorded for that address is refused.
	other := startSSHProxy(t, "tunnel", "s3cret")
	mismatch := filepath.Join(dir, "known_hosts.mismatch")
	badLine := knownhosts.Line([]string{knownhosts.Normalize(px.addr)}, other.hostKey)
	if err := os.WriteFile(mismatch, []byte(badLine+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	m := pinned
	m.SSHKnownHosts = mismatch
	if _, err := Connect(ctx, m); err == nil || !strings.Contains(err.Error(), "does not match the known_hosts entry") {
		t.Fatalf("mismatched host key error = %v", err)
	}

	// A host that is not listed at all is refused too.
	unknown := filepath.Join(dir, "known_hosts.empty")
	if err := os.WriteFile(unknown, []byte("# empty\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	u := pinned
	u.SSHKnownHosts = unknown
	if _, err := Connect(ctx, u); err == nil || !strings.Contains(err.Error(), "is not in known_hosts") {
		t.Fatalf("unknown host error = %v", err)
	}

	// A known_hosts file that is not there says so.
	missing := pinned
	missing.SSHKnownHosts = filepath.Join(dir, "nope")
	if _, err := Connect(ctx, missing); err == nil || !strings.Contains(err.Error(), "failed to read known_hosts") {
		t.Fatalf("missing known_hosts error = %v", err)
	}

	// An encrypted private key opens with its passphrase.
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sshPub, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKeyWithPassphrase(priv, "godis test", []byte("open sesame"))
	if err != nil {
		t.Fatal(err)
	}
	encFile := filepath.Join(dir, "id_enc")
	if err := os.WriteFile(encFile, pem.EncodeToMemory(block), 0o600); err != nil {
		t.Fatal(err)
	}
	kp := startSSHProxy(t, "keyuser", "", sshPub)
	withKey := Profile{Mode: ModeStandalone, Addrs: []string{addr}, SSH: true, SSHHost: kp.addr, SSHUser: "keyuser", SSHKeyFile: encFile}
	withKey.Normalize()

	// Without the passphrase the error asks for it.
	if _, err := Connect(ctx, withKey); err == nil || !strings.Contains(err.Error(), "enter its passphrase") {
		t.Fatalf("locked key error = %v", err)
	}
	// A wrong one is refused with its own message.
	wrong := withKey
	wrong.SSHKeyPass = "nope"
	if _, err := Connect(ctx, wrong); err == nil || !strings.Contains(err.Error(), "wrong passphrase") {
		t.Fatalf("wrong passphrase error = %v", err)
	}
	ok := withKey
	ok.SSHKeyPass = "open sesame"
	c, err = Connect(ctx, ok)
	if err != nil {
		t.Fatalf("connect with passphrase: %v", err)
	}
	if err := c.Ping(ctx); err != nil {
		t.Fatalf("ping through the unlocked tunnel: %v", err)
	}
	_ = c.Close()

	// A passphrase without a key file is a form error.
	if err := (Profile{Mode: ModeStandalone, Addrs: []string{addr}, SSH: true, SSHHost: kp.addr, SSHUser: "u", SSHPassword: "p", SSHKeyPass: "x"}).Validate(); err == nil {
		t.Errorf("passphrase without key file should fail validation")
	}
}

// startAgent serves an ssh-agent on a unix socket holding key, and points
// SSH_AUTH_SOCK at it for the test.
func startAgent(t *testing.T, key ed25519.PrivateKey) string {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "agent.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Skipf("unix sockets are not available here: %v", err)
	}
	ring := agent.NewKeyring()
	if key != nil {
		if err := ring.Add(agent.AddedKey{PrivateKey: key}); err != nil {
			t.Fatal(err)
		}
	}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { _ = agent.ServeAgent(ring, conn) }()
		}
	}()
	t.Cleanup(func() { _ = ln.Close() })
	t.Setenv("SSH_AUTH_SOCK", sock)
	return sock
}

// TestSSHAgent: identities come from ssh-agent through SSH_AUTH_SOCK: a
// loaded key logs in, an empty agent and a missing SSH_AUTH_SOCK say so.
func TestSSHAgent(t *testing.T) {
	ctx := context.Background()
	addr := startRedis(t, "ssh-agent-redis")

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sshPub, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	px := startSSHProxy(t, "agentuser", "", sshPub)
	startAgent(t, priv)

	p := Profile{Mode: ModeStandalone, Addrs: []string{addr}, SSH: true, SSHHost: px.addr, SSHUser: "agentuser", SSHAgent: true}
	p.Normalize()
	c, err := Connect(ctx, p)
	if err != nil {
		t.Fatalf("connect through ssh-agent: %v", err)
	}
	if err := c.Ping(ctx); err != nil {
		t.Fatalf("ping through the agent-authenticated tunnel: %v", err)
	}
	if px.count() == 0 {
		t.Errorf("no tunnel channel was opened")
	}
	_ = c.Close()

	// An empty agent: nothing to offer.
	startAgent(t, nil)
	if _, err := Connect(ctx, p); err == nil || !strings.Contains(err.Error(), "no loaded keys") {
		t.Fatalf("empty agent error = %v", err)
	}
	// No agent at all.
	t.Setenv("SSH_AUTH_SOCK", "")
	if _, err := Connect(ctx, p); err == nil || !strings.Contains(err.Error(), "SSH_AUTH_SOCK") {
		t.Fatalf("missing agent error = %v", err)
	}
	// A profile with the switch on passes validation without password or key.
	if err := p.Validate(); err != nil {
		t.Errorf("ssh-agent alone should satisfy validation: %v", err)
	}
	// The switch is dropped with the tunnel.
	off := Profile{SSH: false, SSHAgent: true}
	off.Normalize()
	if off.SSHAgent {
		t.Errorf("SSHAgent should clear when SSH is off")
	}
}
