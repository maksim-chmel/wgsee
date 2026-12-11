package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

func pickKeys(p picker, keys ...string) picker {
	for _, k := range keys {
		var msg tea.KeyMsg
		switch k {
		case "up":
			msg = tea.KeyMsg{Type: tea.KeyUp}
		case "down":
			msg = tea.KeyMsg{Type: tea.KeyDown}
		case "enter":
			msg = tea.KeyMsg{Type: tea.KeyEnter}
		case "esc":
			msg = tea.KeyMsg{Type: tea.KeyEsc}
		default:
			msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		}
		m, _ := p.Update(msg)
		p = m.(picker)
	}
	return p
}

func newPicker(n, w, h int) picker {
	var cs []Choice
	for i := 0; i < n; i++ {
		cs = append(cs, Choice{Title: "c" + string(rune('a'+i)), Detail: "PID 1"})
	}
	p := picker{title: "Select", choices: cs, chosen: -1}
	m, _ := p.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return m.(picker)
}

func TestPickerChoosesOnlyOnEnter(t *testing.T) {
	p := newPicker(3, 80, 24)
	if p = pickKeys(p, "down", "down", "down", "up"); p.cursor != 1 || p.chosen != -1 {
		t.Fatalf("cursor %d chosen %d", p.cursor, p.chosen)
	}
	if p = pickKeys(p, "enter"); p.chosen != 1 {
		t.Fatalf("chosen %d", p.chosen)
	}
	if p = pickKeys(newPicker(1, 80, 24), "enter"); p.chosen != 0 {
		t.Fatal("a single entry is still chosen with Enter")
	}
}

func TestPickerCancelChoosesNothing(t *testing.T) {
	for _, k := range []string{"q", "esc"} {
		if p := pickKeys(newPicker(3, 80, 24), "down", k); p.chosen != -1 {
			t.Errorf("%s chose %d", k, p.chosen)
		}
	}
}

func TestPickerKeepsCursorVisibleAndFitsTheWindow(t *testing.T) {
	p := newPicker(20, 80, 14)
	rows := p.rows()
	for i := 0; i < 25; i++ {
		p = pickKeys(p, "down")
		if p.cursor < p.top || p.cursor >= p.top+rows {
			t.Fatalf("cursor %d outside %d..%d", p.cursor, p.top, p.top+rows)
		}
	}
	p = pickKeys(p, "g")
	if p.cursor != 0 || p.top != 0 {
		t.Fatalf("home: %d %d", p.cursor, p.top)
	}
	for _, size := range [][2]int{{80, 24}, {44, 18}, {30, 10}, {29, 9}, {200, 60}} {
		v := newPicker(20, size[0], size[1]).View()
		lines := strings.Split(v, "\n")
		if len(lines) > size[1] {
			t.Errorf("%v: %d lines", size, len(lines))
		}
		for _, l := range lines {
			if w := lipgloss.Width(l); w > size[0] {
				t.Errorf("%v: line %d cells wide", size, w)
			}
		}
	}
}

func TestPickerShowsNamesSafely(t *testing.T) {
	p := newPicker(1, 80, 24)
	p.choices[0].Title = "wg\x1b[2Jevil"
	if v := p.View(); strings.Contains(v, "\x1b[2J") {
		t.Fatal("control sequence from a container name reached the screen")
	}
}
