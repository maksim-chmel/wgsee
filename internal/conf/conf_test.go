package conf

import (
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func parse(src string) *File {
	return &File{lines: strings.Split(src, "\n"), orig: []byte(src + "\n")}
}

const sample = `[Interface]
Address = 10.13.13.1
ListenPort = 51820
PrivateKey = SERVERPRIV=

[Peer]
# peer_phone
PublicKey = A=
PresharedKey = PSKA=
AllowedIPs = 10.13.13.2/32

[Peer]
# peer_laptop
PublicKey = B=
AllowedIPs = 10.13.13.3/32, 192.168.1.0/24 # office`

func TestPeersParsing(t *testing.T) {
	got := parse(sample).Peers()
	if len(got) != 2 {
		t.Fatalf("want 2 peers, got %d", len(got))
	}
	a, b := got[0], got[1]
	if a.Key != "A=" || a.PSK != "PSKA=" || a.Name != "peer_phone" || a.Disabled {
		t.Fatalf("peer A: %+v", a)
	}
	if want := []string{"10.13.13.2/32"}; !reflect.DeepEqual(a.AllowedIPs, want) {
		t.Fatalf("A ips: %v", a.AllowedIPs)
	}
	if b.Key != "B=" || b.Name != "peer_laptop" {
		t.Fatalf("peer B: %+v", b)
	}
	if want := []string{"10.13.13.3/32", "192.168.1.0/24"}; !reflect.DeepEqual(b.AllowedIPs, want) {
		t.Fatalf("inline comment or list not handled: %v", b.AllowedIPs)
	}
}

func TestPeersParsingIsLenient(t *testing.T) {
	src := "[interface]\nAddress=10.0.0.1/24\n\n  [PEER]  \n\tpublickey=K=\n\tALLOWEDIPS = 10.0.0.2\n\tAllowedIPs = 10.0.0.3/32\n# note = not a name\n# real name"
	ps := parse(src).Peers()
	if len(ps) != 1 {
		t.Fatalf("got %d peers", len(ps))
	}
	p := ps[0]
	if p.Key != "K=" {
		t.Fatalf("case-insensitive key: %+v", p)
	}
	if want := []string{"10.0.0.2", "10.0.0.3/32"}; !reflect.DeepEqual(p.AllowedIPs, want) {
		t.Fatalf("repeated AllowedIPs lines: %v", p.AllowedIPs)
	}
	if p.Name != "real name" {
		t.Fatalf("a comment containing '=' must not become the name: %q", p.Name)
	}
}

func TestNoPeers(t *testing.T) {
	if n := len(parse("[Interface]\nAddress = 10.0.0.1").Peers()); n != 0 {
		t.Fatalf("got %d peers", n)
	}
	if n := len(parse("").Peers()); n != 0 {
		t.Fatalf("empty file: %d peers", n)
	}
}

func TestFind(t *testing.T) {
	f := parse(sample)
	if p, ok := f.Find("B="); !ok || p.Name != "peer_laptop" {
		t.Fatalf("Find B: %+v %v", p, ok)
	}
	if _, ok := f.Find("nope="); ok {
		t.Fatal("found a peer that does not exist")
	}
}

func TestToggleRoundTripIsExact(t *testing.T) {
	for name, src := range map[string]string{
		"plain":    sample,
		"indented": "[Interface]\nAddress = 10.0.0.1\n\n  [Peer]\n\t# x\n\tPublicKey = A=\n  AllowedIPs = 10.0.0.2/32\n\n[Peer]\nPublicKey = B=",
	} {
		t.Run(name, func(t *testing.T) {
			f := parse(src)
			p, _ := f.Find("A=")
			f.Toggle(p)
			p, ok := f.Find("A=")
			if !ok || !p.Disabled {
				t.Fatalf("peer not disabled: %+v", p)
			}
			if p.Key != "A=" || len(p.AllowedIPs) == 0 {
				t.Fatalf("disabled peer lost its data: %+v", p)
			}
			if strings.Count(strings.Join(f.lines, "\n"), "#off#") < 3 {
				t.Fatalf("block not commented out:\n%s", strings.Join(f.lines, "\n"))
			}
			f.Toggle(p)
			if got := strings.Join(f.lines, "\n"); got != src {
				t.Fatalf("round trip changed the file:\n%s", got)
			}
		})
	}
}

func TestToggleOnlyTouchesItsBlock(t *testing.T) {
	f := parse(sample)
	p, _ := f.Find("A=")
	f.Toggle(p)
	if q, _ := f.Find("B="); q.Disabled {
		t.Fatal("neighbour was disabled too")
	}
	if !strings.HasPrefix(f.lines[0], "[Interface]") || strings.Contains(strings.Join(f.lines[:5], "\n"), off) {
		t.Fatal("[Interface] was touched")
	}
}

func TestEnableAcceptsIndentedMarker(t *testing.T) {
	f := parse("[Peer]\n  #off# PublicKey = A=")
	f.lines[0] = "#off# [Peer]"
	p, _ := f.Find("A=")
	if !p.Disabled {
		t.Fatal("should be disabled")
	}
	f.Toggle(p)
	if f.lines[1] != "  PublicKey = A=" {
		t.Fatalf("got %q", f.lines[1])
	}
}

func TestRemove(t *testing.T) {
	f := parse(sample)
	p, _ := f.Find("A=")
	f.Remove(p)
	ps := f.Peers()
	if len(ps) != 1 || ps[0].Key != "B=" {
		t.Fatalf("remove failed: %+v", ps)
	}
	if f.lines[0] != "[Interface]" {
		t.Fatal("[Interface] damaged")
	}
	last, _ := f.Find("B=")
	f.Remove(last)
	if len(f.Peers()) != 0 {
		t.Fatal("last peer not removed")
	}
	if !strings.Contains(strings.Join(f.lines, "\n"), "PrivateKey = SERVERPRIV=") {
		t.Fatal("server key lost")
	}
}

func TestAppend(t *testing.T) {
	f := parse(sample)
	f.Append("[Peer]", "# peer_new", "PublicKey = N=", "AllowedIPs = 10.13.13.4/32")
	p, ok := f.Find("N=")
	if !ok || p.Name != "peer_new" || p.AllowedIPs[0] != "10.13.13.4/32" {
		t.Fatalf("appended peer: %+v %v", p, ok)
	}
	if !strings.Contains(strings.Join(f.lines, "\n"), "10.13.13.3/32, 192.168.1.0/24 # office\n\n[Peer]\n# peer_new") {
		t.Fatalf("not separated by an empty line:\n%s", strings.Join(f.lines, "\n"))
	}
}

func TestInterfaceAddrs(t *testing.T) {
	cases := map[string][]string{
		"[Interface]\nAddress = 10.13.13.1":                                   {"10.13.13.1/32"},
		"[Interface]\nAddress = 10.0.0.1/24, fd00::1/64":                      {"10.0.0.1/24", "fd00::1/64"},
		"[Interface]\nAddress = 10.0.0.1/24 # lan\n[Peer]\nAddress = 1.1.1.1": {"10.0.0.1/24"},
		"[Interface]\nAddress = junk":                                         nil,
		"[Peer]\nPublicKey = A=":                                              nil,
	}
	for src, want := range cases {
		var got []string
		for _, p := range parse(src).InterfaceAddrs() {
			got = append(got, p.String())
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%q: got %v want %v", src, got, want)
		}
	}
}

func TestParsePrefix(t *testing.T) {
	for in, want := range map[string]string{
		"10.0.0.2/32": "10.0.0.2/32",
		" 10.0.0.2 ":  "10.0.0.2/32",
		"fd00::2":     "fd00::2/128",
		"0.0.0.0/0":   "0.0.0.0/0",
	} {
		p, err := ParsePrefix(in)
		if err != nil || p != netip.MustParsePrefix(want) {
			t.Errorf("%q: %v %v", in, p, err)
		}
	}
	for _, bad := range []string{"", "x", "10.0.0/24", "10.0.0.1/99"} {
		if _, err := ParsePrefix(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func write(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "wg0.conf")
	if err := os.WriteFile(p, []byte(content), 0o640); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSaveBackupModeAndContent(t *testing.T) {
	path := write(t, sample+"\n")
	f, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := f.Find("A=")
	f.Toggle(p)
	if err := f.Save(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path + ".bak"); string(b) != sample+"\n" {
		t.Fatalf("backup differs from the original:\n%s", b)
	}
	st, _ := os.Stat(path)
	if st.Mode().Perm() != 0o640 {
		t.Fatalf("mode changed to %v", st.Mode().Perm())
	}
	g, _ := Load(path)
	if q, _ := g.Find("A="); !q.Disabled {
		t.Fatal("change not written")
	}
	if bst, _ := os.Stat(path + ".bak"); bst.Mode().Perm() != 0o600 {
		t.Fatalf("backup holds keys but has mode %v", bst.Mode().Perm())
	}
}

func TestSaveRefusesWhenFileChanged(t *testing.T) {
	path := write(t, sample+"\n")
	f, _ := Load(path)
	other := sample + "\n# edited by someone else\n"
	if err := os.WriteFile(path, []byte(other), 0o600); err != nil {
		t.Fatal(err)
	}
	p, _ := f.Find("A=")
	f.Toggle(p)
	if err := f.Save(); !errors.Is(err, ErrChanged) {
		t.Fatalf("want ErrChanged, got %v", err)
	}
	if b, _ := os.ReadFile(path); string(b) != other {
		t.Fatal("the other writer's content was overwritten")
	}
	if _, err := os.Stat(path + ".bak"); err == nil {
		t.Fatal("backup written for a refused save")
	}
}

func TestRollback(t *testing.T) {
	path := write(t, sample+"\n")
	f, _ := Load(path)
	p, _ := f.Find("B=")
	f.Remove(p)
	if err := f.Save(); err != nil {
		t.Fatal(err)
	}
	if err := f.Rollback(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != sample+"\n" {
		t.Fatalf("rollback did not restore the file:\n%s", b)
	}
}

func TestLoadAndSaveErrors(t *testing.T) {
	if _, err := Load(filepath.Join(t.TempDir(), "missing.conf")); err == nil {
		t.Fatal("Load of a missing file succeeded")
	}
	path := write(t, sample+"\n")
	f, _ := Load(path)
	os.Remove(path)
	if err := f.Save(); err == nil {
		t.Fatal("Save of a vanished file succeeded")
	}
}

func TestAppendThenRemoveRestoresTheFile(t *testing.T) {
	path := write(t, sample+"\n")
	f, _ := Load(path)
	f.Append("[Peer]", "# peer_new", "PublicKey = N=", "AllowedIPs = 10.13.13.4/32")
	p, _ := f.Find("N=")
	f.Remove(p)
	if got := string(f.bytes()); got != sample+"\n" {
		t.Fatalf("file differs after add+remove:\n%q", got)
	}
}
