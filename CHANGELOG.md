# Changelog

Notable changes to `stm`, newest first. Patch releases before v3.0.0 are visible in the git tags.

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
