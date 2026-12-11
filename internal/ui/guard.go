package ui

import (
	"bytes"
	"net/netip"
	"os"
	"strconv"
	"strings"

	"github.com/maksim-chmel/wgsee/internal/wg"
)

// sshClient returns the address of the SSH client this program is being run
// from, or the zero Addr. sudo drops SSH_CONNECTION from the environment, so
// the parent processes are searched as well.
func sshClient() netip.Addr {
	if a := parseSSH(os.Getenv("SSH_CONNECTION")); a.IsValid() {
		return a
	}
	pid := os.Getppid()
	for i := 0; i < 16 && pid > 1; i++ {
		dir := "/proc/" + strconv.Itoa(pid)
		env, _ := os.ReadFile(dir + "/environ")
		for _, kv := range bytes.Split(env, []byte{0}) {
			if v, ok := strings.CutPrefix(string(kv), "SSH_CONNECTION="); ok {
				return parseSSH(v)
			}
		}
		stat, err := os.ReadFile(dir + "/stat")
		if err != nil {
			break
		}
		// "pid (command) state ppid ..."; the command may contain spaces
		f := strings.Fields(string(stat[bytes.LastIndexByte(stat, ')')+1:]))
		if len(f) < 2 {
			break
		}
		pid, _ = strconv.Atoi(f[1])
	}
	return netip.Addr{}
}

func parseSSH(v string) netip.Addr {
	f := strings.Fields(v)
	if len(f) == 0 {
		return netip.Addr{}
	}
	a, err := netip.ParseAddr(f[0])
	if err != nil {
		return netip.Addr{}
	}
	return a.Unmap()
}

// carriesSSH reports whether the user's own SSH session goes through the peer.
func (m Model) carriesSSH(p wg.Peer) bool {
	if !m.sshFrom.IsValid() || p.Disabled {
		return false
	}
	for _, raw := range p.AllowedIPs {
		x, err := netip.ParsePrefix(raw)
		if err == nil && x.Bits() > 0 && x.Contains(m.sshFrom) {
			return true
		}
	}
	return false
}
