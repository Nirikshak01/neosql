<p align="center">
  <img src="assets/banner.svg" alt="ember — Talk to any data. Get the right screen." width="100%" />
</p>

# ember

**Talk to any data. Get the right screen.**

Ember is a single static Go binary (`< 25 MB`) that connects to any database (SQLite, PostgreSQL, MySQL, MongoDB, or CSV), opens a keyboard-first web canvas powered by **OpenUI**, and turns every prompt or tapped chip into the right interface: KPI stat cards, charts, tables, live pinned dashboards, or an inline-editable grid.

Built with **streaming OpenUI Lang**, custom `defineComponent` + Zod 4 components (`EditableTable`, `ConfirmChange`, `StatRow`, `QueryDetails`, `SourceBadge`), `Query()` and `Mutation()` bindings, and the Shadow DOM embed widget.

---

## 10-Second Quickstart

```bash
curl -fsSL https://raw.githubusercontent.com/ember-db/ember/main/install.sh | bash
ember demo
```

Or build from source (Go 1.23+ & Node 20+, zero CGO, zero Docker):

```bash
cd web && npm install && npm run build && npm run build:embed && cd ..
CGO_ENABLED=0 go build -ldflags="-s -w" -o ember ./cmd/ember
./ember demo
```

---

## Architecture

```
  Your Data                       ember (one Go binary)                Where It Shows Up
┌──────────────┐               ┌───────────────────────────┐         ┌──────────────────┐
│ Postgres     │               │  Agent Loop (max 8 steps) │         │ Web UI (React +  │
│ MySQL        │◄── Guard ────►│  OpenUI prompt.txt embed  │─SSE/UI─►│ OpenUI Renderer) │
│ SQLite / CSV │  RO tx, 1000  │  4 read/propose tools     │         ├──────────────────┤
│ MongoDB      │  rows, 10s    │  (NO apply tool for LLM)  │         │ Shadow DOM Embed │
└──────────────┘               └────────────┬──────────────┘         ├──────────────────┤
                                            │ Human click only       │ CLI: ember ask   │
                                            ▼                        ├──────────────────┤
                                  POST /api/changes/apply            │ MCP: ember mcp   │
                                                                     └──────────────────┘
```

---

## Security Model (LLM Never Writes)

1. **Tool isolation:** The LLM only sees `list_sources`, `describe`, `query`, and `propose_change`. There is **no** `apply` tool in the model's toolset (verified by snapshot test).
2. **Read-only query guard (`internal/guard`):**
   - Rejects multi-statement queries (`;`), comments tricks, and non-`SELECT` statements (`DROP`, `DELETE`, `UPDATE`, `INSERT`, `ALTER`, `ATTACH`, `PRAGMA`, etc.).
   - Enforces a **1,000-row cap** and **10-second timeout**.
   - Postgres runs inside `BEGIN READ ONLY` with `SET LOCAL statement_timeout = 10000`.
   - SQLite read connections open with `mode=ro` and `PRAGMA query_only = ON`.
   - MongoDB allows `find` and `aggregate` only, rejecting `$out` and `$merge`.
3. **Human-in-the-loop writes:** `propose_change` computes a rolled-back `Preview` (before/after diff + affected row count). `POST /api/changes/apply` executes through a separate write connection only after explicit user confirmation. Unbounded `UPDATE` and `DELETE` without primary keys are refused.
4. **Loopback by default & `--no-samples`:** Binds `127.0.0.1` by default, never sends DSNs/credentials to the LLM, and `--no-samples` hides sample rows from the model.

---

## Embed Guide

Generate a scoped embed token and script tag:

```bash
ember token create --source demo --read-only --origin https://app.example.com --ttl 30d
ember embed --source demo --origin https://app.example.com
```

Paste into any HTML page:

```html
<script src="https://ember.example.com/embed.js" data-token="YOUR_TOKEN" data-theme="auto"></script>
<script>
  Ember.setContext({ accountId: "acct_42", plan: "pro" });
  Ember.onView(({ prompt, code }) => console.log("Rendered:", prompt));
  // Ember.ask("Show monthly revenue trend");
</script>
```

Iframe mode is available at `/embed?token=YOUR_TOKEN`, and React apps can import `EmberChat` from `web/src/embed/EmberChat.tsx`.

---

## CLI Reference

| Command | Description |
| --- | --- |
| `ember` | First-run wizard (paste a DSN or launch demo) |
| `ember demo` | Zero-config seeded SQLite shop database (~2,050 rows) |
| `ember connect <dsn\|file>` | Save `postgres://`, `mysql://`, `sqlite:`, `mongodb://`, or `.csv` |
| `ember serve` | Start HTTP server (`--port 7777 --host 127.0.0.1 --base-url --model --api-key-env --no-samples --read-only`) |
| `ember ask "question"` | Query from terminal (`--source --format ui\|table\|json`) |
| `ember token create\|list\|revoke` | Manage HMAC-signed scoped embed tokens |
| `ember embed` | Print `<script>` embed snippet |
| `ember mcp` | Run stdio MCP server (`list_sources`, `describe`, `query`, `propose_change`) |

---

## License

[MIT](LICENSE)
