<p align="center">
  <img src="https://gitlab.com/stmproject/stm/-/raw/master/.gitlab/logo.png" alt="Steam Tool Manager" width="220" />
</p>

Steam Tool Manager (`stm`)
--------------------------

<p align="center">
  <a href="https://github.com/AceSLS/SLSsteam"><img src="https://img.shields.io/badge/SLSsteam-AceSLS-89b4fa?style=for-the-badge&logo=github" alt="SLSsteam: AceSLS"/></a>
  <a href="https://gitlab.com/stmproject/stm/-/releases"><img src="https://img.shields.io/gitlab/v/release/stmproject/stm?style=for-the-badge&color=89b4fa&logo=gitlab" alt="Release"/></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-AGPL--3.0-blue?style=for-the-badge&color=cba6f7" alt="License: AGPL-3.0"/></a>
  <a href="https://golang.org"><img src="https://img.shields.io/badge/Go-1.27+-00ADD8?style=for-the-badge&logo=go" alt="Go 1.27+"/></a>
  <a href="https://www.linux.org/"><img src="https://img.shields.io/badge/Linux%20x86--64-a6e3a1?style=for-the-badge&logo=linux" alt="Linux x86-64"/></a>
</p>

`stm` deploys the official [AceSLS SLSsteam](https://github.com/AceSLS/SLSsteam) hook on Linux x86-64, including Steam Deck. `stm` itself lives at [stmproject/stm](https://gitlab.com/stmproject/stm); every SLSsteam component comes from AceSLS and is used unmodified.

The CLI is deliberately small. The TUI is there when you want to browse.

### Documentation quick links

* [Install](#install)
* [Quick start](#quick-start)
* [Commands](#commands)
* [Command surface policy](COMMANDS.md)
* [Why stm?](#why-stm)
* [MANUAL.md](MANUAL.md) — the long-form guide, with the boring details included
* [Troubleshooting](#troubleshooting)
* [CHANGELOG.md](CHANGELOG.md)
* [License](#license)

### Install

```
curl -fsSL https://gitlab.com/stmproject/stm/-/raw/master/install.sh | sh
stm system install
```

The shell installer fetches a verified `stm` binary, then `stm system install` deploys AceSLS SLSsteam and the managed launchers. It does not need root.

It writes a few files outside `~/.local/bin` so GUI sessions can find the wrapper:

| Path | Why |
| :--- | :--- |
| `$XDG_CONFIG_HOME/environment.d/60-stm.conf` | Exposes the managed environment to GUI sessions; defaults to `~/.config` |
| `~/.bashrc`, `~/.profile`, `$ZDOTDIR/.zshrc` | Adds `~/.local/bin` to `PATH` |
| `~/.zfunc` | zsh completion |

Managed runtime paths are XDG-aware. The defaults are shown below; set `XDG_DATA_HOME` or `XDG_CONFIG_HOME` to relocate them.

| Path | Purpose |
| :--- | :--- |
| `$XDG_DATA_HOME/SLSsteam/` | Official AceSLS release files, usually `~/.local/share/SLSsteam/` |
| `$XDG_CONFIG_HOME/SLSsteam/config.yaml` | SLSsteam config, usually `~/.config/SLSsteam/config.yaml` |
| `/tmp/SLSsteam.API` | API pipe, present when `API: yes` is set |
| `$XDG_CONFIG_HOME/SLSsteam/plugins/*.lua` | Optional Lua plugins loaded by SLSsteam |

### Quick start

```
stm system install
stm system doctor
stm tui
```

That is the whole first-run loop. Add a game with `stm game add 3404260`, or import a build-locked Lua file with `stm game add ~/Downloads/3404260_26577163.lua --lock --install`. After Steam finishes doing its thing, `stm game verify <appid>` tells you whether saves and achievement schemas are actually usable.

If something looks off, do not guess. Start with `stm system doctor`, then read [MANUAL.md](MANUAL.md). It walks through configs, login modes, caches, TUI keys, and the failure messages that are easy to misread.

### Commands

| Command | What it does |
| :--- | :--- |
| `stm system install [--64]` | Deploy and configure AceSLS and selected components |
| `stm system update` | Update `stm`, then re-apply managed components |
| `stm system launch [--foreground]` | Start Steam with the managed environment and hooks |
| `stm system doctor [--status\|--fix]` | Check health, show install state, or repair system drift |
| `stm tui` | Browse managed games, search the Store, inspect cloud/status |
| `stm game search <title>` | Search the Steam Store by title |
| `stm game add <appid\|file.lua\|bundle.zip> [--install] [--post] [--lock] [--no-lock]` | Register an AppID or import a Lua/Luie/Hubcap bundle, with optional version locking |
| `stm game plan <appid> [--language <lang>]` | Preview depots, DLC, saves, achievements, and next actions |
| `stm game post <appid> [--shortcuts]` | Refresh managed Steam shortcuts after install |
| `stm game remove <appid>` | Remove an AppID from the managed config |
| `stm game list` | List games managed by STM/SLSsteam |
| `stm game verify <appid>` | Verify install, saves, and achievements for an app |
| `stm game repair <appid>` | Repair one app |
| `stm metadata status\|contents\|audit\|explain` | Provider quotas, Hubcap coverage and update state |
| `stm metadata updates [--all]` | List changed Hubcap manifests |
| `stm metadata manifest repair <appid> --depot <id>` | Generate one depot manifest |
| `stm config get\|set\|unset <key> [value]` | Manage local settings such as API keys |
| `stm cloud status\|list\|auth\|sync\|stats\|ready` | Inspect, authenticate, sync saves, toggle stats, and check hook readiness |
| `stm system status\|snapshot\|rollback\|purge` | Show state, create/restore snapshots, or uninstall |
| `stm game achievements generate [AppID\|--all]` | Generate achievement schemas; `stm game achievements set-key <key>` configures the Steam Web API key |
| `stm report [--copy\|--logs [count]]` | Generate a sanitized support report or print the log tail |
| `stm completion <bash\|zsh\|fish>` | Print shell completion script |
| `stm version [--credits]` | Print the installed version or component credits |
| `stm help` | Show command help |

Older maintenance verbs such as `status`, `fix`, `repair`, `snapshot`, and `rollback` still work, but they are hidden from help and completions. The same jobs are available through `doctor --status`, `doctor --fix`, `report --logs`, and `version --credits`.

### Why stm?

* **AceSLS-only.** Stock AceSLS releases, used as shipped.
* **Zero root.** No elevated privileges for the normal install.
* **64-bit hook.** Loads the official `SLSsteam.so` through the Steam launch environment.
* **Self-healing.** `stm system doctor` detects drift and `stm system doctor --fix` repairs it.
* **Fails closed.** `add --install`, `verify`, and `doctor --fix <appid>` refuse to call success on zero-depot installs, broken saves, or missing achievement schemas.
* **Build locking.** Static `.lua` import reads active `setManifestid` pins without executing Lua. `--lock` imports pins; `--no-lock` ignores them.
* **Provider fallback.** Hubcap, lua.tools, and Ryuu are queried in order, only when needed. Choose the preferred provider with config, `--provider`, or `STM_METADATA_PRIORITY`.
* **Still optional.** CloudRedirect, SLS-AH, Hubcap, lua.tools, Ryuu, and Store search are add-ons, not core hook requirements.

Extraction of AceSLS archives needs a `7z`-compatible extractor on `PATH` (`7z`, `7za`, or `7zz`). `stm system install` also downloads Valve’s portable SteamCMD into `~/.local/share/stm/steamcmd/` as an optional depot-metadata fallback; normal use does not require it.

### Troubleshooting

Start here:

```
stm system doctor
stm system doctor --fix
stm report --logs
stm report
```

For the full walkthrough — config keys, login modes, cache locations, env overrides, TUI keys, import semantics, and what each failure message means — see [MANUAL.md](MANUAL.md). It is written for the person who wants to know why, not just which command to paste.

### License

[AGPL-3.0](LICENSE)
