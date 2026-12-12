//go:build linux

// wgsee is a Linux-only terminal UI: see your WireGuard server at a glance.
// It changes nothing unless it is started with --manage.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/see-tools/wgsee/internal/netns"
	"github.com/see-tools/wgsee/internal/ui"
	"github.com/see-tools/wgsee/internal/wg"
)

var version = "dev"

const (
	envInner  = "WGSEE_INNER"
	envSource = "WGSEE_SRC"
)

// trustedPath is where root looks for the programs wgsee runs. A Docker that is
// installed elsewhere is not found, and wgsee says "docker CLI not found".
const trustedPath = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin:/snap/bin"

const usageText = `wgsee - see your WireGuard server at a glance. Nothing changes unless you say so.

Usage:
  wgsee [flags] [interface]

Examples:
  wgsee           look at WireGuard on this machine (read-only)
  wgsee -d        look at WireGuard in a Docker container (you pick it from a list)
  wgsee -d -m     the same, and allow adding, disabling and deleting peers
  wgsee --status  print one reading and exit (--json for scripts)
  wgsee --check   for cron and scripts: the exit status says if all is well

Where WireGuard runs:
  -d, --docker       in a Docker container; wgsee shows a list to choose from
      --container    the container's name, instead of the list (needs -d)
  -c DIR             config directory in the linuxserver/wireguard layout
                     (with -d it is found from the container's /config mount)

What wgsee does:
  (nothing)          shows the dashboard and never changes anything
  -m, --manage       allows adding, disabling, enabling and deleting peers
                     (-dm means -d -m); there is no way to switch it on later
      --status       prints the state once and exits, without the dashboard
      --json         the same as JSON for scripts (implies --status)
      --check        --status, and the exit status tells: 0 no warnings, 1 warnings,
                     2 it could not read WireGuard (notes are not warnings)

Other:
  -h, --help         show this help
      --version      print the version and exit

In the dashboard, press ? for the keys and what the panels mean.

Notes:
  Flags go before the interface name: wgsee -m wg0
  With several interfaces the dashboard asks which one; a script must name it.
  Exit status: 0 success, 1 error, 2 wrong command line. With --check see above.
  Documentation: https://github.com/see-tools/wgsee#readme
`

// options are the settings given on the command line.
type options struct {
	cfgDir, container, dev string
	docker, manage         bool
	status, json, check    bool
	version                bool
}

func newFlagSet(o *options) *flag.FlagSet {
	fs := flag.NewFlagSet("wgsee", flag.ContinueOnError)
	fs.SetOutput(io.Discard) // main reports errors itself
	fs.StringVar(&o.cfgDir, "c", "", "")
	fs.StringVar(&o.container, "container", "", "")
	fs.BoolVar(&o.docker, "docker", false, "")
	fs.BoolVar(&o.docker, "d", false, "") // short name of --docker
	fs.BoolVar(&o.manage, "manage", false, "")
	fs.BoolVar(&o.manage, "m", false, "") // short name of --manage
	fs.BoolVar(&o.status, "status", false, "")
	fs.BoolVar(&o.json, "json", false, "")
	fs.BoolVar(&o.check, "check", false, "")
	fs.BoolVar(&o.version, "version", false, "")
	return fs
}

// parseArgs reads the command line. A flag after the interface name would be
// ignored by the flag package, and "wgsee wg0 --manage" would quietly start in
// read-only mode, so anything left over is an error.
func parseArgs(args []string) (options, error) {
	args = splitShort(args)
	var o options
	fs := newFlagSet(&o)
	if err := fs.Parse(args); err != nil {
		return o, err
	}
	o.status = o.status || o.json || o.check
	switch {
	case o.status && o.manage:
		return o, errors.New("--status, --json and --check only read; they cannot be combined with --manage")
	case fs.NArg() > 1:
		return o, fmt.Errorf("unexpected argument %q: flags go before the interface name, e.g. wgsee -m wg0", fs.Arg(1))
	case o.container != "" && !o.docker:
		return o, errors.New("--container requires --docker")
	}
	o.dev = fs.Arg(0)
	return o, nil
}

// splitShort turns "-dm" into "-d", "-m". Only the yes/no short flags can be
// joined; anything else (-c takes a value) is left for the flag package to judge.
func splitShort(args []string) []string {
	var out []string
	skip := -1
	for i, a := range args {
		if i == skip { // already copied as a value
			continue
		}
		if a == "--" { // nothing after this is a flag
			return append(out, args[i:]...)
		}
		if a == "-c" || a == "--container" || a == "-container" { // the next word is a value
			out = append(out, a)
			if i+1 < len(args) {
				out = append(out, args[i+1])
				skip = i + 1
			}
			continue
		}
		if len(a) > 2 && a[0] == '-' && a[1] != '-' && strings.Trim(a[1:], "dm") == "" {
			for _, c := range a[1:] {
				out = append(out, "-"+string(c))
			}
			continue
		}
		out = append(out, a)
	}
	return out
}

func main() {
	o, err := parseArgs(os.Args[1:])
	switch {
	case errors.Is(err, flag.ErrHelp):
		fmt.Print(usageText)
		return
	case err != nil:
		fmt.Fprintf(os.Stderr, "wgsee: %v\nTry: wgsee --help\n", err)
		os.Exit(2)
	}

	if o.version {
		fmt.Println("wgsee", version)
		return
	}
	if o.check {
		failCode = 2 // for a script "could not read" must differ from "warnings" (1)
	}
	if runtime.GOOS != "linux" {
		fatal(errors.New("wgsee supports Linux only"))
	}
	if os.Geteuid() != 0 {
		fatal(netns.Sudo())
	}
	// From here on wgsee is root and starts docker, nsenter, ip and qrencode by
	// name. Look for them only where the system keeps them, never in a
	// directory taken from the caller's environment.
	os.Setenv("PATH", trustedPath)

	dir := o.cfgDir
	if o.docker {
		containers, err := netns.Containers()
		if err != nil {
			fatal(err)
		}
		selected, err := chooseContainer(containers, o.container)
		if err != nil {
			fatal(err)
		}
		if dir == "" {
			dir = netns.ConfigMount(selected.Name)
		}
		var args []string
		if dir != "" {
			args = append(args, "-c", dir)
		}
		if o.manage {
			args = append(args, "--manage")
		}
		if o.json {
			args = append(args, "--json")
		}
		if o.check {
			args = append(args, "--check")
		}
		if o.status && !o.json && !o.check {
			args = append(args, "--status")
		}
		if o.dev != "" {
			args = append(args, o.dev)
		}
		if err := netns.Enter(selected.PID, "docker: "+selected.Name, args); err != nil {
			fatal(err)
		}
		return
	}

	source := ""
	if os.Getenv(envInner) == "1" {
		source = os.Getenv(envSource)
	}
	run(o, dir, source)
}

// chooseContainer returns the container named with --container, or lets the
// user pick one from a list. Even a single container is not taken silently.
func chooseContainer(list []netns.Container, name string) (netns.Container, error) {
	if len(list) == 0 {
		return netns.Container{}, errors.New("no running Docker containers found")
	}
	if name != "" {
		return netns.FindContainer(list, name)
	}
	choices := make([]ui.Choice, len(list))
	for i, c := range list {
		choices[i] = ui.Choice{Title: c.Name, Detail: fmt.Sprintf("PID %d", c.PID)}
	}
	i, err := ui.Pick("Select Docker container", choices)
	switch {
	case errors.Is(err, ui.ErrCancelled):
		return netns.Container{}, errors.New("no container chosen")
	case err != nil:
		return netns.Container{}, fmt.Errorf("%w (without a terminal, pass --container NAME)", err)
	}
	return list[i], nil
}

// noDeviceHint says what to try when there is no WireGuard interface. Someone
// whose WireGuard runs in a container sees nothing on the host and would
// otherwise not know where to go next.
func noDeviceHint(err error, source string) error {
	if !errors.Is(err, wg.ErrNoDevice) {
		return err
	}
	if source == "" {
		return errors.New("no WireGuard interface found on this machine.\nIs WireGuard running in Docker? Try: wgsee -d")
	}
	return fmt.Errorf("no WireGuard interface found in %s.\nIs it the right container? Run wgsee -d to pick another one", source)
}

func run(o options, dir, source string) {
	client, err := wg.New()
	if err != nil {
		fatal(err)
	}
	defer client.Close()
	dev := o.dev
	if dev == "" {
		if dev, err = chooseDevice(client, source, o.status); err != nil {
			fatal(err)
		}
	}
	if o.status {
		warns, err := ui.Status(client, dev, dir, source, o.json, os.Stdout)
		if err != nil {
			fatal(err)
		}
		if o.check && warns > 0 {
			os.Exit(1)
		}
		return
	}
	model := ui.New(client, dev, dir, source, o.manage)
	if _, name, ok := strings.Cut(source, ": "); ok && o.manage && netns.ServerMode(name) {
		model.Warning = "PEERS is set: the container may overwrite changes made here"
	}
	if _, err := tea.NewProgram(model, tea.WithAltScreen()).Run(); err != nil {
		fatal(err)
	}
}

// chooseDevice finds the interface to show. With several, the dashboard asks;
// a script (--status) must name one, because nobody is there to answer.
func chooseDevice(c *wg.Client, source string, script bool) (string, error) {
	names, err := c.Devices()
	if err != nil {
		return "", err
	}
	switch {
	case len(names) == 0:
		return "", noDeviceHint(wg.ErrNoDevice, source)
	case len(names) == 1:
		return names[0], nil
	case script:
		return "", fmt.Errorf("multiple WireGuard interfaces found (%s); specify one on the command line", strings.Join(names, ", "))
	}
	choices := make([]ui.Choice, len(names))
	for i, n := range names {
		choices[i] = ui.Choice{Title: n}
	}
	i, err := ui.Pick("Select WireGuard interface", choices)
	switch {
	case errors.Is(err, ui.ErrCancelled):
		return "", errors.New("no interface chosen")
	case err != nil:
		return "", fmt.Errorf("multiple WireGuard interfaces found (%s); specify one on the command line", strings.Join(names, ", "))
	}
	return names[i], nil
}

// failCode is the exit status of an error: 1, and 2 with --check.
var failCode = 1

func fatal(err error) {
	if err == nil {
		err = errors.New("unexpected exit")
	}
	fmt.Fprintln(os.Stderr, "wgsee:", err)
	os.Exit(failCode)
}
