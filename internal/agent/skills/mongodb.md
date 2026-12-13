# DIALECT: MONGODB

- **Query format (NOT SQL)**: `query` statement MUST be a JSON object:
  `{"collection": "orders", "op": "find", "filter": {"status": "paid"}, "sort": {"created_at": -1}, "limit": 50}`
  or aggregation:
  `{"collection": "orders", "op": "aggregate", "pipeline": [{"$group": {"_id": "$status", "count": {"$sum": 1}}}]}`.
- **Date functions**: `$dateToString` in aggregation (`{"$dateToString": {"format": "%Y-%m", "date": "$created_at"}}`) or regex prefix `{"$regex": "^2026-12"}` for ISO string dates.
- **Identifier quoting**: Field paths in JSON strings (`"customer.name"`).
- **Case-insensitive search**: `{"field": {"$regex": "term", "$options": "i"}}`.
- **Connector limitations**:
  - SQL is NOT supported on MongoDB.
  - `$out` and `$merge` aggregation stages are blocked by the read-only guard.
  - No foreign-key joins are inferred in schema.
  - `propose_change` requires `"_id"` in `keys` for `update` and `delete`.
