// Package ui implements the Bubble Tea interface.
package ui

import (
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/maksim-chmel/wgtui/internal/conf"
	"github.com/maksim-chmel/wgtui/internal/names"
	"github.com/maksim-chmel/wgtui/internal/peers"
	"github.com/maksim-chmel/wgtui/internal/wg"
)

const (
	refreshEvery = 2 * time.Second
	onlineWindow = 3 * time.Minute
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

type snapMsg struct {
	snap  wg.Snapshot
	names map[string]string
	err   error
	cfg   error // the server config exists but cannot be read
}

// Model is the Bubble Tea model.
type Model struct {
	client *wg.Client
	dev    string
	cfgDir string
	source string // e.g. "docker: wireguard"; empty for the host

	snap   wg.Snapshot
	names  map[string]string
	rows   []row
	err    error
	cfgErr error
	// Warning is a standing notice about the environment, shown in the header.
	Warning string

	store       peers.Store
	mode        inputMode
	input, note string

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
	sshFrom      netip.Addr // client of the SSH session wgtui runs in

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
		cfg, cfgErr := store.Load()
		s.Peers = mergeConfig(s.Peers, cfg)
		return snapMsg{snap: s, err: err, cfg: cfgErr, names: names.Merge(names.Load(dir), names.FromConf(cfg))}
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
	return tea.Batch(m.fetch(), tick())
}

// Update implements tea.Model.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height, m.ready = msg.Width, msg.Height, true
		m.clamp()

	case tickMsg:
		return m, tea.Batch(m.fetch(), tick())

	case snapMsg:
		if msg.err != nil {
			m.err = msg.err
			return m, nil
		}
		m.err, m.cfgErr = nil, msg.cfg
		m.names = msg.names
		m.snap = msg.snap
		m.rebuild()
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
		if !isError(m.note) { // errors stay until esc or the next action
			m.note = ""
		}
		if m.mode == modeList {
			switch msg.String() {
			case "esc":
				m.note = ""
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

// rebuild recreates the sorted row list and keeps the selection stable.
func (m *Model) rebuild() {
	rows := make([]row, 0, len(m.snap.Peers))
	for _, p := range m.snap.Peers {
		st := statNever
		if !p.Handshake.IsZero() {
			st = statStale
			if m.snap.At.Sub(p.Handshake) <= onlineWindow {
				st = statOnline
			}
		}
		rows = append(rows, row{peer: p, name: m.names[p.PublicKey], stat: st})
	}
	// by name: a fixed order, so rows never move under the cursor
	sort.SliceStable(rows, func(i, j int) bool {
		return strings.ToLower(rows[i].display()) < strings.ToLower(rows[j].display())
	})
	m.rows = rows
	for i, r := range rows {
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
