import React, { Suspense, lazy, useCallback, useEffect, useRef, useState } from "react";
import {
  Bookmark,
  Check,
  Command,
  Copy,
  Database,
  GitFork,
  Moon,
  RefreshCw,
  Send,
  Settings,
  Sparkles,
  Sun,
  Table2,
  Terminal,
  Trash2,
  Undo2,
  X,
} from "lucide-react";
import { emberBridge, type PendingEditEvent } from "../library/bridge";
import { ChartPanel } from "./ChartPanel";
import { ErrorBoundary } from "./ErrorBoundary";
import { SQLConsole } from "./SQLConsole";
import { TableStudio } from "./TableStudio";
import type { ChartDataset, PinnedView, SchemaInfo, SourceSummary } from "./types";

const ResultRenderer = lazy(() => import("./ResultRenderer"));
const ERDiagram = lazy(() => import("./ERDiagram"));

type StudioTab = "table" | "relations" | "sql" | "chart" | "ai";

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
  const [schema, setSchema] = useState<SchemaInfo | null>(null);
  const [schemaLoading, setSchemaLoading] = useState(false);

  const [tab, setTab] = useState<StudioTab>("table");
  const [activeTable, setActiveTable] = useState<string>("");
  const [tableFilter, setTableFilter] = useState<{ col: string; val: string } | null>(null);
  const [refreshTick, setRefreshTick] = useState(0);

  const [pinnedViews, setPinnedViews] = useState<PinnedView[]>([]);
  const [chartDataset, setChartDataset] = useState<ChartDataset | null>(null);

  // AI state (optional)
  const [prompt, setPrompt] = useState("");
  const [currentPrompt, setCurrentPrompt] = useState("");
  const [responseCode, setResponseCode] = useState<string | null>(null);
  const [isStreaming, setIsStreaming] = useState(false);
  const [statusNote, setStatusNote] = useState<string | null>(null);

  // Pending edits & confirm sheet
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
    ai_enabled: false,
    offline_demo: false,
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

  const loadSchema = useCallback(
    async (src: string) => {
      if (!src) return;
      setSchemaLoading(true);
      try {
        const res = await fetch(`/api/sources/${encodeURIComponent(src)}/schema`, {
          headers: authHeaders(),
        });
        if (!res.ok) throw new Error("Failed to load schema");
        const s: SchemaInfo = await res.json();
        setSchema(s);
        if (s.tables.length > 0) {
          setActiveTable((prev) =>
            s.tables.some((t) => t.name === prev) ? prev : s.tables[0].name
          );
        } else {
          setActiveTable("");
        }
      } catch {
        setSchema(null);
      } finally {
        setSchemaLoading(false);
      }
    },
    [authHeaders]
  );

  useEffect(() => {
    if (activeSource) void loadSchema(activeSource);
  }, [activeSource, loadSchema]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        setPaletteOpen((v) => !v);
      } else if (
        e.key === "/" &&
        document.activeElement?.tagName !== "INPUT" &&
        document.activeElement?.tagName !== "TEXTAREA"
      ) {
        if (settings.ai_enabled || settings.offline_demo) {
          e.preventDefault();
          promptRef.current?.focus();
        }
      } else if (e.key === "Escape") {
        setPaletteOpen(false);
        setSettingsOpen(false);
        setConfirmSheet(null);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [settings.ai_enabled, settings.offline_demo]);

  const runPrompt = useCallback(
    async (text: string) => {
      const q = text.trim();
      if (!q || !activeSource) return;
      setTab("ai");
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
            } catch {}
          }
        }
      } catch (err) {
        setStatusNote(err instanceof Error ? err.message : String(err));
      } finally {
        setIsStreaming(false);
      }
    },
    [activeSource, authHeaders]
  );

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
      setRefreshTick((t) => t + 1);
      void loadSchema(activeSource);
    };
    emberBridge.onCancelChange = () => setConfirmSheet(null);
  }, [activeSource, authHeaders, loadSchema]);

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
    setRefreshTick((t) => t + 1);
    void loadSchema(activeSource);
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
      setRefreshTick((t) => t + 1);
      void loadSchema(activeSource);
    }
  };

  const handlePinView = async (title: string, code: string, promptLabel = title) => {
    const res = await fetch("/api/views", {
      method: "POST",
      headers: authHeaders(),
      body: JSON.stringify({
        title: title.slice(0, 48),
        source: activeSource,
        prompt: promptLabel,
        code,
      }),
    });
    if (res.ok) {
      const saved = await res.json();
      setPinnedViews((prev) => [saved, ...prev.filter((v) => v.id !== saved.id)]);
      setToast({ message: "Pinned to dashboards" });
    }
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

  const aiAvailable = settings.ai_enabled || settings.offline_demo;

  return (
    <>
      <div className="ember-shell">
        {/* Left Studio Rail: Source -> Tables tree + Pinned Dashboards */}
        <aside className="ember-rail" aria-label="Database Explorer">
          <div className="ember-brand">
            <div className="ember-brand-left">
              <EmberLogo size={24} />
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
              <div key={src.name}>
                <button
                  type="button"
                  className={`ember-rail-item ${activeSource === src.name ? "ember-rail-item--active" : ""}`}
                  style={{ width: "100%" }}
                  onClick={() => setActiveSource(src.name)}
                >
                  <span style={{ display: "flex", alignItems: "center", gap: 8 }}>
                    <Database size={14} /> {src.name}
                  </span>
                  <span className="ember-rail-item-sub">{src.engine}</span>
                </button>

                {activeSource === src.name && schema && (
                  <div className="ember-tree-children">
                    {schema.tables.map((t) => (
                      <button
                        key={t.name}
                        type="button"
                        className={`ember-tree-table ${
                          tab === "table" && activeTable === t.name ? "ember-tree-table--active" : ""
                        }`}
                        onClick={() => {
                          setActiveTable(t.name);
                          setTableFilter(null);
                          setTab("table");
                        }}
                      >
                        <span style={{ display: "flex", alignItems: "center", gap: 6, overflow: "hidden" }}>
                          <Table2 size={12} />
                          <span style={{ overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>
                            {t.name}
                          </span>
                        </span>
                        <span className="ember-rail-item-sub">{t.row_count.toLocaleString()}</span>
                      </button>
                    ))}
                  </div>
                )}
              </div>
            ))}
          </div>

          <div className="ember-rail-section">
            <div className="ember-rail-title">Dashboards</div>
            {pinnedViews.length === 0 && (
              <div style={{ padding: "4px 8px", fontSize: 12, color: "var(--text-muted)" }}>
                Pin any chart or AI view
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
                    setTab("ai");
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

          <div className="ember-rail-footer">
            <button type="button" className="ember-rail-item" onClick={() => setPaletteOpen(true)}>
              <span style={{ display: "flex", alignItems: "center", gap: 8 }}>
                <Command size={14} /> Quick jump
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

        {/* Main Studio Workspace */}
        <main className="ember-main">
          <header className="ember-topbar">
            <div className="ember-tabs" role="tablist">
              <button
                type="button"
                role="tab"
                aria-selected={tab === "table"}
                className={`ember-tab ${tab === "table" ? "ember-tab--active" : ""}`}
                onClick={() => setTab("table")}
              >
                <Table2 size={14} /> Table
              </button>
              <button
                type="button"
                role="tab"
                aria-selected={tab === "relations"}
                className={`ember-tab ${tab === "relations" ? "ember-tab--active" : ""}`}
                onClick={() => setTab("relations")}
              >
                <GitFork size={14} /> Relations
              </button>
              <button
                type="button"
                role="tab"
                aria-selected={tab === "sql"}
                className={`ember-tab ${tab === "sql" ? "ember-tab--active" : ""}`}
                onClick={() => setTab("sql")}
              >
                <Terminal size={14} /> SQL
              </button>
              {chartDataset && (
                <button
                  type="button"
                  role="tab"
                  aria-selected={tab === "chart"}
                  className={`ember-tab ${tab === "chart" ? "ember-tab--active" : ""}`}
                  onClick={() => setTab("chart")}
                >
                  Chart
                </button>
              )}
              {responseCode !== null && (
                <button
                  type="button"
                  role="tab"
                  aria-selected={tab === "ai"}
                  className={`ember-tab ${tab === "ai" ? "ember-tab--active" : ""}`}
                  onClick={() => setTab("ai")}
                >
                  <Sparkles size={14} /> AI View
                </button>
              )}
            </div>

            <div className="ember-topbar-actions">
              {tab === "ai" && responseCode && (
                <>
                  <button
                    type="button"
                    className="ember-btn-secondary"
                    onClick={() => void handlePinView(currentPrompt || "AI View", responseCode)}
                  >
                    <Bookmark size={13} /> Pin
                  </button>
                  <button
                    type="button"
                    className="ember-btn-secondary"
                    onClick={() => currentPrompt && void runPrompt(currentPrompt)}
                  >
                    <RefreshCw size={13} /> Refresh
                  </button>
                  <button
                    type="button"
                    className="ember-btn-secondary"
                    onClick={() => {
                      void navigator.clipboard.writeText(responseCode);
                      setToast({ message: "Copied OpenUI Lang" });
                    }}
                  >
                    <Copy size={13} /> Copy OpenUI
                  </button>
                </>
              )}
            </div>
          </header>

          <div className="ember-canvas">
            <div className="ember-canvas-inner">
              {tab === "table" && activeSource && activeTable && (
                <TableStudio
                  source={activeSource}
                  table={activeTable}
                  initialFilter={tableFilter}
                  authHeaders={authHeaders}
                  onPendingEdits={setPendingEdits}
                  onJumpToRow={(targetTable, col, val) => {
                    setActiveTable(targetTable);
                    setTableFilter(val ? { col, val } : null);
                    setTab("table");
                  }}
                  onChartThis={(ds) => {
                    setChartDataset(ds);
                    setTab("chart");
                  }}
                  refreshTick={refreshTick}
                />
              )}

              {tab === "table" && !activeTable && !schemaLoading && (
                <div className="ember-empty">
                  <h1>{activeSource || "No source"}</h1>
                  <p>Select a table from the left sidebar or open the SQL tab.</p>
                </div>
              )}

              {tab === "relations" && (
                <Suspense fallback={<div className="ember-skeleton" />}>
                  <ERDiagram
                    schema={schema}
                    loading={schemaLoading}
                    onSelectTable={(t) => {
                      setActiveTable(t);
                      setTableFilter(null);
                      setTab("table");
                    }}
                  />
                </Suspense>
              )}

              {tab === "sql" && activeSource && (
                <SQLConsole
                  source={activeSource}
                  authHeaders={authHeaders}
                  onChartThis={(ds) => {
                    setChartDataset(ds);
                    setTab("chart");
                  }}
                />
              )}

              {tab === "chart" && chartDataset && (
                <ChartPanel
                  dataset={chartDataset}
                  onPin={(title, code) => void handlePinView(title, code, title)}
                />
              )}

              {tab === "ai" && responseCode !== null && (
                <div>
                  {statusNote && (
                    <div style={{ fontSize: 13, color: "var(--text-muted)", marginBottom: 12 }}>
                      {statusNote}
                    </div>
                  )}
                  {isStreaming && !responseCode && <div className="ember-skeleton" />}
                  <ErrorBoundary onRegenerate={() => currentPrompt && void runPrompt(currentPrompt)}>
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

          {/* Optional AI Prompt Bar OR 1-line hint */}
          <div className="ember-prompt-dock">
            {aiAvailable ? (
              <form
                className="ember-prompt-form"
                onSubmit={(e) => {
                  e.preventDefault();
                  void runPrompt(prompt);
                }}
              >
                {settings.offline_demo && !settings.ai_enabled && (
                  <span className="ember-pill ember-pill--warn">Offline Demo</span>
                )}
                <input
                  ref={promptRef}
                  className="ember-prompt-input"
                  placeholder={`Ask ${activeSource || "database"} with AI… (/ to focus)`}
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
            ) : (
              <div className="ember-ai-hint">
                <span>
                  AI prompt bar off — set <code>EMBER_API_KEY</code>, <code>EMBER_BASE_URL</code> &amp;{" "}
                  <code>EMBER_MODEL</code> (or configure in Settings) to enable natural-language UI.
                </span>
                <button type="button" className="ember-btn-secondary" onClick={() => setSettingsOpen(true)}>
                  Configure AI
                </button>
              </div>
            )}
          </div>
        </main>
      </div>

      {/* ConfirmChange Diff Sheet */}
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
              <label>API Key {settings.has_key ? "(configured)" : "(optional)"}</label>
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
              style={{
                width: "100%",
                padding: "8px 4px",
                fontSize: 15,
                borderBottom: "1px solid var(--border)",
                marginBottom: 10,
              }}
              placeholder="Jump to table, tab, or pinned dashboard…"
              value={paletteQuery}
              onChange={(e) => setPaletteQuery(e.target.value)}
            />
            <div style={{ display: "flex", flexDirection: "column", gap: 4 }}>
              {(schema?.tables || [])
                .filter((t) => t.name.toLowerCase().includes(paletteQuery.toLowerCase()))
                .map((t) => (
                  <button
                    key={t.name}
                    type="button"
                    className="ember-rail-item"
                    onClick={() => {
                      setPaletteOpen(false);
                      setActiveTable(t.name);
                      setTableFilter(null);
                      setTab("table");
                    }}
                  >
                    <span>Table: {t.name}</span>
                    <span className="ember-rail-item-sub">{t.row_count} rows</span>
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
                      setTab("ai");
                    }}
                  >
                    <span>Dashboard: {v.title}</span>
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
