import { Trash2, X } from "lucide-react";
import type { ProgressPayload, QueuedPublish } from "../types";

export interface ActivityEntry extends ProgressPayload {
  id: number;
  at: string;
}

interface ActivityDrawerProps {
  open: boolean;
  entries: ActivityEntry[];
  pendingQueue: QueuedPublish[];
  onClose: () => void;
  onClear: () => void;
}

export function ActivityDrawer({
  open,
  entries,
  pendingQueue,
  onClose,
  onClear,
}: ActivityDrawerProps) {
  if (!open) return null;

  return (
    <div className="drawer-backdrop" onClick={onClose}>
      <div className="drawer-panel" onClick={(e) => e.stopPropagation()}>
        <div className="drawer-header">
          <div>
            <div className="row-title">Activity &amp; Queue</div>
            <div className="row-sub">
              {entries.length} events · {pendingQueue.length} pending cloud publishes
            </div>
          </div>
          <div className="row-wrap">
            {entries.length > 0 ? (
              <button className="btn btn-xs" onClick={onClear}>
                <Trash2 size={12} /> Clear
              </button>
            ) : null}
            <button className="btn btn-subtle btn-xs" onClick={onClose}>
              <X size={15} /> Close
            </button>
          </div>
        </div>

        <div className="drawer-body stack-md">
          {pendingQueue.length > 0 ? (
            <div className="grouped-card">
              <div className="grouped-row">
                <div className="row-title">Pending Cloud Publish Queue</div>
              </div>
              <div className="row-divider" />
              <table className="clean-table">
                <thead>
                  <tr>
                    <th>AppID</th>
                    <th>Attempts</th>
                    <th>Last Error</th>
                  </tr>
                </thead>
                <tbody>
                  {pendingQueue.map((q) => (
                    <tr key={q.app_id}>
                      <td className="mono">{q.app_id}</td>
                      <td className="mono">{q.attempts}</td>
                      <td className="dim">{q.last_error || "Queued"}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          ) : null}

          {entries.length === 0 ? (
            <div className="empty-state">
              No background task events recorded yet in this session.
            </div>
          ) : (
            <div className="grouped-card">
              {entries.map((entry, idx) => (
                <div key={entry.id}>
                  {idx > 0 ? <div className="row-divider" /> : null}
                  <div className="grouped-row" style={{ padding: "10px 14px" }}>
                    <div style={{ minWidth: 0, flex: 1 }}>
                      <div className="row-wrap" style={{ gap: 6 }}>
                        <span
                          className={`tag ${
                            entry.event.level === "pass"
                              ? "tag-ok"
                              : entry.event.level === "warn"
                                ? "tag-warn"
                                : entry.event.level === "fail"
                                  ? "tag-danger"
                                  : "tag-info"
                          }`}
                        >
                          {entry.task}
                        </span>
                        <span className="dim mono" style={{ fontSize: 11 }}>
                          {entry.at}
                        </span>
                      </div>
                      <div style={{ marginTop: 4, fontSize: 12.5 }}>{entry.event.message}</div>
                    </div>
                  </div>
                </div>
              ))}
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
