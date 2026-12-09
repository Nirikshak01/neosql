# Ember — Architecture & Design Decisions

> **"Talk to any data. Get the right screen."**

## 1. Overview
Ember is a single static Go binary (`ember`) with an embedded React + TypeScript + OpenUI web frontend (`go:embed`). A user points `ember` at any database (SQLite, PostgreSQL, MySQL, MongoDB, or CSV), opens the browser, and types or taps a prompt. Ember's server-side agent inspects the schema, runs guarded read-only queries, and streams **OpenUI Lang** over SSE to render the exact right interface: stat cards, charts, tables, dashboards, or an inline-editable grid.

## 2. Key Architectural Decisions

### 2.1 Single Static Binary, Zero CGO
- **Go 1.23+** backend and CLI (`spf13/cobra`).
- **SQLite & CSV:** `modernc.org/sqlite` (pure Go, no CGO) so GoReleaser cross-compiles cleanly for `linux/darwin/windows` on `amd64/arm64` under 25 MB. CSV files load into an in-memory SQLite table.
- **Postgres / MySQL / MongoDB:** `jackc/pgx/v5`, `go-sql-driver/mysql`, `go.mongodb.org/mongo-driver/v2` (or `v1`).
- **Embedded Web UI:** Vite builds `web/dist` (target < 400 KB gzip initial load) and Go embeds it via `//go:embed`.

### 2.2 Security & Guardrail Model (LLM Never Writes)
1. **Tool isolation:** The LLM only receives 4 tools: `list_sources`, `describe`, `query`, and `propose_change`. There is **no** `apply` tool in the model's toolset.
2. **Read-only SQL guard (`internal/guard`):**
   - Strips comments and rejects multi-statement queries (`;`), non-`SELECT` statements (`INSERT`, `UPDATE`, `DELETE`, `DROP`, `ALTER`, `TRUNCATE`, `CREATE`, `ATTACH`, `PRAGMA` writes, `EXEC`, etc.).
   - Enforces a **1000-row cap** and **10-second timeout** per query.
   - Postgres executes inside `BEGIN READ ONLY` with `SET LOCAL statement_timeout = 10000`.
   - SQLite opens read connections with `mode=ro` / `PRAGMA query_only = ON`.
   - MongoDB allows only `find` and `aggregate`, rejecting `$out` and `$merge`.
3. **Human-in-the-loop Writes:**
   - `propose_change` computes `Preview(ctx, change)` (affected row count + before/after diff) and stores a pending proposal with a `change_id`.
   - `POST /api/changes/apply` is an authenticated UI-only endpoint (disabled when `--read-only` is set or when using a read-only embed token).
   - `UPDATE` and `DELETE` require primary-key targeting (`keys`); unbounded writes are refused.
4. **Scoped Embed Tokens:** `ember token create` issues HMAC-SHA256 signed tokens scoped to `source`, `read_only`, `origin`, `exp`, and rate-limited per token.

### 2.3 OpenUI Integration
- **Component Library (`web/src/library`):** Extends `openuiLibrary` from `@openuidev/react-ui` with custom `defineComponent` + Zod 4 components:
  - `EditableTable`: inline cell edit, add row, delete row, emits pending change batch.
  - `ConfirmChange`: before/after diff summary with Apply and Cancel triggers.
  - `StatRow`: responsive row of KPI stat cards with optional delta/highlight.
  - `QueryDetails`: collapsible "How I got this" block showing SQL/query, source, and timing.
  - `SourceBadge`: displays connected source name and engine type.
- **Prompt Generation (`scripts/gen-prompt`):** Runs `@openuidev/cli` against `web/src/library` with `toolCalls: true` and `bindings: true`, writing `internal/agent/prompt.txt` (verified in CI).
- **Live Dashboards (`Query()` & `$variables`):** Pinned views saved to `~/.ember/views/*.json` re-execute `Query()` against Ember's read-only `/api/tools/query` endpoint with zero LLM calls. `Mutation()` may only invoke `propose_change`.
- **Streaming & Resilience:** `<Renderer isStreaming={...} />` renders progressively inside an ErrorBoundary with skeleton fallback and a Regenerate button.

### 2.4 Web UI & Embed
- **Canvas-first UX:** Narrow left rail (sources, pinned views, history), full-bleed answer canvas, bottom prompt bar.
- **Design tokens:** Dark default (`#0B0B0F` ink, `#2A2A33` grid, `#FF5A1F` ember accent) + light paper theme (`#FFF4E6`), Space Grotesk UI, JetBrains Mono data, 8px grid, 12px radius, 150ms transitions.
- **Embed (`embed.js`):** Shadow DOM floating launcher + side drawer using the same OpenUI renderer, exposing `window.Ember.{ask, open, setContext, onView, onChange}`.
