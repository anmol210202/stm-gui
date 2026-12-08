import { useCallback, useEffect, useRef, useState } from "react";
import {
  Activity,
  Cloud,
  Download,
  Gamepad2,
  Home,
  KeyRound,
  Layers,
  PlusSquare,
  RotateCw,
  Settings,
  Stethoscope,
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
  const [pendingQueue, setPendingQueue] = useState<QueuedPublish[]>([]);
  const [droppedPath, setDroppedPath] = useState<string | null>(null);

  const [activityOpen, setActivityOpen] = useState(false);
  const [entries, setEntries] = useState<ActivityEntry[]>([]);
  const [taskRunning, setTaskRunning] = useState(false);
  const [toasts, setToasts] = useState<ToastMessage[]>([]);
  const [signingInLua, setSigningInLua] = useState(false);

  const nextId = useRef(1);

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
      const [sys, cfg, cld] = await Promise.allSettled([
        getApp().GetSystemOverview(),
        getApp().GetConfigSnapshot(),
        getApp().GetCloudOverview(false),
      ]);
      if (sys.status === "fulfilled") setSystem(sys.value);
      if (cfg.status === "fulfilled") setConfig(cfg.value);
      if (cld.status === "fulfilled") {
        setPendingQueue(cld.value.pending_queue || []);
      }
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

  // Live Wails events
  useEffect(() => {
    const offProgress = onProgressEvent((payload) => {
      setTaskRunning(payload.event.level === "step" || payload.event.level === "info");
      if (payload.event.level === "pass" || payload.event.level === "fail") {
        window.setTimeout(() => setTaskRunning(false), 600);
      }
      const id = nextId.current++;
      const at = new Date().toLocaleTimeString([], {
        hour: "2-digit",
        minute: "2-digit",
        second: "2-digit",
      });
      setEntries((prev) => [{ ...payload, id, at }, ...prev].slice(0, 150));
    });

    const offDrop = onFileDrop((paths) => {
      const target = paths[0];
      if (!target) return;
      setDroppedPath(target);
      if (tab !== "home" && tab !== "add") {
        setTab("add");
      }
      notify("info", `Loaded ${target.split("/").pop()}`);
    });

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
      offOAuth();
    };
  }, [notify, refreshAll, tab]);

  // Keyboard shortcuts (1-7 tabs, Esc closes drawer)
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      const target = e.target as HTMLElement | null;
      const inInput =
        target?.tagName === "INPUT" ||
        target?.tagName === "TEXTAREA" ||
        target?.tagName === "SELECT";
      if (e.key === "Escape") {
        if (activityOpen) setActivityOpen(false);
        else if (selectedGameId !== null) setSelectedGameId(null);
        return;
      }
      if (inInput) return;

      const order: NavTab[] = ["home", "add", "manage", "depots", "cloud", "fixes", "settings"];
      const idx = Number(e.key) - 1;
      if (idx >= 0 && idx < order.length) {
        setTab(order[idx]);
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [activityOpen, selectedGameId]);

  const handleRestartSteam = async () => {
    try {
      const pid = await getApp().LaunchSteam(true);
      notify("ok", `Steam active (PID ${pid})`);
      void refreshSystem();
    } catch (e) {
      notify("err", String(e));
    }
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

  return (
    <div className="app-frame">
      {/* Left Navigation Rail (LuaTools MainWindow.xaml style) */}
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
              </button>
            );
          })}
        </nav>

        <div className="rail-spacer" />
        <div className="rail-divider" />

        <div className="rail-section">
          <button className="nav-item" onClick={() => void handleRestartSteam()}>
            <RotateCw size={16} strokeWidth={1.9} />
            <span className="nav-item-label">
              {system?.steam_system?.SteamRunning ? "Restart Steam" : "Launch Steam"}
            </span>
          </button>

          <button className="nav-item" onClick={() => setActivityOpen(true)}>
            {taskRunning ? <Download size={16} strokeWidth={1.9} /> : <Activity size={16} strokeWidth={1.9} />}
            <span className="nav-item-label">Activity</span>
            {taskRunning || pendingQueue.length > 0 ? (
              <span className={`nav-dot ${taskRunning ? "running" : ""}`} />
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
          <div className="pane-footer-status">
            {system?.version || "v4.0.3"} · {system?.active_arch ? `${system.active_arch}-bit` : "linux"}
          </div>
        </div>
      </aside>

      {/* Main Content Area */}
      <main className="main-viewport">
        {tab === "home" ? (
          <HomeView
            system={system}
            config={config}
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
            onRefreshAll={refreshAll}
            onNotify={notify}
          />
        ) : null}

        {tab === "settings" ? (
          <SystemView
            mode="settings"
            system={system}
            config={config}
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
