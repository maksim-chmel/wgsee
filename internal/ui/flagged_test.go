package ui

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/see-tools/wgsee/internal/wg"
)

// withSilentPeer adds a peer that has been silent for 8 days: a warning.
func withSilentPeer(m Model) Model {
	m.snap.Peers = append(m.snap.Peers, wg.Peer{PublicKey: "keyDDDDDDDDDDDD", Handshake: m.snap.At.Add(-8 * 24 * time.Hour)})
	m.names["keyDDDDDDDDDDDD"] = "tablet"
	m.rebuild()
	return m
}

func rowNames(m Model) []string {
	var out []string
	for _, r := range m.rows {
		out = append(out, r.display())
	}
	return out
}

func TestFlaggedKeyShowsOnlyPeersThatNeedAttention(t *testing.T) {
	m := withSilentPeer(testModel(120, 40))
	if len(m.rows) != 4 {
		t.Fatalf("rows = %v", rowNames(m))
	}
	m, _ = press(m, "f")
	// "laptop" is idle for 19 hours: not worth a line. "never" and "tablet" have a line.
	got := strings.Join(rowNames(m), " ")
	if len(m.rows) != 2 || strings.Contains(got, "iphone") || strings.Contains(got, "laptop") || !strings.Contains(got, "tablet") {
		t.Fatalf("only the peers with a line of their own: %s", got)
	}
	if !strings.Contains(m.View(), "needs attention") {
		t.Error("the list must say that it is filtered")
	}
	// together with the search
	m, _ = press(m, "/", "t", "a", "b", "enter")
	if got := rowNames(m); len(got) != 1 || got[0] != "tablet" {
		t.Fatalf("search inside the filter: %v", got)
	}
	// Esc clears both
	m, _ = press(m, "esc")
	if m.flagged || m.filter != "" || len(m.rows) != 4 {
		t.Fatalf("esc must clear the filter and the search: %v", rowNames(m))
	}
	m, _ = press(m, "f", "f")
	if len(m.rows) != 4 {
		t.Fatal("f toggles")
	}
}

func TestFlaggedKeyWhenAllIsWell(t *testing.T) {
	m := testModel(120, 40)
	m.snap.Peers = m.snap.Peers[:2] // iphone and laptop: nothing to say about them
	m.rebuild()
	m, _ = press(m, "f")
	if len(m.rows) != 0 || !strings.Contains(m.View(), "no peer needs attention") {
		t.Fatalf("an empty filter must say why:\n%s", m.View())
	}
	m.rebuild() // a new reading keeps the filter
	if !m.flagged {
		t.Fatal("a reload must keep the filter")
	}
}

// In manage mode f must not get in the way of the manager's own keys.
func TestFlaggedKeyAndManageKeys(t *testing.T) {
	c := newManaged(t)
	m, _ := press(c.m, "f")
	if !m.flagged || m.mode != modeList {
		t.Fatal("f works in manage mode too and opens no dialog")
	}
	m, _ = press(m, "f", "a")
	if m.mode == modeList {
		t.Fatal("a still starts the add wizard in manage mode")
	}
}

func TestCheckCountsWarningsNotNotes(t *testing.T) {
	m := testModel(120, 40) // a peer that never connected is a note, not a warning
	if n := m.attentionWarnings(); n != 0 {
		t.Fatalf("notes are not warnings: %d", n)
	}
	m = withSilentPeer(m)
	if n := m.attentionWarnings(); n != 1 {
		t.Fatalf("a peer silent for 8 days is one warning: %d", n)
	}
	var b bytes.Buffer
	if err := m.writeTable(&b); err != nil || !strings.Contains(b.String(), "tablet: no handshake for") {
		t.Fatalf("%v\n%s", err, b.String())
	}
}
