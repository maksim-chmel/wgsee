package ui

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/see-tools/wgsee/internal/wg"
)

// Status prints one reading of the interface and returns: a table, or JSON for
// scripts. It reads exactly what the dashboard reads and changes nothing. It
// returns the number of warnings among the things that need attention.
func Status(c *wg.Client, dev, cfgDir, source string, asJSON bool, w io.Writer) (int, error) {
	m := New(c, dev, cfgDir, source)
	msg, ok := m.fetch()().(snapMsg)
	if !ok {
		return 0, fmt.Errorf("unexpected reading of %s", dev)
	}
	if msg.err != nil {
		return 0, msg.err
	}
	m.applySnapshot(msg)
	var err error
	if asJSON {
		err = m.writeJSON(w)
	} else {
		err = m.writeTable(w)
	}
	return m.attentionWarnings(), err
}

// attentionWarnings counts the lines of "needs attention" that are warnings, not notes.
func (m Model) attentionWarnings() int {
	n := 0
	for _, x := range m.attention() {
		if x.warn {
			n++
		}
	}
	return n
}

func (m Model) online() int {
	n := 0
	for _, r := range m.all {
		if r.stat == statOnline && !r.peer.Disabled {
			n++
		}
	}
	return n
}

func (r row) statusWord() string {
	switch {
	case r.peer.Disabled:
		return "disabled"
	case r.stat == statOnline:
		return "online"
	case r.stat == statStale:
		return "idle"
	}
	return "never"
}

type jsonPeer struct {
	Name            string   `json:"name,omitempty"`
	PublicKey       string   `json:"public_key"`
	Status          string   `json:"status"`
	LastHandshake   *string  `json:"last_handshake"`
	HandshakeAgeSec *int64   `json:"handshake_age_seconds"`
	Endpoint        string   `json:"endpoint,omitempty"`
	AllowedIPs      []string `json:"allowed_ips"`
	RXBytes         int64    `json:"rx_bytes"`
	TXBytes         int64    `json:"tx_bytes"`
}

type jsonStatus struct {
	Interface  string     `json:"interface"`
	Source     string     `json:"source,omitempty"`
	ListenPort int        `json:"listen_port"`
	PublicKey  string     `json:"public_key"`
	Online     int        `json:"online"`
	Total      int        `json:"total"`
	Peers      []jsonPeer `json:"peers"`
	Attention  []string   `json:"attention"`
}

func (m Model) writeJSON(w io.Writer) error {
	out := jsonStatus{Interface: m.dev, Source: m.source, ListenPort: m.snap.ListenPort, PublicKey: m.snap.PublicKey,
		Online: m.online(), Total: len(m.all), Peers: []jsonPeer{}, Attention: []string{}}
	for _, r := range m.all {
		p := jsonPeer{Name: r.name, PublicKey: r.peer.PublicKey, Status: r.statusWord(), Endpoint: r.peer.Endpoint,
			AllowedIPs: r.peer.AllowedIPs, RXBytes: r.peer.RX, TXBytes: r.peer.TX}
		if p.AllowedIPs == nil {
			p.AllowedIPs = []string{}
		}
		if !r.peer.Handshake.IsZero() {
			at := r.peer.Handshake.UTC().Format(time.RFC3339)
			age := int64(m.snap.At.Sub(r.peer.Handshake).Seconds())
			p.LastHandshake, p.HandshakeAgeSec = &at, &age
		}
		out.Peers = append(out.Peers, p)
	}
	for _, n := range m.attention() {
		out.Attention = append(out.Attention, n.text)
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(out)
}

func (m Model) writeTable(w io.Writer) error {
	head := printable(m.dev)
	if m.source != "" {
		head += " (" + printable(m.source) + ")"
	}
	fmt.Fprintf(w, "%s  port %d  %d online of %d\n\n", head, m.snap.ListenPort, m.online(), len(m.all))
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "NAME\tSTATUS\tHANDSHAKE\tENDPOINT\tALLOWED IPS\tRX\tTX")
	for _, r := range m.all {
		seen := "never"
		if !r.peer.Handshake.IsZero() {
			seen = ageString(m.snap.At.Sub(r.peer.Handshake)) + " ago"
		}
		ep := r.peer.Endpoint
		if ep == "" {
			ep = "—"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", printable(r.display()), r.statusWord(), seen, printable(ep),
			printable(strings.Join(r.peer.AllowedIPs, ",")), humanBytes(r.peer.RX), humanBytes(r.peer.TX))
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	fmt.Fprintln(w)
	list := m.attention()
	if len(list) == 0 {
		_, err := fmt.Fprintln(w, "Nothing needs attention.")
		return err
	}
	fmt.Fprintln(w, "Needs attention:")
	for _, n := range list {
		mark := "  · "
		if n.warn {
			mark = "  ! "
		}
		fmt.Fprintln(w, mark+printable(n.text))
	}
	return nil
}
