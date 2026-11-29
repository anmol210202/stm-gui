<p align="center">
  <img src="https://gitlab.com/stmproject/stm/-/raw/master/.gitlab/logo.png" alt="Steam Tool Manager" width="220" />
</p>

# Steam Tool Manager (`stm`)

<p align="center">
  <a href="https://github.com/AceSLS/SLSsteam"><img src="https://img.shields.io/badge/SLSsteam-AceSLS-89b4fa?style=for-the-badge&logo=github" alt="SLSsteam: AceSLS"/></a>
  <a href="https://gitlab.com/stmproject/stm/-/releases"><img src="https://img.shields.io/gitlab/v/release/stmproject/stm?style=for-the-badge&color=89b4fa&logo=gitlab" alt="Release"/></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-AGPL--3.0-blue?style=for-the-badge&color=cba6f7" alt="License: AGPL-3.0"/></a>
  <a href="https://golang.org"><img src="https://img.shields.io/badge/Go-1.24+-00ADD8?style=for-the-badge&logo=go" alt="Go 1.24+"/></a>
  <a href="https://store.steampowered.com/steamos"><img src="https://img.shields.io/badge/SteamOS%20%7C%20Linux-Verified-a6e3a1?style=for-the-badge&logo=linux" alt="SteamOS Verified"/></a>
</p>

`stm` deploys the **official [AceSLS SLSsteam](https://github.com/AceSLS/SLSsteam)** hook on Linux and Steam Deck. `stm` itself is distributed by [stmproject/stm](https://gitlab.com/stmproject/stm); every SLSsteam component comes from AceSLS and is used unmodified.

Managed paths:

| Path | Purpose |
| :--- | :--- |
| `~/.local/share/SLSsteam/` | Official AceSLS release files |
| `$XDG_CONFIG_HOME/SLSsteam/config.yaml` | SLSsteam config (default: `~/.config/SLSsteam/config.yaml`) |
| `/tmp/SLSsteam.API` | Named pipe, present when `API: yes` is set in the config |
| `~/.config/SLSsteam/plugins/*.lua` | Optional Lua plugins loaded by SLSsteam |

---

### Install

```sh
curl -fsSL https://gitlab.com/stmproject/stm/-/raw/master/install.sh | sh
stm install
```

The shell installer downloads and verifies `stm` from `stmproject/stm`, then runs `stm install`, which installs AceSLS SLSsteam and the configured launchers.

No root is required, but the installer does write outside `~/.local`: it creates `~/.config/environment.d/60-stm.conf`, adds `~/.local/bin` to shell profiles (`~/.bashrc`, `~/.profile`, `~/.zshrc`), and creates `~/.zfunc` for zsh completion.

---

### Commands

| Command | Description |
| :--- | :--- |
| `stm install [--64]` | Deploy and configure AceSLS and selected components |
| `stm update` | Update `stm`, then re-apply managed components |
| `stm launch [--foreground]` | Start Steam with the managed environment and hooks |
| `stm doctor [--status\|--fix [AppID]]` | Check health, show install state, or repair system/app drift |
| `stm tui` | Interactive library of STM/SLSsteam-unlocked games, plus search, cloud, and status tabs |
| `stm search <title>` | Search the Steam Store by title |
| `stm add <appid\|file.lua\|bundle.zip> [--install] [--post] [--lock] [--no-lock]` | Register an AppID or import a Lua file, optionally install it, and control version locking |
| `stm plan <appid> [--language <lang>]` | Preview depots, DLCs, saves, achievements, and next actions |
| `stm post <appid> [--drm] [--shortcuts]` | Run post-install DRM unpack and shortcut refresh after Steam finishes |
| `stm remove <appid>` | Remove an AppID from the managed config |
| `stm list` | List games unlocked by STM/SLSsteam |
| `stm verify <appid>` | Verify install, saves, and achievements for an app |
| `stm config get\|set\|unset <key> [value]` | Manage local settings such as the Steam API key and Hubcap key |
| `stm cloud status\|list\|sync` | Inspect and sync CloudRedirect saves |
| `stm cheevo generate [AppID\|--all]` | Generate achievement schemas (`stm cheevo set-key <key>` configures the Steam Web API key) |
| `stm drm check\|unpack\|restore <AppID\|path>` | Detect, unpack, or restore SteamStub DRM handling |
| `stm report [--copy\|--logs [count]]` | Generate a sanitized support report or print the log tail |
| `stm completion <bash\|zsh\|fish>` | Print shell completion script |
| `stm version [--credits]` | Print the installed `stm` version or component credits |
| `stm help` | Show command help |

---

### Highlights

- **AceSLS-only**: stock AceSLS releases, no patched forks or injected upstream code.
- **Zero Root**: no elevated privileges required; see the install note for files written under `~/.config`.
- **64-bit Hook**: loads the official `SLSsteam.so` through the Steam launch environment.
- **Self-Healing**: `stm doctor` detects issues and `stm doctor --fix` repairs configuration drift and Steam update conflicts.
- **Release Gates**: `stm add --install`, `stm verify`, and `stm doctor --fix <appid>` fail loudly unless CloudRedirect saves and achievement schemas are ready.
- **Optional Extras**: third-party tools are additive and independent of the core hook.

---

### v3.2.0 — Armada

This minor release adds static `.lua` import and build-version locking, fixed TUI viewports, and a trimmed CLI surface. `stm add <file.lua|bundle.zip> --lock [--install]` reads active `setManifestid` pins without executing Lua; `--no-lock` ignores imported pins. CloudRedirect saves, SLS-AH achievements, Hubcap, Steamless handling, and Steam Store search are unchanged.

Overlapping commands are folded into `doctor --status/--fix`, `report --logs`, and `version --credits`. Legacy maintenance verbs still work but are hidden from help and completions.

AceSLS components are unchanged from v3.1.0. After upgrading, run `stm doctor` and `stm verify <appid>` for each managed game.

---

### v3.0.0 — Armada

This is a major release. `stm` now deploys only official AceSLS components, manages plugins and the API pipe natively, and fails closed unless installs, saves, and achievement schemas are ready. HubcapDB manifest packages are queried during `stm add` alongside lua.tools metadata.

Breaking changes: Lumen/CEF runtime patching and fork-based `SLSsteam` assets are no longer supported. After upgrading, run `stm install`, `stm doctor`, and `stm verify <appid>` for each managed game.

---

### Optional third-party components

These tools are retained as optional add-ons. They are not part of AceSLS and are not required for the core Steam hook:

- **CloudRedirect** — cloud save sync (`stm cloud ...`).
- **SLS-AH achievement tooling** — local achievement schema generation (`stm cheevo ...`).
- **Hubcap** — optional manifest and depot metadata index (`stm config set hubcap_key <key>`).
- **Steamless DRM** — SteamStub inspection and unpacking (`stm drm ...`).

---

### Troubleshooting

If components stop responding after a Steam update, run:

```sh
stm doctor
stm doctor --fix
```

To inspect the sanitized log tail or generate a diagnostic report for support:

```sh
stm report --logs
stm report
```

```sh
stm report
```

---

### License

[AGPL-3.0](LICENSE)
