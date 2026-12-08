import { useEffect, useMemo, useState } from "react";
import {
  ChevronLeft,
  ChevronRight,
  Download,
  RefreshCw,
  Search,
  Wrench,
} from "lucide-react";
import { formatBytes, getApp } from "../api";
import type {
  GameDetails,
  HubcapManifestContents,
  HubcapUpdate,
  LibraryGameSummary,
  MetadataExplainResult,
  MetadataOverview,
} from "../types";
import { GameCover } from "./GameCover";

type DepotsSubTab = "depots" | "updates" | "tools";

interface MetadataViewProps {
  games: LibraryGameSummary[];
  onLibraryChanged: () => void;
  onNotify: (kind: "ok" | "warn" | "err" | "info", msg: string) => void;
}

const PAGE_SIZE = 14;

export function MetadataView({
  games,
  onLibraryChanged,
  onNotify,
}: MetadataViewProps) {
  const [subTab, setSubTab] = useState<DepotsSubTab>("depots");
  const [sidebarSearch, setSidebarSearch] = useState("");
  const [page, setPage] = useState(0);
  const [selectedAppId, setSelectedAppId] = useState<number>(games[0]?.app_id || 0);

  const [details, setDetails] = useState<GameDetails | null>(null);
  const [explain, setExplain] = useState<MetadataExplainResult | null>(null);
  const [contents, setContents] = useState<HubcapManifestContents | null>(null);
  const [overview, setOverview] = useState<MetadataOverview | null>(null);
  const [updates, setUpdates] = useState<HubcapUpdate[]>([]);
  const [selectedUpdates, setSelectedUpdates] = useState<Record<number, boolean>>({});
  const [ignoreBudget, setIgnoreBudget] = useState(false);

  const [repairDepotId, setRepairDepotId] = useState("");
  const [repairManifestId, setRepairManifestId] = useState("");
  const [ryuuBranch, setRyuuBranch] = useState("public");
  const [busy, setBusy] = useState<string | null>(null);

  const filteredGames = useMemo(() => {
    const q = sidebarSearch.trim().toLowerCase();
    if (!q) return games;
    return games.filter(
      (g) =>
        (g.name || "").toLowerCase().includes(q) || String(g.app_id).includes(q),
    );
  }, [games, sidebarSearch]);

  const totalPages = Math.max(1, Math.ceil(filteredGames.length / PAGE_SIZE));
  const safePage = Math.min(page, totalPages - 1);
  const pagedGames = filteredGames.slice(
    safePage * PAGE_SIZE,
    safePage * PAGE_SIZE + PAGE_SIZE,
  );

  useEffect(() => {
    if (!selectedAppId && games.length > 0) {
      setSelectedAppId(games[0].app_id);
    }
  }, [games]);

  const loadOverview = async () => {
    try {
      const ov = await getApp().GetMetadataOverview();
      setOverview(ov);
    } catch {
      // non-fatal
    }
  };

  const loadSelectedApp = async (appId: number) => {
    if (!appId) return;
    setBusy("load-app");
    try {
      const [det, exp, cnt] = await Promise.allSettled([
        getApp().GetGameDetails(appId, ""),
        getApp().ExplainMetadata(appId),
        getApp().GetHubcapContents(appId),
      ]);
      setDetails(det.status === "fulfilled" ? det.value : null);
      setExplain(exp.status === "fulfilled" ? exp.value : null);
      setContents(cnt.status === "fulfilled" ? cnt.value : null);
    } finally {
      setBusy(null);
    }
  };

  useEffect(() => {
    void loadOverview();
  }, []);

  useEffect(() => {
    if (selectedAppId > 0) {
      void loadSelectedApp(selectedAppId);
    }
  }, [selectedAppId]);

  const handleCheckUpdates = async () => {
    setBusy("check-updates");
    try {
      const res = await getApp().CheckHubcapUpdates();
      setUpdates(res || []);
      const next: Record<number, boolean> = {};
      for (const u of res || []) {
        if (u.Status === "update_available") next[u.AppID] = true;
      }
      setSelectedUpdates(next);
      onNotify("info", `Checked ${res?.length || 0} Hubcap entries`);
    } catch (e) {
      onNotify("err", String(e));
    } finally {
      setBusy(null);
    }
  };

  const handleApplyUpdates = async () => {
    const ids = Object.entries(selectedUpdates)
      .filter(([, v]) => v)
      .map(([k]) => Number(k));
    if (ids.length === 0) return;
    setBusy("apply-updates");
    try {
      const res = await getApp().ApplyHubcapUpdates(ids, ignoreBudget);
      const okCount = res.filter((r) => r.success).length;
      onNotify("ok", `Applied ${okCount}/${res.length} Hubcap updates`);
      onLibraryChanged();
      await handleCheckUpdates();
    } catch (e) {
      onNotify("err", String(e));
    } finally {
      setBusy(null);
    }
  };

  const handleRepairManifest = async () => {
    if (!selectedAppId || !repairDepotId.trim()) return;
    setBusy("repair-manifest");
    try {
      const res = await getApp().RepairManifest({
        app_id: selectedAppId,
        depot_id: Number(repairDepotId),
        manifest_id: repairManifestId.trim(),
      });
      onNotify(
        "ok",
        `Manifest ${res.manifest_id} written (${res.caches_written} cache entries)`,
      );
      await loadSelectedApp(selectedAppId);
    } catch (e) {
      onNotify("err", String(e));
    } finally {
      setBusy(null);
    }
  };

  const handleRequestRyuu = async (kind: "request" | "update" | "branch") => {
    if (!selectedAppId) return;
    setBusy(`ryuu-${kind}`);
    try {
      const msg = await getApp().RequestRyuu(kind, selectedAppId, ryuuBranch || "public");
      onNotify("ok", msg || `Ryuu ${kind} request submitted`);
    } catch (e) {
      onNotify("err", String(e));
    } finally {
      setBusy(null);
    }
  };

  const activeGame = games.find((g) => g.app_id === selectedAppId);
  const depots = details?.depot_plan?.Depots || explain?.depot_plan?.Depots || [];

  return (
    <div className="depots-workspace">
      {/* Left GameListSidebar (LuaTools GameListSidebar.xaml pattern) */}
      <aside className="game-sidebar">
        <div className="game-sidebar-search">
          <div className="input-wrap">
            <span className="input-icon">
              <Search size={13} />
            </span>
            <input
              className="input input-full input-with-icon"
              style={{ height: 30, fontSize: 12.5 }}
              placeholder="Filter games…"
              value={sidebarSearch}
              onChange={(e) => {
                setSidebarSearch(e.target.value);
                setPage(0);
              }}
            />
          </div>
        </div>

        <div className="game-sidebar-list">
          {pagedGames.length === 0 ? (
            <div className="dim" style={{ padding: 14, fontSize: 12, textAlign: "center" }}>
              No games
            </div>
          ) : (
            pagedGames.map((g) => (
              <button
                key={g.app_id}
                className={`sidebar-game-row ${g.app_id === selectedAppId ? "active" : ""}`}
                onClick={() => setSelectedAppId(g.app_id)}
              >
                <div className="sidebar-thumb">
                  <GameCover appId={g.app_id} name={g.name} variant="capsule" />
                </div>
                <div style={{ minWidth: 0, flex: 1 }}>
                  <div
                    style={{
                      fontSize: 12.5,
                      fontWeight: g.app_id === selectedAppId ? 600 : 500,
                      whiteSpace: "nowrap",
                      overflow: "hidden",
                      textOverflow: "ellipsis",
                    }}
                  >
                    {g.name || `App ${g.app_id}`}
                  </div>
                  <div className="mono dim" style={{ fontSize: 10.5 }}>
                    {g.app_id}
                  </div>
                </div>
              </button>
            ))
          )}
        </div>

        <div className="sidebar-pager">
          <button
            className="btn btn-subtle btn-xs"
            disabled={safePage === 0}
            onClick={() => setPage((p) => Math.max(0, p - 1))}
          >
            <ChevronLeft size={13} />
          </button>
          <span>
            {safePage + 1} / {totalPages}
          </span>
          <button
            className="btn btn-subtle btn-xs"
            disabled={safePage >= totalPages - 1}
            onClick={() => setPage((p) => Math.min(totalPages - 1, p + 1))}
          >
            <ChevronRight size={13} />
          </button>
        </div>
      </aside>

      {/* Right Workspace */}
      <div className="depots-main">
        <div className="page-header" style={{ marginBottom: 14 }}>
          <div>
            <h1 className="page-title">
              {activeGame?.name || (selectedAppId ? `App ${selectedAppId}` : "Depots & Tools")}
            </h1>
            <p className="page-subtitle">
              {selectedAppId
                ? `AppID ${selectedAppId} · Provider order: ${(explain?.order || overview?.provider_order || []).join(" → ") || "default"}`
                : "Select a game on the left to inspect depots, manifests, and updates."}
            </p>
          </div>
          <div className="segmented">
            <button
              className={`seg-btn ${subTab === "depots" ? "active" : ""}`}
              onClick={() => setSubTab("depots")}
            >
              Depots &amp; Provenance
            </button>
            <button
              className={`seg-btn ${subTab === "updates" ? "active" : ""}`}
              onClick={() => setSubTab("updates")}
            >
              Hubcap Updates
            </button>
            <button
              className={`seg-btn ${subTab === "tools" ? "active" : ""}`}
              onClick={() => setSubTab("tools")}
            >
              Repair &amp; Providers
            </button>
          </div>
        </div>

        {subTab === "depots" ? (
          <div className="stack-md">
            {explain?.hubcap_status ? (
              <div className="grouped-card">
                <div className="grouped-row">
                  <div>
                    <div className="row-title">
                      Hubcap Status:{" "}
                      <span
                        className={
                          explain.hubcap_status.needs_update ? "warn-text" : "ok-text"
                        }
                      >
                        {explain.hubcap_status.status}
                      </span>
                    </div>
                    <div className="row-sub">
                      {explain.hubcap_status.manifest_file_exists
                        ? `${formatBytes(explain.hubcap_status.file_size)} · modified ${explain.hubcap_status.file_age_days}d ago`
                        : "No local Hubcap archive yet"}
                      {explain.hubcap_status.update_reason
                        ? ` · ${explain.hubcap_status.update_reason}`
                        : ""}
                    </div>
                  </div>
                  <button
                    className="btn btn-sm"
                    disabled={busy !== null}
                    onClick={() => void loadSelectedApp(selectedAppId)}
                  >
                    <RefreshCw size={13} /> Refresh
                  </button>
                </div>
              </div>
            ) : null}

            {depots.length === 0 ? (
              <div className="empty-state">
                {busy === "load-app"
                  ? "Loading depot plan…"
                  : "No depots found for this AppID."}
              </div>
            ) : (
              <div className="grouped-card">
                {depots.map((dp) => (
                  <div key={dp.ID} className="depot-row">
                    <div style={{ flex: 1, minWidth: 0 }}>
                      <div className="row-wrap" style={{ gap: 6 }}>
                        <span className="mono" style={{ fontWeight: 600 }}>
                          {dp.ID}
                        </span>
                        {dp.DLCAppID > 0 ? <span className="tag tag-accent">DLC</span> : null}
                        {dp.Shared ? <span className="tag tag-shared">SHARED</span> : null}
                        {dp.Blacklisted ? (
                          <span className="tag tag-danger">Blacklisted</span>
                        ) : null}
                        <span className="dim" style={{ fontSize: 12 }}>
                          {dp.Role || "depot"}
                        </span>
                      </div>
                      <div className="row-sub mono" style={{ fontSize: 11.5 }}>
                        {dp.Size > 0 ? formatBytes(dp.Size) : "size —"}
                        {dp.OSList?.length ? ` · ${dp.OSList.join(",")}` : ""}
                        {dp.Language ? ` · ${dp.Language}` : ""}
                        {dp.Branch ? ` · ${dp.Branch}` : ""}
                        {dp.Manifest?.Value ? ` · gid:${dp.Manifest.Value}` : ""}
                      </div>
                    </div>
                    <div className="row-wrap">
                      <span className={`tag ${dp.Key?.Value ? "tag-ok" : "tag-warn"}`}>
                        {dp.Key?.Source || (dp.Key?.Value ? "key ok" : "no key")}
                      </span>
                      <span className={`tag ${dp.Manifest?.Value ? "tag-ok" : "tag-warn"}`}>
                        {dp.Manifest?.Source || (dp.Manifest?.Value ? "manifest ok" : "missing")}
                      </span>
                    </div>
                  </div>
                ))}
              </div>
            )}
          </div>
        ) : null}

        {subTab === "updates" ? (
          <div className="stack-md">
            <div className="grouped-card">
              <div className="grouped-row">
                <div className="row-wrap">
                  <button
                    className="btn btn-primary btn-sm"
                    disabled={busy !== null}
                    onClick={() => void handleCheckUpdates()}
                  >
                    <RefreshCw size={13} />{" "}
                    {busy === "check-updates" ? "Checking…" : "Check Hubcap Updates"}
                  </button>
                  <button
                    className="btn btn-sm"
                    disabled={busy !== null || Object.values(selectedUpdates).every((v) => !v)}
                    onClick={() => void handleApplyUpdates()}
                  >
                    <Download size={13} /> Apply Selected
                  </button>
                </div>
                <label className="checkbox-row">
                  <input
                    type="checkbox"
                    checked={ignoreBudget}
                    onChange={(e) => setIgnoreBudget(e.target.checked)}
                  />
                  Ignore budget guard
                </label>
              </div>
            </div>

            {updates.length === 0 ? (
              <div className="empty-state">
                Click <strong>Check Hubcap Updates</strong> to compare installed archives against
                upstream manifests.
              </div>
            ) : (
              <div className="grouped-card">
                {updates.map((u, idx) => (
                  <div key={u.AppID}>
                    {idx > 0 ? <div className="row-divider" /> : null}
                    <label className="grouped-row" style={{ cursor: "pointer" }}>
                      <div className="row-leading">
                        <input
                          type="checkbox"
                          checked={!!selectedUpdates[u.AppID]}
                          onChange={(e) =>
                            setSelectedUpdates((p) => ({ ...p, [u.AppID]: e.target.checked }))
                          }
                        />
                        <div>
                          <div className="row-title">
                            {u.Name || `App ${u.AppID}`}{" "}
                            <span className="mono dim">({u.AppID})</span>
                          </div>
                          <div className="row-sub mono" style={{ fontSize: 11.5 }}>
                            +{u.AddedDepots?.length || 0} added · ~{u.ChangedDepots?.length || 0}{" "}
                            changed · -{u.RemovedDepots?.length || 0} removed
                          </div>
                        </div>
                      </div>
                      <span
                        className={`tag ${
                          u.Status === "update_available" ? "tag-warn" : "tag-ok"
                        }`}
                      >
                        {u.Status}
                      </span>
                    </label>
                  </div>
                ))}
              </div>
            )}
          </div>
        ) : null}

        {subTab === "tools" ? (
          <div className="stack-md">
            {/* Manual Manifest Repair */}
            <div className="grouped-card">
              <div className="grouped-row">
                <div>
                  <div className="row-title">Repair Specific Depot Manifest</div>
                  <div className="row-sub">
                    Seed a manifest cache or pin a specific manifest ID for App {selectedAppId || "—"}.
                  </div>
                </div>
              </div>
              <div className="row-divider" />
              <div className="grouped-row" style={{ flexWrap: "wrap" }}>
                <input
                  className="input mono"
                  style={{ width: 150 }}
                  placeholder="Depot ID"
                  value={repairDepotId}
                  onChange={(e) => setRepairDepotId(e.target.value)}
                />
                <input
                  className="input mono"
                  style={{ flex: 1, minWidth: 180 }}
                  placeholder="Manifest GID (optional)"
                  value={repairManifestId}
                  onChange={(e) => setRepairManifestId(e.target.value)}
                />
                <button
                  className="btn btn-primary btn-sm"
                  disabled={busy !== null || !selectedAppId || !repairDepotId.trim()}
                  onClick={() => void handleRepairManifest()}
                >
                  <Wrench size={13} /> Repair Manifest
                </button>
              </div>
            </div>

            {/* Ryuu Request */}
            <div className="grouped-card">
              <div className="grouped-row" style={{ flexWrap: "wrap" }}>
                <div style={{ flex: 1 }}>
                  <div className="row-title">Ryuu Upstream Requests</div>
                  <div className="row-sub">Request missing manifest or zip generation for App {selectedAppId || "—"}.</div>
                </div>
                <div className="row-wrap">
                  <input
                    className="input mono"
                    style={{ width: 110 }}
                    value={ryuuBranch}
                    onChange={(e) => setRyuuBranch(e.target.value)}
                    placeholder="branch"
                  />
                  <button
                    className="btn btn-sm"
                    disabled={busy !== null || !selectedAppId}
                    onClick={() => void handleRequestRyuu("request")}
                  >
                    Request App
                  </button>
                  <button
                    className="btn btn-sm"
                    disabled={busy !== null || !selectedAppId}
                    onClick={() => void handleRequestRyuu("update")}
                  >
                    Request Update
                  </button>
                  <button
                    className="btn btn-sm"
                    disabled={busy !== null || !selectedAppId}
                    onClick={() => void handleRequestRyuu("branch")}
                  >
                    Request Branch
                  </button>
                </div>
              </div>
            </div>

            {/* Hubcap Local Archive Contents */}
            {contents ? (
              <div className="grouped-card">
                <div className="grouped-row">
                  <div className="row-title">
                    Local Hubcap Archive ({contents.manifest_count} manifests)
                  </div>
                  <span className="dim mono" style={{ fontSize: 11.5 }}>
                    {contents.zip_exists ? formatBytes(contents.file_size) : "No zip"}
                  </span>
                </div>
                {contents.manifests?.length ? (
                  <>
                    <div className="row-divider" />
                    <table className="clean-table">
                      <thead>
                        <tr>
                          <th>Depot ID</th>
                          <th>Manifest GID</th>
                          <th>File</th>
                        </tr>
                      </thead>
                      <tbody>
                        {contents.manifests.map((m) => (
                          <tr key={`${m.depot_id}-${m.manifest_id}`}>
                            <td className="mono">{m.depot_id}</td>
                            <td className="mono">{m.manifest_id}</td>
                            <td className="mono dim">{m.filename}</td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </>
                ) : null}
              </div>
            ) : null}

            {/* Provider Budgets */}
            {overview?.providers?.length ? (
              <div className="grouped-card">
                <div className="grouped-row">
                  <div className="row-title">Provider Quotas &amp; Cache</div>
                  <span className="dim" style={{ fontSize: 12 }}>
                    Budget mode: {overview.hubcap_budget_mode}
                  </span>
                </div>
                <div className="row-divider" />
                <table className="clean-table">
                  <thead>
                    <tr>
                      <th>Provider</th>
                      <th>Status</th>
                      <th>Used / Limit</th>
                      <th>Cache (Fresh / Stale)</th>
                    </tr>
                  </thead>
                  <tbody>
                    {overview.providers.map((p) => (
                      <tr key={p.provider}>
                        <td style={{ fontWeight: 600 }}>{p.provider}</td>
                        <td>
                          <span className={`tag ${p.configured ? "tag-ok" : ""}`}>
                            {p.configured ? "Configured" : "Public"}
                          </span>
                        </td>
                        <td className="mono">
                          {p.used} / {p.limit || "∞"}
                        </td>
                        <td className="mono dim">
                          {p.fresh_cache} / {p.stale_cache}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            ) : null}
          </div>
        ) : null}
      </div>
    </div>
  );
}
