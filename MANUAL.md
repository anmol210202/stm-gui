Steam Tool Manager (`stm`) manual
---------------------------------

This is the long version. The [README](README.md) is the short pitch; this file is for the person who wants to know what the commands actually touch, why a check failed, and which knob to turn. It is written for Linux and Steam Deck, from a normal user account. No root needed.

If you only read one section, read [The ordinary workflow](#the-ordinary-workflow) and [When something goes wrong](#when-something-goes-wrong).

### Contents

* [What stm is, and is not](#what-stm-is-and-is-not)
* [Install and first run](#install-and-first-run)
* [The ordinary workflow](#the-ordinary-workflow)
* [Words you will see](#words-you-will-see)
* [The TUI, key by key](#the-tui-key-by-key)
* [Adding games](#adding-games)
* [Importing `.lua` files and locking builds](#importing-lua-files-and-locking-builds)
* [Config, keys, and where things live](#config-keys-and-where-things-live)
* [Saves, achievements, and the release gates](#saves-achievements-and-the-release-gates)
* [Caches and refresh behavior](#caches-and-refresh-behavior)
* [DRM, 7z, and other awkward corners](#drm-7z-and-other-awkward-corners)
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
* optionally drives CloudRedirect, SLS-AH achievement schemas, and Steamless.

CloudRedirect, SLS-AH, Hubcap, Steamless, and Store search are add-ons. They are useful, but they are not part of the AceSLS hook and the core hook does not depend on them.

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
stm install
```

The shell installer downloads the verified binary from the `binaries` branch. `stm install` then handles the AceSLS component from the `components` mirror and the managed launchers.

No root is required, but the installer does write a few files outside `~/.local` so GUI sessions can find the wrapper:

* `~/.config/environment.d/60-stm.conf` puts `~/.local/bin` on `PATH`;
* `~/.bashrc`, `~/.profile`, and `~/.zshrc` get the same `PATH` edit;
* `~/.zfunc` is created for zsh completion;
* on SteamOS, a systemd user drop-in covers Gaming Mode.

You need an external `7z` on `PATH` for AceSLS archives. `stm` verifies the archive listing before extracting it, rejects path traversal, and checks the pinned SHA-256. If `7z` is missing, install fails loudly instead of pretending.

32-bit installs are no longer supported. `stm install --32` is a hard error. Use `--64` only if you need to force the 64-bit path.

After installing, run:

```
stm doctor
stm tui
```

`stm doctor` is the health check. It is not a vibe check; it notices a broken API pipe, a missing hook, CloudRedirect trouble, and Steam update drift.

### The ordinary workflow

Most days look like this:

```
stm tui
```

With no arguments and a real terminal, `stm` opens the TUI. With stdout redirected, it prints help instead.

From the TUI you can search the Store, add a game, watch its install state, check saves, and generate achievement schemas. If you prefer the shell:

```
stm search "Hollow Knight"
stm add 367520 --install
stm verify 367520
stm post 367520 --drm --shortcuts
```

What these do, in order:

1. `search` asks the Steam Store and shows AppIDs and DLCs.
2. `add` registers the AppID, fetches depot keys and manifest codes, writes the native SLS config, and can send the install command to Steam.
3. `verify` checks install, saves, and achievements and exits non-zero if a gate fails.
4. `post` runs optional work that is nicer after Steam has finished downloading: Steamless unpacking and shortcut refresh.

One important rule: `stm add --install` does not claim success for a zero-depot install or for a command that was merely queued. It waits for Steam to acknowledge the native install command, then checks the gates. If the download is still running when you want to do DRM or shortcuts, run `stm post <appid>` later.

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
* `p` — run post-install tasks.
* `g` — generate achievement schema.
* `u` — unpack SteamStub DRM.

**Search / Add**

* Type a title; an all-numeric query is treated as an AppID.
* `Enter` in the input runs the search.
* `Enter` on a result opens its details.
* `Esc` moves focus between the input and results.

**Details**

* `↑`/`↓` — scroll the DLC list.
* `Space` — toggle all DLCs.
* `Enter` or `i` — add and install in Steam.
* `a` — unlock in the library only.
* `g` — generate achievements.
* `u` — unpack DRM.
* `Esc` — back.

**Cloud Saves**

* `↑`/`↓` — move selection.
* `Enter` or `s` — sync the selected app, or all discovered apps if none is selected.
* `r` — refresh status.

**Settings**

| Key | Action |
| :--- | :--- |
| `w` | Steam Web API key, exactly 32 hex characters; saving it also triggers schema generation |
| `h` | Hubcap key |
| `l` | one-click Discord browser login for lua.tools |
| `c` | six-character Discord `/login` code |
| `t` | paste an existing lua.tools access token |
| `B` | toggle ignoring the local metadata budget for add/repair |
| `r` | refresh the current view |

When you are entering a value, `Enter` saves and `Esc` cancels.

Metadata caches are revalidated lazily during add/repair for the selected AppID only. Each provider is capped at 20 revalidations per day, and stale cache data is reused when a refresh fails or the cap is reached.

**Global**

* `q` — quit, or leave details/input first.
* `Ctrl+C` — quit, or leave details first.
* `r` — refresh Library, or Cloud when on tab 5.

### Adding games

`stm add` takes either an AppID or a Lua import path.

```
stm add 367520
stm add 367520 --install
stm add 367520 --post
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

Without `--install`, the game is unlocked in the Steam library and you click Install yourself. With `--install`, `stm` waits for Steam to accept and start the native install, then checks saves and achievements. A queued-only install is not success.

`--post` is ignored unless `--install` was used, because DRM unpacking before the files exist does not help anyone. If the download is still running, run `stm post <appid>` when it finishes.

The add command prints a summary in stages:

* `Import:` for Lua imports, including SHA-256 prefix, build ID, pin count, and lock state.
* `Hubcap:` for manifest lookup status.
* `Resolved N manifest request code(s)...`
* `Deployed N native download plugins; restart Steam if it was already running.`
* Then install, save, and achievement results.

Exit codes from `stm add`:

| Code | Meaning |
| :--- | :--- |
| `0` | Everything asked for succeeded |
| `1` | Handoff failed |
| `2` | Release-gate issues remain |
| `3` | Install failed |
| `4` | Post-install failed |

### Importing `.lua` files and locking builds

`stm add` accepts `.lua` files and `.zip` bundles. Parsing is static. `stm` reads the text; it never executes Lua and never starts CEF/Lumen.

It understands:

* `addappid(id)` and commented lines;
* `setManifestid(depot, "gid"[, size])` and commented lines;
* `addtoken(appid, "token")`;
* CRLF line endings;
* duplicate IDs;
* legacy `__index`-style pins;
* filenames like `<appid>_<buildid>.lua`.

Files are limited to 8 MiB for the `.lua` and 16 MiB for adjacent `.manifest` files. A `.zip` bundle may contain the `.lua` and matching `.manifest` files; absolute paths and `..` entries are rejected.

Locking rules:

* Active `setManifestid` lines are pins. Commented lines are not.
* `--lock` imports those pins, freezing only the depots that have one.
* `--no-lock` drops all pins but still imports depot keys, tokens, and DLCs.
* With neither flag, a filename containing a build ID locks automatically; a plain `.lua` with no build ID does not.
* Unpinned DLC depots can still update. A lock is not a full-game freezer unless every depot is pinned.
* To move to a newer build, import the newer `.lua` with `--lock`.

Adjacent files named `<depotID>_<manifestID>.manifest` seed the local depot cache for active pins. SHA-256 is computed from the file content and shown in the import note.

If both Hubcap and LuaTools know about the same depot key or manifest ID, Hubcap wins. LuaTools fills the gaps.

### Config, keys, and where things live

`config get` shows all three managed secrets, masked. There is no `config get <key>` yet.

```
stm config get
stm config set steam_api_key <32-hex-key>
stm config set hubcap_key <key>
stm config set luatools_token <token>
stm config unset luatools_token
```

| Canonical key | Aliases | Notes |
| :--- | :--- | :--- |
| `hubcap_key` | `hubcap`, `hubcap_api_key` | Env override: `HUBCAP_API_KEY` |
| `steam_api_key` | `steam_key`, `steam` | Env override: `STEAM_API_KEY`; also read from `~/.config/SLSsteam/.env` |
| `luatools_token` | `luatools`, `lua_tools_token` | Advanced raw-token fallback; no auto-refresh |

`unset` writes an empty value; it does not remove the JSON field. Unknown keys are rejected. Values are trimmed.

Paths:

| Path | What lives there |
| :--- | :--- |
| `~/.local/share/stm/state.json` | Architecture and key state |
| `~/.local/share/stm/apps.json` | Managed app list |
| `~/.local/share/stm/snapshots/` | Install/config snapshots, with `latest` |
| `$XDG_CONFIG_HOME/stm/manifest.json` | Local manifest override |
| `~/.config/SLSsteam/config.yaml` | Native hook config |
| `~/.local/share/SLSsteam/` | Official AceSLS files |
| `~/.local/bin/steam` | Managed launcher |
| `~/.local/share/CloudRedirect/` | CloudRedirect library and CLI |
| `~/.config/CloudRedirect/` | CloudRedirect config and storage |
| `~/.SLSsteam.log` | Hook log |
| `~/.local/state/stm/cache/` | Metadata caches |
| `/tmp/SLSsteam.API` | API pipe |

If `state.json` is missing or corrupt, `stm` treats the architecture as `unmanaged` and carries on. It does not crash.

The remote manifest normally comes from the GitLab raw URL. `STM_MANIFEST_URL` overrides it. A local manifest override under `~/.config/stm/manifest.json` is also honored.

### CloudRedirect login

`cloud_redirect_cli` checks authentication, lists saves, and syncs them. It does not perform the initial OAuth sign-in. Older setups used the Lumen Cloud Saves tab for that; `stm` now does it directly, so no Steam client, CEF overlay, or Lumen menu is needed.

```bash
stm cloud auth gdrive
stm cloud auth onedrive
```

`stm` binds a loopback callback, generates a PKCE challenge, prints the authorization URL, opens the default browser, waits up to five minutes, exchanges the code for a refresh token, and writes `~/.config/CloudRedirect/tokens_<provider>.json` with mode `0600`. It also updates `provider` and `token_paths` in `~/.config/CloudRedirect/config.json` without dropping fields it does not own.

If `xdg-open` cannot raise a browser, the URL is printed before the wait starts. Paste it into a browser on the same machine; the callback listener is local. OneDrive's registered client requires port `53682`, so that port must be free. Google Drive uses an available loopback port.

Verify the result with:

```bash
stm cloud status
```

For `folder`, `r2`, and `s3` there is no browser login. Those providers use the credentials and paths in CloudRedirect's own config instead.

### Saves, achievements, and the release gates

This is the part people most often misread. Saves and achievements are not cosmetic here.

**Saves** require:

* CloudRedirect config available;
* `stats_sync_enabled`, `sync_achievements`, and `sync_playtime` enabled;
* CloudRedirect status available and CLI installed;
* CloudRedirect authenticated;
* SLS config present and `DisableCloud: no`;
* the CloudRedirect hook present and matching the running architecture;
* if Steam is running, the hooks injected into it.

Steam being fully stopped is a warning, not a failure. A first-run CloudRedirect entry may be published only after the first Steam exit; that is a warning too.

**Achievements** require schema and stats stub files for the app and its DLCs under `~/.local/share/Steam/appcache/stats/`. Missing schemas add an issue and a hint that a Steam Web API key is needed. Apps with no achievements are skipped as warnings rather than failures.

Where the gates are enforced:

| Command | Behavior |
| :--- | :--- |
| `stm add --install` | Hard failure if gates fail; no success claim |
| `stm verify <appid>` | Exits 1 if install, saves, or achievements fail |
| `stm doctor --fix <appid>` | Exits 1 while any app issue remains |
| `stm doctor` | Save issues are hard; missing achievements here are informational |

That last row is deliberate. `doctor` checks the whole system, so it tells you about missing schemas without treating every unmanaged app as an emergency. The per-app commands are stricter.

### Caches and refresh behavior

Cache root is `~/.local/state/stm/cache`. Note that it is fixed, not moved by `XDG_DATA_HOME`.

| Source | Path | Lifetime | Bypass |
| :--- | :--- | :--- | :--- |
| Hubcap | `hubcap/<appid>-<keyhash>.json` | 24h | `STM_HUBCAP_NO_CACHE` |
| LuaTools | `luatools/<appid>.lua` | 24h | `STM_LUATOOLS_NO_CACHE` |
| Depot keys | `keys.json` | Persistent | none |

Hubcap keys cache by AppID plus a hash of the API key, so changing keys does not reuse someone else's answer. Negative "no manifest" results are cached too.

Nothing refetches on a timer, and there is no global "refresh cache" key. Expiry means the next add/repair for that AppID may revalidate it. Hubcap and LuaTools are limited to 20 revalidations per provider per day, tracked in `refresh_budget.json`; this leaves headroom under the providers' 25/day limit. If a refresh fails, or the local budget is exhausted, the last cached entry is reused with a warning. LuaTools also retries on rate limits and then tries a community mirror.

`STM_HUBCAP_NO_CACHE` and `STM_LUATOOLS_NO_CACHE` bypass fresh reads and stale fallback for a single run. To ignore only the local budget while keeping stale fallback, set `STM_METADATA_IGNORE_BUDGET` for a CLI command or press `B` in TUI Settings; the TUI toggle applies to subsequent add/repair actions in that session. Run `stm doctor` to see cache freshness and today's revalidation counts without fetching anything.

For a one-off timing trace of the add/handoff phases:

```
STM_HANDOFF_TIMING=1 stm add 367520
```

That writes `/tmp/stm-handoff-timing.log`. It is off by default.

### DRM, 7z, and other awkward corners

**7z** is required for AceSLS extraction. `stm` uses `7z l -slt` to inspect entries before extraction, rejects backslashes, NUL bytes, absolute paths, and `..` traversal, then uses `7z x`. A missing or broken `7z` gives "unable to inspect archive". A failed extraction gives "7z extraction failed".

**Steamless** is optional, for SteamStub DRM handling:

```
stm drm check 367520
stm drm unpack 367520
stm drm restore 367520
```

Resolution order for the CLI:

1. `$STEAMLESS_CLI`;
2. `~/.local/share/SLSsteam/steamless-bin/Steamless.CLI.exe`;
3. `~/.local/share/SLSsteam/tools/steamless-bin/...`;
4. `~/.local/share/SLSsteam/steamstub-bypass/...`;
5. `PATH` entries named `Steamless.CLI.exe`, `Steamless.CLI`, or `steamless`.

`.exe` needs Wine (`$WINE` or `wine` on `PATH`). `.dll` uses `dotnet`. Native binaries run directly. `unpack` writes a `.bak` if one does not exist, expects Steamless to produce `.unpacked.exe`, then replaces the original and restores permissions. `restore` puts the `.bak` back. Restart Steam after unpacking.

**LuaTools login** in TUI Settings has three paths:

* `l` — Discord PKCE in the browser. It binds `127.0.0.1:53789`, opens the browser, and waits up to five minutes. `Esc` cancels. If no browser opener exists, the URL is printed.
* `c` — Discord `/login` connect code. It is trimmed, uppercased, and must be exactly six characters. There is no `[A-Z0-9]` restriction; if the server rejects it, the error detail is shown. Expired codes report that they were already used or expired.
* `t` — raw access token, for advanced use. It stores no refresh token, so it will not auto-refresh.

Browser and code logins store access token, refresh token, and expiry, and refresh when less than two minutes remain.

### Command reference

| Command | Notes |
| :--- | :--- |
| `stm tui` | Interactive companion; no args in a TTY opens it |
| `stm search <title>` | Steam Store title/DLC search |
| `stm add <appid\|file.lua\|bundle.zip>` | Register or import; see flags above |
| `stm plan <appid> [--language <lang>]` | Preview depots, DLC, saves, achievements; default language `english` |
| `stm post <appid> [--drm] [--shortcuts]` | If any flag is given, only that task runs |
| `stm remove <appid>` | Remove from managed config |
| `stm list` | List managed/unlocked games |
| `stm verify <appid>` | Hard install/save/achievement check |
| `stm config get\|set\|unset ...` | Three supported keys only |
| `stm cloud status\|list\|auth\|sync` | Browser sign-in for `gdrive`/`onedrive`; `cloud` alone means status |
| `stm doctor [--status\|--fix [AppID]]` | System check; with AppID, app repair |
| `stm install [--64]` | Deploy AceSLS and managed launchers |
| `stm cheevo generate [AppID\|--all]` | `set-key <key>` configures the Web API key |
| `stm drm check\|unpack\|restore <AppID\|path>` | Steamless handling |
| `stm report [--logs [count]] [--copy] [--output path]` | Sanitized support bundle; log tail defaults to 50 lines |
| `stm update` | Self-update, unless `STM_NO_SELF_UPDATE=1` |
| `stm launch [--foreground] [steam args...]` | Managed wrapper; extra args go to Steam |
| `stm completion <bash\|zsh\|fish>` | Print completion script; no arg prints install recipes |
| `stm version [--credits]` | Version and component credits |
| `stm help` | Short help |

`cloud sync` details:

* `cloud sync [AppID...] [--account ID]`;
* `--all` and explicit AppIDs cannot be combined;
* `--account` requires a non-empty value;
* status/auth/scan calls time out after 8s, sync/publish after 60s.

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

`stm install` auto-snapshots before changing the install, which is why `snapshot`/`rollback` were kept rather than deleted.

Short aliases: `gui`/`app` → `tui`, `rm` → `remove`, `ls` → `list`, `check-app` → `verify`, `cfg` → `config`, `doc`/`check` → `doctor`, `upgrade` → `update`, `achievements`/`achievement` → `cheevo`, `steamless` → `drm`, `troubleshoot`/`support` → `report`, `autocomplete` → `completion`, `on-launch` → `launch-hook`, `-v`/`--version` → `version`, `-h`/`--help` → `help`.

### Environment variables

| Variable | Purpose |
| :--- | :--- |
| `HOME` | Base for nearly every path |
| `XDG_DATA_HOME` | STM data root; default `~/.local/share` |
| `XDG_CONFIG_HOME` | Config root; default `~/.config` |
| `STEAM_DIR` | Explicit Steam directory; otherwise several standard locations are probed |
| `STEAM_API_KEY` | Override stored Steam Web API key |
| `HUBCAP_API_KEY` | Override stored Hubcap key |
| `LUATOOLS_TOKEN` | Raw lua.tools token; takes priority over stored session |
| `STM_MANIFEST_URL` | Override remote manifest URL |
| `STM_HUBCAP_NO_CACHE` | Any non-empty value bypasses Hubcap cache reads |
| `STM_LUATOOLS_NO_CACHE` | Any non-empty value bypasses LuaTools cache and stale fallback |
| `STM_METADATA_IGNORE_BUDGET` | Any non-empty value ignores the local 20/day metadata budget for that command |
| `STM_HANDOFF_TIMING` | Any non-empty value writes `/tmp/stm-handoff-timing.log` |
| `STM_NO_SELF_UPDATE` | Exactly `1` disables self-update |
| `STEAMLESS_CLI` | Explicit Steamless CLI path |
| `WINE` | Wine binary for `Steamless.CLI.exe`; default `wine` on `PATH` |
| `PATH` | Must contain `~/.local/bin` before system Steam paths |

`XDG_CURRENT_DESKTOP`, `XDG_SESSION_TYPE`, `DISPLAY`, and `WAYLAND_DISPLAY` are only recorded in support reports.

### When something goes wrong

Start with the boring commands. They solve most problems without guesswork:

```
stm doctor
stm doctor --fix
stm doctor --status
stm verify <appid>
stm report --logs
stm report
```

Then match the symptom:

**"Native install did not start"**
Steam did not accept the install command. Check that the API pipe exists, that Steam was restarted after plugins were deployed, and that `stm doctor` is clean. A queued-only install is not success; retry with `stm add <appid> --install`.

**"Saves: CloudRedirect is not ready"**
Run `stm doctor --fix`, restart Steam through `~/.local/bin/steam`, and check `stm cloud status`. CloudRedirect must be authenticated and the hook architecture must match. First-time entries may only appear after Steam exits once.

**"Achievement schema or stats files are missing"**
Set a Steam Web API key with `stm config set steam_api_key <key>` or TUI Settings `w`, then `stm cheevo generate <appid>` / `g` in details. Apps with no achievements are skipped as warnings.

**"Unable to inspect archive"**
`7z` is missing or broken. Install it and make sure it is on `PATH`.

**"Steamless CLI not found"**
Set `STEAMLESS_CLI`, install Steamless under `~/.local/share/SLSsteam/steamless-bin`, or put a supported executable on `PATH`. `.exe` needs Wine.

**"Invalid lua.tools login code"**
The code must be exactly six characters after trim and uppercase. Get a fresh one from the lua.tools Discord bot `/login`. If it is expired, generate another.

**"Cloud Saves hidden!"**
The CloudRedirect hook is missing or its architecture does not match the running Steam. Reinstall CloudRedirect with `stm install` and restart Steam.

**Metadata looks stale or wrong**
There is no global cache bump. Run `stm doctor` to inspect freshness and budget use. To force one AppID, use `STM_HUBCAP_NO_CACHE=1` or `STM_LUATOOLS_NO_CACHE=1` with that app's `stm add`/repair command; this consumes provider quota.

**Steam update broke the hook**
Run `stm doctor --fix`, then restart Steam. If it still fails, `stm install` re-applies the managed components. `stm rollback` restores the previous snapshot if an update made things worse.

For support, attach `stm-report.txt` from `stm report`, not raw logs. The report is sanitized. If you need to show a developer a log tail, use `stm report --logs`; that path is sanitized too.

### FAQ

**Does stm execute Lua files?**
No. Import is a static text parser. It reads `addappid`, `setManifestid`, and `addtoken`; it does not run Lua.

**Does stm patch SLSsteam?**
No. It deploys official AceSLS releases unmodified and configures them through native files.

**Do I need CloudRedirect?**
Not for the core hook. It is required only if you want the save/release-gate guarantees around `add --install` and `verify`.

**Can I still play games without importing a `.lua`?**
Yes. `stm add <appid>` fetches metadata from Steam Store, Hubcap, and lua.tools. `.lua` import is for build locking and for cases where you already have a known-good build file.

**Why did a DLC update even though I locked the game?**
Only depots with an active pin are frozen. Unpinned DLC depots are allowed to update. Import the newer build `.lua` with `--lock` to pin those too.

**Why are unlocked DLCs missing from Steam?**
AceSLS reads the parent-to-child list under `DlcData:`. Unlocking the AppIDs is not enough. `stm add`, TUI installs, and `stm doctor --fix <appid>` now write that list from Steam Store and local appinfo metadata. Run `stm doctor --fix <parent-appid>` for the game, then fully restart Steam.

**Why is `doctor` calmer about achievements than `verify`?**
`doctor` checks the whole machine and treats missing schemas as informational. `verify` checks one app and is strict. Both are intentional.

**Is there a release page?**
Releases are published through the `binaries` and `components` branches plus tags. There is no GitLab release page to scrape.

**Where do I complain?**
Run `stm report`, read this manual's [troubleshooting](#when-something-goes-wrong) section, then open an issue with the sanitized report attached.
