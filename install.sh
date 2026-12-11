#!/bin/sh
# Installs the latest wgtui release for this machine.
#   curl -fsSL https://raw.githubusercontent.com/maksim-chmel/wgtui/main/install.sh | sh
set -eu

REPO="${WGTUI_REPO:-maksim-chmel/wgtui}"
BIN_DIR="${BIN_DIR:-/usr/local/bin}"

# Everything is inside a function that is called on the last line: if the
# download of this script is cut off, nothing runs.
main() {
  case "$(uname -s)" in
    Linux) os=linux ;;
    *) echo "wgtui supports Linux only" >&2; exit 1 ;;
  esac
  case "$(uname -m)" in
    x86_64|amd64)  arch=amd64 ;;
    aarch64|arm64) arch=arm64 ;;
    *) echo "unsupported architecture: $(uname -m)" >&2; exit 1 ;;
  esac

  base="https://github.com/${REPO}/releases/latest/download"
  file="wgtui_${os}_${arch}.tar.gz"
  tmp="$(mktemp -d)"
  trap 'rm -rf "$tmp"' EXIT

  echo "Downloading ${base}/${file}"
  curl -fsSL -o "$tmp/$file" "$base/$file"
  curl -fsSL -o "$tmp/checksums.txt" "$base/checksums.txt"
  sum="sha256sum"
  command -v sha256sum >/dev/null 2>&1 || sum="shasum -a 256"
  (cd "$tmp" && grep " $file\$" checksums.txt | $sum -c -) || { echo "checksum mismatch" >&2; exit 1; }
  tar -xzf "$tmp/$file" -C "$tmp" wgtui

  if [ -w "$BIN_DIR" ]; then
    install -m 755 "$tmp/wgtui" "$BIN_DIR/wgtui"
  elif command -v sudo >/dev/null 2>&1; then
    sudo install -m 755 "$tmp/wgtui" "$BIN_DIR/wgtui"
  else
    echo "cannot write to $BIN_DIR and sudo is not installed: run as root or set BIN_DIR" >&2
    exit 1
  fi
  # qrencode draws the QR codes for client configs
  if ! command -v qrencode >/dev/null 2>&1; then
    SUDO=""
    [ "$(id -u)" -eq 0 ] || SUDO="sudo"
    if command -v apt-get >/dev/null 2>&1; then $SUDO apt-get install -y qrencode
    elif command -v dnf >/dev/null 2>&1; then $SUDO dnf install -y qrencode
    elif command -v pacman >/dev/null 2>&1; then $SUDO pacman -S --noconfirm qrencode
    elif command -v apk >/dev/null 2>&1; then $SUDO apk add libqrencode-tools
    elif command -v brew >/dev/null 2>&1; then brew install qrencode
    else false
    fi || echo "warning: install qrencode manually to get QR codes" >&2
  fi

  echo "Installed to ${BIN_DIR}/wgtui. Run: wgtui"
}

main "$@"
