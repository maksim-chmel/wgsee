package ui

import (
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/maksim-chmel/wgsee/internal/conf"
	"github.com/maksim-chmel/wgsee/internal/peers"
)

type inputMode int

const (
	modeList   inputMode = iota
	modeName             // interactive peer creation wizard
	modeReview           // final confirmation
	modeToggle
	modeDelete
)

// maxName is the longest peer name the store accepts.
const maxName = 32

// showQR draws the client config as a QR code until Enter is pressed.
func (m Model) showQR(path string) (Model, tea.Cmd) {
	if _, err := os.Stat(path); path == "" || err != nil {
		m.note = "✕ no client config for this peer"
		return m, nil
	}
	if _, err := exec.LookPath("qrencode"); err != nil {
		m.note = "✕ qrencode not installed (sudo apt install qrencode); config: " + path
		return m, nil
	}
	qr := exec.Command("sh", "-c", `printf '\033[?1049h\033[H\033[2J' # separate screen: no QR left in scrollback
trap 'printf "\033[?1049l"' EXIT
trap 'exit 0' INT TERM
qrencode -t ansiutf8 < "$1"; echo "Press Enter"; read _`, "sh", path)
	return m, tea.ExecProcess(qr, nil)
}

var wizardLabels = []string{"Peer name", "Client address", "Server endpoint", "DNS servers", "AllowedIPs", "Keepalive"}

var wizardHints = []string{
	"A short name for the device, e.g. phone or work-laptop.",
	"The device's address inside the VPN, e.g. 10.13.13.3.",
	"Where the device reaches this server: host:port, e.g. vpn.example.com:51820.",
	"Optional. Comma-separated IP addresses. Leave empty to keep the device's own DNS.",
	"What the device sends through the VPN. 0.0.0.0/0 means all IPv4 traffic.",
	"Optional. Seconds, 25 helps devices behind NAT. Leave empty to disable.",
}

// splitList splits a comma-separated field and ignores stray commas.
func splitList(s string) []string {
	var out []string
	for _, item := range strings.Split(s, ",") {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}

func parseAddress(raw string) (netip.Prefix, error) {
	p, err := conf.ParsePrefix(raw)
	if err != nil || !p.Addr().Is4() || p.Bits() != 32 {
		return netip.Prefix{}, fmt.Errorf("client address: enter one IPv4 address, e.g. 10.0.0.2/32")
	}
	return p, nil
}

func parseEndpoint(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	host, port, err := net.SplitHostPort(raw)
	if err != nil || host == "" || strings.ContainsAny(host, " /") {
		return "", fmt.Errorf("endpoint: use host:port, e.g. vpn.example.com:51820")
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return "", fmt.Errorf("endpoint: port must be between 1 and 65535")
	}
	return raw, nil
}

func parseDNS(raw string) ([]netip.Addr, error) {
	var out []netip.Addr
	for _, item := range splitList(raw) {
		a, err := netip.ParseAddr(item)
		if err != nil {
			return nil, fmt.Errorf("DNS: %q is not an IP address", item)
		}
		out = append(out, a)
	}
	return out, nil
}

func parseAllowed(raw string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, item := range splitList(raw) {
		p, err := conf.ParsePrefix(item)
		if err != nil {
			return nil, fmt.Errorf("AllowedIPs: %q is not an address or CIDR", item)
		}
		out = append(out, p)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("AllowedIPs: enter at least one, e.g. 0.0.0.0/0")
	}
	return out, nil
}

func parseKeepalive(raw string) (*time.Duration, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 || n > 65535 {
		return nil, fmt.Errorf("keepalive must be between 0 and 65535 seconds")
	}
	if n == 0 {
		return nil, nil
	}
	d := time.Duration(n) * time.Second
	return &d, nil
}

func parseWizard(values []string) (peers.Options, error) {
	var o peers.Options
	if len(values) != len(wizardLabels) {
		return o, fmt.Errorf("incomplete peer settings")
	}
	var err error
	o.Name = strings.TrimSpace(values[0])
	if o.Address, err = parseAddress(values[1]); err != nil {
		return o, err
	}
	if o.Endpoint, err = parseEndpoint(values[2]); err != nil {
		return o, err
	}
	if o.DNS, err = parseDNS(values[3]); err != nil {
		return o, err
	}
	if o.AllowedIPs, err = parseAllowed(values[4]); err != nil {
		return o, err
	}
	o.Keepalive, err = parseKeepalive(values[5])
	return o, err
}

// checkStep validates one wizard field the moment the user leaves it.
func (m Model) checkStep(step int, raw string) error {
	switch step {
	case 0:
		return m.store.CheckName(strings.TrimSpace(raw))
	case 1:
		p, err := parseAddress(raw)
		if err != nil {
			return err
		}
		return m.store.CheckAddress(p)
	case 2:
		_, err := parseEndpoint(raw)
		return err
	case 3:
		_, err := parseDNS(raw)
		return err
	case 4:
		_, err := parseAllowed(raw)
		return err
	}
	_, err := parseKeepalive(raw)
	return err
}

// suggestion is the value Tab fills into the current field.
func (m Model) suggestion() string {
	switch m.wizardStep {
	case 1:
		return m.suggest.Address
	case 2:
		return m.suggest.Endpoint
	case 3:
		return m.suggest.DNS
	case 4:
		return "0.0.0.0/0"
	case 5:
		return "25"
	}
	return ""
}

// warnings lists settings that are valid but are likely to be mistakes.
func (m Model) warnings(o peers.Options) []string {
	var out []string
	subnet, ok := m.store.Subnet()
	if ok && !subnet.Contains(o.Address.Addr()) {
		out = append(out, fmt.Sprintf("%s is outside the server network %s.", o.Address.Addr(), subnet))
	}
	if host, port, err := net.SplitHostPort(o.Endpoint); err == nil {
		if a, e := netip.ParseAddr(host); host == "localhost" || e == nil && (a.IsPrivate() || a.IsLoopback() || a.IsUnspecified()) {
			out = append(out, host+" is a local address: it will not work from the internet.")
		}
		if m.snap.ListenPort != 0 && port != strconv.Itoa(m.snap.ListenPort) {
			out = append(out, fmt.Sprintf("Port %s differs from the server port %d. Fine only with port forwarding.", port, m.snap.ListenPort))
		}
	}
	if ok {
		reaches := false
		for _, p := range o.AllowedIPs {
			reaches = reaches || p.Overlaps(subnet)
		}
		if !reaches {
			out = append(out, fmt.Sprintf("AllowedIPs does not include %s: the device cannot reach the VPN network.", subnet))
		}
	}
	return out
}

func (m Model) closeDialog() Model {
	m.mode, m.input, m.wizardStep, m.wizardValues = modeList, "", 0, nil
	m.formErr, m.target, m.confirmWord = "", row{}, ""
	return m
}

func (m Model) wizardBack() Model {
	if m.mode == modeReview {
		m.mode, m.wizardStep = modeName, len(wizardLabels)-1
	} else {
		m.wizardValues[m.wizardStep] = m.input
		m.wizardStep--
	}
	m.input, m.formErr = m.wizardValues[m.wizardStep], ""
	return m
}

func (m Model) wizardNext() (Model, tea.Cmd) {
	m.wizardValues[m.wizardStep] = m.input
	if err := m.checkStep(m.wizardStep, m.input); err != nil {
		m.formErr = err.Error()
		return m, nil
	}
	m.formErr = ""
	if m.wizardStep < len(wizardLabels)-1 {
		m.wizardStep++
		m.input = m.wizardValues[m.wizardStep]
		return m, nil
	}
	m.mode, m.input = modeReview, ""
	return m, nil
}

func (m Model) createWizardPeer() (Model, tea.Cmd) {
	opts, err := parseWizard(m.wizardValues)
	var pub, path string
	if err == nil {
		pub, path, err = m.store.AddWithOptions(opts, m.snap.PublicKey)
	}
	if err != nil {
		// keep everything the user typed: they can go back, fix it or retry
		m.formErr = err.Error()
		m.note = "✕ " + err.Error()
		return m, nil
	}
	m = m.closeDialog()
	m.sel = pub
	m.note = "created " + path + " (press c for QR)"
	return m, m.fetch()
}

// openConfirm asks about the selected peer. The peer is remembered in target,
// so that a refresh can never redirect the answer to another one.
func (m Model) openConfirm(mode inputMode) Model {
	m.mode, m.input, m.formErr, m.confirmWord = mode, "", "", ""
	m.target = m.rows[m.cursor]
	word := strings.TrimSuffix(m.target.display(), "…")
	// typing a name is asked only where a slip cannot be undone from here
	if mode == modeDelete || m.carriesSSH(m.target.peer) {
		m.confirmWord = word
	}
	return m
}

// targetStale reports that the peer being asked about is gone or was switched
// on or off by someone else.
func (m Model) targetStale() bool {
	if m.mode != modeToggle && m.mode != modeDelete {
		return false
	}
	for _, r := range m.rows {
		if r.peer.PublicKey == m.target.peer.PublicKey {
			return r.peer.Disabled != m.target.peer.Disabled
		}
	}
	return true
}

func (m Model) runConfirmed() (Model, tea.Cmd) {
	mode, target := m.mode, m.target
	m = m.closeDialog()
	change, verb := m.store.Toggle, " disabled (press d to enable it again)"
	if target.peer.Disabled {
		verb = " enabled"
	}
	if mode == modeDelete {
		change, verb = m.store.Delete, " deleted"
	}
	if err := change(target.peer.PublicKey); err != nil {
		m.note = "✕ " + err.Error()
	} else {
		m.note = "✓ " + target.display() + verb
	}
	return m, m.fetch()
}

// typeKey edits a one-line input field.
func typeKey(value string, k tea.KeyMsg, limit int) string {
	switch {
	case k.String() == "backspace":
		if r := []rune(value); len(r) > 0 {
			return string(r[:len(r)-1])
		}
	case k.String() == "ctrl+u":
		return ""
	case k.Type == tea.KeyRunes || k.Type == tea.KeySpace:
		add := string(k.Runes)
		if k.Type == tea.KeySpace {
			add = " "
		}
		// a pasted line break or tab must not end up in a config file
		add = strings.Map(func(r rune) rune {
			if unicode.IsControl(r) {
				return -1
			}
			return r
		}, add)
		if r := []rune(value + add); len(r) <= limit {
			return string(r)
		}
	}
	return value
}

// manageKey handles prompts and management keys; false means "not mine".
func (m Model) manageKey(k tea.KeyMsg) (Model, tea.Cmd, bool) {
	if !m.manage {
		return m, nil, false
	}
	key := k.String()
	switch m.mode {
	case modeName:
		switch key {
		case "ctrl+c":
			m = m.closeDialog()
			m.note = "creation cancelled"
		case "esc":
			if m.wizardStep > 0 {
				return m.wizardBack(), nil, true
			}
			m = m.closeDialog()
			m.note = "creation cancelled"
		case "shift+tab":
			if m.wizardStep > 0 {
				return m.wizardBack(), nil, true
			}
		case "tab":
			if s := m.suggestion(); s != "" {
				m.input, m.formErr = s, ""
			}
		case "enter":
			next, cmd := m.wizardNext()
			return next, cmd, true
		default:
			limit := 256
			if m.wizardStep == 0 {
				limit = maxName
			}
			if next := typeKey(m.input, k, limit); next != m.input {
				m.input, m.formErr = next, ""
			}
		}
		return m, nil, true
	case modeReview:
		switch key {
		case "y":
			next, cmd := m.createWizardPeer()
			return next, cmd, true
		case "esc", "shift+tab":
			return m.wizardBack(), nil, true
		case "n", "ctrl+c":
			m = m.closeDialog()
			m.note = "creation cancelled"
		}
		return m, nil, true
	case modeToggle, modeDelete:
		if m.confirmWord == "" { // simple question: only "y" goes ahead
			if key == "y" {
				next, cmd := m.runConfirmed()
				return next, cmd, true
			}
		} else {
			switch key {
			case "enter":
				if strings.TrimSpace(m.input) != m.confirmWord {
					m.formErr = "That does not match. Type " + m.confirmWord + ", or press esc to cancel."
					return m, nil, true
				}
				next, cmd := m.runConfirmed()
				return next, cmd, true
			case "esc", "ctrl+c":
			default:
				m.input, m.formErr = typeKey(m.input, k, 64), ""
				return m, nil, true
			}
		}
		m = m.closeDialog()
		m.note = "cancelled"
		return m, nil, true
	}
	if key == "c" && len(m.rows) > 0 {
		m, cmd := m.showQR(m.store.ClientConf(m.sel))
		return m, cmd, true
	}
	if key != "a" && key != "d" && key != "x" {
		return m, nil, false
	}
	switch {
	case key == "a" && m.store.Dir == "":
		m.note = "✕ peer creation needs the linuxserver config directory (use -c <config dir>)"
	case m.store.Conf == "":
		m.note = "✕ server config not found: read-only (use -c <config dir>)"
	case key == "a" && m.snap.PublicKey == "":
		m.note = "✕ server public key unknown: is the interface up?"
	case key == "a":
		m = m.closeDialog()
		m.mode = modeName
		m.wizardValues = make([]string, len(wizardLabels))
		m.suggest = m.store.Suggest()
	case len(m.rows) == 0:
		m.note = "no peers yet: press a to add one"
	case key == "d":
		m = m.openConfirm(modeToggle)
	default:
		m = m.openConfirm(modeDelete)
	}
	return m, nil, true
}

// prompt is the bottom line of an open dialog.
func (m Model) prompt() string {
	if m.searching {
		return " search: " + printable(m.filter) + "▏   enter keeps it · esc clears"
	}
	who := m.target.display()
	action := ""
	switch m.mode {
	case modeName:
		// keep the end of a long value visible while typing
		in := []rune(m.input)
		if room := m.width - 30; room > 8 && len(in) > room {
			in = append([]rune("…"), in[len(in)-room:]...)
		}
		return fmt.Sprintf(" %s (%d/%d): %s▏", wizardLabels[m.wizardStep], m.wizardStep+1, len(wizardLabels), string(in))
	case modeReview:
		return " create peer? y/n · esc edit"
	case modeToggle:
		action = "Disable " + who
		if m.target.peer.Disabled {
			action = "Enable " + who
		}
	case modeDelete:
		action = "DELETE " + who
	default:
		return ""
	}
	if m.confirmWord != "" {
		return fmt.Sprintf(" %s? type %q + enter: %s▏", action, m.confirmWord, m.input)
	}
	return " " + action + "? y/n"
}
