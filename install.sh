#!/bin/sh
set -eu

# Steam Tool Manager (stm) installer
# Hosted at https://gitlab.com/stmproject/stm/-/raw/master/install.sh
# Repository: https://gitlab.com/stmproject/stm
#
# This script downloads stm from stmproject/stm and then runs `stm system install`,
# which deploys the official AceSLS SLSsteam build from
# https://github.com/AceSLS/SLSsteam. No root privileges are required.

ARCH="$(uname -m)"
case "$ARCH" in
  x86_64|amd64)
    TARGET="stm-linux-amd64"
    ;;
  *)
    printf "Error: Unsupported architecture '%s'.\n" "$ARCH" >&2
    printf "stm requires an x86_64 Linux environment. 32-bit installs are no longer supported.\n" >&2
    exit 1
    ;;
esac

CONFIG_HOME="${XDG_CONFIG_HOME:-}"
case "$CONFIG_HOME" in
  /*) ;;
  *) CONFIG_HOME="$HOME/.config" ;;
esac

BIN_DIR="$HOME/.local/bin"
DEST="$BIN_DIR/stm"
TMP_DEST="$DEST.tmp.$$"
SUMS_TMP="$DEST.tmp.$$.SHA256SUMS"
URL="https://gitlab.com/stmproject/stm/-/raw/binaries/$TARGET"

cleanup() {
  if [ -n "${TMP_DEST:-}" ]; then
    rm -f "$TMP_DEST"
  fi
  if [ -n "${SUMS_TMP:-}" ]; then
    rm -f "$SUMS_TMP"
  fi
}
trap cleanup 0 1 2 3 15

download_to() {
  download_url="$1"
  download_dest="$2"
  if command -v curl >/dev/null 2>&1; then
    curl -fsSL "$download_url" -o "$download_dest"
  elif command -v wget >/dev/null 2>&1; then
    wget -qO "$download_dest" "$download_url"
  else
    return 1
  fi
}

printf "Downloading Steam Tool Manager (%s)...\n" "$TARGET"
mkdir -p "$BIN_DIR"

if ! download_to "$URL" "$TMP_DEST"; then
  printf "Error: Failed to download the stm binary. Check connectivity or install curl/wget.\n" >&2
  exit 1
fi

SUMS_FOUND=0
for SUMS_URL in \
  "https://gitlab.com/stmproject/stm/-/raw/binaries/SHA256SUMS" \
  "https://gitlab.com/stmproject/stm/-/raw/master/SHA256SUMS"; do
  if download_to "$SUMS_URL" "$SUMS_TMP" 2>/dev/null; then
    SUMS_FOUND=1
    break
  fi
done

if [ "$SUMS_FOUND" -eq 1 ]; then
  EXPECTED="$(awk -v target="$TARGET" '$2 == target || $2 == "./" target || $2 == "binaries/" target || $2 == "./binaries/" target { print $1; exit }' "$SUMS_TMP" 2>/dev/null || true)"
  if [ -n "$EXPECTED" ]; then
    ACTUAL=""
    if command -v sha256sum >/dev/null 2>&1; then
      ACTUAL="$(sha256sum "$TMP_DEST" | awk '{print $1}')"
    elif command -v shasum >/dev/null 2>&1; then
      ACTUAL="$(shasum -a 256 "$TMP_DEST" | awk '{print $1}')"
    else
      printf "Note: No SHA256 tool found; skipping checksum verification.\n" >&2
    fi

    if [ -n "$ACTUAL" ]; then
      if [ "$ACTUAL" != "$EXPECTED" ]; then
        printf "Error: SHA256 mismatch for %s (expected %s, got %s).\n" "$TARGET" "$EXPECTED" "$ACTUAL" >&2
        exit 1
      fi
      printf "Verified SHA256 for %s.\n" "$TARGET"
    fi
  else
    printf "Note: SHA256SUMS did not list %s; skipping checksum verification.\n" "$TARGET" >&2
  fi
else
  printf "Note: SHA256SUMS unavailable; continuing without checksum verification.\n" >&2
fi

chmod +x "$TMP_DEST"
mv -f "$TMP_DEST" "$DEST"
printf "Successfully installed stm to %s\n" "$DEST"

# 1. Automatically configure systemd user session & Gamescope environment
ENV_DIR="$CONFIG_HOME/environment.d"
mkdir -p "$ENV_DIR"
cat > "$ENV_DIR/60-stm.conf" << 'EOF'
# Managed by stm (Steam Tool Manager)
PATH=${HOME}/.local/bin:${PATH}
EOF
if [ -d /run/systemd/system ] && command -v systemctl >/dev/null 2>&1; then
  systemctl --user import-environment PATH >/dev/null 2>&1 || true
fi

# Match any spelling of ~/.local/bin: $HOME, ${HOME}, ~, or an absolute path.
path_mentions_local_bin() {
  grep -Eiq '\.local/bin' "$1" 2>/dev/null
}

ADD_PATH_LINE='export PATH="$HOME/.local/bin:$PATH"'
for prof in "$HOME/.bashrc" "$HOME/.profile"; do
  if ! path_mentions_local_bin "$prof"; then
    printf "\n# Added by Steam Tool Manager (stm)\n%s\n" "$ADD_PATH_LINE" >> "$prof"
  fi
done

# 2. Prepare zsh completion support and keep ~/.zfunc available for _stm.
ZDOT_DIR="${ZDOTDIR:-}"
case "$ZDOT_DIR" in
  /*) ;;
  *) ZDOT_DIR="$HOME" ;;
esac
ZSH_AVAILABLE=0
if command -v zsh >/dev/null 2>&1 || [ -f "$ZDOT_DIR/.zshrc" ] || [ -f "$ZDOT_DIR/.zshenv" ]; then
  ZSH_AVAILABLE=1
  mkdir -p "$HOME/.zfunc"
  if [ ! -f "$ZDOT_DIR/.zshrc" ]; then
    : > "$ZDOT_DIR/.zshrc"
  fi
fi

if [ "$ZSH_AVAILABLE" -eq 1 ]; then
  prof="$ZDOT_DIR/.zshrc"
  if ! path_mentions_local_bin "$prof"; then
    printf "\n# Added by Steam Tool Manager (stm)\n%s\n" "$ADD_PATH_LINE" >> "$prof"
  fi
  if ! grep -Eq '\.zfunc' "$prof" 2>/dev/null; then
    printf '\n# Added by Steam Tool Manager (stm)\nfpath=("$HOME/.zfunc" $fpath)\n' >> "$prof"
  fi
fi

# Export for the remainder of this session
export PATH="$BIN_DIR:$PATH"

printf "Running 'stm system install' to deploy official AceSLS SLSsteam components...\n"
"$DEST" system install "$@"
