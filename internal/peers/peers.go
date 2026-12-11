//go:build linux

// Package peers adds, disables and removes WireGuard peers. Changes span the
// server config, live interface, routes, and (for add/delete) client files;
// failures are rolled back where possible and partial recovery is reported.
package peers

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.zx2c4.com/wireguard/wgctrl"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"

	"github.com/maksim-chmel/wgtui/internal/conf"
)

// Kernel applies changes to the running interface.
type Kernel interface {
	// Apply adds, updates or removes one peer.
	Apply(dev string, p wgtypes.PeerConfig) error
	// Route adds or removes the route to a peer's address through dev.
	// wg-quick creates these routes when the interface comes up, but a
	// peer added afterwards has none: without it the replies to that peer
	// leave through the default route and are lost, although the handshake
	// succeeds.
	Route(dev string, prefix netip.Prefix, add bool) error
}

type wgctrlKernel struct{}

func (wgctrlKernel) Apply(dev string, p wgtypes.PeerConfig) error {
	c, err := wgctrl.New()
	if err != nil {
		return err
	}
	defer c.Close()
	return c.ConfigureDevice(dev, wgtypes.Config{Peers: []wgtypes.PeerConfig{p}})
}

func (wgctrlKernel) Route(dev string, p netip.Prefix, add bool) error {
	// Never replace or delete a route owned by another interface. This avoids
	// clobbering LAN/VPN routes that wgtui did not create.
	out, err := exec.Command("ip", "route", "show", "exact", p.String()).CombinedOutput()
	if err != nil {
		return fmt.Errorf("inspect route %s: %v: %s", p, err, strings.TrimSpace(string(out)))
	}
	current := strings.TrimSpace(string(out))
	if add {
		if current != "" {
			return fmt.Errorf("route %s already exists; refusing to replace or adopt it: %s", p, current)
		}
		out, err = exec.Command("ip", "route", "add", p.String(), "dev", dev).CombinedOutput()
		if err != nil {
			return fmt.Errorf("ip route add %s dev %s: %v: %s", p, dev, err, strings.TrimSpace(string(out)))
		}
		return nil
	}
	if current == "" {
		return nil
	}
	if !strings.Contains(" "+current+" ", " dev "+dev+" ") {
		return nil
	}
	out, err = exec.Command("ip", "route", "del", p.String(), "dev", dev).CombinedOutput()
	if err != nil {
		return fmt.Errorf("ip route del %s dev %s: %v: %s", p, dev, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Store is the configuration of one interface.
type Store struct {
	Dev    string
	Dir    string // linuxserver config dir, may be empty
	Conf   string // server config, empty if not found
	Kernel Kernel // live interface; wgctrl when created by New
}

// hostConfDir is where wg-quick keeps its configs. A variable for tests.
var hostConfDir = "/etc/wireguard"

var (
	errNoConf = errors.New("server config not found: read-only (use -c <config dir>)")
	validName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)
	validDev  = regexp.MustCompile(`^[A-Za-z0-9_=+.-]{1,15}$`)
)

// New locates the server config of dev. host tells whether WireGuard runs
// on this machine itself: only then the system-wide config directory is
// consulted, so that a container is never confused with the host.
func New(dir, dev string, host bool) Store {
	return Store{Dev: dev, Dir: dir, Conf: confPath(dir, dev, host), Kernel: wgctrlKernel{}}
}

func confPath(dir, dev string, host bool) string {
	if !validDev.MatchString(dev) {
		return ""
	}
	var candidates []string
	if dir != "" { // never a relative path into the current directory
		candidates = append(candidates, filepath.Join(dir, "wg_confs", dev+".conf"), filepath.Join(dir, dev+".conf"))
	}
	if host {
		candidates = append(candidates, filepath.Join(hostConfDir, dev+".conf"))
	}
	for _, p := range candidates {
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
			return p
		}
	}
	return ""
}

func (s Store) kernel() Kernel {
	if s.Kernel == nil {
		return wgctrlKernel{}
	}
	return s.Kernel
}

// Load returns every peer of the server config, enabled and disabled.
func (s Store) Load() ([]conf.Peer, error) {
	if s.Conf == "" {
		return nil, nil
	}
	f, err := conf.Load(s.Conf)
	if err != nil {
		return nil, err
	}
	return f.Peers(), nil
}

// List is Load for callers that report the error elsewhere.
func (s Store) List() []conf.Peer {
	peers, _ := s.Load()
	return peers
}

// Toggle disables an enabled peer and the other way round.
func (s Store) Toggle(key string) error { return s.change(key, false) }

// Delete removes a peer together with its client config.
func (s Store) Delete(key string) error { return s.change(key, true) }

// toIPNet converts "10.0.0.2/32" or a bare "10.0.0.2" for the kernel.
func toIPNet(a string) (net.IPNet, error) {
	p, err := conf.ParsePrefix(a)
	if err != nil {
		return net.IPNet{}, err
	}
	_, n, err := net.ParseCIDR(p.String())
	if err != nil {
		return net.IPNet{}, err
	}
	return *n, nil
}

func peerConfig(p conf.Peer) (c wgtypes.PeerConfig, err error) {
	if c.PublicKey, err = wgtypes.ParseKey(p.Key); err != nil {
		return c, fmt.Errorf("public key: %w", err)
	}
	if p.PSK != "" {
		k, err := wgtypes.ParseKey(p.PSK)
		if err != nil {
			return c, fmt.Errorf("preshared key: %w", err)
		}
		c.PresharedKey = &k
	}
	c.ReplaceAllowedIPs = true
	for _, a := range p.AllowedIPs {
		n, err := toIPNet(a)
		if err != nil {
			return c, fmt.Errorf("allowed IP %q: %w", a, err)
		}
		c.AllowedIPs = append(c.AllowedIPs, n)
	}
	return c, nil
}

func (s Store) change(key string, remove bool) error {
	if s.Conf == "" {
		return errNoConf
	}
	release, err := s.guard()
	if err != nil {
		return err
	}
	defer release()
	f, err := conf.Load(s.Conf)
	if err != nil {
		return err
	}
	if err := checkDuplicateKeys(f); err != nil {
		return err
	}
	p, ok := f.Find(key)
	if !ok {
		return errors.New("peer not found in " + s.Conf)
	}
	pc, err := peerConfig(p)
	if err != nil {
		return err
	}

	var clientDir, stagedDir string
	if remove {
		clientDir = s.clientDir(key)
		if clientDir != "" {
			stagedDir = clientDir + ".wgtui-delete-pending"
			if _, err := os.Lstat(stagedDir); err == nil {
				return fmt.Errorf("recovery directory already exists: %s", stagedDir)
			} else if !errors.Is(err, os.ErrNotExist) {
				return err
			}
			if err := os.Rename(clientDir, stagedDir); err != nil {
				return fmt.Errorf("stage peer files for deletion: %w", err)
			}
		}
		f.Remove(p)
		pc.Remove = true
	} else {
		if p.Disabled {
			if err := enableConflict(f, p); err != nil {
				return err
			}
		}
		pc.Remove = !p.Disabled
		f.Toggle(p)
	}

	restoreFiles := func() error {
		if stagedDir == "" {
			return nil
		}
		if err := os.Rename(stagedDir, clientDir); err != nil {
			return fmt.Errorf("could not restore peer files from %s: %w", stagedDir, err)
		}
		return nil
	}
	if err := f.Save(); err != nil {
		if restoreErr := restoreFiles(); restoreErr != nil {
			return fmt.Errorf("%w; recovery required: %v", err, restoreErr)
		}
		return err
	}
	if err := s.kernel().Apply(s.Dev, pc); err != nil {
		rollbackErr := undo(err, f)
		if restoreErr := restoreFiles(); restoreErr != nil {
			return fmt.Errorf("%w; recovery required: %v", rollbackErr, restoreErr)
		}
		return rollbackErr
	}
	if pc.Remove {
		if err := s.dropRoutes(p.AllowedIPs); err != nil {
			if stagedDir != "" {
				return fmt.Errorf("peer removed; route cleanup failed and client files remain staged at %s: %w", stagedDir, err)
			}
			return fmt.Errorf("peer state changed, but route cleanup failed; inspect routes for %s: %w", key, err)
		}
	} else if err := s.addRoutes(p.AllowedIPs); err != nil {
		applyErr := s.kernel().Apply(s.Dev, wgtypes.PeerConfig{PublicKey: pc.PublicKey, Remove: true})
		rollbackErr := undo(err, f)
		if restoreErr := restoreFiles(); restoreErr != nil {
			return fmt.Errorf("%w; recovery required: %v", rollbackErr, restoreErr)
		}
		if applyErr != nil {
			return fmt.Errorf("%w; live peer rollback failed: %v", rollbackErr, applyErr)
		}
		return rollbackErr
	}
	if stagedDir != "" {
		if err := os.RemoveAll(stagedDir); err != nil {
			return fmt.Errorf("peer was removed, but staged client files need manual cleanup: %s: %w", stagedDir, err)
		}
	}
	return nil
}

// undo restores the server config after a failed step.
func undo(cause error, f *conf.File) error {
	if err := f.Rollback(); err != nil {
		return fmt.Errorf("%w (the config could not be restored: %v; the old one is in %s.bak)", cause, err, f.Path)
	}
	return cause
}

// addRoutes creates the routes wg-quick would have made for a peer. A
// default route is skipped: wg-quick handles it with policy routing, and a
// server's peers do not use it. On failure the routes made so far are removed.
func (s Store) addRoutes(ips []string) error {
	var done []netip.Prefix
	for _, a := range ips {
		p, err := conf.ParsePrefix(a)
		if err != nil {
			return err
		}
		if p.Bits() == 0 {
			continue
		}
		p = p.Masked()
		if err := s.kernel().Route(s.Dev, p, true); err != nil {
			var cleanupErr error
			for _, d := range done {
				if e := s.kernel().Route(s.Dev, d, false); e != nil && cleanupErr == nil {
					cleanupErr = e
				}
			}
			if cleanupErr != nil {
				return fmt.Errorf("%w; route rollback failed: %v", err, cleanupErr)
			}
			return err
		}
		done = append(done, p)
	}
	return nil
}

// dropRoutes removes routes no longer referenced by any enabled peer.
func (s Store) dropRoutes(ips []string) error {
	f, err := conf.Load(s.Conf)
	if err != nil {
		return fmt.Errorf("read remaining peers before route cleanup: %w", err)
	}
	peers := f.Peers() // config has already been saved without the removed/disabled peer
	var firstErr error
	for _, a := range ips {
		p, err := conf.ParsePrefix(a)
		if err != nil || p.Bits() == 0 {
			continue
		}
		shared := false
		for _, other := range peers {
			if other.Disabled {
				continue
			}
			for _, raw := range other.AllowedIPs {
				q, e := conf.ParsePrefix(raw)
				if e == nil && q.Masked() == p.Masked() {
					shared = true
					break
				}
			}
			if shared {
				break
			}
		}
		if !shared {
			if err := s.kernel().Route(s.Dev, p.Masked(), false); err != nil && firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}

// clientValue returns a setting of an existing client config, for suggestions.
func clientValue(dir, key string) string {
	files, _ := filepath.Glob(filepath.Join(dir, "peer*", "*.conf"))
	for _, file := range files {
		b, _ := os.ReadFile(file)
		for _, l := range strings.Split(string(b), "\n") {
			if k, v, ok := strings.Cut(l, "="); ok && strings.EqualFold(strings.TrimSpace(k), key) {
				return strings.TrimSpace(v)
			}
		}
	}
	return ""
}

// nextIP returns the lowest free IPv4 host address of the interface's
// subnet. linuxserver writes the server address without a prefix length
// ("Address = 10.13.13.1"); that is read as a /24.
func nextIP(f *conf.File) (netip.Addr, error) {
	var subnet netip.Prefix
	self := map[netip.Addr]bool{}
	for _, p := range f.InterfaceAddrs() {
		if !p.Addr().Is4() {
			continue
		}
		self[p.Addr()] = true
		if !subnet.IsValid() {
			subnet = p
		}
	}
	if !subnet.IsValid() {
		return netip.Addr{}, errors.New("no IPv4 Address in the [Interface] section of the server config")
	}
	if subnet.Bits() == 32 {
		subnet = netip.PrefixFrom(subnet.Addr(), 24)
	}
	if subnet.Bits() > 30 {
		return netip.Addr{}, fmt.Errorf("subnet %s is too small for clients", subnet)
	}
	subnet = subnet.Masked()

	var taken []netip.Prefix
	for _, p := range f.Peers() {
		for _, a := range p.AllowedIPs {
			if x, err := conf.ParsePrefix(a); err == nil && x.Addr().Is4() {
				taken = append(taken, x.Masked())
			}
		}
	}
	// the first and the last address of the subnet are never handed out
	for a := subnet.Addr().Next(); subnet.Contains(a) && subnet.Contains(a.Next()); a = a.Next() {
		if self[a] || covered(taken, a) {
			continue
		}
		return a, nil
	}
	return netip.Addr{}, fmt.Errorf("no free address left in %s", subnet)
}

func covered(prefixes []netip.Prefix, a netip.Addr) bool {
	for _, p := range prefixes {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// own gives path the owner of the config dir, so that the container's user
// can read it. Best effort: it only matters when wgtui runs as another user.
func (s Store) own(path string) {
	st, err := os.Stat(s.Dir)
	if err != nil {
		return
	}
	if sys, ok := st.Sys().(*syscall.Stat_t); ok {
		_ = os.Chown(path, int(sys.Uid), int(sys.Gid))
	}
}

func writeFile(s Store, path string, data string, mode fs.FileMode) error {
	if err := os.WriteFile(path, []byte(data), mode); err != nil {
		return err
	}
	s.own(path)
	return nil
}

// Options are the client-side settings explicitly supplied by the user.
type Options struct {
	Name       string
	Address    netip.Prefix
	Endpoint   string
	DNS        []netip.Addr
	AllowedIPs []netip.Prefix
	Keepalive  *time.Duration
}

// AddWithOptions creates a peer using only explicit client settings.
func (s Store) AddWithOptions(o Options, serverKey string) (string, string, error) {
	if !validName.MatchString(o.Name) {
		return "", "", errors.New("name: letters, digits, - and _ only (up to 32)")
	}
	if s.Dir == "" {
		return "", "", errors.New("adding peers needs the linuxserver config layout (-c dir)")
	}
	if s.Conf == "" {
		return "", "", errNoConf
	}
	if !o.Address.IsValid() || !o.Address.Addr().Is4() || o.Address.Bits() != 32 || !o.Address.Addr().IsGlobalUnicast() {
		return "", "", errors.New("client address must be a usable IPv4 /32 prefix")
	}
	if strings.TrimSpace(o.Endpoint) == "" {
		return "", "", errors.New("endpoint is required")
	}
	if host, port, err := net.SplitHostPort(o.Endpoint); err != nil || host == "" || port == "" {
		return "", "", errors.New("endpoint must be host:port")
	} else if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return "", "", errors.New("endpoint port must be between 1 and 65535")
	}
	if len(o.AllowedIPs) == 0 {
		return "", "", errors.New("at least one AllowedIPs prefix is required")
	}
	for _, p := range o.AllowedIPs {
		if !p.IsValid() {
			return "", "", errors.New("invalid AllowedIPs prefix")
		}
	}
	srvKey, err := wgtypes.ParseKey(serverKey)
	if err != nil {
		return "", "", errors.New("server public key unknown: is the interface up?")
	}
	release, err := s.guard()
	if err != nil {
		return "", "", err
	}
	defer release()
	f, err := conf.Load(s.Conf)
	if err != nil {
		return "", "", err
	}
	if err := checkDuplicateKeys(f); err != nil {
		return "", "", err
	}
	for _, p := range f.Peers() {
		if p.Name == "peer_"+o.Name {
			return "", "", fmt.Errorf("peer %q already exists", o.Name)
		}
		for _, raw := range p.AllowedIPs {
			existing, e := conf.ParsePrefix(raw)
			if e == nil && existing.Contains(o.Address.Addr()) {
				return "", "", fmt.Errorf("client address %s conflicts with existing peer %s", o.Address, p.Name)
			}
		}
	}
	for _, a := range f.InterfaceAddrs() {
		if a.Contains(o.Address.Addr()) && a.Addr() == o.Address.Addr() {
			return "", "", errors.New("client address conflicts with server address")
		}
	}
	priv, err := wgtypes.GeneratePrivateKey()
	if err != nil {
		return "", "", err
	}
	psk, err := wgtypes.GenerateKey()
	if err != nil {
		return "", "", err
	}
	pub := priv.PublicKey()
	dir := filepath.Join(s.Dir, "peer_"+o.Name)
	if err := os.Mkdir(dir, 0o700); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return "", "", fmt.Errorf("peer %q already exists", o.Name)
		}
		return "", "", err
	}
	s.own(dir)
	fail := func(cause error) (string, string, error) { _ = os.RemoveAll(dir); return "", "", cause }
	var cl strings.Builder
	fmt.Fprintf(&cl, "[Interface]\nAddress = %s\nPrivateKey = %s\n", o.Address, priv)
	if len(o.DNS) > 0 {
		vals := make([]string, 0, len(o.DNS))
		for _, a := range o.DNS {
			vals = append(vals, a.String())
		}
		fmt.Fprintf(&cl, "DNS = %s\n", strings.Join(vals, ", "))
	}
	fmt.Fprintf(&cl, "\n[Peer]\nPublicKey = %s\nPresharedKey = %s\nEndpoint = %s\nAllowedIPs = %s\n", srvKey, psk, o.Endpoint, joinPrefixes(o.AllowedIPs))
	if o.Keepalive != nil && *o.Keepalive > 0 {
		fmt.Fprintf(&cl, "PersistentKeepalive = %d\n", int(o.Keepalive.Seconds()))
	}
	path := filepath.Join(dir, "peer_"+o.Name+".conf")
	if err := writeFile(s, path, cl.String(), 0o600); err != nil {
		return fail(err)
	}
	if err := writeFile(s, filepath.Join(dir, "publickey-peer_"+o.Name), pub.String()+"\n", 0o644); err != nil {
		return fail(err)
	}
	// Server-side AllowedIPs must identify this peer, not the client's routes.
	serverPrefix := netip.PrefixFrom(o.Address.Addr(), 32)
	peer := conf.Peer{Key: pub.String(), PSK: psk.String(), AllowedIPs: []string{serverPrefix.String()}}
	pc, err := peerConfig(peer)
	if err != nil {
		return fail(err)
	}
	f.Append("[Peer]", "# peer_"+o.Name, "PublicKey = "+peer.Key, "PresharedKey = "+peer.PSK, "AllowedIPs = "+serverPrefix.String())
	if err := f.Save(); err != nil {
		return fail(err)
	}
	if err := s.kernel().Apply(s.Dev, pc); err != nil {
		return fail(undo(err, f))
	}
	if err := s.addRoutes(peer.AllowedIPs); err != nil {
		removeErr := s.kernel().Apply(s.Dev, wgtypes.PeerConfig{PublicKey: pc.PublicKey, Remove: true})
		rollbackErr := undo(err, f)
		if removeErr != nil {
			rollbackErr = fmt.Errorf("%w; live peer cleanup failed: %v", rollbackErr, removeErr)
		}
		return fail(rollbackErr)
	}
	return peer.Key, path, nil
}

func joinPrefixes(prefixes []netip.Prefix) string {
	parts := make([]string, 0, len(prefixes))
	for _, p := range prefixes {
		parts = append(parts, p.String())
	}
	return strings.Join(parts, ", ")
}

// clientDir returns the folder that belongs to a public key, or "" when
// there is none or it does not look like a client folder of this config.
func (s Store) clientDir(key string) string {
	if s.Dir == "" {
		return ""
	}
	files, _ := filepath.Glob(filepath.Join(s.Dir, "peer*", "publickey-*"))
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil || strings.TrimSpace(string(b)) != key {
			continue
		}
		d := filepath.Dir(f)
		// Delete runs RemoveAll on this: be strict about what it can be.
		st, err := os.Lstat(d)
		if err != nil || !st.IsDir() || filepath.Dir(d) != filepath.Clean(s.Dir) || !strings.HasPrefix(filepath.Base(d), "peer") {
			continue
		}
		return d
	}
	return ""
}

// ClientConf finds the client config that belongs to a public key.
func (s Store) ClientConf(key string) string {
	d := s.clientDir(key)
	if d == "" {
		return ""
	}
	return filepath.Join(d, filepath.Base(d)+".conf")
}
