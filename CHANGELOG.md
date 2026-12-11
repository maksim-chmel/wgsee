# Changelog

## 0.2.0

- Renamed from wgtui to wgsee: the command, the package and the repository.

## 0.1.3 - 2026-12-11

- `--status` and `--json` print one reading and exit; they only read.
- The overview shows what needs attention, the peers with the most traffic and the server details (subnet, free addresses, config path).
- The first speeds appear after about half a second.
- A list to choose from when the machine has several WireGuard interfaces.
- Help inside the dashboard: `?` (or `h`) shows the keys for the current mode, what the statuses and panels mean; `wgsee --help` is grouped by purpose and has exit codes.
- README: a table of what `--manage` changes.

## 0.1.0

First public version.

- Monitor mode: peers, status, handshake age, endpoint, traffic totals, speeds and graphs, events (connections, idle peers, endpoint changes), search and sort.
- Manage mode (`--manage`, `-m`): add, disable, enable and delete peers, show a QR code.
- Docker support (`--docker`, `-d`) with a list to choose the container from.
- Protection against mistakes: confirmation by typing the name, a marker for the peer your SSH session uses, checks of every field, refusal of duplicate keys and addresses.
- Releases: archives and a `.deb` for amd64 and arm64, with a signed `checksums.txt`.
