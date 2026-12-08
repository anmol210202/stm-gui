import { useEffect, useState } from "react";
import { ArrowLeft, FolderOpen, Package, Search, Upload } from "lucide-react";
import { getApp } from "../api";
import type {
  HubcapLibraryGame,
  LuaImportPreview,
  PackageInfo,
  SearchItem,
} from "../types";
import { GameCover } from "./GameCover";
import { GameDetailPanel } from "./GameDetailPanel";

type SearchMode = "store" | "hubcap" | "import";

interface DiscoverViewProps {
  droppedPath: string | null;
  onClearDroppedPath: () => void;
  onLibraryChanged: () => void;
  onNotify: (kind: "ok" | "warn" | "err" | "info", msg: string) => void;
}

export function DiscoverView({
  droppedPath,
  onClearDroppedPath,
  onLibraryChanged,
  onNotify,
}: DiscoverViewProps) {
  const [mode, setMode] = useState<SearchMode>("store");
  const [query, setQuery] = useState("");
  const [searching, setSearching] = useState(false);
  const [storeResults, setStoreResults] = useState<SearchItem[]>([]);
  const [hubcapResults, setHubcapResults] = useState<HubcapLibraryGame[]>([]);
  const [packageInfo, setPackageInfo] = useState<PackageInfo | null>(null);
  const [selectedAppId, setSelectedAppId] = useState<number | null>(null);

  // Import state
  const [importSource, setImportSource] = useState("");
  const [overrideAppId, setOverrideAppId] = useState("");
  const [lockOverride, setLockOverride] = useState(0);
  const [preview, setPreview] = useState<LuaImportPreview | null>(null);
  const [importing, setImporting] = useState(false);

  const previewSource = async (path: string, appOverride?: number, lock?: number) => {
    const clean = path.trim();
    if (!clean) return;
    setImportSource(clean);
    setMode("import");
    setSelectedAppId(null);
    try {
      const ov = appOverride ?? (Number(overrideAppId) || 0);
      const res = await getApp().PreviewLuaImport(clean, ov, lock ?? lockOverride);
      setPreview(res);
    } catch (e) {
      setPreview(null);
      onNotify("err", String(e));
    }
  };

  useEffect(() => {
    if (droppedPath) {
      void previewSource(droppedPath);
      onClearDroppedPath();
    }
  }, [droppedPath]);

  const handleSearch = async () => {
    const q = query.trim();
    if (!q) return;

    // Direct numeric AppID shortcut
    if (/^\d+$/.test(q) && mode === "store") {
      setSelectedAppId(Number(q));
      return;
    }

    setSearching(true);
    setPackageInfo(null);
    try {
      if (mode === "store") {
        const res = await getApp().SearchStore(q);
        setStoreResults(res || []);
      } else {
        const res = await getApp().SearchHubcap(q, 25);
        setHubcapResults(res || []);
      }
    } catch (e) {
      onNotify("err", String(e));
    } finally {
      setSearching(false);
    }
  };

  const handleSelectStoreItem = async (item: SearchItem) => {
    if (item.type === "sub" || item.type === "package") {
      try {
        const pkg = await getApp().ExpandPackage(item.id);
        setPackageInfo(pkg);
      } catch (e) {
        onNotify("err", String(e));
      }
      return;
    }
    setSelectedAppId(item.id);
  };

  const handleBrowseFile = async () => {
    try {
      const p = await getApp().BrowseLuaOrZipFile();
      if (p) await previewSource(p);
    } catch (e) {
      onNotify("err", String(e));
    }
  };

  const handleBrowseFolder = async () => {
    try {
      const p = await getApp().BrowseLuaFolder();
      if (p) await previewSource(p);
    } catch (e) {
      onNotify("err", String(e));
    }
  };

  const handleImportAdd = async (autoInstall: boolean) => {
    if (!preview) return;
    setImporting(true);
    try {
      const res = await getApp().AddGame({
        app_id: preview.app_id,
        import_source: preview.source,
        lock_override: lockOverride,
        auto_install: autoInstall,
        post_install: false,
        library_only: false,
        strict: false,
        allow_incomplete: false,
        no_provider_preflight: false,
        ignore_metadata_budget: false,
        selection_authoritative: false,
      });
      onNotify("ok", `Imported ${res.app_name || `App ${res.app_id}`}`);
      setPreview(null);
      setImportSource("");
      onLibraryChanged();
    } catch (e) {
      onNotify("err", String(e));
    } finally {
      setImporting(false);
    }
  };

  if (selectedAppId !== null) {
    return (
      <div className="page-centered">
        <div className="page-header" style={{ marginBottom: 14 }}>
          <button className="btn btn-sm" onClick={() => setSelectedAppId(null)}>
            <ArrowLeft size={14} /> Back to Search
          </button>
        </div>
        <GameDetailPanel
          appId={selectedAppId}
          mode="add"
          onAdded={() => {
            onLibraryChanged();
            setSelectedAppId(null);
          }}
          onNotify={onNotify}
        />
      </div>
    );
  }

  return (
    <div className="page-centered narrow">
      <div className="page-header">
        <div>
          <h1 className="page-title">Add Game</h1>
          <p className="page-subtitle">
            Search the Steam Store, browse Hubcap manifests, or import a .lua / .zip archive.
          </p>
        </div>
      </div>

      {/* Mode Switcher */}
      <div className="segmented" style={{ marginBottom: 16 }}>
        <button
          className={`seg-btn ${mode === "store" ? "active" : ""}`}
          onClick={() => setMode("store")}
        >
          Steam Store
        </button>
        <button
          className={`seg-btn ${mode === "hubcap" ? "active" : ""}`}
          onClick={() => setMode("hubcap")}
        >
          Hubcap Index
        </button>
        <button
          className={`seg-btn ${mode === "import" ? "active" : ""}`}
          onClick={() => setMode("import")}
        >
          Import .lua / .zip
        </button>
      </div>

      {mode !== "import" ? (
        <>
          <form
            className="row-wrap"
            style={{ flexWrap: "nowrap" }}
            onSubmit={(e) => {
              e.preventDefault();
              void handleSearch();
            }}
          >
            <div className="input-wrap" style={{ flex: 1 }}>
              <span className="input-icon">
                <Search size={15} />
              </span>
              <input
                className="input input-full input-with-icon"
                placeholder={
                  mode === "store"
                    ? "Search game title or enter AppID (e.g. 1091500)…"
                    : "Search Hubcap manifest library…"
                }
                value={query}
                onChange={(e) => setQuery(e.target.value)}
              />
            </div>
            <button type="submit" className="btn btn-primary" disabled={searching}>
              {searching ? "Searching…" : "Search"}
            </button>
          </form>

          {packageInfo ? (
            <div className="grouped-card" style={{ marginTop: 14 }}>
              <div className="grouped-row">
                <div className="row-leading">
                  <Package size={16} className="accent-text" />
                  <div>
                    <div className="row-title">
                      Package: {packageInfo.Name}{" "}
                      <span className="mono dim">#{packageInfo.PackageID}</span>
                    </div>
                    <div className="row-sub">Select an included app to inspect and add</div>
                  </div>
                </div>
                <button className="btn btn-xs" onClick={() => setPackageInfo(null)}>
                  Close
                </button>
              </div>
              <div className="row-divider" />
              {packageInfo.Apps.map((app) => (
                <button
                  key={app.AppID}
                  className="search-result-row"
                  onClick={() => setSelectedAppId(app.AppID)}
                >
                  <div className="capsule-thumb">
                    <GameCover appId={app.AppID} name={app.Name} variant="capsule" />
                  </div>
                  <div style={{ flex: 1 }}>
                    <div className="row-title">{app.Name}</div>
                    <div className="row-sub mono">{app.AppID}</div>
                  </div>
                  <span className="dim" style={{ fontSize: 12 }}>Select ›</span>
                </button>
              ))}
            </div>
          ) : null}

          {mode === "store" && storeResults.length > 0 ? (
            <div className="search-results-list" style={{ marginTop: 12 }}>
              {storeResults.map((item) => (
                <button
                  key={`${item.type || "app"}-${item.id}`}
                  className="search-result-row"
                  onClick={() => void handleSelectStoreItem(item)}
                >
                  <div className="capsule-thumb">
                    <GameCover appId={item.id} name={item.name} variant="capsule" />
                  </div>
                  <div style={{ flex: 1, minWidth: 0 }}>
                    <div
                      className="row-title"
                      style={{ overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}
                    >
                      {item.name}
                    </div>
                    <div className="row-sub mono">AppID {item.id}</div>
                  </div>
                  {item.type && item.type !== "app" ? (
                    <span className="tag tag-accent">{item.type}</span>
                  ) : null}
                  {item.price ? <span className="dim" style={{ fontSize: 12 }}>{item.price}</span> : null}
                </button>
              ))}
            </div>
          ) : null}

          {mode === "hubcap" && hubcapResults.length > 0 ? (
            <div className="search-results-list" style={{ marginTop: 12 }}>
              {hubcapResults.map((item) => (
                <button
                  key={item.game_id}
                  className="search-result-row"
                  onClick={() => setSelectedAppId(Number(item.game_id))}
                >
                  <div className="capsule-thumb">
                    <GameCover
                      appId={Number(item.game_id)}
                      name={item.game_name}
                      variant="capsule"
                    />
                  </div>
                  <div style={{ flex: 1, minWidth: 0 }}>
                    <div className="row-title">{item.game_name}</div>
                    <div className="row-sub mono">
                      AppID {item.game_id} · {item.app_type || "game"}
                    </div>
                  </div>
                  <span className={`tag ${item.manifest_available ? "tag-ok" : "tag-warn"}`}>
                    {item.manifest_available ? "Manifest Ready" : "Missing"}
                  </span>
                </button>
              ))}
            </div>
          ) : null}

          {!searching && storeResults.length === 0 && hubcapResults.length === 0 ? (
            <div className="dropzone" style={{ marginTop: 18 }}>
              <Upload size={18} className="dim" style={{ marginBottom: 6 }} />
              <div className="dropzone-title">Have a .lua or .zip manifest bundle?</div>
              <div className="dropzone-sub">
                Drop it onto the window or switch to Import .lua / .zip.
              </div>
              <div className="dropzone-actions">
                <button className="btn btn-sm" onClick={() => void handleBrowseFile()}>
                  <FolderOpen size={13} /> Browse File
                </button>
              </div>
            </div>
          ) : null}
        </>
      ) : (
        <div className="stack-md">
          <div className="dropzone">
            <Upload size={20} className="dim" style={{ marginBottom: 6 }} />
            <div className="dropzone-title">Select or drop a .lua, .zip, or manifest folder</div>
            <div className="dropzone-actions">
              <button className="btn btn-sm" onClick={() => void handleBrowseFile()}>
                <FolderOpen size={13} /> Browse .lua / .zip
              </button>
              <button className="btn btn-sm" onClick={() => void handleBrowseFolder()}>
                <FolderOpen size={13} /> Browse Folder
              </button>
            </div>
          </div>

          <div className="grouped-card">
            <div className="grouped-row">
              <div style={{ flex: 1 }}>
                <div className="row-title">Source Path</div>
                <input
                  className="input input-full mono"
                  style={{ marginTop: 6 }}
                  placeholder="/path/to/game.lua or bundle.zip"
                  value={importSource}
                  onChange={(e) => setImportSource(e.target.value)}
                />
              </div>
            </div>
            <div className="row-divider" />
            <div className="grouped-row">
              <div className="row-wrap" style={{ flex: 1 }}>
                <div style={{ width: 140 }}>
                  <div className="row-sub" style={{ marginBottom: 4 }}>AppID Override</div>
                  <input
                    className="input input-full mono"
                    placeholder="Auto"
                    value={overrideAppId}
                    onChange={(e) => setOverrideAppId(e.target.value)}
                  />
                </div>
                <div style={{ flex: 1, minWidth: 160 }}>
                  <div className="row-sub" style={{ marginBottom: 4 }}>Version Lock</div>
                  <select
                    className="select input-full"
                    value={lockOverride}
                    onChange={(e) => setLockOverride(Number(e.target.value))}
                  >
                    <option value={0}>Auto (respect script pins)</option>
                    <option value={1}>Force Lock Versions</option>
                    <option value={-1}>Force Unlock Updates</option>
                  </select>
                </div>
              </div>
              <button
                className="btn"
                style={{ alignSelf: "flex-end" }}
                disabled={!importSource.trim()}
                onClick={() => void previewSource(importSource)}
              >
                Inspect
              </button>
            </div>
          </div>

          {preview ? (
            <div className="grouped-card">
              <div className="grouped-row">
                <div>
                  <div className="row-title">
                    {preview.app_name || `App ${preview.app_id}`}{" "}
                    <span className="mono dim">({preview.app_id})</span>
                  </div>
                  <div className="row-sub mono">
                    SHA-256: {preview.sha256_short}
                    {preview.build_id ? ` · Build ${preview.build_id}` : ""}
                  </div>
                </div>
                <span className={`tag ${preview.effective_lock ? "tag-warn" : "tag-ok"}`}>
                  {preview.effective_lock ? "Locked Pins" : "Unlocked"}
                </span>
              </div>
              <div className="row-divider" />
              <div className="grouped-row">
                <div className="row-sub">
                  {preview.depot_key_count} depot keys · {preview.active_pin_count} active pins ·{" "}
                  {preview.matched_manifests} matched manifests · {preview.dlc_app_ids?.length || 0} DLCs
                </div>
                <div className="row-wrap">
                  <button
                    className="btn btn-sm"
                    disabled={importing}
                    onClick={() => void handleImportAdd(false)}
                  >
                    Add to Library
                  </button>
                  <button
                    className="btn btn-primary btn-sm"
                    disabled={importing}
                    onClick={() => void handleImportAdd(true)}
                  >
                    {importing ? "Adding…" : "Add & Install"}
                  </button>
                </div>
              </div>
            </div>
          ) : null}
        </div>
      )}
    </div>
  );
}
