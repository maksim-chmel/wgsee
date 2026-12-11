package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/maksim-chmel/wgsee/internal/wg"
)

func snapAt(at time.Time, rx, tx int64) wg.Snapshot {
	return wg.Snapshot{At: at, Peers: []wg.Peer{{PublicKey: "k", RX: rx, TX: tx}}}
}

func TestRatesFromCounters(t *testing.T) {
	t0 := time.Now()
	st := stats{}.observe(snapAt(t0, 1000, 5000))
	if r := st.peers["k"]; r.rxRate != 0 || r.txRate != 0 || !r.active.IsZero() {
		t.Fatalf("first sample has nothing to compare with: %+v", r)
	}
	st = st.observe(snapAt(t0.Add(2*time.Second), 3000, 5400))
	r := st.peers["k"]
	if r.rxRate != 1000 || r.txRate != 200 || r.active.IsZero() {
		t.Fatalf("rates: %+v", r)
	}
	if st.rxRate != 1000 || st.txRate != 200 || st.total[len(st.total)-1] != 1200 {
		t.Fatalf("totals: %+v", st)
	}
	// nothing moved: the rate drops to zero, the time of the last traffic stays
	moved := r.active
	st = st.observe(snapAt(t0.Add(4*time.Second), 3000, 5400))
	if r = st.peers["k"]; r.rxRate != 0 || !r.active.Equal(moved) {
		t.Fatalf("idle: %+v", r)
	}
}

func TestCounterGoingBackwardsStartsOver(t *testing.T) {
	t0 := time.Now()
	st := stats{}.observe(snapAt(t0, 9_000_000, 9_000_000))
	st = st.observe(snapAt(t0.Add(2*time.Second), 100, 100)) // peer removed and added again
	r := st.peers["k"]
	if r.rxRate != 0 || r.txRate != 0 || r.firstRX != 100 || len(r.rxHist) != 1 {
		t.Fatalf("no negative or huge rate may appear: %+v", r)
	}
}

func TestSamplesCloseTogetherAreIgnored(t *testing.T) {
	t0 := time.Now()
	st := stats{}.observe(snapAt(t0, 0, 0))
	again := st.observe(snapAt(t0.Add(50*time.Millisecond), 99999, 0))
	if len(again.total) != len(st.total) || again.peers["k"].rx != 0 {
		t.Fatal("a refresh right after another one must not make a rate out of nothing")
	}
}

func TestHistoryIsBoundedAndNeverShared(t *testing.T) {
	t0 := time.Now()
	st := stats{}
	var older stats
	for i := 0; i < histLen*3; i++ {
		st = st.observe(snapAt(t0.Add(time.Duration(i)*2*time.Second), int64(i)*1000, 0))
		if i == histLen+5 {
			older = st
		}
	}
	if n := len(st.total); n != histLen {
		t.Fatalf("history has %d samples", n)
	}
	if n := len(st.peers["k"].rxHist); n != histLen {
		t.Fatalf("peer history has %d samples", n)
	}
	if len(older.total) != histLen || older.at.Equal(st.at) {
		t.Fatal("an older value was changed by later samples")
	}
}

func TestPeersThatLeaveAreForgotten(t *testing.T) {
	t0 := time.Now()
	st := stats{}.observe(snapAt(t0, 1, 1))
	st = st.observe(wg.Snapshot{At: t0.Add(2 * time.Second)})
	if len(st.peers) != 0 {
		t.Fatal("history of a removed peer is kept")
	}
}

func TestSparkline(t *testing.T) {
	if got := sparkline(nil, 5); got != "     " {
		t.Fatalf("%q", got)
	}
	if got := sparkline([]float64{0, 0}, 4); got != "  ▁▁" {
		t.Fatalf("idle: %q", got)
	}
	// a keepalive-sized trickle stays at the bottom; a real flow reaches the top
	if got := sparkline([]float64{74}, 1); got != "▁" {
		t.Fatalf("trickle: %q", got)
	}
	if got := sparkline([]float64{0, 5e6}, 2); got != "▁█" {
		t.Fatalf("flow: %q", got)
	}
	if got := sparkline([]float64{1, 2, 3, 4, 5}, 3); lipgloss.Width(got) != 3 {
		t.Fatalf("width: %q", got)
	}
	if sparkline([]float64{1}, 0) != "" || sparkline([]float64{-5}, 1) != "▁" {
		t.Fatal("zero width or a negative value broke it")
	}
}

func TestHumanRate(t *testing.T) {
	for in, want := range map[float64]string{0: "0 B/s", 0.4: "0 B/s", 1500: "1.5 KiB/s", -3: "0 B/s"} {
		if got := humanRate(in); got != want {
			t.Errorf("%v: %q, want %q", in, got, want)
		}
	}
}

func TestClock(t *testing.T) {
	now := time.Date(2026, 12, 11, 15, 0, 0, 0, time.UTC)
	if got := clock(now.Add(-time.Hour), now); got != "14:00:00" {
		t.Fatal(got)
	}
	if got := clock(now.Add(-48*time.Hour), now); got != "Dec 9 15:00" {
		t.Fatal(got)
	}
}

// ---- the screen ------------------------------------------------------------

func withTraffic(m Model) Model {
	t0 := m.snap.At.Add(-2 * time.Second)
	prev := m.snap
	prev.At = t0
	prev.Peers = append([]wg.Peer(nil), m.snap.Peers...)
	for i := range prev.Peers {
		prev.Peers[i].RX -= 2_000_000
		prev.Peers[i].TX -= 400_000
	}
	m.stats = stats{}.observe(prev).observe(m.snap)
	m.mtu = 1420
	m.snap.FirewallMark = 51820
	return m
}

func TestScreenShowsSpeedsTimesAndServerData(t *testing.T) {
	m := withTraffic(testModel(120, 30))
	out := m.View()
	for _, want := range []string{"mtu 1420", "fwmark 51820", "speed", "total", "Download", "Upload", "Last traffic",
		"This session", "ago ·", "1.1 MiB/s"} {
		if !strings.Contains(out, want) {
			t.Errorf("%q missing:\n%s", want, out)
		}
	}
	if !strings.ContainsRune(out, '▁') {
		t.Error("no graph on screen")
	}
}

func TestSpeedColumnOnlyWhereThereIsRoom(t *testing.T) {
	m := withTraffic(testModel(120, 30))
	if strings.Contains(strings.Join(m.listLines(30), "\n"), "/s") {
		t.Error("speed column on a narrow list")
	}
	if !strings.Contains(strings.Join(m.listLines(44), "\n"), "/s") {
		t.Error("no speed column where there is room")
	}
}

func TestLastTrafficIsHonestAboutWhatItKnows(t *testing.T) {
	m := testModel(120, 30)
	m.stats = stats{}.observe(m.snap) // a single sample: nothing has moved yet
	if out := m.View(); !strings.Contains(out, "none since wgsee started") {
		t.Fatalf("expected an honest statement:\n%s", out)
	}
	m.stats = stats{}
	if out := m.View(); strings.Contains(out, "none since") {
		t.Fatal("a peer wgsee has no history for must not claim there was no traffic")
	}
}

// ---- search and sort ---------------------------------------------------------

func TestSearchFiltersAndKeepsTheSelection(t *testing.T) {
	m := testModel(120, 30)
	m, _ = press(m, "down", "down") // laptop
	if m.sel != "keyBBBBBBBBBBBB" {
		t.Fatal(m.sel)
	}
	m, _ = press(m, "/", "i", "p")
	if !m.searching || len(m.rows) != 1 || m.rows[0].name != "iphone" || len(m.all) != 3 {
		t.Fatalf("rows %d all %d searching %v", len(m.rows), len(m.all), m.searching)
	}
	if !strings.Contains(m.View(), "search: ip") {
		t.Error("the search box is not shown")
	}
	m, _ = press(m, "enter")
	if m.searching || m.filter != "ip" || len(m.rows) != 1 {
		t.Fatal("enter must keep the filter and leave the box")
	}
	m, _ = press(m, "esc")
	if m.filter != "" || len(m.rows) != 3 {
		t.Fatal("esc must clear the filter")
	}
}

func TestTypingInSearchNeverQuitsOrActs(t *testing.T) {
	m := testModel(120, 30)
	m, cmd := press(m, "/", "q", "a", "d", "x", "c", "s")
	if isQuit(cmd) || m.mode != modeList || m.filter != "qadxcs" || m.sortBy != sortName {
		t.Fatalf("filter %q mode %v sort %v", m.filter, m.mode, m.sortBy)
	}
	if len(m.rows) != 0 || !strings.Contains(m.View(), "No peer matches qadxcs") {
		t.Fatal("an empty result must be explained")
	}
	if _, cmd = press(m, "ctrl+c"); !isQuit(cmd) {
		t.Fatal("ctrl+c must still quit")
	}
	m, _ = press(m, "backspace", "backspace", "backspace", "backspace", "backspace", "backspace")
	if m.filter != "" || len(m.rows) != 3 {
		t.Fatal("backspace")
	}
}

func TestSearchMatchesKeyAndAddress(t *testing.T) {
	m := testModel(120, 30)
	for in, want := range map[string]string{"10.13.13.2": "iphone", "keybbb": "laptop", "LAPTOP": "laptop"} {
		m.filter = in
		m.rebuild()
		if len(m.rows) != 1 || m.rows[0].name != want {
			t.Errorf("%q: %+v", in, m.rows)
		}
	}
}

func TestFilteredListActsOnTheVisiblePeer(t *testing.T) {
	c := newManaged(t)
	m := c.m
	m.filter = "no-such-peer"
	m.rebuild()
	if len(m.rows) != 0 {
		t.Fatal("setup")
	}
	next, _ := press(m, "x")
	if next.mode != modeList || !strings.Contains(next.note, "no peers") {
		t.Fatalf("delete with nothing visible must not open a question: mode %v note %q", next.mode, next.note)
	}
}

func TestSortModes(t *testing.T) {
	m := testModel(120, 30)
	names := func() string {
		var out []string
		for _, r := range m.rows {
			out = append(out, r.display())
		}
		return strings.Join(out, ",")
	}
	if got := names(); got != "iphone,keyCCCCC…,laptop" {
		t.Fatal(got)
	}
	m, _ = press(m, "s") // by last seen: iphone (105 s ago), laptop (19 h ago), the never-seen last
	if m.sortBy != sortSeen || !strings.HasPrefix(names(), "iphone,laptop,") || !strings.Contains(m.View(), "by last seen") {
		t.Fatalf("%v %s", m.sortBy, names())
	}
	m, _ = press(m, "s") // by traffic: laptop has more
	if m.sortBy != sortTraffic || !strings.HasPrefix(names(), "laptop,iphone,") {
		t.Fatalf("%v %s", m.sortBy, names())
	}
	m, _ = press(m, "s")
	if m.sortBy != sortName {
		t.Fatal("the cycle does not close")
	}
}

func TestSortKeepsTheSelectedPeer(t *testing.T) {
	m := testModel(120, 30)
	m, _ = press(m, "down", "down") // laptop
	m, _ = press(m, "s", "s")
	if m.rows[m.cursor].name != "laptop" {
		t.Fatal("selection jumped to another peer when the order changed")
	}
}

func TestSearchAndSortWorkInMonitorMode(t *testing.T) {
	m := testModel(120, 30)
	if m.manage {
		t.Fatal("setup")
	}
	m, _ = press(m, "s")
	if m.sortBy != sortSeen || strings.Contains(m.note, "read-only") {
		t.Fatalf("note %q", m.note)
	}
}

func TestNewScreensFitEverySize(t *testing.T) {
	for _, w := range []int{minWidth, 60, wideFrom - 1, wideFrom, 120, 200} {
		for _, h := range []int{minHeight, 23, 24, 30, 50} {
			m := withTraffic(testModel(w, h))
			fits(t, "list", m)
			m.names["keyAAAAAAAAAAAA"] = strings.Repeat("长い名前", 10)
			m.rebuild()
			fits(t, "long name", m)
			m, _ = press(m, "s", "/", "i")
			fits(t, "searching", m)
			m, _ = press(m, "z", "z", "z")
			fits(t, "no match", m)
		}
	}
}

var errTest = errString("boom")

type errString string

func (e errString) Error() string { return string(e) }

func lipglossWidth(s string) int { return lipgloss.Width(s) }

func wgPeerNamed(key string) wg.Peer { return wg.Peer{PublicKey: key} }

func wgPeerDisabled(key string) wg.Peer { return wg.Peer{PublicKey: key, Disabled: true} }
