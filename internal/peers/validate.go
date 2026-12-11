//go:build linux

package peers

import (
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"

	"github.com/maksim-chmel/wgsee/internal/conf"
)

// The checks in this file let the UI report a mistake at the moment it is made,
// before anything is written. AddWithOptions and Toggle repeat them, so they are
// a convenience for the user and not the only line of defence.

// CheckName tells whether a new peer can be called name.
func (s Store) CheckName(name string) error {
	if !validName.MatchString(name) {
		return errors.New("use 1-32 letters, digits, - or _ (no spaces)")
	}
	for _, p := range s.List() {
		if p.Name == "peer_"+name {
			return fmt.Errorf("peer %q already exists", name)
		}
	}
	if s.Dir != "" {
		if _, err := os.Lstat(filepath.Join(s.Dir, "peer_"+name)); err == nil {
			return fmt.Errorf("folder peer_%s already exists in %s", name, s.Dir)
		}
	}
	return nil
}

// CheckAddress tells whether a new client can use the address.
func (s Store) CheckAddress(p netip.Prefix) error {
	if !p.IsValid() || !p.Addr().Is4() || p.Bits() != 32 || !p.Addr().IsGlobalUnicast() {
		return errors.New("enter one usable IPv4 address, for example 10.13.13.3/32")
	}
	f, err := conf.Load(s.Conf)
	if err != nil {
		return err
	}
	for _, a := range f.InterfaceAddrs() {
		if a.Addr() == p.Addr() {
			return fmt.Errorf("%s is the server's own address", p.Addr())
		}
	}
	for _, peer := range f.Peers() {
		for _, raw := range peer.AllowedIPs {
			if q, e := conf.ParsePrefix(raw); e == nil && q.Contains(p.Addr()) {
				return fmt.Errorf("%s is already used by %s", p.Addr(), peer.Name)
			}
		}
	}
	return nil
}

// Subnet returns the IPv4 network of the interface. An address written without
// a prefix length is read as a /24, as in nextIP.
func (s Store) Subnet() (netip.Prefix, bool) {
	f, err := conf.Load(s.Conf)
	if err != nil {
		return netip.Prefix{}, false
	}
	for _, p := range f.InterfaceAddrs() {
		if !p.Addr().Is4() {
			continue
		}
		if p.Bits() == 32 {
			p = netip.PrefixFrom(p.Addr(), 24)
		}
		return p.Masked(), true
	}
	return netip.Prefix{}, false
}

// Suggestions are values the user may accept; they are never applied silently.
type Suggestions struct {
	Address, Endpoint, DNS string
}

// Suggest proposes values from the server config and existing client configs.
func (s Store) Suggest() Suggestions {
	var out Suggestions
	if f, err := conf.Load(s.Conf); err == nil {
		if ip, err := nextIP(f); err == nil {
			out.Address = ip.String() + "/32"
		}
	}
	if s.Dir != "" {
		out.Endpoint = clientValue(s.Dir, "Endpoint")
		out.DNS = clientValue(s.Dir, "DNS")
	}
	return out
}

// enableConflict reports an enabled peer that already owns one of p's
// addresses. WireGuard would silently move the address to p.
func enableConflict(f *conf.File, p conf.Peer) error {
	own := map[netip.Prefix]bool{}
	for _, a := range p.AllowedIPs {
		if x, err := conf.ParsePrefix(a); err == nil {
			own[x.Masked()] = true
		}
	}
	for _, other := range f.Peers() {
		if other.Disabled || other.Key == p.Key {
			continue
		}
		for _, a := range other.AllowedIPs {
			if x, err := conf.ParsePrefix(a); err == nil && own[x.Masked()] {
				return fmt.Errorf("cannot enable: %s is now used by %s", x.Masked(), other.Name)
			}
		}
	}
	return nil
}

// Pool describes the client address range of the server config.
type Pool struct {
	Subnet     netip.Prefix
	Used, Size int        // addresses taken (server and peers) of those that can be handed out
	Next       netip.Addr // first free address; invalid if there is none
}

// Pool reads the address range and how much of it is in use. It reads the
// server config only.
func (s Store) Pool() (Pool, bool) {
	f, err := conf.Load(s.Conf)
	if err != nil {
		return Pool{}, false
	}
	subnet, ok := s.Subnet()
	if !ok || subnet.Bits() > 30 || subnet.Bits() < 8 {
		return Pool{}, false
	}
	p := Pool{Subnet: subnet, Size: 1<<(32-subnet.Bits()) - 2}
	for _, a := range f.InterfaceAddrs() {
		if a.Addr().Is4() && subnet.Contains(a.Addr()) {
			p.Used++
		}
	}
	for _, peer := range f.Peers() {
		for _, raw := range peer.AllowedIPs {
			if x, err := conf.ParsePrefix(raw); err == nil && x.Addr().Is4() && x.Bits() == 32 && subnet.Contains(x.Addr()) {
				p.Used++
			}
		}
	}
	if ip, err := nextIP(f); err == nil {
		p.Next = ip
	}
	return p, true
}
