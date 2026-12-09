import React, { useState } from "react";
import { defineComponent } from "@openuidev/react-lang";
import { z } from "zod";
import { ChevronDown, ChevronRight, Database, Lock, Plus, Trash2, Check, X } from "lucide-react";
import { emberBridge, type PendingEditEvent } from "./bridge";

const StatItemSchema = z.object({
  label: z.string(),
  value: z.string(),
  delta: z.string().optional(),
  highlight: z.boolean().optional(),
});

export const StatRow = defineComponent({
  name: "StatRow",
  description: "Horizontal row of KPI stat cards. Set highlight=true on at most one key metric.",
  props: z.object({
    items: z.array(StatItemSchema),
  }),
  component: ({ props }) => (
    <div className="ember-stat-row">
      {props.items.map((item, idx) => (
        <div
          key={idx}
          className={`ember-stat-card ${item.highlight ? "ember-stat-card--highlight" : ""}`}
        >
          <div className="ember-stat-label">{item.label}</div>
          <div className="ember-stat-value">{item.value}</div>
          {item.delta && <div className="ember-stat-delta">{item.delta}</div>}
        </div>
      ))}
    </div>
  ),
});

export const SourceBadge = defineComponent({
  name: "SourceBadge",
  description: "Shows the connected data source name, engine type, and read-only status.",
  props: z.object({
    source: z.string(),
    engine: z.string(),
    readOnly: z.boolean().optional(),
  }),
  component: ({ props }) => (
    <div className="ember-source-badge">
      <Database size={13} />
      <span className="ember-source-name">{props.source}</span>
      <span className="ember-source-engine">{props.engine}</span>
      {props.readOnly && (
        <span className="ember-source-ro" title="Read-only">
          <Lock size={11} /> RO
        </span>
      )}
    </div>
  ),
});

export const QueryDetails = defineComponent({
  name: "QueryDetails",
  description: "Collapsed 'How I got this' block showing the executed query, source, row count, and timing.",
  props: z.object({
    source: z.string(),
    query: z.string(),
    elapsedMs: z.number(),
    rowCount: z.number(),
    truncated: z.boolean().optional(),
  }),
  component: ({ props }) => {
    const [open, setOpen] = useState(false);
    return (
      <div className="ember-query-details">
        <button
          type="button"
          className="ember-query-details-toggle"
          onClick={() => setOpen((o) => !o)}
          aria-expanded={open}
        >
          {open ? <ChevronDown size={14} /> : <ChevronRight size={14} />}
          <span>How I got this</span>
          <span className="ember-query-meta">
            {props.source} · {props.rowCount} rows · {props.elapsedMs}ms
            {props.truncated ? " · truncated at 1000" : ""}
          </span>
        </button>
        {open && (
          <pre className="ember-query-sql">
            <code>{props.query}</code>
          </pre>
        )}
      </div>
    );
  },
});

const CellValue = z.union([z.string(), z.number(), z.boolean(), z.null()]);

export const EditableTable = defineComponent({
  name: "EditableTable",
  description:
    "Inline-editable data grid supporting cell edits, adding rows, and deleting rows. Emits pending changes for human confirmation.",
  props: z.object({
    title: z.string(),
    source: z.string(),
    table: z.string(),
    primaryKey: z.string(),
    columns: z.array(z.string()),
    rows: z.array(z.array(CellValue)),
  }),
  component: ({ props }) => {
    const [rows, setRows] = useState<Array<Array<string | number | boolean | null>>>(
      () => props.rows.map((r) => [...r])
    );
    const [editedCells, setEditedCells] = useState<Record<string, unknown>>({});
    const [deletedRows, setDeletedRows] = useState<Set<number>>(new Set());
    const [addedRows, setAddedRows] = useState<Set<number>>(new Set());
    const [editingCell, setEditingCell] = useState<{ r: number; c: number } | null>(null);
    const [draftVal, setDraftVal] = useState<string>("");

    const pkIdx = Math.max(0, props.columns.indexOf(props.primaryKey));

    const emitChanges = (
      nextRows: Array<Array<string | number | boolean | null>>,
      nextEdited: Record<string, unknown>,
      nextDeleted: Set<number>,
      nextAdded: Set<number>
    ) => {
      const changes: PendingEditEvent["changes"] = [];
      // Updates per modified existing row
      const rowUpdates = new Map<number, Record<string, unknown>>();
      for (const [key, val] of Object.entries(nextEdited)) {
        const [rStr, cStr] = key.split(":");
        const r = Number(rStr);
        const c = Number(cStr);
        if (nextDeleted.has(r) || nextAdded.has(r)) continue;
        if (!rowUpdates.has(r)) rowUpdates.set(r, {});
        rowUpdates.get(r)![props.columns[c]] = val;
      }
      for (const [r, values] of rowUpdates.entries()) {
        changes.push({
          op: "update",
          target: props.table,
          keys: { [props.primaryKey]: props.rows[r]?.[pkIdx] },
          values,
          rowIndex: r,
        });
      }
      for (const r of nextDeleted) {
        if (nextAdded.has(r)) continue;
        changes.push({
          op: "delete",
          target: props.table,
          keys: { [props.primaryKey]: props.rows[r]?.[pkIdx] },
          rowIndex: r,
        });
      }
      for (const r of nextAdded) {
        if (nextDeleted.has(r)) continue;
        const values: Record<string, unknown> = {};
        props.columns.forEach((col, c) => {
          const val = nextRows[r]?.[c];
          if (val !== "" && val !== null && val !== undefined) {
            values[col] = val;
          }
        });
        changes.push({
          op: "insert",
          target: props.table,
          values,
          rowIndex: r,
        });
      }
      emberBridge.onPendingEdits?.({
        source: props.source,
        table: props.table,
        primaryKey: props.primaryKey,
        changes,
      });
    };

    const commitCell = (r: number, c: number) => {
      const orig = rows[r]?.[c];
      let parsed: string | number | boolean | null = draftVal;
      if (typeof orig === "number" && draftVal !== "" && !Number.isNaN(Number(draftVal))) {
        parsed = Number(draftVal);
      }
      const nextRows = rows.map((row, idx) =>
        idx === r ? row.map((cell, ci) => (ci === c ? parsed : cell)) : row
      );
      const nextEdited = { ...editedCells, [`${r}:${c}`]: parsed };
      setRows(nextRows);
      setEditedCells(nextEdited);
      setEditingCell(null);
      emitChanges(nextRows, nextEdited, deletedRows, addedRows);
    };

    const handleAddRow = () => {
      const blank = props.columns.map(() => "");
      const nextIdx = rows.length;
      const nextRows = [...rows, blank];
      const nextAdded = new Set(addedRows);
      nextAdded.add(nextIdx);
      setRows(nextRows);
      setAddedRows(nextAdded);
      emitChanges(nextRows, editedCells, deletedRows, nextAdded);
    };

    const handleDeleteRow = (r: number) => {
      const nextDeleted = new Set(deletedRows);
      if (nextDeleted.has(r)) {
        nextDeleted.delete(r);
      } else {
        nextDeleted.add(r);
      }
      setDeletedRows(nextDeleted);
      emitChanges(rows, editedCells, nextDeleted, addedRows);
    };

    return (
      <div className="ember-editable-wrap">
        <div className="ember-editable-header">
          <div>
            <span className="ember-editable-title">{props.title}</span>
            <span className="ember-editable-sub">
              {props.source}.{props.table} · PK: {props.primaryKey}
            </span>
          </div>
          <button type="button" className="ember-btn-secondary" onClick={handleAddRow}>
            <Plus size={14} /> Add row
          </button>
        </div>
        <div className="ember-table-scroll">
          <table className="ember-table">
            <thead>
              <tr>
                {props.columns.map((col) => (
                  <th key={col}>{col}</th>
                ))}
                <th className="ember-col-actions">Actions</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((row, r) => {
                const isDeleted = deletedRows.has(r);
                const isAdded = addedRows.has(r);
                return (
                  <tr
                    key={r}
                    className={`${isDeleted ? "ember-row-deleted" : ""} ${
                      isAdded ? "ember-row-added" : ""
                    }`}
                  >
                    {props.columns.map((_, c) => {
                      const isEditing = editingCell?.r === r && editingCell?.c === c;
                      const isEdited = `${r}:${c}` in editedCells;
                      const val = row[c];
                      return (
                        <td
                          key={c}
                          className={isEdited ? "ember-cell-edited" : ""}
                          onClick={() => {
                            if (isDeleted) return;
                            setEditingCell({ r, c });
                            setDraftVal(val === null || val === undefined ? "" : String(val));
                          }}
                        >
                          {isEditing ? (
                            <input
                              className="ember-cell-input"
                              autoFocus
                              value={draftVal}
                              onChange={(e) => setDraftVal(e.target.value)}
                              onBlur={() => commitCell(r, c)}
                              onKeyDown={(e) => {
                                if (e.key === "Enter") commitCell(r, c);
                                if (e.key === "Escape") setEditingCell(null);
                              }}
                            />
                          ) : (
                            <span>{val === null || val === undefined ? "—" : String(val)}</span>
                          )}
                        </td>
                      );
                    })}
                    <td className="ember-col-actions">
                      <button
                        type="button"
                        className="ember-icon-btn"
                        title={isDeleted ? "Restore row" : "Mark for deletion"}
                        onClick={() => handleDeleteRow(r)}
                      >
                        <Trash2 size={14} />
                      </button>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      </div>
    );
  },
});

export const ConfirmChange = defineComponent({
  name: "ConfirmChange",
  description:
    "Displays a proposed data mutation with before/after diff and Apply / Cancel controls. Only Apply commits.",
  props: z.object({
    changeId: z.string(),
    source: z.string(),
    op: z.enum(["insert", "update", "delete"]),
    target: z.string(),
    affectedCount: z.number(),
    summary: z.string(),
    beforeJson: z.string().optional(),
    afterJson: z.string().optional(),
  }),
  component: ({ props }) => {
    const [status, setStatus] = useState<"pending" | "applying" | "applied" | "cancelled">("pending");
    const [error, setError] = useState<string | null>(null);

    const onApply = async () => {
      if (!emberBridge.onApplyChange) return;
      setStatus("applying");
      setError(null);
      try {
        await emberBridge.onApplyChange(props.changeId);
        setStatus("applied");
      } catch (e) {
        setError(e instanceof Error ? e.message : String(e));
        setStatus("pending");
      }
    };

    const onCancel = () => {
      emberBridge.onCancelChange?.(props.changeId);
      setStatus("cancelled");
    };

    return (
      <div className="ember-confirm-card">
        <div className="ember-confirm-head">
          <span className={`ember-op-pill ember-op-${props.op}`}>{props.op.toUpperCase()}</span>
          <span className="ember-confirm-target">
            {props.source}.{props.target}
          </span>
          <span className="ember-confirm-count">
            {props.affectedCount} row{props.affectedCount === 1 ? "" : "s"} affected
          </span>
        </div>
        <p className="ember-confirm-summary">{props.summary}</p>
        {(props.beforeJson || props.afterJson) && (
          <div className="ember-diff-grid">
            {props.beforeJson && (
              <div className="ember-diff-pane ember-diff-before">
                <div className="ember-diff-label">Before</div>
                <pre>{props.beforeJson}</pre>
              </div>
            )}
            {props.afterJson && (
              <div className="ember-diff-pane ember-diff-after">
                <div className="ember-diff-label">After</div>
                <pre>{props.afterJson}</pre>
              </div>
            )}
          </div>
        )}
        {error && <div className="ember-error-inline">{error}</div>}
        <div className="ember-confirm-actions">
          {status === "pending" && (
            <>
              <button type="button" className="ember-btn-primary" onClick={onApply}>
                <Check size={14} /> Apply Change
              </button>
              <button type="button" className="ember-btn-secondary" onClick={onCancel}>
                <X size={14} /> Cancel
              </button>
            </>
          )}
          {status === "applying" && <span className="ember-muted">Applying…</span>}
          {status === "applied" && <span className="ember-success-text">Applied</span>}
          {status === "cancelled" && <span className="ember-muted">Cancelled</span>}
        </div>
      </div>
    );
  },
});
