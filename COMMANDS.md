# stm command surface

`stm` uses a small, fixed command surface. This file is the source of truth for
where new functionality belongs.

## Rule

Do not add a new top-level command for a feature that belongs to an existing
namespace. New top-level commands require an explicit design decision and an
update to this file.

## Top-level commands

| Command | Purpose |
| :--- | :--- |
| `stm tui` | Interactive terminal interface |
| `stm game ...` | Game library and per-game actions |
| `stm metadata ...` | Metadata providers, Hubcap coverage/updates, Ryuu requests |
| `stm system ...` | Steam/SLSsteam installation, repair, snapshots, launch |
| `stm cloud ...` | CloudRedirect saves, stats, and readiness |
| `stm config ...` | API keys, provider priority, and budget policy |
| `stm report` | Support bundle and sanitized logs |
| `stm logs` | Sanitized log output |
| `stm completion` | Shell completion scripts |
| `stm version` | Version and manifest metadata |
| `stm help` | Help |

`stm launch-hook` is internal and intentionally hidden.

## `stm game`

```text
stm game search <query>
stm game add <appid|file.lua|bundle.zip> [flags]
stm game plan <appid> [--language <lang>]
stm game post <appid> [--shortcuts]
stm game verify <appid>
stm game remove <appid>
stm game list
stm game repair <appid>
stm game achievements [AppID|--all] [flags]
```

All game-specific operations belong here. Do not add top-level `add`, `search`,
`plan`, `verify`, `remove`, `list`, `post`, or `cheevo` commands.

## `stm metadata`

```text
stm metadata status
stm metadata contents <appid>
stm metadata audit
stm metadata explain <appid>
stm metadata updates [--all]
stm metadata manifest repair <appid> --depot <id> [--manifest <gid>]
stm metadata request <appid>
stm metadata request-update <appid> [--branch <name>]
stm metadata request-branch <appid> --branch <name>
```

Metadata-provider diagnostics, Hubcap coverage, update detection, manifest
repair, and Ryuu request actions belong here. Do not add top-level `updates` or
`manifest` commands.

## `stm system`

```text
stm system install [--64]
stm system update
stm system doctor [--status|--fix]
stm system fix
stm system status
stm system snapshot
stm system rollback
stm system launch [--foreground] [steam args...]
stm system purge
```

Steam/SLSsteam installation and lifecycle operations belong here. Do not add
top-level `install`, `update`, `doctor`, `fix`, `status`, `snapshot`,
`rollback`, `launch`, or `purge` commands.

## `stm cloud`

```text
stm cloud status|list|auth|logout|exclude|exclude-owned|prune|sync|publish|stats|ready|scan
```

CloudRedirect save operations belong here.

## `stm config`

```text
stm config get
stm config set <key> <value>
stm config unset <key>
stm config set metadata_priority hubcap|luatools|ryuu
stm config set hubcap_budget_mode local|hybrid|server
```

## Hard break

The old flat commands were removed, not aliased:

| Old | New |
| :--- | :--- |
| `stm search` | `stm game search` |
| `stm add` | `stm game add` |
| `stm plan` | `stm game plan` |
| `stm post` | `stm game post` |
| `stm verify` | `stm game verify` |
| `stm remove` | `stm game remove` |
| `stm list` | `stm game list` |
| `stm cheevo` | `stm game achievements` |
| `stm updates` | `stm metadata updates` |
| `stm manifest repair` | `stm metadata manifest repair` |
| `stm doctor` | `stm system doctor` |
| `stm install` | `stm system install` |
| `stm update` | `stm system update` |
| `stm launch` | `stm system launch` |
| `stm snapshot` | `stm system snapshot` |
| `stm rollback` | `stm system rollback` |
| `stm purge` | `stm system purge` |

## Adding a command

1. Decide whether it fits `game`, `metadata`, `system`, `cloud`, or `config`.
2. Add it under that namespace, not top level.
3. Update `stm help`, completion, `MANUAL.md`, and this file.
4. Add a CHANGELOG entry if the command is user-facing.
