//go:build linux

package peers

import (
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/maksim-chmel/wgsee/internal/conf"
)

// ErrBusy means another process is changing the same config.
var ErrBusy = errors.New("another wgsee is changing this config, try again")

// guard protects one change from the first read of the config to the last
// write. It holds an exclusive lock on the config file, so that two instances
// cannot interleave, and delays SIGHUP, so that a dropped SSH session does not
// stop the change half way. The returned function must be called when done.
func (s Store) guard() (func(), error) {
	f, err := os.Open(s.Conf)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrBusy
		}
		return nil, fmt.Errorf("lock %s: %w", s.Conf, err)
	}
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP)
	return func() {
		f.Close() // releases the lock
		signal.Stop(hup)
		select {
		case <-hup: // deliver what was held back
			_ = syscall.Kill(os.Getpid(), syscall.SIGHUP)
		default:
		}
	}, nil
}

// checkDuplicateKeys refuses to work on a config in which a key appears twice:
// a change would reach only one of the blocks.
func checkDuplicateKeys(f *conf.File) error {
	seen := map[string]string{}
	for _, p := range f.Peers() {
		if p.Key == "" {
			continue
		}
		if first, ok := seen[p.Key]; ok {
			return fmt.Errorf("%s: peers %q and %q have the same public key, fix the file first", f.Path, first, p.Name)
		}
		seen[p.Key] = p.Name
	}
	return nil
}
