import { useEffect, useState } from "react";
import {
  AlertTriangle,
  ArchiveRestore,
  CheckCircle2,
  Copy,
  Download,
  FolderOpen,
  KeyRound,
  Monitor,
  RefreshCw,
  Save,
  ShieldAlert,
  Stethoscope,
  Trash2,
  Wrench,
} from "lucide-react";
import { getApp, onRuntimeEvent } from "../api";
import type {
  ConfigSnapshot,
  CreditsInfo,
  DoctorReport,
  HostEnvironment,
  SupportBundle,
  SystemOverview,
  UpdateCheckResult,
} from "../types";

interface SystemViewProps {
  mode: "fixes" | "settings";
  system: SystemOverview | null;
  config: ConfigSnapshot | null;
  host: HostEnvironment | null;
  onRefreshAll: () => void;
  onNotify: (kind: "ok" | "warn" | "err" | "info", msg: string) => void;
}

export function SystemView({
  mode,
  system,
  config,
  host,
  onRefreshAll,
  onNotify,
}: SystemViewProps) {
  const [doctor, setDoctor] = useState<DoctorReport | null>(null);
  const [updateInfo, setUpdateInfo] = useState<UpdateCheckResult | null>(null);
  const [updateApplied, setUpdateApplied] = useState(false);
  const [bundle, setBundle] = useState<SupportBundle | null>(null);
  const [credits, setCredits] = useState<CreditsInfo | null>(null);
  const [busy, setBusy] = useState<string | null>(null);
  const [showPurgeModal, setShowPurgeModal] = useState(false);

  // Settings form state
  const [priority, setPriority] = useState(config?.metadata_priority || "hubcap");
  const [budgetMode, setBudgetMode] = useState(config?.hubcap_budget_mode || "hybrid");
  const [hubcapKey, setHubcapKey] = useState("");
  const [ryuuKey, setRyuuKey] = useState("");
  const [steamKey, setSteamKey] = useState("");
  const [luaTokenInput, setLuaTokenInput] = useState("");
  const [luaWaiting, setLuaWaiting] = useState(false);

  useEffect(() => {
    if (config) {
      setPriority(config.metadata_priority || "hubcap");
      setBudgetMode(config.hubcap_budget_mode || "hybrid");
    }
  }, [config]);

  useEffect(() => {
    if (mode === "fixes") {
      void runDoctor();
    } else {
      void getApp()
        .GetCredits()
        .then(setCredits)
        .catch(() => {});
    }
  }, [mode]);

  const runDoctor = async () => {
    setBusy("doctor");
    try {
      const rep = await getApp().DiagnoseSystem();
      setDoctor(rep);
    } catch (e) {
      onNotify("err", String(e));
    } finally {
      setBusy(null);
    }
  };

  const handleInstall = async () => {
    setBusy("install");
    try {
      await getApp().InstallSystem(system?.active_arch || "64");
      onNotify("ok", "SLSsteam environment installed");
      onRefreshAll();
      await runDoctor();
    } catch (e) {
      onNotify("err", String(e));
    } finally {
      setBusy(null);
    }
  };

  const handleRepairEnv = async () => {
    setBusy("repair");
    try {
      await getApp().RepairSystem();
      onNotify("ok", "Environment repaired");
      onRefreshAll();
      await runDoctor();
    } catch (e) {
      onNotify("err", String(e));
    } finally {
      setBusy(null);
    }
  };

  const handleSnapshot = async () => {
    setBusy("snapshot");
    try {
      const name = await getApp().CreateSnapshot();
      onNotify("ok", `Snapshot saved: ${name}`);
      onRefreshAll();
    } catch (e) {
      onNotify("err", String(e));
    } finally {
      setBusy(null);
    }
  };

  const handleRollback = async () => {
    setBusy("rollback");
    try {
      await getApp().RollbackSnapshot();
      onNotify("ok", "Restored latest snapshot");
      onRefreshAll();
      await runDoctor();
    } catch (e) {
      onNotify("err", String(e));
    } finally {
      setBusy(null);
    }
  };

  const handleCheckUpdate = async () => {
    setBusy("check-update");
    try {
      const res = await getApp().CheckSystemUpdate();
      setUpdateInfo(res);
      onNotify(
        "info",
        res.update_available
          ? `Update available: ${res.latest_version}`
          : `Up to date (${res.current_version})`,
      );
    } catch (e) {
      onNotify("err", String(e));
    } finally {
      setBusy(null);
    }
  };

  const handleUpdateNow = async () => {
    setBusy("update");
    try {
      await getApp().UpdateSystem();
      setUpdateApplied(true);
      onNotify("ok", "Updated stm-gui & stm. Click Relaunch to load the new build.");
      const res = await getApp().CheckSystemUpdate().catch(() => null);
      if (res) setUpdateInfo(res);
      onRefreshAll();
    } catch (e) {
      onNotify("err", String(e));
    } finally {
      setBusy(null);
    }
  };

  const handleRestartApp = async () => {
    try {
      await getApp().RestartApp();
    } catch (e) {
      onNotify("err", String(e));
    }
  };

  const handleSupportBundle = async () => {
    setBusy("bundle");
    try {
      const b = await getApp().GetSupportBundle(120);
      setBundle(b);
    } catch (e) {
      onNotify("err", String(e));
    } finally {
      setBusy(null);
    }
  };

  const handleSaveSupport = async () => {
    try {
      const path = await getApp().SaveSupportReportDialog();
      if (path) onNotify("ok", `Saved report to ${path}`);
    } catch (e) {
      onNotify("err", String(e));
    }
  };

  const handleCopyReport = async () => {
    if (!bundle) return;
    try {
      await getApp().CopyTextToClipboard(`${bundle.report}\n\n${bundle.log_tail}`);
      onNotify("ok", "Diagnostics copied to clipboard");
    } catch (e) {
      onNotify("err", String(e));
    }
  };

  const handlePurge = async () => {
    setBusy("purge");
    try {
      await getApp().PurgeSystem();
      onNotify("ok", "Restored vanilla Steam and purged stm files");
      setShowPurgeModal(false);
      onRefreshAll();
    } catch (e) {
      onNotify("err", String(e));
    } finally {
      setBusy(null);
    }
  };

  const saveConfigValue = async (key: string, val: string, label: string) => {
    if (!val.trim()) return;
    setBusy(key);
    try {
      await getApp().SetConfigValue(key, val.trim());
      onNotify("ok", `${label} updated`);
      onRefreshAll();
    } catch (e) {
      onNotify("err", String(e));
    } finally {
      setBusy(null);
    }
  };

  const unsetConfigValue = async (key: string, label: string) => {
    setBusy(key);
    try {
      await getApp().UnsetConfigValue(key);
      onNotify("ok", `${label} cleared`);
      onRefreshAll();
    } catch (e) {
      onNotify("err", String(e));
    } finally {
      setBusy(null);
    }
  };

  useEffect(() => {
    const offOAuth = onRuntimeEvent<{ success?: boolean; error?: string }>(
      "luatools:oauth-done",
      (res) => {
        setLuaWaiting(false);
        if (res?.success) {
          onNotify("ok", "Signed in to lua.tools");
          onRefreshAll();
        } else if (res?.error) {
          onNotify("err", res.error);
        }
      },
    );
    return offOAuth;
  }, [onNotify, onRefreshAll]);

  const handleLuaToolsOAuth = async () => {
    setLuaWaiting(true);
    try {
      await getApp().StartLuaToolsOAuth();
      onNotify("info", "Complete Discord login in your browser…");
    } catch (e) {
      setLuaWaiting(false);
      onNotify("err", String(e));
    }
  };

  const handleRedeemCode = async () => {
    if (!luaTokenInput.trim()) return;
    setBusy("lua-code");
    try {
      await getApp().RedeemLuaToolsCode(luaTokenInput.trim());
      onNotify("ok", "lua.tools token redeemed");
      setLuaTokenInput("");
      onRefreshAll();
    } catch (e) {
      onNotify("err", String(e));
    } finally {
      setBusy(null);
    }
  };

  if (mode === "settings") {
    return (
      <div className="page-centered narrow">
        <div className="page-header">
          <div>
            <h1 className="page-title">Settings</h1>
            <p className="page-subtitle">
              Configure account credentials, API providers, and metadata resolution order.
            </p>
          </div>
        </div>

        {/* Account Section (LuaTools SettingsView.xaml style) */}
        <div className="section-label">lua.tools Account</div>
        <div className="grouped-card">
          <div className="grouped-row">
            <div className="row-leading">
              <KeyRound size={18} className="accent-text" />
              <div>
                <div className="row-title">
                  {config?.luatools_configured ? "Signed in to lua.tools" : "Guest Session"}
                </div>
                <div className="row-sub mono" style={{ fontSize: 11.5 }}>
                  {config?.luatools_configured
                    ? config.luatools_masked || "API token configured"
                    : "Sign in via Discord PKCE or paste an API key below"}
                </div>
              </div>
            </div>
            <div className="row-wrap">
              {luaWaiting ? (
                <button
                  className="btn btn-sm"
                  onClick={() => void getApp().CancelLuaToolsOAuth()}
                >
                  Cancel
                </button>
              ) : (
                <button
                  className="btn btn-primary btn-sm"
                  onClick={() => void handleLuaToolsOAuth()}
                >
                  {config?.luatools_configured ? "Re-authenticate" : "Sign in with Discord"}
                </button>
              )}
              {config?.luatools_configured ? (
                <button
                  className="btn btn-sm"
                  onClick={() => void unsetConfigValue("luatools_token", "lua.tools token")}
                >
                  Sign Out
                </button>
              ) : null}
            </div>
          </div>

          <div className="row-divider" />
          <div className="grouped-row">
            <input
              type="password"
              className="input input-full mono"
              placeholder="Or redeem a Discord callback code / lt_ token…"
              value={luaTokenInput}
              onChange={(e) => setLuaTokenInput(e.target.value)}
            />
            <button
              className="btn btn-sm"
              disabled={!luaTokenInput.trim() || busy !== null}
              onClick={() => void handleRedeemCode()}
            >
              Redeem
            </button>
          </div>
        </div>

        {/* Metadata Preferences */}
        <div className="section-label">Metadata &amp; Quota Preferences</div>
        <div className="grouped-card">
          <div className="grouped-row">
            <div>
              <div className="row-title">Metadata Provider Priority</div>
              <div className="row-sub">Order used when fetching depot keys &amp; manifests</div>
            </div>
            <select
              className="select"
              value={priority}
              onChange={(e) => {
                setPriority(e.target.value);
                void saveConfigValue("metadata_priority", e.target.value, "Metadata priority");
              }}
            >
              <option value="hubcap">Hubcap First (default)</option>
              <option value="luatools">lua.tools First</option>
              <option value="ryuu">Ryuu First</option>
            </select>
          </div>
          <div className="row-divider" />
          <div className="grouped-row">
            <div>
              <div className="row-title">Hubcap Budget Mode</div>
              <div className="row-sub">Controls daily quota enforcement for Hubcap lookups</div>
            </div>
            <select
              className="select"
              value={budgetMode}
              onChange={(e) => {
                setBudgetMode(e.target.value);
                void saveConfigValue("hubcap_budget_mode", e.target.value, "Budget mode");
              }}
            >
              <option value="hybrid">Hybrid (Recommended)</option>
              <option value="local">Local Counter</option>
              <option value="server">Server Quota</option>
            </select>
          </div>
        </div>

        {/* Provider API Keys */}
        <div className="section-label">Provider API Keys</div>
        <div className="grouped-card">
          {[
            {
              key: "hubcap_key",
              label: "Hubcap API Key",
              configured: config?.hubcap_configured,
              masked: config?.hubcap_key_masked,
              value: hubcapKey,
              setValue: setHubcapKey,
            },
            {
              key: "ryuu_key",
              label: "Ryuu API Key",
              configured: config?.ryuu_configured,
              masked: config?.ryuu_key_masked,
              value: ryuuKey,
              setValue: setRyuuKey,
            },
            {
              key: "steam_api_key",
              label: "Steam Web API Key",
              configured: config?.steam_api_configured,
              masked: config?.steam_api_key_masked,
              value: steamKey,
              setValue: setSteamKey,
            },
          ].map((item, idx) => (
            <div key={item.key}>
              {idx > 0 ? <div className="row-divider" /> : null}
              <div className="grouped-row" style={{ flexWrap: "wrap" }}>
                <div style={{ minWidth: 170 }}>
                  <div className="row-title">{item.label}</div>
                  <div className="row-sub mono" style={{ fontSize: 11.5 }}>
                    {item.configured ? item.masked : "Not configured"}
                  </div>
                </div>
                <div className="row-wrap" style={{ flex: 1, justifyContent: "flex-end" }}>
                  <input
                    type="password"
                    className="input mono"
                    style={{ flex: 1, minWidth: 160 }}
                    placeholder="Enter new key…"
                    value={item.value}
                    onChange={(e) => item.setValue(e.target.value)}
                  />
                  <button
                    className="btn btn-sm"
                    disabled={!item.value.trim() || busy !== null}
                    onClick={async () => {
                      await saveConfigValue(item.key, item.value, item.label);
                      item.setValue("");
                    }}
                  >
                    Save
                  </button>
                  {item.configured ? (
                    <button
                      className="btn btn-xs"
                      disabled={busy !== null}
                      onClick={() => void unsetConfigValue(item.key, item.label)}
                    >
                      Clear
                    </button>
                  ) : null}
                </div>
              </div>
            </div>
          ))}
        </div>

        {/* About & Credits */}
        <div className="section-label">About Steam Tool Manager</div>
        <div className="grouped-card">
          <div className="grouped-row">
            <div>
              <div className="row-title">stm Desktop {system?.version || "v4.0.3"}</div>
              <div className="row-sub">
                Cached depot keys: {config?.cached_depot_keys_count ?? 0} · Wrapper:{" "}
                <span className="mono">{system?.wrapper_path || "default"}</span>
              </div>
            </div>
            {host?.config_dir ? (
              <button
                className="btn btn-xs"
                onClick={() => void getApp().OpenLocalFolder(host.config_dir)}
              >
                <FolderOpen size={12} /> Config Folder
              </button>
            ) : null}
          </div>
          {credits?.upstream?.map((u, idx) => (
            <div key={u.Name}>
              {idx === 0 || true ? <div className="row-divider" /> : null}
              <button
                className="grouped-row clickable"
                onClick={() => void getApp().OpenExternalURL(u.URL)}
              >
                <div>
                  <div className="row-title">
                    {u.Name} <span className="dim" style={{ fontWeight: 400 }}>· {u.Role}</span>
                  </div>
                  <div className="row-sub">{u.Description}</div>
                </div>
                <span className="dim" style={{ fontSize: 12 }}>Open ›</span>
              </button>
            </div>
          ))}
        </div>
      </div>
    );
  }

  // mode === "fixes" (Fixes & Doctor)
  return (
    <div className="page-centered">
      <div className="page-header">
        <div>
          <h1 className="page-title">Fixes &amp; Diagnostics</h1>
          <p className="page-subtitle">
            Verify Steam hook health, run environment repairs, manage snapshots, and export logs.
          </p>
        </div>
        <div className="header-actions">
          <button
            className="btn btn-primary btn-sm"
            disabled={busy !== null}
            onClick={() => void runDoctor()}
          >
            <Stethoscope size={13} /> {busy === "doctor" ? "Scanning…" : "Run Doctor"}
          </button>
          <button
            className="btn btn-sm"
            disabled={busy !== null}
            onClick={() => void handleRepairEnv()}
          >
            <Wrench size={13} /> Fix Environment
          </button>
        </div>
      </div>

      {/* Host & Distro Environment */}
      {host ? (
        <div className="grouped-card" style={{ marginBottom: 12 }}>
          <div className="grouped-row" style={{ flexWrap: "wrap" }}>
            <div className="row-leading">
              <Monitor size={17} className="accent-text" />
              <div>
                <div className="row-title">
                  {host.os_name || "Linux"}
                  {host.desktop ? ` · ${host.desktop}` : ""}
                  {host.session_type ? ` (${host.session_type})` : ""}
                </div>
                <div className="row-sub mono" style={{ fontSize: 11.5 }}>
                  Steam: {host.steam_dir || "not found"} · 7z:{" "}
                  {host.has_7z ? "available" : "missing"}
                  {host.flatpak_steam ? " · Flatpak Steam detected" : ""}
                  {host.snap_steam ? " · Snap Steam detected" : ""}
                </div>
              </div>
            </div>
            <div className="row-wrap">
              <button
                className="btn btn-xs"
                onClick={() => void getApp().OpenLocalFolder(host.config_dir)}
              >
                <FolderOpen size={12} /> Config
              </button>
              <button
                className="btn btn-xs"
                onClick={() => void getApp().OpenLocalFolder(host.data_dir)}
              >
                <FolderOpen size={12} /> SLSsteam
              </button>
            </div>
          </div>
        </div>
      ) : null}

      {/* System Controls Card */}
      <div className="grouped-card">
        <div className="grouped-row" style={{ flexWrap: "wrap" }}>
          <div>
            <div className="row-title">SLSsteam Runtime &amp; Backups</div>
            <div className="row-sub">
              {system?.latest_snapshot
                ? `Latest snapshot: ${system.latest_snapshot}`
                : "No configuration snapshot saved yet"}
              {system?.client_version_match === false && system?.compatible_client_version
                ? ` · Compatible Steam client: ${system.compatible_client_version}`
                : ""}
            </div>
          </div>
          <div className="row-wrap">
            <button className="btn btn-sm" disabled={busy !== null} onClick={() => void handleInstall()}>
              <Download size={13} /> Install / Reinstall
            </button>
            <button className="btn btn-sm" disabled={busy !== null} onClick={() => void handleSnapshot()}>
              <Save size={13} /> Snapshot
            </button>
            <button className="btn btn-sm" disabled={busy !== null} onClick={() => void handleRollback()}>
              <ArchiveRestore size={13} /> Rollback
            </button>
          </div>
        </div>
        <div className="row-divider" />
        <div className="grouped-row" style={{ flexWrap: "wrap" }}>
          <div style={{ minWidth: 0, flex: 1 }}>
            <div className="row-title">Application Updates (GitHub)</div>
            <div className="row-sub">
              Current: {updateInfo?.current_version || system?.version || "v4.0.3"}
              {updateInfo?.latest_version ? ` · Latest: ${updateInfo.latest_version}` : ""}
              {updateInfo?.update_available && updateInfo?.commit_message
                ? ` — ${updateInfo.commit_message}`
                : ""}
            </div>
          </div>
          <div className="row-wrap">
            <button
              className="btn btn-sm"
              disabled={busy !== null}
              onClick={() => void handleCheckUpdate()}
            >
              <RefreshCw size={13} className={busy === "check-update" ? "spin" : ""} /> Check Update
            </button>
            {updateInfo?.update_available ? (
              <button
                className="btn btn-primary btn-sm"
                disabled={busy !== null}
                onClick={() => void handleUpdateNow()}
              >
                <Download size={13} /> {busy === "update" ? "Updating…" : "Update Now"}
              </button>
            ) : null}
            {updateApplied ? (
              <button className="btn btn-primary btn-sm" onClick={() => void handleRestartApp()}>
                <RefreshCw size={13} /> Relaunch stm-gui
              </button>
            ) : null}
          </div>
        </div>
      </div>

      {/* Doctor Results */}
      <div className="section-label">
        Doctor Checks{" "}
        {doctor
          ? doctor.healthy
            ? "· All healthy"
            : `· ${doctor.issue_count} issue${doctor.issue_count === 1 ? "" : "s"} found`
          : ""}
      </div>
      <div className="grouped-card">
        {!doctor ? (
          <div className="grouped-row">
            <span className="dim">Running diagnostic checks…</span>
          </div>
        ) : (
          doctor.checks.map((c, idx) => (
            <div key={c.id}>
              {idx > 0 ? <div className="row-divider" /> : null}
              <div className="grouped-row">
                <div className="row-leading">
                  {c.severity === "pass" ? (
                    <CheckCircle2 size={16} className="ok-text" />
                  ) : c.severity === "warn" ? (
                    <AlertTriangle size={16} className="warn-text" />
                  ) : c.severity === "fail" ? (
                    <ShieldAlert size={16} className="danger-text" />
                  ) : (
                    <Stethoscope size={16} className="dim" />
                  )}
                  <div style={{ minWidth: 0 }}>
                    <div className="row-title">
                      {c.title || c.id}{" "}
                      <span className="dim" style={{ fontWeight: 400, fontSize: 12 }}>
                        · {c.category}
                      </span>
                    </div>
                    <div className="row-sub">{c.detail}</div>
                  </div>
                </div>
                <span
                  className={`tag ${
                    c.severity === "pass"
                      ? "tag-ok"
                      : c.severity === "warn"
                        ? "tag-warn"
                        : c.severity === "fail"
                          ? "tag-danger"
                          : "tag-info"
                  }`}
                >
                  {c.severity}
                </span>
              </div>
            </div>
          ))
        )}
      </div>

      {/* Support Logs */}
      <div className="section-label">Support &amp; Logs</div>
      <div className="grouped-card">
        <div className="grouped-row">
          <div>
            <div className="row-title">Sanitized Diagnostic Bundle</div>
            <div className="row-sub">
              Masks tokens and API keys automatically before copying or saving to disk.
            </div>
          </div>
          <div className="row-wrap">
            <button
              className="btn btn-sm"
              disabled={busy !== null}
              onClick={() => void handleSupportBundle()}
            >
              Inspect Logs
            </button>
            <button className="btn btn-sm" onClick={() => void handleSaveSupport()}>
              Save Report…
            </button>
            {bundle ? (
              <button className="btn btn-sm" onClick={() => void handleCopyReport()}>
                <Copy size={13} /> Copy
              </button>
            ) : null}
          </div>
        </div>
        {bundle ? (
          <>
            <div className="row-divider" />
            <div style={{ padding: 14 }}>
              <pre className="log-pre selectable">{bundle.report}</pre>
              {bundle.log_tail ? (
                <pre className="log-pre selectable" style={{ marginTop: 10 }}>
                  {bundle.log_tail}
                </pre>
              ) : null}
            </div>
          </>
        ) : null}
      </div>

      {/* Danger Zone */}
      <div className="section-label danger-text">Danger Zone</div>
      <div className="grouped-card" style={{ borderColor: "var(--danger-border)" }}>
        <div className="grouped-row">
          <div>
            <div className="row-title">Purge stm &amp; Restore Vanilla Steam</div>
            <div className="row-sub">
              Removes SLSsteam hooks, desktop wrappers, and restores Steam to an unhooked state.
            </div>
          </div>
          <button
            className="btn btn-danger btn-sm"
            disabled={busy !== null}
            onClick={() => setShowPurgeModal(true)}
          >
            <Trash2 size={13} /> Purge…
          </button>
        </div>
      </div>

      {showPurgeModal ? (
        <div className="modal-backdrop" onClick={() => setShowPurgeModal(false)}>
          <div className="modal-card" onClick={(e) => e.stopPropagation()}>
            <h3 style={{ margin: "0 0 8px", fontSize: 16 }}>Confirm Purge</h3>
            <p className="muted" style={{ margin: "0 0 18px", fontSize: 13 }}>
              This will uninstall SLSsteam hooks, remove stm wrapper scripts, and restore vanilla
              Steam shortcuts. Your game files stay untouched.
            </p>
            <div className="row-wrap" style={{ justifyContent: "flex-end" }}>
              <button className="btn btn-sm" onClick={() => setShowPurgeModal(false)}>
                Cancel
              </button>
              <button
                className="btn btn-danger btn-sm"
                disabled={busy === "purge"}
                onClick={() => void handlePurge()}
              >
                {busy === "purge" ? "Purging…" : "Yes, Purge stm"}
              </button>
            </div>
          </div>
        </div>
      ) : null}
    </div>
  );
}
