# NeoSQL (`neosql-ui`) — Architecture & Design Decisions

> **Pure Terminal Database Studio first. Optional OpenUI Terminal Renderer second.**

## 1. Overview
NeoSQL (`neosql` CLI / `neosql-ui` on npm) connects to PostgreSQL, MySQL, SQLite, MongoDB, or CSV and launches a pure, keyboard-first Terminal UI (`bubbletea` + `lipgloss` + `bubbles`) directly inside any terminal — zero browser, zero HTTP UI server. All core workflows — table browsing, pagination, sorting, filtering, foreign-key ER diagrams, inline CRUD with diff preview, read-only SQL console, and exports — work 100% offline with **no LLM configured**.

## 2. Key Architectural Decisions

### 2.1 Single Static Binary + `esbuild`-Pattern npm Distribution
- **Go 1.23+** backend, TUI, and CLI (`spf13/cobra`), `CGO_ENABLED=0` (`modernc.org/sqlite`), `< 25 MB`.
- **npm packaging (`npm/neosql-ui`):** Small Node shim (`bin/neosql.js`) resolving platform binaries from `optionalDependencies` (`neosql-ui-{linux-x64,linux-arm64,darwin-x64,darwin-arm64,win32-x64}`), with a GitHub Releases tarball fallback in `install.js`.
- **Pure Go Streaming OpenUI Lang Renderer (`internal/openuitui`):** Parses streaming OpenUI Lang chunks safely without panicking on partial lines or hoisted references, rendering Lip Gloss tables, thick `█` bar/line/pie charts, KPI `StatRow`, `ConfirmChange` diffs, box-and-arrow diagrams, and keyboard-navigable `Select`/`RadioGroup`/`Button` widgets.

### 2.2 Security & Guardrail Model
1. **Zero network exposure:** No HTTP UI server; database credentials stay inside the terminal process and never reach any browser or LLM.
2. **Read-only query guard (`internal/guard`):** Single `SELECT` / `WITH ... SELECT` validation, `1000` row cap, `10s` timeout, Postgres `BEGIN READ ONLY`, SQLite `mode=ro`, Mongo `find`/`aggregate` without `$out`/`$merge`.
3. **Human-only writes:** `Preview(ctx, change)` rolls back; `Apply(ctx, change)` commits on a separate write path only on explicit human confirmation (`v` -> `y` in TUI or `Apply` on `ConfirmChange`); unbounded updates/deletes without primary keys are refused. Tables without a primary key are marked read-only in the grid.
4. **LLM isolation:** The model receives `list_sources`, `describe`, `query`, and `propose_change` — never `apply`. Canned responses exist only under explicit `neosql demo --offline`.
