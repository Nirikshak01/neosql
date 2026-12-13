<p align="center">
  <img src="assets/banner.svg" alt="neosql — Pure Terminal Database Studio + OpenUI" width="100%" />
</p>

# neosql (`neosql-ui`)

**One command. Any database. Pure terminal studio + OpenUI.**

`neosql` (`neosql-ui` on npm) is a single static Go binary (`CGO_ENABLED=0`) that attaches to **PostgreSQL, MySQL, SQLite, MongoDB, or CSV** and launches a clean, keyboard-first **Terminal UI (TUI)** directly in your terminal — zero browser, zero HTTP server. Works 100% offline with **no LLM configured**; when an OpenAI-compatible or Thesys OpenUI key is set, a full-height left-pane AI chat streams **OpenUI Lang** into interactive terminal dashboards, charts, `Steps` diagrams, and PK-verified `ConfirmChange` diff approvals.

---

## 10-Second Quickstart

```bash
# Attach directly to Postgres, MySQL, SQLite, MongoDB, or CSV
npx neosql-ui postgres://user:pass@localhost:5432/mydb
npx neosql-ui ./store.db

# Zero-config seeded shop database (2,050+ rows)
neosql demo
neosql demo --offline
```

---

## Split-Pane TUI

- **Left Pane (~36% width, collapsible with `b`):** Full-height **AI Chat Interface** (`Enter` sends, `Shift+Enter` / `Alt+Enter` / `Ctrl+J` inserts newline, `PgUp`/`PgDn` or mouse click recalls previous session prompts).
- **Right Pane (~64% width) — 2 Tabs:**
  - **`[1] Dashboard`:** Top KPI cards for every table (`row_count`), interactive 50-row grid with `PK*`/`FK→` badges, sort (`s`), filter (`/` + `Esc` clear), inline edit (`e`), add (`a`), delete (`d`) → Before/After diff (`v`) → PK-scoped Apply (`y`) / Undo (`u`), FK jump (`g`), refresh (`r`), CSV/JSON export (`x`/`X`), plus live previews of all other tables below.
  - **`[2] OpenUI`:** Streaming OpenUI Lang terminal renderer supporting `Stack`, `Card`, `StatRow`, `Table`/`Col`, `EditableTable`, `BarChart` (`█` bars), `LineChart`, `PieChart`, `Steps`, `Diagram`, `Form`/`Select`/`RadioGroup`/`Button`, `QueryDetails` (real execution metrics), and `ConfirmChange` (strictly resolved from `ProposalStore` by `change_id`, with `ON DELETE CASCADE` child counts and single-apply stale-row protection).

---

## Keyboard Shortcuts

| Key | Action |
| --- | --- |
| `1` / `2` | Switch tabs (`[1] Dashboard` / `[2] OpenUI`) |
| `Tab` / `c` | Toggle focus between AI Chat and Right Pane |
| `b` | Collapse / expand AI Chat pane |
| `t` / `[` / `]` | Switch active table on Dashboard |
| `↑↓←→` or `hjkl` | Navigate grid cells / OpenUI interactive widgets |
| `n` / `p` | Next / previous 50-row page |
| `s` / `/` / `r` | Sort column / Filter (`Esc` clears) / Refresh all tables |
| `e` / `a` / `d` | Edit cell / Add row / Delete row (requires PK) |
| `v` / `u` | View Before/After diff & Apply (`y`) / Undo last change |
| `g` / `Enter` | Jump to referenced Foreign Key row |
| `x` / `X` | Export active table to CSV / JSON |
| `Enter` / `Shift+Enter` | Send AI prompt / Newline in AI Chat |
| `PgUp` / `PgDn` | Recall previous AI prompt or scroll |
| `?` / `q` | Toggle help / Quit |

---

## Security & Privacy Model

1. **Credentials Never Saved in Plaintext:** `neosql connect` stores DSNs in the **OS keyring** (`go-keyring`). On headless servers without a keyring, it encrypts with **Argon2id + AES-256-GCM** using a passphrase (`NEOSQL_PASSPHRASE` or prompt).
2. **Remote TLS Verification Default ON:** Remote PostgreSQL (`sslmode=verify-full`) and MySQL (`tls=true`) enforce certificate verification by default. Pass `--insecure-tls` only if explicitly needed (logs a warning).
3. **Zero Credential Leaks:** Passwords, DSNs, and API keys are redacted (`***`) before appearing in logs, errors, or LLM tool responses.
4. **What Goes to the LLM:** By default, **sample rows are OFF** (`--include-samples` to opt in). **Schema metadata and `query` tool results are sent to your configured LLM** when you use AI Chat (clearly shown in the AI pane).
5. **Read-Only Guard & Human-Only Writes:** `internal/guard` enforces single `SELECT` / `WITH ... SELECT` (1,000-row cap, 10s timeout; Mongo `find`/`aggregate` without `$out`/`$merge`). The LLM has **no** `apply` tool. Every `ConfirmChange` renders from `ProposalStore` by `change_id`, expires after TTL, checks for stale-row modifications, shows `ON DELETE CASCADE` counts, applies at most once, and logs to `~/.neosql/audit.jsonl`.

---

## 2-Minute Demo Script

1. **0:00 – 0:25 | Attach to a live database (zero LLM needed):**
   ```fish
   neosql ./store.db
   ```
   Show `[1] Dashboard` with all 5 KPI cards (`categories`, `customers`, `order_items`, `orders`, `products`) and live table previews. Press `t` to switch tables, `/` to filter, `Esc` to clear.
2. **0:25 – 0:55 | Live AI OpenUI Dashboard (`c` -> prompt):**
   Press `c` and run:
   `Show total revenue, total orders, and total products in a StatRow, plus a BarChart of revenue by category.`
   Show `[2] OpenUI` streaming real `Query()` numbers, `█` bars, and real `QueryDetails` execution time.
3. **0:55 – 1:30 | Safe AI Mutation (`ConfirmChange`) + Live Storefront Sync:**
   Ask: `Propose updating order #23 status to shipped.`
   Show the red/green diff card resolved from `ProposalStore`, press `Enter` on `[ Apply ]` → card turns into `✓ Applied`, Dashboard refreshes, and the storefront reflects `shipped` immediately.
4. **1:30 – 2:00 | Wrap-up:**
   Press `1` to confirm updated row count on Dashboard and show `~/.neosql/audit.jsonl` audit trail.

---

## License

[MIT](LICENSE)
