#!/bin/sh
set -u

HOME="${HOME:-}"
if [ -z "$HOME" ]; then
    echo "HOME is not set" >&2
    exit 1
fi

CONFIG_HOME="${XDG_CONFIG_HOME:-}"
case "$CONFIG_HOME" in
    /*) ;;
    *) CONFIG_HOME="$HOME/.config" ;;
esac
DATA_HOME="${XDG_DATA_HOME:-}"
case "$DATA_HOME" in
    /*) ;;
    *) DATA_HOME="$HOME/.local/share" ;;
esac
STATE_HOME="${XDG_STATE_HOME:-}"
case "$STATE_HOME" in
    /*) ;;
    *) STATE_HOME="$HOME/.local/state" ;;
esac
ZDOT_DIR="${ZDOTDIR:-}"
case "$ZDOT_DIR" in
    /*) ;;
    *) ZDOT_DIR="$HOME" ;;
esac
BIN_DIR="$HOME/.local/bin"
STEAM_DIR="${STEAM_DIR:-}"

ASSUME_YES=0
usage() {
    echo "Usage: nuke.sh [--yes|-y]"
    echo "Removes every stm/SLSsteam/CloudRedirect/Lumen/lua.tools artifact and the installed stm binary."
}

while [ "$#" -gt 0 ]; do
    case "$1" in
        --yes|-y) ASSUME_YES=1 ;;
        -h|--help) usage; exit 0 ;;
        *) echo "Unknown option: $1" >&2; usage >&2; exit 2 ;;
    esac
    shift
done

say() { printf '  %s\n' "$*"; }
warn() { printf '  WARNING: %s\n' "$*"; }

cat <<'EOF'

  ╔══════════════════════════════════════════════════════════════╗
  ║                  IRREVERSIBLE FULL NUKE                     ║
  ╚══════════════════════════════════════════════════════════════╝

  Steam will be force-closed. Everything below will be deleted:

    - SLSsteam, CloudRedirect, Lumen/moon and lua.tools state
    - configs, tokens, depot keys, stats, local cloud-save cache
    - stm snapshots, history, manifests and API keys
    - launchers, aliases, desktop entries, PATH edits and drop-ins
    - ~/.local/bin/stm and ~/.local/bin/stm.bak

  You will need a fresh stm binary before you can install again.
EOF

if [ "$ASSUME_YES" -ne 1 ]; then
    printf '\n  Type NUKE to continue: '
    IFS= read -r answer || { echo "Aborted."; exit 1; }
    if [ "$answer" != "NUKE" ]; then
        echo "Aborted."
        exit 1
    fi
fi

remove_path() {
    target="$1"
    case "$target" in
        ""|"/"|"$HOME")
            echo "Refusing to remove unsafe path: $target" >&2
            return 1
            ;;
    esac
    if [ -e "$target" ] || [ -L "$target" ]; then
        say "Deleting $target"
        rm -rf -- "$target"
    fi
}

remove_file() {
    target="$1"
    case "$target" in
        ""|"/"|"$HOME")
            echo "Refusing to remove unsafe path: $target" >&2
            return 1
            ;;
    esac
    if [ -e "$target" ] || [ -L "$target" ]; then
        say "Removing $target"
        rm -f -- "$target"
    fi
}

make_nuke_tmp() {
    template="$1"
    if command -v mktemp >/dev/null 2>&1; then
        mktemp "${template}.XXXXXX"
        return
    fi
    candidate="${template}.$$"
    if (set -C; : > "$candidate") 2>/dev/null; then
        printf '%s\n' "$candidate"
    fi
}

strip_stm_path() {
    profile="$1"
    [ -f "$profile" ] || return 0
    grep -q '^# Added by Steam Tool Manager (stm)$' "$profile" || return 0

    tmp="$(make_nuke_tmp "${profile}.nuke")" || return 0
    awk '
        $0 == "# Added by Steam Tool Manager (stm)" {
            if ((getline nextline) > 0) {
                if (nextline == "export PATH=\"$HOME/.local/bin:$PATH\"" || nextline == "fpath=(\"$HOME/.zfunc\" $fpath)") next
                print
                print nextline
                next
            }
        }
        { print }
    ' "$profile" > "$tmp"
    cat "$tmp" > "$profile"
    rm -f -- "$tmp"
    say "Cleaned stm PATH entry from $profile"
}

echo
say "Stopping stm and Steam processes..."
if [ -f "$DATA_HOME/stm/launchhook.pid" ]; then
    pid="$(tr -cd '0-9' < "$DATA_HOME/stm/launchhook.pid" | cut -c1-10)"
    if [ -n "$pid" ]; then
        kill -TERM "$pid" 2>/dev/null || true
    fi
fi
pkill -9 -x steam 2>/dev/null || true
pkill -9 -f 'stm launch-hook' 2>/dev/null || true
pkill -9 -f 'cloud_redirect_cli' 2>/dev/null || true

say "Removing component and state directories..."
for dir in \
    "$CONFIG_HOME/stm" \
    "$DATA_HOME/stm" \
    "$STATE_HOME/stm" \
    "$HOME/.config/stm" \
    "$HOME/.local/share/stm" \
    "$HOME/.local/state/stm" \
    "$HOME/.local/state/slsteam-moon" \
    "$CONFIG_HOME/SLSsteam" \
    "$DATA_HOME/SLSsteam" \
    "$CONFIG_HOME/CloudRedirect" \
    "$DATA_HOME/CloudRedirect" \
    "$HOME/.config/SLSsteam" \
    "$HOME/.local/share/SLSsteam" \
    "$HOME/.config/CloudRedirect" \
    "$HOME/.local/share/CloudRedirect"
do
    remove_path "$dir"
done

say "Removing launchers and managed desktop entries..."
for file in \
    "$BIN_DIR/steam" \
    "$BIN_DIR/steam-jupiter" \
    "$BIN_DIR/bazzite-steam" \
    "$DATA_HOME/applications/steam.desktop" \
    "$DATA_HOME/applications/stm-gui.desktop" \
    "$DATA_HOME/applications/steam-native.desktop" \
    "$DATA_HOME/applications/com.valvesoftware.Steam.desktop" \
    "$CONFIG_HOME/autostart/steam.desktop"
do
    if [ -f "$file" ]; then
        if [ "$file" = "$BIN_DIR/steam" ] || [ "$file" = "$BIN_DIR/steam-jupiter" ] || [ "$file" = "$BIN_DIR/bazzite-steam" ]; then
            remove_file "$file"
        elif grep -Eq 'stm managed|\.local/bin/steam|SLSsteam' "$file"; then
            remove_file "$file"
        fi
    fi
done

desktop_shortcut="$HOME/Desktop/steam.desktop"
if [ -f "$desktop_shortcut" ] && grep -Eq 'stm managed|\.local/bin/steam|SLSsteam' "$desktop_shortcut"; then
    say "Restoring $desktop_shortcut"
    if [ -r /usr/share/applications/steam.desktop ]; then
        cp -- /usr/share/applications/steam.desktop "$desktop_shortcut"
    else
        cat > "$desktop_shortcut" <<'EOF'
[Desktop Entry]
Name=Steam
Comment=Application for managing and playing games on Steam
Exec=/usr/bin/steam %U
Icon=steam
Terminal=false
Type=Application
Categories=Network;FileTransfer;Game;
EOF
    fi
fi
remove_file "$HOME/Desktop/mimeinfo.cache"

say "Removing environment and service drop-ins..."
remove_file "$CONFIG_HOME/environment.d/60-stm.conf"
dropin="$CONFIG_HOME/systemd/user/steam-launcher.service.d/60-stm.conf"
remove_file "$dropin"
rmdir -- "${dropin%/*}" 2>/dev/null || true

say "Removing shell PATH edits and completions..."
for profile in "$HOME/.bashrc" "$HOME/.profile" "$HOME/.bash_profile" "$HOME/.xprofile" "$HOME/.zshrc" "$ZDOT_DIR/.zshrc"; do
    strip_stm_path "$profile"
done
remove_file "$DATA_HOME/bash-completion/completions/stm"
remove_file "$HOME/.local/share/bash-completion/completions/stm"
remove_file "$CONFIG_HOME/fish/completions/stm.fish"
remove_file "$HOME/.config/fish/completions/stm.fish"
remove_file "$HOME/.zfunc/_stm"
remove_file "$HOME/.zsh/completions/_stm"

say "Removing Steam update blockers..."
for root in "$STEAM_DIR" "$DATA_HOME/Steam" "$HOME/.steam/steam" "$HOME/.steam/root" "$HOME/.steam/debian-installation"; do
    [ -n "$root" ] || continue
    remove_file "$root/Steam.cfg"
    remove_file "$root/steam.cfg"
done

remove_file "${TMPDIR:-/tmp}/SLSsteam.API"

say "Removing stm binaries..."
remove_file "$BIN_DIR/stm"
remove_file "$BIN_DIR/stm.bak"
remove_file "$BIN_DIR/stm-gui"

if command -v update-desktop-database >/dev/null 2>&1; then
    update-desktop-database "$DATA_HOME/applications" >/dev/null 2>&1 || true
fi
if command -v systemctl >/dev/null 2>&1; then
    systemctl --user daemon-reload >/dev/null 2>&1 || true
fi

for manual in /usr/local/bin/steam /usr/local/bin/stm; do
    if [ -e "$manual" ]; then
        warn "Manual binary found at $manual; remove it with sudo if needed"
    fi
done

other_stm="$(command -v stm 2>/dev/null || true)"
if [ -n "$other_stm" ] && [ "$other_stm" != "$BIN_DIR/stm" ]; then
    warn "Another stm binary is still on PATH at $other_stm"
fi

cat <<'EOF'

  Full nuke complete.

  To reinstall:
    chmod +x stm
    mv stm ~/.local/bin/stm
    stm system install
EOF
