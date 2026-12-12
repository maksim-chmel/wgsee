package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHelpOpensAndCloses(t *testing.T) {
	for _, open := range []string{"?", "h"} {
		m := testModel(120, 40)
		m, _ = press(m, open)
		out := m.View()
		for _, want := range []string{"Help", "Keys", "Peer status", "Panels", "handshake less than 3 minutes", "--manage"} {
			if !strings.Contains(out, want) {
				t.Errorf("%s: %q missing:\n%s", open, want, out)
			}
		}
		for _, closer := range []string{"esc", "?", "h", "q", "enter"} {
			c, cmd := press(m, closer)
			if c.helping || isQuit(cmd) || !strings.Contains(c.View(), "Peers") {
				t.Errorf("%s then %s: still open or quit", open, closer)
			}
		}
	}
}

func TestHelpTextFollowsTheMode(t *testing.T) {
	m := testModel(120, 60)
	m, _ = press(m, "?")
	if out := m.View(); !strings.Contains(out, "Read-only") || strings.Contains(out, "delete the selected peer") {
		t.Errorf("the overview must say it is read-only and list no management keys:\n%s", out)
	}
	m = testModel(120, 60)
	m.manage = true
	m, _ = press(m, "?")
	if out := m.View(); !strings.Contains(out, "delete the selected peer") || strings.Contains(out, "Read-only") {
		t.Errorf("manage mode lists its keys:\n%s", out)
	}
}

// While the help is open no key reaches the list: not even in manage mode.
func TestHelpIgnoresEveryOtherKey(t *testing.T) {
	m := testModel(120, 40)
	m.manage = true
	m, _ = press(m, "?")
	before := m.cursor
	for _, k := range []string{"a", "d", "x", "c", "y", "f", "s", "/", "tab", "z"} {
		next, cmd := press(m, k)
		if !next.helping || next.mode != modeList || next.searching || next.cursor != before || next.sortBy != m.sortBy || cmd != nil && isQuit(cmd) {
			t.Fatalf("%q reached the list behind the help", k)
		}
	}
	_, cmd := press(m, "ctrl+c")
	if !isQuit(cmd) {
		t.Error("ctrl+c always quits")
	}
}

func TestHelpDoesNotOpenWhereTypingIsExpected(t *testing.T) {
	m := testModel(120, 40)
	m, _ = press(m, "/", "?", "h")
	if m.helping || m.filter != "?h" {
		t.Errorf("the search box got %q, helping=%v", m.filter, m.helping)
	}
	m = testModel(120, 40)
	m.manage = true
	m.mode, m.wizardValues = modeName, make([]string, len(wizardLabels))
	m, _ = press(m, "h", "?")
	if m.helping || m.input != "h?" {
		t.Error("the add wizard must not open the help")
	}
}

func TestHelpFitsAndScrolls(t *testing.T) {
	sizes := [][2]int{{120, 40}, {80, 24}, {60, 16}, {minWidth, minHeight}}
	for _, s := range sizes {
		m := testModel(s[0], s[1])
		m, _ = press(m, "?")
		out := m.View()
		if got := strings.Count(out, "\n") + 1; got > s[1] {
			t.Errorf("%dx%d: %d lines", s[0], s[1], got)
		}
		for _, l := range strings.Split(out, "\n") {
			if w := lipglossWidth(l); w > s[0] {
				t.Errorf("%dx%d: %d cells wide: %q", s[0], s[1], w, l)
			}
		}
	}
	m := testModel(minWidth, minHeight)
	m, _ = press(m, "?")
	first := m.View()
	m, _ = press(m, "pgdown")
	if m.View() == first {
		t.Error("a small window must be able to scroll the help")
	}
	m, _ = press(m, "end")
	if last := m.View(); !strings.Contains(last, "(or --json)") {
		t.Errorf("the end of the help is unreachable:\n%s", last)
	}
	m, _ = press(m, "home")
	if m.View() != first {
		t.Error("home goes back to the top")
	}
	m, _ = press(m, "up", "up")
	if m.helpTop != 0 {
		t.Error("cannot scroll above the top")
	}
}

func TestKeyBarOffersHelp(t *testing.T) {
	m := testModel(120, 40)
	if !strings.Contains(m.keyBar(), "? help") {
		t.Fatal(m.keyBar())
	}
	narrow := testModel(minWidth, 30).keyBar()
	if !strings.Contains(narrow, "help") || !strings.Contains(narrow, "quit") {
		t.Errorf("help and quit stay at any width: %q", narrow)
	}
}

// Every key the help lists must really exist, and the other way round.
func TestHelpMatchesTheKeys(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("model.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{`"/"`, `"s"`, `"?"`, `"h"`, `"q"`, `"pgup"`, `"G"`} {
		if !strings.Contains(string(src), k) {
			t.Errorf("model.go does not handle %s, but the help lists it", k)
		}
	}
	text := strings.Join(testModel(120, 80).helpLines(100), "\n")
	for _, k := range []string{"PgUp PgDn", "g  G", "search", "order"} {
		if !strings.Contains(text, k) {
			t.Errorf("%q missing from the help", k)
		}
	}
}

func TestHelpNeverSplitsAFlag(t *testing.T) {
	for w := 20; w <= 120; w++ {
		for _, l := range wrapWords("start it again with --manage (or -m) and --status --json please", w) {
			if strings.HasSuffix(l, "-") || strings.HasPrefix(l, "manage") || strings.HasPrefix(l, "status") || strings.HasPrefix(l, "json") {
				t.Fatalf("width %d split a flag: %q", w, l)
			}
			if lipglossWidth(l) > w && !strings.Contains(l, " ") == false {
				t.Fatalf("width %d: %q is too wide", w, l)
			}
		}
	}
}
