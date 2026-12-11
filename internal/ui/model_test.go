package ui

import (
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/maksim-chmel/wgtui/internal/conf"
	"github.com/maksim-chmel/wgtui/internal/wg"
)

func testModel(width, height int) Model {
	now := time.Now()
	m := New(nil, "wg0", "", "")
	m.width, m.height, m.ready = width, height, true
	m.names = map[string]string{"keyAAAAAAAAAAAA": "iphone", "keyBBBBBBBBBBBB": "laptop"}
	m.snap = wg.Snapshot{
		Name: "wg0", PublicKey: "serverKEYserverKEY", ListenPort: 51820, At: now,
		Peers: []wg.Peer{
			{PublicKey: "keyAAAAAAAAAAAA", Endpoint: "84.160.215.125:1030", AllowedIPs: []string{"10.13.13.2/32"},
				Keepalive: 25 * time.Second, Handshake: now.Add(-105 * time.Second), RX: 337_000_000, TX: 5_500_000_000},
			{PublicKey: "keyBBBBBBBBBBBB", Endpoint: "80.187.67.96:23396", Handshake: now.Add(-19 * time.Hour), RX: 1_400_000_000, TX: 5_700_000_000},
			{PublicKey: "keyCCCCCCCCCCCC"},
		},
	}
	m.rebuild()
	return m
}

// key builds the message Bubble Tea would deliver for a key name.
func key(s string) tea.KeyMsg {
	special := map[string]tea.KeyType{
		"up": tea.KeyUp, "down": tea.KeyDown, "pgup": tea.KeyPgUp, "pgdown": tea.KeyPgDown,
		"home": tea.KeyHome, "end": tea.KeyEnd, "enter": tea.KeyEnter, "esc": tea.KeyEsc,
		"backspace": tea.KeyBackspace, "ctrl+c": tea.KeyCtrlC, "space": tea.KeySpace,
	}
	if t, ok := special[s]; ok {
		return tea.KeyMsg{Type: t}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

// press feeds keys to the model and returns the model and the last command.
func press(m Model, keys ...string) (Model, tea.Cmd) {
	var cmd tea.Cmd
	for _, k := range keys {
		var next tea.Model
		next, cmd = m.Update(key(k))
		m = next.(Model)
	}
	return m, cmd
}

func isQuit(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	_, ok := cmd().(tea.QuitMsg)
	return ok
}

// ---- rendering -------------------------------------------------------------

func TestViewRenders(t *testing.T) {
	for _, w := range []int{50, 80, 120} {
		out := testModel(w, 30).View()
		for _, want := range []string{"iphone", "laptop", "Allowed IPs", "Peers 1/3", "quit"} {
			if !strings.Contains(out, want) {
				t.Fatalf("width %d: %q missing:\n%s", w, want, out)
			}
		}
	}
}

func TestViewNeverExceedsTheTerminal(t *testing.T) {
	for w := minWidth; w <= 140; w += 4 {
		for h := minHeight; h <= 40; h += 3 {
			m := testModel(w, h)
			m.Warning = strings.Repeat("warning ", 20)
			m.err = fmt.Errorf("some error")
			if out := m.View(); lipgloss.Height(out) > h || lipgloss.Width(out) > w || !strings.Contains(out, "quit") {
				t.Fatalf("%dx%d:\n%s", w, h, out)
			}
		}
	}
}

func TestKeysDoNothingWhenTheWindowIsTooSmall(t *testing.T) {
	m := testModel(30, 10)
	m.manage = true
	for _, k := range []string{"a", "d", "x"} {
		if got, _ := press(m, k); got.mode != modeList {
			t.Fatalf("%s opened a dialog nobody can read", k)
		}
	}
	if !strings.Contains(m.View(), "Make the window") {
		t.Fatal("no explanation")
	}
}

func TestNoLineIsWiderThanTheTerminal(t *testing.T) {
	for w := 10; w <= 140; w += 3 {
		for _, variant := range []string{"list", "detail", "error", "prompt", "note"} {
			m := testModel(w, 30)
			switch variant {
			case "detail":
				m.moveTo(2)
			case "error":
				m.err = fmt.Errorf("netlink: some long error message that will not fit into a narrow terminal at all")
			case "prompt":
				m.mode, m.input = modeName, strings.Repeat("x", 30)
			case "note":
				m.note = strings.Repeat("note ", 40)
			}
			for i, line := range strings.Split(m.View(), "\n") {
				if lw := lipgloss.Width(line); lw > w {
					t.Fatalf("width %d, %s, line %d is %d wide: %q", w, variant, i, lw, line)
				}
			}
		}
	}
}

func TestViewBeforeFirstSizeMessage(t *testing.T) {
	if got := New(nil, "wg0", "", "").View(); got != "loading…" {
		t.Fatalf("got %q", got)
	}
}

func TestViewEmptyAndError(t *testing.T) {
	m := New(nil, "wg9", "", "")
	m.width, m.height, m.ready = 100, 20, true
	if out := m.View(); !strings.Contains(out, "No peers on wg9") {
		t.Fatalf("empty list:\n%s", out)
	}
	m.err = fmt.Errorf("operation not permitted")
	if out := m.View(); !strings.Contains(out, "operation not permitted") {
		t.Fatalf("error not shown:\n%s", out)
	}
}

func TestServerPanel(t *testing.T) {
	m := testModel(120, 24)
	h := strings.Join(m.serverLines(40), "\n")
	for _, want := range []string{"wg0", "51820", "serverKE", "1 online", "of 3"} {
		if !strings.Contains(h, want) {
			t.Errorf("server panel lacks %q:\n%s", want, h)
		}
	}
	m.source = "docker: wireguard"
	if h = strings.Join(m.serverLines(40), "\n"); !strings.Contains(h, "docker: wireguard") {
		t.Errorf("container missing:\n%s", h)
	}
}

func TestFooter(t *testing.T) {
	m := testModel(100, 24)
	if f := m.footerView(); !strings.Contains(f, "q quit") || !strings.Contains(f, "select") {
		t.Fatalf("help: %q", f)
	}
	m.note = "hello"
	if f := m.footerView(); !strings.Contains(f, "hello") {
		t.Fatalf("note: %q", f)
	}
	m.mode = modeDelete
	if f := m.footerView(); !strings.Contains(f, "DELETE") {
		t.Fatalf("prompt wins over note: %q", f)
	}
}

func TestListMarks(t *testing.T) {
	m := testModel(120, 24)
	got := map[string]string{}
	for _, r := range m.rows {
		dot, _ := mark(r)
		got[r.peer.PublicKey] = dot + " " + m.age(r)
	}
	if got["keyAAAAAAAAAAAA"] != "● 1m 45s" || got["keyCCCCCCCCCCCC"] != "○ never" {
		t.Fatalf("%v", got)
	}
	off := row{peer: wg.Peer{Disabled: true}}
	if dot, _ := mark(off); dot != "⊘" || m.age(off) != "off" {
		t.Fatal("disabled peer")
	}
}

// ---- state ------------------------------------------------------------------

func TestStatusThresholds(t *testing.T) {
	now := time.Now()
	m := testModel(100, 24)
	m.snap.At = now
	m.snap.Peers = []wg.Peer{
		{PublicKey: "k1", Handshake: now.Add(-179 * time.Second)},
		{PublicKey: "k2", Handshake: now.Add(-181 * time.Second)},
		{PublicKey: "k3"},
	}
	m.rebuild()
	got := map[string]status{}
	for _, r := range m.rows {
		got[r.peer.PublicKey] = r.stat
	}
	if got["k1"] != statOnline || got["k2"] != statStale || got["k3"] != statNever {
		t.Fatalf("%v", got)
	}
}

func TestRowsAreOrderedByName(t *testing.T) {
	m := testModel(100, 24)
	for i := 1; i < len(m.rows); i++ {
		if strings.ToLower(m.rows[i-1].display()) > strings.ToLower(m.rows[i].display()) {
			t.Fatalf("not sorted: %q before %q", m.rows[i-1].display(), m.rows[i].display())
		}
	}
}

func TestSelectionFollowsAPeerWhenOthersAppear(t *testing.T) {
	m := testModel(100, 24)
	m.moveTo(1)
	sel := m.sel
	m.snap.Peers = append(m.snap.Peers, wg.Peer{PublicKey: "aaaNEW", Handshake: time.Now()})
	m.rebuild() // the new peer sorts above
	if m.rows[m.cursor].peer.PublicKey != sel {
		t.Fatal("selection jumped when a peer was added")
	}
}

func TestSelectionSurvivesTheSelectedPeerDisappearing(t *testing.T) {
	m := testModel(100, 24)
	m.moveTo(2)
	m.snap.Peers = m.snap.Peers[:1]
	m.rebuild()
	if m.cursor != 0 || len(m.rows) != 1 {
		t.Fatalf("cursor %d rows %d", m.cursor, len(m.rows))
	}
	m.snap.Peers = nil
	m.rebuild()
	if m.cursor != 0 || m.offset != 0 {
		t.Fatal("empty list must reset the cursor")
	}
	_ = m.View() // must not panic
}

func TestMergeConfig(t *testing.T) {
	live := []wg.Peer{{PublicKey: "A"}, {PublicKey: "B"}}
	cfg := []conf.Peer{
		{Key: "B", Disabled: true},                                      // also live: must not appear twice
		{Key: "C", Disabled: true, AllowedIPs: []string{"10.0.0.9/32"}}, // really disabled
		{Key: "D"},                 // enabled in the config: nothing to add
		{Key: "C", Disabled: true}, // listed twice in the file
		{Key: "", Disabled: true},  // broken block
	}
	got := mergeConfig(live, cfg)
	if len(got) != 3 {
		t.Fatalf("got %+v", got)
	}
	last := got[2]
	if last.PublicKey != "C" || !last.Disabled || last.AllowedIPs[0] != "10.0.0.9/32" {
		t.Fatalf("disabled peer: %+v", last)
	}
	if got[1].Disabled {
		t.Fatal("a live peer was marked disabled")
	}
	if got := mergeConfig(nil, nil); len(got) != 0 {
		t.Fatal("nil in, something out")
	}
}

// ---- messages and navigation ---------------------------------------------------

func TestUpdateMessages(t *testing.T) {
	m := New(nil, "wg0", "", "")
	next, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = next.(Model)
	if !m.ready || m.width != 100 || m.height != 30 {
		t.Fatal("size not stored")
	}

	snap := wg.Snapshot{Name: "wg0", At: time.Now(), Peers: []wg.Peer{{PublicKey: "k1"}}}
	next, _ = m.Update(snapMsg{snap: snap, names: map[string]string{"k1": "phone"}})
	m = next.(Model)
	if len(m.rows) != 1 || m.rows[0].name != "phone" || m.err != nil {
		t.Fatalf("snapshot not applied: %+v", m.rows)
	}

	// an error keeps the old rows on screen and shows the error
	next, _ = m.Update(snapMsg{err: fmt.Errorf("gone")})
	m = next.(Model)
	if m.err == nil || len(m.rows) != 1 || !strings.Contains(m.View(), "gone") {
		t.Fatal("error handling")
	}
	next, _ = m.Update(snapMsg{snap: snap, names: map[string]string{}})
	if next.(Model).err != nil {
		t.Fatal("error not cleared by the next good snapshot")
	}

	_, cmd := m.Update(tickMsg(time.Now()))
	if cmd == nil {
		t.Fatal("tick must schedule the next refresh")
	}
}

func TestNavigationKeys(t *testing.T) {
	m := testModel(100, 18)
	for i := 0; i < 20; i++ {
		m.snap.Peers = append(m.snap.Peers, wg.Peer{PublicKey: fmt.Sprintf("key%02d", i)})
	}
	m.rebuild()
	n := len(m.rows)

	m, _ = press(m, "j")
	if m.cursor != 1 {
		t.Fatalf("j: %d", m.cursor)
	}
	m, _ = press(m, "down", "down")
	if m.cursor != 3 {
		t.Fatalf("down: %d", m.cursor)
	}
	m, _ = press(m, "k", "up")
	if m.cursor != 1 {
		t.Fatalf("up: %d", m.cursor)
	}
	m, _ = press(m, "up", "up", "up")
	if m.cursor != 0 {
		t.Fatalf("must stop at the top: %d", m.cursor)
	}
	m, _ = press(m, "G")
	if m.cursor != n-1 {
		t.Fatalf("G: %d", m.cursor)
	}
	m, _ = press(m, "down")
	if m.cursor != n-1 {
		t.Fatal("must stop at the bottom")
	}
	if m.cursor < m.offset || m.cursor >= m.offset+m.visibleRows() {
		t.Fatalf("cursor %d outside the window %d+%d", m.cursor, m.offset, m.visibleRows())
	}
	m, _ = press(m, "g")
	if m.cursor != 0 || m.offset != 0 {
		t.Fatalf("g: %d/%d", m.cursor, m.offset)
	}
	m, _ = press(m, "pgdown")
	if m.cursor != m.visibleRows() {
		t.Fatalf("pgdown: %d (page %d)", m.cursor, m.visibleRows())
	}
	m, _ = press(m, "pgup")
	if m.cursor != 0 {
		t.Fatalf("pgup: %d", m.cursor)
	}
	m, _ = press(m, "end")
	if m.cursor != n-1 {
		t.Fatalf("end: %d", m.cursor)
	}
	m, _ = press(m, "home")
	if m.cursor != 0 {
		t.Fatalf("home: %d", m.cursor)
	}
	if m.sel != m.rows[0].peer.PublicKey {
		t.Fatal("sel does not follow the cursor")
	}
}

func TestBannersTakeRoomFromTheList(t *testing.T) {
	m := testModel(100, 24)
	plain := m.visibleRows()
	m.err = fmt.Errorf("x")
	if m.visibleRows() != plain-1 {
		t.Fatalf("the error line must be reserved: %d vs %d", m.visibleRows(), plain)
	}
}

func TestQuit(t *testing.T) {
	for _, k := range []string{"q", "ctrl+c"} {
		if _, cmd := press(testModel(100, 24), k); !isQuit(cmd) {
			t.Errorf("%s does not quit", k)
		}
	}
	if _, cmd := press(testModel(100, 24), "j"); isQuit(cmd) {
		t.Error("j quits")
	}
}

func TestKeyClearsTheNote(t *testing.T) {
	m := testModel(100, 24)
	m.note = "old"
	m, _ = press(m, "j")
	if m.note != "" {
		t.Fatal("note stays after a key press")
	}
}

func TestMonitorDoesNotEnableManagementActions(t *testing.T) {
	m := New(nil, "wg0", "", "")
	next, cmd, handled := m.manageKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'a'}})
	if handled || cmd != nil || next.mode != modeList || next.manage {
		t.Fatalf("monitor unexpectedly handled management input: handled=%v mode=%v", handled, next.mode)
	}
}

func TestDescribeKernelErrors(t *testing.T) {
	if describe("wg0", nil) != nil {
		t.Fatal("nil must stay nil")
	}
	for err, want := range map[error]string{
		fs.ErrNotExist:        "interface wg0 not found",
		fs.ErrPermission:      "permission denied",
		errors.New("netlink"): "wg0: netlink",
	} {
		if got := describe("wg0", err); got == nil || !strings.Contains(got.Error(), want) {
			t.Errorf("%v: got %v, want %q", err, got, want)
		}
	}
}
