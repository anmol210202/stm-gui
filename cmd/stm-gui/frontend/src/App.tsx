import { useCallback, useEffect, useRef, useState } from "react";
import {
  Activity,
  Cloud,
  Download,
  Gamepad2,
  Home,
  KeyRound,
  Layers,
  Maximize2,
  Minimize2,
  PlusSquare,
  RefreshCw,
  RotateCw,
  Settings,
  Stethoscope,
  Upload,
  X,
} from "lucide-react";
import { getApp, onFileDrop, onProgressEvent, onRuntimeEvent } from "./api";
import { ActivityDrawer, type ActivityEntry } from "./components/ActivityDrawer";
import { CloudView } from "./components/CloudView";
import { DiscoverView } from "./components/DiscoverView";
import { HomeView } from "./components/HomeView";
import { LibraryView } from "./components/LibraryView";
import { MetadataView } from "./components/MetadataView";
import { SystemView } from "./components/SystemView";
import type {
  ConfigSnapshot,
  HostEnvironment,
  LibraryGameSummary,
  NavTab,
  QueuedPublish,
  SystemOverview,
} from "./types";

interface ToastMessage {
  id: number;
  kind: "ok" | "warn" | "err" | "info";
  msg: string;
}

interface ActiveProgress {
  task: string;
  message: string;
  step?: number;
  total?: number;
}

const PRIMARY_NAV: { id: NavTab; label: string; icon: typeof Home }[] = [
  { id: "home", label: "Home", icon: Home },
  { id: "add", label: "Add", icon: PlusSquare },
  { id: "manage", label: "Manage", icon: Gamepad2 },
  { id: "depots", label: "Depots", icon: Layers },
  { id: "cloud", label: "Mode & Cloud", icon: Cloud },
  { id: "fixes", label: "Fixes & Doctor", icon: Stethoscope },
];

export function App() {
  const [tab, setTab] = useState<NavTab>("home");
  const [games, setGames] = useState<LibraryGameSummary[]>([]);
  const [loadingGames, setLoadingGames] = useState(false);
  const [selectedGameId, setSelectedGameId] = useState<number | null>(null);
  const [system, setSystem] = useState<SystemOverview | null>(null);
  const [config, setConfig] = useState<ConfigSnapshot | null>(null);
  const [host, setHost] = useState<HostEnvironment | null>(null);
  const [pendingQueue, setPendingQueue] = useState<QueuedPublish[]>([]);
  const [droppedPath, setDroppedPath] = useState<string | null>(null);

  const [activityOpen, setActivityOpen] = useState(false);
  const [entries, setEntries] = useState<ActivityEntry[]>([]);
  const [activeProgress, setActiveProgress] = useState<ActiveProgress | null>(null);
  const [toasts, setToasts] = useState<ToastMessage[]>([]);
  const [signingInLua, setSigningInLua] = useState(false);

  const [isFullscreen, setIsFullscreen] = useState(false);
  const [globalDragOver, setGlobalDragOver] = useState(false);
  const [confirmSteamRestart, setConfirmSteamRestart] = useState(false);
  const [restartingSteam, setRestartingSteam] = useState(false);
  const [hasUpdate, setHasUpdate] = useState(false);

  const nextId = useRef(1);
  const dragDepth = useRef(0);

  const notify = useCallback((kind: ToastMessage["kind"], msg: string) => {
    const id = nextId.current++;
    setToasts((prev) => [...prev.slice(-3), { id, kind, msg }]);
    window.setTimeout(() => {
      setToasts((prev) => prev.filter((t) => t.id !== id));
    }, 4500);
  }, []);

  const refreshLibrary = useCallback(async () => {
    setLoadingGames(true);
    try {
      const list = await getApp().ListLibrary();
      setGames(list || []);
    } catch {
      // Backend error toast handled where invoked
    } finally {
      setLoadingGames(false);
    }
  }, []);

  const refreshSystem = useCallback(async () => {
    try {
      const [sys, cfg, cld, hst, fs, upd] = await Promise.allSettled([
        getApp().GetSystemOverview(),
        getApp().GetConfigSnapshot(),
        getApp().GetCloudOverview(false),
        getApp().GetHostEnvironment(),
        getApp().IsFullscreen(),
        getApp().CheckSystemUpdate(),
      ]);
      if (sys.status === "fulfilled") setSystem(sys.value);
      if (cfg.status === "fulfilled") setConfig(cfg.value);
      if (cld.status === "fulfilled") setPendingQueue(cld.value.pending_queue || []);
      if (hst.status === "fulfilled") setHost(hst.value);
      if (fs.status === "fulfilled") setIsFullscreen(fs.value);
      if (upd.status === "fulfilled") setHasUpdate(!!upd.value.update_available);
    } catch {
      // ignore initial startup race
    }
  }, []);

  const refreshAll = useCallback(() => {
    void refreshLibrary();
    void refreshSystem();
  }, [refreshLibrary, refreshSystem]);

  useEffect(() => {
    refreshAll();
  }, [refreshAll]);

  // Live Wails events + single-instance file handoff
  useEffect(() => {
    const offProgress = onProgressEvent((payload) => {
      const lvl = payload.event.level;
      if (lvl === "step" || lvl === "info") {
        setActiveProgress({
          task: payload.task,
          message: payload.event.message,
          step: payload.event.step,
          total: payload.event.total,
        });
      } else if (lvl === "pass" || lvl === "fail") {
        window.setTimeout(() => setActiveProgress(null), 900);
      }

      const id = nextId.current++;
      const at = new Date().toLocaleTimeString([], {
        hour: "2-digit",
        minute: "2-digit",
        second: "2-digit",
      });
      setEntries((prev) => [{ ...payload, id, at }, ...prev].slice(0, 150));
    });

    const handleIncomingPath = (target: string) => {
      if (!target) return;
      setDroppedPath(target);
      setGlobalDragOver(false);
      dragDepth.current = 0;
      setTab((cur) => (cur === "home" || cur === "add" ? cur : "add"));
      notify("info", `Loaded ${target.split("/").pop()}`);
    };

    const offDrop = onFileDrop((paths) => handleIncomingPath(paths[0]));
    const offOpenFile = onRuntimeEvent<string>("app:open-file", (path) =>
      handleIncomingPath(path),
    );

    const offOAuth = onRuntimeEvent<{ success?: boolean; error?: string }>(
      "luatools:oauth-done",
      (res) => {
        setSigningInLua(false);
        if (res?.success) {
          notify("ok", "Signed in to lua.tools");
          refreshAll();
        } else if (res?.error) {
          notify("err", res.error);
        }
      },
    );

    return () => {
      offProgress();
      offDrop();
      offOpenFile();
      offOAuth();
    };
  }, [notify, refreshAll]);

  // Subtle global drag visual cue
  useEffect(() => {
    const onDragEnter = (e: DragEvent) => {
      if (!e.dataTransfer?.types?.includes("Files")) return;
      dragDepth.current += 1;
      setGlobalDragOver(true);
    };
    const onDragLeave = () => {
      dragDepth.current = Math.max(0, dragDepth.current - 1);
      if (dragDepth.current === 0) setGlobalDragOver(false);
    };
    const onDragOver = (e: DragEvent) => {
      if (e.dataTransfer?.types?.includes("Files")) e.preventDefault();
    };
    const onDrop = () => {
      dragDepth.current = 0;
      setGlobalDragOver(false);
    };
    window.addEventListener("dragenter", onDragEnter);
    window.addEventListener("dragleave", onDragLeave);
    window.addEventListener("dragover", onDragOver);
    window.addEventListener("drop", onDrop);
    return () => {
      window.removeEventListener("dragenter", onDragEnter);
      window.removeEventListener("dragleave", onDragLeave);
      window.removeEventListener("dragover", onDragOver);
      window.removeEventListener("drop", onDrop);
    };
  }, []);

  const handleToggleFullscreen = useCallback(async () => {
    try {
      const next = await getApp().ToggleFullscreen();
      setIsFullscreen(next);
    } catch {
      // ignore if outside Wails
    }
  }, []);

  // Keyboard shortcuts (1-7 tabs, F11 fullscreen, Ctrl+R/F5 refresh, Esc dismiss)
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      const target = e.target as HTMLElement | null;
      const inInput =
        target?.tagName === "INPUT" ||
        target?.tagName === "TEXTAREA" ||
        target?.tagName === "SELECT";

      if (e.key === "F11") {
        e.preventDefault();
        void handleToggleFullscreen();
        return;
      }

      if ((e.ctrlKey && e.key.toLowerCase() === "r") || e.key === "F5") {
        e.preventDefault();
        refreshAll();
        notify("info", "Refreshed status & library");
        return;
      }

      if (e.key === "Escape") {
        if (confirmSteamRestart) setConfirmSteamRestart(false);
        else if (activityOpen) setActivityOpen(false);
        else if (selectedGameId !== null) setSelectedGameId(null);
        else if (isFullscreen) void handleToggleFullscreen();
        return;
      }

      if (inInput || e.ctrlKey || e.metaKey || e.altKey) return;

      const order: NavTab[] = ["home", "add", "manage", "depots", "cloud", "fixes", "settings"];
      const idx = Number(e.key) - 1;
      if (idx >= 0 && idx < order.length) {
        setTab(order[idx]);
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [
    activityOpen,
    confirmSteamRestart,
    handleToggleFullscreen,
    isFullscreen,
    notify,
    refreshAll,
    selectedGameId,
  ]);

  const executeSteamLaunch = async (relaunchIfUnhooked: boolean) => {
    setRestartingSteam(true);
    try {
      const pid = await getApp().LaunchSteam(relaunchIfUnhooked);
      notify("ok", `Steam launched (PID ${pid})`);
      void refreshSystem();
    } catch (e) {
      notify("err", String(e));
    } finally {
      setRestartingSteam(false);
      setConfirmSteamRestart(false);
    }
  };

  const handleRestartSteamClick = () => {
    const running = !!system?.steam_system?.SteamRunning;
    if (running) {
      setConfirmSteamRestart(true);
      return;
    }
    void executeSteamLaunch(true);
  };

  const handleQuickLuaToolsLogin = async () => {
    setSigningInLua(true);
    try {
      await getApp().StartLuaToolsOAuth();
      notify("info", "Complete Discord sign-in in your browser…");
    } catch (e) {
      setSigningInLua(false);
      notify("err", String(e));
    }
  };

  const openGameInManage = (appId: number) => {
    setSelectedGameId(appId);
    setTab("manage");
  };

  const progressPct =
    activeProgress?.step && activeProgress?.total && activeProgress.total > 0
      ? Math.min(100, Math.round((activeProgress.step / activeProgress.total) * 100))
      : 35;

  return (
    <div className="app-frame">
      {/* Left Navigation Rail */}
      <aside className="nav-rail">
        <div className="rail-brand">
          <div className="rail-logo">stm</div>
          <span className="rail-title">Steam Tool Manager</span>
        </div>

        <nav className="rail-section" aria-label="Main navigation">
          {PRIMARY_NAV.map((item) => {
            const Icon = item.icon;
            const active = tab === item.id;
            return (
              <button
                key={item.id}
                className={`nav-item ${active ? "active" : ""}`}
                onClick={() => setTab(item.id)}
              >
                <Icon size={16} strokeWidth={1.9} />
                <span className="nav-item-label">{item.label}</span>
                {item.id === "manage" && games.length > 0 ? (
                  <span className="nav-badge">{games.length}</span>
                ) : null}
                {item.id === "fixes" && hasUpdate ? (
                  <span className="nav-badge">Update</span>
                ) : null}
              </button>
            );
          })}
        </nav>

        <div className="rail-spacer" />

        {activeProgress ? (
          <button
            className="rail-progress"
            title={activeProgress.message}
            onClick={() => setActivityOpen(true)}
          >
            <div className="rail-progress-text">{activeProgress.message}</div>
            <div className="rail-progress-track">
              <div className="rail-progress-fill" style={{ width: `${progressPct}%` }} />
            </div>
          </button>
        ) : null}

        <div className="rail-divider" />

        <div className="rail-section">
          <button
            className="nav-item"
            disabled={restartingSteam}
            onClick={handleRestartSteamClick}
          >
            <RotateCw size={16} strokeWidth={1.9} className={restartingSteam ? "spin" : ""} />
            <span className="nav-item-label">
              {system?.steam_system?.SteamRunning ? "Restart Steam" : "Launch Steam"}
            </span>
          </button>

          <button className="nav-item" onClick={() => setActivityOpen(true)}>
            {activeProgress ? (
              <Download size={16} strokeWidth={1.9} />
            ) : (
              <Activity size={16} strokeWidth={1.9} />
            )}
            <span className="nav-item-label">Activity</span>
            {activeProgress || pendingQueue.length > 0 ? (
              <span className={`nav-dot ${activeProgress ? "running" : ""}`} />
            ) : null}
          </button>

          <button
            className={`nav-item ${tab === "settings" ? "active" : ""}`}
            onClick={() => setTab("settings")}
          >
            <Settings size={16} strokeWidth={1.9} />
            <span className="nav-item-label">Settings</span>
          </button>
        </div>

        <div className="pane-footer">
          {!config?.luatools_configured ? (
            <button
              className="btn btn-primary btn-sm btn-block"
              disabled={signingInLua}
              onClick={() => void handleQuickLuaToolsLogin()}
            >
              <KeyRound size={13} />
              {signingInLua ? "Waiting for browser…" : "Sign in to lua.tools"}
            </button>
          ) : null}
          <div className="pane-footer-row">
            <div className="pane-footer-status">
              {system?.version || "v4.0.3"} · {host?.session_type || "linux"}
            </div>
            <div className="rail-util-actions">
              <button
                className="rail-icon-btn"
                title="Refresh (Ctrl+R)"
                onClick={() => {
                  refreshAll();
                  notify("info", "Refreshed status & library");
                }}
              >
                <RefreshCw size={13} />
              </button>
              <button
                className="rail-icon-btn"
                title={isFullscreen ? "Exit Fullscreen (F11)" : "Fullscreen (F11)"}
                onClick={() => void handleToggleFullscreen()}
              >
                {isFullscreen ? <Minimize2 size={13} /> : <Maximize2 size={13} />}
              </button>
            </div>
          </div>
        </div>
      </aside>

      {/* Main Content Area */}
      <main className="main-viewport">
        {tab === "home" ? (
          <HomeView
            system={system}
            config={config}
            host={host}
            games={games}
            droppedPath={droppedPath}
            onClearDroppedPath={() => setDroppedPath(null)}
            onNavigate={setTab}
            onOpenGame={openGameInManage}
            onLibraryChanged={refreshAll}
            onNotify={notify}
          />
        ) : null}

        {tab === "add" ? (
          <DiscoverView
            droppedPath={droppedPath}
            onClearDroppedPath={() => setDroppedPath(null)}
            onLibraryChanged={refreshAll}
            onNotify={notify}
          />
        ) : null}

        {tab === "manage" ? (
          <LibraryView
            games={games}
            loading={loadingGames}
            selectedAppId={selectedGameId}
            onSelectAppId={setSelectedGameId}
            onRefresh={() => void refreshLibrary()}
            onNavigate={setTab}
            onNotify={notify}
          />
        ) : null}

        {tab === "depots" ? (
          <MetadataView
            games={games}
            onLibraryChanged={refreshAll}
            onNotify={notify}
          />
        ) : null}

        {tab === "cloud" ? (
          <CloudView
            system={system}
            games={games}
            onRefreshSystem={() => void refreshSystem()}
            onNotify={notify}
          />
        ) : null}

        {tab === "fixes" ? (
          <SystemView
            mode="fixes"
            system={system}
            config={config}
            host={host}
            onRefreshAll={refreshAll}
            onNotify={notify}
          />
        ) : null}

        {tab === "settings" ? (
          <SystemView
            mode="settings"
            system={system}
            config={config}
            host={host}
            onRefreshAll={refreshAll}
            onNotify={notify}
          />
        ) : null}
      </main>

      <ActivityDrawer
        open={activityOpen}
        entries={entries}
        pendingQueue={pendingQueue}
        onClose={() => setActivityOpen(false)}
        onClear={() => setEntries([])}
      />

      {/* Global Drag Overlay */}
      {globalDragOver ? (
        <div className="global-drop-overlay">
          <div className="global-drop-box">
            <Upload size={28} className="accent-text" style={{ marginBottom: 8 }} />
            <div style={{ fontSize: 16, fontWeight: 600 }}>Drop to Import</div>
            <div className="muted" style={{ fontSize: 13, marginTop: 4 }}>
              Release a .lua script, .zip archive, or manifest folder
            </div>
          </div>
        </div>
      ) : null}

      {/* Steam Restart Confirmation Modal */}
      {confirmSteamRestart ? (
        <div className="modal-backdrop" onClick={() => setConfirmSteamRestart(false)}>
          <div className="modal-card" onClick={(e) => e.stopPropagation()}>
            <h3 style={{ margin: "0 0 8px", fontSize: 16 }}>
              {system?.steam_system?.SLSsteamInjected
                ? "Restart Steam?"
                : "Relaunch Steam with SLSsteam Hooks?"}
            </h3>
            <p className="muted" style={{ margin: "0 0 18px", fontSize: 13 }}>
              Steam is currently running
              {system?.steam_system?.SLSsteamInjected ? "" : " without SLSsteam injected"}. Restarting
              closes active Steam downloads or running games before starting Steam cleanly via the
              managed wrapper.
            </p>
            <div className="row-wrap" style={{ justifyContent: "flex-end" }}>
              <button className="btn btn-sm" onClick={() => setConfirmSteamRestart(false)}>
                Cancel
              </button>
              <button
                className="btn btn-primary btn-sm"
                disabled={restartingSteam}
                onClick={() => void executeSteamLaunch(true)}
              >
                {restartingSteam ? "Restarting…" : "Restart Steam"}
              </button>
            </div>
          </div>
        </div>
      ) : null}

      {/* Bottom-right Snackbar Toast Stack */}
      {toasts.length > 0 ? (
        <div className="toast-stack" aria-live="polite">
          {toasts.map((t) => (
            <div key={t.id} className={`toast-item ${t.kind}`}>
              <span style={{ flex: 1 }}>{t.msg}</span>
              <button
                className="btn btn-subtle btn-xs"
                style={{ height: 20, padding: "0 4px" }}
                onClick={() => setToasts((prev) => prev.filter((x) => x.id !== t.id))}
              >
                <X size={12} />
              </button>
            </div>
          ))}
        </div>
      ) : null}
    </div>
  );
}

export default App;
