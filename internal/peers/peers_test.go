package peers

import (
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"

	"github.com/maksim-chmel/wgtui/internal/conf"
)

// ---- fixtures ----------------------------------------------------------

type call struct {
	dev string
	cfg wgtypes.PeerConfig
}

type fakeKernel struct {
	calls      []call
	err        error
	hook       func() // runs inside Apply, before it returns err
	routes     []routeCall
	routeErr   error
	routeState map[string]bool
}

type routeCall struct {
	prefix string
	add    bool
}

func (k *fakeKernel) Route(_ string, p netip.Prefix, add bool) error {
	k.routes = append(k.routes, routeCall{p.String(), add})
	if k.routeState == nil {
		k.routeState = make(map[string]bool)
	}
	if add {
		if k.routeErr != nil {
			return k.routeErr
		}
		k.routeState[p.String()] = true
		return nil
	}
	// Deleting a route that is already absent is idempotent.
	if !k.routeState[p.String()] {
		return nil
	}
	if k.routeErr != nil {
		return k.routeErr
	}
	delete(k.routeState, p.String())
	return nil
}

func (k *fakeKernel) Apply(dev string, p wgtypes.PeerConfig) error {
	k.calls = append(k.calls, call{dev, p})
	if k.hook != nil {
		k.hook()
	}
	return k.err
}

type env struct {
	t      *testing.T
	dir    string // linuxserver /config
	conf   string
	store  Store
	kernel *fakeKernel
	srvPub wgtypes.Key
	phone  wgtypes.Key // public key of the existing peer "phone"
	psk    wgtypes.Key
}

func key(t *testing.T) wgtypes.Key {
	t.Helper()
	k, err := wgtypes.GeneratePrivateKey()
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// newEnv builds a linuxserver-style config dir with one peer, "phone".
func newEnv(t *testing.T) *env {
	t.Helper()
	dir := t.TempDir()
	srv := key(t)
	phone := key(t).PublicKey()
	psk, _ := wgtypes.GenerateKey()
	e := &env{t: t, dir: dir, kernel: &fakeKernel{}, srvPub: srv.PublicKey(), phone: phone, psk: psk}

	if err := os.MkdirAll(filepath.Join(dir, "wg_confs"), 0o755); err != nil {
		t.Fatal(err)
	}
	e.conf = filepath.Join(dir, "wg_confs", "wg0.conf")
	e.writeConf(fmt.Sprintf("[Interface]\nAddress = 10.13.13.1\nListenPort = 51820\nPrivateKey = %s\nPostUp = iptables -A FORWARD -i %%i -j ACCEPT\n\n[Peer]\n# peer_phone\nPublicKey = %s\nPresharedKey = %s\nAllowedIPs = 10.13.13.2/32\n", srv, phone, psk))

	pd := filepath.Join(dir, "peer_phone")
	os.Mkdir(pd, 0o700)
	os.WriteFile(filepath.Join(pd, "publickey-peer_phone"), []byte(phone.String()+"\n"), 0o644)
	os.WriteFile(filepath.Join(pd, "peer_phone.conf"), []byte("[Interface]\nAddress = 10.13.13.2/32\nPrivateKey = x\nDNS = 10.13.13.1\n\n[Peer]\nPublicKey = y\nEndpoint = vpn.example.com:51820\nAllowedIPs = 0.0.0.0/0\n"), 0o600)

	e.store = New(dir, "wg0", false)
	e.store.Kernel = e.kernel
	if e.store.Conf != e.conf {
		t.Fatalf("conf not located: %q", e.store.Conf)
	}
	return e
}

func (e *env) writeConf(s string) {
	e.t.Helper()
	if err := os.WriteFile(e.conf, []byte(s), 0o600); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) readConf() string {
	e.t.Helper()
	b, err := os.ReadFile(e.conf)
	if err != nil {
		e.t.Fatal(err)
	}
	return string(b)
}

func exists(p string) bool { _, err := os.Lstat(p); return err == nil }

func loadConf(t *testing.T, src string) *conf.File {
	t.Helper()
	p := filepath.Join(t.TempDir(), "wg0.conf")
	if err := os.WriteFile(p, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := conf.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// ---- locating the config ----------------------------------------------

func TestConfPath(t *testing.T) {
	root := t.TempDir()
	mk := func(rel string) string {
		p := filepath.Join(root, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("[Interface]\n"), 0o600)
		return p
	}
	cfg := filepath.Join(root, "cfg")
	hostDir := filepath.Join(root, "etc")
	old := hostConfDir
	hostConfDir = hostDir
	defer func() { hostConfDir = old }()

	if got := confPath(cfg, "wg0", true); got != "" {
		t.Fatalf("nothing exists yet, got %q", got)
	}
	hostFile := mk("etc/wg0.conf")
	if got := confPath(cfg, "wg0", true); got != hostFile {
		t.Fatalf("host fallback: %q", got)
	}
	if got := confPath(cfg, "wg0", false); got != "" {
		t.Fatalf("a container must never use the host's config, got %q", got)
	}
	plain := mk("cfg/wg0.conf")
	if got := confPath(cfg, "wg0", true); got != plain {
		t.Fatalf("dir/<dev>.conf: %q", got)
	}
	ls := mk("cfg/wg_confs/wg0.conf")
	if got := confPath(cfg, "wg0", true); got != ls {
		t.Fatalf("wg_confs has priority: %q", got)
	}
}

func TestConfPathNeverLooksInTheCurrentDirectory(t *testing.T) {
	cwd := t.TempDir()
	os.MkdirAll(filepath.Join(cwd, "wg_confs"), 0o755)
	os.WriteFile(filepath.Join(cwd, "wg_confs", "wg0.conf"), []byte("x"), 0o600)
	os.WriteFile(filepath.Join(cwd, "wg0.conf"), []byte("x"), 0o600)
	old, _ := os.Getwd()
	if err := os.Chdir(cwd); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(old)
	oldHost := hostConfDir
	hostConfDir = t.TempDir()
	defer func() { hostConfDir = oldHost }()

	for _, host := range []bool{true, false} {
		if got := confPath("", "wg0", host); got != "" {
			t.Fatalf("host=%v: picked %q from the working directory", host, got)
		}
	}
}

func TestConfPathRejectsOddInterfaceNames(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "x.conf"), []byte("x"), 0o600)
	for _, dev := range []string{"", "../x", "a/b", strings.Repeat("a", 16), "wg 0"} {
		if got := confPath(filepath.Join(dir, "sub"), dev, false); got != "" {
			t.Errorf("dev %q accepted: %q", dev, got)
		}
	}
}

func TestConfPathIgnoresDirectories(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "wg0.conf"), 0o755)
	if got := confPath(dir, "wg0", false); got != "" {
		t.Fatalf("a directory is not a config: %q", got)
	}
}

// ---- address allocation -------------------------------------------------

func TestNextIP(t *testing.T) {
	many := func(from, to int) string {
		var b strings.Builder
		for i := from; i <= to; i++ {
			fmt.Fprintf(&b, "\n[Peer]\nPublicKey = K%d=\nAllowedIPs = 10.13.13.%d/32\n", i, i)
		}
		return b.String()
	}
	cases := []struct {
		name, src, want, err string
	}{
		{"first peer, bare server address", "[Interface]\nAddress = 10.13.13.1\n", "10.13.13.2", ""},
		{"after existing", "[Interface]\nAddress = 10.13.13.1\n" + many(2, 4), "10.13.13.5", ""},
		{"a freed address is reused", "[Interface]\nAddress = 10.13.13.1\n" + many(2, 3) + many(5, 6), "10.13.13.4", ""},
		{"bare AllowedIPs count", "[Interface]\nAddress = 10.0.0.1/24\n[Peer]\nPublicKey = A=\nAllowedIPs = 10.0.0.2\n", "10.0.0.3", ""},
		{"wide route covers addresses", "[Interface]\nAddress = 10.0.0.1/24\n[Peer]\nPublicKey = A=\nAllowedIPs = 10.0.0.0/29\n", "10.0.0.8", ""},
		{"disabled peers keep their address", "[Interface]\nAddress = 10.0.0.1/24\n#off# [Peer]\n#off# PublicKey = A=\n#off# AllowedIPs = 10.0.0.2/32\n", "10.0.0.3", ""},
		{"server address is never handed out", "[Interface]\nAddress = 10.0.0.2/24\n[Peer]\nPublicKey = A=\nAllowedIPs = 10.0.0.1/32\n", "10.0.0.3", ""},
		{"unrelated routes ignored", "[Interface]\nAddress = 10.0.0.1/24\n[Peer]\nPublicKey = A=\nAllowedIPs = 192.168.1.0/24, 10.9.9.9/32\n", "10.0.0.2", ""},
		{"ipv6 entries ignored", "[Interface]\nAddress = fd00::1/64, 10.0.0.1/24\n[Peer]\nPublicKey = A=\nAllowedIPs = fd00::2/128\n", "10.0.0.2", ""},
		{"small subnet", "[Interface]\nAddress = 10.0.0.1/30\n", "10.0.0.2", ""},
		{"small subnet full", "[Interface]\nAddress = 10.0.0.1/30\n[Peer]\nPublicKey = A=\nAllowedIPs = 10.0.0.2/32\n", "", "no free address"},
		{"/31 too small", "[Interface]\nAddress = 10.0.0.1/31\n", "", "too small"},
		{"subnet exhausted, broadcast not used", "[Interface]\nAddress = 10.13.13.1\n" + many(2, 254), "", "no free address"},
		{"last usable address", "[Interface]\nAddress = 10.13.13.1\n" + many(2, 253), "10.13.13.254", ""},
		{"no address", "[Interface]\nListenPort = 1\n", "", "no IPv4 Address"},
		{"ipv6 only", "[Interface]\nAddress = fd00::1/64\n", "", "no IPv4 Address"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := nextIP(loadConf(t, c.src))
			if c.err != "" {
				if err == nil || !strings.Contains(err.Error(), c.err) {
					t.Fatalf("want error %q, got %v (%v)", c.err, err, got)
				}
				return
			}
			if err != nil || got.String() != c.want {
				t.Fatalf("got %v %v, want %s", got, err, c.want)
			}
		})
	}
}

// add creates a peer the way the wizard does when every suggestion is accepted.
func (e *env) add(name, serverKey string) (string, string, error) {
	return e.addTo(e.store, name, serverKey)
}

func (e *env) addTo(s Store, name, serverKey string) (string, string, error) {
	sg := s.Suggest()
	o := validOptions(name)
	o.Address, _ = netip.ParsePrefix(sg.Address) // invalid when nothing is free
	o.Endpoint = sg.Endpoint
	o.DNS = nil
	if a, err := netip.ParseAddr(sg.DNS); err == nil {
		o.DNS = []netip.Addr{a}
	}
	keepalive := 25 * time.Second
	o.AllowedIPs, o.Keepalive = []netip.Prefix{netip.MustParsePrefix("0.0.0.0/0")}, &keepalive
	return s.AddWithOptions(o, serverKey)
}

// ---- Add ---------------------------------------------------------------

func TestAddCreatesEverything(t *testing.T) {
	e := newEnv(t)
	pub, path, err := e.add("tablet", e.srvPub.String())
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(e.dir, "peer_tablet", "peer_tablet.conf"); path != want {
		t.Fatalf("path %q, want %q", path, want)
	}

	// client config: address, copied endpoint and DNS, server key, own PSK
	b, _ := os.ReadFile(path)
	cl := string(b)
	for _, want := range []string{
		"Address = 10.13.13.3/32", "DNS = 10.13.13.1", "Endpoint = vpn.example.com:51820",
		"PublicKey = " + e.srvPub.String(), "AllowedIPs = 0.0.0.0/0", "PersistentKeepalive = 25",
	} {
		if !strings.Contains(cl, want) {
			t.Errorf("client config lacks %q:\n%s", want, cl)
		}
	}
	priv, err := wgtypes.ParseKey(lineValue(cl, "PrivateKey"))
	if err != nil || priv.PublicKey().String() != pub {
		t.Fatalf("returned key does not belong to the client's private key: %v", err)
	}

	// files and modes
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o600 {
		t.Errorf("client config mode %v", st.Mode().Perm())
	}
	if st, _ := os.Stat(filepath.Dir(path)); st.Mode().Perm() != 0o700 {
		t.Errorf("client dir mode %v", st.Mode().Perm())
	}
	pk, _ := os.ReadFile(filepath.Join(filepath.Dir(path), "publickey-peer_tablet"))
	if strings.TrimSpace(string(pk)) != pub {
		t.Errorf("publickey file: %q", pk)
	}

	// server config
	f, _ := conf.Load(e.conf)
	p, ok := f.Find(pub)
	if !ok || p.Name != "peer_tablet" || p.AllowedIPs[0] != "10.13.13.3/32" || p.PSK != lineValue(cl, "PresharedKey") {
		t.Fatalf("server block: %+v %v", p, ok)
	}
	if _, ok := f.Find(e.phone.String()); !ok {
		t.Fatal("existing peer lost")
	}
	if b, _ := os.ReadFile(e.conf + ".bak"); !strings.Contains(string(b), "peer_phone") || strings.Contains(string(b), "peer_tablet") {
		t.Fatal("backup is not the previous config")
	}

	// live interface
	if len(e.kernel.calls) != 1 {
		t.Fatalf("kernel calls: %d", len(e.kernel.calls))
	}
	c := e.kernel.calls[0]
	if c.dev != "wg0" || c.cfg.Remove || c.cfg.PublicKey.String() != pub || len(c.cfg.AllowedIPs) != 1 || c.cfg.AllowedIPs[0].String() != "10.13.13.3/32" || c.cfg.PresharedKey == nil {
		t.Fatalf("kernel got %+v", c)
	}

	// it is found afterwards
	if e.store.ClientConf(pub) != path {
		t.Fatal("ClientConf does not find the new peer")
	}
}

func lineValue(conf, key string) string {
	for _, l := range strings.Split(conf, "\n") {
		if k, v, ok := strings.Cut(l, "="); ok && strings.TrimSpace(k) == key {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func TestAddWithoutDNSOmitsTheLine(t *testing.T) {
	e := newEnv(t)
	os.WriteFile(filepath.Join(e.dir, "peer_phone", "peer_phone.conf"), []byte("[Peer]\nEndpoint = h:1\n"), 0o600)
	_, path, err := e.add("a", e.srvPub.String())
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); strings.Contains(string(b), "DNS") {
		t.Fatalf("DNS line without a value:\n%s", b)
	}
}

func TestAddFirstPeerOfAnEmptyServer(t *testing.T) {
	e := newEnv(t)
	e.writeConf("[Interface]\nAddress = 10.13.13.1\nPrivateKey = x\n")
	_, path, err := e.add("first", e.srvPub.String())
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), "Address = 10.13.13.2/32") {
		t.Fatalf("\n%s", b)
	}
}

func TestAddSuccessiveAddressesAreUnique(t *testing.T) {
	e := newEnv(t)
	seen := map[string]bool{"10.13.13.2": true}
	for i := 0; i < 5; i++ {
		_, path, err := e.add(fmt.Sprintf("n%d", i), e.srvPub.String())
		if err != nil {
			t.Fatal(err)
		}
		b, _ := os.ReadFile(path)
		ip := strings.TrimSuffix(lineValue(string(b), "Address"), "/32")
		if seen[ip] {
			t.Fatalf("address %s handed out twice", ip)
		}
		seen[ip] = true
	}
}

func TestAddRejects(t *testing.T) {
	e := newEnv(t)
	good := e.srvPub.String()
	cases := []struct {
		name, peer, key, want string
		prep                  func()
	}{
		{"empty name", "", good, "name:", nil},
		{"slash", "a/b", good, "name:", nil},
		{"dots", "..", good, "name:", nil},
		{"space", "a b", good, "name:", nil},
		{"too long", strings.Repeat("a", 33), good, "name:", nil},
		{"no server key", "ok", "", "server public key", nil},
		{"garbage server key", "ok", "not-a-key", "server public key", nil},
		{"duplicate folder", "phone", good, "already exists", func() {
			// not in the conf comments, only a folder
			e.writeConf(strings.ReplaceAll(e.readConf(), "# peer_phone\n", ""))
		}},
		{"no endpoint known", "ok", good, "endpoint is required", func() {
			os.WriteFile(filepath.Join(e.dir, "peer_phone", "peer_phone.conf"), []byte("[Interface]\n"), 0o600)
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.prep != nil {
				c.prep()
			}
			before := e.readConf()
			_, _, err := e.add(c.peer, c.key)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("want error containing %q, got %v", c.want, err)
			}
			if e.readConf() != before || len(e.kernel.calls) != 0 {
				t.Fatal("a rejected Add changed something")
			}
		})
	}
}

func TestAddDuplicateByConfCommentLeavesExistingFilesAlone(t *testing.T) {
	e := newEnv(t)
	before, _ := os.ReadFile(filepath.Join(e.dir, "peer_phone", "peer_phone.conf"))
	_, _, err := e.add("phone", e.srvPub.String())
	if err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("got %v", err)
	}
	after, _ := os.ReadFile(filepath.Join(e.dir, "peer_phone", "peer_phone.conf"))
	if string(before) != string(after) {
		t.Fatal("the existing peer's files were touched")
	}
}

func TestAddRequiresDirAndConf(t *testing.T) {
	e := newEnv(t)
	s := e.store
	s.Dir = ""
	if _, _, err := e.addTo(s, "x", e.srvPub.String()); err == nil || !strings.Contains(err.Error(), "-c dir") {
		t.Fatalf("no dir: %v", err)
	}
	s = e.store
	s.Conf = ""
	if _, _, err := e.addTo(s, "x", e.srvPub.String()); err == nil || !strings.Contains(err.Error(), "read-only") {
		t.Fatalf("no conf: %v", err)
	}
}

func TestAddKernelFailureUndoesEverything(t *testing.T) {
	e := newEnv(t)
	before := e.readConf()
	e.kernel.err = errors.New("netlink: operation not permitted")

	_, _, err := e.add("tablet", e.srvPub.String())
	if err == nil || !strings.Contains(err.Error(), "operation not permitted") {
		t.Fatalf("got %v", err)
	}
	if got := e.readConf(); got != before {
		t.Fatalf("server config not restored:\n%s", got)
	}
	if exists(filepath.Join(e.dir, "peer_tablet")) {
		t.Fatal("client files left behind")
	}
	// and the name can be used again
	e.kernel.err = nil
	if _, _, err := e.add("tablet", e.srvPub.String()); err != nil {
		t.Fatalf("retry after a failure: %v", err)
	}
}

func TestAddReportsWhenTheConfigCannotBeRestored(t *testing.T) {
	e := newEnv(t)
	e.kernel.err = errors.New("boom")
	e.kernel.hook = func() { os.Remove(e.conf) } // the config vanishes mid-way
	_, _, err := e.add("tablet", e.srvPub.String())
	if err == nil || !strings.Contains(err.Error(), "boom") || !strings.Contains(err.Error(), "could not be restored") || !strings.Contains(err.Error(), ".bak") {
		t.Fatalf("got %v", err)
	}
	if exists(filepath.Join(e.dir, "peer_tablet")) {
		t.Fatal("client files left behind")
	}
}

// ---- Toggle -------------------------------------------------------------

func TestToggleDisableAndEnable(t *testing.T) {
	e := newEnv(t)
	key := e.phone.String()

	if err := e.store.Toggle(key); err != nil {
		t.Fatal(err)
	}
	f, _ := conf.Load(e.conf)
	if p, _ := f.Find(key); !p.Disabled {
		t.Fatal("not disabled in the config")
	}
	if c := e.kernel.calls[0]; !c.cfg.Remove || c.cfg.PublicKey != e.phone {
		t.Fatalf("disable: kernel got %+v", c)
	}
	if got := e.store.List(); len(got) != 1 || !got[0].Disabled {
		t.Fatalf("List: %+v", got)
	}

	if err := e.store.Toggle(key); err != nil {
		t.Fatal(err)
	}
	f, _ = conf.Load(e.conf)
	if p, _ := f.Find(key); p.Disabled {
		t.Fatal("not enabled again")
	}
	c := e.kernel.calls[1]
	if c.cfg.Remove || c.cfg.PresharedKey == nil || *c.cfg.PresharedKey != e.psk || len(c.cfg.AllowedIPs) != 1 || c.cfg.AllowedIPs[0].String() != "10.13.13.2/32" || !c.cfg.ReplaceAllowedIPs {
		t.Fatalf("enable: kernel got %+v", c)
	}
}

func TestToggleAcceptsBareAllowedIPs(t *testing.T) {
	e := newEnv(t)
	e.writeConf(strings.Replace(e.readConf(), "10.13.13.2/32", "10.13.13.2", 1))
	if err := e.store.Toggle(e.phone.String()); err != nil {
		t.Fatal(err)
	}
	if got := e.kernel.calls[0].cfg.AllowedIPs[0].String(); got != "10.13.13.2/32" {
		t.Fatalf("got %s", got)
	}
}

func TestToggleKernelFailureRestoresTheFile(t *testing.T) {
	e := newEnv(t)
	before := e.readConf()
	e.kernel.err = errors.New("no such device")
	err := e.store.Toggle(e.phone.String())
	if err == nil || !strings.Contains(err.Error(), "no such device") {
		t.Fatalf("got %v", err)
	}
	if e.readConf() != before {
		t.Fatal("config differs from the one before the failed toggle")
	}
}

func TestToggleErrors(t *testing.T) {
	e := newEnv(t)
	if err := e.store.Toggle(key(t).PublicKey().String()); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("unknown key: %v", err)
	}
	s := e.store
	s.Conf = ""
	if err := s.Toggle(e.phone.String()); err == nil || !strings.Contains(err.Error(), "read-only") {
		t.Fatalf("no conf: %v", err)
	}
	// a peer with a broken key in the file must not be half-changed
	e.writeConf("[Interface]\nAddress = 10.0.0.1\n\n[Peer]\nPublicKey = broken\nAllowedIPs = 10.0.0.2/32\n")
	before := e.readConf()
	if err := e.store.Toggle("broken"); err == nil || !strings.Contains(err.Error(), "public key") {
		t.Fatalf("broken key: %v", err)
	}
	e.writeConf("[Interface]\nAddress = 10.0.0.1\n\n[Peer]\nPublicKey = " + e.phone.String() + "\nAllowedIPs = nonsense\n")
	before = e.readConf()
	if err := e.store.Toggle(e.phone.String()); err == nil || !strings.Contains(err.Error(), "allowed IP") {
		t.Fatalf("broken ip: %v", err)
	}
	if e.readConf() != before || len(e.kernel.calls) != 0 {
		t.Fatal("invalid peer was modified")
	}
}

// ---- Delete -------------------------------------------------------------

func TestDeleteRemovesPeerAndFiles(t *testing.T) {
	e := newEnv(t)
	if err := e.store.Delete(e.phone.String()); err != nil {
		t.Fatal(err)
	}
	if got := e.store.List(); len(got) != 0 {
		t.Fatalf("peer still in the config: %+v", got)
	}
	if exists(filepath.Join(e.dir, "peer_phone")) {
		t.Fatal("client folder not deleted")
	}
	if c := e.kernel.calls[0]; !c.cfg.Remove || c.cfg.PublicKey != e.phone {
		t.Fatalf("kernel got %+v", c)
	}
	if !strings.Contains(e.readConf(), "[Interface]") {
		t.Fatal("[Interface] lost")
	}
}

func TestDeleteKernelFailureKeepsEverything(t *testing.T) {
	e := newEnv(t)
	before := e.readConf()
	e.kernel.err = errors.New("busy")
	if err := e.store.Delete(e.phone.String()); err == nil {
		t.Fatal("no error")
	}
	if e.readConf() != before {
		t.Fatal("config not restored")
	}
	if !exists(filepath.Join(e.dir, "peer_phone", "peer_phone.conf")) {
		t.Fatal("client files deleted although the peer is still configured")
	}
}

func TestDeleteDisabledPeer(t *testing.T) {
	e := newEnv(t)
	if err := e.store.Toggle(e.phone.String()); err != nil {
		t.Fatal(err)
	}
	if err := e.store.Delete(e.phone.String()); err != nil {
		t.Fatal(err)
	}
	if len(e.store.List()) != 0 || exists(filepath.Join(e.dir, "peer_phone")) {
		t.Fatal("disabled peer not fully removed")
	}
}

func TestDeleteWithoutClientFolder(t *testing.T) {
	e := newEnv(t)
	os.RemoveAll(filepath.Join(e.dir, "peer_phone"))
	if err := e.store.Delete(e.phone.String()); err != nil {
		t.Fatal(err)
	}
	if len(e.store.List()) != 0 {
		t.Fatal("peer not removed")
	}
}

func TestDeleteNeverFollowsASymlinkedFolder(t *testing.T) {
	e := newEnv(t)
	victim := t.TempDir()
	os.WriteFile(filepath.Join(victim, "precious.txt"), []byte("keep me"), 0o600)
	os.WriteFile(filepath.Join(victim, "publickey-x"), []byte(e.phone.String()+"\n"), 0o600)
	os.RemoveAll(filepath.Join(e.dir, "peer_phone"))
	if err := os.Symlink(victim, filepath.Join(e.dir, "peer_phone")); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	if got := e.store.ClientConf(e.phone.String()); got != "" {
		t.Fatalf("a symlinked folder was accepted as a client folder: %q", got)
	}
	if err := e.store.Delete(e.phone.String()); err != nil {
		t.Fatal(err)
	}
	if !exists(filepath.Join(victim, "precious.txt")) {
		t.Fatal("Delete removed files outside the config dir through a symlink")
	}
}

func TestDeleteLeavesOtherPeersFolders(t *testing.T) {
	e := newEnv(t)
	other, _, err := e.add("other", e.srvPub.String())
	if err != nil {
		t.Fatal(err)
	}
	if err := e.store.Delete(other); err != nil {
		t.Fatal(err)
	}
	if !exists(filepath.Join(e.dir, "peer_phone", "peer_phone.conf")) || exists(filepath.Join(e.dir, "peer_other")) {
		t.Fatal("wrong folder removed")
	}
}

func TestAddThenDeleteRestoresTheConfig(t *testing.T) {
	e := newEnv(t)
	before := e.readConf()
	pub, _, err := e.add("tmp", e.srvPub.String())
	if err != nil {
		t.Fatal(err)
	}
	if err := e.store.Delete(pub); err != nil {
		t.Fatal(err)
	}
	if got := e.readConf(); got != before {
		t.Fatalf("config differs:\n%s", got)
	}
}

// ---- lookups --------------------------------------------------------------

func TestClientConf(t *testing.T) {
	e := newEnv(t)
	want := filepath.Join(e.dir, "peer_phone", "peer_phone.conf")
	if got := e.store.ClientConf(e.phone.String()); got != want {
		t.Fatalf("got %q", got)
	}
	if got := e.store.ClientConf("OTHER="); got != "" {
		t.Fatalf("got %q", got)
	}
	if got := (Store{}).ClientConf(e.phone.String()); got != "" {
		t.Fatalf("no dir: %q", got)
	}
}

func TestList(t *testing.T) {
	e := newEnv(t)
	got := e.store.List()
	if len(got) != 1 || got[0].Key != e.phone.String() || got[0].Name != "peer_phone" {
		t.Fatalf("%+v", got)
	}
	if (Store{}).List() != nil {
		t.Fatal("no conf must give nil")
	}
	s := e.store
	s.Conf = filepath.Join(e.dir, "missing.conf")
	if s.List() != nil {
		t.Fatal("unreadable conf must give nil")
	}
}

func TestToIPNet(t *testing.T) {
	for in, want := range map[string]string{
		"10.0.0.2/32": "10.0.0.2/32", "10.0.0.2": "10.0.0.2/32", "0.0.0.0/0": "0.0.0.0/0", "fd00::2": "fd00::2/128", "192.168.1.0/24": "192.168.1.0/24",
	} {
		n, err := toIPNet(in)
		if err != nil || n.String() != want {
			t.Errorf("%q: %v %v", in, n, err)
		}
	}
	if _, err := toIPNet("junk"); err == nil {
		t.Error("junk accepted")
	}
}

func TestStoreWithoutKernelFallsBackToWgctrl(t *testing.T) {
	if _, ok := (Store{}).kernel().(wgctrlKernel); !ok {
		t.Fatal("default kernel must be wgctrl")
	}
}

// ---- routes ---------------------------------------------------------------
//
// A peer added to a running interface has no route: replies to it leave
// through the default route and the client gets a handshake but no data.

func (k *fakeKernel) routeList() []string {
	var out []string
	for _, r := range k.routes {
		op := "del"
		if r.add {
			op = "add"
		}
		out = append(out, op+" "+r.prefix)
	}
	return out
}

func TestAddCreatesTheRouteOfTheNewPeer(t *testing.T) {
	e := newEnv(t)
	if _, _, err := e.add("tablet", e.srvPub.String()); err != nil {
		t.Fatal(err)
	}
	if got := e.kernel.routeList(); len(got) != 1 || got[0] != "add 10.13.13.3/32" {
		t.Fatalf("routes: %v", got)
	}
	// the route is made after the peer, never before
	if len(e.kernel.calls) != 1 {
		t.Fatal("peer not applied")
	}
}

func TestAddRouteFailureUndoesEverythingAndRemovesThePeerAgain(t *testing.T) {
	e := newEnv(t)
	before := e.readConf()
	e.kernel.routeErr = errors.New("RTNETLINK: operation not permitted")
	_, _, err := e.add("tablet", e.srvPub.String())
	if err == nil || !strings.Contains(err.Error(), "operation not permitted") {
		t.Fatalf("got %v", err)
	}
	if e.readConf() != before {
		t.Fatal("config not restored")
	}
	if exists(filepath.Join(e.dir, "peer_tablet")) {
		t.Fatal("client files left behind")
	}
	if n := len(e.kernel.calls); n != 2 || !e.kernel.calls[1].cfg.Remove || e.kernel.calls[1].cfg.PublicKey != e.kernel.calls[0].cfg.PublicKey {
		t.Fatalf("the unreachable peer must be taken out of the interface again: %d calls", len(e.kernel.calls))
	}
}

func TestToggleDisableDropsAndEnableRestoresTheRoute(t *testing.T) {
	e := newEnv(t)
	if err := e.store.Toggle(e.phone.String()); err != nil {
		t.Fatal(err)
	}
	if got := e.kernel.routeList(); len(got) != 1 || got[0] != "del 10.13.13.2/32" {
		t.Fatalf("after disable: %v", got)
	}
	e.kernel.routes = nil
	if err := e.store.Toggle(e.phone.String()); err != nil {
		t.Fatal(err)
	}
	if got := e.kernel.routeList(); len(got) != 1 || got[0] != "add 10.13.13.2/32" {
		t.Fatalf("after enable: %v", got)
	}
}

func TestEnableRouteFailureLeavesThePeerDisabled(t *testing.T) {
	e := newEnv(t)
	if err := e.store.Toggle(e.phone.String()); err != nil { // disable
		t.Fatal(err)
	}
	before := e.readConf()
	e.kernel.calls, e.kernel.routeErr = nil, errors.New("no route")
	if err := e.store.Toggle(e.phone.String()); err == nil || !strings.Contains(err.Error(), "no route") {
		t.Fatalf("got %v", err)
	}
	if e.readConf() != before {
		t.Fatal("config must stay as it was: peer disabled")
	}
	if n := len(e.kernel.calls); n != 2 || !e.kernel.calls[1].cfg.Remove {
		t.Fatalf("peer must be removed from the interface again, calls: %d", n)
	}
}

func TestDeleteDropsTheRoute(t *testing.T) {
	e := newEnv(t)
	if err := e.store.Delete(e.phone.String()); err != nil {
		t.Fatal(err)
	}
	if got := e.kernel.routeList(); len(got) != 1 || got[0] != "del 10.13.13.2/32" {
		t.Fatalf("routes: %v", got)
	}
}

func TestDropMissingRouteIsNoop(t *testing.T) {
	e := newEnv(t)
	if err := e.store.Toggle(e.phone.String()); err != nil {
		t.Fatalf("disabling a peer with no installed route should succeed: %v", err)
	}
}

func TestDropRouteFailureIsReportedAfterPeerStateChanges(t *testing.T) {
	e := newEnv(t)
	e.kernel.routeState = map[string]bool{"10.13.13.2/32": true}
	e.kernel.routeErr = errors.New("operation not permitted")
	err := e.store.Toggle(e.phone.String())
	if err == nil || !strings.Contains(err.Error(), "route cleanup failed") {
		t.Fatalf("expected a route cleanup error, got %v", err)
	}
	if !strings.Contains(e.readConf(), "#off# PublicKey") {
		t.Fatal("peer config should remain disabled after the live peer was removed")
	}
	if len(e.kernel.calls) != 1 || !e.kernel.calls[0].cfg.Remove {
		t.Fatalf("live peer was not removed: %+v", e.kernel.calls)
	}
}

func TestRoutesFollowEveryAllowedIPButNotTheDefaultRoute(t *testing.T) {
	e := newEnv(t)
	e.writeConf(strings.Replace(e.readConf(), "AllowedIPs = 10.13.13.2/32", "AllowedIPs = 10.13.13.2, 192.168.1.5/24, 0.0.0.0/0, ::/0", 1))
	if err := e.store.Toggle(e.phone.String()); err != nil { // disable
		t.Fatal(err)
	}
	e.kernel.routes = nil
	if err := e.store.Toggle(e.phone.String()); err != nil { // enable
		t.Fatal(err)
	}
	got := strings.Join(e.kernel.routeList(), ",")
	if got != "add 10.13.13.2/32,add 192.168.1.0/24" {
		t.Fatalf("got %s", got)
	}
}

func TestPartialRouteFailureRemovesTheRoutesAlreadyMade(t *testing.T) {
	e := newEnv(t)
	e.writeConf(strings.Replace(e.readConf(), "AllowedIPs = 10.13.13.2/32", "AllowedIPs = 10.13.13.2/32, 192.168.1.0/24", 1))
	if err := e.store.Toggle(e.phone.String()); err != nil {
		t.Fatal(err)
	}
	e.kernel.routes = nil
	n := 0
	e.store.Kernel = routeFailsOnSecond{e.kernel, &n}
	if err := e.store.Toggle(e.phone.String()); err == nil {
		t.Fatal("no error")
	}
	got := strings.Join(e.kernel.routeList(), ",")
	if got != "add 10.13.13.2/32,add 192.168.1.0/24,del 10.13.13.2/32" {
		t.Fatalf("got %s", got)
	}
}

type routeFailsOnSecond struct {
	*fakeKernel
	n *int
}

func (r routeFailsOnSecond) Route(dev string, p netip.Prefix, add bool) error {
	if add {
		*r.n++
	}
	r.fakeKernel.Route(dev, p, add)
	if add && *r.n == 2 {
		return errors.New("second route failed")
	}
	return nil
}

func TestWgctrlKernelRouteRunsIp(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "args")
	state := filepath.Join(dir, "route-present")
	script := "#!/bin/sh\n" +
		"if [ \"$1 $2\" = 'route show' ]; then [ -f " + state + " ] && echo '10.13.13.3 dev wg0'; exit 0; fi\n" +
		"echo \"$@\" >> " + log + "\n" +
		"if [ \"$FAIL\" = 1 ] && [ \"$2\" = add ]; then echo 'RTNETLINK answers: File exists' >&2; exit 2; fi\n" +
		"if [ \"$2\" = add ]; then touch " + state + "; fi\n" +
		"if [ \"$2\" = del ]; then rm -f " + state + "; fi\nexit 0\n"
	if err := os.WriteFile(filepath.Join(dir, "ip"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))

	k := wgctrlKernel{}
	prefix := netip.MustParsePrefix("10.13.13.3/32")
	if err := k.Route("wg0", prefix, true); err != nil {
		t.Fatal(err)
	}
	if err := k.Route("wg0", prefix, false); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(log)
	if want := "route add 10.13.13.3/32 dev wg0\nroute del 10.13.13.3/32 dev wg0\n"; string(b) != want {
		t.Fatalf("ran:\n%s", b)
	}
	t.Setenv("FAIL", "1")
	err := k.Route("wg0", netip.MustParsePrefix("10.13.13.9/32"), true)
	if err == nil || !strings.Contains(err.Error(), "File exists") || !strings.Contains(err.Error(), "10.13.13.9/32") {
		t.Fatalf("the output of ip must be in the error: %v", err)
	}
}

// ---- explicit peer wizard API ---------------------------------------------

func validOptions(name string) Options {
	return Options{
		Name:       name,
		Address:    netip.MustParsePrefix("10.13.13.3/32"),
		Endpoint:   "vpn.example.com:51820",
		DNS:        []netip.Addr{netip.MustParseAddr("10.13.13.1"), netip.MustParseAddr("1.1.1.1")},
		AllowedIPs: []netip.Prefix{netip.MustParsePrefix("0.0.0.0/0"), netip.MustParsePrefix("::/0")},
	}
}

func TestAddWithOptionsWritesExplicitClientSettings(t *testing.T) {
	e := newEnv(t)
	o := validOptions("tablet")
	keepalive := 25 * time.Second
	o.Keepalive = &keepalive

	pub, path, err := e.store.AddWithOptions(o, e.srvPub.String())
	if err != nil {
		t.Fatal(err)
	}
	if pub == "" || path != filepath.Join(e.dir, "peer_tablet", "peer_tablet.conf") {
		t.Fatalf("unexpected result: public key %q, path %q", pub, path)
	}
	client, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Address = 10.13.13.3/32",
		"DNS = 10.13.13.1, 1.1.1.1",
		"Endpoint = vpn.example.com:51820",
		"AllowedIPs = 0.0.0.0/0, ::/0",
		"PersistentKeepalive = 25",
	} {
		if !strings.Contains(string(client), want) {
			t.Errorf("client config missing %q:\n%s", want, client)
		}
	}
	if !strings.Contains(e.readConf(), "# peer_tablet") || !strings.Contains(e.readConf(), "AllowedIPs = 10.13.13.3/32") {
		t.Fatalf("server config does not contain the new peer:\n%s", e.readConf())
	}
	if len(e.kernel.calls) != 1 || e.kernel.calls[0].cfg.Remove {
		t.Fatalf("expected one live peer add, got %+v", e.kernel.calls)
	}
	if got := e.kernel.routeList(); len(got) != 1 || got[0] != "add 10.13.13.3/32" {
		t.Fatalf("route calls: %v", got)
	}
}

func TestAddWithOptionsOmitsOptionalFields(t *testing.T) {
	e := newEnv(t)
	o := validOptions("tablet")
	o.DNS = nil
	o.Keepalive = nil
	_, path, err := e.store.AddWithOptions(o, e.srvPub.String())
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "DNS =") || strings.Contains(string(b), "PersistentKeepalive =") {
		t.Fatalf("optional values should be omitted:\n%s", b)
	}
}

func TestAddWithOptionsRejectsInvalidInputBeforeWriting(t *testing.T) {
	cases := []struct {
		name string
		edit func(*Options)
	}{
		{"invalid name", func(o *Options) { o.Name = "bad name" }},
		{"IPv6 address", func(o *Options) { o.Address = netip.MustParsePrefix("2001:db8::2/128") }},
		{"non-host prefix", func(o *Options) { o.Address = netip.MustParsePrefix("10.13.13.0/24") }},
		{"missing endpoint", func(o *Options) { o.Endpoint = "" }},
		{"endpoint without port", func(o *Options) { o.Endpoint = "vpn.example.com" }},
		{"invalid port", func(o *Options) { o.Endpoint = "vpn.example.com:70000" }},
		{"missing AllowedIPs", func(o *Options) { o.AllowedIPs = nil }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			before := e.readConf()
			o := validOptions("tablet")
			tc.edit(&o)
			if _, _, err := e.store.AddWithOptions(o, e.srvPub.String()); err == nil {
				t.Fatal("invalid options were accepted")
			}
			if e.readConf() != before || exists(filepath.Join(e.dir, "peer_tablet")) || len(e.kernel.calls) != 0 {
				t.Fatal("invalid input changed config, files, or live interface")
			}
		})
	}
}

func TestAddWithOptionsRejectsAddressConflicts(t *testing.T) {
	e := newEnv(t)
	for _, address := range []string{"10.13.13.1/32", "10.13.13.2/32"} {
		o := validOptions("tablet")
		o.Address = netip.MustParsePrefix(address)
		if _, _, err := e.store.AddWithOptions(o, e.srvPub.String()); err == nil {
			t.Errorf("address conflict %s was accepted", address)
		}
	}
	if len(e.kernel.calls) != 0 || exists(filepath.Join(e.dir, "peer_tablet")) {
		t.Fatal("address conflict caused side effects")
	}
}

func TestAddWithOptionsRollsBackWhenRouteCreationFails(t *testing.T) {
	e := newEnv(t)
	before := e.readConf()
	e.kernel.routeErr = errors.New("route permission denied")
	if _, _, err := e.store.AddWithOptions(validOptions("tablet"), e.srvPub.String()); err == nil || !strings.Contains(err.Error(), "route permission denied") {
		t.Fatalf("expected route error, got %v", err)
	}
	if e.readConf() != before {
		t.Fatal("server config was not rolled back")
	}
	if exists(filepath.Join(e.dir, "peer_tablet")) {
		t.Fatal("client files were not cleaned up")
	}
	if len(e.kernel.calls) != 2 || e.kernel.calls[0].cfg.Remove || !e.kernel.calls[1].cfg.Remove {
		t.Fatalf("live peer was not removed after route failure: %+v", e.kernel.calls)
	}
}

func TestDisablingPeerKeepsRouteSharedByAnotherEnabledPeer(t *testing.T) {
	e := newEnv(t)
	other := key(t).PublicKey()
	e.writeConf(e.readConf() + fmt.Sprintf("\n[Peer]\n# peer_laptop\nPublicKey = %s\nAllowedIPs = 10.13.13.2/32\n", other))
	e.kernel.routeState = map[string]bool{"10.13.13.2/32": true}
	if err := e.store.Toggle(e.phone.String()); err != nil {
		t.Fatal(err)
	}
	if len(e.kernel.routes) != 0 {
		t.Fatalf("shared route should not be removed: %+v", e.kernel.routes)
	}
}

func TestPool(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "wg0.conf")
	write := func(src string) Store {
		if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
		return Store{Conf: path}
	}
	s := write("[Interface]\nAddress = 10.13.13.1\n\n[Peer]\nPublicKey = A=\nAllowedIPs = 10.13.13.2/32\n\n#off# [Peer]\n#off# PublicKey = B=\n#off# AllowedIPs = 10.13.13.3/32\n")
	p, ok := s.Pool()
	if !ok || p.Subnet.String() != "10.13.13.0/24" || p.Size != 254 || p.Used != 3 || p.Next.String() != "10.13.13.4" {
		t.Fatalf("%+v %v", p, ok)
	}
	if _, ok := write("[Interface]\nListenPort = 1\n").Pool(); ok {
		t.Error("a config without an address has no pool")
	}
	if _, ok := write("[Interface]\nAddress = 10.0.0.1/31\n").Pool(); ok {
		t.Error("a /31 has no room for clients")
	}
	if p, ok := write("[Interface]\nAddress = 10.0.0.1/30\n[Peer]\nPublicKey = A=\nAllowedIPs = 10.0.0.2/32\n").Pool(); !ok || p.Next.IsValid() || p.Used != 2 || p.Size != 2 {
		t.Errorf("full pool: %+v", p)
	}
	if _, ok := (Store{Conf: filepath.Join(dir, "none.conf")}).Pool(); ok {
		t.Error("a missing config has no pool")
	}
}
