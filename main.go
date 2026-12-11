//go:build linux

// wgtui is a Linux-only terminal UI for monitoring and managing WireGuard.
package main

import (
	"errors"
	"flag"
	"fmt"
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

func main() {
	cfgDir := flag.String("c", "", "config directory (linuxserver/wireguard layout)")
	container := flag.String("container", "", "explicit Docker container name")
	dockerMode := flag.Bool("docker", false, "use WireGuard in a Docker container")
	manage := flag.Bool("manage", false, "enable peer and interface management")
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: wgtui [--docker] [--container NAME] [--manage] [-c DIR] [interface]\n\n")
		flag.PrintDefaults()
	}
	flag.Parse()

	if *showVersion {
		fmt.Println("wgtui", version)
		return
	}
	if runtime.GOOS != "linux" {
		fatal(errors.New("wgtui supports Linux only"))
	}
	if !*dockerMode && *container != "" {
		fatal(errors.New("--container requires --docker"))
	}
	if os.Geteuid() != 0 {
		fatal(netns.Sudo())
	}

	dev := flag.Arg(0)
	dir := *cfgDir
	if *dockerMode {
		containers, err := netns.Containers()
		if err != nil {
			fatal(err)
		}
		selected, err := netns.SelectContainer(containers, *container)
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
		if *manage {
			args = append(args, "--manage")
		}
		if dev != "" {
			args = append(args, dev)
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
	run(dev, dir, source, *manage)
}

func run(dev, dir, source string, manage bool) {
	client, err := wg.New()
	if err != nil {
		fatal(err)
	}
	defer client.Close()
	if dev == "" {
		if dev, err = client.DefaultDevice(); err != nil {
			fatal(err)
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
