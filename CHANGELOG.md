# Changelog

Notable changes to `stm`, newest first. Patch tags before v3.6.24 were removed during history cleanup; their commits remain on the `archive/v3.6.x-pre-squash` branch. Command names in historical entries reflect the surface at that release.

## v4.0.3

TUI lists now show a full `Selected:` line for the highlighted library game, search result, cloud save, DLC, depot, and Hubcap update. Search/Add uses a wider name column inside the existing list box; library and cloud layouts are unchanged.

## v4.0.2

CloudRedirect retries now wait for Google Drive's one-minute query-cost quota to reset, and background workers were reduced from eight to three. The new `stm cloud publish <AppID...>` command pushes local saves to the configured remote provider with retry. Together these fix incomplete cloud syncs caused by HTTP 403 `RATE_LIMIT_EXCEEDED` responses. Downloaded CloudRedirect binaries are now also mirrored into the `x86_64` runtime directory, so a full install replaces the hook that Steam actually loads. The launchhook background publish deadline now spans the provider quota window instead of aborting after 45 seconds.

## v4.0.1

The TUI now rescans cloud saves at most once every five minutes. Switching to the Cloud tab shows the cached list immediately, and `r` still forces a fresh remote scan.

Keystore writes are now atomic, so an interrupted or concurrent save can no longer leave `keys.json` with concatenated JSON and block `stm game add`.

## v4.0.0

**Breaking:** The CLI command surface is now namespaced. Game operations live under `stm game`, metadata and Hubcap update operations under `stm metadata`, and installation/lifecycle operations under `stm system`. Old flat commands were removed rather than aliased. See `COMMANDS.md` for the complete mapping and policy. This is an intentional breaking change.

`stm metadata updates` and `stm metadata audit` now track Hubcap manifest changes. `stm metadata updates` reports changed manifests by default and records `new` entries as baselines; `--all` includes unchanged and missing apps. The TUI has an updater view on `[U]` with per-app `[Enter]` apply, `[A]` apply-all confirmation, `[f]` show-all, and `[r]` refresh. It shows changed entries by default and summarizes new baselines, unchanged, missing, and errors. Applying re-runs the handoff for changed apps without auto-installing. stm stores a per-AppID snapshot of Hubcap's `manifest_updated`, `last_modified`, and depot manifest IDs, then reports `new`, `same`, `changed`, or `missing` on later runs. Changed entries include added, removed, and changed depots. Snapshots live in `$XDG_STATE_HOME/stm/hubcap_snapshots.json`.

Hubcap budget enforcement is now configurable with `hubcap_budget_mode`. `hybrid` (default) uses the free `/user/stats` endpoint as the authoritative quota check with a two-request reserve and falls back to the local 20/day budget; `server` requires server stats and fails closed; `local` keeps the old behavior. `stm metadata status` shows the active mode and both server and local usage.

Hubcap's free endpoints are now used before spending a counted download. `stm game add` checks manifest availability and depot coverage first, and skips the ZIP when the selected depots are not covered. New `stm metadata status`, `contents`, `audit`, `explain`, and Ryuu request commands expose provider health, server-side usage, generation quota, manifest contents, and library availability without consuming download quota. `stm game search --source hubcap` searches Hubcap's free library, `stm metadata manifest repair` generates a single missing depot manifest, and `stm game add --hubcap-lua`/`--hubcap-lua-base` use Hubcap's smaller Lua endpoints. Ryuu adds `--branch` support and manual request commands.

Ryuu's Manifests is now a third metadata provider. `metadata_priority` accepts `ryuu`, `stm game add --provider ryuu` works, and the TUI cycles Hubcap → lua.tools → Ryuu with `P`. Ryuu uses its `/api/download/<appid>?file_type=lua` endpoint, caches Lua metadata for 24 hours with stale fallback, and has a local budget of 40 refreshes per day under the provider's 50/day free limit. Configure it with `stm config set ryuu_key <KEY>` or `RYUU_AUTH_KEY` / `STM_RYUU_AUTH_KEY`.

Depot selection now resolves local metadata coverage before choosing a platform base. Readiness includes SLSsteam config, the keystore, and cached lua.tools/Hubcap metadata, with the source shown in the TUI and `stm plan`. If a native base depot has no key or manifest and a Windows/Proton base has cached metadata, the Proton base is selected automatically. Explicit `DepotBlacklist` entries are still respected and produce an actionable warning instead of being overridden. Selecting one platform-specific base depot now unselects the other platform bases for that app.

## v3.7.1

Updated the bundled SLSsteam component to `20261202213223` (`SLSsteam-x86_64-Any-release.7z`). The release fixes outgoing packet stalls, improves CDKey injection, changes the encrypted ticket format to the `steam_api`-compatible one, and stops `SafeMode`/`WarnHashMissmatch` from hanging when there is no internet.

A stale local manifest override no longer pins an obsolete SLSsteam or CloudRedirect component. Override versions older than the embedded AceSLS component are replaced, matching the existing protection used for remote manifests.

`stm cloud exclude <appid> [appid...]` removes base AppIDs from SLSsteam's `AdditionalApps` in both `config.yaml` and `luaappids.yaml`, using atomic writes with backups, without touching DLC AppIDs, depots, keys, manifests, or managed library state. CloudRedirect 2.6.6 reads both lists on Linux. This keeps owned and family-shared games on normal Steam Cloud. Restart Steam after excluding apps.

`stm cloud exclude-owned` enumerates owned and family-shared AppIDs and removes them from `config.yaml` and `luaappids.yaml`. It uses the Steam Web API key plus public family profiles; pass `--token <steam_webapi_token>` (or set `STM_STEAM_WEBAPI_TOKEN`) to include private family members via the Steam Family API. The result is cached in `state.json`, and `stm add` uses that cache to avoid re-adding owned or family-shared games to `AdditionalApps`.

`stm cloud sync --all` now syncs only apps still present in SLSsteam `AdditionalApps`. Stale CloudRedirect remote folders for owned or family-shared games are no longer re-synced by `--all`.

`stm cloud prune` removes remote app folders that are absent from `AdditionalApps` and contain no save payload. The CloudRedirect CLI deletes files but leaves the provider folder, so later scans can rediscover it and republish an empty `state.cloudredirect`. `prune` deletes the Google Drive folder itself, treats a folder containing only `state.cloudredirect` as empty, and keeps unmanaged folders that still contain save data unless `--force` is passed.

The launch hook now queues a CloudRedirect publish only for AppIDs still present in `AdditionalApps` that are not in the owned/family cache. It previously queued a publish for every game exit, which recreated remote state for excluded owned and family-shared games.

`stm` now reads the installed Steam client build from `package/steam_client_*.manifest` and warns when it differs from the SLSsteam compatibility pin stored in `manifest.json` (`steam_client.compatible_version`). It reports the mismatch in `stm add`, `stm plan`, and `stm doctor`, but does not downgrade or block Steam updates.

## v3.7.0

Metadata provider order is now configurable. Hubcap remains first by default, but `stm config set metadata_priority luatools`, `stm add --provider luatools`, or `STM_METADATA_PRIORITY=luatools` makes lua.tools the first provider. The second provider is only queried when the first is unavailable, fails, has no metadata, or cannot cover the selected depots. The active priority and last fallback reason appear in `stm add`, `stm plan`, `stm doctor`, `stm config`, and the TUI settings tab, where `P` toggles the order.

`stm add` now runs a setup-readiness check before handoff. It reports missing metadata providers, unusable provider priority, exhausted refresh budgets, SLSsteam config/API/plugin gaps, Steam not running or missing the hook, CloudRedirect unavailability or missing auth, missing achievement sources, and missing SteamCMD. Blocking issues stop `--install` before staging; library-only adds continue with an explicit warning. The same checks appear in `stm plan` and `stm doctor`.

Achievements no longer require a Steam Web API key when SLSsteam schema fetching is enabled. `MaxSchemaTries > 0` (the default) lets SLSsteam resolve schemas at launch, so missing local schema files become warnings instead of install blockers. The Web API key remains optional for offline pre-seeding with `stm cheevo`.

`stm cloud logout [gdrive|onedrive] [--all]` removes a provider token, clears its `token_paths` entry, and clears `remote_provider` when it matches. Google Drive tokens are revoked through Google's revocation endpoint; OneDrive consent must be removed provider-side. Local saves and storage are untouched.

The TUI shows metadata budget usage, warns when no provider is configured, and marks selected depots that lack a key or manifest. `stm add` prints metadata budget usage and names depots left without key/manifest coverage, including DLC-defined inner depots.

## v3.6.27

Hubcap is now tried first; lua.tools is only fetched when Hubcap cannot cover the selected depots, avoiding double metadata-budget use. The TUI reloads SLSsteam's existing `DepotBlacklist`, so depots excluded during a previous install stay visibly unselected, and manifest 401 failures mention app tokens as a possible cause.

`stm install` now downloads Valve’s portable SteamCMD into `$XDG_DATA_HOME/stm/steamcmd/`. When local `appinfo.vdf` lacks depot metadata, the TUI checks SteamCMD asynchronously and caches the parsed depot list for 24 hours without consuming Hubcap or lua.tools quota. SteamCMD remains optional; `STEAMCMD_PATH` overrides the managed copy. The first metadata lookup may self-update SteamCMD and requires 32-bit runtime libraries. Timed-out SteamCMD runs now kill the whole process group.

## v3.6.24

When a game ships both a native base depot and a Windows/Proton base depot, the native depot is now selected by default and the other one is left unselected. The large-base warning also ignores the non-native variant, so a Linux native plus Windows build no longer looks like a duplicate. Manual selection can still enable the Proton depot.

## v3.6.23

Large-base-depot warnings and default depot selection are now OS-aware. macOS-only depots are ignored on Linux, Linux-only depots on Windows, and so on; Windows depots remain usable on Linux through Proton. This removes false duplicate warnings from multi-platform games such as Cyberpunk 2077 and Lies of P and prevents their other-OS depots from inflating the selected size.

## v3.6.22

`stm remove` now clears app-scoped config state, not just the app entry. It removes the app and DLC IDs from `AdditionalApps`/`AppIds`, depot entries, keys, manifests, MRCs, tokens, titles, launch options, and `DepotBlacklist` entries, then deletes the per-app cached depot catalog. Removing and re-adding a game no longer carries stale blacklist markers from a previous import.

## v3.6.21

Capital `A` is now the single toggle-all shortcut for both DLCs and depots. Removed the non-working `Shift+Space` binding and all HUD references to it, so the footer and detail views advertise only `[A] All`.

## v3.6.20

`stm add` now warns when it detects more than one large base depot (over 10 GiB) and prints their IDs and sizes. It points to the TUI depot selector instead of silently applying every regional or edition variant. Blacklisted and unselected depots are ignored by the warning.

## v3.6.19

Re-importing a Lua or zip source for an app now clears that app's old source-derived `DepotBlacklist` entries before applying the new source. Switching from a Hubcap import to a Luie/lua.tools import no longer keeps stale depot exclusions. TUI selection still manages blacklist entries directly.

## v3.6.18

Fixed blacklisted depots that Hubcap omits from its Lua depot list, such as Resident Evil 4's BIOHAZARD variants. Those IDs are now carried into the depot catalog as blacklisted entries, so the TUI excludes them by default and the CLI filters them even when appinfo still lists them as base content.

## v3.6.17

Hubcap zip imports now read the Lua header's blacklisted depot list. Those depots are marked excluded by default in the TUI, blocked from toggle-all, and written to SLSsteam's `DepotBlacklist`; CLI imports filter them from keys, pins, and manifest seeding. This prevents Steam from requesting build variants that Hubcap did not ship and rejecting the manifest with HTTP 401.

## v3.6.16

Deselecting a depot now adds it to SLSsteam's `DepotBlacklist`, and reselecting removes it. Previously an unselected depot could still be auto-added by SLSsteam from appinfo after its key was pruned, causing Steam to abort with `Missing decryption key` / `content still encrypted`.

## v3.6.15

SLSsteam config saves are now atomic. `stm add`, `stm remove`, and other config updates write a temporary file and rename it into place, so SLSsteam can no longer observe a truncated or partially written `config.yaml` and fall back to defaults. The STM backup file is written the same way.

## v3.6.14

`stm plan` now scopes depot readiness to the app and its resolved depot catalog instead of listing every depot key and manifest in the keystore. Unrelated games no longer flood the plan output.

## v3.6.13

Hubcap Manifest zip bundles now import as version-locked snapshots. The `-- Build:` header enables locking automatically, and every bundled `<depot>_<manifest>.manifest` that matches an active pin is seeded into the local depot cache. Unmatched manifests are ignored. lua.tools/Luie imports keep their existing filename-based locking behavior.

## v3.6.12

Closed the remaining metadata and TUI regressions. Authoritative installs no longer prune existing DLCs when the Store returns no DLC list, Lua depot caches now refresh when their local lua.tools or Hubcap source changes, and pasting a numeric package ID resolves it as a bundle instead of failing. Footer hints now measure terminal display width and only advertise depot selection when a catalog exists, and Lua depots without a recognized section are marked unknown instead of being assumed base content.

## v3.6.11

Depot catalogs now merge local appinfo with Lua-derived data instead of discarding Lua whenever appinfo has any depots. Incomplete or stale appinfo no longer hides DLC and shared depots, and Lua-derived shared depots are marked correctly so they stay locked in the selector.

## v3.6.10

System Status and Settings now use the same panel width as the other views instead of stretching across the terminal. Long paths and URLs wrap to the panel width rather than being cut off, and the redundant Settings action list was removed because the wrapped footer already carries the keys.

## v3.6.9

Steam search results that are packages/bundles are now marked `[bundle]` and expand into their included apps when opened, instead of failing with “app details not found.” This fixes SubIDs such as MGS V: The Definitive Experience being mistaken for AppIDs.

## v3.6.8

Constrained System Status and Settings content to their panel width, and wrapped the footer key hints across multiple lines when the terminal is narrow. Long paths and URLs no longer stretch the panels, and the detail/action footer no longer runs off-screen.

## v3.6.7

Depot Selection can now fall back to a Lua-derived catalog parsed from imported `.lua` files and cached Hubcap/LuaTools scripts when local appinfo is missing. The catalog carries depot IDs, sizes, OS tags, DLC AppIDs, and base/DLC/shared sections; DLC choices are authoritative even without appinfo. The duplicate-large-base-depot warning now points at `[o]` SteamDB package/depot pages for manual verification. No network fetch was added.

## v3.6.6

Removed the SteamCMD depot metadata fetch and cache. Depot Selection now uses Steam’s local `appinfo.vdf` only, keeping stm offline and free of a third-party metadata dependency. Details and Depot Selection gained an `o` shortcut to open the app’s SteamDB package list, or the highlighted depot’s package page in the browser. No config, save, or install semantics changed.

## v3.6.5

Kept the detail-pane install/back buttons visible when an app has a long DLC list by limiting the visible DLC rows and keeping the rest scrollable. No data, config, or install behavior changed.

## v3.6.4

Depot Selection now self-heals when Steam’s local `appinfo.vdf` lacks an app. It reads the normalized appinfo cache, then refreshes from the SteamCMD appinfo API with a 24-hour TTL and atomic cache writes. TUI fetches run asynchronously; `F` forces a refresh and `STM_DEPOT_METADATA=off` keeps metadata local-only. Local appinfo wins when present, and manual depot selection remains the fallback.

## v3.6.3

Added metadata-driven Depot Selection to the TUI. Details now distinguishes base, DLC, shared/runtime, and unknown depots by Steam appinfo metadata, shows sizes, and lets the user select exact depots without hardcoded IDs. DLC selection is authoritative for TUI installs: `Space` toggles the highlighted DLC, `Shift+Space`/`A` toggles all, and deselected DLCs/depots are pruned from the managed config. This fixes duplicate base/DLC depots inflating installs and previously deselected DLCs remaining unlocked.

## v3.6.2

Cloud status and list no longer block on remote scans. They render local/auth state and the last cached scan immediately, while a background scan refreshes the app list. `--wait` blocks for a fresh scan, `--no-scan` stays on the cache, and `STM_CLOUD_SCAN_TIMEOUT` controls the scan budget. Human-facing status now calls the synced hook mode `local-first`; the `local-only` token remains unchanged for launcher compatibility.

## v3.6.1

Aligned the TUI lists and details: removed the search price column, unified the AppID/Name headers across Library, Search, and Cloud, showed DLC names in details, added name fallbacks, corrected item counts, and made the footer tab-aware. Source builds now require Go 1.27.

## v3.6.0 — End of Armada

Final Armada release and the last intentionally breaking transition. CloudRedirect is now local-first with event-driven background uploads to the previous remote provider. Stats sync is opt-in, hook readiness is visible through `stm cloud ready`, and `stm cloud stats <on|off>` controls the optional path. Steamless/DRM unpacking support is removed, the library shows Unlocked Content, and `stm doctor` stays quiet about achievements when no Steam Web API key is configured.

XDG data, config, and state roots are honored consistently; `ZDOTDIR` is respected; and AceSLS archives can be extracted with `7z`, `7za`, or `7zz`.

From here on, stm aims to be distro agnostic and to avoid breaking changes. If a breaking change is ever unavoidable, it will be called out prominently with migration guidance.

## v3.5.2

Added POSIX `nuke.sh` and hardened config backfill, purge, and updater behavior. AceSLS and CloudRedirect components were unchanged.

## v3.5.1

Replaced the CloudRedirect fork with a clean x86-64 build and fixed the double-preload and config-path issues. AceSLS components were unchanged.

## v3.5.0

Hardened native installs and replaced timed metadata refreshes with lazy, budgeted Hubcap and lua.tools validation. AceSLS components were unchanged.

## v3.4.0

Added `stm cloud auth <gdrive|onedrive>` and isolated lua.tools auth tests from the real user state. AceSLS components were unchanged.

## v3.3.0

Fixed DLC visibility by writing `DlcData` and resolving DLC names. Run `stm doctor --fix <appid>` for games with missing DLCs.

## v3.2.0

Added static `.lua` import and build locking, fixed TUI viewports, and folded overlapping commands into `doctor`, `report`, and `version`.

## v3.1.0

Maintenance release for TUI search, metadata cache handling, lua.tools login, doctor hangs, and updater checksum verification.

## v3.0.0

AceSLS-only baseline. Lumen/CEF runtime patching and fork-based SLSsteam assets were removed in favor of official AceSLS components.
