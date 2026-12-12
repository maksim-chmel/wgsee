package ui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// The help screen only shows text. It opens with ? or h, closes with esc, ?, h,
// q or Enter, and every other key is ignored while it is open, so a key meant
// for the list can never act on a peer behind it.

type helpEntry struct{ key, text string }

type helpSection struct {
	title   string
	entries []helpEntry
	note    string // a paragraph, instead of entries
}

func (m Model) helpSections() []helpSection {
	keys := []helpEntry{
		{"↑ ↓  j k", "select a peer"},
		{"PgUp PgDn", "page up and down"},
		{"g  G", "first and last peer"},
		{"/", "search by name, key or address (Enter keeps it, Esc clears it)"},
		{"f", "show only the peers that need attention (f again shows all; Esc clears this and the search)"},
		{"s", "change the order: name, last seen, traffic"},
		{"? h", "this help"},
		{"q", "quit"},
	}
	var manage helpSection
	if m.manage {
		manage = helpSection{title: "Management (on because of --manage)", entries: []helpEntry{
			{"a", "add a peer: a wizard asks for each value, then shows a summary to confirm"},
			{"d", "disable or enable the selected peer"},
			{"x", "delete the selected peer: you type its name to confirm"},
			{"c", "show the client's QR code (needs qrencode)"},
		}}
	} else {
		manage = helpSection{title: "Read-only", note: "wgsee is reading only: it writes nothing. To add, disable or delete peers, quit and start it again with --manage (or -m). It cannot be switched on from inside."}
	}
	return []helpSection{
		{title: "Keys", entries: keys},
		manage,
		{title: "Peer status", entries: []helpEntry{
			{"● online", "last handshake less than 3 minutes ago"},
			{"● idle", "last handshake more than 3 minutes ago"},
			{"○ never", "has not connected since the interface started"},
			{"disabled", "commented out in the config, so not on the interface"},
		}},
		{title: "Panels", entries: []helpEntry{
			{"Server", "interface, port, online peers, total traffic and speed"},
			{"Peers", "one line each: status, name, speed or time since the handshake"},
			{"Details", "the selected peer: endpoint, allowed IPs, handshake, traffic"},
			{"Needs attention", "peers never connected or silent for 7 days, config and interface that disagree"},
			{"Most traffic", "peers ranked by everything they have transferred"},
			{"Events", "connections, idle peers and endpoint changes since wgsee started"},
		}},
		{title: "Good to know", note: "Speeds, graphs and events are computed while wgsee runs and are not saved; they start from zero each time. The data refreshes every 2 seconds. For one reading without the dashboard, run wgsee --status (or --json) in a script."},
	}
}

// wrapWords breaks s into lines of at most w cells, at spaces only: a flag such
// as --manage must never be split at its hyphen.
func wrapWords(s string, w int) []string {
	var lines []string
	line := ""
	for _, word := range strings.Fields(s) {
		switch {
		case line == "":
			line = word
		case lipgloss.Width(line)+1+lipgloss.Width(word) <= w:
			line += " " + word
		default:
			lines = append(lines, line)
			line = word
		}
	}
	return append(lines, line)
}

// helpLines lays the help out for the given inner width.
func (m Model) helpLines(width int) []string {
	const keyW = 16
	var out []string
	wrap := func(indent int, s string) []string {
		return wrapWords(s, max(width-indent, 10))
	}
	for i, sec := range m.helpSections() {
		if i > 0 {
			out = append(out, "")
		}
		out = append(out, " "+styleTitle.Render(sec.title))
		if sec.note != "" {
			for _, l := range wrap(2, sec.note) {
				out = append(out, "  "+strings.TrimRight(l, " "))
			}
			continue
		}
		for _, e := range sec.entries {
			lines := wrap(keyW+3, e.text)
			for j, l := range lines {
				k := strings.Repeat(" ", keyW)
				if j == 0 {
					k = pad(e.key, keyW, false)
					k = styleBold.Render(k)
				}
				out = append(out, "  "+k+" "+styleDim.Render(strings.TrimRight(l, " ")))
			}
		}
	}
	return out
}

// helpView draws the visible part of the help for a body of the given size.
func (m Model) helpView(width, height int) string {
	lines := m.helpLines(width - 4)
	room := max(height-2, 1)
	top := min(max(m.helpTop, 0), max(len(lines)-room, 0))
	end := min(top+room, len(lines))
	title := "Help"
	if len(lines) > room {
		title += " · ↑↓ scroll"
	}
	return panel(title+" · esc closes", lines[top:end], width, height, colBorder)
}

// helpKey handles a key while the help is open.
func (m Model) helpKey(k tea.KeyMsg) (Model, tea.Cmd) {
	page := max(m.bodyHeight()-3, 1)
	switch k.String() {
	case "ctrl+c":
		return m, tea.Quit
	case "esc", "?", "h", "q", "enter":
		m.helping, m.helpTop = false, 0
	case "up", "k":
		m.helpTop--
	case "down", "j":
		m.helpTop++
	case "pgup":
		m.helpTop -= page
	case "pgdown":
		m.helpTop += page
	case "home", "g":
		m.helpTop = 0
	case "end", "G":
		m.helpTop = 1 << 20
	}
	lines := m.helpLines(max(m.width-4, 10))
	m.helpTop = min(max(m.helpTop, 0), max(len(lines)-max(m.bodyHeight()-2, 1), 0))
	return m, nil
}
