//go:build linux

// Package netns helps wgtui find WireGuard interfaces that live in the
// network namespace of a container, and re-run itself inside that namespace.
package netns

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

// Container is a running container and the PID of its init process.
type Container struct {
	Name string
	PID  int
}

// Containers lists running Docker containers.
func Containers() ([]Container, error) {
	cli, err := dockerCLI()
	if err != nil {
		return nil, err
	}
	out, err := exec.Command(cli, "ps", "-q").Output()
	if err != nil {
		return nil, fmt.Errorf("%s ps: %w", cli, err)
	}
	ids := strings.Fields(string(out))
	if len(ids) == 0 {
		return nil, nil
	}
	args := append([]string{"inspect", "-f", "{{.State.Pid}} {{.Name}}"}, ids...)
	out, err = exec.Command(cli, args...).Output()
	if err != nil {
		return nil, fmt.Errorf("%s inspect: %w", cli, err)
	}
	return parseInspect(string(out)), nil
}

func dockerCLI() (string, error) {
	if _, err := exec.LookPath("docker"); err != nil {
		return "", errors.New("docker CLI not found")
	}
	return "docker", nil
}

func parseInspect(s string) []Container {
	var list []Container
	for _, line := range strings.Split(s, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		pid, err := strconv.Atoi(f[0])
		if err != nil || pid <= 0 {
			continue
		}
		list = append(list, Container{Name: strings.TrimPrefix(f[1], "/"), PID: pid})
	}
	return list
}

// SelectContainer requires an explicit container choice. A single candidate is
// still confirmed interactively; the application never silently picks one.
func SelectContainer(list []Container, name string) (Container, error) {
	if name != "" {
		for _, c := range list {
			if c.Name == name {
				return c, nil
			}
		}
		return Container{}, fmt.Errorf("Docker container %q is not running", name)
	}
	if len(list) == 0 {
		return Container{}, errors.New("no running Docker containers found")
	}
	fmt.Println("Select Docker container:")
	for i, c := range list {
		fmt.Printf("  %d) %s (PID %d)\n", i+1, c.Name, c.PID)
	}
	fmt.Print("Choice: ")
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && len(strings.TrimSpace(line)) == 0 {
		return Container{}, err
	}
	n, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil || n < 1 || n > len(list) {
		return Container{}, errors.New("invalid container selection")
	}
	return list[n-1], nil
}

// ConfigMount returns the host directory that is mounted at /config in the
// container (where linuxserver/wireguard keeps its files), or "" if there is none.
func ConfigMount(name string) string {
	cli, err := dockerCLI()
	if err != nil {
		return ""
	}
	format := `{{range .Mounts}}{{if eq .Destination "/config"}}{{.Source}}{{end}}{{end}}`
	out, err := exec.Command(cli, "inspect", "-f", format, name).Output()
	if err != nil {
		return ""
	}
	dir := strings.TrimSpace(string(out))
	if st, err := os.Stat(dir); dir == "" || err != nil || !st.IsDir() {
		return ""
	}
	return dir
}

// ServerMode reports whether a linuxserver/wireguard container generates its
// configs from PEERS. It then rewrites wg0.conf when its variables change,
// which discards changes made by hand or by wgtui.
func ServerMode(name string) bool {
	cli, err := dockerCLI()
	if err != nil {
		return false
	}
	out, err := exec.Command(cli, "inspect", "-f", "{{range .Config.Env}}{{println .}}{{end}}", name).Output()
	return err == nil && hasPeers(string(out))
}

func hasPeers(env string) bool {
	for _, line := range strings.Split(env, "\n") {
		if v, ok := strings.CutPrefix(line, "PEERS="); ok && strings.TrimSpace(v) != "" {
			return true
		}
	}
	return false
}

// Enter replaces the current process with this same program running inside
// the network namespace of pid. It only returns on error.
func Enter(pid int, source string, args []string) error {
	nsenter, err := exec.LookPath("nsenter")
	if err != nil {
		return errors.New("nsenter not found (install util-linux)")
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	argv := append([]string{"nsenter", "-t", strconv.Itoa(pid), "-n", "--", self}, args...)
	env := make([]string, 0, len(os.Environ())+2)
	for _, item := range os.Environ() {
		if strings.HasPrefix(item, "WGTUI_INNER=") || strings.HasPrefix(item, "WGTUI_SRC=") {
			continue
		}
		env = append(env, item)
	}
	env = append(env, "WGTUI_INNER=1", "WGTUI_SRC="+source)
	return syscall.Exec(nsenter, argv, env)
}

// Sudo replaces the current process with this program run through sudo.
// It only returns on error.
func Sudo() error {
	sudo, err := exec.LookPath("sudo")
	if err != nil {
		return errors.New("root privileges are required: run wgtui as root")
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	argv := append([]string{"sudo", self}, os.Args[1:]...)
	return syscall.Exec(sudo, argv, os.Environ())
}
