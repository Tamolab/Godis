// Package redisx wraps go-redis for Godis: connection profiles, mode
// resolution (standalone, sentinel, cluster), namespace scanning and
// key-value operations with a read-only guard.
package redisx

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
)

// Mode is how a connection reaches Redis.
type Mode string

const (
	// ModeAuto asks the server: cluster-enabled nodes become Cluster, the
	// rest Standalone. A master name turns Auto into Sentinel.
	ModeAuto       Mode = "auto"
	ModeStandalone Mode = "standalone"
	ModeSentinel   Mode = "sentinel"
	ModeCluster    Mode = "cluster"
)

// Label is the mode's name in the interface.
func (m Mode) Label() string {
	switch m {
	case ModeStandalone:
		return "Standalone"
	case ModeSentinel:
		return "Sentinel"
	case ModeCluster:
		return "Cluster"
	default:
		return "Auto"
	}
}

// Defaults of a profile and the limits of its loader settings.
const (
	// DefaultConcurrency keeps background scans light by default; each
	// expanded node is a full SCAN MATCH pass, so more workers rarely help.
	DefaultConcurrency = 2
	// DefaultAutoDepth 0: on connect only the first layer (databases or
	// shards) is listed; deeper layers load when their node is opened.
	DefaultAutoDepth = 0
	DefaultSeparator = ":"
	// ScanPoolSize is the connection pool size of one per-scope Redis
	// client; the scan worker limit never goes past it so every worker
	// has a pooled connection of its own.
	ScanPoolSize = 4
	// MaxConcurrency is the most workers a profile may ask for.
	MaxConcurrency = ScanPoolSize
	// MaxAutoDepth 1 keeps automatic pre-expansion to scanning the first
	// layer (databases / shards) at most: deeper layers are full DB scans
	// per namespace, which explodes on large keyspaces, so they only load
	// when the user opens them.
	MaxAutoDepth = 1
	// DefaultScanCount is the SCAN COUNT hint: how many keys one SCAN
	// call asks Redis to inspect. Larger batches mean fewer round trips
	// but longer server-side pauses per call.
	DefaultScanCount = 1000
	MinScanCount     = 100
	MaxScanCount     = 10000
)

// NormalizeScanCount clamps a profile's SCAN COUNT into its valid range.
func NormalizeScanCount(n int) int {
	if n == 0 {
		return DefaultScanCount
	}
	if n < MinScanCount {
		return MinScanCount
	}
	if n > MaxScanCount {
		return MaxScanCount
	}
	return n
}

// Profile is a saved connection.
type Profile struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Env           string   `json:"env,omitempty"` // Local, Staging or Prod (a label for the UI)
	Mode          Mode     `json:"mode"`
	Addrs         []string `json:"addrs"`
	MasterName    string   `json:"masterName,omitempty"`
	Username      string   `json:"username,omitempty"`
	Password      string   `json:"password,omitempty"`
	SentinelUser  string   `json:"sentinelUser,omitempty"` // sentinel's own ACL user (requirepass in sentinel.conf)
	SentinelPass  string   `json:"sentinelPassword,omitempty"`
	DB            int      `json:"db"`
	TLS           bool     `json:"tls,omitempty"`
	TLSSkipVerify bool     `json:"tlsSkipVerify,omitempty"`
	TLSCAFile     string   `json:"tlsCAFile,omitempty"`   // PEM of the CA to verify the server with
	TLSCertFile   string   `json:"tlsCertFile,omitempty"` // client certificate for mutual TLS
	TLSKeyFile    string   `json:"tlsKeyFile,omitempty"`  // client key of TLSCertFile
	SSH           bool     `json:"ssh,omitempty"`
	SSHHost       string   `json:"sshHost,omitempty"` // jump host, host:port (port 22 when left out)
	SSHUser       string   `json:"sshUser,omitempty"`
	SSHPassword   string   `json:"sshPassword,omitempty"`
	SSHKeyFile    string   `json:"sshKeyFile,omitempty"`       // private key, instead of SSHPassword
	SSHKeyPass    string   `json:"sshKeyPassphrase,omitempty"` // passphrase of SSHKeyFile, when it has one
	SSHKnownHosts string   `json:"sshKnownHosts,omitempty"`    // known_hosts file verifying the jump host; empty skips the check
	SSHAgent      bool     `json:"sshAgent,omitempty"`         // take identities from ssh-agent (SSH_AUTH_SOCK)
	Separator     string   `json:"separator"`
	Concurrency   int      `json:"concurrency"`
	AutoDepth     int      `json:"autoDepth"`
	ScanCount     int      `json:"scanCount,omitempty"`
}

// NewID returns a short random identifier. When the system random source
// fails it falls back to a time and counter based ID that still differs
// between connections: the ID keys both import merging and stored
// passwords, so a constant would make profiles collide.
func NewID() string {
	var b [6]byte
	if _, err := rand.Read(b[:]); err == nil {
		return hex.EncodeToString(b[:])
	}
	return fmt.Sprintf("conn-%x-%d", time.Now().UnixNano(), fallbackSeq.Add(1))
}

// fallbackSeq keeps NewID's fallback distinct within one process.
var fallbackSeq atomic.Uint64

// Normalize fills defaults and cleans the address list. It edits the
// profile in place.
func (p *Profile) Normalize() {
	p.Name = strings.TrimSpace(p.Name)
	switch strings.ToLower(strings.TrimSpace(p.Env)) {
	case "staging":
		p.Env = "Staging"
	case "prod", "production":
		p.Env = "Prod"
	case "local", "":
		p.Env = "Local"
	}
	p.Addrs = SplitAddrs(p.Addrs)
	p.MasterName = strings.TrimSpace(p.MasterName)
	p.TLSCAFile = strings.TrimSpace(p.TLSCAFile)
	p.TLSCertFile = strings.TrimSpace(p.TLSCertFile)
	p.TLSKeyFile = strings.TrimSpace(p.TLSKeyFile)
	p.SentinelUser = strings.TrimSpace(p.SentinelUser)
	p.SSHHost = strings.TrimSpace(p.SSHHost)
	p.SSHUser = strings.TrimSpace(p.SSHUser)
	p.SSHKeyFile = strings.TrimSpace(p.SSHKeyFile)
	p.SSHKnownHosts = strings.TrimSpace(p.SSHKnownHosts)
	if p.SSHHost != "" && !strings.Contains(p.SSHHost, ":") {
		p.SSHHost += ":22"
	}
	if !p.TLS {
		p.TLSSkipVerify = false
		p.TLSCAFile, p.TLSCertFile, p.TLSKeyFile = "", "", ""
	}
	if !p.SSH {
		p.SSHHost, p.SSHUser, p.SSHPassword, p.SSHKeyFile, p.SSHKeyPass, p.SSHKnownHosts, p.SSHAgent = "", "", "", "", "", "", false
	}
	// Sentinel details fit sentinel mode, and Auto with a master name,
	// which becomes sentinel.
	if p.Mode != ModeSentinel && (p.Mode != ModeAuto || p.MasterName == "") {
		p.SentinelUser, p.SentinelPass = "", ""
	}
	if p.Mode == "" {
		p.Mode = ModeAuto
	}
	if p.Separator == "" {
		p.Separator = DefaultSeparator
	}
	if p.Concurrency == 0 {
		p.Concurrency = DefaultConcurrency
	}
	if p.Concurrency < 1 {
		p.Concurrency = 1
	}
	if p.Concurrency > MaxConcurrency {
		p.Concurrency = MaxConcurrency
	}
	if p.AutoDepth < 0 {
		p.AutoDepth = DefaultAutoDepth
	}
	if p.AutoDepth > MaxAutoDepth {
		p.AutoDepth = MaxAutoDepth
	}
	p.ScanCount = NormalizeScanCount(p.ScanCount)
	if p.DB < 0 {
		p.DB = 0
	}
	if p.ID == "" {
		p.ID = NewID()
	}
	if p.Name == "" {
		if len(p.Addrs) > 0 {
			p.Name = p.Addrs[0]
		} else {
			p.Name = "Unnamed connection"
		}
	}
}

// Validate reports what keeps the profile from connecting.
func (p Profile) Validate() error { return p.validate(true) }

// validate is Validate; strict also asks for the SSH login secret, which
// an exported file does not carry (secrets stay out of exports), so an
// import passes strict=false and lets the user fill it in later.
func (p Profile) validate(strict bool) error {
	if len(p.Addrs) == 0 {
		return errors.New("Enter at least one address (host:port)")
	}
	for _, a := range p.Addrs {
		host, port, ok := strings.Cut(a, ":")
		if !ok || host == "" || port == "" {
			return fmt.Errorf("address %q is invalid; expected host:port", a)
		}
	}
	if p.Mode == ModeSentinel && p.MasterName == "" {
		return errors.New("Sentinel mode needs a master name")
	}
	if p.TLS {
		if p.TLSCertFile != "" && p.TLSKeyFile == "" {
			return errors.New("a client certificate needs a client key file too")
		}
		if p.TLSKeyFile != "" && p.TLSCertFile == "" {
			return errors.New("a client key needs a client certificate file too")
		}
	}
	if p.SSH {
		if p.SSHHost == "" {
			return errors.New("SSH tunnel needs a jump host address (host:port)")
		}
		if p.SSHUser == "" {
			return errors.New("SSH tunnel needs a jump host username")
		}
		if strict && p.SSHKeyFile == "" && p.SSHPassword == "" && !p.SSHAgent {
			return errors.New("SSH tunnel needs a password, a key file, or ssh-agent")
		}
		if p.SSHKeyPass != "" && p.SSHKeyFile == "" {
			return errors.New("a key passphrase needs a key file too")
		}
	}
	return nil
}

// SplitAddrs splits a comma, semicolon or newline separated list of
// addresses, trimming spaces and dropping duplicates.
func SplitAddrs(in []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, a := range in {
		for _, f := range strings.FieldsFunc(a, func(r rune) bool {
			return r == ',' || r == ';' || r == '\n' || r == '\t' || r == ' '
		}) {
			f = strings.TrimSpace(f)
			if f == "" || seen[f] {
				continue
			}
			seen[f] = true
			out = append(out, f)
		}
	}
	return out
}

// AddrsText joins the addresses as the form's one field shows them.
func (p Profile) AddrsText() string { return strings.Join(p.Addrs, ", ") }

// ConfigDir is where Godis keeps its files.
func ConfigDir() string {
	d, err := os.UserConfigDir()
	if err != nil || d == "" {
		d = "."
	}
	return filepath.Join(d, "godis")
}

// ProfilesPath is the connections file.
func ProfilesPath() string { return filepath.Join(ConfigDir(), "connections.json") }

// LoadProfiles reads the saved profiles. A missing or unreadable file is
// an empty list. Secrets kept in the secret store (see SetSecretStore)
// are filled in; secrets still in the file stay as they are. A file
// that cannot be parsed is moved aside so the next save does not overwrite
// it; LoadProfilesReport also returns the warning about it.
func LoadProfiles() []Profile {
	ps, _ := LoadProfilesReport()
	return ps
}

// LoadProfilesReport is LoadProfiles plus a warning when the file could
// not be read or parsed. A file that is not valid JSON is renamed to
// connections.json.corrupt-<time> next to it, keeping what it held for the
// user to recover; the returned list is empty then.
func LoadProfilesReport() (profiles []Profile, warning string) {
	path := ProfilesPath()
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, ""
		}
		return nil, fmt.Sprintf("failed to read connections file %s: %v", path, err)
	}
	var out []Profile
	if err := json.Unmarshal(data, &out); err != nil {
		bak := path + ".corrupt-" + time.Now().Format("20060102-150405")
		if rerr := os.Rename(path, bak); rerr != nil {
			return nil, fmt.Sprintf("cannot parse connections file %s (%v), and backup failed: %v", path, err, rerr)
		}
		return nil, fmt.Sprintf("cannot parse connections file; backed up to %s and the connection list was reset", bak)
	}
	for i := range out {
		out[i].Normalize()
		out[i].secretsFromStore()
	}
	return out, ""
}

// SaveProfiles writes the profiles with owner-only permissions. When a
// secret store is set, each password / passphrase moves there and the file
// keeps no plaintext secret; the secrets of profiles that are gone are
// deleted from the store.
func SaveProfiles(ps []Profile) error {
	if err := os.MkdirAll(ConfigDir(), 0o700); err != nil {
		return err
	}
	out := make([]Profile, len(ps))
	copy(out, ps)
	keep := map[string]bool{}
	for i := range out {
		keep[out[i].ID] = true
		out[i].secretsToStore()
	}
	// The secrets of profiles that are gone are deleted only after the
	// new file is in place: a failed write leaves the store untouched.
	old := storedProfileIDs()
	data, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return err
	}
	tmp := ProfilesPath() + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, ProfilesPath()); err != nil {
		return err
	}
	forgetSecrets(old, keep)
	return nil
}

// storedProfileIDs lists the IDs in the profiles file, as it is now, for
// knowing which stored secrets to delete when a profile is removed.
func storedProfileIDs() []string {
	data, err := os.ReadFile(ProfilesPath())
	if err != nil {
		return nil
	}
	var ps []Profile
	if err := json.Unmarshal(data, &ps); err != nil {
		return nil
	}
	ids := make([]string, 0, len(ps))
	for _, p := range ps {
		if p.ID != "" {
			ids = append(ids, p.ID)
		}
	}
	return ids
}
