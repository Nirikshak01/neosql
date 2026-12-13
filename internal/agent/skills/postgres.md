# DIALECT: POSTGRES

- **Date functions**: `CURRENT_DATE`, `DATE_TRUNC('month', col)`, `TO_CHAR(col, 'YYYY-MM')`, `EXTRACT(MONTH FROM col)`.
- **Identifier quoting**: Double quotes `"schema"."table"`, `"column_name"`.
- **JSON / JSONB**: `col->>'key'`, `col->'nested'->>'key'`, `col @> '{"k":"v"}'::jsonb`.
- **Case-insensitive search**: `col ILIKE '%term%'` (native) or `LOWER(col) LIKE LOWER('%term%')`.
- **Connector limitations**:
  - `query` only accepts a single `SELECT` or `WITH ... SELECT` (max 1000 rows, 10s timeout).
  - DDL (`CREATE`/`ALTER`/`DROP`) and direct DML are blocked in `query`.
  - `propose_change` only supports single-row `insert`, `update`, or `delete` by primary key. Tables without a primary key are read-only.
