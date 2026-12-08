#!/usr/bin/env bash
set -euo pipefail

# One-command installer & setup for Steam Tool Manager (stm + stm-gui)
# Tested target: fresh Linux x86_64 systems (Arch, Ubuntu/Debian, Fedora, SteamOS)

REPO_URL="${STM_REPO_URL:-https://github.com/anmol210202/stm-gui.git}"
BRANCH="${STM_REPO_BRANCH:-master}"

DATA_HOME="${XDG_DATA_HOME:-$HOME/.local/share}"
CONFIG_HOME="${XDG_CONFIG_HOME:-$HOME/.config}"
BIN_DIR="$HOME/.local/bin"
APP_DIR="$DATA_HOME/applications"
SRC_DIR="${STM_SRC_DIR:-$DATA_HOME/stm-src}"
TOOLS_GO_DIR="$DATA_HOME/stm-go"
TOOLS_NODE_DIR="$DATA_HOME/stm-node"

log()  { printf "\033[1;34m==>\033[0m %s\n" "$*"; }
warn() { printf "\033[1;33m[warn]\033[0m %s\n" "$*" >&2; }
die()  { printf "\033[1;31m[error]\033[0m %s\n" "$*" >&2; exit 1; }

ARCH="$(uname -m)"
case "$ARCH" in
  x86_64|amd64) ;;
  *) die "Unsupported architecture '$ARCH'. stm requires Linux x86_64." ;;
esac

need_sudo() {
  if [ "$(id -u)" -eq 0 ]; then
    "$@"
  elif command -v sudo >/dev/null 2>&1; then
    sudo "$@"
  else
    die "Need root/sudo privileges to run: $*"
  fi
}

install_system_deps() {
  log "Checking system libraries and build prerequisites..."
  if command -v pacman >/dev/null 2>&1; then
    local pkgs=(git curl base-devel pkgconf gtk3 webkit2gtk-4.1)
    need_sudo pacman -Sy --needed --noconfirm "${pkgs[@]}"
  elif command -v apt-get >/dev/null 2>&1; then
    need_sudo apt-get update -y
    local webkit_pkg="libwebkit2gtk-4.1-dev"
    if ! apt-cache show "$webkit_pkg" >/dev/null 2>&1; then
      webkit_pkg="libwebkit2gtk-4.0-dev"
    fi
    need_sudo apt-get install -y --no-install-recommends \
      ca-certificates git curl tar xz-utils build-essential pkg-config \
      libgtk-3-dev "$webkit_pkg"
  elif command -v dnf >/dev/null 2>&1; then
    local webkit_pkg="webkit2gtk4.1-devel"
    if ! dnf info "$webkit_pkg" >/dev/null 2>&1; then
      webkit_pkg="webkit2gtk4.0-devel"
    fi
    need_sudo dnf install -y \
      git curl tar xz gcc gcc-c++ make pkgconf-pkg-config \
      gtk3-devel "$webkit_pkg"
  else
    warn "Unknown package manager; assuming git, curl, gcc, pkg-config, GTK3, and WebKit2GTK are installed."
  fi
}

version_ge() {
  # Returns 0 if $1 >= $2 (numeric dot-separated)
  [ "$(printf '%s\n%s\n' "$2" "$1" | sort -V | head -n1)" = "$2" ]
}

ensure_go() {
  if [ -x "$TOOLS_GO_DIR/go/bin/go" ]; then
    export PATH="$TOOLS_GO_DIR/go/bin:$PATH"
  fi
  local cur=""
  if command -v go >/dev/null 2>&1; then
    cur="$(go version 2>/dev/null | sed -nE 's/.*go([0-9]+\.[0-9]+(\.[0-9]+)?).*/\1/p' | head -n1)"
  fi
  if [ -n "$cur" ] && version_ge "$cur" "1.27"; then
    log "Using Go $cur ($(command -v go))"
    return 0
  fi

  log "Installing Go 1.27+ into $TOOLS_GO_DIR..."
  local ver
  ver="$(curl -fsSL "https://go.dev/VERSION?m=text" 2>/dev/null | head -n1 | tr -d '[:space:]' || true)"
  case "$ver" in
    go1.2[7-9]*|go1.[3-9]*|go[2-9]*) ;;
    *) ver="go1.27.4" ;;
  esac
  local url="https://go.dev/dl/${ver}.linux-amd64.tar.gz"
  local tmp
  tmp="$(mktemp -t stm-go.XXXXXX.tar.gz)"
  curl -fsSL "$url" -o "$tmp"
  rm -rf "$TOOLS_GO_DIR"
  mkdir -p "$TOOLS_GO_DIR"
  tar -C "$TOOLS_GO_DIR" -xzf "$tmp"
  rm -f "$tmp"
  export PATH="$TOOLS_GO_DIR/go/bin:$PATH"
  log "Installed $(go version)"
}

ensure_node() {
  if [ -x "$TOOLS_NODE_DIR/bin/node" ]; then
    export PATH="$TOOLS_NODE_DIR/bin:$PATH"
  fi
  local cur=""
  if command -v node >/dev/null 2>&1; then
    cur="$(node -v 2>/dev/null | sed -E 's/^v([0-9]+).*/\1/')"
  fi
  if [ -n "$cur" ] && [ "$cur" -ge 18 ] 2>/dev/null && command -v npm >/dev/null 2>&1; then
    log "Using Node $(node -v) ($(command -v node))"
    return 0
  fi

  log "Installing Node.js v22 LTS into $TOOLS_NODE_DIR..."
  local node_ver="v22.17.0"
  local url="https://nodejs.org/dist/${node_ver}/node-${node_ver}-linux-x64.tar.xz"
  local tmp
  tmp="$(mktemp -t stm-node.XXXXXX.tar.xz)"
  curl -fsSL "$url" -o "$tmp"
  rm -rf "$TOOLS_NODE_DIR"
  mkdir -p "$TOOLS_NODE_DIR"
  tar -C "$TOOLS_NODE_DIR" --strip-components=1 -xJf "$tmp"
  rm -f "$tmp"
  export PATH="$TOOLS_NODE_DIR/bin:$PATH"
  log "Installed Node $(node -v)"
}

sync_repo() {
  mkdir -p "$(dirname "$SRC_DIR")"
  if [ -d "$SRC_DIR/.git" ]; then
    log "Updating repository in $SRC_DIR..."
    git -C "$SRC_DIR" fetch origin "$BRANCH"
    git -C "$SRC_DIR" checkout -q "$BRANCH"
    git -C "$SRC_DIR" pull --ff-only origin "$BRANCH"
  else
    log "Cloning $REPO_URL into $SRC_DIR..."
    rm -rf "$SRC_DIR"
    git clone --branch "$BRANCH" --depth 1 "$REPO_URL" "$SRC_DIR"
  fi
}

build_and_install() {
  mkdir -p "$BIN_DIR" "$APP_DIR"

  log "Building stm-gui frontend..."
  if command -v pnpm >/dev/null 2>&1; then
    pnpm --dir "$SRC_DIR/cmd/stm-gui/frontend" install --frozen-lockfile
    pnpm --dir "$SRC_DIR/cmd/stm-gui/frontend" run build
  else
    (
      cd "$SRC_DIR/cmd/stm-gui/frontend"
      npm install --no-audit --no-fund
      npm run build
    )
  fi

  local gui_tags="desktop,production"
  if pkg-config --exists webkit2gtk-4.1 2>/dev/null; then
    gui_tags="desktop,production,webkit2_41"
  elif pkg-config --exists webkit2gtk-4.0 2>/dev/null; then
    gui_tags="desktop,production"
  else
    die "Neither webkit2gtk-4.1 nor webkit2gtk-4.0 pkg-config file was found."
  fi

  log "Building stm CLI and stm-gui ($gui_tags)..."
  (
    cd "$SRC_DIR"
    go build -o "$BIN_DIR/stm" ./cmd/stm
    go build -tags "$gui_tags" -o "$BIN_DIR/stm-gui" ./cmd/stm-gui
  )
  chmod 0755 "$BIN_DIR/stm" "$BIN_DIR/stm-gui"

  log "Creating desktop launcher at $APP_DIR/stm-gui.desktop..."
  cat > "$APP_DIR/stm-gui.desktop" << EOF
[Desktop Entry]
Name=Steam Tool Manager
Comment=Manage AceSLS SLSsteam games, depots, metadata, and CloudRedirect saves (stm managed)
Exec=env -u LD_PRELOAD -u LD_AUDIT $BIN_DIR/stm-gui
Icon=steam
Terminal=false
Type=Application
Categories=Utility;Game;
EOF
  if command -v update-desktop-database >/dev/null 2>&1; then
    update-desktop-database "$APP_DIR" >/dev/null 2>&1 || true
  fi
}

configure_shell_path() {
  mkdir -p "$CONFIG_HOME/environment.d"
  cat > "$CONFIG_HOME/environment.d/60-stm.conf" << 'EOF'
# Managed by stm (Steam Tool Manager)
PATH=${HOME}/.local/bin:${PATH}
EOF
  if [ -d /run/systemd/system ] && command -v systemctl >/dev/null 2>&1; then
    systemctl --user import-environment PATH >/dev/null 2>&1 || true
  fi

  local line='export PATH="$HOME/.local/bin:$PATH"'
  for prof in "$HOME/.bashrc" "$HOME/.profile"; do
    if ! grep -Eiq '\.local/bin' "$prof" 2>/dev/null; then
      printf '\n# Added by Steam Tool Manager (stm)\n%s\n' "$line" >> "$prof"
    fi
  done
  if command -v zsh >/dev/null 2>&1 || [ -f "$HOME/.zshrc" ]; then
    touch "$HOME/.zshrc"
    if ! grep -Eiq '\.local/bin' "$HOME/.zshrc" 2>/dev/null; then
      printf '\n# Added by Steam Tool Manager (stm)\n%s\n' "$line" >> "$HOME/.zshrc"
    fi
  fi
  export PATH="$BIN_DIR:$PATH"
}

main() {
  install_system_deps
  ensure_go
  ensure_node
  sync_repo
  build_and_install
  configure_shell_path

  log "Running 'stm system install'..."
  if ! "$BIN_DIR/stm" system install; then
    warn "'stm system install' reported an issue (if Steam is not installed yet, install 64-bit Steam and run 'stm system install' or click Install inside stm-gui)."
  fi

  printf "\n\033[1;32mDone!\033[0m Installed:\n"
  printf "  CLI: %s/stm\n" "$BIN_DIR"
  printf "  GUI: %s/stm-gui\n\n" "$BIN_DIR"
  printf "Launch GUI with:\n  %s/stm-gui\n" "$BIN_DIR"
}

main "$@"
