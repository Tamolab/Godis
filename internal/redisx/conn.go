package redisx

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	redis "github.com/redis/go-redis/v9"
	"golang.org/x/crypto/ssh"
)

// Errors a caller can tell apart.
var (
	// ErrReadOnly is returned for every write while the connection is in
	// read-only mode, which is where a new connection starts.
	ErrReadOnly = errors.New("read-only mode: write refused")
	// ErrKeyExists is returned by Create when the key is already there.
	ErrKeyExists = errors.New("key already exists")
	// ErrKeyNotFound is returned when the key is gone.
	ErrKeyNotFound = errors.New("key does not exist")
	// ErrUnsupportedType is returned for a Redis type Godis does not show.
	ErrUnsupportedType = errors.New("unsupported data type")
)

// ClusterNode is one node found in a cluster, as CLUSTER SLOTS reports
// it: a master with the hash slots it holds, or a replica and its master.
type ClusterNode struct {
	Addr   string
	Role   string // "master" or "replica"
	Master string // master's address for a replica, empty for a master
	Slots  int    // hash slots held, 0 for a replica
}

// ServerInfo is what Godis knows about the server on the other end.
type ServerInfo struct {
	Version   string
	Role      string // master or replica
	Masters   int    // cluster masters, 1 for standalone and sentinel
	Replicas  int    // connected replicas
	Databases int
	// Nodes is the discovered cluster topology (masters first, then
	// replicas); nil outside cluster mode. A profile may hold only a seed
	// address, so the rest of the cluster is listed from CLUSTER SLOTS.
	Nodes []ClusterNode
}

// Conn is one connected profile: a go-redis client plus per-database or
// per-shard scan clients and the read-only switch.
type Conn struct {
	profile Profile
	mode    Mode
	rdb     redis.UniversalClient

	// tls is the TLS setting every client of the session shares, nil
	// unless the profile has TLS on. dialer dials through the SSH tunnel,
	// nil without one.
	tls    *tls.Config
	dialer func(ctx context.Context, network, addr string) (net.Conn, error)
	ssh    *ssh.Client

	info     ServerInfo
	readOnly atomic.Bool

	mu          sync.Mutex
	clients     map[string]*redis.Client // interactive: key list, values, writes
	scanClients map[string]*redis.Client // background tree scans, own pool so they never starve reads
	closed      bool
}

// ScopeKind tells a database from a cluster shard.
type ScopeKind int

const (
	// ScopeDB is a database (db0, db1…) of a standalone or sentinel server.
	ScopeDB ScopeKind = iota
	// ScopeShard is one master of a cluster, holding every database's keys
	// of its slots.
	ScopeShard
)

// Scope is a first-level node of the key tree: a database or a shard.
type Scope struct {
	ID    string // "db0" or the shard's address
	Label string // shown name: "db0" or "127.0.0.1:7001"
	Kind  ScopeKind
	DB    int    // database index (ScopeDB)
	Addr  string // master address (ScopeShard)
	Count int    // keys, from INFO keyspace or DBSIZE; -1 when unknown
}

// Client options shared by every client Godis makes.
const (
	dialTimeout  = 4 * time.Second
	readTimeout  = 8 * time.Second
	writeTimeout = 8 * time.Second
)

// Connect resolves the mode (when Auto), builds the client and checks the
// server answers. The connection starts read-only: writes are refused
// until the caller opens them with SetReadOnly(false).
func Connect(ctx context.Context, p Profile) (*Conn, error) {
	p.Normalize()
	if err := p.Validate(); err != nil {
		return nil, err
	}
	tlsCfg, err := tlsConfigFor(p)
	if err != nil {
		return nil, err
	}
	c := &Conn{profile: p, clients: map[string]*redis.Client{}, scanClients: map[string]*redis.Client{}, tls: tlsCfg}
	c.readOnly.Store(true)
	if p.SSH {
		tunnel, err := dialSSH(p)
		if err != nil {
			return nil, fmt.Errorf("SSH tunnel to %s failed: %w", p.SSHHost, err)
		}
		c.ssh = tunnel
		c.dialer = c.dialViaTunnel
	}

	mode := p.Mode
	// For Auto, probe with the standalone client the session would use
	// anyway; a cluster answer replaces it, a standalone one reuses it
	// (saving one extra connection and handshake on every connect).
	var probe *redis.Client
	if mode == ModeAuto {
		if p.MasterName != "" {
			mode = ModeSentinel
		} else {
			probe = newStandaloneClient(p, c.dialer, tlsCfg)
			if clusterEnabled(ctx, probe) {
				mode = ModeCluster
				_ = probe.Close()
				probe = nil
			} else {
				mode = ModeStandalone
			}
		}
	}
	c.mode = mode
	if probe != nil {
		c.rdb = probe
	} else {
		switch mode {
		case ModeSentinel:
			c.rdb = redis.NewFailoverClient(&redis.FailoverOptions{
				MasterName:              p.MasterName,
				SentinelAddrs:           p.Addrs,
				Username:                p.Username,
				Password:                p.Password,
				DB:                      p.DB,
				DialTimeout:             dialTimeout,
				ReadTimeout:             readTimeout,
				WriteTimeout:            writeTimeout,
				ContextTimeoutEnabled:   true,
				PoolSize:                4,
				MaxRetries:              2,
				RouteByLatency:          false,
				SentinelUsername:        p.SentinelUser,
				SentinelPassword:        p.SentinelPass,
				ReplicaOnly:             false,
				UseDisconnectedReplicas: false,
				TLSConfig:               tlsCfg,
				Dialer:                  c.dialer,
			})
		case ModeCluster:
			c.rdb = redis.NewClusterClient(&redis.ClusterOptions{
				Addrs:                 p.Addrs,
				Username:              p.Username,
				Password:              p.Password,
				DialTimeout:           dialTimeout,
				ReadTimeout:           readTimeout,
				WriteTimeout:          writeTimeout,
				ContextTimeoutEnabled: true,
				TLSConfig:             tlsCfg,
				Dialer:                c.dialer,
			})
		default:
			c.rdb = newStandaloneClient(p, c.dialer, tlsCfg)
		}
	}

	pingCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	if err := c.rdb.Ping(pingCtx).Err(); err != nil {
		c.Close()
		return nil, fmt.Errorf("connection to %s failed: %w", strings.Join(p.Addrs, ", "), err)
	}
	if err := c.loadInfo(ctx); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

// tlsConfigFor builds the TLS settings of a profile: nil unless TLS is on.
// The server name is the host of the first address, so a certificate
// issued for that host (or a self-signed one, with TLSSkipVerify) checks
// out; other addresses of a cluster or sentinel list share the name.
// TLSCAFile adds the CA to verify the server's certificate, and
// TLSCertFile/TLSKeyFile are the client's own certificate for mutual TLS.
func tlsConfigFor(p Profile) (*tls.Config, error) {
	if !p.TLS {
		return nil, nil
	}
	cfg := &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: p.TLSSkipVerify}
	if len(p.Addrs) > 0 {
		host := p.Addrs[0]
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		if host != "" {
			cfg.ServerName = host
		}
	}
	if p.TLSCAFile != "" {
		pem, err := os.ReadFile(ExpandHome(p.TLSCAFile))
		if err != nil {
			return nil, fmt.Errorf("failed to read CA certificate: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, errors.New("no usable PEM certificate in the CA file")
		}
		cfg.RootCAs = pool
	}
	if p.TLSCertFile != "" {
		cert, err := tls.LoadX509KeyPair(ExpandHome(p.TLSCertFile), ExpandHome(p.TLSKeyFile))
		if err != nil {
			return nil, fmt.Errorf("failed to read client certificate / key: %w", err)
		}
		cfg.Certificates = []tls.Certificate{cert}
	}
	return cfg, nil
}

// newStandaloneClient builds the client used for standalone sessions and
// for probing Auto mode.
func newStandaloneClient(p Profile, dialer func(ctx context.Context, network, addr string) (net.Conn, error), tlsCfg *tls.Config) *redis.Client {
	return redis.NewClient(&redis.Options{
		Addr:                  p.Addrs[0],
		Username:              p.Username,
		Password:              p.Password,
		DB:                    p.DB,
		DialTimeout:           dialTimeout,
		ReadTimeout:           readTimeout,
		WriteTimeout:          writeTimeout,
		ContextTimeoutEnabled: true,
		PoolSize:              8,
		TLSConfig:             tlsCfg,
		Dialer:                dialer,
	})
}

// clusterEnabled asks a standalone client whether the server runs a
// cluster. Any error keeps the session standalone; the following PING
// reports the real connection error.
func clusterEnabled(ctx context.Context, cl *redis.Client) bool {
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	info, err := cl.Info(cctx, "cluster").Result()
	return err == nil && strings.Contains(info, "cluster_enabled:1")
}

func (c *Conn) loadInfo(ctx context.Context) error {
	ictx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	info, err := c.rdb.Info(ictx).Result()
	if err != nil {
		return fmt.Errorf("failed to read server info: %w", err)
	}
	m := parseInfo(info)
	c.info = ServerInfo{
		Version:   m["redis_version"],
		Role:      m["role"],
		Masters:   1,
		Replicas:  atoiSafe(m["connected_slaves"]),
		Databases: atoiSafe(m["databases"]),
	}
	if c.mode == ModeCluster {
		if masters, replicas, nodes, err := c.clusterTopology(ictx); err == nil {
			c.info.Masters = len(masters)
			c.info.Replicas = replicas
			c.info.Nodes = nodes
		}
	}
	return nil
}

// clusterTopology lists each master holding slots, counts replicas and
// returns the whole topology with each node's role.
func (c *Conn) clusterTopology(ctx context.Context) (masters []string, replicas int, nodes []ClusterNode, err error) {
	cc, ok := c.rdb.(*redis.ClusterClient)
	if !ok {
		return nil, 0, nil, errors.New("not a cluster client")
	}
	slots, err := cc.ClusterSlots(ctx).Result()
	if err != nil {
		return nil, 0, nil, err
	}
	masters, nodes, replicas = clusterNodesFromSlots(slots)
	return masters, replicas, nodes, nil
}

// clusterNodesFromSlots folds CLUSTER SLOTS into one entry per node: the
// first node of every slot range is its master, the rest are replicas of
// that master. Masters come first, each side sorted by address so the
// display order stays steady between refreshes.
func clusterNodesFromSlots(slots []redis.ClusterSlot) (masters []string, nodes []ClusterNode, replicas int) {
	byMaster := map[string]*ClusterNode{}
	replicaMaster := map[string]string{}
	for _, s := range slots {
		if len(s.Nodes) == 0 || s.Nodes[0].Addr == "" {
			continue
		}
		maddr := s.Nodes[0].Addr
		m := byMaster[maddr]
		if m == nil {
			m = &ClusterNode{Addr: maddr, Role: "master"}
			byMaster[maddr] = m
		}
		if s.End >= s.Start {
			m.Slots += s.End - s.Start + 1
		}
		for _, n := range s.Nodes[1:] {
			if n.Addr == "" || n.Addr == maddr {
				continue
			}
			if _, dup := replicaMaster[n.Addr]; !dup {
				replicaMaster[n.Addr] = maddr
			}
		}
	}
	masters = make([]string, 0, len(byMaster))
	for a := range byMaster {
		masters = append(masters, a)
	}
	sort.Strings(masters)
	for _, a := range masters {
		nodes = append(nodes, *byMaster[a])
	}
	repAddrs := make([]string, 0, len(replicaMaster))
	for a := range replicaMaster {
		if _, isMaster := byMaster[a]; !isMaster {
			repAddrs = append(repAddrs, a)
		}
	}
	sort.Strings(repAddrs)
	for _, a := range repAddrs {
		nodes = append(nodes, ClusterNode{Addr: a, Role: "replica", Master: replicaMaster[a]})
	}
	return masters, nodes, len(repAddrs)
}

// parseInfo turns INFO's "key:value" lines into a map.
func parseInfo(s string) map[string]string {
	m := map[string]string{}
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if k, v, ok := strings.Cut(line, ":"); ok {
			m[k] = v
		}
	}
	return m
}

func atoiSafe(s string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
}

// Profile returns the normalized profile the connection was made from.
func (c *Conn) Profile() Profile { return c.profile }

// Mode returns the mode the connection ended up in (Auto resolved).
func (c *Conn) Mode() Mode { return c.mode }

// Info returns the server details read at connect time.
func (c *Conn) Info() ServerInfo { return c.info }

// IsReadOnly reports whether writes are refused.
func (c *Conn) IsReadOnly() bool { return c.readOnly.Load() }

// SetReadOnly opens or closes writes. Connections start read-only.
func (c *Conn) SetReadOnly(v bool) { c.readOnly.Store(v) }

func (c *Conn) writable() error {
	if c.readOnly.Load() {
		return ErrReadOnly
	}
	return nil
}

// Close releases every client the connection made.
func (c *Conn) Close() error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	clients := c.clients
	c.clients = nil
	scanClients := c.scanClients
	c.scanClients = nil
	c.mu.Unlock()
	for _, cl := range clients {
		_ = cl.Close()
	}
	for _, cl := range scanClients {
		_ = cl.Close()
	}
	var err error
	if c.rdb != nil {
		err = c.rdb.Close()
	}
	if c.ssh != nil {
		_ = c.ssh.Close()
	}
	return err
}

// scanClient returns the interactive client of the scope: key lists,
// value reads and writes. Background tree scans use loaderClient instead,
// so a busy scan cannot hold up what the user is looking at.
func (c *Conn) scanClient(scope Scope) (*redis.Client, error) {
	return c.scopeClient(scope, c.clients)
}

// loaderClient returns the client the layered loader scans with; it has
// its own pool (ScanPoolSize connections) separate from interactive reads.
func (c *Conn) loaderClient(scope Scope) (*redis.Client, error) {
	return c.scopeClient(scope, c.scanClients)
}

func (c *Conn) scopeClient(scope Scope, table map[string]*redis.Client) (*redis.Client, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil, errors.New("connection closed")
	}
	if cl, ok := table[scope.ID]; ok {
		return cl, nil
	}
	cl := c.newScopeClient(scope)
	table[scope.ID] = cl
	return cl, nil
}

// newScopeClient makes a client for one database or shard. The caller
// holds c.mu.
func (c *Conn) newScopeClient(scope Scope) *redis.Client {
	var cl *redis.Client
	switch c.mode {
	case ModeCluster:
		addr := scope.Addr
		if addr == "" {
			addr = scope.ID
		}
		cl = redis.NewClient(&redis.Options{
			Addr:                  addr,
			Username:              c.profile.Username,
			Password:              c.profile.Password,
			DB:                    0,
			DialTimeout:           dialTimeout,
			ReadTimeout:           readTimeout,
			WriteTimeout:          writeTimeout,
			ContextTimeoutEnabled: true,
			PoolSize:              ScanPoolSize,
			TLSConfig:             c.tls,
			Dialer:                c.dialer,
		})
	case ModeSentinel:
		cl = redis.NewFailoverClient(&redis.FailoverOptions{
			MasterName:            c.profile.MasterName,
			SentinelAddrs:         c.profile.Addrs,
			SentinelUsername:      c.profile.SentinelUser,
			SentinelPassword:      c.profile.SentinelPass,
			Username:              c.profile.Username,
			Password:              c.profile.Password,
			DB:                    scope.DB,
			DialTimeout:           dialTimeout,
			ReadTimeout:           readTimeout,
			WriteTimeout:          writeTimeout,
			ContextTimeoutEnabled: true,
			PoolSize:              ScanPoolSize,
			TLSConfig:             c.tls,
			Dialer:                c.dialer,
		})
	default:
		cl = redis.NewClient(&redis.Options{
			Addr:                  c.profile.Addrs[0],
			Username:              c.profile.Username,
			Password:              c.profile.Password,
			DB:                    scope.DB,
			DialTimeout:           dialTimeout,
			ReadTimeout:           readTimeout,
			WriteTimeout:          writeTimeout,
			ContextTimeoutEnabled: true,
			PoolSize:              ScanPoolSize,
			TLSConfig:             c.tls,
			Dialer:                c.dialer,
		})
	}
	return cl
}

// writeClient picks the client for a write: the cluster client routes by
// key (a new key may live on another shard), the others write to the
// scope's database.
func (c *Conn) writeClient(scope Scope) (redis.Cmdable, error) {
	if c.mode == ModeCluster {
		return c.rdb, nil
	}
	return c.scanClient(scope)
}
