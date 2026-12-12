package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
)

const (
	minWidth     = 44
	minHeight    = 18
	wideFrom     = 80 // from this width the details sit beside the list
	serverHeight = 7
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
	if m.helping {
		body = m.helpView(m.width, m.bodyHeight())
	} else if m.mode == modeList {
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

// layout returns the width of the left column and the heights of the panels:
// the server, the list, the details, and the server details below the list. A
// height of 0 means the panel does not fit.
func (m Model) layout() (left, server, list, details, below int) {
	h := m.bodyHeight()
	if m.width >= wideFrom {
		left = min(max(m.width*2/5, 34), 46)
		list = h - serverHeight
		// short lists leave room under them for the facts about the server
		if spare := list - max(len(m.rows)+2, 6); spare >= 4 {
			below = min(spare, len(m.serverDetailLines(left-2))+2)
			list -= below
		}
		return left, serverHeight, list, h, below
	}
	if h >= 24 {
		server = serverHeight
	}
	details = min((h-server)/2, 10)
	return m.width, server, h - server - details, details, 0
}

func (m Model) visibleRows() int {
	_, _, list, _, _ := m.layout()
	return max(list-2, 1)
}

func (m Model) panels() string {
	left, server, list, details, below := m.layout()
	column := []string{}
	if server > 0 {
		column = append(column, panel(m.serverTitle(), m.serverLines(left-2), left, server, colBorder))
	}
	column = append(column, panel(m.listTitle(), m.listLines(left-2), left, list, colAccent))
	if below > 0 {
		column = append(column, panel("Server details", m.serverDetailLines(left-2), left, below, colBorder))
	}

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
		right = m.rightColumn(title, lines, rightW, details)
	}

	if m.width >= wideFrom {
		return lipgloss.JoinHorizontal(lipgloss.Top, strings.Join(column, "\n"), right)
	}
	return strings.Join(append(column, right), "\n")
}

// Panels that only appear when the window has room for them.
const (
	minExtra  = 6 // smallest height of a panel that is cut to fit
	topPeers  = 5 // most peers in the traffic ranking
	minDetail = 8 // details keep at least this height, whatever is selected
	maxNotice = 6 // most lines of "needs attention"
)

// extraPanel is a panel below the details that takes the height it needs, or
// the height that is left, in the order of importance.
type extraPanel struct {
	title string
	lines []string
}

// rightColumn is the details panel and, below it, whatever the free height
// allows: what needs attention, who has had the most traffic, and the events
// seen so far. In a small window the details take the whole column.
func (m Model) rightColumn(title string, lines []string, width, height int) string {
	own := min(max(len(lines)+2, minDetail), height)
	free := height - own
	extras := []extraPanel{
		{"Needs attention", m.attentionLines(width-2, maxNotice)},
		{"Most traffic", m.trafficLines(width-2, topPeers)},
	}
	if n := len(m.stats.events); n > 0 {
		extras = append(extras, extraPanel{"Events · since wgsee started", m.eventLines(width-2, min(n, 8))})
	}
	var parts []string
	var heights []int
	var shown []extraPanel
	for _, e := range extras {
		want := len(e.lines) + 2
		switch {
		case free >= want:
		case free >= minExtra:
			want = free
		default:
			want = 0
		}
		if want == 0 {
			break
		}
		shown, heights, free = append(shown, e), append(heights, want), free-want
	}
	if len(shown) == 0 {
		return panel(title, lines, width, height, colBorder)
	}
	if free > 0 { // no ragged bottom edge: the last panel takes what is left
		heights[len(heights)-1] += free
	}
	parts = append(parts, panel(title, lines, width, own, colBorder))
	for i, e := range shown {
		parts = append(parts, panel(e.title, e.lines, width, heights[i], colBorder))
	}
	return strings.Join(parts, "\n")
}

// eventLines lists what changed while wgsee was watching, newest first.
func (m Model) eventLines(width, n int) []string {
	if len(m.stats.events) == 0 {
		return []string{styleDim.Render(" nothing yet: connections, idle peers and endpoint changes appear here")}
	}
	name := func(key string) string {
		for _, r := range m.all {
			if r.peer.PublicKey == key {
				return r.display()
			}
		}
		return shortKey(printable(key))
	}
	var out []string
	room := max(width-13, 4) // after the time and the marker
	for i := len(m.stats.events) - 1; i >= 0 && len(out) < n; i-- {
		e := m.stats.events[i]
		mark, st, text := "● ", styleGood, name(e.key)+" connected"
		switch e.kind {
		case evIdle:
			st, text = styleWarn, name(e.key)+" went idle"
		case evRoamed:
			mark, st = "↔ ", styleAccent
			text = name(e.key) + " moved " + printable(e.from) + " → " + printable(e.to)
		}
		out = append(out, " "+styleDim.Render(clock(e.at, m.snap.At))+"  "+st.Render(mark)+truncate(text, room))
	}
	return out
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
		return "wgsee · manage"
	}
	return "wgsee · read-only"
}

func (m Model) serverLines(width int) []string {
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
	for _, r := range m.all {
		if r.stat == statOnline {
			online++
		}
		rx += r.peer.RX
		tx += r.peer.TX
	}
	second := " " + styleGood.Render(fmt.Sprintf("● %d online", online)) + styleDim.Render(fmt.Sprintf(" of %d", len(m.all)))
	if m.mtu > 0 {
		second += styleDim.Render(fmt.Sprintf("  mtu %d", m.mtu))
	}
	if mark := fmt.Sprintf("  fwmark %d", m.snap.FirewallMark); m.snap.FirewallMark != 0 && lipgloss.Width(second)+len(mark) <= width {
		second += styleDim.Render(mark) // optional: only where it fits
	}
	arrows := func(label string, down, up string) string {
		if width < 36 { // narrow column: no room for the wide spacing
			return " " + styleDim.Render(label+" ↓") + down + styleDim.Render(" ↑") + up
		}
		return " " + styleDim.Render(pad(label, 6, false)+"↓ ") + down + styleDim.Render("  ↑ ") + up
	}
	return []string{
		first,
		second,
		arrows("total", humanBytes(rx), humanBytes(tx)),
		arrows("speed", humanRate(m.stats.rxRate), humanRate(m.stats.txRate)),
		" " + styleAccent.Render(sparkline(m.stats.total, width-2)),
	}
}

func (m Model) listTitle() string {
	if len(m.rows) == 0 && m.filter == "" && !m.flagged {
		return "Peers"
	}
	title := fmt.Sprintf("Peers %d/%d", m.cursor+1, len(m.rows))
	if m.filter != "" || m.flagged {
		title = fmt.Sprintf("Peers %d of %d", len(m.rows), len(m.all))
	}
	if m.flagged {
		title += " · needs attention"
	}
	if m.sortBy != sortName {
		title += " · " + m.sortBy.String()
	}
	return title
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
	if len(m.rows) == 0 && m.filter != "" {
		return []string{styleDim.Render(truncate(" No peer matches "+printable(m.filter), width)), styleDim.Render(" esc clears the search")}
	}
	if len(m.rows) == 0 && m.flagged && len(m.all) > 0 {
		return []string{" " + styleGood.Render("✓ no peer needs attention"), styleDim.Render(" f shows all peers")}
	}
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
	rates := width >= 36
	nameW := width - 13
	if rates {
		nameW -= rateColumn
	}
	for i := m.offset; i < len(m.rows) && i < m.offset+m.visibleRows(); i++ {
		r := m.rows[i]
		dot, dotStyle := mark(r)
		name := r.display()
		if m.manage && m.carriesSSH(r.peer) {
			name = truncate(name, nameW-5) + " (you)"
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
		speed := ""
		if rates {
			t := m.stats.peers[r.peer.PublicKey]
			if v := t.rxRate + t.txRate; v >= 1 && !r.peer.Disabled {
				speed = humanRate(v)
			}
			speed = pad(speed, rateColumn, true)
		}
		out = append(out, nameStyle.Render(" ")+dotStyle.Render(dot)+
			nameStyle.Render(" "+pad(name, nameW, false))+timeStyle.Render(speed+pad(m.age(r), 9, true)+" "))
	}
	return out
}

func (m Model) detailLines(r row, width int) []string {
	p := r.peer
	_, st := mark(r)
	mins := int(onlineWindow / time.Minute)
	state := map[status]string{
		statOnline: fmt.Sprintf("Online · handshake < %d min", mins),
		statStale:  fmt.Sprintf("Idle · handshake > %d min", mins),
		statNever:  "Never connected",
	}[r.stat]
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
		hs = ageString(m.snap.At.Sub(p.Handshake)) + " ago · " + clock(p.Handshake, m.snap.At)
	}
	t, seen := m.stats.peers[p.PublicKey]
	last := "—"
	if seen && !p.Disabled {
		last = "none since wgsee started"
		if !t.active.IsZero() {
			last = ageString(m.snap.At.Sub(t.active)) + " ago"
		}
	}
	graph := func(label string, rate float64, hist []float64) string {
		// "1023.9 KiB/s" is the longest a rate gets: 12 cells and a space
		text := pad(humanRate(rate), 13, false)
		return field(label, text+styleAccent.Render(sparkline(hist, min(width-13-13, histLen))))
	}
	out := []string{
		field("Status", st.Render(state)),
		field("Allowed IPs", orDash(printable(strings.Join(p.AllowedIPs, ", ")))),
		field("Endpoint", orDash(printable(p.Endpoint))),
		field("Handshake", hs),
		field("Keepalive", keepalive),
		field("Last traffic", last),
		field("Download", "—"),
		field("Upload", "—"),
		field("Total", styleDim.Render("↓ ")+humanBytes(p.RX)+styleDim.Render("  ↑ ")+humanBytes(p.TX)),
	}
	if seen && t.roams > 0 {
		out = append(out[:3], append([]string{field("Roamed", fmt.Sprintf("%d× · was %s", t.roams, orDash(printable(t.prevEndpoint))))}, out[3:]...)...)
	}
	if seen && !p.Disabled {
		i := len(out) - 3 // the two graphs and the total are the last three lines so far
		out[i] = graph("Download", t.rxRate, t.rxHist)
		out[i+1] = graph("Upload", t.txRate, t.txHist)
		peakR, avgR := peakAvg(t.rxHist)
		peakT, avgT := peakAvg(t.txHist)
		both := func(a, b float64) string {
			return styleDim.Render("↓ ") + humanRate(a) + styleDim.Render("  ↑ ") + humanRate(b)
		}
		out = append(out, field("Peak", both(peakR, peakT)), field("Average", both(avgR, avgT)))
		out = append(out, field("This session", styleDim.Render("↓ ")+humanBytes(p.RX-t.firstRX)+styleDim.Render("  ↑ ")+humanBytes(p.TX-t.firstTX)))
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
