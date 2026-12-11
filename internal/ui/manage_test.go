package ui

import (
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"

	"github.com/maksim-chmel/wgsee/internal/conf"
	"github.com/maksim-chmel/wgsee/internal/wg"
)

type fakeKernel struct {
	calls    []wgtypes.PeerConfig
	err      error
	routes   []routeCall
	routeErr error
}

type routeCall struct {
	prefix string
	add    bool
}

func (k *fakeKernel) Route(_ string, p netip.Prefix, add bool) error {
	k.routes = append(k.routes, routeCall{p.String(), add})
	return k.routeErr
}

func (k *fakeKernel) Apply(_ string, p wgtypes.PeerConfig) error {
	k.calls = append(k.calls, p)
	return k.err
}

// managed builds a model on top of a real linuxserver-style directory with
// one peer ("phone"), a fake kernel, and a snapshot that contains the peer.
type managed struct {
	m      Model
	dir    string
	conf   string
	kernel *fakeKernel
	phone  wgtypes.Key
	srvPub wgtypes.Key
}

func newManaged(t *testing.T) *managed {
	t.Helper()
	dir := t.TempDir()
	srv, _ := wgtypes.GeneratePrivateKey()
	ph, _ := wgtypes.GeneratePrivateKey()
	phone := ph.PublicKey()

	os.MkdirAll(filepath.Join(dir, "wg_confs"), 0o755)
	cfg := filepath.Join(dir, "wg_confs", "wg0.conf")
	src := "[Interface]\nAddress = 10.13.13.1\nPrivateKey = " + srv.String() + "\n\n[Peer]\n# peer_phone\nPublicKey = " + phone.String() + "\nAllowedIPs = 10.13.13.2/32\n"
	if err := os.WriteFile(cfg, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	pd := filepath.Join(dir, "peer_phone")
	os.Mkdir(pd, 0o700)
	os.WriteFile(filepath.Join(pd, "publickey-peer_phone"), []byte(phone.String()+"\n"), 0o644)
	os.WriteFile(filepath.Join(pd, "peer_phone.conf"), []byte("[Interface]\nAddress = 10.13.13.2/32\n[Peer]\nEndpoint = vpn.example.com:51820\n"), 0o600)

	k := &fakeKernel{}
	m := New(nil, "wg0", dir, "", true)
	m.store.Kernel = k
	m.width, m.height, m.ready = 100, 24, true
	m.snap = wg.Snapshot{Name: "wg0", PublicKey: srv.PublicKey().String(), At: time.Now(),
		Peers: []wg.Peer{{PublicKey: phone.String(), Handshake: time.Now()}}}
	m.names = map[string]string{phone.String(): "phone"}
	m.rebuild()
	if m.store.Conf != cfg {
		t.Fatalf("config not found: %q", m.store.Conf)
	}
	return &managed{m: m, dir: dir, conf: cfg, kernel: k, phone: phone, srvPub: srv.PublicKey()}
}

func (c *managed) read() string {
	b, _ := os.ReadFile(c.conf)
	return string(b)
}

func typed(m Model, s string) Model {
	m, _ = press(m, strings.Split(s, "")...)
	return m
}

func completeWizard(m Model, values []string) Model {
	for i, value := range values {
		m = typed(m, value)
		m, _ = press(m, "enter")
		if i < len(values)-1 {
			m.input = ""
		}
	}
	return m
}

func managementModel(width, height int) Model {
	m := testModel(width, height)
	m.manage = true
	return m
}

// ---- add --------------------------------------------------------------------

func TestAddPeerThroughTheUI(t *testing.T) {
	c := newManaged(t)
	m, _ := press(c.m, "a")
	if m.mode != modeName || !strings.Contains(m.footerView(), "Peer name") {
		t.Fatal("name prompt not shown")
	}
	steps := []string{"tablet", "10.13.13.3/32", "vpn.example.com:51820", "10.13.13.1", "0.0.0.0/0", "25"}
	var cmd tea.Cmd
	for _, value := range steps {
		m = typed(m, value)
		m, cmd = press(m, "enter")
		if value != steps[len(steps)-1] {
			m.input = ""
		}
	}
	if m.mode != modeReview {
		t.Fatalf("expected review, got %v note=%s", m.mode, m.note)
	}
	m, cmd = press(m, "y")
	if m.mode != modeList || m.input != "" {
		t.Fatal("prompt not closed")
	}
	if !strings.HasPrefix(m.note, "created ") || cmd == nil {
		t.Fatalf("note %q, cmd %v", m.note, cmd)
	}
	if !strings.Contains(c.read(), "# peer_tablet") || len(c.kernel.calls) != 1 {
		t.Fatal("peer not created")
	}
}

func TestAddPromptKeysAreNotShortcuts(t *testing.T) {
	c := newManaged(t)
	m, cmd := press(c.m, "a", "q")
	if isQuit(cmd) || m.input != "q" {
		t.Fatal("typing q in the name prompt must not quit")
	}
	m, _ = press(m, "d", "x", "R", "j")
	if m.mode != modeName || m.input != "qdxRj" {
		t.Fatalf("mode %v input %q", m.mode, m.input)
	}
}

func TestAddPromptCancel(t *testing.T) {
	for _, k := range []string{"esc", "ctrl+c"} {
		c := newManaged(t)
		m, cmd := press(c.m, "a", "n", "a", k)
		if m.mode != modeList || m.input != "" || isQuit(cmd) {
			t.Fatalf("%s: mode %v input %q", k, m.mode, m.input)
		}
		if len(c.kernel.calls) != 0 || strings.Contains(c.read(), "peer_na") {
			t.Fatalf("%s created a peer", k)
		}
	}
}

func TestAddRejectsMistakesAtTheStepTheyAreMade(t *testing.T) {
	c := newManaged(t)
	m := mustPress(c.m, "a")
	for _, step := range []struct{ bad, good string }{
		{"bad name", "tablet"},
		{"10.13.13.2", "10.13.13.3"}, // taken by phone
		{"vpn.example.com", "vpn.example.com:51820"},
		{"dns.local", ""},
		{"everything", "0.0.0.0/0"},
		{"often", "25"},
	} {
		at := m.wizardStep
		m.input = step.bad
		m = mustPress(m, "enter")
		if m.wizardStep != at || m.mode != modeName || m.formErr == "" {
			t.Fatalf("%q was accepted", step.bad)
		}
		m.input = step.good
		m = mustPress(m, "enter")
	}
	if m.mode != modeReview || len(c.kernel.calls) != 0 {
		t.Fatalf("mode %v", m.mode)
	}
}

func TestAddEscGoesBackAndTabAcceptsTheSuggestion(t *testing.T) {
	c := newManaged(t)
	m := typed(mustPress(c.m, "a"), "tablet")
	m = mustPress(m, "enter", "tab")
	if m.input != "10.13.13.3/32" {
		t.Fatalf("suggestion %q", m.input)
	}
	m = mustPress(m, "esc")
	if m.wizardStep != 0 || m.input != "tablet" {
		t.Fatalf("step %d input %q", m.wizardStep, m.input)
	}
}

func TestAddKernelFailureIsReportedAndUndone(t *testing.T) {
	c := newManaged(t)
	before := c.read()
	c.kernel.err = errors.New("operation not permitted")
	m := completeWizard(mustPress(c.m, "a"), []string{"tablet", "10.13.13.3/32", "vpn.example.com:51820", "", "0.0.0.0/0", "25"})
	if m.mode != modeReview {
		t.Fatalf("wizard did not reach review: mode %v note %q", m.mode, m.note)
	}
	m, _ = press(m, "y")
	if !strings.Contains(m.note, "operation not permitted") {
		t.Fatalf("note %q", m.note)
	}
	if c.read() != before {
		t.Fatal("config not restored")
	}
	if exists(filepath.Join(c.dir, "peer_tablet")) {
		t.Fatal("client files were not cleaned up")
	}
}

func mustPress(m Model, keys ...string) Model { m, _ = press(m, keys...); return m }

// ---- toggle, delete ---------------------------------------------------------

func TestToggleNeedsConfirmation(t *testing.T) {
	c := newManaged(t)
	m, _ := press(c.m, "d")
	if m.mode != modeToggle || !strings.Contains(m.footerView(), "phone") || !strings.Contains(m.footerView(), "y/n") {
		t.Fatalf("prompt: %q", m.footerView())
	}
	m, cmd := press(m, "n")
	if m.mode != modeList || m.note != "cancelled" || cmd != nil || len(c.kernel.calls) != 0 {
		t.Fatalf("n must cancel: mode %v note %q", m.mode, m.note)
	}
	m, _ = press(m, "d", "enter") // any key but y cancels
	if m.note != "cancelled" || len(c.kernel.calls) != 0 {
		t.Fatal("enter must cancel")
	}
	m, cmd = press(m, "d", "y")
	if !strings.HasPrefix(m.note, "✓ phone disabled") || cmd == nil || len(c.kernel.calls) != 1 || !c.kernel.calls[0].Remove {
		t.Fatalf("note %q calls %d", m.note, len(c.kernel.calls))
	}
	if !strings.Contains(c.read(), "#off# PublicKey") {
		t.Fatalf("peer not disabled:\n%s", c.read())
	}
}

func TestDeleteNeedsConfirmation(t *testing.T) {
	c := newManaged(t)
	m, _ := press(c.m, "x")
	if m.mode != modeDelete || !strings.Contains(m.footerView(), "DELETE phone") {
		t.Fatalf("prompt: %q", m.footerView())
	}
	m, _ = press(m, "n")
	if !exists(filepath.Join(c.dir, "peer_phone")) || len(c.kernel.calls) != 0 {
		t.Fatal("cancelled delete removed something")
	}
	m, _ = press(m, "x", "y", "enter") // "y" is not enough
	if m.mode != modeDelete || len(c.kernel.calls) != 0 {
		t.Fatal("deleted without typing the name")
	}
	m = mustPress(m, "ctrl+u")
	m, _ = press(typed(m, "phone"), "enter")
	if exists(filepath.Join(c.dir, "peer_phone")) || strings.Contains(c.read(), "peer_phone") {
		t.Fatal("peer not deleted")
	}
	// the list is empty now: x and d do nothing instead of crashing
	m.rows = nil
	m, _ = press(m, "x")
	if m.mode != modeList {
		t.Fatal("delete prompt on an empty list")
	}
	m, _ = press(m, "d")
	if m.mode != modeList {
		t.Fatal("toggle prompt on an empty list")
	}
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

func TestToggleFailureShowsTheError(t *testing.T) {
	c := newManaged(t)
	before := c.read()
	c.kernel.err = errors.New("no such device")
	m, _ := press(c.m, "d", "y")
	if !strings.Contains(m.note, "no such device") || !strings.HasPrefix(m.note, "✕") {
		t.Fatalf("note %q", m.note)
	}
	if c.read() != before {
		t.Fatal("config changed although the kernel refused")
	}
}

func TestMonitorModeIgnoresManagementKeysWithoutConfig(t *testing.T) {
	m := testModel(100, 24) // monitor mode is the default, even without a config dir
	for _, k := range []string{"a", "d", "x", "c"} {
		got, cmd := press(m, k)
		if got.mode != modeList || !strings.Contains(got.note, "--manage") || cmd != nil || got.manage {
			t.Errorf("%s: mode %v note %q cmd=%v manage=%v", k, got.mode, got.note, cmd, got.manage)
		}
	}
}

// ---- restart ----------------------------------------------------------------

func fakeBin(t *testing.T, name, script string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
}

// ---- QR ---------------------------------------------------------------------

func TestQRCode(t *testing.T) {
	c := newManaged(t)

	t.Run("no client config", func(t *testing.T) {
		m := c.m
		m.sel = "unknown"
		m.rows = append([]row(nil), m.rows...)
		m.rows[0].peer.PublicKey = "unknown"
		got, cmd := press(m, "c")
		if !strings.Contains(got.note, "no client config") || cmd != nil {
			t.Fatalf("note %q", got.note)
		}
	})
	t.Run("qrencode missing", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		got, cmd := press(c.m, "c")
		if !strings.Contains(got.note, "qrencode not installed") || !strings.Contains(got.note, "peer_phone.conf") || cmd != nil {
			t.Fatalf("note %q", got.note)
		}
	})
	t.Run("runs qrencode", func(t *testing.T) {
		fakeBin(t, "qrencode", `cat >/dev/null`)
		_, cmd := press(c.m, "c")
		if cmd == nil {
			t.Fatal("no command to show the QR code")
		}
	})
	t.Run("empty list", func(t *testing.T) {
		m := c.m
		m.rows = nil
		if got, cmd := press(m, "c"); cmd != nil || got.note != "" {
			t.Fatalf("note %q", got.note)
		}
	})
}

// ---- parsing round trip through the real fetch path ---------------------------

func TestDisabledPeerAppearsInTheList(t *testing.T) {
	c := newManaged(t)
	m, _ := press(c.m, "d", "y")
	cfg := m.store.List()
	m.snap.Peers = mergeConfig(nil, cfg) // the kernel no longer has the peer
	m.names = map[string]string{}
	m.rebuild()
	if len(m.rows) != 1 || !m.rows[0].peer.Disabled {
		t.Fatalf("rows: %+v", m.rows)
	}
	if got := m.age(m.rows[0]); got != "off" {
		t.Fatalf("handshake column: %q", got)
	}
	var _ conf.Peer = cfg[0]
}

func TestCreatingAPeerThroughTheUIAlsoCreatesItsRoute(t *testing.T) {
	c := newManaged(t)
	values := []string{"tablet", "10.13.13.3/32", "vpn.example.com:51820", "", "0.0.0.0/0", "25"}
	m := completeWizard(mustPress(c.m, "a"), values)
	if m.mode != modeReview {
		t.Fatalf("wizard did not reach review: mode %v note %q", m.mode, m.note)
	}
	m, _ = press(m, "y")
	if len(c.kernel.routes) != 1 || !c.kernel.routes[0].add || c.kernel.routes[0].prefix != "10.13.13.3/32" {
		t.Fatalf("routes: %+v", c.kernel.routes)
	}
}

func TestParseWizardBuildsExplicitOptions(t *testing.T) {
	values := []string{"tablet", "10.13.13.3/32", "vpn.example.com:51820", "10.13.13.1, 1.1.1.1", "0.0.0.0/0, ::/0", "25"}
	o, err := parseWizard(values)
	if err != nil {
		t.Fatal(err)
	}
	if o.Name != "tablet" || o.Address.String() != "10.13.13.3/32" || o.Endpoint != "vpn.example.com:51820" {
		t.Fatalf("unexpected options: %+v", o)
	}
	if len(o.DNS) != 2 || len(o.AllowedIPs) != 2 || o.Keepalive == nil || *o.Keepalive != 25*time.Second {
		t.Fatalf("wizard values were not parsed: %+v", o)
	}
}

func TestParseWizardRejectsInvalidFields(t *testing.T) {
	base := []string{"tablet", "10.13.13.3/32", "vpn.example.com:51820", "", "0.0.0.0/0", "25"}
	cases := []struct {
		name  string
		index int
		value string
	}{
		{"wrong number of fields", -1, ""},
		{"invalid address", 1, "not-an-address"},
		{"invalid DNS", 3, "not-an-ip"},
		{"invalid AllowedIPs", 4, "not-a-prefix"},
		{"invalid keepalive", 5, "65536"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			values := append([]string(nil), base...)
			if tc.index < 0 {
				values = values[:len(values)-1]
			} else {
				values[tc.index] = tc.value
			}
			if _, err := parseWizard(values); err == nil {
				t.Fatal("invalid wizard input was accepted")
			}
		})
	}
}

// ---- safety -----------------------------------------------------------------

func TestConfirmationIsDroppedWhenItsPeerDisappears(t *testing.T) {
	for _, k := range []string{"d", "x"} {
		c := newManaged(t)
		m := mustPress(c.m, k)
		next, _ := m.Update(snapMsg{snap: wg.Snapshot{At: time.Now(), Peers: []wg.Peer{{PublicKey: "someoneElse"}}}})
		m = next.(Model)
		if m.mode != modeList || !isError(m.note) || len(c.kernel.calls) != 0 {
			t.Fatalf("%s: mode %v note %q", k, m.mode, m.note)
		}
	}
}

func TestDisablingYourOwnConnectionNeedsTheName(t *testing.T) {
	c := newManaged(t)
	m := c.m
	m.snap.Peers[0].AllowedIPs = []string{"10.13.13.2/32"}
	m.sshFrom = netip.MustParseAddr("10.13.13.2")
	m.rebuild()
	m = mustPress(m, "d", "y")
	if m.mode != modeToggle || len(c.kernel.calls) != 0 || !strings.Contains(m.View(), "YOUR connection") {
		t.Fatalf("not guarded:\n%s", m.View())
	}
	m = mustPress(m, "ctrl+u")
	m = mustPress(typed(m, "phone"), "enter")
	if len(c.kernel.calls) != 1 {
		t.Fatalf("note %q", m.note)
	}
}

func TestEnableIsRefusedWhenTheAddressWasTaken(t *testing.T) {
	c := newManaged(t)
	m := mustPress(c.m, "d", "y")
	other, _ := wgtypes.GeneratePrivateKey()
	os.WriteFile(c.conf, []byte(c.read()+"\n[Peer]\n# peer_other\nPublicKey = "+other.PublicKey().String()+"\nAllowedIPs = 10.13.13.2/32\n"), 0o600)
	if err := m.store.Toggle(c.phone.String()); err == nil || !strings.Contains(err.Error(), "peer_other") {
		t.Fatalf("err %v", err)
	}
}

func TestDialogsFitTheTerminal(t *testing.T) {
	for _, size := range [][2]int{{50, 24}, {80, 24}, {120, 30}} {
		for _, keys := range [][]string{{"a"}, {"d"}, {"x"}, {"c"}} {
			c := newManaged(t)
			c.m.width, c.m.height = size[0], size[1]
			out := mustPress(c.m, keys...).View()
			if w, h := lipgloss.Width(out), lipgloss.Height(out); w > size[0] || h > size[1] {
				t.Errorf("%v %v: %dx%d\n%s", size, keys, w, h, out)
			}
		}
	}
}

func TestUnreadableConfigIsReported(t *testing.T) {
	c := newManaged(t)
	next, _ := c.m.Update(snapMsg{snap: c.m.snap, cfg: errors.New("permission denied")})
	if !strings.Contains(next.(Model).View(), "config unreadable") {
		t.Fatal("error not shown")
	}
}
