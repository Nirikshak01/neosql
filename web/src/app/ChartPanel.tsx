import React, { useMemo, useState } from "react";
import { Bookmark } from "lucide-react";
import type { ChartDataset } from "./types";

interface Props {
  dataset: ChartDataset;
  onPin: (title: string, code: string) => void;
}

const fmtNum = new Intl.NumberFormat("en-US", { maximumFractionDigits: 2 });

export function ChartPanel({ dataset, onPin }: Props) {
  const numericCols = useMemo(() => {
    if (dataset.rows.length === 0) return dataset.columns;
    return dataset.columns.filter((_, ci) =>
      dataset.rows.some((r) => typeof r[ci] === "number" || (!Number.isNaN(Number(r[ci])) && r[ci] !== "" && r[ci] !== null))
    );
  }, [dataset]);

  const [chartType, setChartType] = useState<"bar" | "line" | "stat">("bar");
  const [xCol, setXCol] = useState(dataset.columns[0] || "");
  const [yCol, setYCol] = useState(
    numericCols.find((c) => c !== dataset.columns[0]) || numericCols[0] || dataset.columns[1] || dataset.columns[0] || ""
  );

  const xIdx = Math.max(0, dataset.columns.indexOf(xCol));
  const yIdx = Math.max(0, dataset.columns.indexOf(yCol));

  const series = useMemo(() => {
    return dataset.rows.slice(0, 24).map((r) => ({
      label: String(r[xIdx] ?? "—"),
      value: Number(r[yIdx] ?? 0) || 0,
    }));
  }, [dataset.rows, xIdx, yIdx]);

  const maxVal = Math.max(1, ...series.map((s) => s.value));
  const totalVal = series.reduce((acc, s) => acc + s.value, 0);
  const avgVal = series.length > 0 ? totalVal / series.length : 0;

  const buildOpenUICode = () => {
    const labels = JSON.stringify(series.map((s) => s.label));
    const vals = JSON.stringify(series.map((s) => s.value));
    if (chartType === "stat") {
      const items = JSON.stringify([
        { label: `Total ${yCol}`, value: fmtNum.format(totalVal), highlight: true },
        { label: `Avg ${yCol}`, value: fmtNum.format(avgVal) },
        { label: "Groups", value: String(series.length) },
      ]);
      return `root = Stack([badge, stats])\nbadge = SourceBadge(${JSON.stringify(dataset.source)}, "sql", false)\nstats = StatRow(${items})`;
    }
    const comp = chartType === "line" ? "LineChart" : "BarChart";
    return `root = Stack([badge, hdr, chart])\nbadge = SourceBadge(${JSON.stringify(dataset.source)}, "sql", false)\nhdr = CardHeader(${JSON.stringify(dataset.title)}, ${JSON.stringify(`${yCol} by ${xCol}`)})\nchart = ${comp}(${labels}, [Series(${JSON.stringify(yCol)}, ${vals})])`;
  };

  return (
    <div className="ember-studio-view">
      <div className="ember-studio-toolbar">
        <div className="ember-studio-title-group">
          <h2 className="ember-studio-h2">{dataset.title}</h2>
          <span className="ember-pill">{yCol} by {xCol}</span>
        </div>
        <div className="ember-studio-controls">
          <select aria-label="Chart type" value={chartType} onChange={(e) => setChartType(e.target.value as "bar" | "line" | "stat")}>
            <option value="bar">Bar chart</option>
            <option value="line">Line chart</option>
            <option value="stat">Stat cards</option>
          </select>
          <select aria-label="X column" value={xCol} onChange={(e) => setXCol(e.target.value)}>
            {dataset.columns.map((c) => (
              <option key={c} value={c}>X: {c}</option>
            ))}
          </select>
          <select aria-label="Y column" value={yCol} onChange={(e) => setYCol(e.target.value)}>
            {dataset.columns.map((c) => (
              <option key={c} value={c}>Y: {c}</option>
            ))}
          </select>
          <button
            type="button"
            className="ember-btn-primary"
            onClick={() => onPin(`${yCol} by ${xCol}`, buildOpenUICode())}
          >
            <Bookmark size={13} /> Pin dashboard
          </button>
        </div>
      </div>

      {chartType === "stat" && (
        <div className="ember-stat-row">
          <div className="ember-stat-card ember-stat-card--highlight">
            <div className="ember-stat-label">Total {yCol}</div>
            <div className="ember-stat-value">{fmtNum.format(totalVal)}</div>
          </div>
          <div className="ember-stat-card">
            <div className="ember-stat-label">Average {yCol}</div>
            <div className="ember-stat-value">{fmtNum.format(avgVal)}</div>
          </div>
          <div className="ember-stat-card">
            <div className="ember-stat-label">Max {yCol}</div>
            <div className="ember-stat-value">{fmtNum.format(maxVal)}</div>
          </div>
        </div>
      )}

      {chartType === "bar" && (
        <div className="ember-chart-card">
          <div className="ember-chart-legend">
            <span className="ember-legend-dot" />
            <span>{yCol}</span>
          </div>
          <div className="ember-bar-list">
            {series.map((s, i) => {
              const pct = Math.max(2, (s.value / maxVal) * 100);
              return (
                <div key={i} className="ember-bar-row">
                  <div className="ember-bar-label" title={s.label}>{s.label}</div>
                  <div className="ember-bar-track">
                    <div
                      className="ember-bar-fill"
                      style={{
                        width: `${pct}%`,
                        background: i === 0 ? "#FF5A1F" : "rgba(255, 90, 31, 0.72)",
                      }}
                    />
                  </div>
                  <div className="ember-bar-val">{fmtNum.format(s.value)}</div>
                </div>
              );
            })}
          </div>
        </div>
      )}

      {chartType === "line" && (
        <div className="ember-chart-card">
          <div className="ember-chart-legend">
            <span className="ember-legend-dot" />
            <span>{yCol}</span>
          </div>
          <svg viewBox="0 0 720 260" className="ember-line-svg" role="img" aria-label={`${yCol} line chart`}>
            {series.length > 1 && (
              <>
                <polyline
                  fill="none"
                  stroke="#FF5A1F"
                  strokeWidth="3"
                  strokeLinecap="round"
                  strokeLinejoin="round"
                  points={series
                    .map((s, i) => {
                      const x = 40 + (i / (series.length - 1)) * 640;
                      const y = 220 - (s.value / maxVal) * 180;
                      return `${x},${y}`;
                    })
                    .join(" ")}
                />
                {series.map((s, i) => {
                  const x = 40 + (i / (series.length - 1)) * 640;
                  const y = 220 - (s.value / maxVal) * 180;
                  return (
                    <g key={i}>
                      <circle cx={x} cy={y} r={4.5} fill="#FF5A1F" />
                      <title>{`${s.label}: ${fmtNum.format(s.value)}`}</title>
                    </g>
                  );
                })}
              </>
            )}
          </svg>
        </div>
      )}
    </div>
  );
}
