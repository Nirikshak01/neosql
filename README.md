<p align="center">
  <img src="assets/banner.svg" alt="ember — Minimal Database Studio + Optional OpenUI" width="100%" />
</p>

# ember

**One command. Any database. Clean studio + optional OpenUI.**

`ember` is a single static Go binary (`< 25 MB`, installable with `npx ember-db`) that attaches to **PostgreSQL, MySQL, SQLite, MongoDB, or CSV** and launches a clean, keyboard-first database studio in your browser. Works 100% with **no LLM configured**; when you set an OpenAI-compatible model, an optional prompt bar turns natural-language questions into live **OpenUI** charts, KPIs, and diffs right inside the studio.

---

## 10-Second Quickstart

```bash
# Attach directly to Postgres, MySQL, SQLite, MongoDB, or CSV
npx ember-db postgres://user:pass@localhost:5432/mydb

# Or launch the zero-config seeded shop database
npx ember-db demo
```

Install globally if you prefer:

```bash
npm i -g ember-db
ember postgres://user:pass@localhost:5432/mydb
```

---

## Studio Features (Zero LLM Required)

- **Explorer Tree & Paginated Grid:** Browse `source -> tables/collections` with row counts, 50-row server-side pagination, column sorting, per-column filters, global search, column types, and PK/FK badges.
- **Safe Inline CRUD:** Edit cells, add rows, and delete rows (only on tables with a primary key; tables without one render read-only). Changes stage in a `N changes pending` bar → **Review** sheet with Before/After diff → **Apply** → **Undo** toast.
- **Relations ER Diagram:** Auto-laid-out SVG entity-relationship diagram from `Schema()` foreign keys with pan/zoom and click-to-open. Foreign-key cells link directly to referenced rows, and a **Referenced by** panel shows child tables with counts. (For MongoDB, collections are shown with no inferred joins.)
- **Read-Only SQL Console:** Execute guarded `SELECT` queries with history, CSV/JSON export, and one-click **Chart this**.
- **Dashboards:** Turn any table or SQL result into Bar, Line, or Stat views with real column legends and live pinned dashboards (`~/.ember/views`).
- **Optional OpenUI Prompt Bar:** Shown when `EMBER_BASE_URL`, `EMBER_MODEL`, and `EMBER_API_KEY` (or `--base-url` / `--model` / `--api-key-env`) are set. Streams OpenUI Lang over SSE using `StatRow`, `EditableTable`, `ConfirmChange`, `QueryDetails`, and `SourceBadge`.

---

## Server Mode & Remote Databases

Ember binds to `127.0.0.1` by default. Database credentials never leave the terminal or reach the browser/LLM.

### Option 1: SSH Tunnel (Recommended)
```bash
# On the remote server (binds loopback only)
server$ npx ember-db postgres://user:pass@127.0.0.1:5432/prod --no-open

# On your laptop
laptop$ ssh -L 7777:127.0.0.1:7777 user@server
# Open http://127.0.0.1:7777
```

### Option 2: Direct `--host 0.0.0.0` with Mandatory Token Auth
```bash
server$ npx ember-db postgres://user:pass@127.0.0.1:5432/prod --host 0.0.0.0
# Prints: url: http://127.0.0.1:7777/?token=<random-token>
```
When `--host` is non-loopback:
- A `--token` is mandatory (auto-generated if omitted).
- Requests without `?token=` or a valid `ember_session` cookie receive `401 Unauthorized`.
- Tokens are verified with constant-time comparison (`subtle.ConstantTimeCompare`), failed attempts are rate-limited (`429`), and CORS is disabled by default.

### Option 3: Docker One-Liner
```bash
docker run --rm -p 7777:7777 -e EMBER_API_KEY="$EMBER_API_KEY" ghcr.io/nirikshak01/ember:v0.1.0 \
  postgres://user:pass@host.docker.internal:5432/mydb --host 0.0.0.0 --no-open
```

---

## Security Model

1. **Read-Only Query Guard (`internal/guard`):** SQL queries pass comment/string stripping and must be a single `SELECT` (or `WITH ... SELECT`), capped at `1,000` rows and `10s`. Postgres uses `BEGIN READ ONLY` + `SET LOCAL statement_timeout = 10000`; SQLite uses `mode=ro` + `PRAGMA query_only = ON`; MongoDB allows `find`/`aggregate` only and rejects `$out`/`$merge`.
2. **LLM Never Writes:** The agent only receives `list_sources`, `describe`, `query`, and `propose_change`. There is **no** apply tool for the model (verified in CI).
3. **PK-Scoped Human Apply:** `UPDATE` and `DELETE` without primary keys are refused. Writes execute only after explicit human confirmation via `POST /api/changes/apply`.

---

## Optional AI Configuration

```bash
export EMBER_BASE_URL=https://api.openai.com/v1
export EMBER_MODEL=gpt-4o-mini
export EMBER_API_KEY=sk-...
npx ember-db postgres://user:pass@localhost:5432/shop
```

Offline canned demo mode is isolated to `ember demo --offline`.

---

## CLI & MCP

| Command | Purpose |
| --- | --- |
| `ember <database-url>` | Open studio for `postgres://`, `mysql://`, `sqlite:`, `mongodb://`, or `.csv` |
| `ember demo [--offline]` | Launch seeded ~2,050-row SQLite shop database |
| `ember ask "SELECT ..." --format table\|json\|ui` | Run queries from the terminal |
| `ember token create\|list\|revoke` | Scoped HMAC tokens for embed mode |
| `ember embed` | Print `<script>` tag for Shadow DOM embed widget |
| `ember mcp` | Run stdio MCP server (`list_sources`, `describe`, `query`, `propose_change`) |

---

## License

[MIT](LICENSE)
