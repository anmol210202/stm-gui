import { useEffect, useState } from "react";
import {
  Cloud,
  CloudUpload,
  LogOut,
  Play,
  RefreshCw,
  ShieldAlert,
  Trash2,
} from "lucide-react";
import { getApp } from "../api";
import type { CloudOverview, LibraryGameSummary, PruneReport, SystemOverview } from "../types";

interface CloudViewProps {
  system: SystemOverview | null;
  games: LibraryGameSummary[];
  onRefreshSystem: () => void;
  onNotify: (kind: "ok" | "warn" | "err" | "info", msg: string) => void;
}

export function CloudView({
  system,
  games,
  onRefreshSystem,
  onNotify,
}: CloudViewProps) {
  const [overview, setOverview] = useState<CloudOverview | null>(null);
  const [provider, setProvider] = useState("gdrive");
  const [selectedApps, setSelectedApps] = useState<Record<number, boolean>>({});
  const [webToken, setWebToken] = useState("");
  const [showExcludeOwned, setShowExcludeOwned] = useState(false);
  const [pruneReport, setPruneReport] = useState<PruneReport | null>(null);
  const [busy, setBusy] = useState<string | null>(null);

  const loadCloud = async (waitScan = false) => {
    setBusy("load");
    try {
      const ov = await getApp().GetCloudOverview(waitScan);
      setOverview(ov);
      if (ov.status?.Provider) setProvider(ov.status.Provider);
    } catch (e) {
      onNotify("err", String(e));
    } finally {
      setBusy(null);
    }
  };

  useEffect(() => {
    void loadCloud(false);
  }, []);

  const handleOAuthStart = async () => {
    setBusy("oauth");
    try {
      const res = await getApp().StartCloudOAuth(provider);
      onNotify("ok", `Authenticated ${res.provider}`);
      await loadCloud(true);
      onRefreshSystem();
    } catch (e) {
      onNotify("err", String(e));
    } finally {
      setBusy(null);
    }
  };

  const handleLogout = async () => {
    setBusy("logout");
    try {
      await getApp().LogoutCloud(provider, false);
      onNotify("ok", `Signed out of ${provider}`);
      await loadCloud(false);
      onRefreshSystem();
    } catch (e) {
      onNotify("err", String(e));
    } finally {
      setBusy(null);
    }
  };

  const handleToggleStats = async (enabled: boolean) => {
    try {
      await getApp().SetCloudStatsSync(enabled);
      onNotify("ok", `Stats sync ${enabled ? "enabled" : "disabled"}`);
      await loadCloud(false);
    } catch (e) {
      onNotify("err", String(e));
    }
  };

  const handleSync = async (syncAll: boolean) => {
    const ids = Object.entries(selectedApps)
      .filter(([, v]) => v)
      .map(([k]) => Number(k));
    if (!syncAll && ids.length === 0) {
      onNotify("warn", "Select at least one app or click Sync All.");
      return;
    }
    setBusy("sync");
    try {
      const res = await getApp().SyncCloudApps(ids, syncAll, overview?.status?.AccountID || "", false);
      const okCount = res.filter((r) => r.Success).length;
      onNotify("ok", `Synced ${okCount}/${res.length} apps`);
      await loadCloud(false);
    } catch (e) {
      onNotify("err", String(e));
    } finally {
      setBusy(null);
    }
  };

  const handlePublish = async () => {
    const ids = Object.entries(selectedApps)
      .filter(([, v]) => v)
      .map(([k]) => Number(k));
    if (ids.length === 0) {
      onNotify("warn", "Select at least one app to publish.");
      return;
    }
    setBusy("publish");
    try {
      const res = await getApp().PublishCloudApps(ids, overview?.status?.AccountID || "");
      const okCount = res.filter((r) => r.Success).length;
      onNotify("ok", `Published ${okCount}/${res.length} apps`);
      await loadCloud(false);
    } catch (e) {
      onNotify("err", String(e));
    } finally {
      setBusy(null);
    }
  };

  const handlePrune = async (dryRun: boolean) => {
    setBusy(dryRun ? "prune-dry" : "prune-apply");
    try {
      const rep = await getApp().PruneCloudFolders(
        overview?.status?.AccountID || "",
        dryRun,
        !dryRun,
      );
      setPruneReport(rep);
      onNotify(
        "info",
        dryRun
          ? `Dry-run: ${rep.items?.length || 0} candidate orphan folders`
          : `Pruned ${rep.pruned_count} folders`,
      );
    } catch (e) {
      onNotify("err", String(e));
    } finally {
      setBusy(null);
    }
  };

  const handleExcludeOwned = async () => {
    if (!webToken.trim()) return;
    setBusy("exclude");
    try {
      const res = await getApp().ExcludeOwnedFromCloud(webToken.trim());
      onNotify("ok", `Excluded ${res.removed_count} owned apps from CloudRedirect`);
      setWebToken("");
      setShowExcludeOwned(false);
      await loadCloud(false);
    } catch (e) {
      onNotify("err", String(e));
    } finally {
      setBusy(null);
    }
  };

  const handleLaunchSteam = async () => {
    setBusy("steam");
    try {
      const pid = await getApp().LaunchSteam(true);
      onNotify("ok", `Steam active (PID ${pid})`);
      onRefreshSystem();
    } catch (e) {
      onNotify("err", String(e));
    } finally {
      setBusy(null);
    }
  };

  const hookActive = !!system?.steam_system?.SLSsteamInjected;
  const ready = overview?.ready || system?.cloud_ready;
  const cloudApps = overview?.status?.Apps || [];
  const pendingQueue = overview?.pending_queue || [];

  return (
    <div className="page-centered">
      <div className="page-header">
        <div>
          <h1 className="page-title">Mode &amp; Cloud</h1>
          <p className="page-subtitle">
            Manage AceSLS injection mode, CloudRedirect provider authentication, and save sync.
          </p>
        </div>
        <button className="btn btn-sm" disabled={busy !== null} onClick={() => void loadCloud(true)}>
          <RefreshCw size={13} /> Refresh
        </button>
      </div>

      {/* Mode Card 1: AceSLS / SLSsteam (LuaTools ModeView.xaml pattern) */}
      <div className="mode-card">
        <div>
          <div className="mode-card-title-row">
            <span className="mode-card-title">AceSLS Wrapper Mode</span>
            <span className={`tag ${system?.wrapper_deployed ? "tag-ok" : "tag-warn"}`}>
              {hookActive ? "Active in Steam" : system?.wrapper_deployed ? "Deployed" : "Not Installed"}
            </span>
            <span className="tag tag-info">Recommended</span>
          </div>
          <div className="mode-card-desc">
            Injects SLSsteam.so cleanly via the Steam wrapper while preserving native Proton, DLC, and
            Steam Cloud behavior.
          </div>
          <div className="mode-card-meta">
            Architecture: {system?.active_arch || "64"}-bit · Steam Client:{" "}
            {system?.steam_client_version || "auto"}
          </div>
        </div>
        <button
          className="btn btn-sm"
          disabled={busy !== null}
          onClick={() => void handleLaunchSteam()}
        >
          <Play size={13} /> {system?.steam_system?.SteamRunning ? "Restart Steam" : "Launch Steam"}
        </button>
      </div>

      {/* Mode Card 2: CloudRedirect */}
      <div className="mode-card">
        <div style={{ flex: 1 }}>
          <div className="mode-card-title-row">
            <Cloud size={17} style={{ color: "var(--cloud)" }} />
            <span className="mode-card-title">CloudRedirect Sync</span>
            <span
              className={`tag ${
                ready?.mode === "configured"
                  ? "tag-ok"
                  : ready?.mode === "local-only"
                    ? "tag-warn"
                    : "tag-accent"
              }`}
            >
              {ready?.mode === "configured"
                ? "Configured"
                : ready?.mode === "local-only"
                  ? "Local-only"
                  : "Unconfigured"}
            </span>
          </div>
          <div className="mode-card-desc">
            Redirects Steam Cloud saves for managed AppIDs to your personal Google Drive or OneDrive
            storage via rclone.
          </div>
          <div className="mode-card-meta">
            Account ID: <span className="mono">{overview?.status?.AccountID || "—"}</span> · Storage:{" "}
            <span className="mono">{overview?.status?.StorageRoot || "default"}</span>
          </div>
        </div>
        <div className="stack-sm" style={{ alignItems: "flex-end" }}>
          <div className="row-wrap">
            <select
              className="select"
              style={{ height: 28, fontSize: 12 }}
              value={provider}
              onChange={(e) => setProvider(e.target.value)}
            >
              <option value="gdrive">Google Drive</option>
              <option value="onedrive">OneDrive</option>
            </select>
            {overview?.status?.Authenticated ? (
              <button className="btn btn-sm" disabled={busy !== null} onClick={() => void handleLogout()}>
                <LogOut size={13} /> Sign Out
              </button>
            ) : (
              <button
                className="btn btn-primary btn-sm"
                disabled={busy !== null}
                onClick={() => void handleOAuthStart()}
              >
                {busy === "oauth" ? "Waiting…" : "Sign In"}
              </button>
            )}
          </div>
          {busy === "oauth" ? (
            <button
              className="btn btn-xs"
              onClick={() => void getApp().CancelCloudOAuth()}
            >
              Cancel OAuth
            </button>
          ) : null}
        </div>
      </div>

      {/* Sync Controls & Stats Switch */}
      <div className="section-label">Cloud Actions &amp; Options</div>
      <div className="grouped-card">
        <div className="grouped-row" style={{ flexWrap: "wrap" }}>
          <div className="row-wrap">
            <button
              className="btn btn-primary btn-sm"
              disabled={busy !== null}
              onClick={() => void handleSync(true)}
            >
              <RefreshCw size={13} /> Sync All
            </button>
            <button
              className="btn btn-sm"
              disabled={busy !== null}
              onClick={() => void handleSync(false)}
            >
              Sync Selected
            </button>
            <button
              className="btn btn-sm"
              disabled={busy !== null}
              onClick={() => void handlePublish()}
            >
              <CloudUpload size={13} /> Publish Selected
            </button>
          </div>

          <label className="checkbox-row">
            <input
              type="checkbox"
              checked={!!overview?.config?.stats_sync_enabled}
              onChange={(e) => void handleToggleStats(e.target.checked)}
            />
            Sync Stats &amp; Achievements
          </label>
        </div>

        <div className="row-divider" />

        <div className="grouped-row" style={{ flexWrap: "wrap" }}>
          <div className="row-sub">
            Exclude legitimately owned Steam apps or clean orphaned remote folders.
          </div>
          <div className="row-wrap">
            <button
              className="btn btn-xs"
              onClick={() => setShowExcludeOwned((s) => !s)}
            >
              <ShieldAlert size={12} /> Exclude Owned
            </button>
            <button
              className="btn btn-xs"
              disabled={busy !== null}
              onClick={() => void handlePrune(true)}
            >
              Prune Dry-Run
            </button>
            {pruneReport && pruneReport.items?.length > 0 ? (
              <button
                className="btn btn-danger btn-xs"
                disabled={busy !== null}
                onClick={() => void handlePrune(false)}
              >
                <Trash2 size={12} /> Confirm Prune
              </button>
            ) : null}
          </div>
        </div>

        {showExcludeOwned ? (
          <>
            <div className="row-divider" />
            <div className="grouped-row">
              <input
                type="password"
                className="input input-full mono"
                placeholder="Paste Steam Web API token to exclude owned games…"
                value={webToken}
                onChange={(e) => setWebToken(e.target.value)}
              />
              <button
                className="btn btn-primary btn-sm"
                disabled={busy !== null || !webToken.trim()}
                onClick={() => void handleExcludeOwned()}
              >
                Apply
              </button>
            </div>
          </>
        ) : null}
      </div>

      {/* Prune Results */}
      {pruneReport ? (
        <>
          <div className="section-label">
            Orphan Folder Scan ({pruneReport.items?.length || 0})
          </div>
          <div className="grouped-card">
            {pruneReport.items?.length ? (
              <table className="clean-table">
                <thead>
                  <tr>
                    <th>App</th>
                    <th>Files</th>
                    <th>Action</th>
                  </tr>
                </thead>
                <tbody>
                  {pruneReport.items.map((item) => (
                    <tr key={item.app_id}>
                      <td>
                        {item.app_name || `App ${item.app_id}`}{" "}
                        <span className="mono dim">({item.app_id})</span>
                      </td>
                      <td className="mono">{item.file_count}</td>
                      <td>
                        <span className="tag">{item.action}</span>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            ) : (
              <div className="grouped-row">
                <span className="dim">No orphaned remote save folders found.</span>
              </div>
            )}
          </div>
        </>
      ) : null}

      {/* Cloud Apps & Library Selection */}
      <div className="section-label">
        Tracked Cloud Apps ({cloudApps.length || games.length})
        {pendingQueue.length > 0 ? ` · ${pendingQueue.length} pending publish` : ""}
      </div>
      <div className="grouped-card">
        {games.length === 0 && cloudApps.length === 0 ? (
          <div className="grouped-row">
            <span className="dim">No managed games discovered for CloudRedirect.</span>
          </div>
        ) : (
          <table className="clean-table">
            <thead>
              <tr>
                <th style={{ width: 32 }} />
                <th>Game</th>
                <th>AppID</th>
                <th>Cloud Status</th>
              </tr>
            </thead>
            <tbody>
              {(games.length > 0
                ? games.map((g) => ({
                    app_id: g.app_id,
                    name: g.name,
                    ready: g.saves?.ready,
                    note: g.saves?.issues?.[0] || g.saves?.provider || "Local",
                  }))
                : cloudApps.map((a) => ({
                    app_id: a.AppID,
                    name: a.Name,
                    ready: true,
                    note: a.RemoteUpdated || "Remote",
                  }))
              ).map((row) => (
                <tr key={row.app_id}>
                  <td>
                    <input
                      type="checkbox"
                      checked={!!selectedApps[row.app_id]}
                      onChange={(e) =>
                        setSelectedApps((p) => ({ ...p, [row.app_id]: e.target.checked }))
                      }
                    />
                  </td>
                  <td style={{ fontWeight: 500 }}>{row.name || `App ${row.app_id}`}</td>
                  <td className="mono dim">{row.app_id}</td>
                  <td>
                    <span className={`tag ${row.ready ? "tag-ok" : "tag-warn"}`}>
                      {row.ready ? "Ready" : row.note}
                    </span>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
    </div>
  );
}
