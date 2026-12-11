package names

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/maksim-chmel/wgsee/internal/conf"
)

func mkpeer(t *testing.T, root, folder, key string) {
	t.Helper()
	d := filepath.Join(root, folder)
	if err := os.MkdirAll(d, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, "publickey-"+folder), []byte(key), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestLoad(t *testing.T) {
	root := t.TempDir()
	mkpeer(t, root, "peer_phone", "KEYA=\n")
	mkpeer(t, root, "peer1", "KEYB=")
	mkpeer(t, root, "peer_empty", "  \n") // blank key is ignored
	os.WriteFile(filepath.Join(root, "unrelated.txt"), []byte("x"), 0o600)

	want := map[string]string{"KEYA=": "phone", "KEYB=": "peer1"}
	if got := Load(root); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestLoadMissingOrEmptyDir(t *testing.T) {
	for _, d := range []string{"", filepath.Join(t.TempDir(), "nope")} {
		if got := Load(d); got == nil || len(got) != 0 {
			t.Fatalf("Load(%q) = %v, want empty map", d, got)
		}
	}
}

func TestDisplayName(t *testing.T) {
	for in, want := range map[string]string{
		"peer_phone": "phone", "peer1": "peer1", "peer_": "peer_", "Alice's laptop": "Alice's laptop",
	} {
		if got := displayName(in); got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
}

func TestFromConfAndMerge(t *testing.T) {
	// parsed through the real parser so the test follows the file format
	dir := t.TempDir()
	path := filepath.Join(dir, "wg0.conf")
	src := "[Interface]\nAddress = 10.0.0.1\n\n[Peer]\n# peer_phone\nPublicKey = A=\nAllowedIPs = 10.0.0.2/32\n\n[Peer]\nPublicKey = B=\nAllowedIPs = 10.0.0.3/32\n\n[Peer]\n# office\nPublicKey = C=\nAllowedIPs = 10.0.0.4/32\n"
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := conf.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	fromConf := FromConf(f.Peers())
	want := map[string]string{"A=": "phone", "C=": "office"}
	if !reflect.DeepEqual(fromConf, want) {
		t.Fatalf("got %v want %v", fromConf, want)
	}
	merged := Merge(map[string]string{"A=": "from-dir"}, fromConf)
	if merged["A="] != "from-dir" || merged["C="] != "office" || len(merged) != 2 {
		t.Fatalf("earlier map must win: %v", merged)
	}
	if got := Merge(); got == nil || len(got) != 0 {
		t.Fatal("Merge() must return an empty map")
	}
}
