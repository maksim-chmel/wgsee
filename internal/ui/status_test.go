package ui

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestStatusTable(t *testing.T) {
	var b bytes.Buffer
	if err := testModel(120, 30).writeTable(&b); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	for _, want := range []string{"wg0  port 51820  1 online of 3", "NAME", "iphone", "online", "laptop", "idle", "never", "Needs attention:", "has never connected"} {
		if !strings.Contains(out, want) {
			t.Errorf("%q missing:\n%s", want, out)
		}
	}
	if strings.Contains(out, "\x1b") {
		t.Error("a script gets no escape codes")
	}
}

func TestStatusNothingToReport(t *testing.T) {
	m := testModel(120, 30)
	m.snap.Peers = m.snap.Peers[:1]
	m.rebuild()
	var b bytes.Buffer
	if err := m.writeTable(&b); err != nil || !strings.Contains(b.String(), "Nothing needs attention.") {
		t.Fatalf("%v\n%s", err, b.String())
	}
}

func TestStatusJSON(t *testing.T) {
	var b bytes.Buffer
	if err := testModel(120, 30).writeJSON(&b); err != nil {
		t.Fatal(err)
	}
	var got jsonStatus
	if err := json.Unmarshal(b.Bytes(), &got); err != nil {
		t.Fatalf("%v\n%s", err, b.String())
	}
	if got.Interface != "wg0" || got.Total != 3 || got.Online != 1 || len(got.Peers) != 3 || len(got.Attention) == 0 {
		t.Fatalf("%+v", got)
	}
	by := map[string]jsonPeer{}
	for _, p := range got.Peers {
		by[p.Name] = p
	}
	if p := by["iphone"]; p.Status != "online" || p.LastHandshake == nil || *p.HandshakeAgeSec < 0 {
		t.Errorf("%+v", p)
	}
	for _, p := range got.Peers {
		if p.Status == "never" && (p.LastHandshake != nil || p.HandshakeAgeSec != nil) {
			t.Errorf("a peer that never connected has no handshake: %+v", p)
		}
	}
	if !strings.Contains(b.String(), `"last_handshake": null`) {
		t.Error("null, not a missing field, for a peer that never connected")
	}
	// empty lists are lists, not null
	m := testModel(120, 30)
	m.snap.Peers = nil
	m.rebuild()
	b.Reset()
	_ = m.writeJSON(&b)
	if !strings.Contains(b.String(), `"peers": []`) || !strings.Contains(b.String(), `"attention": []`) {
		t.Errorf("%s", b.String())
	}
}
