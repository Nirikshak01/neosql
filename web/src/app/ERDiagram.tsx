import React, { useMemo, useState } from "react";
import dagre from "@dagrejs/dagre";
import { Database, KeyRound, Link2, ZoomIn, ZoomOut, RotateCcw } from "lucide-react";
import type { SchemaInfo } from "./types";

interface Props {
  schema: SchemaInfo | null;
  loading: boolean;
  onSelectTable: (table: string) => void;
}

const NODE_W = 240;
const ROW_H = 22;
const HEADER_H = 38;

export default function ERDiagram({ schema, loading, onSelectTable }: Props) {
  const [zoom, setZoom] = useState(1);
  const [pan, setPan] = useState({ x: 32, y: 32 });
  const [dragging, setDragging] = useState<{ x: number; y: number } | null>(null);

  const layout = useMemo(() => {
    if (!schema || schema.tables.length === 0) return null;

    const g = new dagre.graphlib.Graph();
    g.setGraph({ rankdir: "LR", nodesep: 48, ranksep: 90 });
    g.setDefaultEdgeLabel(() => ({}));

    const heights = new Map<string, number>();
    for (const tbl of schema.tables) {
      const shownCols = tbl.columns.slice(0, 8);
      const h = HEADER_H + shownCols.length * ROW_H + (tbl.columns.length > 8 ? 20 : 8);
      heights.set(tbl.name, h);
      g.setNode(tbl.name, { width: NODE_W, height: h });
    }

    const edges: Array<{ from: string; fromCol: string; to: string; toCol: string }> = [];
    // For MongoDB, infer nothing; show collections only
    if (schema.engine !== "mongo") {
      for (const tbl of schema.tables) {
        for (const col of tbl.columns) {
          if (col.foreign_key) {
            const [refTbl, refCol] = col.foreign_key.split(".");
            if (refTbl && heights.has(refTbl)) {
              g.setEdge(tbl.name, refTbl);
              edges.push({
                from: tbl.name,
                fromCol: col.name,
                to: refTbl,
                toCol: refCol || "id",
              });
            }
          }
        }
      }
    }

    dagre.layout(g);

    const nodes = schema.tables.map((tbl) => {
      const pos = g.node(tbl.name);
      const h = heights.get(tbl.name) || 120;
      return {
        table: tbl,
        x: pos.x - NODE_W / 2,
        y: pos.y - h / 2,
        w: NODE_W,
        h,
      };
    });

    const nodeMap = new Map(nodes.map((n) => [n.table.name, n]));
    const routedEdges = edges
      .map((e) => {
        const src = nodeMap.get(e.from);
        const dst = nodeMap.get(e.to);
        if (!src || !dst) return null;
        const x1 = src.x + src.w;
        const y1 = src.y + HEADER_H + 12;
        const x2 = dst.x;
        const y2 = dst.y + HEADER_H + 12;
        const cx = (x1 + x2) / 2;
        return {
          ...e,
          path: `M ${x1} ${y1} C ${cx} ${y1}, ${cx} ${y2}, ${x2} ${y2}`,
          lx: cx,
          ly: (y1 + y2) / 2 - 6,
        };
      })
      .filter(Boolean) as Array<{
      from: string;
      fromCol: string;
      to: string;
      toCol: string;
      path: string;
      lx: number;
      ly: number;
    }>;

    return { nodes, edges: routedEdges };
  }, [schema]);

  if (loading) {
    return <div className="ember-skeleton" aria-label="Loading relations" />;
  }

  if (!schema || !layout) {
    return (
      <div className="ember-empty">
        <p>No tables or collections found in this source.</p>
      </div>
    );
  }

  return (
    <div className="ember-er-wrap">
      <div className="ember-studio-toolbar">
        <div className="ember-studio-title-group">
          <h2 className="ember-studio-h2">Relations · {schema.source}</h2>
          <span className="ember-pill">
            {schema.engine === "mongo"
              ? `${schema.tables.length} collections (no inferred FKs)`
              : `${schema.tables.length} tables · ${layout.edges.length} foreign keys`}
          </span>
        </div>
        <div className="ember-studio-controls">
          <button
            type="button"
            className="ember-btn-secondary"
            aria-label="Zoom out"
            onClick={() => setZoom((z) => Math.max(0.4, Number((z - 0.15).toFixed(2))))}
          >
            <ZoomOut size={13} />
          </button>
          <span className="ember-rail-item-sub">{Math.round(zoom * 100)}%</span>
          <button
            type="button"
            className="ember-btn-secondary"
            aria-label="Zoom in"
            onClick={() => setZoom((z) => Math.min(2, Number((z + 0.15).toFixed(2))))}
          >
            <ZoomIn size={13} />
          </button>
          <button
            type="button"
            className="ember-btn-secondary"
            aria-label="Reset view"
            onClick={() => {
              setZoom(1);
              setPan({ x: 32, y: 32 });
            }}
          >
            <RotateCcw size={13} /> Reset
          </button>
        </div>
      </div>

      <div
        className="ember-er-canvas"
        onMouseDown={(e) => setDragging({ x: e.clientX - pan.x, y: e.clientY - pan.y })}
        onMouseMove={(e) => {
          if (!dragging) return;
          setPan({ x: e.clientX - dragging.x, y: e.clientY - dragging.y });
        }}
        onMouseUp={() => setDragging(null)}
        onMouseLeave={() => setDragging(null)}
        onWheel={(e) => {
          e.preventDefault();
          const delta = e.deltaY > 0 ? -0.08 : 0.08;
          setZoom((z) => Math.min(2, Math.max(0.4, Number((z + delta).toFixed(2)))));
        }}
      >
        <svg className="ember-er-svg" width="100%" height="100%">
          <defs>
            <marker
              id="ember-arrow"
              markerWidth="8"
              markerHeight="8"
              refX="7"
              refY="4"
              orient="auto"
            >
              <path d="M 0 0 L 8 4 L 0 8 z" fill="#FF5A1F" />
            </marker>
          </defs>
          <g transform={`translate(${pan.x}, ${pan.y}) scale(${zoom})`}>
            {layout.edges.map((edge, i) => (
              <g key={i} className="ember-er-edge">
                <path
                  d={edge.path}
                  fill="none"
                  stroke="#FF5A1F"
                  strokeWidth={1.75}
                  strokeOpacity={0.75}
                  markerEnd="url(#ember-arrow)"
                />
                <text
                  x={edge.lx}
                  y={edge.ly}
                  textAnchor="middle"
                  fill="var(--text-muted)"
                  fontSize="10"
                  fontFamily="var(--font-mono)"
                >
                  {edge.fromCol} → {edge.toCol}
                </text>
              </g>
            ))}

            {layout.nodes.map((node) => (
              <g
                key={node.table.name}
                transform={`translate(${node.x}, ${node.y})`}
                className="ember-er-node"
                onClick={(e) => {
                  e.stopPropagation();
                  onSelectTable(node.table.name);
                }}
                style={{ cursor: "pointer" }}
              >
                <rect
                  width={node.w}
                  height={node.h}
                  rx={10}
                  fill="var(--surface)"
                  stroke="var(--border)"
                  strokeWidth={1.25}
                />
                <rect
                  width={node.w}
                  height={HEADER_H}
                  rx={10}
                  fill="var(--surface-elevated)"
                />
                <text
                  x={12}
                  y={24}
                  fill="var(--text)"
                  fontSize="13"
                  fontWeight="600"
                  fontFamily="var(--font-ui)"
                >
                  {node.table.name}
                </text>
                <text
                  x={node.w - 12}
                  y={24}
                  textAnchor="end"
                  fill="var(--text-muted)"
                  fontSize="11"
                  fontFamily="var(--font-mono)"
                >
                  {node.table.row_count}
                </text>

                {node.table.columns.slice(0, 8).map((col, ci) => {
                  const cy = HEADER_H + 18 + ci * ROW_H;
                  return (
                    <g key={col.name}>
                      <text
                        x={12}
                        y={cy}
                        fill={col.primary_key ? "#FF5A1F" : "var(--text)"}
                        fontSize="11"
                        fontFamily="var(--font-mono)"
                      >
                        {col.primary_key ? "PK " : col.foreign_key ? "FK " : ""}
                        {col.name}
                      </text>
                      <text
                        x={node.w - 12}
                        y={cy}
                        textAnchor="end"
                        fill="var(--text-muted)"
                        fontSize="10"
                        fontFamily="var(--font-mono)"
                      >
                        {col.type}
                      </text>
                    </g>
                  );
                })}
              </g>
            ))}
          </g>
        </svg>
      </div>
    </div>
  );
}
