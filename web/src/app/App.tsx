import React, { Suspense, lazy, useCallback, useEffect, useRef, useState } from "react";
import {
  Bookmark,
  Check,
  Command,
  Copy,
  Database,
  Moon,
  Pencil,
  RefreshCw,
  Send,
  Settings,
  Sparkles,
  Sun,
  Trash2,
  Undo2,
  X,
} from "lucide-react";
import { emberBridge, type PendingEditEvent } from "../library/bridge";
import { ErrorBoundary } from "./ErrorBoundary";

const ResultRenderer = lazy(() => import("./ResultRenderer"));

type SourceSummary = { name: string; engine: string; read_only: boolean };
type Chip = { label: string; prompt: string; kind: string };
type PinnedView = {
  id: string;
  title: string;
  source: string;
  prompt: string;
  code: string;
  updated_at: string;
};
type HistoryEntry = { id: string; source: string; prompt: string; code: string };

export function EmberLogo({ size = 24 }: { size?: number }) {
  return (
    <svg width={size} height={size} viewBox="0 0 64 64" xmlns="http://www.w3.org/2000/svg" aria-hidden="true">
      <rect width="64" height="64" rx="14" fill="#0B0B0F" />
      <g fill="#2A2A33">
        <circle cx="18" cy="18" r="4" />
        <circle cx="32" cy="18" r="4" />
        <circle cx="46" cy="18" r="4" />
        <circle cx="18" cy="32" r="4" />
        <circle cx="32" cy="32" r="4" />
        <circle cx="46" cy="32" r="4" />
        <circle cx="18" cy="46" r="4" />
        <circle cx="32" cy="46" r="4" />
      </g>
      <circle cx="46" cy="46" r="9" fill="#FF5A1F" opacity="0.25" />
      <circle cx="46" cy="46" r="5" fill="#FF5A1F" />
    </svg>
  );
}

export function App({ embedToken }: { embedToken?: string }) {
  const [theme, setTheme] = useState<"dark" | "light">("dark");
  const [sources, setSources] = useState<SourceSummary[]>([]);
  const [activeSource, setActiveSource] = useState<string>("");
  const [chips, setChips] = useState<Chip[]>([]);
  const [pinnedViews, setPinnedViews] = useState<PinnedView[]>([]);
  const [history, setHistory] = useState<HistoryEntry[]>([]);

  const [prompt, setPrompt] = useState("");
  const [currentPrompt, setCurrentPrompt] = useState("");
  const [responseCode, setResponseCode] = useState<string | null>(null);
  const [isStreaming, setIsStreaming] = useState(false);
  const [statusNote, setStatusNote] = useState<string | null>(null);

  const [pendingEdits, setPendingEdits] = useState<PendingEditEvent | null>(null);
  const [confirmSheet, setConfirmSheet] = useState<{
    changeId: string;
    affectedCount: number;
    previews: any[];
  } | null>(null);

  const [toast, setToast] = useState<{
    message: string;
    undoSource?: string;
    undoChanges?: any[];
  } | null>(null);

  const [settingsOpen, setSettingsOpen] = useState(false);
  const [paletteOpen, setPaletteOpen] = useState(false);
  const [paletteQuery, setPaletteQuery] = useState("");
  const [settings, setSettings] = useState({
    base_url: "https://api.openai.com/v1",
    model: "gpt-4o-mini",
    api_key: "",
    has_key: false,
    read_only: false,
  });

  const promptRef = useRef<HTMLInputElement>(null);

  const authHeaders = useCallback((): Record<string, string> => {
    const h: Record<string, string> = { "Content-Type": "application/json" };
    if (embedToken) h["X-Ember-Token"] = embedToken;
    return h;
  }, [embedToken]);

  useEffect(() => {
    document.documentElement.setAttribute("data-theme", theme);
  }, [theme]);

  // Initial load: sources, views, settings
  useEffect(() => {
    fetch("/api/sources", { headers: authHeaders() })
      .then((r) => r.json())
      .then((d) => {
        const list: SourceSummary[] = d.sources || [];
        setSources(list);
        if (list.length > 0) setActiveSource(list[0].name);
      })
      .catch(() => {});

    fetch("/api/views", { headers: authHeaders() })
      .then((r) => r.json())
      .then((d) => setPinnedViews(d.views || []))
      .catch(() => {});

    fetch("/api/settings", { headers: authHeaders() })
      .then((r) => r.json())
      .then((d) => setSettings((s) => ({ ...s, ...d })))
      .catch(() => {});
  }, [authHeaders]);

  // Load schema chips whenever activeSource changes
  useEffect(() => {
    if (!activeSource) return;
    fetch(`/api/sources/${encodeURIComponent(activeSource)}/chips`, { headers: authHeaders() })
      .then((r) => r.json())
      .then((d) => setChips(d.chips || []))
      .catch(() => setChips([]));
  }, [activeSource, authHeaders]);

  // Keyboard shortcuts: Cmd/Ctrl+K, /, Esc
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        setPaletteOpen((v) => !v);
      } else if (e.key === "/" && document.activeElement?.tagName !== "INPUT" && document.activeElement?.tagName !== "TEXTAREA") {
        e.preventDefault();
        promptRef.current?.focus();
      } else if (e.key === "Escape") {
        setPaletteOpen(false);
        setSettingsOpen(false);
        setConfirmSheet(null);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  const runPrompt = useCallback(
    async (text: string) => {
      const q = text.trim();
      if (!q || !activeSource) return;
      setCurrentPrompt(q);
      setPrompt("");
      setResponseCode("");
      setPendingEdits(null);
      setIsStreaming(true);
      setStatusNote("Thinking…");

      try {
        const res = await fetch("/api/ask", {
          method: "POST",
          headers: authHeaders(),
          body: JSON.stringify({ source: activeSource, prompt: q }),
        });
        if (!res.ok || !res.body) {
          throw new Error(`Request failed (${res.status})`);
        }
        const reader = res.body.getReader();
        const decoder = new TextDecoder();
        let buffer = "";
        let full = "";

        while (true) {
          const { done, value } = await reader.read();
          if (done) break;
          buffer += decoder.decode(value, { stream: true });
          const lines = buffer.split("\n");
          buffer = lines.pop() || "";
          for (const line of lines) {
            if (!line.startsWith("data:")) continue;
            const payload = line.slice(5).trim();
            if (!payload) continue;
            try {
              const ev = JSON.parse(payload);
              if (ev.type === "token" && ev.content) {
                full += ev.content;
                setResponseCode(full);
                setStatusNote(null);
              } else if (ev.type === "tool_start") {
                setStatusNote(`Running ${ev.tool}…`);
              } else if (ev.type === "error") {
                setStatusNote(`Error: ${ev.content}`);
              } else if (ev.type === "done") {
                if (ev.content && !full) {
                  full = ev.content;
                  setResponseCode(full);
                }
                setStatusNote(null);
              }
            } catch {
              // ignore partial JSON line
            }
          }
        }
        if (full) {
          setHistory((h) => [
            { id: String(Date.now()), source: activeSource, prompt: q, code: full },
            ...h.slice(0, 19),
          ]);
        }
      } catch (err) {
        setStatusNote(err instanceof Error ? err.message : String(err));
      } finally {
        setIsStreaming(false);
      }
    },
    [activeSource, authHeaders]
  );

  // Wire EditableTable & ConfirmChange bridge
  useEffect(() => {
    emberBridge.onPendingEdits = (ev) => {
      setPendingEdits(ev.changes.length > 0 ? ev : null);
    };
    emberBridge.onApplyChange = async (changeId: string) => {
      const res = await fetch("/api/changes/apply", {
        method: "POST",
        headers: authHeaders(),
        body: JSON.stringify({ change_id: changeId }),
      });
      const data = await res.json();
      if (!res.ok) throw new Error(data.error || "Apply failed");
      setToast({
        message: "Change applied",
        undoSource: data.source || activeSource,
        undoChanges: data.undo_changes,
      });
      if (currentPrompt) void runPrompt(currentPrompt);
    };
    emberBridge.onCancelChange = () => {
      setConfirmSheet(null);
    };
  }, [activeSource, authHeaders, currentPrompt, runPrompt]);

  const handleReviewPending = async () => {
    if (!pendingEdits || pendingEdits.changes.length === 0) return;
    const res = await fetch("/api/changes/batch-propose", {
      method: "POST",
      headers: authHeaders(),
      body: JSON.stringify({
        source: pendingEdits.source,
        changes: pendingEdits.changes,
      }),
    });
    const data = await res.json();
    if (!res.ok) {
      setToast({ message: data.error || "Preview failed" });
      return;
    }
    setConfirmSheet({
      changeId: data.change_id,
      affectedCount: data.affected_count,
      previews: data.previews || [],
    });
  };

  const handleApplySheet = async () => {
    if (!confirmSheet) return;
    const res = await fetch("/api/changes/apply", {
      method: "POST",
      headers: authHeaders(),
      body: JSON.stringify({ change_id: confirmSheet.changeId }),
    });
    const data = await res.json();
    if (!res.ok) {
      setToast({ message: data.error || "Apply failed" });
      return;
    }
    setConfirmSheet(null);
    setPendingEdits(null);
    setToast({
      message: `Applied ${confirmSheet.affectedCount} change(s)`,
      undoSource: data.source || activeSource,
      undoChanges: data.undo_changes,
    });
    if (currentPrompt) void runPrompt(currentPrompt);
  };

  const handleUndo = async () => {
    if (!toast?.undoChanges?.length || !toast.undoSource) return;
    const propRes = await fetch("/api/changes/batch-propose", {
      method: "POST",
      headers: authHeaders(),
      body: JSON.stringify({ source: toast.undoSource, changes: toast.undoChanges }),
    });
    const propData = await propRes.json();
    if (!propRes.ok) return;
    const appRes = await fetch("/api/changes/apply", {
      method: "POST",
      headers: authHeaders(),
      body: JSON.stringify({ change_id: propData.change_id }),
    });
    if (appRes.ok) {
      setToast({ message: "Change undone" });
      if (currentPrompt) void runPrompt(currentPrompt);
    }
  };

  const handlePin = async () => {
    if (!responseCode || !currentPrompt) return;
    const res = await fetch("/api/views", {
      method: "POST",
      headers: authHeaders(),
      body: JSON.stringify({
        title: currentPrompt.slice(0, 48),
        source: activeSource,
        prompt: currentPrompt,
        code: responseCode,
      }),
    });
    if (res.ok) {
      const saved = await res.json();
      setPinnedViews((prev) => [saved, ...prev.filter((v) => v.id !== saved.id)]);
      setToast({ message: "Pinned to dashboard" });
    }
  };

  const handleCopyOpenUI = () => {
    if (!responseCode) return;
    void navigator.clipboard.writeText(responseCode);
    setToast({ message: "Copied OpenUI Lang" });
  };

  const toolProvider = {
    query: async (args: Record<string, unknown>) => {
      const res = await fetch("/api/tools/query", {
        method: "POST",
        headers: authHeaders(),
        body: JSON.stringify(args),
      });
      if (!res.ok) throw new Error("Query failed");
      return res.json();
    },
    propose_change: async (args: Record<string, unknown>) => {
      const res = await fetch("/api/tools/propose_change", {
        method: "POST",
        headers: authHeaders(),
        body: JSON.stringify(args),
      });
      if (!res.ok) throw new Error("Propose failed");
      return res.json();
    },
  };

  const saveSettings = async () => {
    const res = await fetch("/api/settings", {
      method: "POST",
      headers: authHeaders(),
      body: JSON.stringify({
        base_url: settings.base_url,
        model: settings.model,
        api_key: settings.api_key || undefined,
        read_only: settings.read_only,
      }),
    });
    if (res.ok) {
      const d = await res.json();
      setSettings((s) => ({ ...s, ...d, api_key: "" }));
      setSettingsOpen(false);
      setToast({ message: "Settings saved" });
    }
  };

  return (
    <>
      <div className="ember-shell">
        {/* Left Rail */}
        <aside className="ember-rail" aria-label="Navigation">
          <div className="ember-brand">
            <div
              className="ember-brand-left"
              onClick={() => {
                setResponseCode(null);
                setCurrentPrompt("");
              }}
              role="button"
              tabIndex={0}
            >
              <EmberLogo size={26} />
              <span className="ember-wordmark">ember</span>
            </div>
            <button
              type="button"
              className="ember-icon-btn"
              onClick={() => setTheme((t) => (t === "dark" ? "light" : "dark"))}
              title="Toggle theme"
              aria-label="Toggle theme"
            >
              {theme === "dark" ? <Sun size={15} /> : <Moon size={15} />}
            </button>
          </div>

          <div className="ember-rail-section">
            <div className="ember-rail-title">Sources</div>
            {sources.map((src) => (
              <button
                key={src.name}
                type="button"
                className={`ember-rail-item ${activeSource === src.name ? "ember-rail-item--active" : ""}`}
                onClick={() => setActiveSource(src.name)}
              >
                <span style={{ display: "flex", alignItems: "center", gap: 8 }}>
                  <Database size={14} /> {src.name}
                </span>
                <span className="ember-rail-item-sub">{src.engine}</span>
              </button>
            ))}
          </div>

          <div className="ember-rail-section">
            <div className="ember-rail-title">Pinned Views</div>
            {pinnedViews.length === 0 && (
              <div style={{ padding: "4px 8px", fontSize: 12, color: "var(--text-muted)" }}>
                Pin any answer to keep it live
              </div>
            )}
            {pinnedViews.map((v) => (
              <div key={v.id} className="ember-rail-item" style={{ paddingRight: 4 }}>
                <button
                  type="button"
                  style={{
                    background: "transparent",
                    border: "none",
                    color: "inherit",
                    font: "inherit",
                    textAlign: "left",
                    flex: 1,
                    cursor: "pointer",
                    overflow: "hidden",
                    textOverflow: "ellipsis",
                    whiteSpace: "nowrap",
                  }}
                  onClick={() => {
                    setActiveSource(v.source);
                    setCurrentPrompt(v.prompt);
                    setResponseCode(v.code);
                  }}
                >
                  {v.title}
                </button>
                <button
                  type="button"
                  className="ember-icon-btn"
                  aria-label="Delete pinned view"
                  onClick={async () => {
                    await fetch(`/api/views/${encodeURIComponent(v.id)}`, {
                      method: "DELETE",
                      headers: authHeaders(),
                    });
                    setPinnedViews((prev) => prev.filter((x) => x.id !== v.id));
                  }}
                >
                  <Trash2 size={12} />
                </button>
              </div>
            ))}
          </div>

          {history.length > 0 && (
            <div className="ember-rail-section">
              <div className="ember-rail-title">Recent</div>
              {history.slice(0, 6).map((h) => (
                <button
                  key={h.id}
                  type="button"
                  className="ember-rail-item"
                  onClick={() => {
                    setActiveSource(h.source);
                    setCurrentPrompt(h.prompt);
                    setResponseCode(h.code);
                  }}
                >
                  <span style={{ overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>
                    {h.prompt}
                  </span>
                </button>
              ))}
            </div>
          )}

          <div className="ember-rail-footer">
            <button type="button" className="ember-rail-item" onClick={() => setPaletteOpen(true)}>
              <span style={{ display: "flex", alignItems: "center", gap: 8 }}>
                <Command size={14} /> Command palette
              </span>
              <span className="ember-rail-item-sub">⌘K</span>
            </button>
            <button type="button" className="ember-rail-item" onClick={() => setSettingsOpen(true)}>
              <span style={{ display: "flex", alignItems: "center", gap: 8 }}>
                <Settings size={14} /> Settings
              </span>
            </button>
          </div>
        </aside>

        {/* Main Canvas */}
        <main className="ember-main">
          <header className="ember-topbar">
            <div className="ember-topbar-left">
              <span style={{ color: "var(--text-muted)" }}>Source:</span>
              <strong>{activeSource || "none"}</strong>
              {currentPrompt && (
                <>
                  <span style={{ color: "var(--border)" }}>/</span>
                  <span style={{ color: "var(--text-muted)" }}>{currentPrompt}</span>
                </>
              )}
            </div>
            {responseCode !== null && (
              <div className="ember-topbar-actions">
                <button type="button" className="ember-btn-secondary" onClick={handlePin}>
                  <Bookmark size={13} /> Pin
                </button>
                <button
                  type="button"
                  className="ember-btn-secondary"
                  onClick={() => currentPrompt && runPrompt(currentPrompt)}
                >
                  <RefreshCw size={13} /> Refresh
                </button>
                <button type="button" className="ember-btn-secondary" onClick={handleCopyOpenUI}>
                  <Copy size={13} /> Copy OpenUI
                </button>
                <button
                  type="button"
                  className="ember-btn-secondary"
                  onClick={() => runPrompt("Open in an editable table")}
                >
                  <Pencil size={13} /> Edit data
                </button>
              </div>
            )}
          </header>

          <div className="ember-canvas">
            {responseCode === null ? (
              <div className="ember-empty">
                <div style={{ display: "inline-flex" }}>
                  <EmberLogo size={48} />
                </div>
                <h1>Talk to {activeSource || "your data"}.</h1>
                <p>Get the right screen — chart, KPI, table, or editable grid.</p>
                <div className="ember-chips">
                  {chips.map((c) => (
                    <button
                      key={c.label}
                      type="button"
                      className="ember-chip"
                      onClick={() => runPrompt(c.prompt)}
                    >
                      <Sparkles size={14} color="#FF5A1F" />
                      {c.label}
                    </button>
                  ))}
                </div>
              </div>
            ) : (
              <div className="ember-canvas-inner">
                {statusNote && (
                  <div style={{ fontSize: 13, color: "var(--text-muted)", marginBottom: 12 }}>
                    {statusNote}
                  </div>
                )}
                {isStreaming && !responseCode && <div className="ember-skeleton" />}
                <ErrorBoundary onRegenerate={() => currentPrompt && runPrompt(currentPrompt)}>
                  <Suspense fallback={<div className="ember-skeleton" />}>
                    <ResultRenderer
                      theme={theme}
                      response={responseCode}
                      isStreaming={isStreaming}
                      toolProvider={toolProvider}
                    />
                  </Suspense>
                </ErrorBoundary>
              </div>
            )}
          </div>

          {/* Pending Edit Bar */}
          {pendingEdits && (
            <div className="ember-pending-bar" role="region" aria-label="Pending edits">
              <span>
                <strong>{pendingEdits.changes.length}</strong> change
                {pendingEdits.changes.length === 1 ? "" : "s"} pending
              </span>
              <button type="button" className="ember-btn-primary" onClick={handleReviewPending}>
                Review &amp; Apply
              </button>
              <button
                type="button"
                className="ember-btn-secondary"
                onClick={() => setPendingEdits(null)}
              >
                Discard
              </button>
            </div>
          )}

          {/* Bottom Prompt Bar */}
          <div className="ember-prompt-dock">
            <form
              className="ember-prompt-form"
              onSubmit={(e) => {
                e.preventDefault();
                void runPrompt(prompt);
              }}
            >
              <input
                ref={promptRef}
                className="ember-prompt-input"
                placeholder={`Ask ${activeSource || "database"} anything… (press / to focus)`}
                value={prompt}
                onChange={(e) => setPrompt(e.target.value)}
                disabled={isStreaming}
              />
              <button
                type="submit"
                className="ember-btn-primary"
                disabled={isStreaming || !prompt.trim()}
              >
                <Send size={14} /> Run
              </button>
            </form>
          </div>
        </main>
      </div>

      {/* ConfirmChange Sheet */}
      {confirmSheet && (
        <div className="ember-backdrop" onClick={() => setConfirmSheet(null)}>
          <div className="ember-sheet" onClick={(e) => e.stopPropagation()} role="dialog" aria-modal="true">
            <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 12 }}>
              <h2 style={{ margin: 0, fontSize: 18 }}>
                Confirm {confirmSheet.affectedCount} Change{confirmSheet.affectedCount === 1 ? "" : "s"}
              </h2>
              <button type="button" className="ember-icon-btn" onClick={() => setConfirmSheet(null)}>
                <X size={16} />
              </button>
            </div>
            <div style={{ display: "flex", flexDirection: "column", gap: 12 }}>
              {confirmSheet.previews.map((p, idx) => (
                <div key={idx} className="ember-confirm-card">
                  <div className="ember-confirm-head">
                    <span className="ember-op-pill">{String(p.change?.op || "").toUpperCase()}</span>
                    <strong>{p.change?.target}</strong>
                    <span style={{ color: "var(--text-muted)", fontSize: 12 }}>
                      {p.affected_count} row(s)
                    </span>
                  </div>
                  <div className="ember-diff-grid">
                    <div className="ember-diff-pane">
                      <div className="ember-diff-label">Before</div>
                      <pre style={{ margin: 0 }}>{JSON.stringify(p.before || [], null, 2)}</pre>
                    </div>
                    <div className="ember-diff-pane">
                      <div className="ember-diff-label">After</div>
                      <pre style={{ margin: 0 }}>{JSON.stringify(p.after || [], null, 2)}</pre>
                    </div>
                  </div>
                </div>
              ))}
            </div>
            <div style={{ display: "flex", justifyContent: "flex-end", gap: 10, marginTop: 16 }}>
              <button type="button" className="ember-btn-secondary" onClick={() => setConfirmSheet(null)}>
                Cancel
              </button>
              <button type="button" className="ember-btn-primary" onClick={handleApplySheet}>
                <Check size={14} /> Apply
              </button>
            </div>
          </div>
        </div>
      )}

      {/* Settings Drawer */}
      {settingsOpen && (
        <div className="ember-backdrop" onClick={() => setSettingsOpen(false)}>
          <div className="ember-drawer" onClick={(e) => e.stopPropagation()} role="dialog" aria-modal="true">
            <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center" }}>
              <h2 style={{ margin: 0, fontSize: 18 }}>Settings</h2>
              <button type="button" className="ember-icon-btn" onClick={() => setSettingsOpen(false)}>
                <X size={16} />
              </button>
            </div>
            <div className="ember-field">
              <label>LLM Base URL</label>
              <input
                value={settings.base_url}
                onChange={(e) => setSettings({ ...settings, base_url: e.target.value })}
              />
            </div>
            <div className="ember-field">
              <label>Model</label>
              <input
                value={settings.model}
                onChange={(e) => setSettings({ ...settings, model: e.target.value })}
              />
            </div>
            <div className="ember-field">
              <label>API Key {settings.has_key ? "(configured)" : "(optional for demo)"}</label>
              <input
                type="password"
                placeholder="sk-..."
                value={settings.api_key}
                onChange={(e) => setSettings({ ...settings, api_key: e.target.value })}
              />
            </div>
            <label style={{ display: "flex", alignItems: "center", gap: 8, fontSize: 13 }}>
              <input
                type="checkbox"
                checked={settings.read_only}
                onChange={(e) => setSettings({ ...settings, read_only: e.target.checked })}
              />
              Global Read-Only Mode (disables Apply)
            </label>
            <button type="button" className="ember-btn-primary" onClick={saveSettings}>
              Save Settings
            </button>
          </div>
        </div>
      )}

      {/* Command Palette (Cmd+K) */}
      {paletteOpen && (
        <div className="ember-backdrop" onClick={() => setPaletteOpen(false)}>
          <div className="ember-sheet" onClick={(e) => e.stopPropagation()} role="dialog" aria-modal="true">
            <input
              autoFocus
              className="ember-prompt-input"
              style={{ width: "100%", padding: "8px 4px", fontSize: 15, borderBottom: "1px solid var(--border)", marginBottom: 10 }}
              placeholder="Jump to chip, pinned view, or action…"
              value={paletteQuery}
              onChange={(e) => setPaletteQuery(e.target.value)}
            />
            <div style={{ display: "flex", flexDirection: "column", gap: 4 }}>
              {chips
                .filter((c) => c.label.toLowerCase().includes(paletteQuery.toLowerCase()))
                .map((c) => (
                  <button
                    key={c.label}
                    type="button"
                    className="ember-rail-item"
                    onClick={() => {
                      setPaletteOpen(false);
                      void runPrompt(c.prompt);
                    }}
                  >
                    <span>{c.label}</span>
                    <span className="ember-rail-item-sub">Run</span>
                  </button>
                ))}
              {pinnedViews
                .filter((v) => v.title.toLowerCase().includes(paletteQuery.toLowerCase()))
                .map((v) => (
                  <button
                    key={v.id}
                    type="button"
                    className="ember-rail-item"
                    onClick={() => {
                      setPaletteOpen(false);
                      setActiveSource(v.source);
                      setCurrentPrompt(v.prompt);
                      setResponseCode(v.code);
                    }}
                  >
                    <span>{v.title}</span>
                    <span className="ember-rail-item-sub">Pinned</span>
                  </button>
                ))}
            </div>
          </div>
        </div>
      )}

      {/* Toast with Undo */}
      {toast && (
        <div className="ember-toast" role="status">
          <span>{toast.message}</span>
          {toast.undoChanges && toast.undoChanges.length > 0 && (
            <button type="button" className="ember-btn-secondary" onClick={handleUndo}>
              <Undo2 size={13} /> Undo
            </button>
          )}
          <button type="button" className="ember-icon-btn" onClick={() => setToast(null)}>
            <X size={13} />
          </button>
        </div>
      )}
    </>
  );
}
