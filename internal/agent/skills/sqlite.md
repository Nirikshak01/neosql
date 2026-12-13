# DIALECT: SQLITE

- **Date functions**: `date('now')`, `strftime('%Y-%m', col)`, `substr(col, 1, 7)` for ISO `YYYY-MM-DD` text dates.
- **Identifier quoting**: Double quotes `"table_name"`, `"column_name"` (backticks work too, prefer `"`).
- **JSON**: `json_extract(col, '$.key')` or `col->>'$.key'`.
- **Case-insensitive search**: `col LIKE '%term%'` (ASCII case-insensitive by default) or `LOWER(col) LIKE LOWER('%term%')`.
- **Connector limitations**:
  - `query` only accepts a single `SELECT` or `WITH ... SELECT` (max 1000 rows, 10s timeout).
  - Multi-statement SQL, `PRAGMA` writes, `ATTACH`, `INSERT`/`UPDATE`/`DELETE`/`CREATE`/`ALTER`/`DROP` are blocked in `query`.
  - `propose_change` only supports single-row `insert`, `update`, or `delete` by primary key. Tables without a primary key are read-only.
