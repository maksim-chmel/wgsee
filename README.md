[![ci](https://github.com/maksim-chmel/wgtui/actions/workflows/ci.yml/badge.svg)](https://github.com/maksim-chmel/wgtui/actions/workflows/ci.yml)
[![release](https://img.shields.io/github/v/release/maksim-chmel/wgtui)](https://github.com/maksim-chmel/wgtui/releases)
[![license](https://img.shields.io/github/license/maksim-chmel/wgtui)](LICENSE)
[![go](https://img.shields.io/github/go-mod/go-version/maksim-chmel/wgtui)](go.mod)
![platform](https://img.shields.io/badge/platform-linux-blue)

![wgtui in a terminal: peers, speeds, what needs attention, help](docs/demo.gif)
# wgtui

A Linux-only terminal UI for a quick look at your WireGuard server, and, only when you ask for it, for managing peers.

## Quick start

```sh
curl -fsSL https://raw.githubusercontent.com/maksim-chmel/wgtui/main/install.sh | sh   # install
wgtui                                                                                 # watch (read-only)
wgtui -dm                                                                             # WireGuard in Docker, with management
```

- The default is a read-only overview: wgtui shows the state and writes nothing.
- Management actions are available only with `--manage`.
- WireGuard in the Linux kernel is the default environment.
- Docker is opt-in with `--docker`; Podman is not supported.
- Docker containers are selected explicitly, never auto-detected or silently chosen.
- Peer creation uses an interactive wizard; client settings are supplied by the user.

## Install

```sh
curl -fsSL https://raw.githubusercontent.com/maksim-chmel/wgtui/main/install.sh | sh
```

On Debian and Ubuntu you can use the `.deb` from the [Releases](https://github.com/maksim-chmel/wgtui/releases) page instead (amd64 and arm64). It also suggests `qrencode`, which is needed to show QR codes:

```sh
sudo apt install ./wgtui_<version>_amd64.deb
```

Release files can be checked, see [Verifying a download](#verifying-a-download).

Or build from source (Go version specified in `go.mod`):

```sh
git clone https://github.com/maksim-chmel/wgtui && cd wgtui
make install
```

## Usage

`wgtui --help` prints the short version of this section, and `?` inside the dashboard shows the keys and what the panels mean. `-d` and `-m` are the short names of `--docker` and `--manage`; they behave the same. Flags go before the interface name (`wgtui -m wg0`, not `wgtui wg0 -m`; the second form is rejected). Short flags can be joined: `-dm` means `-d -m`.

```sh
wgtui                              # Linux kernel, read-only overview
wgtui wg0                          # a specific kernel interface
wgtui --status                     # print one reading and exit
wgtui --json                       # the same as JSON, for scripts
wgtui --manage                     # kernel manager
wgtui --manage wg0                 # manage a specific kernel interface

wgtui -d                           # short for --docker; -m is short for --manage
wgtui --docker                     # choose a running Docker container from a list (arrows, Enter)
wgtui --docker --container wg      # explicitly select a Docker container
wgtui --docker --manage            # Docker manager
wgtui --docker --container wg --manage

wgtui -c /path/to/config           # explicit linuxserver/wireguard config directory
wgtui --docker --container wg -c /path/to/config
```

`--container` requires `--docker`. Without `--container`, Docker mode shows a list to pick from with the arrow keys and Enter, and requires an explicit selection, even if only one container is running. The selected container must expose a WireGuard interface. If the selected environment has multiple WireGuard interfaces, specify the interface name as the positional argument. Docker mode requires the Docker CLI and `nsenter` (from `util-linux`).

The program requests root through `sudo` when needed. Kernel mode never probes Docker. Docker mode never falls back to the host. The config directory is not guessed; supply `-c` if it cannot be resolved from the selected container's `/config` mount.

`--status` and `--json` print the state once and exit, with no dashboard: a table, or JSON with the interface, the peers (status `online`, `idle`, `never` or `disabled`, last handshake, endpoint, allowed IPs, traffic) and the list of things that need attention. They only read, so they cannot be combined with `--manage`. Without a terminal, pass the interface name (and `--container NAME` for Docker): there is nobody to answer a question.

## Modes

### Overview (default, read-only)

The overview is for a quick look, not for monitoring: it reads WireGuard state and peer names, refreshes every two seconds, and keeps nothing on disk. Management hotkeys are not registered in this mode.

What the screen shows:

- **Server panel:** interface, port, online peers of all, MTU, fwmark (if set), total traffic, current speed and a graph of the last two minutes.
- **Peer list:** status dot, name, current speed and the time since the last handshake.
- **Details:** allowed IPs, endpoint (and how often it changed), handshake age and clock time, keepalive, time of the last traffic, download and upload speed with graphs, peak and average over the graph window (up to two minutes), totals, traffic since wgtui started, public key.
- **Needs attention**, **Most traffic**, **Server details** and **Events** (wide windows only, from 80 columns). They share the space the details leave free and give it back when the window is smaller:
  - *Needs attention* lists what is worth a look: peers that never connected, peers silent for more than 7 days, peers that the interface and the config disagree about (running but not in the config, so lost at restart; in the config but not running), and how many peers are disabled. When there is nothing, it says so.
  - *Most traffic* ranks peers by all the traffic they have had.
  - *Server details* shows the public key, the port, the subnet and how many of its addresses are used, the next free address, the config file and where the data comes from.
  - *Events* shows connections, idle peers and endpoint changes seen since wgtui started. It appears only when there are some.

Speeds, graphs, "last traffic" and "this session" are computed by wgtui from the kernel's counters while it runs. They are kept in memory only and start from zero each time wgtui is started, so "last traffic: none since wgtui started" means nothing moved while you were watching, not that the peer was never used.

The first speeds appear after about half a second, not after two. Keys: `↑↓` select, `/` search by name, key or address (Enter keeps the search, Esc clears it), `s` cycle the order (name, last seen, traffic), `q` quit.

### Manager (`--manage`)

Manager adds peer creation, enable/disable, delete, and QR display. Changes require explicit confirmation where applicable. Management is switched on only by the flag at launch; there is no key that turns it on inside the program.

## What wgtui changes

Without `--manage`, nothing: the overview and `--status` only read the interface, the config and the peer names. With `--manage`, only these actions change anything, each after you confirm it:

| Action | Config file | Running interface | Routes | Other files |
|--------|-------------|-------------------|--------|-------------|
| Add peer | adds a `[Peer]` block | adds the peer | adds a route per allowed IP (not for `0.0.0.0/0`) | creates `peer_<name>/` (mode 0700) with the client config (0600) and `publickey-peer_<name>` |
| Disable peer | comments the block out with `#off#` | removes the peer | removes routes no other enabled peer uses | none |
| Enable peer | removes `#off#` | adds the peer | adds the routes | none |
| Delete peer | removes the block | removes the peer | removes routes no other enabled peer uses | removes `peer_<name>/` (moved aside first, deleted at the end) |
| Show QR | none | none | none | none; runs `qrencode` on the client config |

Before each change the config is saved as `<config>.bak`, the file is locked while wgtui works, and if a step fails the earlier steps are undone. The running interface is changed through the kernel's WireGuard interface (the same one `wg` uses) and routes with `ip route`. wgtui does not restart the interface, change the firewall or touch any other file.

### Add peer wizard

The wizard asks for:

1. Peer name.
2. Client IPv4 address (`/32`).
3. Server endpoint (`host:port`).
4. DNS addresses (optional, comma-separated).
5. Client `AllowedIPs` (comma-separated CIDRs).
6. PersistentKeepalive seconds (optional).

Each field is checked when you press Enter. Tab fills in a suggested value; nothing is filled in silently. Esc goes back one step. The review screen warns about settings that are valid but suspicious.

Keys are generated by wgtui. The server-side `AllowedIPs` is always the selected client's `/32`, independently of the client's routing choice.

Peer creation currently requires the linuxserver/wireguard config directory layout. Provide it with `-c` or ensure the selected Docker container has a `/config` mount.

## Limitations

- Linux only. WireGuard in the kernel, or in a Docker container; Podman is not supported.
- Creating peers needs the linuxserver/wireguard layout (`/config/wg_confs`, `peer_<name>`). The overview works with any WireGuard interface.
- Speeds, graphs and events are measured while wgtui runs and are not saved.
- In Docker mode, `-c` is taken as given: wgtui does not check that the directory belongs to the chosen container.
- As root, wgtui finds `docker`, `nsenter`, `ip` and `qrencode` only in the system directories (`/usr/local/sbin`, `/usr/local/bin`, `/usr/sbin`, `/usr/bin`, `/sbin`, `/bin`, `/snap/bin`).

See [SECURITY.md](SECURITY.md) to report a problem.

## Verifying a download

`install.sh` checks the SHA256 of the archive against `checksums.txt` for you. For a manual download, `checksums.txt` is signed with cosign by the release workflow. Download `checksums.txt`, `checksums.txt.sigstore.json` and your file into one directory, then:

```sh
cosign verify-blob \
  --certificate-identity 'https://github.com/maksim-chmel/wgtui/.github/workflows/release.yml@refs/tags/v0.1.0' \
  --certificate-oidc-issuer 'https://token.actions.githubusercontent.com' \
  --bundle checksums.txt.sigstore.json checksums.txt
sha256sum --check --ignore-missing checksums.txt
```

Use the tag of the release you downloaded in place of `v0.1.0`. `apt` does not check a `.deb` installed from a file, so this is the check that covers it.

## Protection against mistakes

- Deleting a peer requires typing its name.
- If your SSH session goes through a peer, it is marked `(you)`, and disabling or deleting it requires typing its name.
- A server config that cannot be read is reported on screen.
- In Docker, a warning is shown when `PEERS` is set, because the container may regenerate its configs.
- Enabling a peer is refused when another peer now uses its address.
- A confirmation is cancelled if its peer changes while the question is open.
- Only one instance can change a config at a time.
- A dropped SSH session (`SIGHUP`) does not stop a change half way.
- A config with a duplicated public key is not changed.
- Keys are ignored while the window is too small to show a question (under 44x18).
- Names, keys and addresses read from files are drawn with control characters replaced by `?`, so a file cannot send commands to your terminal.

The SSH check is a best effort: it can miss sessions inside a long-running `tmux` or `screen`.

## Screen

The server summary and the peer list are on the left, the selected peer's details on the right. Below 80 columns the panels are stacked.

## Keys

| Key | Overview | Manager |
|-----|---------|---------|
| ↑/↓, j/k | Select peer | Select peer |
| PgUp/PgDn, g/G | Page / jump | Page / jump |
| ? or h | Help | Help |
| / | Search | Search |
| s | Change the order | Change the order |
| q | Quit | Quit |
| a | — | Add peer wizard |
| d | — | Enable/disable |
| x | — | Delete |
| c | — | Show QR |

A peer is online (green) if its last handshake is under 3 minutes old (WireGuard renews a live session about every 2 minutes), stale (yellow) if older, and never connected (grey) otherwise.

## Development

```sh
make check
make cover
```

`make integration` runs the add, disable, enable and delete cycle on a real WireGuard interface inside a throwaway network namespace (needs root and the `wireguard` kernel module). CI runs it too.

Peer changes are tested against a fake kernel interface and temporary configuration directories; tests do not require root or a running WireGuard interface.

## License

MIT
