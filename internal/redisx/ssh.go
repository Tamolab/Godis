package redisx

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"runtime"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/crypto/ssh/knownhosts"
)

// dialSSH opens the jump host of a profile with its password or private
// key (unencrypted, or encrypted with SSHKeyPass). The jump host's own
// key is verified against SSHKnownHosts when one is given; without one
// the host key is not checked (the Redis credentials still authenticate
// to Redis itself, but pinning the jump host is better).
func dialSSH(p Profile) (*ssh.Client, error) {
	var auths []ssh.AuthMethod
	if p.SSHKeyFile != "" {
		data, err := os.ReadFile(ExpandHome(p.SSHKeyFile))
		if err != nil {
			return nil, fmt.Errorf("failed to read private key: %w", err)
		}
		signer, err := parseSSHKey(data, p.SSHKeyPass)
		if err != nil {
			return nil, err
		}
		auths = append(auths, ssh.PublicKeys(signer))
	}
	if p.SSHAgent {
		// The agent's keys sign during the handshake below, so its
		// connection stays open until dialSSH returns.
		sock := os.Getenv("SSH_AUTH_SOCK")
		if sock == "" {
			return nil, errors.New("ssh-agent authentication needs SSH_AUTH_SOCK in the environment (start ssh-agent and run ssh-add first)")
		}
		if runtime.GOOS == "windows" {
			// Windows OpenSSH's agent listens on the named pipe
			// \\.\pipe\openssh-ssh-agent, not a unix socket.
			return nil, errors.New("ssh-agent (named pipe) is not supported on Windows; use a key file or password instead")
		}
		conn, err := net.DialTimeout("unix", sock, dialTimeout)
		if err != nil {
			return nil, fmt.Errorf("failed to connect to ssh-agent: %w", err)
		}
		defer conn.Close()
		signers, err := agent.NewClient(conn).Signers()
		if err != nil {
			return nil, fmt.Errorf("failed to read identities from ssh-agent: %w", err)
		}
		if len(signers) == 0 {
			return nil, errors.New("ssh-agent has no loaded keys (run ssh-add with your key first)")
		}
		auths = append(auths, ssh.PublicKeys(signers...))
	}
	if p.SSHPassword != "" {
		auths = append(auths, ssh.Password(p.SSHPassword))
	}
	if len(auths) == 0 {
		return nil, errors.New("SSH tunnel has no usable authentication: enter a password or key file, or enable ssh-agent in the connection settings")
	}
	check, err := sshHostKeyCallback(p)
	if err != nil {
		return nil, err
	}
	cfg := &ssh.ClientConfig{
		User:            p.SSHUser,
		Auth:            auths,
		HostKeyCallback: check,
		Timeout:         dialTimeout,
	}
	client, err := ssh.Dial("tcp", p.SSHHost, cfg)
	if err != nil {
		return nil, err
	}
	return client, nil
}

// parseSSHKey reads a private key: plain, or encrypted with pass. A key
// that needs a passphrase says so when none was given, and a wrong one
// says that itself instead of a parser error.
func parseSSHKey(data []byte, pass string) (ssh.Signer, error) {
	signer, err := ssh.ParsePrivateKey(data)
	if err == nil {
		return signer, nil
	}
	var needPass *ssh.PassphraseMissingError
	if errors.As(err, &needPass) {
		if pass == "" {
			return nil, errors.New("the private key is encrypted; enter its passphrase")
		}
		signer, perr := ssh.ParsePrivateKeyWithPassphrase(data, []byte(pass))
		if perr != nil {
			return nil, errors.New("wrong passphrase; cannot decrypt the private key")
		}
		return signer, nil
	}
	return nil, fmt.Errorf("failed to parse private key: %w", err)
}

// sshHostKeyCallback checks the jump host's key against a known_hosts
// file when the profile names one; without one every host key is
// accepted (InsecureIgnoreHostKey).
func sshHostKeyCallback(p Profile) (ssh.HostKeyCallback, error) {
	if p.SSHKnownHosts == "" {
		return ssh.InsecureIgnoreHostKey(), nil
	}
	check, err := knownhosts.New(ExpandHome(p.SSHKnownHosts))
	if err != nil {
		return nil, fmt.Errorf("failed to read known_hosts: %w", err)
	}
	return func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		if err := check(hostname, remote, key); err != nil {
			var kerr *knownhosts.KeyError
			if errors.As(err, &kerr) {
				if len(kerr.Want) == 0 {
					return fmt.Errorf("jump host %s's fingerprint is not in known_hosts", hostname)
				}
				return fmt.Errorf("jump host %s's fingerprint does not match the known_hosts entry", hostname)
			}
			return err
		}
		return nil
	}, nil
}

// dialViaTunnel dials network addr through the SSH client, the way
// go-redis's Dialer wants: every connection to Redis (and to the
// sentinel or cluster peers, by their remote addresses) goes through
// the jump host.
func (c *Conn) dialViaTunnel(ctx context.Context, network, addr string) (net.Conn, error) {
	if c.ssh == nil {
		var d net.Dialer
		return d.DialContext(ctx, network, addr)
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, dialTimeout)
		defer cancel()
	}
	type result struct {
		conn net.Conn
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		conn, err := c.ssh.Dial(network, addr)
		if err == nil && conn != nil {
			conn = tunnelConn{conn}
		}
		select {
		case ch <- result{conn, err}:
		case <-ctx.Done():
			// Nobody waits for it any more.
			if conn != nil {
				_ = conn.Close()
			}
		}
	}()
	select {
	case r := <-ch:
		return r.conn, r.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// tunnelConn is an SSH channel as a net.Conn: an SSH channel cannot carry
// deadlines (SetDeadline says "not supported") while go-redis sets one
// around every command, so the three deadline setters do nothing here.
// Commands on a tunnel stay bounded by their own context and timeouts
// where go-redis checks them itself.
type tunnelConn struct{ net.Conn }

func (tunnelConn) SetDeadline(time.Time) error      { return nil }
func (tunnelConn) SetReadDeadline(time.Time) error  { return nil }
func (tunnelConn) SetWriteDeadline(time.Time) error { return nil }
