package ui

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/maksim-chmel/wgtui/internal/wg"
)

func fits(t *testing.T, what string, m Model) {
	t.Helper()
	out := m.View()
	if lipgloss.Width(out) > m.width || lipgloss.Height(out) > m.height {
		t.Fatalf("%s at %dx%d is %dx%d:\n%s", what, m.width, m.height, lipgloss.Width(out), lipgloss.Height(out), out)
	}
}

// Every screen must fit every size the program accepts, with the awkward
// content that real systems produce: long names, many peers, long errors.
func TestEveryScreenFitsEverySize(t *testing.T) {
	long := errors.New("restore: " + strings.Repeat("peer files are staged at /config/peer_x.wgtui-delete-pending ", 4))
	c := newManaged(t) // one real directory; the screens only read from it
	for i := 0; i < 40; i++ {
		c.m.snap.Peers = append(c.m.snap.Peers, wg.Peer{PublicKey: fmt.Sprintf("key%02d", i), Handshake: time.Now(), AllowedIPs: []string{"10.13.13.9/32"}})
	}
	c.m.names["key05"] = strings.Repeat("长い名前", 8)
	// the limits of the program and the sizes on either side of each switch
	for _, w := range []int{minWidth, minWidth + 1, wideFrom - 1, wideFrom, 100, 160} {
		for _, h := range []int{minHeight, minHeight + 1, 24, 40} {
			base := func() Model {
				m := c.m
				m.width, m.height = w, h
				m.rebuild()
				m.moveTo(len(m.rows) - 1)
				return m
			}
			fits(t, "list", base())
			for _, k := range []string{"a", "d", "x"} {
				fits(t, "dialog "+k, mustPress(base(), k))
			}
			m := base()
			m.note = "✕ " + long.Error()
			fits(t, "long error", m)
			m.cfgErr, m.err, m.Warning = long, long, strings.Repeat("w", 200)
			fits(t, "all banners", m)
			if !strings.Contains(m.View(), "esc dismisses") {
				t.Fatalf("%dx%d: the way out of an error is not shown", w, h)
			}
		}
	}
}

func TestTerminalEscapesInNamesAreNeutralised(t *testing.T) {
	m := testModel(100, 24)
	m.names["keyAAAAAAAAAAAA"] = "evil\x1b]0;pwned\x07\x1b[2J\u202e"
	m.snap.Peers[0].AllowedIPs = []string{"10.0.0.2/32\x1b[31m"}
	m.snap.Peers[0].PublicKey = "keyAAAAAAAAAAAA"
	m.note = "✕ open /config/peer_\x1b[2Jx: denied"
	m.rebuild()
	out := m.View()
	for _, bad := range []string{"\x07", "\x1b]", "\x1b[2J", "\x1b[31m", "\u202e"} {
		if strings.Contains(out, bad) {
			t.Fatalf("output contains %q", bad)
		}
	}
}
