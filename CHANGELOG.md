# Changelog

Notable changes to `stm`, newest first. Older patch releases are available in the git tags.

## v3.6.0 — End of Armada

Final Armada release and the last intentionally breaking transition. CloudRedirect is now local-first with event-driven background uploads to the previous remote provider. Stats sync is opt-in, hook readiness is visible through `stm cloud ready`, and `stm cloud stats <on|off>` controls the optional path. Steamless/DRM unpacking support is removed, the library shows Unlocked Content, and `stm doctor` stays quiet about achievements when no Steam Web API key is configured.

XDG data, config, and state roots are honored consistently; `ZDOTDIR` is respected; and AceSLS archives can be extracted with `7z`, `7za`, or `7zz`.

From here on, stm aims to be distro agnostic and to avoid breaking changes. If a breaking change is ever unavoidable, it will be called out prominently with migration guidance.

## v3.5.2 — Armada

Added POSIX `nuke.sh` and hardened config backfill, purge, and updater behavior. AceSLS and CloudRedirect components were unchanged.

## v3.5.1 — Armada

Replaced the CloudRedirect fork with a clean x86-64 build and fixed the double-preload and config-path issues. AceSLS components were unchanged.

## v3.5.0 — Armada

Hardened native installs and replaced timed metadata refreshes with lazy, budgeted Hubcap and lua.tools validation. AceSLS components were unchanged.

## v3.4.0 — Armada

Added `stm cloud auth <gdrive|onedrive>` and isolated lua.tools auth tests from the real user state. AceSLS components were unchanged.

## v3.3.0 — Armada

Fixed DLC visibility by writing `DlcData` and resolving DLC names. Run `stm doctor --fix <appid>` for games with missing DLCs.

## v3.2.0 — Armada

Added static `.lua` import and build locking, fixed TUI viewports, and folded overlapping commands into `doctor`, `report`, and `version`.

## v3.1.0 — Armada

Maintenance release for TUI search, metadata cache handling, lua.tools login, doctor hangs, and updater checksum verification.

## v3.0.0 — Armada

AceSLS-only baseline. Lumen/CEF runtime patching and fork-based SLSsteam assets were removed in favor of official AceSLS components.
