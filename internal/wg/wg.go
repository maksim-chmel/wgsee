// Package wg is a thin wrapper around wgctrl that returns plain,
// UI-friendly snapshots of a WireGuard interface.
package wg

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"golang.zx2c4.com/wireguard/wgctrl"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

// Peer is the state of a single peer at snapshot time.
type Peer struct {
	PublicKey  string
	Endpoint   string
	AllowedIPs []string
	Keepalive  time.Duration
	Handshake  time.Time // zero if the peer has never connected
	RX, TX     int64
	Disabled   bool // commented out in the config
}

// Snapshot is the state of one interface at a point in time.
type Snapshot struct {
	Name         string
	PublicKey    string
	ListenPort   int
	FirewallMark int
	Peers        []Peer
	At           time.Time
}

// ErrNoDevice is returned when no WireGuard interface exists.
var ErrNoDevice = errors.New("no WireGuard interfaces found (are you root, and in the right network namespace?)")

// Client reads WireGuard state from the kernel.
type Client struct{ c *wgctrl.Client }

// New opens a wgctrl client.
func New() (*Client, error) {
	c, err := wgctrl.New()
	if err != nil {
		return nil, err
	}
	return &Client{c: c}, nil
}

// Close releases the underlying client.
func (c *Client) Close() error { return c.c.Close() }

// Devices lists the names of all WireGuard interfaces in this network namespace.
func (c *Client) Devices() ([]string, error) {
	devs, err := c.c.Devices()
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(devs))
	for _, d := range devs {
		names = append(names, d.Name)
	}
	return names, nil
}

// DefaultDevice returns the only WireGuard interface, or asks the caller to choose.
func (c *Client) DefaultDevice() (string, error) {
	names, err := c.Devices()
	if err != nil {
		return "", err
	}
	if len(names) == 0 {
		return "", ErrNoDevice
	}
	if len(names) > 1 {
		return "", fmt.Errorf("multiple WireGuard interfaces found (%s); specify one on the command line", strings.Join(names, ", "))
	}
	return names[0], nil
}

// Snapshot reads the current state of the named interface.
func (c *Client) Snapshot(name string) (Snapshot, error) {
	d, err := c.c.Device(name)
	if err != nil {
		return Snapshot{}, err
	}
	return convert(d, time.Now()), nil
}

func convert(d *wgtypes.Device, at time.Time) Snapshot {
	s := Snapshot{
		Name:         d.Name,
		PublicKey:    d.PublicKey.String(),
		ListenPort:   d.ListenPort,
		FirewallMark: d.FirewallMark,
		At:           at,
	}
	for _, p := range d.Peers {
		peer := Peer{
			PublicKey: p.PublicKey.String(),
			Keepalive: p.PersistentKeepaliveInterval,
			Handshake: p.LastHandshakeTime,
			RX:        p.ReceiveBytes,
			TX:        p.TransmitBytes,
		}
		if p.Endpoint != nil {
			peer.Endpoint = p.Endpoint.String()
		}
		for i := range p.AllowedIPs {
			peer.AllowedIPs = append(peer.AllowedIPs, p.AllowedIPs[i].String())
		}
		s.Peers = append(s.Peers, peer)
	}
	return s
}
