<p align="center">
  <img src="assets/banner.svg" alt="neosql-ui — Pure Terminal Database Studio + OpenUI" width="100%" />
</p>

# neosql (`neosql-ui`)

**One command. Any database. Pure terminal studio + OpenUI.**

`neosql` (`neosql-ui` on npm) is a single static Go binary (`CGO_ENABLED=0`) that attaches to **PostgreSQL, MySQL, SQLite, MongoDB, or CSV** and launches a clean, keyboard-first **Terminal UI (TUI)** directly in your terminal — zero browser, zero HTTP server. Works 100% offline with **no LLM configured**; when you export an OpenAI-compatible model, an optional split-pane AI chat streams **OpenUI Lang** into interactive terminal tables, charts, ER diagrams, and diff confirmations.

---

## 10-Second Quickstart

```bash
# Attach directly to Postgres, MySQL, SQLite, MongoDB, or CSV in your terminal
npx neosql-ui postgres://user:pass@localhost:5432/mydb
npx neosql-ui ./store.db

# Or launch the zero-config seeded shop database
npx neosql-ui demo

# With offline demo AI OpenUI screens (no API key required)
npx neosql-ui demo --offline
```

Install globally for the short `neosql` command:

```bash
npm i -g neosql-ui
neosql ./store.db
neosql postgres://user:pass@localhost:5432/mydb
```

---

## Pure Terminal Studio Features (Zero LLM Required)

- **Split-Pane Layout:** Left pane (~30%, collapsible with `b`) shows your connected source, tables/collections with row counts, and optional AI chat. Right pane (~70%) hosts four keyboard-driven tabs:
  - **`[1] Table`:** Paginated 50-row grid, column `PK*` / `FK→` badges, sort (`s`), filter (`/`), inline edit (`e`), add row (`a`), delete row (`d`) → `N changes pending` → Before/After diff overlay (`v`) → PK-scoped `Apply` (`y`) or `Undo` (`u`), FK jump (`g` / `Enter`), and `Referenced by` child table counts.
  - **`[2] Relations`:** Clean Unicode box-and-arrow ER diagram (`┌orders┐ ──customer_id──▶ ┌customers┐`) built from `Schema()` foreign keys; arrow-key navigable + `Enter` opens source table (`o` opens target table). (For MongoDB, collections are listed with no inferred joins.)
  - **`[3] SQL`:** Read-only SQL editor (`i`) with query history (`↑`/`↓`), guarded by `internal/guard`, plus CSV (`x`) / JSON (`X`) export.
  - **`[4] OpenUI`:** Streaming OpenUI Lang terminal renderer supporting `Stack`, `Card`, `StatRow`, `Table`/`Col`, `EditableTable`, `BarChart` (`█` bars), `LineChart`, `PieChart`, `ConfirmChange`, `Form`/`Select`/`RadioGroup`/`Button`, `QueryDetails`, and box-and-arrow diagrams.

---

## Keyboard Shortcuts

| Key | Action |
| --- | --- |
| `1` – `4` | Switch tabs (`Table` / `Relations` / `SQL` / `OpenUI`) |
| `Tab` / `Shift+Tab` | Cycle focus (Tables Tree → AI Chat → Right Pane) |
| `c` | Focus AI Chat prompt (when AI enabled) |
| `b` | Collapse / expand left pane |
| `↑↓←→` or `hjkl` | Navigate grid cells / tree / OpenUI widgets |
| `n` / `p` | Next / previous 50-row page |
| `s` | Cycle column sort (`ASC` / `DESC` / none) |
| `/` | Filter rows (substring or `col=val`) |
| `e` / `a` / `d` | Edit cell / Add row / Delete row (requires PK) |
| `v` / `u` | View Before/After diff & Apply / Undo last change |
| `g` / `Enter` | Jump to referenced Foreign Key row |
| `i` | Edit read-only SQL query (`[3] SQL` tab) |
| `x` / `X` | Export current grid to CSV / JSON |
| `?` / `q` | Toggle help / Quit |

---

## Security Model

1. **Credentials Never Leave the Terminal:** No browser, no HTTP UI server, and database DSNs never reach an LLM.
2. **Read-Only Query Guard (`internal/guard`):** SQL queries pass comment/string stripping and must be a single `SELECT` (or `WITH ... SELECT`), capped at `1,000` rows and `10s`. MongoDB allows `find`/`aggregate` only and rejects `$out`/`$merge`.
3. **LLM Never Writes:** The agent only receives `list_sources`, `describe`, `query`, and `propose_change` — never `apply`.
4. **PK-Scoped Human Apply:** `UPDATE` and `DELETE` without primary keys are refused; tables without a primary key are read-only in the grid.

---

## Optional AI Configuration

```bash
export NEOSQL_BASE_URL=https://api.openai.com/v1
export NEOSQL_MODEL=gpt-4o-mini
export NEOSQL_API_KEY=sk-...
neosql ./store.db
```

Offline canned demo mode is isolated to `neosql demo --offline`.

---

## CLI & MCP

| Command | Purpose |
| --- | --- |
| `neosql <database-url>` | Launch TUI for `postgres://`, `mysql://`, `sqlite:`, `mongodb://`, or `.csv` |
| `neosql demo [--offline]` | Launch TUI with seeded ~2,050-row SQLite shop database |
| `neosql connect <dsn>` | Save a named connection |
| `neosql ask "SELECT ..." --format table\|json\|ui` | Run queries or OpenUI prompts from stdout |
| `neosql mcp` | Run stdio MCP server (`list_sources`, `describe`, `query`, `propose_change`) |

---

## License

[MIT](LICENSE)
