Steam Tool Manager (`stm`) manual
---------------------------------

This is the long version. The [README](README.md) is the short pitch; this file is for the person who wants to know what the commands actually touch, why a check failed, and which knob to turn. It is written for Linux x86-64, including Steam Deck, from a normal user account. No root needed.

If you only read one section, read [The ordinary workflow](#the-ordinary-workflow) and [When something goes wrong](#when-something-goes-wrong).

### Contents

* [What stm is, and is not](#what-stm-is-and-is-not)
* [Install and first run](#install-and-first-run)
* [The ordinary workflow](#the-ordinary-workflow)
* [Words you will see](#words-you-will-see)
* [The TUI, key by key](#the-tui-key-by-key)
* [Command surface policy](COMMANDS.md)
* [Adding games](#adding-games)
* [Importing `.lua` files and locking builds](#importing-lua-files-and-locking-builds)
* [Config, keys, and where things live](#config-keys-and-where-things-live)
* [Saves, achievements, and the release gates](#saves-achievements-and-the-release-gates)
* [Caches and refresh behavior](#caches-and-refresh-behavior)
* [7z and other awkward corners](#7z-and-other-awkward-corners)
* [Command reference](#command-reference)
* [Hidden and folded commands](#hidden-and-folded-commands)
* [Environment variables](#environment-variables)
* [When something goes wrong](#when-something-goes-wrong)
* [FAQ](#faq)

### What stm is, and is not

`stm` deploys the official [AceSLS SLSsteam](https://github.com/AceSLS/SLSsteam) hook. The hook binary comes from AceSLS and is used as shipped. `stm` does not patch it, does not inject upstream code into it, and does not support the old Lumen/CEF runtime patching or fork-based `SLSsteam` assets.

What `stm` does itself:

* installs the AceSLS release and its launch wrappers;
* writes the SLSsteam config with sane defaults;
* manages the `/tmp/SLSsteam.API` pipe;
* talks to Steam Store, Hubcap, and lua.tools for metadata;
* locks game versions from static `.lua` files without executing Lua;
* checks that saves and achievements are genuinely ready before calling an install complete;
* relies on SLSsteam for achievement schemas by default, with the Steam Web API key as an optional offline pre-seed;
* optionally drives CloudRedirect and SLS-AH achievement schemas.

CloudRedirect, SLS-AH, Hubcap, and Store search are add-ons. They are useful, but they are not part of the AceSLS hook and the core hook does not depend on them.

The baseline SLSsteam config that `stm` enforces is:

```yaml
API: yes
DisableUpdates: yes
DisableCloud: no
Plugins: yes
```

`AdditionalApps` and `AppIds` are mirrored so the hook and `stm` agree about what is unlocked.

### Install and first run

```
curl -fsSL https://gitlab.com/stmproject/stm/-/raw/master/install.sh | sh
stm system install
```

The shell installer downloads the verified binary from the `binaries` branch. `stm system install` then handles the AceSLS and CloudRedirect components from the `components` mirror and the managed launchers.

No root is required, but the installer does write a few files outside `~/.local/bin` so GUI sessions can find the wrapper:

* `$XDG_CONFIG_HOME/environment.d/60-stm.conf` puts `~/.local/bin` on `PATH`;
* `~/.bashrc`, `~/.profile`, and `$ZDOTDIR/.zshrc` get the same `PATH` edit;
* `~/.zfunc` is created for zsh completion;
* on SteamOS, a systemd user drop-in covers Gaming Mode when the SteamOS launcher is detected.

You need a `7z`-compatible extractor on `PATH` (`7z`, `7za`, or `7zz`) for AceSLS archives. `stm` verifies the archive listing before extracting it, rejects path traversal, and checks the pinned SHA-256. If none is available, install fails loudly instead of pretending.

`stm system install` also downloads Valve’s portable SteamCMD archive into `$XDG_DATA_HOME/stm/steamcmd/`. It is used only as a depot-metadata fallback when local `appinfo.vdf` is missing or incomplete. It is not required for normal operation. The first metadata lookup may make SteamCMD self-update (about 40 MB), and SteamCMD needs 32-bit runtime libraries (`ld-linux.so.2`). Set `STEAMCMD_PATH` to use an existing binary. If SteamCMD is unavailable, stm falls back to local/cached Lua and Hubcap data and the SteamDB links.

Only x86-64 Linux is supported. `stm system install --32` is a hard error. Use `--64` only if you need to force the 64-bit path.

After installing, run:

```
stm system doctor
stm tui
```

`stm system doctor` is the health check. It is not a vibe check; it notices a broken API pipe, a missing hook, CloudRedirect trouble, and Steam update drift.

### The ordinary workflow

Most days look like this:

```
stm tui
```

With no arguments and a real terminal, `stm` opens the TUI. With stdout redirected, it prints help instead.

From the TUI you can search the Store, add a game, watch its install state, check saves, and generate achievement schemas. If you prefer the shell:

```
stm game search "Hollow Knight"
stm game add 367520 --install
stm game verify 367520
stm game post 367520 --shortcuts
```

What these do, in order:

1. `search` asks the Steam Store and shows AppIDs and DLCs.
2. `add` registers the AppID, fetches depot keys and manifest codes, writes the native SLS config, and can send the install command to Steam.
3. `verify` checks install, saves, and achievements and exits non-zero if a gate fails.
4. `post` refreshes the managed Steam shortcuts after Steam has finished downloading.

One important rule: `stm game add --install` does not claim success for a zero-depot install or for a command that was merely queued. It waits for Steam to acknowledge the native install command, then checks the gates. If the download is still running when you want to refresh shortcuts, run `stm game post <appid>` later.

Before staging, `stm` checks the setup. If no Hubcap key or lua.tools session is configured, it prints the exact commands to add one. Without them, a plain `stm game add` still unlocks the game in the library, but it cannot stage depot keys or manifests for a native download. `stm game add --install` refuses to send a doomed install command until the blocking prerequisites are fixed.

`stm` also reads the installed Steam client build from `package/steam_client_*.manifest` and compares it with the SLSsteam compatibility pin published in the manifest. A mismatch is reported in `stm game add`, `stm game plan`, and `stm system doctor`. `stm` does not downgrade or block Steam updates.

### Words you will see

| Term | What it means here |
| :--- | :--- |
| AppID | Steam's numeric game ID. DLCs have their own AppIDs. |
| Depot | A chunk of a game's files. A game usually has several. |
| Manifest ID | The exact build of a depot. Pinning it freezes that depot at that version. |
| Depot key | The decryption key needed for a depot. |
| App token | A token associated with the AppID, sometimes needed for manifest requests. |
| Hook | `SLSsteam.so`, loaded through `LD_AUDIT` by the official wrapper. |
| API pipe | The file `/tmp/SLSsteam.API`, watched by AceSLS when `API: yes` is set. |
| Handoff | The step where `stm` pushes keys, manifests, and app entries into native SLSsteam config. |
| Release gate | A hard check. Saves and achievements are release gates for installs. |
| Hubcap | Optional manifest/depot index with its own API key. |
| lua.tools | Optional metadata source used for manifests, depot keys, and login-backed downloads. |
| Ryuu | Optional manifest/depot-key source with a 50/day free limit; stm budgets it to 40/day. |
| CloudRedirect | Third-party cloud save layer, driven by `stm cloud ...`. |

### The TUI, key by key

The TUI has five tabs:

| Key | Tab |
| :--- | :--- |
| `1` | Library |
| `2` | Search / Add |
| `3` | System Status |
| `4` | Settings |
| `5` | Cloud Saves |

`Tab` and `Shift+Tab` move between tabs. Switching tabs clears active inputs and leaves detail views.

**Library**

* `↑`/`k`, `↓`/`j` — move selection.
* `Enter` — open details.
* `/` — filter the list.
* `Esc` — clear the filter or go back.
* `o` — cycle sort: AppID, title, install state.
* `d` or `Delete` — remove the app from managed config.
* `v` — verify the app.
* `R` — repair the app.
* `p` — refresh managed Steam shortcuts.
* `g` — generate achievement schema.

**Search / Add**

* Type a title; an all-numeric query is treated as an AppID.
* `Enter` in the input runs the search.
* `Enter` on a result opens its details.
* `Esc` moves focus between the input and results.

**Details**

* `↑`/`↓` — move the DLC cursor.
* `Space` — toggle the highlighted DLC.
* `A` — toggle all DLCs.
* `D` — open Depot Selection.
* `o` — open the app’s SteamDB package list.
* `Enter` or `i` — add and install in Steam.
* `a` — unlock in the library only.
* `g` — generate achievements.
* `Esc` — back.

**Depot Selection**

Depot Selection lists the app’s base content, DLC depots, shared/runtime depots, and unknown/optional depots with their sizes. It is metadata-driven; no app or depot IDs are hardcoded.

Metadata comes from Steam’s local `appinfo.vdf`, then from a Lua-derived catalog built from imported `.lua` files and cached Hubcap/LuaTools scripts. It never fetches depot metadata from the network. If neither source exists, use `o` to inspect SteamDB in the browser.

* `↑`/`↓` — move the depot cursor.
* `Space` — toggle the highlighted depot.
* `A` — toggle all selectable depots.
* `o` — open the highlighted depot on SteamDB; in the DLC view, open the app’s package list.
* Shared/runtime depots stay selected and cannot be removed.
* Depots tagged only for another OS start unselected; Windows depots are usable on Linux through Proton.
* Readiness uses SLSsteam config, the keystore, and cached lua.tools/Hubcap metadata. Cached entries are shown with their source, for example `key: lua.tools cache`.
* If a game has both a native base depot and a Windows/Proton base depot, the native one is preferred when it has a key and manifest. If it does not, and the Windows depot has cached metadata, the Windows depot is selected through Proton automatically.
* If the alternative base is in `DepotBlacklist`, it stays disabled and a warning names the depot and the missing metadata.
* Selecting a platform-specific base depot unselects the other platform base depots for that app.
* `D` or `Esc` — return to details.
* The selected-size line updates as you toggle.

Use this when a Lua file lists multiple base or DLC depot variants. Deselecting a depot also adds it to SLSsteam's `DepotBlacklist`, so Steam does not request it and fail on a missing key; reselecting it removes the blacklist entry. Re-importing a Lua or zip source for the same app clears that app's old source-derived blacklist entries first, so switching from Hubcap to Luie does not keep stale exclusions. Files already downloaded remain until Steam removes or verifies them.

`stm game add` warns when it detects more than one large base depot (over 10 GiB) that is compatible with the current platform, and points to the TUI selector. It does not choose a regional or edition variant automatically. Depots tagged only for another OS are ignored; Windows depots are treated as usable on Linux through Proton. If a native base depot exists, the Windows/Proton base depot is not counted as a duplicate. `stm game plan` reports the key/manifest source for each depot and whether it is selected.

**Cloud Saves**

* `↑`/`↓` — move selection.
* `Enter` or `s` — sync the selected app, or all discovered apps if none is selected.
* `r` — refresh status.

**Settings**

| Key | Action |
| :--- | :--- |
| `w` | Optional Steam Web API key, exactly 32 hex characters; saving it also pre-generates schema files |
| `h` | Hubcap key |
| `y` | Ryuu Manifests auth key |
| `l` | one-click Discord browser login for lua.tools |
| `c` | six-character Discord `/login` code |
| `t` | paste an existing lua.tools access token |
| `P` | cycle the preferred provider: Hubcap → lua.tools → Ryuu |
| `B` | toggle ignoring the local metadata budget for add/repair |
| `U` | open the Hubcap updater view (System Status tab only) |
| `r` | refresh the current view |

When you are entering a value, `Enter` saves and `Esc` cancels.

Metadata caches are revalidated lazily during add/repair for the selected AppID only. Each provider is capped at 20 revalidations per day, and stale cache data is reused when a refresh fails or the cap is reached.

**Global**

* `q` — quit, or leave details/input first.
* `Ctrl+C` — quit, or leave details first.
* `r` — refresh Library, or Cloud when on tab 5.

### Adding games

`stm game add` takes either an AppID or a Lua import path.

```
stm game add 367520
stm game add 367520 --install
stm game add 367520 --post
```

Flags:

| Flag | Meaning |
| :--- | :--- |
| `--install`, `-i` | Send the native install command to Steam and wait for it to start |
| `--post` | Run post-install tasks after a successful install |
| `--lock` | Import active `setManifestid` pins |
| `--no-lock` | Ignore imported pins |
| `--appid ID` | Override or confirm the AppID parsed from a Lua filename |
| `--name NAME` | Override the display name |
| `--provider NAME` | One-shot metadata priority: `hubcap` (default), `luatools`, or `ryuu` |
| `--no-provider-preflight` | Skip the free Hubcap status/coverage check before downloading |
| `--hubcap-lua` | Download Hubcap's Lua metadata instead of the larger ZIP |
| `--hubcap-lua-base` | Download only the base-game Lua sections |
| `--branch NAME` | Fetch the selected branch from Ryuu |
| `--library-only` | Unlock in Steam without sending a native install |
| `--allow-incomplete` | Continue `--install` despite blocking setup issues (expert override) |
| `--strict` | Fail on any setup warning or blocker before staging |

Without `--install`, the game is unlocked in the Steam library and you click Install yourself. With `--install`, `stm` waits for Steam to accept and start the native install, then checks saves and achievements. A queued-only install is not success.

`--post` is ignored unless `--install` was used. If the download is still running, run `stm game post <appid>` when it finishes.

The add command prints a summary in stages:

* `Import:` for Lua imports, including SHA-256 prefix, build ID, pin count, and lock state.
* `Metadata priority:` for the active provider order.
* `Hubcap:` and `lua.tools:` for provider lookup status.
* `Fallback:` when the preferred provider could not cover the selection.
* `Resolved N manifest request code(s)...`
* `Deployed N native download plugins; restart Steam if it was already running.`
* Then install, save, and achievement results.

Exit codes from `stm game add`:

| Code | Meaning |
| :--- | :--- |
| `0` | Everything asked for succeeded |
| `1` | Handoff failed |
| `2` | Setup prerequisites or release-gate issues remain; native install was not sent |
| `3` | Install failed after staging |
| `4` | Post-install failed |

### Importing `.lua` files and locking builds

`stm game add` accepts `.lua` files, directories containing one, and `.zip` bundles exported by lua.tools/Luie or Hubcap Manifest. Parsing is static. `stm` reads the text; it never executes Lua and never starts CEF/Lumen.

It understands:

* `addappid(id)` and commented lines;
* `setManifestid(depot, "gid"[, size])` and commented lines;
* `addtoken(appid, "token")`;
* CRLF line endings;
* duplicate IDs;
* legacy `__index`-style pins;
* filenames like `<appid>_<buildid>.lua`.

Files are limited to 8 MiB for the `.lua` and 16 MiB for each `.manifest`. A `.zip` bundle may contain the `.lua` plus any number of `<depotID>_<manifestID>.manifest` files, as produced by Hubcap Manifest. Absolute paths and `..` entries are rejected.

Locking rules:

* Active `setManifestid` lines are pins. Commented lines are not.
* `--lock` imports those pins, freezing only the depots that have one.
* `--no-lock` drops all pins but still imports depot keys, tokens, and DLCs.
* With neither flag, a filename containing a build ID or a Hubcap `-- Build:` header locks automatically; a plain `.lua` with no build ID does not.
* Unpinned DLC depots can still update. A lock is not a full-game freezer unless every depot is pinned.
* To move to a newer build, import the newer `.lua` with `--lock`.

Adjacent or bundled files named `<depotID>_<manifestID>.manifest` seed the local depot cache for active pins. Manifests that do not match an active pin are ignored. SHA-256 is computed from the file content and shown in the import note.

Hubcap is queried first by default, then LuaTools, then Ryuu. A provider is only queried when the earlier provider is unavailable, fails, has no metadata, or cannot cover the selected depots, so budgets are not spent on a normal install. If two providers know the same depot key or manifest ID, the earlier provider wins.

To prefer another provider, set `metadata_priority` or pass `--provider` for one run:

```
stm config set metadata_priority luatools
stm config set metadata_priority ryuu
stm game add 620 --provider ryuu
stm config unset metadata_priority
```

`STM_METADATA_PRIORITY=ryuu` overrides the stored setting. Precedence is `--provider` > `STM_METADATA_PRIORITY` > stored setting > Hubcap. The preferred provider is tried first; the remaining providers follow in the order Hubcap → LuaTools → Ryuu. Imported Lua data still takes precedence over all providers.

Hubcap's free endpoints are used for diagnostics and preflight. `stm metadata status` shows provider health, server usage, key expiry, generation quota, and local budgets. `stm metadata contents <appid>` lists the depots inside a Hubcap ZIP without downloading it. `stm metadata audit` checks managed apps against Hubcap and compares them with the stored per-AppID manifest snapshot. It reports `new`, `same`, `changed`, or `missing`; changed entries list added, removed, and changed depots. `stm metadata updates` shows only changed entries by default and records first-seen entries as baselines; `--all` includes everything. The TUI updater view shows changed entries by default with a count of new baselines, unchanged, missing, and errors. Use `[Enter]` to apply the selected changed entry, `[A]` twice to apply all changed entries, `[f]` to show all checked apps, and `[r]` to refresh. Applying refreshes metadata/config but does not auto-install. `stm metadata explain <appid>` combines provider state with the local depot plan. `stm game search --source hubcap <query>` searches the Hubcap library instead of the Steam Store.

Before a counted Hubcap ZIP download, `stm game add` checks `/status` and `/manifest/<appid>/contents` and skips the download when the selected depots are not covered. Use `--no-provider-preflight` to disable that check, `--hubcap-lua` or `--hubcap-lua-base` for the smaller Lua endpoints, and `--branch <name>` for Ryuu branches. `stm metadata manifest repair <appid> --depot <id> [--manifest <gid>]` generates one depot manifest through Hubcap's separate generation quota.

### Config, keys, and where things live

`config get` shows managed secrets, masked, plus provider readiness and priority. There is no `config get <key>` yet.

```
stm config get
stm config set steam_api_key <32-hex-key>
stm config set hubcap_key <key>
stm config set ryuu_key <key>
stm config set luatools_token <token>
stm config unset luatools_token
stm config set metadata_priority luatools
stm config set metadata_priority ryuu
```

| Canonical key | Aliases | Notes |
| :--- | :--- | :--- |
| `hubcap_key` | `hubcap`, `hubcap_api_key` | Env override: `HUBCAP_API_KEY` |
| `ryuu_key` | `ryuu`, `ryuu_auth_key` | Ryuu Manifests auth key; env overrides: `RYUU_AUTH_KEY`, `STM_RYUU_AUTH_KEY` |
| `steam_api_key` | `steam_key`, `steam` | Optional offline achievement pre-seed; env override: `STEAM_API_KEY`; also read from `$XDG_CONFIG_HOME/SLSsteam/.env` |
| `luatools_token` | `luatools`, `lua_tools_token` | Advanced raw-token fallback; no auto-refresh |
| `metadata_priority` | `metadata`, `priority` | `hubcap` (default), `luatools`, or `ryuu`; env override: `STM_METADATA_PRIORITY` |
| `hubcap_budget_mode` | `hubcap_budget`, `budget_mode` | `hybrid` (default), `server`, or `local`; env override: `STM_HUBCAP_BUDGET_MODE` |

`unset` writes an empty value; it does not remove the JSON field. Unknown keys are rejected. Values are trimmed.

Paths use the XDG base directories. Defaults are shown; an absolute `XDG_DATA_HOME`, `XDG_CONFIG_HOME`, or `XDG_STATE_HOME` relocates the matching root. Relative XDG values are ignored.

| Path | What lives there |
| :--- | :--- |
| `$XDG_DATA_HOME/stm/state.json` | Architecture and key state |
| `$XDG_DATA_HOME/stm/apps.json` | Managed app list |
| `$XDG_DATA_HOME/stm/snapshots/` | Install/config snapshots, with `latest` |
| `$XDG_CONFIG_HOME/stm/manifest.json` | Local manifest override |
| `$XDG_CONFIG_HOME/SLSsteam/config.yaml` | Native hook config |
| `$XDG_DATA_HOME/stm/steamcmd/` | Portable SteamCMD metadata helper |
| `$XDG_DATA_HOME/SLSsteam/` | Official AceSLS files |
| `~/.local/bin/steam` | Managed launcher |
| `$XDG_DATA_HOME/CloudRedirect/` | CloudRedirect library and CLI |
| `$XDG_CONFIG_HOME/CloudRedirect/` | CloudRedirect config and storage |
| `~/.SLSsteam.log` | Hook log |
| `$XDG_STATE_HOME/stm/cache/` | Metadata caches |
| `/tmp/SLSsteam.API` | API pipe |

If `state.json` is missing or corrupt, `stm` treats the architecture as `unmanaged` and carries on. It does not crash.

The remote manifest normally comes from the GitLab raw URL. `STM_MANIFEST_URL` overrides it. A local manifest override under `$XDG_CONFIG_HOME/stm/manifest.json` is also honored.

### CloudRedirect login

`cloud_redirect_cli` checks authentication, lists saves, and syncs them. It does not perform the initial OAuth sign-in. Older setups used the Lumen Cloud Saves tab for that; `stm` now does it directly, so no Steam client, CEF overlay, or Lumen menu is needed.

```bash
stm cloud auth gdrive
stm cloud auth onedrive
```

`stm` binds a loopback callback, generates a PKCE challenge, prints the authorization URL, opens the default browser, waits up to five minutes, exchanges the code for a refresh token, and writes `$XDG_CONFIG_HOME/CloudRedirect/tokens_<provider>.json` with mode `0600`. It records the signed-in service as `remote_provider` and keeps the hook on `provider: "local"` so Steam never waits on the network. `token_paths` and unrelated config fields are preserved.

`stm` tries `xdg-open`, `gio open`, and `open` in that order. If no opener works, the URL is already printed before the wait starts. Paste it into a browser on the same machine; the callback listener is local. OneDrive's registered client requires port `53682`, so that port must be free. Google Drive uses an available loopback port.

Verify the result with:

```bash
stm cloud status
```

`status` and `list` render local/auth state and the last cached remote scan immediately, then refresh the remote list in the background. Use `--wait` to block for a fresh scan or `--no-scan` to stay on the cache. `stm cloud ready -v` or `stm cloud ready --verbose` prints the hook mode with a plain-language reason. The remote scan timeout defaults to 60 seconds and can be changed with `STM_CLOUD_SCAN_TIMEOUT`.

Remove local credentials with:

```bash
stm cloud logout            # uses the configured remote_provider
stm cloud logout gdrive
stm cloud logout --all
```

`logout` deletes the provider token, removes its `token_paths` entry, and clears `remote_provider` when it matches. It keeps `provider: "local"`, local save storage, and unrelated config fields. Google Drive tokens are revoked through Google's revocation endpoint; OneDrive has no equivalent local endpoint, so `stm` reports that consent must be removed manually if needed.

CloudRedirect 2.6.6 on Linux redirects every AppID in SLSsteam's `AdditionalApps`, including the legacy `luaappids.yaml` list, without checking ownership. For an owned or family-shared game that should use normal Steam Cloud, remove its base AppID from both lists while preserving DLC entries and depot metadata:

```bash
stm cloud exclude 205100
```

To process every detected owned or family-shared game at once:

```bash
stm cloud exclude-owned
stm cloud exclude-owned --token <steam_webapi_token>
```

The first form uses the Steam Web API key and checks public family profiles. The token form uses `IFamilyGroupsService/GetSharedLibraryApps` and includes private family members. `STM_STEAM_WEBAPI_TOKEN` can provide the token without putting it in shell history. The detected AppIDs are cached, and `stm game add` uses that cache to avoid putting owned or family-shared games back into `AdditionalApps`.

Restart Steam afterward; CloudRedirect only drops removed apps on restart.

Deleting an app's files with the CloudRedirect CLI leaves the provider folder behind. Later scans still discover that folder and can republish an empty `state.cloudredirect` marker. Remove stale unmanaged folders with:

```bash
stm cloud prune --dry-run
stm cloud prune
```

`prune` treats a folder as stale when it is not in `AdditionalApps` and contains no save payload; a folder whose only file is `state.cloudredirect` counts as empty. For Google Drive it deletes the folder itself, not just the files. Unmanaged folders that still contain save data are kept unless `--force` is passed. Run `--dry-run` first if the remote state matters.

The launch hook publishes a game's saves only when its AppID is still in `AdditionalApps` and it is not in the owned/family cache. This prevents a game exit from recreating CloudRedirect remote state for a game that was excluded.

For `folder`, `r2`, and `s3` there is no browser login. Those providers use the credentials and paths in CloudRedirect's own config instead.

### Saves, achievements, and the release gates

This is the part people most often misread. Saves and achievements are not cosmetic here.

**Saves** require:

* SLS config present and `DisableCloud: no`;
* the CloudRedirect hook present and matching the running architecture;
* a usable local save cache, even when no provider is configured;
* if Steam is running, the hooks injected into it.

CloudRedirect's native provider is kept at `local`; saves are served from `$XDG_CONFIG_HOME/CloudRedirect/storage` immediately, and stm uploads to `remote_provider` only after the game exits. Cloud authentication, CLI availability, and provider status are warnings when no remote provider is configured; they become failures once `remote_provider` is set and background sync is expected. Achievement and playtime sync is opt-in via `stm cloud stats on`; leaving it off avoids the `stats.json` retry storms that can stall Steam startup and the store.

Steam being fully stopped is a warning, not a failure. Post-exit uploads are queued to `$XDG_DATA_HOME/stm/cloud-sync-queue.json` and drained by a bounded background worker, so a slow provider no longer holds Steam open.

**Achievements**: SLSsteam fetches achievement schemas at game launch when `MaxSchemaTries` is greater than `0`, which is the default. This does not use a Steam Web API key. A key remains optional: it lets `stm` pre-generate local `UserGameStatsSchema_*.bin` and stats stubs for offline use or for games SLSsteam cannot resolve.

If `MaxSchemaTries` is `0` and no Web API key is configured, per-app achievement checks still fail because there is no schema source. Apps with no achievements are skipped as warnings. `stm system doctor` reports the effective mode instead of treating every missing local schema as an emergency.

Where the gates are enforced:

| Command | Behavior |
| :--- | :--- |
| `stm game add --install` | Hard failure if install, save, or achievement source gates fail |
| `stm game verify <appid>` | Exits 1 if install, saves, or achievement source gates fail |
| `stm game repair <appid>` | Exits 1 while any app issue remains |
| `stm system doctor` | Save issues are hard; achievement mode is reported as info or warning |
| `stm game achievements` | Optional offline pre-seed; still requires a Web API key |

### Caches and refresh behavior

Cache root is `$XDG_STATE_HOME/stm/cache`, which defaults to `~/.local/state/stm/cache`.

| Source | Path | Lifetime | Bypass |
| :--- | :--- | :--- | :--- |
| Hubcap | `hubcap/<appid>-<keyhash>.json` | 24h | `STM_HUBCAP_NO_CACHE` |
| LuaTools | `luatools/<appid>.lua` | 24h | `STM_LUATOOLS_NO_CACHE` |
| Ryuu | `ryuu/<appid>.lua` | 24h | `STM_RYUU_NO_CACHE` |
| SteamCMD | `steamcmd/<appid>.json` | 24h | delete the cache file |
| Depot keys | `keys.json` | Persistent | none |

Hubcap keys cache by AppID plus a hash of the API key, so changing keys does not reuse someone else's answer. Negative "no manifest" results are cached too.

Nothing refetches on a timer, and there is no global "refresh cache" key. Expiry means the next add/repair for that AppID may revalidate it. Hubcap and LuaTools are limited to 20 revalidations per provider per day locally, and Ryuu to 40, tracked in `refresh_budget.json`. With `hubcap_budget_mode=hybrid` or `server`, Hubcap also checks the free `/user/stats` endpoint, reserves the final two requests, and uses the server-side daily limit as the authority. This leaves headroom under the providers' limits (25/day for Hubcap and LuaTools, 50/day for Ryuu). If a refresh fails, or the local budget is exhausted, the last cached entry is reused with a warning. LuaTools also retries on rate limits and then tries a community mirror.

`STM_HUBCAP_NO_CACHE`, `STM_LUATOOLS_NO_CACHE`, and `STM_RYUU_NO_CACHE` bypass fresh reads and stale fallback for a single run. To ignore only the local budget while keeping stale fallback, set `STM_METADATA_IGNORE_BUDGET` for a CLI command or press `B` in TUI Settings; the TUI toggle applies to subsequent add/repair actions in that session. Run `stm system doctor` to see cache freshness and today's revalidation counts without fetching anything.

For a one-off timing trace of the add/handoff phases:

```
STM_HANDOFF_TIMING=1 stm game add 367520
```

That writes `/tmp/stm-handoff-timing.log`. It is off by default.

### 7z and other awkward corners

A `7z`-compatible extractor is required for AceSLS extraction. `stm` tries `7z`, `7za`, and `7zz` in that order. It uses `l -slt` to inspect entries before extraction, rejects backslashes, NUL bytes, absolute paths, and `..` traversal, then uses `x`. If none is available, stm reports that no compatible extractor was found. A failed extraction names the extractor that was used.

**LuaTools login** in TUI Settings has three paths:

* `l` — Discord PKCE in the browser. It binds `127.0.0.1:53789`, opens the browser, and waits up to five minutes. `Esc` cancels. If no browser opener exists, the URL is printed.
* `c` — Discord `/login` connect code. It is trimmed, uppercased, and must be exactly six characters. There is no `[A-Z0-9]` restriction; if the server rejects it, the error detail is shown. Expired codes report that they were already used or expired.
* `t` — raw access token, for advanced use. It stores no refresh token, so it will not auto-refresh.

Browser and code logins store access token, refresh token, and expiry, and refresh when less than two minutes remain.

### Command reference

| Command | Notes |
| :--- | :--- |
| `stm tui` | Interactive companion; no args in a TTY opens it |
| `stm game search <title>` | Steam Store title/DLC search |
| `stm game add <appid\|file.lua\|bundle.zip>` | Register or import; see flags above |
| `stm game plan <appid> [--language <lang>]` | Preview depots, DLC, saves, achievements; default language `english` |
| `stm game post <appid> [--shortcuts]` | Refresh managed Steam shortcuts |
| `stm game remove <appid>` | Remove from managed config |
| `stm game list` | List managed games |
| `stm game verify <appid>` | Hard install/save/achievement check |
| `stm config get\|set\|unset ...` | Supported keys and provider priority |
| `stm metadata status\|contents\|audit\|explain ...` | Provider quotas, Hubcap coverage, and Ryuu requests |
| `stm metadata updates [--all]` | List new or changed Hubcap manifests for managed apps |
| `stm metadata manifest repair <appid> --depot <id> [--manifest <gid>]` | Generate one depot manifest through Hubcap |
| `stm cloud status\|list\|auth\|logout\|exclude\|exclude-owned\|prune\|sync\|stats\|ready` | Browser sign-in/out, CloudRedirect exclusion and pruning, save sync, optional stats toggle, offline hook mode |
| `stm system doctor [--status\|--fix]` | System check and system repair |
| `stm game repair <appid>` | Repair one app |
| `stm system install [--64]` | Deploy AceSLS/SLSsteam, CloudRedirect, and managed launchers |
| `stm game achievements generate [AppID\|--all]` | `set-key <key>` configures the Web API key |
| `stm report [--logs [count]] [--copy] [--output path]` | Sanitized support bundle; log tail defaults to 50 lines |
| `stm system update` | Self-update, unless `STM_NO_SELF_UPDATE=1` |
| `stm system launch [--foreground] [steam args...]` | Managed wrapper; extra args go to Steam |
| `stm system status\|snapshot\|rollback\|purge` | Show state, snapshots, rollback, uninstall |
| `stm completion <bash\|zsh\|fish>` | Print completion script; no arg prints install recipes |
| `stm version [--credits]` | Version and component credits |
| `stm help` | Short help |

`cloud sync` details:

* `cloud sync [AppID...] [--account ID] [--force]`;
* `--all` syncs only apps still listed in SLSsteam `AdditionalApps`, so stale CloudRedirect remote folders for owned/family games are not re-synced;
* explicit AppIDs not in `AdditionalApps` are rejected unless `--force` is passed;
* `--all` and explicit AppIDs cannot be combined;
* `--account` requires a non-empty value;
* status/auth/scan calls time out after 8s, explicit sync/publish after 180s;
* background post-exit publishes are capped at 45s per attempt and retried from disk.

`cloud prune` details:

* `cloud prune [--account ID] [--dry-run] [--force]`;
* removes remote app folders that are absent from SLSsteam `AdditionalApps` and contain no save payload;
* a folder containing only `state.cloudredirect` is treated as empty;
* `--force` also removes unmanaged folders that still contain save data;
* Google Drive folder deletion removes the folder entry, so later scans cannot rediscover it.

`cheevo` details:

* `cheevo [generate] [AppID] [--key=K] [--lang=L] [--all] [--force]`;
* `--all` with an AppID is an error;
* without a Steam Web API key it prints guidance and exits 1.

`report` output is sanitized: 32-hex tokens, emails, and `[U:1:...]` Steam IDs are redacted. The default file is `stm-report.txt` in the current directory.

### Hidden and folded commands

These still work, but they are hidden from help and completions because they are maintenance verbs:

| Hidden | Use this instead |
| :--- | :--- |
| `status` | `doctor --status` |
| `fix`, `repair` | `doctor --fix [AppID]` |
| `logs`, `log` | `report --logs [count]` |
| `credits`, `credit`, `authors`, `thanks` | `version --credits` |
| `snapshot`, `backup` | still callable; creates an install/config snapshot |
| `rollback`, `restore` | still callable; restores the latest snapshot |
| `purge`, `uninstall` | still callable; full local removal |
| `launch-hook`, `on-launch` | still callable; internal launch watcher |

`stm system install` auto-snapshots before changing the install, which is why `snapshot`/`rollback` were kept rather than deleted.

Short aliases: `gui`/`app` → `tui`, `rm` → `remove`, `ls` → `list`, `check-app` → `verify`, `cfg` → `config`, `doc`/`check` → `doctor`, `upgrade` → `update`, `achievements`/`achievement` → `cheevo`, `troubleshoot`/`support` → `report`, `autocomplete` → `completion`, `on-launch` → `launch-hook`, `-v`/`--version` → `version`, `-h`/`--help` → `help`.

### Environment variables

| Variable | Purpose |
| :--- | :--- |
| `HOME` | Base for paths not covered by an XDG variable |
| `XDG_DATA_HOME` | Absolute data root for components, generated launchers, and stm state; default `~/.local/share` |
| `XDG_CONFIG_HOME` | Absolute config root for SLSsteam, CloudRedirect, and environment.d; default `~/.config` |
| `ZDOTDIR` | zsh profile directory; default `HOME` |
| `STEAM_DIR` | Explicit Steam directory; otherwise several standard locations are probed |
| `STEAMCMD_PATH` | Use an existing SteamCMD binary instead of the managed portable copy |
| `STEAM_API_KEY` | Override stored Steam Web API key |
| `STM_STEAM_WEBAPI_TOKEN` | Store `webapi_token` for complete Steam Family ownership detection |
| `HUBCAP_API_KEY` | Override stored Hubcap key |
| `LUATOOLS_TOKEN` | Raw lua.tools token; takes priority over stored session |
| `STM_METADATA_PRIORITY` | Preferred metadata provider: `hubcap` or `luatools` |
| `STM_MANIFEST_URL` | Override remote manifest URL |
| `STM_HUBCAP_NO_CACHE` | Any non-empty value bypasses Hubcap cache reads |
| `STM_LUATOOLS_NO_CACHE` | Any non-empty value bypasses LuaTools cache and stale fallback |
| `STM_METADATA_IGNORE_BUDGET` | Any non-empty value ignores the local 20/day metadata budget for that command |
| `STM_HANDOFF_TIMING` | Any non-empty value writes `/tmp/stm-handoff-timing.log` |
| `STM_NO_SELF_UPDATE` | Exactly `1` disables self-update |
| `STM_CLOUDREDIRECT` | CloudRedirect hook gate: `off` skips, `on`/`auto` follows readiness, `force` injects a 64-bit hook and overrides disable gates |
| `STM_CLOUD_SCAN_TIMEOUT` | Remote cloud scan timeout, default `60s`; clamped to `10s`–`10m` |
| `XDG_STATE_HOME` | Absolute state root for metadata caches and `stm system purge`; default `~/.local/state` |
| `PATH` | Must contain `~/.local/bin` before system Steam paths |

`XDG_CURRENT_DESKTOP`, `XDG_SESSION_TYPE`, `DISPLAY`, and `WAYLAND_DISPLAY` are only recorded in support reports.

### When something goes wrong

Start with the boring commands. They solve most problems without guesswork:

```
stm system doctor
stm system doctor --fix
stm system doctor --status
stm game verify <appid>
stm report --logs
stm report
```

Then match the symptom:

**"Native install did not start"**
Steam did not accept the install command. Check that the API pipe exists, that Steam was restarted after plugins were deployed, and that `stm system doctor` is clean. A queued-only install is not success; retry with `stm game add <appid> --install`.

**"Saves: CloudRedirect is not ready"**
Run `stm system doctor --fix`, restart Steam through `~/.local/bin/steam`, and check `stm cloud ready`. The hook must be present and 64-bit; SLS config must have `DisableCloud: no`. The managed `local-first` mode serves saves from disk immediately and uploads queued saves in the background; sign in with `stm cloud auth <provider>` when you want those uploads to reach that provider.

**"Achievement schema or stats files are missing"**
First check `MaxSchemaTries` in `$XDG_CONFIG_HOME/SLSsteam/config.yaml`. When it is greater than `0`, SLSsteam fetches schemas at game launch and no Web API key is needed. If it is `0`, either enable it or set a key with `stm config set steam_api_key <key>` and run `stm game achievements generate <appid>` / `g` in details. Apps with no achievements are skipped as warnings.

**"No metadata provider is configured"**
Set a Hubcap key with `stm config set hubcap_key <key>`, set a Ryuu key with `stm config set ryuu_key <key>`, or log in to lua.tools from TUI Settings `[l]`. Without any of them, `stm game add` can still unlock the game in the library, but it cannot stage depot keys or manifests for a native download. Importing a Lua or zip source with depot keys also works.

**"Unable to inspect archive"**
No `7z`-compatible extractor is available. Install `7z`, `7za`, or `7zz` and make sure it is on `PATH`.

**"Invalid lua.tools login code"**
The code must be exactly six characters after trim and uppercase. Get a fresh one from the lua.tools Discord bot `/login`. If it is expired, generate another.

**"CloudRedirect hook skipped"**
`stm cloud ready` reported `unavailable` or `stm system doctor` reported an architecture mismatch. Reinstall CloudRedirect with `stm system install` and restart Steam. A local-first CloudRedirect still needs a usable 64-bit hook to serve saves; remote login is only required for queued uploads.

**Metadata looks stale or wrong**
There is no global cache bump. Run `stm system doctor` to inspect freshness and budget use. To force one AppID, use `STM_HUBCAP_NO_CACHE=1` or `STM_LUATOOLS_NO_CACHE=1` with that app's `stm game add`/repair command; this consumes provider quota.

**Steam update broke the hook**
Run `stm system doctor --fix`, then restart Steam. If it still fails, `stm system install` re-applies the managed components. `stm system rollback` restores the previous snapshot if an update made things worse.

For support, attach `stm-report.txt` from `stm report`, not raw logs. The report is sanitized. If you need to show a developer a log tail, use `stm report --logs`; that path is sanitized too.

### FAQ

**Does stm execute Lua files?**
No. Import is a static text parser. It reads `addappid`, `setManifestid`, and `addtoken`; it does not run Lua.

**Does stm patch SLSsteam?**
No. It deploys official AceSLS releases unmodified and configures them through native files.

**Do I need CloudRedirect?**
Not for the core hook. The CloudRedirect local hook/cache is required for the save/release gate in `add --install` and `verify`; a remote provider and login are optional and only needed for queued uploads.

**Can I still play games without importing a `.lua`?**
Yes. `stm game add <appid>` fetches metadata from Steam Store and the preferred metadata provider, falling back to the other only when needed. `.lua` import is for build locking and for cases where you already have a known-good build file.

**Why did a DLC update even though I locked the game?**
Only depots with an active pin are frozen. Unpinned DLC depots are allowed to update. Import the newer build `.lua` with `--lock` to pin those too.

**Why are unlocked DLCs missing from Steam?**
AceSLS reads the parent-to-child list under `DlcData:`. Unlocking the AppIDs is not enough. `stm game add`, TUI installs, and `stm system doctor --fix <appid>` now write that list from Steam Store and local appinfo metadata. Run `stm system doctor --fix <parent-appid>` for the game, then fully restart Steam.

**Why is `doctor` calmer about achievements than `verify`?**
`doctor` reports the effective achievement mode. SLSsteam schema fetching is informational because SLSsteam resolves schemas at launch. `verify` checks one app and is strict only when there is no schema source at all: `MaxSchemaTries: 0` and no Web API key.

**Is there a release page?**
Releases are published through the `binaries` and `components` branches plus tags. There is no GitLab release page to scrape.

**Where do I complain?**
Run `stm report`, read this manual's [troubleshooting](#when-something-goes-wrong) section, then open an issue with the sanitized report attached.
