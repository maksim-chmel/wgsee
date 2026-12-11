package ui

import (
	"net/netip"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/maksim-chmel/wgtui/internal/conf"
	"github.com/maksim-chmel/wgtui/internal/peers"
	"github.com/maksim-chmel/wgtui/internal/wg"
)

func texts(list []notice) string {
	var out []string
	for _, n := range list {
		out = append(out, n.text)
	}
	return strings.Join(out, "\n")
}

func TestAttentionFromOneSnapshot(t *testing.T) {
	m := testModel(120, 30) // iphone online, laptop 19 h ago, a third peer never connected
	got := texts(m.attention())
	if !strings.Contains(got, "keyCCCCC… has never connected") || strings.Contains(got, "iphone") || strings.Contains(got, "laptop") {
		t.Fatalf("%s", got)
	}
	m.snap.Peers[1].Handshake = m.snap.At.Add(-9 * 24 * time.Hour)
	m.rebuild()
	n := m.attention()
	if got := texts(n); !strings.Contains(got, "laptop: no handshake for 9d") {
		t.Fatalf("%s", got)
	}
	for _, x := range n {
		if strings.Contains(x.text, "laptop") && !x.warn {
			t.Error("a long silence is a warning")
		}
		if strings.Contains(x.text, "never connected") && x.warn {
			t.Error("a new peer that has not connected yet is information, not a warning")
		}
	}
}

func TestAttentionComparesConfigAndInterface(t *testing.T) {
	m := testModel(120, 30)
	m.cfgKnown = true
	m.cfgPeers = []conf.Peer{{Key: "keyAAAAAAAAAAAA"}, {Key: "ghostKEYghostKEY"}}
	m.names["ghostKEYghostKEY"] = "old-phone"
	got := texts(m.attention())
	for _, want := range []string{"laptop is running but not in the config", "old-phone is in the config but not running"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q missing:\n%s", want, got)
		}
	}
	if strings.Contains(got, "iphone is running") {
		t.Error("a peer that is in both places was reported")
	}
	// without a readable config nothing is claimed
	m.cfgKnown = false
	if got := texts(m.attention()); strings.Contains(got, "config") {
		t.Fatalf("%s", got)
	}
	// a disabled peer in the config is not "not running"
	m.cfgKnown = true
	m.cfgPeers = []conf.Peer{{Key: "keyAAAAAAAAAAAA"}, {Key: "keyBBBBBBBBBBBB"}, {Key: "keyCCCCCCCCCCCC"}, {Key: "offKEYoffKEYoff", Disabled: true}}
	if got := texts(m.attention()); strings.Contains(got, "not running") {
		t.Fatalf("%s", got)
	}
}

func TestAttentionCountsDisabledPeersAndStaysQuietWhenAllIsWell(t *testing.T) {
	m := testModel(120, 30)
	m.snap.Peers = m.snap.Peers[:1] // the one online peer
	m.rebuild()
	if len(m.attention()) != 0 || !strings.Contains(strings.Join(m.attentionLines(50, 6), ""), "nothing needs attention") {
		t.Fatal("nothing to report")
	}
	m.snap.Peers = append(m.snap.Peers, wgPeerDisabled("offA"), wgPeerDisabled("offB"))
	m.rebuild()
	if got := texts(m.attention()); got != "2 peers are disabled" {
		t.Fatalf("%q", got)
	}
	m.snap.Peers = m.snap.Peers[:2]
	m.rebuild()
	if got := texts(m.attention()); got != "1 peer is disabled" {
		t.Fatalf("%q", got)
	}
	m.err = errTest
	if m.attention() != nil {
		t.Fatal("no claims about an interface that cannot be read")
	}
}

func TestAttentionLinesAreBounded(t *testing.T) {
	m := testModel(120, 30)
	for i := 0; i < 30; i++ {
		m.snap.Peers = append(m.snap.Peers, wgPeerNamed("k"+string(rune('a'+i%26))+string(rune('a'+i/26))+"xxxxxxxxxx"))
	}
	m.rebuild()
	lines := m.attentionLines(50, 6)
	if len(lines) != 6 || !strings.Contains(lines[5], "and ") || !strings.Contains(lines[5], "more") {
		t.Fatalf("%q", lines)
	}
	for _, l := range lines {
		if w := lipglossWidth(l); w > 50 {
			t.Errorf("%d cells: %q", w, l)
		}
	}
}

func TestTrafficRanking(t *testing.T) {
	m := testModel(120, 30)
	lines := m.trafficLines(60, 5)
	if len(lines) != 2 || !strings.Contains(lines[0], "laptop") || !strings.Contains(lines[1], "iphone") {
		t.Fatalf("most traffic first, peers without any left out: %q", lines)
	}
	m.snap.Peers[0].RX, m.snap.Peers[0].TX = 0, 0
	m.snap.Peers[1].RX, m.snap.Peers[1].TX = 0, 0
	m.rebuild()
	if got := m.trafficLines(60, 5); len(got) != 1 || !strings.Contains(got[0], "no traffic yet") {
		t.Fatalf("%q", got)
	}
	m = testModel(120, 30)
	for i := range m.all {
		m.all[i].peer.Disabled = true
	}
	if got := m.trafficLines(60, 5); !strings.Contains(got[0], "no traffic yet") {
		t.Fatalf("%q", got)
	}
}

func TestServerDetails(t *testing.T) {
	m := testModel(120, 40)
	m.hasPool = true
	m.pool = peers.Pool{Subnet: netip.MustParsePrefix("10.13.13.0/24"), Used: 7, Size: 254, Next: netip.MustParseAddr("10.13.13.9")}
	m.store.Conf = "/very/long/path/to/the/config/directory/wg_confs/wg0.conf"
	m.source = "docker: wireguard"
	got := strings.Join(m.serverDetailLines(60), "\n")
	for _, want := range []string{"serverKEYserverKEY", "port 51820", "10.13.13.0/24 · 7 of 254 used", "10.13.13.9", "wg0.conf", "docker: wireguard"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q missing:\n%s", want, got)
		}
	}
	for _, l := range m.serverDetailLines(60) {
		if w := lipglossWidth(l); w > 60 {
			t.Errorf("%d cells: %q", w, l)
		}
	}
	m.pool.Next = netip.Addr{}
	if got := strings.Join(m.serverDetailLines(60), "\n"); !strings.Contains(got, "none left") {
		t.Errorf("a full pool must be said:\n%s", got)
	}
	m.hasPool, m.source, m.store.Conf = false, "", ""
	if got := strings.Join(m.serverDetailLines(60), "\n"); !strings.Contains(got, "this machine") || strings.Contains(got, "Subnet") {
		t.Errorf("host without a config:\n%s", got)
	}
}

func TestPanelsFollowTheFreeHeight(t *testing.T) {
	cases := []struct {
		w, h                 int
		attention, below, ev bool
	}{
		{120, 50, true, true, true},
		{120, 30, true, true, true},
		{120, 22, true, true, false},
		{120, 18, false, true, false},           // the details take the whole column
		{wideFrom - 1, 60, false, false, false}, // stacked: no extra panels
		{minWidth, 40, false, false, false},
	}
	for _, c := range cases {
		m := withTraffic(testModel(c.w, c.h))
		m.stats.events = []event{{at: m.snap.At, key: "keyAAAAAAAAAAAA", kind: evConnected}}
		out := m.View()
		for name, want := range map[string]bool{"Needs attention": c.attention, "Server details": c.below, "Events": c.ev} {
			if got := strings.Contains(out, name); got != want {
				t.Errorf("%dx%d %s: %v", c.w, c.h, name, got)
			}
		}
	}
	// events are shown only when there are some
	m := withTraffic(testModel(120, 50))
	m.stats.events = nil
	if strings.Contains(m.View(), "Events") {
		t.Error("an empty events panel is noise")
	}
}

func TestServerDetailsDoNotHideAPeer(t *testing.T) {
	m := testModel(120, 50) // three peers: room for the panel below
	out := m.View()
	for _, n := range []string{"iphone", "laptop", "keyCCCCC…", "Server details"} {
		if !strings.Contains(out, n) {
			t.Errorf("%q missing", n)
		}
	}
	for i := 0; i < 40; i++ { // many peers: the list keeps the space
		m.snap.Peers = append(m.snap.Peers, wgPeerNamed("many"+string(rune('a'+i%26))+string(rune('a'+i/26))+"xxxxxxx"))
	}
	m.rebuild()
	if strings.Contains(m.View(), "Server details") {
		t.Error("a long list must not give up its rows")
	}
	_, _, list, _, _ := m.layout()
	if m.visibleRows() != list-2 {
		t.Fatal("scrolling does not match the panel")
	}
}

func TestStatusTextExplainsOnline(t *testing.T) {
	out := testModel(120, 30).View()
	if !strings.Contains(out, "Online · handshake < 3 min") {
		t.Fatalf("\n%s", out)
	}
	m := testModel(120, 30)
	m, _ = press(m, "down", "down")
	if !strings.Contains(m.View(), "Idle · handshake > 3 min") {
		t.Fatal("idle is not explained")
	}
}

func TestSecondSampleComesEarly(t *testing.T) {
	if firstSample >= refreshEvery || firstSample < minSample {
		t.Fatalf("first sample after %v, refresh every %v, samples closer than %v are ignored", firstSample, refreshEvery, minSample)
	}
	m := New(nil, "wg0", "", "")
	m.width, m.height, m.ready = 100, 30, true
	next, cmd := m.Update(quickMsg{})
	if cmd == nil || next.(Model).err != nil {
		t.Fatal("a quick message must fetch")
	}
	var _ tea.Model = next
}

func TestLongestRateIsNotCut(t *testing.T) {
	m := testModel(120, 30)
	m.stats = m.stats.observe(m.snap)
	next := m.snap
	next.At = m.snap.At.Add(2 * time.Second)
	next.Peers = append([]wg.Peer(nil), m.snap.Peers...)
	next.Peers[0].RX += 2097000
	next.Peers[0].TX += 2097000
	m.snap = next
	m.stats = m.stats.observe(next)
	m.rebuild()
	out := m.View()
	if strings.Contains(out, "KiB…") || !strings.Contains(out, "1023.9 KiB/s") {
		t.Fatalf("a rate must be shown whole:\n%s", out)
	}
}
