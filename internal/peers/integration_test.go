//go:build linux && integration

// Runs against a real kernel interface. Use a throwaway network namespace:
//
//	go test -c -tags integration -o peers.test ./internal/peers
//	sudo ip netns add wgtui-test
//	sudo ip netns exec wgtui-test ./peers.test -test.run Integration -test.v
package peers

import (
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.zx2c4.com/wireguard/wgctrl"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

func TestIntegrationPeerLifecycle(t *testing.T) {
	const dev = "wgtuitest0"
	run := func(args ...string) string {
		out, err := exec.Command("ip", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("ip %v: %v: %s", args, err, out)
		}
		return string(out)
	}
	run("link", "add", dev, "type", "wireguard")
	t.Cleanup(func() { _ = exec.Command("ip", "link", "del", dev).Run() })

	srv, err := wgtypes.GeneratePrivateKey()
	if err != nil {
		t.Fatal(err)
	}
	c, err := wgctrl.New()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.ConfigureDevice(dev, wgtypes.Config{PrivateKey: &srv}); err != nil {
		t.Fatal(err)
	}
	run("link", "set", dev, "up")

	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "wg_confs"), 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := "[Interface]\nAddress = 10.77.0.1/24\nPrivateKey = " + srv.String() + "\n"
	if err := os.WriteFile(filepath.Join(dir, "wg_confs", dev+".conf"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	s := New(dir, dev, false)

	check := func(step string, want bool) {
		t.Helper()
		d, err := c.Device(dev)
		if err != nil {
			t.Fatal(err)
		}
		if got := len(d.Peers) == 1; got != want {
			t.Fatalf("%s: %d live peers", step, len(d.Peers))
		}
		if got := strings.Contains(run("route", "show", "dev", dev), "10.77.0.2"); got != want {
			t.Fatalf("%s: route present: %v", step, got)
		}
	}

	o := validOptions("phone")
	o.Address = netip.MustParsePrefix("10.77.0.2/32")
	key, _, err := s.AddWithOptions(o, srv.PublicKey().String())
	if err != nil {
		t.Fatal(err)
	}
	check("add", true)
	if err := s.Toggle(key); err != nil {
		t.Fatal(err)
	}
	check("disable", false)
	if err := s.Toggle(key); err != nil {
		t.Fatal(err)
	}
	check("enable", true)
	if err := s.Delete(key); err != nil {
		t.Fatal(err)
	}
	check("delete", false)
}
