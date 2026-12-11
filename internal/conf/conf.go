// Package conf edits [Peer] blocks of a wg-quick config without touching the rest.
//
// A disabled peer is not deleted: every line of its block gets the marker
// "#off# " in front, so wg-quick ignores it and Toggle can bring it back
// byte for byte.
package conf

import (
	"bytes"
	"errors"
	"net/netip"
	"os"
	"strings"
)

const off = "#off#"

// ErrChanged means the file was modified by someone else after Load.
var ErrChanged = errors.New("config changed on disk since it was read; try again")

// Peer is one [Peer] block.
type Peer struct {
	Key, PSK   string
	AllowedIPs []string
	Name       string // first plain comment of the block, e.g. "peer_phone"
	Disabled   bool
	start, end int
}

// File is a wg-quick config held in memory as a list of lines.
type File struct {
	Path  string
	lines []string
	orig  []byte // exactly what Load read: backup, conflict check, rollback
}

// Load reads path.
func Load(path string) (*File, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return &File{Path: path, orig: b, lines: strings.Split(strings.TrimRight(string(b), "\n"), "\n")}, nil
}

// split removes the "#off#" marker and the surrounding blanks from a line.
func split(line string) (payload string, disabled bool) {
	t := strings.TrimSpace(line)
	if rest, ok := strings.CutPrefix(t, off); ok {
		return strings.TrimSpace(rest), true
	}
	return t, false
}

// Peers returns all [Peer] blocks, enabled and disabled.
func (f *File) Peers() []Peer {
	var out []Peer
	in := false
	for i, l := range f.lines {
		t, dis := split(l)
		if strings.HasPrefix(t, "[") {
			in = strings.EqualFold(t, "[Peer]")
			if in {
				out = append(out, Peer{Disabled: dis, start: i, end: i + 1})
			}
			continue
		}
		if !in {
			continue
		}
		p := &out[len(out)-1]
		p.end = i + 1
		if c, ok := strings.CutPrefix(t, "#"); ok {
			if _, _, isKV := strings.Cut(c, "="); !isKV && p.Name == "" {
				p.Name = strings.TrimSpace(c)
			}
			continue
		}
		k, v, ok := strings.Cut(t, "=")
		if !ok {
			continue
		}
		v, _, _ = strings.Cut(v, "#")
		v = strings.TrimSpace(v)
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "publickey":
			p.Key = v
		case "presharedkey":
			p.PSK = v
		case "allowedips":
			for _, a := range strings.Split(v, ",") {
				if a = strings.TrimSpace(a); a != "" {
					p.AllowedIPs = append(p.AllowedIPs, a)
				}
			}
		}
	}
	return out
}

// InterfaceAddrs returns the Address entries of the [Interface] section.
// An address without a prefix length is returned as a host prefix (/32, /128).
func (f *File) InterfaceAddrs() []netip.Prefix {
	var out []netip.Prefix
	in := false
	for _, l := range f.lines {
		t, dis := split(l)
		if strings.HasPrefix(t, "[") {
			in = !dis && strings.EqualFold(t, "[Interface]")
			continue
		}
		k, v, ok := strings.Cut(t, "=")
		if !in || !ok || !strings.EqualFold(strings.TrimSpace(k), "Address") {
			continue
		}
		v, _, _ = strings.Cut(v, "#")
		for _, a := range strings.Split(v, ",") {
			if p, err := ParsePrefix(a); err == nil {
				out = append(out, p)
			}
		}
	}
	return out
}

// ParsePrefix accepts "10.0.0.2/32" and the bare "10.0.0.2" that wg-quick
// also allows (meaning a single host).
func ParsePrefix(s string) (netip.Prefix, error) {
	s = strings.TrimSpace(s)
	if strings.Contains(s, "/") {
		return netip.ParsePrefix(s)
	}
	a, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Prefix{}, err
	}
	return netip.PrefixFrom(a, a.BitLen()), nil
}

// Find returns the peer with the given public key.
func (f *File) Find(key string) (Peer, bool) {
	for _, p := range f.Peers() {
		if p.Key == key {
			return p, true
		}
	}
	return Peer{}, false
}

// Toggle comments a peer block out, or back in. Obtain p from Peers or Find
// after the last Remove: line numbers shift when a block is removed.
func (f *File) Toggle(p Peer) {
	for i := p.start; i < p.end; i++ {
		switch {
		case p.Disabled:
			f.lines[i] = enable(f.lines[i])
		case strings.TrimSpace(f.lines[i]) != "":
			f.lines[i] = off + " " + f.lines[i]
		}
	}
}

func enable(line string) string {
	body := strings.TrimLeft(line, " \t")
	indent := line[:len(line)-len(body)]
	rest, ok := strings.CutPrefix(body, off)
	if !ok {
		return line
	}
	return indent + strings.TrimPrefix(rest, " ")
}

// Remove deletes a peer block. Empty lines it leaves at the end of the file
// are dropped too, so Append followed by Remove restores the file exactly.
func (f *File) Remove(p Peer) {
	f.lines = append(f.lines[:p.start], f.lines[p.end:]...)
	for n := len(f.lines); n > 1 && strings.TrimSpace(f.lines[n-1]) == ""; n-- {
		f.lines = f.lines[:n-1]
	}
}

// Append adds a block at the end, separated by an empty line.
func (f *File) Append(block ...string) { f.lines = append(append(f.lines, ""), block...) }

func (f *File) bytes() []byte { return []byte(strings.Join(f.lines, "\n") + "\n") }

// Save writes the changes. It refuses (ErrChanged) when the file was modified
// since Load, keeps what Load read in <path>.bak, and rewrites the file in
// place, without rename: it may be bind-mounted into a container on its own,
// and owner and mode must stay. A failed write restores the old content.
func (f *File) Save() error {
	cur, err := os.ReadFile(f.Path)
	if err != nil {
		return err
	}
	if !bytes.Equal(cur, f.orig) {
		return ErrChanged
	}
	if err := os.WriteFile(f.Path+".bak", f.orig, 0o600); err != nil {
		return err
	}
	if err := writeSync(f.Path, f.bytes()); err != nil {
		_ = writeSync(f.Path, f.orig)
		return err
	}
	return nil
}

// Rollback puts back the content that Load read.
func (f *File) Rollback() error { return writeSync(f.Path, f.orig) }

func writeSync(path string, b []byte) error {
	w, err := os.OpenFile(path, os.O_WRONLY|os.O_TRUNC, 0)
	if err != nil {
		return err
	}
	if _, err := w.Write(b); err != nil {
		w.Close()
		return err
	}
	if err := w.Sync(); err != nil {
		w.Close()
		return err
	}
	return w.Close()
}
