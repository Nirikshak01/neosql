import React, { useCallback, useEffect, useState } from "react";
import {
  ArrowDown,
  ArrowUp,
  BarChart3,
  ChevronLeft,
  ChevronRight,
  ExternalLink,
  Filter,
  KeyRound,
  Lock,
  Plus,
  RefreshCw,
  Search,
  Trash2,
} from "lucide-react";
import type { PendingEditEvent } from "../library/bridge";
import type { ChartDataset, ChildRef, TableRowsResponse } from "./types";

interface Props {
  source: string;
  table: string;
  initialFilter?: { col: string; val: string } | null;
  authHeaders: () => Record<string, string>;
  onPendingEdits: (ev: PendingEditEvent | null) => void;
  onJumpToRow: (targetTable: string, col: string, val: string) => void;
  onChartThis: (dataset: ChartDataset) => void;
  refreshTick: number;
}

export function TableStudio({
  source,
  table,
  initialFilter,
  authHeaders,
  onPendingEdits,
  onJumpToRow,
  onChartThis,
  refreshTick,
}: Props) {
  const [data, setData] = useState<TableRowsResponse | null>(null);
  const [children, setChildren] = useState<ChildRef[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const [page, setPage] = useState(1);
  const [sortCol, setSortCol] = useState("");
  const [sortDir, setSortDir] = useState<"asc" | "desc">("asc");
  const [search, setSearch] = useState("");
  const [filterCol, setFilterCol] = useState("");
  const [filterVal, setFilterVal] = useState("");

  // Staging edits
  const [editedCells, setEditedCells] = useState<Record<string, string | number | boolean | null>>({});
  const [deletedRows, setDeletedRows] = useState<Set<number>>(new Set());
  const [addedRows, setAddedRows] = useState<Array<Array<string | number | boolean | null>>>([]);
  const [editingCell, setEditingCell] = useState<{ kind: "existing" | "added"; r: number; c: number } | null>(null);
  const [draftVal, setDraftVal] = useState("");
  const [selectedRowIdx, setSelectedRowIdx] = useState<number | null>(null);

  useEffect(() => {
    setPage(1);
    setSortCol("");
    setSortDir("asc");
    setSearch("");
    if (initialFilter) {
      setFilterCol(initialFilter.col);
      setFilterVal(initialFilter.val);
    } else {
      setFilterCol("");
      setFilterVal("");
    }
    setEditedCells({});
    setDeletedRows(new Set());
    setAddedRows([]);
    setSelectedRowIdx(null);
    onPendingEdits(null);
  }, [source, table, initialFilter, onPendingEdits]);

  const fetchRows = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const qs = new URLSearchParams({
        page: String(page),
        limit: "50",
        sort: sortCol,
        dir: sortDir,
        search,
        filter_col: filterCol,
        filter_val: filterVal,
      });
      const res = await fetch(
        `/api/sources/${encodeURIComponent(source)}/tables/${encodeURIComponent(table)}/rows?${qs.toString()}`,
        { headers: authHeaders() }
      );
      const json = await res.json();
      if (!res.ok) throw new Error(json.error || `HTTP ${res.status}`);
      setData(json);
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setLoading(false);
    }
  }, [source, table, page, sortCol, sortDir, search, filterCol, filterVal, authHeaders]);

  useEffect(() => {
    void fetchRows();
  }, [fetchRows, refreshTick]);

  // Fetch Referenced-by child tables
  useEffect(() => {
    let pkParam = "";
    if (selectedRowIdx !== null && data?.rows[selectedRowIdx] && data.primary_key.length > 0) {
      const pkIdx = data.columns.findIndex((c) => c.name === data.primary_key[0]);
      if (pkIdx >= 0) {
        pkParam = `?pk_val=${encodeURIComponent(String(data.rows[selectedRowIdx][pkIdx] ?? ""))}`;
      }
    }
    fetch(
      `/api/sources/${encodeURIComponent(source)}/tables/${encodeURIComponent(table)}/children${pkParam}`,
      { headers: authHeaders() }
    )
      .then((r) => r.json())
      .then((d) => setChildren(d.children || []))
      .catch(() => setChildren([]));
  }, [source, table, selectedRowIdx, data, authHeaders]);

  const emitPending = useCallback(
    (
      nextEdited: Record<string, string | number | boolean | null>,
      nextDeleted: Set<number>,
      nextAdded: Array<Array<string | number | boolean | null>>
    ) => {
      if (!data) return;
      const pk = data.primary_key[0] || "";
      const pkIdx = data.columns.findIndex((c) => c.name === pk);
      const changes: PendingEditEvent["changes"] = [];

      const rowUpdates = new Map<number, Record<string, unknown>>();
      for (const [k, val] of Object.entries(nextEdited)) {
        const [rStr, cStr] = k.split(":");
        const r = Number(rStr);
        const c = Number(cStr);
        if (nextDeleted.has(r)) continue;
        if (!rowUpdates.has(r)) rowUpdates.set(r, {});
        rowUpdates.get(r)![data.columns[c].name] = val;
      }
      for (const [r, values] of rowUpdates.entries()) {
        changes.push({
          op: "update",
          target: table,
          keys: { [pk]: data.rows[r]?.[pkIdx] },
          values,
          rowIndex: r,
        });
      }
      for (const r of nextDeleted) {
        changes.push({
          op: "delete",
          target: table,
          keys: { [pk]: data.rows[r]?.[pkIdx] },
          rowIndex: r,
        });
      }
      nextAdded.forEach((row, idx) => {
        const values: Record<string, unknown> = {};
        data.columns.forEach((col, c) => {
          const val = row[c];
          if (val !== "" && val !== null && val !== undefined) {
            values[col.name] = val;
          }
        });
        if (Object.keys(values).length > 0) {
          changes.push({
            op: "insert",
            target: table,
            values,
            rowIndex: idx,
          });
        }
      });

      onPendingEdits(
        changes.length > 0 ? { source, table, primaryKey: pk, changes } : null
      );
    },
    [data, onPendingEdits, source, table]
  );

  const commitCell = () => {
    if (!editingCell || !data) return;
    const { kind, r, c } = editingCell;
    const orig = kind === "existing" ? data.rows[r]?.[c] : addedRows[r]?.[c];
    let parsed: string | number | boolean | null = draftVal;
    if (typeof orig === "number" && draftVal !== "" && !Number.isNaN(Number(draftVal))) {
      parsed = Number(draftVal);
    }

    if (kind === "existing") {
      const nextEdited = { ...editedCells, [`${r}:${c}`]: parsed };
      setEditedCells(nextEdited);
      setEditingCell(null);
      emitPending(nextEdited, deletedRows, addedRows);
    } else {
      const nextAdded = addedRows.map((row, ri) =>
        ri === r ? row.map((cell, ci) => (ci === c ? parsed : cell)) : row
      );
      setAddedRows(nextAdded);
      setEditingCell(null);
      emitPending(editedCells, deletedRows, nextAdded);
    }
  };

  const handleAddRow = () => {
    if (!data || data.read_only) return;
    const blank = data.columns.map(() => "");
    const nextAdded = [...addedRows, blank];
    setAddedRows(nextAdded);
  };

  const toggleDelete = (r: number) => {
    if (!data || data.read_only) return;
    const nextDeleted = new Set(deletedRows);
    if (nextDeleted.has(r)) nextDeleted.delete(r);
    else nextDeleted.add(r);
    setDeletedRows(nextDeleted);
    emitPending(editedCells, nextDeleted, addedRows);
  };

  const toggleSort = (colName: string) => {
    if (sortCol === colName) {
      setSortDir((d) => (d === "asc" ? "desc" : "asc"));
    } else {
      setSortCol(colName);
      setSortDir("asc");
    }
    setPage(1);
  };

  if (loading && !data) {
    return <div className="ember-skeleton" aria-label="Loading table" />;
  }

  if (error) {
    return (
      <div className="ember-error-card" role="alert">
        <div className="ember-error-title">Could not load {table}</div>
        <p className="ember-error-msg">{error}</p>
        <button type="button" className="ember-btn-primary" onClick={() => void fetchRows()}>
          Retry
        </button>
      </div>
    );
  }

  if (!data) return null;

  return (
    <div className="ember-studio-view">
      {/* Toolbar */}
      <div className="ember-studio-toolbar">
        <div className="ember-studio-title-group">
          <h2 className="ember-studio-h2">{table}</h2>
          <span className="ember-pill">{data.total_rows.toLocaleString()} rows</span>
          {!data.has_primary_key && (
            <span className="ember-pill ember-pill--warn" title="Tables without a primary key cannot be edited">
              <Lock size={11} /> Read-only (no PK)
            </span>
          )}
          {data.has_primary_key && data.read_only && (
            <span className="ember-pill ember-pill--warn">
              <Lock size={11} /> Read-only
            </span>
          )}
        </div>

        <div className="ember-studio-controls">
          <div className="ember-input-icon">
            <Search size={13} />
            <input
              aria-label="Search rows"
              placeholder="Search table…"
              value={search}
              onChange={(e) => {
                setSearch(e.target.value);
                setPage(1);
              }}
            />
          </div>

          <div className="ember-filter-group">
            <Filter size={13} />
            <select
              aria-label="Filter column"
              value={filterCol}
              onChange={(e) => {
                setFilterCol(e.target.value);
                setPage(1);
              }}
            >
              <option value="">Column filter…</option>
              {data.columns.map((c) => (
                <option key={c.name} value={c.name}>
                  {c.name}
                </option>
              ))}
            </select>
            {filterCol && (
              <input
                aria-label="Filter value"
                placeholder="contains…"
                value={filterVal}
                onChange={(e) => {
                  setFilterVal(e.target.value);
                  setPage(1);
                }}
              />
            )}
          </div>

          <button
            type="button"
            className="ember-btn-secondary"
            onClick={() =>
              onChartThis({
                title: `${table} overview`,
                source,
                columns: data.columns.map((c) => c.name),
                rows: data.rows,
              })
            }
          >
            <BarChart3 size={13} /> Chart this
          </button>

          {!data.read_only && (
            <button type="button" className="ember-btn-secondary" onClick={handleAddRow}>
              <Plus size={13} /> Add row
            </button>
          )}

          <button
            type="button"
            className="ember-icon-btn"
            aria-label="Refresh table"
            onClick={() => void fetchRows()}
          >
            <RefreshCw size={14} />
          </button>
        </div>
      </div>

      {/* Data Grid */}
      <div className="ember-editable-wrap">
        <div className="ember-table-scroll">
          <table className="ember-table">
            <thead>
              <tr>
                {data.columns.map((col) => (
                  <th key={col.name}>
                    <button
                      type="button"
                      className="ember-th-sort"
                      onClick={() => toggleSort(col.name)}
                    >
                      <span className="ember-th-name">
                        {col.primary_key && <KeyRound size={11} color="#FF5A1F" />}
                        {col.name}
                      </span>
                      <span className="ember-th-type">
                        {col.type || "any"}
                        {col.foreign_key ? ` → ${col.foreign_key}` : ""}
                      </span>
                      {sortCol === col.name &&
                        (sortDir === "asc" ? <ArrowUp size={11} /> : <ArrowDown size={11} />)}
                    </button>
                  </th>
                ))}
                {!data.read_only && <th className="ember-col-actions">Actions</th>}
              </tr>
            </thead>
            <tbody>
              {addedRows.map((row, r) => (
                <tr key={`new-${r}`} className="ember-row-added">
                  {data.columns.map((col, c) => {
                    const isEditing = editingCell?.kind === "added" && editingCell.r === r && editingCell.c === c;
                    const val = row[c];
                    return (
                      <td
                        key={col.name}
                        onClick={() => {
                          setEditingCell({ kind: "added", r, c });
                          setDraftVal(val === null || val === undefined ? "" : String(val));
                        }}
                      >
                        {isEditing ? (
                          <input
                            className="ember-cell-input"
                            autoFocus
                            value={draftVal}
                            onChange={(e) => setDraftVal(e.target.value)}
                            onBlur={commitCell}
                            onKeyDown={(e) => {
                              if (e.key === "Enter") commitCell();
                              if (e.key === "Escape") setEditingCell(null);
                            }}
                          />
                        ) : (
                          <span className="ember-cell-placeholder">
                            {val === "" ? `+ ${col.name}` : String(val)}
                          </span>
                        )}
                      </td>
                    );
                  })}
                  <td className="ember-col-actions">
                    <button
                      type="button"
                      className="ember-icon-btn"
                      aria-label="Remove new row"
                      onClick={() => {
                        const next = addedRows.filter((_, idx) => idx !== r);
                        setAddedRows(next);
                        emitPending(editedCells, deletedRows, next);
                      }}
                    >
                      <Trash2 size={13} />
                    </button>
                  </td>
                </tr>
              ))}

              {data.rows.length === 0 && addedRows.length === 0 ? (
                <tr>
                  <td colSpan={data.columns.length + 1} style={{ textAlign: "center", padding: 32, color: "var(--text-muted)" }}>
                    No rows match your filter.
                  </td>
                </tr>
              ) : (
                data.rows.map((row, r) => {
                  const isDeleted = deletedRows.has(r);
                  const isSelected = selectedRowIdx === r;
                  return (
                    <tr
                      key={r}
                      className={`${isDeleted ? "ember-row-deleted" : ""} ${isSelected ? "ember-row-selected" : ""}`}
                      onClick={() => setSelectedRowIdx(r)}
                    >
                      {data.columns.map((col, c) => {
                        const editKey = `${r}:${c}`;
                        const isEdited = editKey in editedCells;
                        const val = isEdited ? editedCells[editKey] : row[c];
                        const isEditing =
                          editingCell?.kind === "existing" && editingCell.r === r && editingCell.c === c;
                        const fkTarget = col.foreign_key;

                        return (
                          <td
                            key={col.name}
                            className={isEdited ? "ember-cell-edited" : ""}
                            onDoubleClick={() => {
                              if (data.read_only || isDeleted) return;
                              setEditingCell({ kind: "existing", r, c });
                              setDraftVal(val === null || val === undefined ? "" : String(val));
                            }}
                            onClick={() => {
                              if (data.read_only || isDeleted || fkTarget) return;
                              setEditingCell({ kind: "existing", r, c });
                              setDraftVal(val === null || val === undefined ? "" : String(val));
                            }}
                          >
                            {isEditing ? (
                              <input
                                className="ember-cell-input"
                                autoFocus
                                value={draftVal}
                                onChange={(e) => setDraftVal(e.target.value)}
                                onBlur={commitCell}
                                onKeyDown={(e) => {
                                  if (e.key === "Enter") commitCell();
                                  if (e.key === "Escape") setEditingCell(null);
                                }}
                              />
                            ) : (
                              <div className="ember-cell-content">
                                <span>{val === null || val === undefined ? "—" : String(val)}</span>
                                {fkTarget && val !== null && val !== undefined && (
                                  <button
                                    type="button"
                                    className="ember-fk-link"
                                    title={`Open ${fkTarget} = ${String(val)}`}
                                    onClick={(e) => {
                                      e.stopPropagation();
                                      const [refTbl, refCol] = fkTarget.split(".");
                                      if (refTbl && refCol) {
                                        onJumpToRow(refTbl, refCol, String(val));
                                      }
                                    }}
                                  >
                                    <ExternalLink size={11} />
                                  </button>
                                )}
                              </div>
                            )}
                          </td>
                        );
                      })}
                      {!data.read_only && (
                        <td className="ember-col-actions">
                          <button
                            type="button"
                            className="ember-icon-btn"
                            title={isDeleted ? "Restore row" : "Delete row"}
                            aria-label={isDeleted ? "Restore row" : "Delete row"}
                            onClick={(e) => {
                              e.stopPropagation();
                              toggleDelete(r);
                            }}
                          >
                            <Trash2 size={13} />
                          </button>
                        </td>
                      )}
                    </tr>
                  );
                })
              )}
            </tbody>
          </table>
        </div>
      </div>

      {/* Pagination */}
      <div className="ember-pagination">
        <span className="ember-muted">
          Page {data.page} of {data.total_pages} · {data.total_rows.toLocaleString()} total
        </span>
        <div style={{ display: "flex", gap: 8 }}>
          <button
            type="button"
            className="ember-btn-secondary"
            disabled={page <= 1}
            onClick={() => setPage((p) => Math.max(1, p - 1))}
          >
            <ChevronLeft size={13} /> Prev
          </button>
          <button
            type="button"
            className="ember-btn-secondary"
            disabled={page >= data.total_pages}
            onClick={() => setPage((p) => Math.min(data.total_pages, p + 1))}
          >
            Next <ChevronRight size={13} />
          </button>
        </div>
      </div>

      {/* Referenced By Panel */}
      {children.length > 0 && (
        <div className="ember-ref-panel">
          <div className="ember-rail-title" style={{ padding: 0, marginBottom: 8 }}>
            Referenced by {selectedRowIdx !== null ? "(selected row)" : "(all rows)"}
          </div>
          <div className="ember-ref-list">
            {children.map((ch) => (
              <button
                key={`${ch.table}.${ch.column}`}
                type="button"
                className="ember-chip"
                onClick={() => {
                  let val = "";
                  if (selectedRowIdx !== null && data.rows[selectedRowIdx]) {
                    const idx = data.columns.findIndex((c) => c.name === ch.ref_column);
                    if (idx >= 0) val = String(data.rows[selectedRowIdx][idx] ?? "");
                  }
                  onJumpToRow(ch.table, ch.column, val);
                }}
              >
                <span>
                  {ch.table}.{ch.column}
                </span>
                <span className="ember-rail-item-sub">{ch.row_count}</span>
              </button>
            ))}
          </div>
        </div>
      )}
    </div>
  );
}
