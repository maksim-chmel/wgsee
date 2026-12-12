//go:build linux

package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/see-tools/wgsee/internal/wg"
)

func TestParseArgs(t *testing.T) {
	cases := []struct {
		args []string
		want options
	}{
		{nil, options{}},
		{[]string{"-d", "-m"}, options{docker: true, manage: true}},
		{[]string{"--docker", "--manage", "wg0"}, options{docker: true, manage: true, dev: "wg0"}},
		{[]string{"-d", "--container", "wg", "-m"}, options{docker: true, manage: true, container: "wg"}},
		{[]string{"-c", "/srv/wg", "wg1"}, options{cfgDir: "/srv/wg", dev: "wg1"}},
		{[]string{"--version"}, options{version: true}},
		{[]string{"-m", "wg0"}, options{manage: true, dev: "wg0"}},
	}
	for _, c := range cases {
		got, err := parseArgs(c.args)
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%v: got %+v, %v; want %+v", c.args, got, err, c.want)
		}
	}
}

func TestJoinedShortFlags(t *testing.T) {
	for _, a := range []string{"-dm", "-md", "-ddm"} {
		got, err := parseArgs([]string{a})
		if err != nil || !got.docker || !got.manage {
			t.Errorf("%s: %+v %v", a, got, err)
		}
	}
	got, err := parseArgs([]string{"-dm", "wg0"})
	if err != nil || !got.docker || !got.manage || got.dev != "wg0" {
		t.Errorf("-dm wg0: %+v %v", got, err)
	}
	// A value is never split, and an unknown letter is still an error.
	if got, err := parseArgs([]string{"-c", "-dm"}); err != nil || got.cfgDir != "-dm" || got.docker {
		t.Errorf("-c -dm: %+v %v", got, err)
	}
	if got, err := parseArgs([]string{"-d", "--container", "-dm"}); err != nil || got.container != "-dm" || got.manage {
		t.Errorf("--container -dm: %+v %v", got, err)
	}
	for _, a := range []string{"-dx", "-dc", "-mm5"} {
		if _, err := parseArgs([]string{a}); err == nil {
			t.Errorf("%s must be rejected", a)
		}
	}
}

func TestShortFlagsAreTheSameAsLongOnes(t *testing.T) {
	for _, pair := range [][2]string{{"-d", "--docker"}, {"-m", "--manage"}, {"-d", "-docker"}} {
		short, e1 := parseArgs([]string{pair[0]})
		long, e2 := parseArgs([]string{pair[1]})
		if e1 != nil || e2 != nil || short != long {
			t.Errorf("%s and %s differ: %+v %v / %+v %v", pair[0], pair[1], short, e1, long, e2)
		}
	}
	if o, _ := parseArgs(nil); o.manage || o.docker {
		t.Fatal("management or Docker is on by default")
	}
}

func TestParseArgsRejectsMistakes(t *testing.T) {
	cases := map[string]struct {
		args []string
		want string
	}{
		"flag after the interface": {[]string{"wg0", "-m"}, "flags go before the interface name"},
		"long flag after it":       {[]string{"wg0", "--manage"}, "flags go before the interface name"},
		"two interfaces":           {[]string{"wg0", "wg1"}, "unexpected argument"},
		"container without docker": {[]string{"--container", "x"}, "requires --docker"},
		"unknown flag":             {[]string{"-x"}, "not defined"},
		"status with manage":       {[]string{"--status", "-m"}, "only read"},
		"json with joined flags":   {[]string{"--json", "-dm"}, "only read"},
	}
	for name, c := range cases {
		if _, err := parseArgs(c.args); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", name, err, c.want)
		}
	}
	if _, err := parseArgs([]string{"-h"}); !errors.Is(err, flag.ErrHelp) {
		t.Errorf("-h: %v", err)
	}
	if _, err := parseArgs([]string{"--help"}); !errors.Is(err, flag.ErrHelp) {
		t.Errorf("--help: %v", err)
	}
}

// The help text is written by hand, so it must not drift from the flags.
func TestHelpMentionsEveryFlag(t *testing.T) {
	var o options
	newFlagSet(&o).VisitAll(func(f *flag.Flag) {
		want := "--" + f.Name
		if len(f.Name) == 1 {
			want = "-" + f.Name
		}
		if !strings.Contains(usageText, want+" ") && !strings.Contains(usageText, want+",") {
			t.Errorf("help does not mention %s", want)
		}
	})
}

func TestHelpExamplesWork(t *testing.T) {
	n := 0
	for _, line := range strings.Split(usageText, "\n") {
		if !strings.HasPrefix(line, "  wgsee ") {
			continue
		}
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "wgsee ") || strings.Contains(line, "[") {
			continue
		}
		cmd, _, _ := strings.Cut(line, "  ") // the rest is the description
		if _, err := parseArgs(strings.Fields(cmd)[1:]); err != nil {
			t.Errorf("%q: %v", cmd, err)
		}
		n++
	}
	if n != 5 {
		t.Fatalf("found %d examples", n)
	}
}

func TestNoDeviceHint(t *testing.T) {
	host := noDeviceHint(wg.ErrNoDevice, "")
	if host == nil || !strings.Contains(host.Error(), "wgsee -d") || !strings.Contains(host.Error(), "this machine") {
		t.Errorf("host: %v", host)
	}
	box := noDeviceHint(fmt.Errorf("x: %w", wg.ErrNoDevice), "docker: wireguard")
	if !strings.Contains(box.Error(), "docker: wireguard") {
		t.Errorf("container: %v", box)
	}
	other := errors.New("permission denied")
	if noDeviceHint(other, "") != other {
		t.Error("another error must pass through unchanged")
	}
}

func TestTrustedPathHasOnlyAbsoluteDirectories(t *testing.T) {
	for _, dir := range strings.Split(trustedPath, ":") {
		if !strings.HasPrefix(dir, "/") || strings.Contains(dir, "..") {
			t.Errorf("%q is not an absolute directory", dir)
		}
	}
}

func TestStatusFlags(t *testing.T) {
	o, err := parseArgs([]string{"--json", "-d", "wg0"})
	if err != nil || !o.status || !o.json || !o.docker || o.manage || o.dev != "wg0" {
		t.Fatalf("%+v %v", o, err)
	}
	if o, err = parseArgs([]string{"--status"}); err != nil || !o.status || o.json {
		t.Fatalf("%+v %v", o, err)
	}
	if o, err = parseArgs(nil); err != nil || o.status {
		t.Fatalf("the dashboard is the default: %+v %v", o, err)
	}
}

func TestCheckFlag(t *testing.T) {
	o, err := parseArgs([]string{"--check", "wg0"})
	if err != nil || !o.check || !o.status || o.json || o.dev != "wg0" {
		t.Fatalf("--check is a --status with an exit status: %+v %v", o, err)
	}
	if o, err = parseArgs([]string{"--check", "--json", "-d", "--container", "wg"}); err != nil || !o.check || !o.json || !o.docker {
		t.Fatalf("%+v %v", o, err)
	}
	if _, err = parseArgs([]string{"--check", "--manage"}); err == nil {
		t.Fatal("--check only reads: it cannot be combined with --manage")
	}
	for _, want := range []string{"0 no warnings", "1 warnings", "2 it could not read"} {
		if !strings.Contains(usageText, want) {
			t.Errorf("the help must explain the exit status of --check: %q", want)
		}
	}
	for _, l := range strings.Split(usageText, "\n") {
		if len(l) > 90 {
			t.Errorf("help line is too long: %q", l)
		}
	}
}

// The man page is written by hand too: every flag and key must be in it.
func TestManPageMentionsEveryFlag(t *testing.T) {
	raw, err := os.ReadFile("man/wgsee.1")
	if err != nil {
		t.Fatal(err)
	}
	page := strings.ReplaceAll(string(raw), `\-`, "-")
	var o options
	newFlagSet(&o).VisitAll(func(f *flag.Flag) {
		want := "--" + f.Name
		if len(f.Name) == 1 {
			want = "-" + f.Name
		}
		if !strings.Contains(page, want) {
			t.Errorf("%s is not in the man page", want)
		}
	})
	lines := strings.Split(string(raw), "\n")
	hasLine := func(want string) bool {
		for _, l := range lines {
			if l == want {
				return true
			}
		}
		return false
	}
	for _, sec := range []string{".B f", ".SH EXIT STATUS", ".SH TRADEMARKS"} {
		if !hasLine(sec) {
			t.Errorf("the man page lacks %q", sec)
		}
	}
}
