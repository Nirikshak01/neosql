# DIALECT: MYSQL

- **Date functions**: `CURDATE()`, `DATE_FORMAT(col, '%Y-%m')`, `YEAR(col)`, `MONTH(col)`.
- **Identifier quoting**: Backticks `` `table_name` ``, `` `column_name` ``.
- **JSON**: `JSON_UNQUOTE(JSON_EXTRACT(col, '$.key'))` or `col->>'$.key'`.
- **Case-insensitive search**: `col LIKE '%term%'` (case-insensitive under default `utf8mb4_general_ci`/`0900_ai_ci`) or `LOWER(col) LIKE LOWER('%term%')`.
- **Connector limitations**:
  - `query` only accepts a single `SELECT` or `WITH ... SELECT` (max 1000 rows, 10s timeout).
  - DDL (`CREATE`/`ALTER`/`DROP`) and direct DML are blocked in `query`.
  - `propose_change` only supports single-row `insert`, `update`, or `delete` by primary key. Tables without a primary key are read-only.
