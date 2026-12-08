import { useEffect, useState } from "react";
import {
  Award,
  CheckCircle2,
  ExternalLink,
  Plus,
  RefreshCw,
  ShieldCheck,
  Trash2,
  Wrench,
} from "lucide-react";
import { formatBytes, getApp } from "../api";
import type { GameDetails } from "../types";
import { GameCover } from "./GameCover";

interface GameDetailPanelProps {
  appId: number;
  mode: "add" | "manage";
  onAdded?: () => void;
  onRemoved?: () => void;
  onNotify: (kind: "ok" | "warn" | "err" | "info", msg: string) => void;
}

export function GameDetailPanel({
  appId,
  mode,
  onAdded,
  onRemoved,
  onNotify,
}: GameDetailPanelProps) {
  const [details, setDetails] = useState<GameDetails | null>(null);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState<string | null>(null);
  const [confirmRemove, setConfirmRemove] = useState(false);

  const [selectedDlcs, setSelectedDlcs] = useState<Record<number, boolean>>({});
  const [selectedDepots, setSelectedDepots] = useState<Record<number, boolean>>({});

  // Add options
  const [autoInstall, setAutoInstall] = useState(true);
  const [postInstall, setPostInstall] = useState(false);
  const [libraryOnly, setLibraryOnly] = useState(false);
  const [strictMode, setStrictMode] = useState(false);

  const loadDetails = async () => {
    setLoading(true);
    try {
      const res = await getApp().GetGameDetails(appId, "");
      setDetails(res);

      const dlcMap: Record<number, boolean> = {};
      for (const d of res.dlcs || []) {
        dlcMap[d.app_id] = d.selected;
      }
      setSelectedDlcs(dlcMap);

      const depotMap: Record<number, boolean> = {};
      for (const dp of res.depot_plan?.Depots || []) {
        depotMap[dp.ID] = dp.Selected;
      }
      setSelectedDepots(depotMap);
    } catch (e) {
      onNotify("err", String(e));
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    void loadDetails();
    setConfirmRemove(false);
  }, [appId]);

  const handleAdd = async () => {
    if (!details) return;
    setBusy("add");
    try {
      const dlcIds = Object.entries(selectedDlcs)
        .filter(([, v]) => v)
        .map(([k]) => Number(k));
      const res = await getApp().AddGame({
        app_id: details.app_id,
        lock_override: 0,
        auto_install: !libraryOnly && autoInstall,
        post_install: !libraryOnly && postInstall,
        library_only: libraryOnly,
        strict: strictMode,
        allow_incomplete: false,
        no_provider_preflight: false,
        ignore_metadata_budget: false,
        selected_dlcs: dlcIds,
        selected_depots: selectedDepots,
        selection_authoritative: true,
      });
      onNotify("ok", `Added ${res.app_name || `App ${res.app_id}`}`);
      onAdded?.();
    } catch (e) {
      onNotify("err", String(e));
    } finally {
      setBusy(null);
    }
  };

  const handleVerify = async () => {
    setBusy("verify");
    try {
      const res = await getApp().VerifyGame(appId);
      onNotify(res.passed ? "ok" : "warn", `${res.app_name}: ${res.passed ? "Passed" : "Needs attention"}`);
      await loadDetails();
    } catch (e) {
      onNotify("err", String(e));
    } finally {
      setBusy(null);
    }
  };

  const handleRepair = async () => {
    setBusy("repair");
    try {
      const res = await getApp().RepairGame(appId, false, "");
      onNotify("ok", `Repaired ${res.app_name}`);
      await loadDetails();
      onAdded?.();
    } catch (e) {
      onNotify("err", String(e));
    } finally {
      setBusy(null);
    }
  };

  const handlePostInstall = async () => {
    setBusy("post");
    try {
      const res = await getApp().PostInstallGame(appId);
      onNotify("ok", `Post-install ran ${res.Tasks?.length || 0} tasks`);
    } catch (e) {
      onNotify("err", String(e));
    } finally {
      setBusy(null);
    }
  };

  const handleAchievements = async () => {
    setBusy("ach");
    try {
      const res = await getApp().GenerateAchievements(appId, true, "english", false);
      const count = res.reduce((acc, r) => acc + (r.achievement_count || 0), 0);
      onNotify("ok", `Generated achievement schemas (${count} achievements)`);
      await loadDetails();
    } catch (e) {
      onNotify("err", String(e));
    } finally {
      setBusy(null);
    }
  };

  const handleRemove = async () => {
    setBusy("remove");
    try {
      await getApp().RemoveGame(appId);
      onNotify("ok", `Removed App ${appId} from library`);
      onRemoved?.();
    } catch (e) {
      onNotify("err", String(e));
    } finally {
      setBusy(null);
      setConfirmRemove(false);
    }
  };

  if (loading) {
    return <div className="muted">Loading details for App {appId}…</div>;
  }

  if (!details) {
    return <div className="empty-state">Unable to load details for App {appId}.</div>;
  }

  const depots = details.depot_plan?.Depots || [];
  const dlcs = details.dlcs || [];
  const checks = details.preflight?.checks || [];

  return (
    <div className="stack-md">
      {/* Header Banner */}
      <div className="grouped-card">
        <div style={{ height: 148, width: "100%", overflow: "hidden" }}>
          <GameCover
            appId={details.app_id}
            name={details.name}
            src={details.header_image}
            variant="header"
          />
        </div>
        <div className="grouped-row">
          <div style={{ minWidth: 0, flex: 1 }}>
            <div className="row-wrap">
              <span style={{ fontSize: 16, fontWeight: 700 }}>{details.name}</span>
              <span className="mono dim" style={{ fontSize: 12 }}>
                #{details.app_id}
              </span>
              {details.owned_or_family ? (
                <span className="tag tag-info">Owned / Family</span>
              ) : null}
            </div>
            <div className="row-sub">
              {[details.type, details.release_date, details.developers?.[0]]
                .filter(Boolean)
                .join(" · ") || "Steam Application"}
            </div>
          </div>
          <div className="row-wrap">
            <button
              className="btn btn-xs"
              onClick={() =>
                void getApp().OpenExternalURL(`https://steamdb.info/app/${details.app_id}/`)
              }
            >
              <ExternalLink size={12} /> SteamDB
            </button>
            <button className="btn btn-xs" onClick={() => void loadDetails()}>
              <RefreshCw size={12} />
            </button>
          </div>
        </div>
      </div>

      {/* Action Bar */}
      {mode === "add" ? (
        <div className="grouped-card">
          <div className="grouped-row" style={{ flexWrap: "wrap" }}>
            <div className="row-wrap" style={{ gap: 14 }}>
              <label className="checkbox-row">
                <input
                  type="checkbox"
                  checked={autoInstall}
                  disabled={libraryOnly}
                  onChange={(e) => setAutoInstall(e.target.checked)}
                />
                Trigger Steam install
              </label>
              <label className="checkbox-row">
                <input
                  type="checkbox"
                  checked={postInstall}
                  disabled={libraryOnly}
                  onChange={(e) => setPostInstall(e.target.checked)}
                />
                Post-install fixes
              </label>
              <label className="checkbox-row">
                <input
                  type="checkbox"
                  checked={libraryOnly}
                  onChange={(e) => setLibraryOnly(e.target.checked)}
                />
                Library only
              </label>
              <label className="checkbox-row">
                <input
                  type="checkbox"
                  checked={strictMode}
                  onChange={(e) => setStrictMode(e.target.checked)}
                />
                Strict
              </label>
            </div>
            <button
              className="btn btn-primary"
              disabled={busy !== null}
              onClick={() => void handleAdd()}
            >
              <Plus size={14} /> {busy === "add" ? "Adding…" : "Add Game"}
            </button>
          </div>
        </div>
      ) : (
        <div className="grouped-card">
          <div className="grouped-row" style={{ flexWrap: "wrap", gap: 8 }}>
            <div className="row-wrap">
              <button className="btn btn-sm" disabled={busy !== null} onClick={() => void handleVerify()}>
                <ShieldCheck size={13} /> {busy === "verify" ? "Verifying…" : "Verify"}
              </button>
              <button
                className="btn btn-primary btn-sm"
                disabled={busy !== null}
                onClick={() => void handleRepair()}
              >
                <Wrench size={13} /> {busy === "repair" ? "Repairing…" : "Repair"}
              </button>
              <button
                className="btn btn-sm"
                disabled={busy !== null}
                onClick={() => void handlePostInstall()}
              >
                <CheckCircle2 size={13} /> Post-Install
              </button>
              <button
                className="btn btn-sm"
                disabled={busy !== null}
                onClick={() => void handleAchievements()}
              >
                <Award size={13} /> Achievements
              </button>
            </div>
            {confirmRemove ? (
              <div className="row-wrap">
                <button className="btn btn-xs" onClick={() => setConfirmRemove(false)}>
                  Cancel
                </button>
                <button
                  className="btn btn-danger btn-xs"
                  disabled={busy !== null}
                  onClick={() => void handleRemove()}
                >
                  Confirm Remove
                </button>
              </div>
            ) : (
              <button
                className="btn btn-danger btn-sm"
                disabled={busy !== null}
                onClick={() => setConfirmRemove(true)}
              >
                <Trash2 size={13} /> Remove
              </button>
            )}
          </div>
        </div>
      )}

      {/* Preflight Checks */}
      {checks.length > 0 ? (
        <div className="grouped-card">
          {checks.map((c, idx) => (
            <div key={c.id}>
              {idx > 0 ? <div className="row-divider" /> : null}
              <div className="grouped-row">
                <div>
                  <div className="row-title">
                    <span
                      className={
                        c.severity === "blocking"
                          ? "danger-text"
                          : c.severity === "warning"
                            ? "warn-text"
                            : "muted"
                      }
                    >
                      {c.title}
                    </span>
                  </div>
                  <div className="row-sub">{c.detail}</div>
                </div>
                <span
                  className={`tag ${
                    c.severity === "blocking"
                      ? "tag-danger"
                      : c.severity === "warning"
                        ? "tag-warn"
                        : "tag-info"
                  }`}
                >
                  {c.severity}
                </span>
              </div>
            </div>
          ))}
        </div>
      ) : null}

      {/* Depots */}
      <div>
        <div className="row-wrap" style={{ justifyContent: "space-between", marginBottom: 8 }}>
          <span className="section-label" style={{ margin: 0 }}>
            Depots ({depots.length})
          </span>
          <span className="dim" style={{ fontSize: 12 }}>
            Platform: {details.depot_plan?.Platform || "linux"}
          </span>
        </div>
        {depots.length === 0 ? (
          <div className="empty-state">No depots discovered in current metadata.</div>
        ) : (
          <div className="grouped-card">
            {depots.map((dp) => (
              <div key={dp.ID} className="depot-row">
                <input
                  type="checkbox"
                  checked={!!selectedDepots[dp.ID]}
                  disabled={dp.Disabled || dp.Blacklisted}
                  onChange={(e) =>
                    setSelectedDepots((prev) => ({ ...prev, [dp.ID]: e.target.checked }))
                  }
                />
                <div style={{ flex: 1, minWidth: 0 }}>
                  <div className="row-wrap" style={{ gap: 6 }}>
                    <span className="mono" style={{ fontWeight: 600 }}>
                      {dp.ID}
                    </span>
                    {dp.DLCAppID > 0 ? <span className="tag tag-accent">DLC</span> : null}
                    {dp.Shared ? <span className="tag tag-shared">SHARED</span> : null}
                    {dp.Role ? <span className="dim" style={{ fontSize: 12 }}>{dp.Role}</span> : null}
                  </div>
                  <div className="row-sub mono" style={{ fontSize: 11.5 }}>
                    {dp.Size > 0 ? formatBytes(dp.Size) : "size unknown"}
                    {dp.OSList?.length ? ` · ${dp.OSList.join(",")}` : ""}
                    {dp.Language ? ` · ${dp.Language}` : ""}
                    {dp.Branch ? ` · ${dp.Branch}` : ""}
                  </div>
                </div>
                <div className="row-wrap" style={{ fontSize: 11 }}>
                  <span className={`tag ${dp.Key?.Value ? "tag-ok" : "tag-warn"}`}>
                    {dp.Key?.Value ? `Key (${dp.Key.Source || "cached"})` : "No Key"}
                  </span>
                  <span className={`tag ${dp.Manifest?.Value ? "tag-ok" : "tag-warn"}`}>
                    {dp.Manifest?.Value ? "Manifest" : "Missing"}
                  </span>
                </div>
              </div>
            ))}
          </div>
        )}
      </div>

      {/* DLCs */}
      {dlcs.length > 0 ? (
        <div>
          <div className="row-wrap" style={{ justifyContent: "space-between", marginBottom: 8 }}>
            <span className="section-label" style={{ margin: 0 }}>
              DLCs ({dlcs.length})
            </span>
            <div className="row-wrap">
              <button
                className="btn btn-xs"
                onClick={() => {
                  const next: Record<number, boolean> = {};
                  dlcs.forEach((d) => {
                    next[d.app_id] = true;
                  });
                  setSelectedDlcs(next);
                }}
              >
                Select All
              </button>
              <button
                className="btn btn-xs"
                onClick={() => {
                  const next: Record<number, boolean> = {};
                  dlcs.forEach((d) => {
                    next[d.app_id] = false;
                  });
                  setSelectedDlcs(next);
                }}
              >
                None
              </button>
            </div>
          </div>
          <div className="grouped-card" style={{ maxHeight: 260, overflowY: "auto" }}>
            {dlcs.map((dlc, idx) => (
              <div key={dlc.app_id}>
                {idx > 0 ? <div className="row-divider" /> : null}
                <label className="grouped-row" style={{ padding: "8px 14px", cursor: "pointer" }}>
                  <div className="row-leading">
                    <input
                      type="checkbox"
                      checked={!!selectedDlcs[dlc.app_id]}
                      onChange={(e) =>
                        setSelectedDlcs((prev) => ({
                          ...prev,
                          [dlc.app_id]: e.target.checked,
                        }))
                      }
                    />
                    <span style={{ fontSize: 13 }}>{dlc.name || `DLC ${dlc.app_id}`}</span>
                  </div>
                  <span className="mono dim" style={{ fontSize: 11.5 }}>
                    {dlc.app_id}
                  </span>
                </label>
              </div>
            ))}
          </div>
        </div>
      ) : null}
    </div>
  );
}
