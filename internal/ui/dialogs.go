package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

func isError(note string) bool { return strings.HasPrefix(note, "✕") }

// footerView is the open prompt, the latest message, or the key hints.
func (m Model) footerView() string {
	if p := m.prompt(); p != "" {
		return styleWarn.Render(truncate(p, m.width))
	}
	if m.note != "" {
		return m.noteView()
	}
	return m.keyBar()
}

// noteView shows the latest message in full where it fits. It is wrapped, not
// cut, because an error may name the file needed for recovery; only a message
// longer than a third of the window loses its tail. An error always keeps the
// last line, which says how to dismiss it.
func (m Model) noteView() string {
	st, text := styleAccent, " "+printable(m.note)
	switch {
	case isError(m.note):
		st = styleErr
	case strings.HasPrefix(m.note, "✓"), strings.HasPrefix(m.note, "created"):
		st = styleGood
	}
	lines := strings.Split(lipgloss.NewStyle().Width(max(m.width, 20)).Render(text), "\n")
	room := max(m.height/3, 3)
	if isError(m.note) {
		room-- // for the hint
	}
	if len(lines) > room {
		lines = append(lines[:room-1], truncate(strings.TrimSpace(lines[room-1])+" …", m.width))
	}
	if isError(m.note) {
		lines = append(lines, " esc dismisses this message")
	}
	for i := range lines {
		lines[i] = st.Render(strings.TrimRight(lines[i], " "))
	}
	return strings.Join(lines, "\n")
}

// keyBar lists the keys that work right now; "q quit" is always there.
func (m Model) keyBar() string {
	hint := func(key, label string) string {
		return " " + styleTitle.Render(key) + " " + styleDim.Render(label) + " "
	}
	var hints []string
	if m.manage {
		toggle := "disable"
		if len(m.rows) > 0 && m.rows[m.cursor].peer.Disabled {
			toggle = "enable"
		}
		hints = []string{hint("a", "add"), hint("d", toggle), hint("x", "delete"), hint("c", "QR")}
	}
	hints = append(hints, hint("↑↓", "select"), hint("/", "search"), hint("f", "attention"), hint("s", "sort"))
	if m.helping {
		return hint("↑↓", "scroll") + hint("esc", "close help") + hint("q", "close")
	}
	quit := hint("?", "help") + hint("q", "quit")
	line := ""
	for _, h := range hints {
		if lipgloss.Width(line+h+quit) > m.width {
			break
		}
		line += h
	}
	return line + quit
}

// dialogView is the panel shown instead of the table.
func (m Model) dialogView() string {
	width := min(m.width-2, 74)
	var title string
	var lines []string
	border := colBorder

	mode := m.mode
	if (mode == modeName || mode == modeReview) && len(m.wizardValues) != len(wizardLabels) {
		return ""
	}

	switch mode {
	case modeName:
		title = "Add a device"
		if m.formErr != "" {
			lines = append(lines, styleErr.Render("✕ "+m.formErr), "")
		}
		for i, label := range wizardLabels {
			mark, value := "  ", m.wizardValues[i]
			if i == m.wizardStep {
				mark, value = "› ", m.input+"▏"
			}
			line := mark + pad(label, 17, false) + truncate(value, max(width-23, 8))
			if i == m.wizardStep {
				line = styleBold.Render(line)
			} else {
				line = styleDim.Render(line)
			}
			lines = append(lines, line)
		}
		lines = append(lines, "", wizardHints[m.wizardStep])
		if s := m.suggestion(); s != "" && s != m.input {
			lines = append(lines, styleAccent.Render("Tab to use "+s))
		}
		lines = append(lines, styleDim.Render("enter next · esc back · ctrl+u clear · ctrl+c cancel"))

	case modeReview:
		title = "Check before creating"
		if m.formErr != "" {
			lines = append(lines, styleErr.Render("✕ "+m.formErr), "")
		}
		if o, err := parseWizard(m.wizardValues); err == nil {
			for _, w := range m.warnings(o) {
				lines = append(lines, styleWarn.Render("! "+w))
			}
		}
		for i, label := range wizardLabels {
			value := strings.TrimSpace(m.wizardValues[i])
			if value == "" {
				value = "(not set)"
			}
			lines = append(lines, styleDim.Render(pad(label, 17, false))+value)
		}

	case modeToggle, modeDelete:
		p := m.target.peer
		name := m.target.display()
		switch {
		case m.mode == modeDelete:
			title, border = "Delete "+name, colBad
			lines = []string{"The peer is removed from the server and its client config is erased. The device needs a new setup to connect again.",
				"The client keys cannot be restored. To block the device only for a while, press esc and use d."}
		case p.Disabled:
			title = "Enable " + name
			lines = []string{"The device will be able to connect again."}
		default:
			title = "Disable " + name
			lines = []string{"The device cannot connect until you enable it again. Nothing is erased."}
			if m.target.stat == statOnline {
				lines = append(lines, "", styleWarn.Render("It is online right now."))
			}
		}
		lines = append(lines, "", styleDim.Render("Address "+orDash(printable(strings.Join(p.AllowedIPs, ", ")))))
		if m.carriesSSH(p) {
			border = colBad
			lines = append([]string{styleErr.Render(fmt.Sprintf("This is YOUR connection: your SSH session comes from %s. You will lose access to this server.", m.sshFrom)), ""}, lines...)
		}
		if m.formErr != "" {
			lines = append(lines, "", styleErr.Render(m.formErr))
		}
	}

	// wrap to the box, then cut what the terminal cannot hold
	text := lipgloss.NewStyle().Width(width - 4).Render(strings.Join(lines, "\n"))
	body := strings.Split(text, "\n")
	for i := range body {
		body[i] = " " + body[i]
	}
	height := min(len(body)+2, m.bodyHeight())
	return panel(title, body, width, height, border)
}
