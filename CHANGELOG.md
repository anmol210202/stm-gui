# Changelog

Notable changes to `stm`, newest first. Patch releases before v3.0.0 are visible in the git tags.

## v3.5.2 — Armada

Adds a standalone POSIX `nuke.sh` full-reset script. It warns and requires `NUKE` before removing SLSsteam, CloudRedirect, Lumen/moon, lua.tools state, configs, tokens, depot keys, local save cache, stm state and snapshots, launchers, PATH edits, completions, and the installed `stm` binary. `--yes` skips the prompt for scripted recovery.

Fresh SLSsteam configs now include every field required by the upstream config loader, so deleting the config directory no longer produces missing-field notifications. Existing configs are backfilled without overwriting user values.

`stm purge` now honors `XDG_CONFIG_HOME`, `XDG_DATA_HOME`, and `XDG_STATE_HOME`; stops helper processes; preserves unrelated `Steam.cfg` settings; reports partial failures; refuses unsafe deletion targets; handles symlinks; removes shell PATH and zsh fpath edits and completions; and forwards the `uninstall` alias. Destructive arguments are validated.

Updater fixes: release-tag fallback works alongside the manifest, `STM_NO_SELF_UPDATE=1` also disables explicit updates, manifest and release checks use separate deadlines, invalid versions compare as older, malformed duplicate `SHA256SUMS` entries are skipped, `.bak` symlinks are refused, and notifications no longer show a double `v`. Update-check failures no longer report the installed version as current.

AceSLS and CloudRedirect components are unchanged from v3.5.1. The v3.5.2 binary is published to the `binaries` branch.

## v3.5.1 — Armada

Replaces the moon-derived CloudRedirect fork with a clean x86-64 build based on the official PR #6 tree. Embedded hook and CLI binaries are rebuilt, pinned by SHA-256 in both manifests, and verified on download; stale remote CloudRedirect entries can no longer override the managed component. Cloud save commands now pass CloudRedirect's config root instead of its `storage/` subdirectory, with a longer timeout for slow provider listings.

The Steam launcher strips `LD_PRELOAD` and `LD_AUDIT` before starting `stm launch-hook`. The hook execs `cloud_redirect_cli`, which dlopens the hook library; inheriting the preload loaded it twice and aborted with `free(): invalid size`, producing false "Cloud save sync failed" notifications. Config writes are skipped when unchanged, and the redundant per-game-launch SLSsteam config rewrite is removed. Configuration still runs once at hook startup and through install, `fix`, and `doctor --fix`.

Cloud saves and achievement/stats sync remain separate. SLSsteam components are unchanged from v3.5.0.

## v3.5.0 — Armada

This release hardens native installs and replaces timed metadata refreshes with lazy, per-AppID validation. Adds now refuse zero-depot or queued-only installs, clean stale ACF state after a failed download, and require a Steam restart when native plugins change. DLC IDs are merged from Steam Store, lua.tools, existing `DlcData`, and checked app IDs without reintroducing appinfo DLC discovery.

Hubcap and lua.tools are revalidated only when that AppID is added or repaired. Each provider is limited to 20 local revalidations per day, and stale cache data is reused on refresh failure or quota exhaustion. `STM_METADATA_IGNORE_BUDGET` bypasses the local budget for one CLI command; `B` in TUI Settings toggles it for the session. `stm doctor` reports cache freshness and today's revalidation counts without fetching anything.

AceSLS components are unchanged from v3.4.0. Stale-cache warnings are surfaced in handoff output, but no cache can invent missing manifest IDs or keys.

## v3.4.0 — Armada

This minor release adds `stm cloud auth <gdrive|onedrive>`. It performs the CloudRedirect OAuth flow directly from `stm`, writes the provider token file, and removes the dependency on the old in-game cloud menu for first-time cloud setup.

It also isolates lua.tools auth tests from the real `~/.local/share/stm/state.json`, so running the test suite no longer replaces a signed-in session with test credentials.

AceSLS components are unchanged from v3.3.0. Authenticate each cloud provider with `stm cloud auth <provider>` after upgrading if it is not already configured.

## v3.3.0 — Armada

This patch release fixes DLC visibility in Steam. SLSsteam needs the parent-to-child DLC map under `DlcData:`; unlocking AppIDs alone grants licenses but does not populate Steam's DLC list. `stm add`, TUI installs, and `stm doctor --fix <appid>` now write that map from Steam Store and local appinfo metadata.

DLC names are resolved from local appinfo first, then Steam's appdetails API, with `App <id>` as a last resort. Removing an app also clears its `DlcData` entry. Unverified AppIDs are never added.

AceSLS components are unchanged from v3.2.0. After upgrading, run `stm doctor --fix <appid>` for games whose DLCs are missing, then fully restart Steam.

## v3.2.0 — Armada

This minor release adds static `.lua` import and build-version locking, fixed TUI viewports, and a trimmed CLI surface. `stm add <file.lua|bundle.zip> --lock [--install]` reads active `setManifestid` pins without executing Lua; `--no-lock` ignores imported pins. CloudRedirect saves, SLS-AH achievements, Hubcap, Steamless handling, and Steam Store search are unchanged.

Overlapping commands are folded into `doctor --status/--fix`, `report --logs`, and `version --credits`. Legacy maintenance verbs still work but are hidden from help and completions.

AceSLS components are unchanged from v3.1.0. After upgrading, run `stm doctor` and `stm verify <appid>` for each managed game.

## v3.1.0 — Armada

Maintenance release before the `.lua` importer work. It improved TUI search and metadata cache handling, restored Discord lua.tools login and token setup in the TUI, fixed doctor hangs, and tightened updater checksum verification.

AceSLS components are unchanged from v3.0.0.

## v3.0.0 — Armada

This is the major AceSLS-only release. `stm` now deploys only official AceSLS components, manages plugins and the API pipe natively, and fails closed unless installs, saves, and achievement schemas are ready. HubcapDB manifest packages are queried during `stm add` alongside lua.tools metadata.

Breaking changes: Lumen/CEF runtime patching and fork-based `SLSsteam` assets are no longer supported. After upgrading from v2, run `stm install`, `stm doctor`, and `stm verify <appid>` for each managed game.
