# Security

wgsee runs as root, reads and writes WireGuard configuration, and can create
private keys. Please report security problems privately.

## Reporting a vulnerability

Use GitHub's private reporting: open the repository's **Security** tab and
choose **Report a vulnerability**. Please do not open a public issue for it.

Include the version (`wgsee --version`), how you run it (host or Docker, with or
without `--manage`), and the steps to reproduce. Do not send private keys or
client configurations.

## What wgsee protects, and what it does not

- Monitor mode (the default) never writes anything.
- Management is on only when you start wgsee with `--manage` (`-m`). There is no
  way to switch it on from inside the program.
- Client configs that contain private keys are created with mode `0600`, in a
  directory with mode `0700`.
- wgsee does not stop, restart or change Docker containers. In Docker mode it
  enters the network namespace of the container you choose.
- Text from files, the kernel and container names is cleaned of control
  characters before it is drawn.
- As root, wgsee looks for `docker`, `nsenter`, `ip` and `qrencode` only in the
  system directories (`/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin:/snap/bin`).
- wgsee does not check that a config directory given with `-c` belongs to the
  WireGuard interface you are looking at.
