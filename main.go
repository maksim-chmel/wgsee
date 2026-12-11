//go:build linux

// wgtui is a Linux-only terminal UI for monitoring and managing WireGuard.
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

	"github.com/maksim-chmel/wgtui/internal/netns"
	"github.com/maksim-chmel/wgtui/internal/ui"
	"github.com/maksim-chmel/wgtui/internal/wg"
)

var version = "dev"

const (
	envInner  = "WGTUI_INNER"
	envSource = "WGTUI_SRC"
)

// trustedPath is where root looks for the programs wgtui runs. A Docker that is
// installed elsewhere is not found, and wgtui says "docker CLI not found".
const trustedPath = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin:/snap/bin"

const usageText = `wgtui - watch and manage WireGuard from the terminal

Usage:
  wgtui [flags] [interface]

Examples:
  wgtui           watch WireGuard on this machine (read-only)
  wgtui -d        watch WireGuard in a Docker container (you pick from a list)
  wgtui -d -m     the same, and allow adding, disabling and deleting peers

Flags:
  -d, --docker       use WireGuard in a Docker container
  -m, --manage       allow changes; without it wgtui never modifies anything
                     (-dm means -d -m)
      --container    name of the Docker container, instead of picking from a list (needs -d)
  -c DIR             config directory in the linuxserver/wireguard layout
                     (found from the container's /config mount when you use -d)
      --version      print the version and exit

Flags go before the interface name: wgtui -m wg0
`

// options are the settings given on the command line.
type options struct {
	cfgDir, container, dev string
	docker, manage         bool
	version                bool
}

func newFlagSet(o *options) *flag.FlagSet {
	fs := flag.NewFlagSet("wgtui", flag.ContinueOnError)
	fs.SetOutput(io.Discard) // main reports errors itself
	fs.StringVar(&o.cfgDir, "c", "", "")
	fs.StringVar(&o.container, "container", "", "")
	fs.BoolVar(&o.docker, "docker", false, "")
	fs.BoolVar(&o.docker, "d", false, "") // short name of --docker
	fs.BoolVar(&o.manage, "manage", false, "")
	fs.BoolVar(&o.manage, "m", false, "") // short name of --manage
	fs.BoolVar(&o.version, "version", false, "")
	return fs
}

// parseArgs reads the command line. A flag after the interface name would be
// ignored by the flag package, and "wgtui wg0 --manage" would quietly start in
// read-only mode, so anything left over is an error.
func parseArgs(args []string) (options, error) {
	args = splitShort(args)
	var o options
	fs := newFlagSet(&o)
	if err := fs.Parse(args); err != nil {
		return o, err
	}
	switch {
	case fs.NArg() > 1:
		return o, fmt.Errorf("unexpected argument %q: flags go before the interface name, e.g. wgtui -m wg0", fs.Arg(1))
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
		fmt.Fprintf(os.Stderr, "wgtui: %v\nTry: wgtui --help\n", err)
		os.Exit(2)
	}

	if o.version {
		fmt.Println("wgtui", version)
		return
	}
	if runtime.GOOS != "linux" {
		fatal(errors.New("wgtui supports Linux only"))
	}
	if os.Geteuid() != 0 {
		fatal(netns.Sudo())
	}
	// From here on wgtui is root and starts docker, nsenter, ip and qrencode by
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
	run(o.dev, dir, source, o.manage)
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
		return errors.New("no WireGuard interface found on this machine.\nIs WireGuard running in Docker? Try: wgtui -d")
	}
	return fmt.Errorf("no WireGuard interface found in %s.\nIs it the right container? Run wgtui -d to pick another one", source)
}

func run(dev, dir, source string, manage bool) {
	client, err := wg.New()
	if err != nil {
		fatal(err)
	}
	defer client.Close()
	if dev == "" {
		if dev, err = client.DefaultDevice(); err != nil {
			fatal(noDeviceHint(err, source))
		}
	}
	model := ui.New(client, dev, dir, source, manage)
	if _, name, ok := strings.Cut(source, ": "); ok && manage && netns.ServerMode(name) {
		model.Warning = "PEERS is set: the container may overwrite changes made here"
	}
	if _, err := tea.NewProgram(model, tea.WithAltScreen()).Run(); err != nil {
		fatal(err)
	}
}

func fatal(err error) {
	if err == nil {
		err = errors.New("unexpected exit")
	}
	fmt.Fprintln(os.Stderr, "wgtui:", err)
	os.Exit(1)
}
