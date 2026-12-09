# Ember — Architecture & Design Decisions

> **Database Studio first. Optional OpenUI assistant second.**

## 1. Overview
Ember (`ember-db` on npm / `ember` Go binary) connects to PostgreSQL, MySQL, SQLite, MongoDB, or CSV and serves an embedded React + TypeScript database studio (`go:embed`). All core workflows — table browsing, pagination, sorting, filtering, foreign-key ER diagrams, inline CRUD with diff preview, read-only SQL console, and chart dashboards — work with **no LLM configured**.

## 2. Key Architectural Decisions

### 2.1 Single Static Binary + `esbuild`-Pattern npm Distribution
- **Go 1.23+** backend and CLI (`spf13/cobra`), `CGO_ENABLED=0` (`modernc.org/sqlite`), `< 25 MB`.
- **npm packaging (`npm/ember-db`):** Small Node shim (`bin/ember.js`) resolving platform binaries from `optionalDependencies` (`ember-db-{linux-x64,linux-arm64,darwin-x64,darwin-arm64,win32-x64}`), with a GitHub Releases tarball fallback in `install.js`.
- **Embedded Web UI:** Vite builds `internal/server/webdist` with lazy-loaded `ERDiagram` (`@dagrejs/dagre`) and `ResultRenderer` (`@openuidev/react-lang` + `@openuidev/react-ui`), keeping initial JS under 100 KB gzip. Assets are pre-gzipped and served transparently by `internal/server`.

### 2.2 Security & Guardrail Model
1. **Loopback default & mandatory non-loopback token:** Binds `127.0.0.1` by default. Non-loopback `--host` enforces a mandatory token (`?token=` -> `HttpOnly` cookie, `subtle.ConstantTimeCompare`, per-IP auth failure rate limiting, CORS disabled).
2. **Read-only query guard (`internal/guard`):** Single `SELECT` / `WITH ... SELECT` validation, `1000` row cap, `10s` timeout, Postgres `BEGIN READ ONLY`, SQLite `mode=ro`, Mongo `find`/`aggregate` without `$out`/`$merge`.
3. **Human-only writes:** `Preview(ctx, change)` rolls back; `Apply(ctx, change)` commits on a separate write path only on explicit UI click; unbounded updates/deletes without primary keys are refused. Tables without a primary key are marked read-only in the studio grid.
4. **LLM isolation:** The model receives `list_sources`, `describe`, `query`, and `propose_change` — never `apply`. Canned responses exist only under explicit `ember demo --offline`.

### 2.3 OpenUI Integration
- Custom `defineComponent` + Zod 4 components in `web/src/library/components.tsx`: `EditableTable`, `ConfirmChange`, `StatRow`, `QueryDetails`, `SourceBadge`.
- `scripts/gen-prompt` generates `internal/agent/prompt.txt` via `@openuidev/cli` with `toolCalls: true` and `bindings: true`.
