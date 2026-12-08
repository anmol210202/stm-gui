import { useEffect, useState } from "react";
import {
  AlertTriangle,
  CheckCircle2,
  Cloud,
  Cpu,
  Download,
  FolderOpen,
  Gamepad2,
  KeyRound,
  Play,
  RefreshCw,
  ShieldCheck,
  Upload,
} from "lucide-react";
import { getApp } from "../api";
import type {
  ConfigSnapshot,
  HostEnvironment,
  LibraryGameSummary,
  LuaImportPreview,
  NavTab,
  SystemOverview,
} from "../types";
import { GameCover } from "./GameCover";

interface HomeViewProps {
  system: SystemOverview | null;
  config: ConfigSnapshot | null;
  host: HostEnvironment | null;
  games: LibraryGameSummary[];
  droppedPath: string | null;
  onClearDroppedPath: () => void;
  onNavigate: (tab: NavTab) => void;
  onOpenGame: (appId: number) => void;
  onLibraryChanged: () => void;
  onNotify: (kind: "ok" | "warn" | "err" | "info", msg: string) => void;
}

export function HomeView({
  system,
  config,
  host,
  games,
  droppedPath,
  onClearDroppedPath,
  onNavigate,
  onOpenGame,
  onLibraryChanged,
  onNotify,
}: HomeViewProps) {
  const [preview, setPreview] = useState<LuaImportPreview | null>(null);
  const [previewSource, setPreviewSource] = useState("");
  const [loadingPreview, setLoadingPreview] = useState(false);
  const [importing, setImporting] = useState(false);
  const [busyAction, setBusyAction] = useState(false);

  const loadPreview = async (source: string) => {
    const trimmed = source.trim();
    if (!trimmed) return;
    setPreviewSource(trimmed);
    setLoadingPreview(true);
    try {
      const res = await getApp().PreviewLuaImport(trimmed, 0, 0);
      setPreview(res);
    } catch (e) {
      setPreview(null);
      onNotify("err", String(e));
    } finally {
      setLoadingPreview(false);
    }
  };

  useEffect(() => {
    if (droppedPath) {
      void loadPreview(droppedPath);
      onClearDroppedPath();
    }
  }, [droppedPath]);

  const handleBrowseFile = async () => {
    try {
      const p = await getApp().BrowseLuaOrZipFile();
      if (p) await loadPreview(p);
    } catch (e) {
      onNotify("err", String(e));
    }
  };

  const handleBrowseFolder = async () => {
    try {
      const p = await getApp().BrowseLuaFolder();
      if (p) await loadPreview(p);
    } catch (e) {
      onNotify("err", String(e));
    }
  };

  const handleQuickImport = async () => {
    if (!preview) return;
    setImporting(true);
    try {
      const res = await getApp().AddGame({
        app_id: preview.app_id,
        import_source: preview.source,
        lock_override: 0,
        auto_install: false,
        post_install: false,
        library_only: false,
        strict: false,
        allow_incomplete: false,
        no_provider_preflight: false,
        ignore_metadata_budget: false,
        selection_authoritative: false,
      });
      onNotify("ok", `Added ${res.app_name || `App ${res.app_id}`}`);
      setPreview(null);
      setPreviewSource("");
      onLibraryChanged();
    } catch (e) {
      onNotify("err", String(e));
    } finally {
      setImporting(false);
    }
  };

  const handleQuickSteam = async () => {
    setBusyAction(true);
    try {
      const pid = await getApp().LaunchSteam(true);
      onNotify("ok", `Steam active (PID ${pid})`);
      onLibraryChanged();
    } catch (e) {
      onNotify("err", String(e));
    } finally {
      setBusyAction(false);
    }
  };

  const handleInstallHook = async () => {
    setBusyAction(true);
    try {
      await getApp().InstallSystem(system?.active_arch || "64");
      onNotify("ok", "SLSsteam environment installed");
      onLibraryChanged();
    } catch (e) {
      onNotify("err", String(e));
    } finally {
      setBusyAction(false);
    }
  };

  const steamRunning = !!system?.steam_system?.SteamRunning;
  const hooked = !!system?.steam_system?.SLSsteamInjected;
  const hookReady = system?.wrapper_deployed && (hooked || !steamRunning);
  const providersCount = config?.configured_providers?.length ?? 0;
  const cloudMode = system?.cloud_ready?.mode ?? "unavailable";
  const recentGames = games.slice(0, 8);

  const needsSetup =
    !system?.wrapper_deployed ||
    !system?.steam_dir ||
    (host ? !host.has_7z : false) ||
    !!host?.flatpak_steam ||
    !!host?.snap_steam;

  return (
    <div className="page-centered">
      <div className="page-header">
        <div>
          <h1 className="page-title">Steam Tool Manager</h1>
          <p className="page-subtitle">
            {host?.os_name || "Linux"}
            {host?.desktop ? ` · ${host.desktop}` : ""}
            {host?.session_type ? ` (${host.session_type})` : ""}
          </p>
        </div>
        <button className="btn btn-primary btn-sm" onClick={() => onNavigate("add")}>
          <Download size={14} /> Add Game
        </button>
      </div>

      {/* Stat Tiles */}
      <div className="stat-grid-2">
        <button className="stat-tile" onClick={() => onNavigate("manage")}>
          <div>
            <div className="stat-value">{games.length}</div>
            <div className="stat-label">Managed Games</div>
          </div>
          <Gamepad2 size={22} className="dim" />
        </button>

        <div className="stat-tile" onClick={() => onNavigate("fixes")} role="button" tabIndex={0}>
          <div>
            <div
              className="stat-value"
              style={{
                fontSize: "19px",
                color: hookReady ? "var(--ok)" : "var(--warn)",
              }}
            >
              {system?.wrapper_deployed ? (hooked ? "Active" : "Deployed") : "Not Installed"}
            </div>
            <div className="stat-label">
              AceSLS Hook ({system?.active_arch ? `${system.active_arch}-bit` : "detecting…"})
            </div>
          </div>
          {!system?.wrapper_deployed ? (
            <button
              className="btn btn-primary btn-sm"
              disabled={busyAction}
              onClick={(e) => {
                e.stopPropagation();
                void handleInstallHook();
              }}
            >
              {busyAction ? "Installing…" : "Install"}
            </button>
          ) : (
            <ShieldCheck size={22} className={hookReady ? "ok-text" : "warn-text"} />
          )}
        </div>
      </div>

      {/* Distro / First-run Readiness Checklist */}
      {needsSetup ? (
        <div className="grouped-card" style={{ marginBottom: 16 }}>
          <div className="grouped-row">
            <div className="row-leading">
              <AlertTriangle size={16} className="warn-text" />
              <div>
                <div className="row-title">Environment Setup Checklist</div>
                <div className="row-sub">
                  Complete these checks for full Steam hook and archive support.
                </div>
              </div>
            </div>
            <button className="btn btn-xs" onClick={() => onNavigate("fixes")}>
              Open Doctor
            </button>
          </div>
          <div className="row-divider" />
          <div className="grouped-row" style={{ padding: "10px 16px" }}>
            <div className="row-leading">
              {system?.steam_dir ? (
                <CheckCircle2 size={15} className="ok-text" />
              ) : (
                <AlertTriangle size={15} className="warn-text" />
              )}
              <div className="row-sub" style={{ margin: 0 }}>
                {system?.steam_dir
                  ? `Native Steam detected (${system.steam_dir})`
                  : host?.flatpak_steam || host?.snap_steam
                    ? "Detected Flatpak/Snap Steam — AceSLS requires native Linux Steam (~/.local/share/Steam)."
                    : "Steam not detected yet — install native 64-bit Steam from your distro repo."}
              </div>
            </div>
          </div>
          {host && !host.has_7z ? (
            <>
              <div className="row-divider" />
              <div className="grouped-row" style={{ padding: "10px 16px" }}>
                <div className="row-leading">
                  <AlertTriangle size={15} className="warn-text" />
                  <div className="row-sub" style={{ margin: 0 }}>
                    Missing <code>7z</code> / <code>7za</code> / <code>7zz</code> extractor (install{" "}
                    <code>7zip</code> or <code>p7zip-full</code> before installing AceSLS).
                  </div>
                </div>
              </div>
            </>
          ) : null}
          {!system?.wrapper_deployed ? (
            <>
              <div className="row-divider" />
              <div className="grouped-row" style={{ padding: "10px 16px" }}>
                <div className="row-sub" style={{ margin: 0 }}>
                  Deploy official AceSLS SLSsteam, CloudRedirect, and launcher wrapper
                </div>
                <button
                  className="btn btn-primary btn-xs"
                  disabled={busyAction}
                  onClick={() => void handleInstallHook()}
                >
                  {busyAction ? "Installing…" : "Install Now"}
                </button>
              </div>
            </>
          ) : null}
        </div>
      ) : null}

      {/* Grouped Status Card */}
      <div className="grouped-card">
        <div className="grouped-row">
          <div className="row-leading">
            <Cpu size={17} className={steamRunning ? "ok-text" : "dim"} />
            <div>
              <div className="row-title">
                Steam Client:{" "}
                <span className={steamRunning ? "ok-text" : "warn-text"}>
                  {steamRunning
                    ? hooked
                      ? "Running with SLSsteam"
                      : "Running (Unhooked)"
                    : "Not Running"}
                </span>
              </div>
              <div className="row-sub">
                {system?.steam_dir || "Native Steam path not found yet"}
              </div>
            </div>
          </div>
          <button
            className="btn btn-sm"
            disabled={busyAction}
            onClick={() => void handleQuickSteam()}
          >
            {steamRunning ? <RefreshCw size={13} /> : <Play size={13} />}
            {steamRunning && !hooked ? "Relaunch Hooked" : steamRunning ? "Restart" : "Launch"}
          </button>
        </div>

        <div className="row-divider" />

        <button className="grouped-row clickable" onClick={() => onNavigate("settings")}>
          <div className="row-leading">
            <KeyRound size={17} className="accent-text" />
            <div>
              <div className="row-title">
                Providers &amp; Account:{" "}
                <span className="muted" style={{ fontWeight: 500 }}>
                  {providersCount > 0
                    ? config?.configured_providers?.join(", ")
                    : "SteamCMD / Public only"}
                </span>
              </div>
              <div className="row-sub">
                lua.tools:{" "}
                {config?.luatools_configured
                  ? "Authenticated"
                  : "Guest (sign in via Settings or sidebar)"}
              </div>
            </div>
          </div>
          <span className="dim" style={{ fontSize: 12 }}>Configure ›</span>
        </button>

        <div className="row-divider" />

        <button className="grouped-row clickable" onClick={() => onNavigate("cloud")}>
          <div className="row-leading">
            <Cloud size={17} style={{ color: "var(--cloud)" }} />
            <div>
              <div className="row-title">
                CloudRedirect:{" "}
                <span
                  className={
                    cloudMode === "configured"
                      ? "ok-text"
                      : cloudMode === "local-only"
                        ? "warn-text"
                        : "dim"
                  }
                >
                  {cloudMode === "configured"
                    ? `Enabled (${system?.cloud_ready?.provider || "Remote"})`
                    : cloudMode === "local-only"
                      ? "Local-only"
                      : "Not Configured"}
                </span>
              </div>
              <div className="row-sub">
                {system?.cloud_ready?.reason || "Remote Steam Cloud save redirection & orphan pruning"}
              </div>
            </div>
          </div>
          <span className="dim" style={{ fontSize: 12 }}>Manage ›</span>
        </button>
      </div>

      {/* DropZone */}
      <div className="section-label">Quick Import</div>
      <div className="dropzone">
        <Upload size={20} className="dim" style={{ marginBottom: 6 }} />
        <div className="dropzone-title">Drop a .lua file, .zip bundle, or manifest folder anywhere</div>
        <div className="dropzone-sub">
          Imports keys, pins, and DLC entries directly into your SLSsteam library.
        </div>
        <div className="dropzone-actions">
          <button className="btn btn-sm" onClick={() => void handleBrowseFile()}>
            <FolderOpen size={13} /> Browse .lua / .zip
          </button>
          <button className="btn btn-sm" onClick={() => void handleBrowseFolder()}>
            <FolderOpen size={13} /> Browse Folder
          </button>
        </div>

        {loadingPreview ? (
          <div className="muted" style={{ marginTop: 12, fontSize: 12 }}>
            Inspecting {previewSource}…
          </div>
        ) : null}

        {preview ? (
          <div
            className="grouped-card"
            style={{ marginTop: 14, textAlign: "left", padding: "12px 14px" }}
          >
            <div className="row-wrap" style={{ justifyContent: "space-between" }}>
              <div>
                <div className="row-title">
                  {preview.app_name || `App ${preview.app_id}`}{" "}
                  <span className="mono dim" style={{ fontSize: 12 }}>
                    ({preview.app_id})
                  </span>
                </div>
                <div className="row-sub mono" style={{ fontSize: 11.5 }}>
                  {preview.depot_key_count} keys · {preview.active_pin_count} pins ·{" "}
                  {preview.dlc_app_ids?.length || 0} DLCs · sha:{preview.sha256_short}
                </div>
              </div>
              <div className="row-wrap">
                <button
                  className="btn btn-sm"
                  onClick={() => {
                    setPreview(null);
                    setPreviewSource("");
                  }}
                >
                  Dismiss
                </button>
                <button
                  className="btn btn-primary btn-sm"
                  disabled={importing}
                  onClick={() => void handleQuickImport()}
                >
                  {importing ? "Adding…" : "Add to Library"}
                </button>
              </div>
            </div>
          </div>
        ) : null}
      </div>

      {/* Recent / Library Preview Grid */}
      <div
        className="row-wrap"
        style={{ justifyContent: "space-between", marginTop: 22, marginBottom: 8 }}
      >
        <span className="section-label" style={{ margin: 0 }}>
          Library Games
        </span>
        {games.length > 0 ? (
          <button className="btn btn-subtle btn-xs" onClick={() => onNavigate("manage")}>
            View all ({games.length}) ›
          </button>
        ) : null}
      </div>

      {recentGames.length === 0 ? (
        <div className="empty-state">
          No managed games yet. Search in <strong>Add</strong> or drop a <code>.lua</code> /{" "}
          <code>.zip</code> bundle above.
        </div>
      ) : (
        <div className="recent-grid">
          {recentGames.map((g) => (
            <button
              key={g.app_id}
              className="recent-card"
              onClick={() => onOpenGame(g.app_id)}
            >
              <div className="recent-cover">
                <GameCover appId={g.app_id} name={g.name} variant="header" />
              </div>
              <div className="recent-body">
                <div className="recent-title">{g.name || `App ${g.app_id}`}</div>
                <div className="recent-meta">
                  {g.app_id} · {g.installed ? "Installed" : "Library"}
                </div>
              </div>
            </button>
          ))}
        </div>
      )}
    </div>
  );
}
