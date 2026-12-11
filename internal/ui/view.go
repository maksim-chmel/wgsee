package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

const (
	minWidth     = 44
	minHeight    = 18
	wideFrom     = 80 // from this width the details sit beside the list
	serverHeight = 5
)

func (m Model) tooSmall() bool { return m.width < minWidth || m.height < minHeight }

// View implements tea.Model.
func (m Model) View() string {
	if !m.ready {
		return "loading…"
	}
	if m.tooSmall() {
		text := fmt.Sprintf("Make the window at least %dx%d. q quits.", minWidth, minHeight)
		return lipgloss.NewStyle().Width(max(m.width, 1)).Render(text)
	}
	var body string
	if m.mode == modeList {
		body = m.panels()
	} else {
		body = lipgloss.Place(m.width, m.bodyHeight(), lipgloss.Center, lipgloss.Center, m.dialogView())
	}
	parts := append(m.banners(), body, m.footerView())
	return lipgloss.NewStyle().MaxWidth(m.width).MaxHeight(m.height).Render(strings.Join(parts, "\n"))
}

// banners are standing problems, shown above everything else.
func (m Model) banners() []string {
	var out []string
	add := func(st lipgloss.Style, text string) {
		out = append(out, st.Render(truncate(" "+text, m.width)))
	}
	if m.err != nil {
		add(styleErr, "✕ "+printable(m.err.Error()))
	}
	if m.cfgErr != nil {
		add(styleErr, "✕ config unreadable, disabled peers are hidden: "+printable(m.cfgErr.Error()))
	}
	if m.Warning != "" {
		add(styleWarn, "! "+printable(m.Warning))
	}
	return out
}

func (m Model) bodyHeight() int {
	return max(m.height-len(m.banners())-lipgloss.Height(m.footerView()), 3)
}

// layout returns the width of the left column and the heights of the three
// panels. A server height of 0 means the panel does not fit.
func (m Model) layout() (left, server, list, details int) {
	h := m.bodyHeight()
	if m.width >= wideFrom {
		left = min(max(m.width*2/5, 34), 46)
		return left, serverHeight, h - serverHeight, h
	}
	if h >= 19 {
		server = serverHeight
	}
	details = min((h-server)/2, 10)
	return m.width, server, h - server - details, details
}

func (m Model) visibleRows() int {
	_, _, list, _ := m.layout()
	return max(list-2, 1)
}

func (m Model) panels() string {
	left, server, list, details := m.layout()
	column := []string{}
	if server > 0 {
		column = append(column, panel(m.serverTitle(), m.serverLines(), left, server, colBorder))
	}
	column = append(column, panel(m.listTitle(), m.listLines(left-2), left, list, colAccent))

	title, rightW := "Details", m.width
	if m.width >= wideFrom {
		rightW = m.width - left
	}
	var lines []string
	if len(m.rows) > 0 {
		title = m.rows[m.cursor].display()
		lines = m.detailLines(m.rows[m.cursor], rightW-4)
	}
	right := panel(title, lines, rightW, details, colBorder)

	if m.width >= wideFrom {
		return lipgloss.JoinHorizontal(lipgloss.Top, strings.Join(column, "\n"), right)
	}
	return strings.Join(append(column, right), "\n")
}

// panel draws a rounded box of exactly width x height with its title set into
// the top edge. Lines that do not fit are cut, never wrapped.
func panel(title string, lines []string, width, height int, border lipgloss.AdaptiveColor) string {
	edge := lipgloss.NewStyle().Foreground(border)
	inner := width - 2
	title = truncate(title, inner-3)
	out := []string{edge.Render("╭─ ") + styleTitle.Render(title) +
		edge.Render(" "+strings.Repeat("─", max(inner-lipgloss.Width(title)-3, 0))+"╮")}
	cut := lipgloss.NewStyle().MaxWidth(inner)
	for i := 0; i < height-2; i++ {
		line := ""
		if i < len(lines) {
			line = cut.Render(lines[i])
		}
		line += strings.Repeat(" ", max(inner-lipgloss.Width(line), 0))
		out = append(out, edge.Render("│")+line+edge.Render("│"))
	}
	out = append(out, edge.Render("╰"+strings.Repeat("─", inner)+"╯"))
	return strings.Join(out, "\n")
}

func (m Model) serverTitle() string {
	if m.manage {
		return "wgtui · manage"
	}
	return "wgtui · read-only"
}

func (m Model) serverLines() []string {
	name := m.snap.Name
	if name == "" {
		name = m.dev
	}
	first := " " + styleBold.Render(name)
	if m.snap.ListenPort != 0 {
		first += styleDim.Render(fmt.Sprintf("  port %d", m.snap.ListenPort))
	}
	if m.source != "" {
		first += styleDim.Render("  " + m.source)
	} else if m.snap.PublicKey != "" {
		first += styleDim.Render("  key " + shortKey(m.snap.PublicKey))
	}
	online := 0
	var rx, tx int64
	for _, r := range m.rows {
		if r.stat == statOnline {
			online++
		}
		rx += r.peer.RX
		tx += r.peer.TX
	}
	return []string{
		first,
		" " + styleGood.Render(fmt.Sprintf("● %d online", online)) + styleDim.Render(fmt.Sprintf(" of %d", len(m.rows))),
		" " + styleDim.Render("↓ ") + humanBytes(rx) + styleDim.Render("   ↑ ") + humanBytes(tx),
	}
}

func (m Model) listTitle() string {
	if len(m.rows) == 0 {
		return "Peers"
	}
	return fmt.Sprintf("Peers %d/%d", m.cursor+1, len(m.rows))
}

// mark is the status dot of a peer.
func mark(r row) (string, lipgloss.Style) {
	switch {
	case r.peer.Disabled:
		return "⊘", styleWarn
	case r.stat == statOnline:
		return "●", styleGood
	case r.stat == statStale:
		return "●", styleWarn
	}
	return "○", styleDim
}

// age is the short form of the last handshake.
func (m Model) age(r row) string {
	switch {
	case r.peer.Disabled:
		return "off"
	case r.peer.Handshake.IsZero():
		return "never"
	}
	return ageString(m.snap.At.Sub(r.peer.Handshake))
}

func (m Model) listLines(width int) []string {
	if len(m.rows) == 0 {
		lines := []string{styleDim.Render(" No peers on " + m.dev)}
		if m.manage {
			lines = append(lines, styleDim.Render(" Press a to add a device."))
		}
		if m.width >= wideFrom {
			return lines
		}
		return lines[:1]
	}
	var out []string
	for i := m.offset; i < len(m.rows) && i < m.offset+m.visibleRows(); i++ {
		r := m.rows[i]
		dot, dotStyle := mark(r)
		name := r.display()
		if m.manage && m.carriesSSH(r.peer) {
			name = truncate(name, width-18) + " (you)"
		}
		nameStyle := styleText
		if r.peer.Disabled || r.name == "" {
			nameStyle = styleDim
		}
		timeStyle := styleDim
		if i == m.cursor {
			bg := func(s lipgloss.Style) lipgloss.Style { return s.Background(colSelBg) }
			dotStyle, nameStyle, timeStyle = bg(dotStyle), bg(nameStyle.Bold(true)), bg(timeStyle)
		}
		out = append(out, nameStyle.Render(" ")+dotStyle.Render(dot)+
			nameStyle.Render(" "+pad(name, width-13, false))+timeStyle.Render(pad(m.age(r), 9, true)+" "))
	}
	return out
}

func (m Model) detailLines(r row, width int) []string {
	p := r.peer
	_, st := mark(r)
	state := map[status]string{statOnline: "Online", statStale: "Idle", statNever: "Never connected"}[r.stat]
	if p.Disabled {
		state = "Disabled"
	}
	field := func(label, value string) string { return " " + styleDim.Render(pad(label, 13, false)) + value }

	keepalive := "off"
	if p.Keepalive > 0 {
		keepalive = fmt.Sprintf("every %ds", int(p.Keepalive.Seconds()))
	}
	hs := "never"
	if !p.Handshake.IsZero() {
		hs = ageString(m.snap.At.Sub(p.Handshake)) + " ago"
	}
	out := []string{
		field("Status", st.Render(state)),
		field("Allowed IPs", orDash(printable(strings.Join(p.AllowedIPs, ", ")))),
		field("Endpoint", orDash(printable(p.Endpoint))),
		field("Handshake", hs),
		field("Keepalive", keepalive),
		field("Received", humanBytes(p.RX)),
		field("Sent", humanBytes(p.TX)),
	}
	// the full key, over as many lines as it needs
	key := []rune(printable(p.PublicKey))
	room := max(width-13, 8)
	for label := "Public key"; len(key) > 0; label = "" {
		n := min(room, len(key))
		out = append(out, field(label, string(key[:n])))
		key = key[n:]
	}
	if m.manage && r.stat == statNever && !p.Disabled {
		out = append(out, "", styleAccent.Render(" Press c and scan the QR code."))
	}
	return out
}
