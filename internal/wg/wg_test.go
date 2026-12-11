package wg

import (
	"net"
	"testing"
	"time"

	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

func TestConvert(t *testing.T) {
	srv, _ := wgtypes.GeneratePrivateKey()
	a, _ := wgtypes.GeneratePrivateKey()
	b, _ := wgtypes.GeneratePrivateKey()
	hs := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	at := hs.Add(time.Minute)
	_, n1, _ := net.ParseCIDR("10.13.13.2/32")
	_, n2, _ := net.ParseCIDR("192.168.1.0/24")

	d := &wgtypes.Device{
		Name: "wg0", PublicKey: srv.PublicKey(), ListenPort: 51820,
		Peers: []wgtypes.Peer{
			{
				PublicKey: a.PublicKey(), Endpoint: &net.UDPAddr{IP: net.ParseIP("203.0.113.5"), Port: 4242},
				AllowedIPs: []net.IPNet{*n1, *n2}, PersistentKeepaliveInterval: 25 * time.Second,
				LastHandshakeTime: hs, ReceiveBytes: 100, TransmitBytes: 200,
			},
			{PublicKey: b.PublicKey()}, // never connected: no endpoint, no handshake
		},
	}
	s := convert(d, at)

	if s.Name != "wg0" || s.PublicKey != srv.PublicKey().String() || s.ListenPort != 51820 || !s.At.Equal(at) {
		t.Fatalf("interface: %+v", s)
	}
	if len(s.Peers) != 2 {
		t.Fatalf("peers: %d", len(s.Peers))
	}
	p := s.Peers[0]
	if p.PublicKey != a.PublicKey().String() || p.Endpoint != "203.0.113.5:4242" || p.Keepalive != 25*time.Second ||
		!p.Handshake.Equal(hs) || p.RX != 100 || p.TX != 200 || p.Disabled {
		t.Fatalf("peer 0: %+v", p)
	}
	if len(p.AllowedIPs) != 2 || p.AllowedIPs[0] != "10.13.13.2/32" || p.AllowedIPs[1] != "192.168.1.0/24" {
		t.Fatalf("allowed ips: %v", p.AllowedIPs)
	}
	q := s.Peers[1]
	if q.Endpoint != "" || !q.Handshake.IsZero() || len(q.AllowedIPs) != 0 || q.RX != 0 {
		t.Fatalf("peer 1: %+v", q)
	}
}

func TestConvertNoPeers(t *testing.T) {
	s := convert(&wgtypes.Device{Name: "wg1"}, time.Now())
	if s.Name != "wg1" || len(s.Peers) != 0 {
		t.Fatalf("%+v", s)
	}
}
