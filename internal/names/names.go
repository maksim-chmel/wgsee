// Package names maps WireGuard public keys to human-readable peer names.
//
// Two sources are used. The directory layout of the linuxserver/wireguard
// image:
//
//	<config>/peer_<n>/publickey-peer_<n>
//
// and, as a fallback that also works for a plain wg-quick setup, the comment
// right below "[Peer]" in the server config ("# peer_phone").
package names

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/maksim-chmel/wgsee/internal/conf"
)

// Load returns a map of public key -> peer name from the config directory.
// A missing or empty directory yields an empty map.
func Load(dir string) map[string]string {
	out := map[string]string{}
	if dir == "" {
		return out
	}
	files, _ := filepath.Glob(filepath.Join(dir, "peer*", "publickey-*"))
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		key := strings.TrimSpace(string(b))
		if key == "" {
			continue
		}
		out[key] = displayName(filepath.Base(filepath.Dir(f)))
	}
	return out
}

// FromConf takes names from the comments of the server config's peers.
func FromConf(peers []conf.Peer) map[string]string {
	out := map[string]string{}
	for _, p := range peers {
		if p.Key == "" || p.Name == "" {
			continue
		}
		if n := displayName(p.Name); n != "" {
			out[p.Key] = n
		}
	}
	return out
}

// Merge returns the union of the maps; earlier maps win.
func Merge(maps ...map[string]string) map[string]string {
	out := map[string]string{}
	for i := len(maps) - 1; i >= 0; i-- {
		for k, v := range maps[i] {
			out[k] = v
		}
	}
	return out
}

func displayName(folder string) string {
	if n := strings.TrimPrefix(folder, "peer_"); n != "" {
		return n
	}
	return folder
}
