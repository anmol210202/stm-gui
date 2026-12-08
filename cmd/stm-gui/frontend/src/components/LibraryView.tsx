import { useMemo, useState } from "react";
import {
  Filter,
  Plus,
  RefreshCw,
  Search,
  ShieldCheck,
  SlidersHorizontal,
  Wrench,
  X,
} from "lucide-react";
import { formatBytes, getApp } from "../api";
import type { LibraryGameSummary, NavTab } from "../types";
import { GameCover } from "./GameCover";
import { GameDetailPanel } from "./GameDetailPanel";

type LibraryFilter = "all" | "installed" | "issues" | "cloud-ready";
type LibrarySort = "name" | "appid" | "size" | "installed";

interface LibraryViewProps {
  games: LibraryGameSummary[];
  loading: boolean;
  selectedAppId: number | null;
  onSelectAppId: (appId: number | null) => void;
  onRefresh: () => void;
  onNavigate: (tab: NavTab) => void;
  onNotify: (kind: "ok" | "warn" | "err" | "info", msg: string) => void;
}

export function LibraryView({
  games,
  loading,
  selectedAppId,
  onSelectAppId,
  onRefresh,
  onNavigate,
  onNotify,
}: LibraryViewProps) {
  const [search, setSearch] = useState("");
  const [showFilters, setShowFilters] = useState(false);
  const [filter, setFilter] = useState<LibraryFilter>("all");
  const [sortBy, setSortBy] = useState<LibrarySort>("name");
  const [busyAppId, setBusyAppId] = useState<number | null>(null);

  const filteredGames = useMemo(() => {
    const q = search.trim().toLowerCase();
    const list = games.filter((g) => {
      if (q) {
        const matchName = (g.name || "").toLowerCase().includes(q);
        const matchId = String(g.app_id).includes(q);
        if (!matchName && !matchId) return false;
      }
      if (filter === "installed") return g.installed;
      if (filter === "cloud-ready") return g.saves?.ready;
      if (filter === "issues") {
        return !g.saves?.ready || !g.achievements?.ready;
      }
      return true;
    });

    list.sort((a, b) => {
      if (sortBy === "appid") return a.app_id - b.app_id;
      if (sortBy === "size") {
        return (b.download?.size_on_disk || 0) - (a.download?.size_on_disk || 0);
      }
      if (sortBy === "installed") {
        if (a.installed !== b.installed) return a.installed ? -1 : 1;
      }
      return (a.name || `App ${a.app_id}`).localeCompare(b.name || `App ${b.app_id}`);
    });
    return list;
  }, [games, search, filter, sortBy]);

  const handleQuickVerify = async (appId: number) => {
    setBusyAppId(appId);
    try {
      const res = await getApp().VerifyGame(appId);
      onNotify(
        res.passed ? "ok" : "warn",
        `${res.app_name || appId}: ${res.passed ? "Verification passed" : "Issues found"}`,
      );
      onRefresh();
    } catch (e) {
      onNotify("err", String(e));
    } finally {
      setBusyAppId(null);
    }
  };

  const handleQuickRepair = async (appId: number) => {
    setBusyAppId(appId);
    try {
      const res = await getApp().RepairGame(appId, false, "");
      onNotify("ok", `Repaired ${res.app_name || `App ${appId}`}`);
      onRefresh();
    } catch (e) {
      onNotify("err", String(e));
    } finally {
      setBusyAppId(null);
    }
  };

  return (
    <div className="page-wide">
      <div className="page-header">
        <div>
          <h1 className="page-title">Manage Games</h1>
          <p className="page-subtitle">
            {filteredGames.length} of {games.length}{" "}
            {games.length === 1 ? "title" : "titles"} in SLSsteam
          </p>
        </div>
        <div className="header-actions">
          <button className="btn btn-sm" onClick={onRefresh} disabled={loading}>
            <RefreshCw size={13} className={loading ? "spin" : ""} />{" "}
            {loading ? "Refreshing…" : "Refresh"}
          </button>
          <button className="btn btn-primary btn-sm" onClick={() => onNavigate("add")}>
            <Plus size={14} /> Add Game
          </button>
        </div>
      </div>

      {/* Search + Sort + Collapsible Filters */}
      <div className="row-wrap" style={{ marginBottom: showFilters ? 10 : 16 }}>
        <div className="input-wrap" style={{ flex: 1, minWidth: 220 }}>
          <span className="input-icon">
            <Search size={15} />
          </span>
          <input
            className="input input-full input-with-icon"
            placeholder="Search library by name or AppID…"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
          />
        </div>
        <select
          className="select"
          aria-label="Sort games"
          style={{ height: 32, fontSize: 12.5 }}
          value={sortBy}
          onChange={(e) => setSortBy(e.target.value as LibrarySort)}
        >
          <option value="name">Sort: Name</option>
          <option value="installed">Sort: Installed First</option>
          <option value="size">Sort: Size</option>
          <option value="appid">Sort: AppID</option>
        </select>
        <button
          className={`btn btn-sm ${showFilters || filter !== "all" ? "btn-primary" : ""}`}
          onClick={() => setShowFilters((s) => !s)}
        >
          <Filter size={13} /> Filters
        </button>
      </div>

      {showFilters ? (
        <div className="grouped-card" style={{ padding: "10px 14px", marginBottom: 16 }}>
          <div className="row-wrap">
            {(
              [
                ["all", "All Games"],
                ["installed", "Installed Only"],
                ["cloud-ready", "Cloud Ready"],
                ["issues", "Needs Attention"],
              ] as [LibraryFilter, string][]
            ).map(([key, label]) => (
              <button
                key={key}
                className={`btn btn-xs ${filter === key ? "btn-primary" : ""}`}
                onClick={() => setFilter(key)}
              >
                {label}
              </button>
            ))}
          </div>
        </div>
      ) : null}

      {filteredGames.length === 0 ? (
        <div className="empty-state">
          {games.length === 0
            ? "Your SLSsteam library is empty. Add a game or drop a .lua / .zip bundle."
            : "No games match your current search or filter."}
        </div>
      ) : (
        <div className="manage-grid">
          {filteredGames.map((g) => {
            const hasIssue = !g.saves?.ready || !g.achievements?.ready;
            const size = g.download?.size_on_disk;
            const busy = busyAppId === g.app_id;

            return (
              <div key={g.app_id} className="game-tile">
                <div className="game-tile-cover" onClick={() => onSelectAppId(g.app_id)}>
                  <GameCover appId={g.app_id} name={g.name} variant="header" />
                  <div className="game-tile-hover-actions">
                    <button
                      className="tile-icon-btn"
                      title="Verify game"
                      disabled={busy}
                      onClick={(e) => {
                        e.stopPropagation();
                        void handleQuickVerify(g.app_id);
                      }}
                    >
                      <ShieldCheck size={13} />
                    </button>
                    <button
                      className="tile-icon-btn"
                      title="Repair game"
                      disabled={busy}
                      onClick={(e) => {
                        e.stopPropagation();
                        void handleQuickRepair(g.app_id);
                      }}
                    >
                      <Wrench size={13} />
                    </button>
                    <button
                      className="tile-icon-btn"
                      title="Inspect details"
                      onClick={(e) => {
                        e.stopPropagation();
                        onSelectAppId(g.app_id);
                      }}
                    >
                      <SlidersHorizontal size={13} />
                    </button>
                  </div>
                </div>

                <div className="game-tile-body" onClick={() => onSelectAppId(g.app_id)}>
                  <div className="game-tile-title">{g.name || `App ${g.app_id}`}</div>
                  <div className="game-tile-footer">
                    <span className="mono">
                      {g.app_id}
                      {size && size > 0 ? ` · ${formatBytes(size)}` : ""}
                    </span>
                    <span className={`tag ${g.installed ? (hasIssue ? "tag-warn" : "tag-ok") : ""}`}>
                      {g.installed ? (hasIssue ? "Check" : "Installed") : "Library"}
                    </span>
                  </div>
                </div>
              </div>
            );
          })}
        </div>
      )}

      {/* Slide-over Game Detail Drawer */}
      {selectedAppId !== null ? (
        <div className="drawer-backdrop" onClick={() => onSelectAppId(null)}>
          <div className="drawer-panel" onClick={(e) => e.stopPropagation()}>
            <div className="drawer-header">
              <div className="row-title">Game Details &amp; Depots</div>
              <button className="btn btn-subtle btn-xs" onClick={() => onSelectAppId(null)}>
                <X size={15} /> Close
              </button>
            </div>
            <div className="drawer-body">
              <GameDetailPanel
                appId={selectedAppId}
                mode="manage"
                onAdded={onRefresh}
                onRemoved={() => {
                  onSelectAppId(null);
                  onRefresh();
                }}
                onNotify={onNotify}
              />
            </div>
          </div>
        </div>
      ) : null}
    </div>
  );
}
