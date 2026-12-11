//go:build linux

package peers

import (
	"errors"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestChangeIsRefusedWhileAnotherHoldsTheLock(t *testing.T) {
	e := newEnv(t)
	release, err := e.store.guard()
	if err != nil {
		t.Fatal(err)
	}
	before := e.readConf()
	if _, _, err := e.add("tablet", e.srvPub.String()); !errors.Is(err, ErrBusy) {
		t.Fatalf("err %v", err)
	}
	if e.readConf() != before {
		t.Fatal("config changed")
	}
	release()
	if _, _, err := e.add("tablet", e.srvPub.String()); err != nil {
		t.Fatalf("lock not released: %v", err)
	}
}

func TestDuplicateKeysAreRefused(t *testing.T) {
	e := newEnv(t)
	pub, _, err := e.add("tablet", e.srvPub.String())
	if err != nil {
		t.Fatal(err)
	}
	e.writeConf(e.readConf() + "\n[Peer]\n# peer_copy\nPublicKey = " + pub + "\nAllowedIPs = 10.13.13.99/32\n")
	before := e.readConf()
	for _, change := range []func(string) error{e.store.Toggle, e.store.Delete} {
		if err := change(pub); err == nil || !strings.Contains(err.Error(), "same public key") {
			t.Fatalf("err %v", err)
		}
	}
	if e.readConf() != before {
		t.Fatal("config changed")
	}
}

// A hangup during a change is held back and delivered once the change is done:
// the session is gone, so the program must still end, but not half way.
func TestHangupIsDeliveredAfterTheChange(t *testing.T) {
	// Our own subscription keeps the process alive when release sends the
	// signal again, and lets the test count what was delivered.
	seen := make(chan os.Signal, 4)
	signal.Notify(seen, syscall.SIGHUP)
	defer signal.Stop(seen)

	e := newEnv(t)
	release, err := e.store.guard()
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(os.Getpid(), syscall.SIGHUP); err != nil {
		t.Fatal(err)
	}
	waitFor(t, seen, 1, "the hangup")
	release()
	waitFor(t, seen, 1, "the hangup, delivered again after the change")

	// without a hangup nothing is sent
	release, err = e.store.guard()
	if err != nil {
		t.Fatal(err)
	}
	release()
	select {
	case <-seen:
		t.Fatal("a signal was sent although none arrived")
	case <-time.After(100 * time.Millisecond):
	}
}

func waitFor(t *testing.T, ch <-chan os.Signal, n int, what string) {
	t.Helper()
	for i := 0; i < n; i++ {
		select {
		case <-ch:
		case <-time.After(2 * time.Second):
			t.Fatalf("did not see %s", what)
		}
	}
}
