package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/maksim-chmel/wgtui/internal/wg"
)

func peerSnap(at time.Time, handshakeAgo time.Duration, endpoint string) wg.Snapshot {
	p := wg.Peer{PublicKey: "k", Endpoint: endpoint}
	if handshakeAgo >= 0 {
		p.Handshake = at.Add(-handshakeAgo)
	}
	return wg.Snapshot{At: at, Peers: []wg.Peer{p}}
}

func TestEventsOnlyForChangesSeenWhileWatching(t *testing.T) {
	t0 := time.Now()
	st := stats{}.observe(peerSnap(t0, 10*time.Second, "1.1.1.1:1")) // already online at start
	if len(st.events) != 0 {
		t.Fatalf("the first sample is not a change: %+v", st.events)
	}
	st = st.observe(peerSnap(t0.Add(2*time.Second), 12*time.Second, "1.1.1.1:1"))
	if len(st.events) != 0 {
		t.Fatal("nothing changed")
	}
	st = st.observe(peerSnap(t0.Add(4*time.Minute), 4*time.Minute, "1.1.1.1:1"))
	if len(st.events) != 1 || st.events[0].kind != evIdle {
		t.Fatalf("went idle: %+v", st.events)
	}
	st = st.observe(peerSnap(t0.Add(4*time.Minute+2*time.Second), time.Second, "1.1.1.1:1"))
	if len(st.events) != 2 || st.events[1].kind != evConnected {
		t.Fatalf("connected: %+v", st.events)
	}
}

func TestRoamingIsRecorded(t *testing.T) {
	t0 := time.Now()
	st := stats{}.observe(peerSnap(t0, time.Second, "1.1.1.1:1"))
	st = st.observe(peerSnap(t0.Add(2*time.Second), time.Second, "2.2.2.2:2"))
	r := st.peers["k"]
	if r.roams != 1 || r.prevEndpoint != "1.1.1.1:1" || len(st.events) != 1 || st.events[0].to != "2.2.2.2:2" {
		t.Fatalf("%+v %+v", r, st.events)
	}
	// an endpoint that is empty (a disabled peer, a peer never heard from) is not a move
	st = st.observe(peerSnap(t0.Add(4*time.Second), time.Second, ""))
	st = st.observe(peerSnap(t0.Add(6*time.Second), time.Second, "3.3.3.3:3"))
	if st.peers["k"].roams != 1 {
		t.Fatal("empty endpoint counted as a move")
	}
}

func TestPeerAddedWhileWatchingMakesNoEvent(t *testing.T) {
	t0 := time.Now()
	st := stats{}.observe(wg.Snapshot{At: t0})
	st = st.observe(peerSnap(t0.Add(2*time.Second), time.Second, "1.1.1.1:1"))
	if len(st.events) != 0 {
		t.Fatalf("%+v", st.events)
	}
}

func TestEventListIsBoundedAndNeverShared(t *testing.T) {
	t0 := time.Now()
	st := stats{}.observe(peerSnap(t0, time.Second, "1.1.1.1:1"))
	var older stats
	for i := 1; i <= maxEvents*2; i++ {
		ep := "1.1.1.1:1"
		if i%2 == 1 {
			ep = "2.2.2.2:2"
		}
		st = st.observe(peerSnap(t0.Add(time.Duration(i)*2*time.Second), time.Second, ep))
		if i == maxEvents/2 {
			older = st
		}
	}
	if len(st.events) != maxEvents || len(older.events) != maxEvents/2 {
		t.Fatalf("%d events, an older value has %d", len(st.events), len(older.events))
	}
}

func TestPeakAndAverage(t *testing.T) {
	if p, a := peakAvg([]float64{1, 5, 3}); p != 5 || a != 3 {
		t.Fatalf("%v %v", p, a)
	}
	if p, a := peakAvg(nil); p != 0 || a != 0 {
		t.Fatal("empty history")
	}
}

func TestEventLinesAreReadableAndNewestFirst(t *testing.T) {
	m := testModel(120, 30)
	if got := strings.Join(m.eventLines(60, 5), "\n"); !strings.Contains(got, "nothing yet") {
		t.Fatalf("%q", got)
	}
	at := m.snap.At
	m.stats.events = []event{
		{at: at.Add(-time.Minute), key: "keyAAAAAAAAAAAA", kind: evConnected},
		{at: at, key: "keyBBBBBBBBBBBB", kind: evIdle},
		{at: at, key: "gone-peer-key-xyz", kind: evRoamed, from: "a\x1b[2J", to: "b"},
	}
	lines := m.eventLines(60, 2)
	if len(lines) != 2 || !strings.Contains(lines[0], "gone-pee…") || !strings.Contains(lines[1], "laptop went idle") {
		t.Fatalf("%q", lines)
	}
	if strings.Contains(strings.Join(lines, ""), "\x1b[2J") {
		t.Fatal("a control sequence in an endpoint reached the screen")
	}
}

func TestBusiestRanking(t *testing.T) {
	m := withTraffic(testModel(120, 30))
	if got := strings.Join(m.topLines(60, 5), "\n"); !strings.Contains(got, "█") || !strings.Contains(got, "iphone") {
		t.Fatalf("%q", got)
	}
	m.stats = stats{}
	if got := m.topLines(60, 5); len(got) != 1 || !strings.Contains(got[0], "all quiet") {
		t.Fatalf("%q", got)
	}
	// a disabled peer is not "busy"
	m = withTraffic(testModel(120, 30))
	for i := range m.all {
		m.all[i].peer.Disabled = true
	}
	if got := m.topLines(60, 5); !strings.Contains(got[0], "all quiet") {
		t.Fatalf("%q", got)
	}
}

func TestExtraPanelsAppearOnlyWhereThereIsRoom(t *testing.T) {
	cases := []struct {
		w, h          int
		busy, history bool
	}{
		{120, 44, true, true},
		{120, 34, true, true},
		{120, 28, false, true},           // room for the events only
		{120, 20, false, false},          // the details take the whole column
		{wideFrom - 1, 60, false, false}, // stacked: no extra panels
		{minWidth, 40, false, false},
	}
	for _, c := range cases {
		out := withTraffic(testModel(c.w, c.h)).View()
		if got := strings.Contains(out, "Busiest now"); got != c.busy {
			t.Errorf("%dx%d busiest: %v", c.w, c.h, got)
		}
		if got := strings.Contains(out, "Events"); got != c.history {
			t.Errorf("%dx%d events: %v", c.w, c.h, got)
		}
		if !strings.Contains(out, "Public key") && c.w >= wideFrom && c.h >= 24 {
			t.Errorf("%dx%d: the details lost lines to the extra panels", c.w, c.h)
		}
	}
}

func TestRoamedLineInDetails(t *testing.T) {
	m := withTraffic(testModel(120, 40))
	tr := m.stats.peers["keyAAAAAAAAAAAA"]
	tr.roams, tr.prevEndpoint = 2, "9.9.9.9:9"
	m.stats.peers["keyAAAAAAAAAAAA"] = tr
	out := m.View()
	if !strings.Contains(out, "Roamed") || !strings.Contains(out, "2× · was 9.9.9.9:9") {
		t.Fatalf("\n%s", out)
	}
	for _, want := range []string{"Peak", "Average", "Download", "Upload", "Total", "This session"} {
		if !strings.Contains(out, want) {
			t.Errorf("%q missing", want)
		}
	}
}

func TestEveryNewPanelFitsEverySize(t *testing.T) {
	for _, w := range []int{minWidth, 60, wideFrom - 1, wideFrom, 100, 140, 220} {
		for _, h := range []int{minHeight, 24, 30, 34, 44, 70} {
			m := withTraffic(testModel(w, h))
			for i := 0; i < 80; i++ {
				m.stats.events = append(m.stats.events, event{at: m.snap.At, key: "keyAAAAAAAAAAAA", kind: eventKind(i % 3), from: strings.Repeat("x", 90), to: "y"})
			}
			fits(t, "events", m)
			m.filter = "zzz"
			m.rebuild()
			fits(t, "no match", m)
		}
	}
}
