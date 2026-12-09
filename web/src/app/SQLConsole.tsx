import React, { useState } from "react";
import { BarChart3, Download, History, Play } from "lucide-react";
import type { ChartDataset } from "./types";

interface Props {
  source: string;
  authHeaders: () => Record<string, string>;
  onChartThis: (dataset: ChartDataset) => void;
}

type QueryResult = {
  columns: string[];
  rows: Array<Array<string | number | boolean | null>>;
  truncated: boolean;
  elapsed_ms: number;
};

const HISTORY_KEY = "ember_sql_history_v1";

export function SQLConsole({ source, authHeaders, onChartThis }: Props) {
  const [sql, setSql] = useState("SELECT * FROM customers LIMIT 25;");
  const [result, setResult] = useState<QueryResult | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [history, setHistory] = useState<string[]>(() => {
    try {
      return JSON.parse(localStorage.getItem(HISTORY_KEY) || "[]");
    } catch {
      return [];
    }
  });

  const runQuery = async () => {
    const q = sql.trim();
    if (!q || !source) return;
    setLoading(true);
    setError(null);
    try {
      const res = await fetch("/api/tools/query", {
        method: "POST",
        headers: authHeaders(),
        body: JSON.stringify({ source, statement: q }),
      });
      const json = await res.json();
      if (!res.ok) throw new Error(json.error || `HTTP ${res.status}`);
      setResult(json);

      const nextHist = [q, ...history.filter((h) => h !== q)].slice(0, 20);
      setHistory(nextHist);
      localStorage.setItem(HISTORY_KEY, JSON.stringify(nextHist));
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setLoading(false);
    }
  };

  const exportCSV = () => {
    if (!result) return;
    const esc = (v: unknown) => {
      const s = v === null || v === undefined ? "" : String(v);
      return /[",\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s;
    };
    const lines = [
      result.columns.map(esc).join(","),
      ...result.rows.map((r) => r.map(esc).join(",")),
    ];
    downloadFile(`ember-${source}.csv`, lines.join("\n"), "text/csv");
  };

  const exportJSON = () => {
    if (!result) return;
    const objs = result.rows.map((r) => {
      const o: Record<string, unknown> = {};
      result.columns.forEach((c, i) => {
        o[c] = r[i];
      });
      return o;
    });
    downloadFile(`ember-${source}.json`, JSON.stringify(objs, null, 2), "application/json");
  };

  return (
    <div className="ember-studio-view">
      <div className="ember-studio-toolbar">
        <div className="ember-studio-title-group">
          <h2 className="ember-studio-h2">SQL Console · {source}</h2>
          <span className="ember-pill">Read-only · 1,000 row cap · 10s timeout</span>
        </div>
        <div className="ember-studio-controls">
          {result && (
            <>
              <button type="button" className="ember-btn-secondary" onClick={exportCSV}>
                <Download size={13} /> CSV
              </button>
              <button type="button" className="ember-btn-secondary" onClick={exportJSON}>
                <Download size={13} /> JSON
              </button>
              <button
                type="button"
                className="ember-btn-secondary"
                onClick={() =>
                  onChartThis({
                    title: "SQL query chart",
                    source,
                    columns: result.columns,
                    rows: result.rows,
                    sql,
                  })
                }
              >
                <BarChart3 size={13} /> Chart this
              </button>
            </>
          )}
          <button type="button" className="ember-btn-primary" onClick={runQuery} disabled={loading}>
            <Play size={13} /> Run (⌘↵)
          </button>
        </div>
      </div>

      <div className="ember-sql-editor-wrap">
        <textarea
          aria-label="Read-only SQL editor"
          className="ember-sql-textarea"
          value={sql}
          onChange={(e) => setSql(e.target.value)}
          onKeyDown={(e) => {
            if ((e.metaKey || e.ctrlKey) && e.key === "Enter") {
              e.preventDefault();
              void runQuery();
            }
          }}
          rows={5}
        />
      </div>

      {history.length > 0 && (
        <div className="ember-sql-history">
          <span className="ember-muted" style={{ display: "inline-flex", alignItems: "center", gap: 4 }}>
            <History size={12} /> History:
          </span>
          {history.slice(0, 5).map((h, i) => (
            <button key={i} type="button" className="ember-chip" onClick={() => setSql(h)}>
              <code style={{ fontFamily: "var(--font-mono)", fontSize: 11 }}>
                {h.length > 42 ? h.slice(0, 42) + "…" : h}
              </code>
            </button>
          ))}
        </div>
      )}

      {error && (
        <div className="ember-error-card" role="alert">
          <div className="ember-error-title">Query rejected</div>
          <p className="ember-error-msg">{error}</p>
        </div>
      )}

      {loading && <div className="ember-skeleton" />}

      {!loading && result && (
        <div className="ember-editable-wrap">
          <div className="ember-editable-header">
            <span className="ember-muted">
              {result.rows.length} rows · {result.elapsed_ms}ms
              {result.truncated ? " · truncated at 1,000 rows" : ""}
            </span>
          </div>
          <div className="ember-table-scroll">
            <table className="ember-table">
              <thead>
                <tr>
                  {result.columns.map((c) => (
                    <th key={c}>{c}</th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {result.rows.length === 0 ? (
                  <tr>
                    <td colSpan={result.columns.length} style={{ textAlign: "center", padding: 24, color: "var(--text-muted)" }}>
                      Query returned 0 rows.
                    </td>
                  </tr>
                ) : (
                  result.rows.map((row, ri) => (
                    <tr key={ri}>
                      {row.map((cell, ci) => (
                        <td key={ci}>{cell === null || cell === undefined ? "—" : String(cell)}</td>
                      ))}
                    </tr>
                  ))
                )}
              </tbody>
            </table>
          </div>
        </div>
      )}
    </div>
  );
}

function downloadFile(filename: string, content: string, mime: string) {
  const blob = new Blob([content], { type: mime });
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = filename;
  a.click();
  URL.revokeObjectURL(url);
}
