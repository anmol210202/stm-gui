# Changelog

Notable changes to `stm`, newest first. Patch releases before v3.0.0 are visible in the git tags.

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
