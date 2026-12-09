# Ember — 90-Second Demo Script

> **"Talk to any data. Get the right screen."**

### 0:00 – 0:15 · Zero-config launch (`ember demo`)
```bash
ember demo
```
- Opens `http://127.0.0.1:7777` with the seeded `shop.sql` SQLite database (`customers`, `products`, `orders`, `order_items` — ~2,050 rows).
- Point out the empty state: connected source badge (`demo · sqlite`) and 5 schema-generated suggestion chips.

### 0:15 – 0:30 · Tap a chip, get a chart
- Tap **"Revenue by category"**.
- Ember streams OpenUI Lang progressively over SSE (`<Renderer isStreaming />`).
- A `BarChart` renders with a collapsed **"How I got this"** (`QueryDetails`) block showing the exact SQL and query time in milliseconds.

### 0:30 – 0:45 · Pin as a live dashboard
- Click **Pin** in the top bar.
- The view saves to `~/.ember/views/` and appears in the left rail under **Pinned Views**.
- Click it to reopen instantly — live `Query()` views re-run against `/api/tools/query` with zero LLM calls.

### 0:45 – 1:05 · Edit a row, see the diff, confirm
- Tap **Edit data** (or the **"Edit customers"** chip).
- Click any cell in `EditableTable`, edit a value, press `Enter`.
- Sticky bar appears: **"1 change pending"** -> click **Review & Apply**.
- `ConfirmChange` sheet displays Before/After JSON diff and `1 row(s) affected`.
- Click **Apply** -> toast confirms with an **Undo** button.

### 1:05 – 1:20 · Embed in any HTML page with one script tag
```bash
ember embed --source demo --origin "*"
```
- Paste the `<script src='http://127.0.0.1:7777/embed.js' data-token='...' data-theme='auto'></script>` tag into any plain `.html` page.
- Click the floating Ember button -> Shadow DOM panel opens with the exact same OpenUI renderer and `Ember.ask()` / `Ember.setContext()` JS API.

### 1:20 – 1:30 · Connect a real Postgres database
```bash
ember connect postgres://user:pass@localhost:5432/prod --name prod
ember serve
```
- Same canvas, same read-only SQL guard (`BEGIN READ ONLY` + `statement_timeout`), same human-confirmed edits.
