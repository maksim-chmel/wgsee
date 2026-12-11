# Changelog

## 0.1.0

First public version.

- Monitor mode: peers, status, handshake age, endpoint, traffic totals, speeds and graphs, events (connections, idle peers, endpoint changes), search and sort.
- Manage mode (`--manage`, `-m`): add, disable, enable and delete peers, show a QR code.
- Docker support (`--docker`, `-d`) with a list to choose the container from.
- Protection against mistakes: confirmation by typing the name, a marker for the peer your SSH session uses, checks of every field, refusal of duplicate keys and addresses.
- Releases: archives and a `.deb` for amd64 and arm64, with a signed `checksums.txt`.
