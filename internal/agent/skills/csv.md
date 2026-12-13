# DIALECT: CSV

- **Execution engine**: CSV files are loaded into an in-memory SQLite table with an auto-generated `_row_id` primary key.
- **Types**: All CSV columns are stored as `TEXT`. Always use `CAST(col AS REAL)` or `CAST(col AS INTEGER)` before numeric `SUM`, `AVG`, `MIN`, `MAX`, or numeric `ORDER BY`.
- **Date functions**: `substr(col, 1, 7)` or `strftime('%Y-%m', col)`.
- **Identifier quoting**: Double quotes `"column name"` (especially for headers with spaces).
- **Case-insensitive search**: `col LIKE '%term%'` or `LOWER(col) LIKE LOWER('%term%')`.
- **Connector limitations**:
  - Edits (`insert`/`update`/`delete`) apply ONLY to the in-memory SQLite session and are **NOT written back to the CSV file on disk**. Inform the user if they ask to save back to the CSV file.
  - Single `SELECT` / `WITH ... SELECT` only in `query` (max 1000 rows).
