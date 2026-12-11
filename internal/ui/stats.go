package ui

import (
	"strings"
	"time"

	"github.com/maksim-chmel/wgsee/internal/wg"
)

const (
	histLen    = 60              // samples kept for a graph: two minutes at the default refresh
	sparkFloor = 1024.0          // bytes/s that fill the graph at least; a keepalive must not look like a flood
	minSample  = time.Second / 2 // samples closer together than this are ignored
)

// track is what wgsee has seen of one peer since it started. Nothing is
// written to disk: a restart starts from zero.
type track struct {
	rx, tx           int64 // counters at the last sample
	at               time.Time
	rxRate, txRate   float64 // bytes per second between the last two samples
	rxHist, txHist   []float64
	firstRX, firstTX int64     // counters when wgsee first saw the peer
	active           time.Time // when the counters last moved while wgsee was watching
	online           bool      // had a handshake within onlineWindow at the last sample
	endpoint         string
	roams            int    // how often the endpoint changed while wgsee was watching
	prevEndpoint     string // the endpoint before the last change
}

type eventKind int

const (
	evConnected eventKind = iota
	evIdle
	evRoamed
)

// event is something that changed while wgsee was watching.
type event struct {
	at       time.Time
	key      string
	kind     eventKind
	from, to string // endpoints, for evRoamed
}

const maxEvents = 50

// stats is the in-memory history. Every sample builds a new value, so older
// copies of the model never see their maps change.
type stats struct {
	peers          map[string]track
	total          []float64 // all peers together, rx+tx
	events         []event   // newest last
	rxRate, txRate float64
	at             time.Time
}

// observe adds one snapshot. A counter that went backwards (the peer was
// removed and added again) starts that peer over instead of giving a huge rate.
func (st stats) observe(s wg.Snapshot) stats {
	if !st.at.IsZero() && s.At.Sub(st.at) < minSample {
		return st
	}
	next := stats{peers: make(map[string]track, len(s.Peers)), at: s.At}
	var rxSum, txSum float64
	var fresh []event
	for _, p := range s.Peers {
		old, seen := st.peers[p.PublicKey]
		t := track{rx: p.RX, tx: p.TX, at: s.At, firstRX: p.RX, firstTX: p.TX, active: old.active,
			rxHist: old.rxHist, txHist: old.txHist, endpoint: p.Endpoint, roams: old.roams, prevEndpoint: old.prevEndpoint}
		t.online = !p.Handshake.IsZero() && s.At.Sub(p.Handshake) <= onlineWindow
		if seen {
			switch {
			case t.online && !old.online:
				fresh = append(fresh, event{at: s.At, key: p.PublicKey, kind: evConnected})
			case !t.online && old.online:
				fresh = append(fresh, event{at: s.At, key: p.PublicKey, kind: evIdle})
			}
			if old.endpoint != "" && p.Endpoint != "" && old.endpoint != p.Endpoint {
				t.roams++
				t.prevEndpoint = old.endpoint
				fresh = append(fresh, event{at: s.At, key: p.PublicKey, kind: evRoamed, from: old.endpoint, to: p.Endpoint})
			}
			t.firstRX, t.firstTX = old.firstRX, old.firstTX
			switch dt := s.At.Sub(old.at).Seconds(); {
			case p.RX < old.rx || p.TX < old.tx:
				t.firstRX, t.firstTX, t.rxHist, t.txHist, t.active = p.RX, p.TX, nil, nil, time.Time{}
			case dt > 0:
				t.rxRate = float64(p.RX-old.rx) / dt
				t.txRate = float64(p.TX-old.tx) / dt
				if p.RX != old.rx || p.TX != old.tx {
					t.active = s.At
				}
			}
		}
		t.rxHist, t.txHist = push(t.rxHist, t.rxRate), push(t.txHist, t.txRate)
		rxSum += t.rxRate
		txSum += t.txRate
		next.peers[p.PublicKey] = t
	}
	next.total = push(st.total, rxSum+txSum)
	next.events = st.events
	if len(fresh) > 0 {
		all := append(append([]event(nil), st.events...), fresh...)
		next.events = all[max(len(all)-maxEvents, 0):]
	}
	next.rxRate, next.txRate = rxSum, txSum
	return next
}

// push returns a new slice with v added and at most histLen values.
func push(h []float64, v float64) []float64 {
	start := max(len(h)-histLen+1, 0)
	out := make([]float64, 0, len(h)-start+1)
	return append(append(out, h[start:]...), v)
}

// peakAvg are the highest and the mean value of a history.
func peakAvg(h []float64) (peak, avg float64) {
	for _, x := range h {
		peak = max(peak, x)
		avg += x
	}
	if len(h) > 0 {
		avg /= float64(len(h))
	}
	return peak, avg
}

var sparkBars = []rune("▁▂▃▄▅▆▇█")

// sparkline draws the newest width values, right-aligned.
func sparkline(v []float64, width int) string {
	if width <= 0 {
		return ""
	}
	if len(v) > width {
		v = v[len(v)-width:]
	}
	top := sparkFloor
	for _, x := range v {
		top = max(top, x)
	}
	var b strings.Builder
	b.WriteString(strings.Repeat(" ", width-len(v)))
	for _, x := range v {
		i := int(max(x, 0) / top * float64(len(sparkBars)-1))
		b.WriteRune(sparkBars[min(i, len(sparkBars)-1)])
	}
	return b.String()
}

func humanRate(r float64) string {
	return humanBytes(int64(max(r, 0))) + "/s"
}

// clock is a time of day, with the date when it is not today.
func clock(t, now time.Time) string {
	if t.YearDay() == now.YearDay() && t.Year() == now.Year() {
		return t.Format("15:04:05")
	}
	return t.Format("Jan 2 15:04")
}

type sortMode int

const (
	sortName sortMode = iota
	sortSeen
	sortTraffic
	sortModes
)

func (s sortMode) String() string {
	return [...]string{"by name", "by last seen", "by traffic"}[s]
}

func (s sortMode) next() sortMode { return (s + 1) % sortModes }

// rateColumn is the width of the speed column in the peer list.
const rateColumn = 11
