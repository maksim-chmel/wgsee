package ui

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/see-tools/wgsee/internal/wg"
)

// snapshotTree describes every file under dir: name, mode, size, time, content.
func snapshotTree(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		body := ""
		if info.Mode().IsRegular() {
			b, _ := os.ReadFile(p)
			body = string(b)
		}
		out[p] = fmt.Sprintf("%v %d %d %q", info.Mode(), info.Size(), info.ModTime().UnixNano(), body)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// The README promises that without --manage nothing is written. Every key is
// pressed, in every dialog state a key could open, and the files must not move.
func TestOverviewNeverWritesAnything(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "wg_confs"), 0o755)
	os.MkdirAll(filepath.Join(dir, "peer_iphone"), 0o700)
	os.WriteFile(filepath.Join(dir, "wg_confs", "wg0.conf"), []byte("[Interface]\nAddress = 10.13.13.1\nPrivateKey = x\n\n[Peer]\n# peer_iphone\nPublicKey = keyAAAAAAAAAAAA\nAllowedIPs = 10.13.13.2/32\n"), 0o600)
	os.WriteFile(filepath.Join(dir, "peer_iphone", "peer_iphone.conf"), []byte("secret"), 0o600)
	before := snapshotTree(t, dir)

	m := testModel(120, 40)
	m.store.Dir = dir
	keys := []string{"?", "h", "pgdown", "esc", "a", "d", "x", "c", "y", "n", "enter", "esc", "D", "e", "r", "y", "Y", "delete", "f", "s", "/", "i", "enter", "esc", "down", "up", "q"}
	for round := 0; round < 3; round++ {
		for _, k := range keys {
			next, cmd := m.Update(key(k))
			m = next.(Model)
			if cmd != nil && k != "q" {
				if msg := cmd(); msg != nil {
					next, _ = m.Update(msg)
					m = next.(Model)
				}
			}
		}
	}
	if m.manage {
		t.Fatal("the model must not switch to manage mode by itself")
	}
	after := snapshotTree(t, dir)
	if len(before) != len(after) {
		t.Fatalf("files appeared or vanished:\n%v\n%v", before, after)
	}
	for p, v := range before {
		if after[p] != v {
			t.Errorf("%s changed:\n%s\n%s", p, v, after[p])
		}
	}
	if m.wizardStep != 0 || m.confirmWord != "" {
		t.Error("a management dialog opened in the overview")
	}
}

func manyPeers(n int) Model {
	m := testModel(160, 50)
	now := time.Now()
	m.snap.Peers = nil
	for i := 0; i < n; i++ {
		p := wg.Peer{PublicKey: fmt.Sprintf("key%07d=xxxxxxxxxxxxxxxxxxxxxxxxxxxx", i), AllowedIPs: []string{fmt.Sprintf("10.%d.%d.%d/32", i/65000, i/250%250, i%250+1)},
			RX: int64(i) * 1000, TX: int64(i) * 3000}
		switch i % 4 {
		case 0:
			p.Handshake = now.Add(-time.Minute)
		case 1:
			p.Handshake = now.Add(-10 * 24 * time.Hour)
		}
		m.snap.Peers = append(m.snap.Peers, p)
	}
	m.rebuild()
	return m
}

func TestThousandPeers(t *testing.T) {
	m := manyPeers(1000)
	start := time.Now()
	out := m.View()
	d := time.Since(start)
	t.Logf("View with 1000 peers: %v", d)
	if lines := strings.Count(out, "\n") + 1; lines > m.height {
		t.Fatalf("%d lines in a %d-row window", lines, m.height)
	}
	if got := m.attentionLines(50, 6); len(got) != 6 {
		t.Fatalf("attention must stay bounded: %d lines", len(got))
	}
	if got := m.trafficLines(50, 5); len(got) != 5 {
		t.Fatalf("most traffic must stay bounded: %d lines", len(got))
	}
	if d > 500*time.Millisecond {
		t.Errorf("a redraw takes %v", d)
	}
	for i := 0; i < 5; i++ { // scrolling and sampling keep working
		m, _ = press(m, "pgdown", "end", "home", "s")
		m.applySnapshot(snapMsg{snap: m.snap, names: m.names})
	}
	start = time.Now()
	m.applySnapshot(snapMsg{snap: m.snap, names: m.names})
	t.Logf("sample with 1000 peers: %v", time.Since(start))
}
