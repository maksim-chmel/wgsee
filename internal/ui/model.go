// Package ui implements the Bubble Tea interface.
package ui

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/netip"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/see-tools/wgsee/internal/conf"
	"github.com/see-tools/wgsee/internal/names"
	"github.com/see-tools/wgsee/internal/peers"
	"github.com/see-tools/wgsee/internal/wg"
)

const (
	refreshEvery = 2 * time.Second
	onlineWindow = 3 * time.Minute
	firstSample  = 600 * time.Millisecond
)

type status int

const (
	statNever status = iota
	statStale
	statOnline
)

type row struct {
	peer wg.Peer
	name string
	stat status
}

func (r row) display() string {
	if r.name != "" {
		return printable(r.name)
	}
	return shortKey(printable(r.peer.PublicKey))
}

type tickMsg time.Time

// quickMsg asks for one extra snapshot shortly after the start.
type quickMsg struct{}

type snapMsg struct {
	snap  wg.Snapshot
	names map[string]string
	err   error
	cfg   error // the server config exists but cannot be read
	mtu   int   // 0 if unknown

	cfgPeers []conf.Peer // the peers of the server config, when it could be read
	cfgKnown bool
	pool     peers.Pool
	hasPool  bool
}

// Model is the Bubble Tea model.
type Model struct {
	client *wg.Client
	dev    string
	cfgDir string
	source string // e.g. "docker: wireguard"; empty for the host

	snap    wg.Snapshot
	names   map[string]string
	all     []row // every peer, in the chosen order
	rows    []row // the peers that match the search
	stats   stats
	mtu     int
	sortBy  sortMode
	filter  string // search text; empty shows everything
	flagged bool   // list only the peers that a line of "needs attention" is about
	err     error
	cfgErr  error
	// what the server config says, for comparing with the live interface
	cfgPeers []conf.Peer
	cfgKnown bool
	pool     peers.Pool
	hasPool  bool
	// Warning is a standing notice about the environment, shown in the header.
	Warning string

	store       peers.Store
	mode        inputMode
	input, note string
	searching   bool // keys go to the search box
	helping     bool // the help screen is open
	helpTop     int  // first visible line of the help

	cursor       int
	offset       int
	sel          string
	manage       bool
	wizardStep   int
	wizardValues []string
	suggest      peers.Suggestions
	formErr      string     // mistake in the open dialog
	target       row        // the peer a confirmation is about
	confirmWord  string     // must be typed to confirm; empty for y/n
	sshFrom      netip.Addr // client of the SSH session wgsee runs in

	width, height int
	ready         bool
}

// New creates the model for the given interface. cfgDir and source may be empty.
func New(c *wg.Client, dev, cfgDir, source string, management ...bool) Model {
	manage := len(management) > 0 && management[0]
	var sshFrom netip.Addr
	if manage {
		sshFrom = sshClient()
	}
	return Model{
		sshFrom: sshFrom,
		manage:  manage,
		client:  c,
		store:   peers.New(cfgDir, dev, source == ""),
		dev:     dev,
		cfgDir:  cfgDir,
		source:  source,
		names:   map[string]string{},
	}
}

func tick() tea.Cmd {
	return tea.Tick(refreshEvery, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (m Model) fetch() tea.Cmd {
	c, dev, dir, store := m.client, m.dev, m.cfgDir, m.store
	return func() tea.Msg {
		s, err := c.Snapshot(dev)
		err = describe(dev, err)
		mtu := 0
		if ifc, e := net.InterfaceByName(dev); e == nil {
			mtu = ifc.MTU
		}
		cfg, cfgErr := store.Load()
		s.Peers = mergeConfig(s.Peers, cfg)
		msg := snapMsg{snap: s, err: err, cfg: cfgErr, mtu: mtu, names: names.Merge(names.Load(dir), names.FromConf(cfg)),
			cfgPeers: cfg, cfgKnown: store.Conf != "" && cfgErr == nil}
		if store.Conf != "" {
			msg.pool, msg.hasPool = store.Pool()
		}
		return msg
	}
}

// describe turns the kernel's terse errors into something a person can act on.
func describe(dev string, err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("interface %s not found (is it up? is this the right container?)", dev)
	case errors.Is(err, fs.ErrPermission):
		return fmt.Errorf("%s: permission denied (run as root)", dev)
	}
	return fmt.Errorf("%s: %w", dev, err)
}

// mergeConfig adds the peers that are disabled in the config, and therefore
// absent from the kernel, to the live ones. A key that is live is never
// listed twice, whatever the config says.
func mergeConfig(live []wg.Peer, cfg []conf.Peer) []wg.Peer {
	have := make(map[string]bool, len(live))
	for _, p := range live {
		have[p.PublicKey] = true
	}
	for _, p := range cfg {
		if p.Disabled && p.Key != "" && !have[p.Key] {
			have[p.Key] = true
			live = append(live, wg.Peer{PublicKey: p.Key, AllowedIPs: p.AllowedIPs, Disabled: true})
		}
	}
	return live
}

// Init implements tea.Model.
func (m Model) Init() tea.Cmd {
	// the second sample comes early, so that speeds are not zero for two seconds
	return tea.Batch(m.fetch(), tick(), tea.Tick(firstSample, func(time.Time) tea.Msg { return quickMsg{} }))
}

// Update implements tea.Model.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height, m.ready = msg.Width, msg.Height, true
		m.clamp()

	case tickMsg:
		return m, tea.Batch(m.fetch(), tick())

	case quickMsg:
		return m, m.fetch()

	case snapMsg:
		if msg.err != nil {
			m.err = msg.err
			return m, nil
		}
		m.applySnapshot(msg)
		if m.targetStale() {
			name := m.target.display()
			m = m.closeDialog()
			m.note = "✕ " + name + " changed while you were deciding: nothing was done"
		}

	case tea.KeyMsg:
		// never act on a question that cannot be shown in full
		if m.ready && m.tooSmall() {
			switch msg.String() {
			case "q", "ctrl+c":
				return m, tea.Quit
			}
			return m, nil
		}
		if m.searching {
			return m.searchKey(msg)
		}
		if m.helping {
			return m.helpKey(msg)
		}
		if m.mode == modeList && (msg.String() == "?" || msg.String() == "h") {
			m.helping, m.helpTop = true, 0
			return m, nil
		}
		if !isError(m.note) { // errors stay until esc or the next action
			m.note = ""
		}
		if m.mode == modeList {
			switch msg.String() {
			case "esc":
				m.note = ""
				if m.filter != "" || m.flagged {
					m.filter, m.flagged = "", false
					m.rebuild()
				}
			case "f":
				m.flagged = !m.flagged
				m.note = "showing all peers"
				if m.flagged {
					m.note = "showing only peers that need attention (f shows all again)"
				}
				m.rebuild()
				return m, nil
			case "/":
				m.searching = true
				return m, nil
			case "s":
				m.sortBy = m.sortBy.next()
				m.note = "sort " + m.sortBy.String()
				m.rebuild()
				return m, nil
			case "a", "d", "x", "c":
				m.note = ""
				if !m.manage {
					m.note = "monitor mode is read-only: restart with --manage to make changes"
					return m, nil
				}
			}
		}
		if next, cmd, ok := m.manageKey(msg); ok {
			return next, cmd
		}
		switch msg.String() {
		case "q", "ctrl+c":
			return m, tea.Quit
		case "up", "k":
			m.move(-1)
		case "down", "j":
			m.move(1)
		case "pgup":
			m.move(-m.visibleRows())
		case "pgdown":
			m.move(m.visibleRows())
		case "home", "g":
			m.moveTo(0)
		case "end", "G":
			m.moveTo(len(m.rows) - 1)
		}
	}
	return m, nil
}

// applySnapshot takes in what fetch found.
func (m *Model) applySnapshot(msg snapMsg) {
	m.err, m.cfgErr = nil, msg.cfg
	m.names = msg.names
	m.snap = msg.snap
	m.mtu = msg.mtu
	m.cfgPeers, m.cfgKnown, m.pool, m.hasPool = msg.cfgPeers, msg.cfgKnown, msg.pool, msg.hasPool
	m.stats = m.stats.observe(msg.snap)
	m.rebuild()
}

// rebuild recreates the ordered row list and the visible part of it, and
// keeps the selection on the same peer.
func (m *Model) rebuild() {
	all := make([]row, 0, len(m.snap.Peers))
	for _, p := range m.snap.Peers {
		st := statNever
		if !p.Handshake.IsZero() {
			st = statStale
			if m.snap.At.Sub(p.Handshake) <= onlineWindow {
				st = statOnline
			}
		}
		all = append(all, row{peer: p, name: m.names[p.PublicKey], stat: st})
	}
	byName := func(a, b row) bool { return strings.ToLower(a.display()) < strings.ToLower(b.display()) }
	// every order ends with the name, so equal rows never swap places between refreshes
	sort.SliceStable(all, func(i, j int) bool {
		a, b := all[i], all[j]
		switch m.sortBy {
		case sortSeen:
			if !a.peer.Handshake.Equal(b.peer.Handshake) {
				return a.peer.Handshake.After(b.peer.Handshake)
			}
		case sortTraffic:
			if x, y := a.peer.RX+a.peer.TX, b.peer.RX+b.peer.TX; x != y {
				return x > y
			}
		}
		return byName(a, b)
	})
	m.all = all
	m.rows = all
	if m.flagged {
		about := map[string]bool{}
		for _, n := range m.attention() {
			if n.peer != "" {
				about[n.peer] = true
			}
		}
		m.rows = nil
		for _, r := range all {
			if about[r.peer.PublicKey] {
				m.rows = append(m.rows, r)
			}
		}
	}
	if q := strings.ToLower(strings.TrimSpace(m.filter)); q != "" {
		base := m.rows
		m.rows = nil
		for _, r := range base {
			hay := strings.ToLower(r.display() + " " + r.peer.PublicKey + " " + strings.Join(r.peer.AllowedIPs, " "))
			if strings.Contains(hay, q) {
				m.rows = append(m.rows, r)
			}
		}
	}
	for i, r := range m.rows {
		if r.peer.PublicKey == m.sel {
			m.cursor = i
			break
		}
	}
	m.clamp()
	if len(m.rows) > 0 {
		m.sel = m.rows[m.cursor].peer.PublicKey
	}
}

// searchKey edits the search text. Nothing typed here can reach a peer.
func (m Model) searchKey(k tea.KeyMsg) (Model, tea.Cmd) {
	switch k.String() {
	case "ctrl+c":
		return m, tea.Quit
	case "esc":
		m.searching, m.filter = false, ""
	case "enter":
		m.searching = false
	default:
		m.filter = typeKey(m.filter, k, maxName)
	}
	m.rebuild()
	return m, nil
}

func (m *Model) move(delta int) { m.moveTo(m.cursor + delta) }

func (m *Model) moveTo(i int) {
	m.cursor = i
	m.clamp()
	if len(m.rows) > 0 {
		m.sel = m.rows[m.cursor].peer.PublicKey
	}
}

func (m *Model) clamp() {
	n := len(m.rows)
	if n == 0 {
		m.cursor, m.offset = 0, 0
		return
	}
	if m.cursor >= n {
		m.cursor = n - 1
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
	v := m.visibleRows()
	if m.cursor < m.offset {
		m.offset = m.cursor
	}
	if m.cursor >= m.offset+v {
		m.offset = m.cursor - v + 1
	}
	if m.offset < 0 {
		m.offset = 0
	}
}
