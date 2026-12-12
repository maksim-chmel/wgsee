package ui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
)

// staleAfter is how long a peer may be silent before it is worth a mention.
const staleAfter = 7 * 24 * time.Hour

// notice is one line of "needs attention". A warning is something to act on;
// the rest is information.
type notice struct {
	text string
	warn bool
	peer string // public key of the peer the line is about; "" when it is about several or none
}

// attention lists what a quick look should not miss. It uses one snapshot and
// the server config only, so it is complete from the first screen.
func (m Model) attention() []notice {
	if m.err != nil {
		return nil
	}
	var out []notice
	live := make(map[string]bool, len(m.all))
	disabled := 0
	for _, r := range m.all {
		if r.peer.Disabled {
			disabled++
			continue
		}
		live[r.peer.PublicKey] = true
		switch {
		case r.stat == statNever:
			out = append(out, notice{r.display() + " has never connected", false, r.peer.PublicKey})
		case m.snap.At.Sub(r.peer.Handshake) > staleAfter:
			out = append(out, notice{r.display() + ": no handshake for " + ageString(m.snap.At.Sub(r.peer.Handshake)), true, r.peer.PublicKey})
		}
	}
	if m.cfgKnown { // the config and the interface should say the same
		inConfig := make(map[string]bool, len(m.cfgPeers))
		for _, p := range m.cfgPeers {
			inConfig[p.Key] = true
		}
		for _, r := range m.all {
			if !r.peer.Disabled && !inConfig[r.peer.PublicKey] {
				out = append(out, notice{r.display() + " is running but not in the config: it is lost when the interface restarts", true, r.peer.PublicKey})
			}
		}
		for _, p := range m.cfgPeers {
			if p.Key != "" && !p.Disabled && !live[p.Key] {
				name := m.names[p.Key]
				if name == "" {
					name = shortKey(p.Key)
				}
				out = append(out, notice{printable(name) + " is in the config but not running", true, p.Key})
			}
		}
	}
	if disabled > 0 {
		word := "peers are"
		if disabled == 1 {
			word = "peer is"
		}
		out = append(out, notice{fmt.Sprintf("%d %s disabled", disabled, word), false, ""})
	}
	return out
}

// attentionLines draws at most max lines of attention().
func (m Model) attentionLines(width, max int) []string {
	list := m.attention()
	if len(list) == 0 {
		return []string{" " + styleGood.Render("✓ nothing needs attention")}
	}
	var out []string
	for i, n := range list {
		if i == max-1 && len(list) > max {
			out = append(out, styleDim.Render(fmt.Sprintf(" … and %d more", len(list)-i)))
			break
		}
		mark, st := "· ", styleDim
		if n.warn {
			mark, st = "! ", styleWarn
		}
		out = append(out, " "+st.Render(mark)+truncate(printable(n.text), max0(width-3)))
	}
	return out
}

func max0(n int) int { return max(n, 0) }

// trafficLines ranks the peers by all the traffic they have had, which is
// known from the first sample (speeds need two).
func (m Model) trafficLines(width, n int) []string {
	type entry struct {
		name  string
		total int64
	}
	var list []entry
	var top int64
	for _, r := range m.all {
		if t := r.peer.RX + r.peer.TX; t > 0 && !r.peer.Disabled {
			list = append(list, entry{r.display(), t})
			top = max(top, t)
		}
	}
	if len(list) == 0 {
		return []string{styleDim.Render(" no traffic yet")}
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].total > list[j].total })
	nameW := min(16, max(width/3, 6))
	totalW := 10
	barW := max(width-nameW-totalW-4, 0)
	var out []string
	for _, e := range list[:min(len(list), max0(n))] {
		bar := strings.Repeat("█", max(int(float64(e.total)/float64(top)*float64(barW)+0.5), 1))
		out = append(out, " "+pad(e.name, nameW, false)+" "+styleAccent.Render(pad(bar, barW, false))+" "+pad(humanBytes(e.total), totalW, true))
	}
	return out
}

// serverDetailLines are the facts about the server that a person looks for
// when setting up a client.
func (m Model) serverDetailLines(width int) []string {
	kv := func(label, value string) string { return " " + styleDim.Render(pad(label, 11, false)) + value }
	room := max(width-13, 8)
	var out []string
	if k := []rune(printable(m.snap.PublicKey)); len(k) > 0 {
		for label := "Public key"; len(k) > 0; label = "" {
			n := min(room, len(k))
			out = append(out, kv(label, string(k[:n])))
			k = k[n:]
		}
	}
	if m.snap.ListenPort != 0 {
		out = append(out, kv("Listening", fmt.Sprintf("port %d", m.snap.ListenPort)))
	}
	if m.hasPool {
		out = append(out, kv("Subnet", truncate(fmt.Sprintf("%s · %d of %d used", m.pool.Subnet, m.pool.Used, m.pool.Size), room)))
		if m.pool.Next.IsValid() {
			out = append(out, kv("Next free", m.pool.Next.String()))
		} else {
			out = append(out, kv("Next free", styleWarn.Render("none left")))
		}
	}
	if m.store.Conf != "" {
		out = append(out, kv("Config", truncateLeft(printable(m.store.Conf), room)))
	}
	src := "this machine"
	if m.source != "" {
		src = m.source
	}
	return append(out, kv("Data from", truncate(printable(src), room)))
}

// truncateLeft keeps the end of a path, which is the part that tells files apart.
func truncateLeft(s string, w int) string {
	if w <= 0 {
		return ""
	}
	r := []rune(s)
	if lipgloss.Width(s) <= w {
		return s
	}
	for len(r) > 0 && lipgloss.Width(string(r))+1 > w {
		r = r[1:]
	}
	return "…" + string(r)
}
