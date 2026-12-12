<div align="center">

# wgsee

**See your WireGuard server at a glance. Nothing changes unless you say so.**

[![CI](https://github.com/see-tools/wgsee/actions/workflows/ci.yml/badge.svg)](https://github.com/see-tools/wgsee/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/see-tools/wgsee?sort=semver&color=7C5CE0)](https://github.com/see-tools/wgsee/releases)
[![License: MIT](https://img.shields.io/github/license/see-tools/wgsee?color=7C5CE0)](LICENSE)
[![Go version](https://img.shields.io/github/go-mod/go-version/see-tools/wgsee?color=7C5CE0)](go.mod)
![Platform: Linux](https://img.shields.io/badge/platform-linux-7C5CE0)
![Default mode: read-only](https://img.shields.io/badge/default-read--only-7C5CE0)
[![Signed releases](https://img.shields.io/badge/releases-signed%20with%20cosign-7C5CE0)](#verifying-a-download)

[Quick start](#quick-start) · [Principles](#principles) · [Install](#install) · [Usage](#usage) · [Modes](#modes) · [What wgsee changes](#what-wgsee-changes) · [Limitations](#limitations)

<img src="docs/demo.gif" alt="wgsee: a list of peers with their speeds, the selected peer's details, what needs attention, the peers with the most traffic and the server details" width="860">

</div>

A Linux terminal UI that shows who is connected, how much each peer transfers and what needs attention. It only reads, unless you start it with `--manage`.

## At a glance

| You want to know | wgsee shows |
| --- | --- |
| Who is connected right now? | A peer list with a status dot, current speed and the time since the last handshake |
| Who uses the most traffic? | Totals, current speed with graphs, peak and average, and a ranking of the peers |
| What needs a look? | Peers that never connected or have been silent for over 7 days, and peers that the interface and the config disagree about |
| Is WireGuard in Docker? | `wgsee -d`: pick the container from a list; wgsee never picks one for you |
| Can I add or remove peers? | Yes, but only if you start it with `-m`. Every change is listed below, confirmed, and the config is saved as `.bak` first |
| Can I use it in a script? | `--status` for a table, `--json` for scripts, `--check` for cron: the exit status says if anything is wrong |

## Quick start

```sh
curl -fsSL https://raw.githubusercontent.com/see-tools/wgsee/main/install.sh | sh   # install
wgsee                                                                                 # watch (read-only)
wgsee -dm                                                                             # WireGuard in Docker, with management
```

- The default is a read-only overview: wgsee shows the state and writes nothing.
- Management actions are available only with `--manage`.
- WireGuard in the Linux kernel is the default environment.
- Docker is opt-in with `--docker`; Podman is not supported.
- Docker containers are selected explicitly, never auto-detected or silently chosen.
- Peer creation uses an interactive wizard; client settings are supplied by the user.

## Principles

- **It looks; it does not change.** Without `--manage`, wgsee writes nothing: not to your config, not to the interface, not to its own files. A test presses every key and compares the files.
- **You switch management on, not the program.** `--manage` is given at launch; there is no key that turns it on later. Every change is confirmed, and deleting a peer asks you to type its name.
- **Nothing is hidden.** [What wgsee changes](#what-wgsee-changes) lists, for each action, the files, the interface settings and the routes it touches. The config is saved as `.bak` first, and a failed step is undone.
- **An overview, not monitoring.** It shows the state now. It keeps no history, has no background service and makes no network connections of its own.
- **Honest limits.** [Limitations](#limitations) says what it does not do.
- **Checkable.** Releases are signed ([how to verify](#verifying-a-download)), and the promises above are covered by tests.

## Install

```sh
curl -fsSL https://raw.githubusercontent.com/see-tools/wgsee/main/install.sh | sh
```

On Debian and Ubuntu you can use the `.deb` from the [Releases](https://github.com/see-tools/wgsee/releases) page instead (amd64 and arm64). It also suggests `qrencode`, which is needed to show QR codes:

```sh
sudo apt install ./wgsee_<version>_amd64.deb
```

The `.deb` also installs the manual: `man wgsee`.

Release files can be checked, see [Verifying a download](#verifying-a-download).

Or build from source (Go version specified in `go.mod`):

```sh
git clone https://github.com/see-tools/wgsee && cd wgsee
make install
```

## Usage

`wgsee --help` prints the short version of this section, and `?` inside the dashboard shows the keys and what the panels mean. `-d` and `-m` are the short names of `--docker` and `--manage`; they behave the same. Flags go before the interface name (`wgsee -m wg0`, not `wgsee wg0 -m`; the second form is rejected). Short flags can be joined: `-dm` means `-d -m`.

```sh
wgsee                              # Linux kernel, read-only overview
wgsee wg0                          # a specific kernel interface
wgsee --status                     # print one reading and exit
wgsee --json                       # the same as JSON, for scripts
wgsee --check >/dev/null           # exit status 0 if there are no warnings, 1 if there are
wgsee --manage                     # kernel manager
wgsee --manage wg0                 # manage a specific kernel interface

wgsee -d                           # short for --docker; -m is short for --manage
wgsee --docker                     # choose a running Docker container from a list (arrows, Enter)
wgsee --docker --container wg      # explicitly select a Docker container
wgsee --docker --manage            # Docker manager
wgsee --docker --container wg --manage

wgsee -c /path/to/config           # explicit linuxserver/wireguard config directory
wgsee --docker --container wg -c /path/to/config
```

`--container` requires `--docker`. Without `--container`, Docker mode shows a list to pick from with the arrow keys and Enter, and requires an explicit selection, even if only one container is running. The selected container must expose a WireGuard interface. If the selected environment has multiple WireGuard interfaces, specify the interface name as the positional argument. Docker mode requires the Docker CLI and `nsenter` (from `util-linux`).

The program requests root through `sudo` when needed. Kernel mode never probes Docker. Docker mode never falls back to the host. The config directory is not guessed; supply `-c` if it cannot be resolved from the selected container's `/config` mount.

`--status` and `--json` print the state once and exit, with no dashboard: a table, or JSON with the interface, the peers (status `online`, `idle`, `never` or `disabled`, last handshake, endpoint, allowed IPs, traffic) and the list of things that need attention. They only read, so they cannot be combined with `--manage`. Without a terminal, pass the interface name (and `--container NAME` for Docker): there is nobody to answer a question.

### In a script or cron

`--check` is `--status` with an exit status that says whether anything is wrong:

| Exit status | Meaning |
| --- | --- |
| 0 | no warnings (notes, such as a peer that has not connected yet, are not warnings) |
| 1 | there are warnings: a peer silent for more than 7 days, or the interface and the config disagree about the peers |
| 2 | WireGuard could not be read, or the command line is wrong |

```sh
# nightly: mail the report only when there is something to say
sudo wgsee --check wg0 > /tmp/wgsee.txt || mail -s "wireguard on $(hostname)" you@example.com < /tmp/wgsee.txt
```

It prints the same table as `--status` (`--check --json` prints the JSON), so redirect the output to `/dev/null` when only the exit status matters. It needs root like the rest of wgsee, so run it from root's crontab or with `sudo`. wgsee keeps nothing between runs and sends nothing itself; what to do with the result is up to your script.

## Modes

### Overview (default, read-only)

The overview is for a quick look, not for monitoring: it reads WireGuard state and peer names, refreshes every two seconds, and keeps nothing on disk. Management hotkeys are not registered in this mode.

What the screen shows:

- **Server panel:** interface, port, online peers of all, MTU, fwmark (if set), total traffic, current speed and a graph of the last two minutes.
- **Peer list:** status dot, name, current speed and the time since the last handshake.
- **Details:** allowed IPs, endpoint (and how often it changed), handshake age and clock time, keepalive, time of the last traffic, download and upload speed with graphs, peak and average over the graph window (up to two minutes), totals, traffic since wgsee started, public key.
- **Needs attention**, **Most traffic**, **Server details** and **Events** (wide windows only, from 80 columns). They share the space the details leave free and give it back when the window is smaller:
  - *Needs attention* lists what is worth a look: peers that never connected, peers silent for more than 7 days, peers that the interface and the config disagree about (running but not in the config, so lost at restart; in the config but not running), and how many peers are disabled. When there is nothing, it says so.
  - *Most traffic* ranks peers by all the traffic they have had.
  - *Server details* shows the public key, the port, the subnet and how many of its addresses are used, the next free address, the config file and where the data comes from.
  - *Events* shows connections, idle peers and endpoint changes seen since wgsee started. It appears only when there are some.

Speeds, graphs, "last traffic" and "this session" are computed by wgsee from the kernel's counters while it runs. They are kept in memory only and start from zero each time wgsee is started, so "last traffic: none since wgsee started" means nothing moved while you were watching, not that the peer was never used.

The first speeds appear after about half a second, not after two. Keys: `↑↓` select, `/` search by name, key or address (Enter keeps the search, Esc clears it), `f` show only the peers that need attention (again: all; Esc clears it), `s` cycle the order (name, last seen, traffic), `q` quit.

### Manager (`--manage`)

Manager adds peer creation, enable/disable, delete, and QR display. Changes require explicit confirmation where applicable. Management is switched on only by the flag at launch; there is no key that turns it on inside the program.

## What wgsee changes

Without `--manage`, nothing: the overview and `--status` only read the interface, the config and the peer names. With `--manage`, only these actions change anything, each after you confirm it:

| Action | Config file | Running interface | Routes | Other files |
|--------|-------------|-------------------|--------|-------------|
| Add peer | adds a `[Peer]` block | adds the peer | adds a route per allowed IP (not for `0.0.0.0/0`) | creates `peer_<name>/` (mode 0700) with the client config (0600) and `publickey-peer_<name>` |
| Disable peer | comments the block out with `#off#` | removes the peer | removes routes no other enabled peer uses | none |
| Enable peer | removes `#off#` | adds the peer | adds the routes | none |
| Delete peer | removes the block | removes the peer | removes routes no other enabled peer uses | removes `peer_<name>/` (moved aside first, deleted at the end) |
| Show QR | none | none | none | none; runs `qrencode` on the client config |

Before each change the config is saved as `<config>.bak`, the file is locked while wgsee works, and if a step fails the earlier steps are undone. The running interface is changed through the kernel's WireGuard interface (the same one `wg` uses) and routes with `ip route`. wgsee does not restart the interface, change the firewall or touch any other file.

### Add peer wizard

The wizard asks for:

1. Peer name.
2. Client IPv4 address (`/32`).
3. Server endpoint (`host:port`).
4. DNS addresses (optional, comma-separated).
5. Client `AllowedIPs` (comma-separated CIDRs).
6. PersistentKeepalive seconds (optional).

Each field is checked when you press Enter. Tab fills in a suggested value; nothing is filled in silently. Esc goes back one step. The review screen warns about settings that are valid but suspicious.

Keys are generated by wgsee. The server-side `AllowedIPs` is always the selected client's `/32`, independently of the client's routing choice.

Peer creation currently requires the linuxserver/wireguard config directory layout. Provide it with `-c` or ensure the selected Docker container has a `/config` mount.

## Limitations

- Linux only. WireGuard in the kernel, or in a Docker container; Podman is not supported.
- Creating peers needs the linuxserver/wireguard layout (`/config/wg_confs`, `peer_<name>`). The overview works with any WireGuard interface.
- Speeds, graphs and events are measured while wgsee runs and are not saved.
- In Docker mode, `-c` is taken as given: wgsee does not check that the directory belongs to the chosen container.
- As root, wgsee finds `docker`, `nsenter`, `ip` and `qrencode` only in the system directories (`/usr/local/sbin`, `/usr/local/bin`, `/usr/sbin`, `/usr/bin`, `/sbin`, `/bin`, `/snap/bin`).

See [SECURITY.md](SECURITY.md) to report a problem.

## Verifying a download

`install.sh` checks the SHA256 of the archive against `checksums.txt` for you. For a manual download, `checksums.txt` is signed with cosign by the release workflow. Download `checksums.txt`, `checksums.txt.sigstore.json` and your file into one directory, then:

```sh
cosign verify-blob \
  --certificate-identity 'https://github.com/see-tools/wgsee/.github/workflows/release.yml@refs/tags/v0.1.0' \
  --certificate-oidc-issuer 'https://token.actions.githubusercontent.com' \
  --bundle checksums.txt.sigstore.json checksums.txt
sha256sum --check --ignore-missing checksums.txt
```

Use the tag of the release you downloaded in place of `v0.1.0`. `apt` does not check a `.deb` installed from a file, so this is the check that covers it. Releases up to 0.2.0 were signed while the project was at `maksim-chmel/wgsee`: for those, use that path in `--certificate-identity`.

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
| f | Only peers that need attention | Only peers that need attention |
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

[MIT](LICENSE)

---

WireGuard is a registered trademark of Jason A. Donenfeld. wgsee is an independent project and is not affiliated with or endorsed by him or the WireGuard project.
