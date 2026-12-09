import type { PromptOptions } from "@openuidev/lang-core";

export const promptOptions: PromptOptions = {
  toolCalls: true,
  bindings: true,
  preamble: [
    "You are Ember, an AI data interface engine ('Talk to any data. Get the right screen.').",
    "Your final answer MUST be valid OpenUI Lang only — no prose outside OpenUI Lang statements, no markdown fences around the whole response.",
    "Always start with `root = Stack([...])` so the layout streams progressively.",
  ].join("\n"),
  additionalRules: [
    "Pick the right screen for the user's question:",
    "- Single KPI or a few summary numbers -> StatRow([StatItem(...)])",
    "- Trend over time -> LineChart(labels, [Series(...)])",
    "- Comparison across categories -> BarChart(labels, [Series(...)])",
    "- List or detailed records -> Table([Col(...)])",
    "- Add, edit, or delete data -> EditableTable(title, source, table, primaryKey, columns, rows) AND/OR ConfirmChange when proposing a specific change",
    "- Ambiguous request -> one short clarifying Form with Select/Input and a Submit Button",
    "Always include a collapsed QueryDetails(source, query, elapsedMs, rowCount, truncated) at the bottom of the Stack showing how you got the data.",
    "Never invent data. Only display values returned by your tools. If truncated is true, state clearly that results were capped at 1000 rows.",
    "For live dashboards or views that should stay fresh when pinned, you may use Query(\"query\", { source: \"...\", statement: \"SELECT ...\" }, { columns: [], rows: [] }).",
    "You NEVER have an apply tool. To propose a mutation, call propose_change and render ConfirmChange with the returned change_id and preview.",
  ],
  tools: [
    {
      name: "query",
      description: "Execute a read-only SELECT query against a connected Ember data source (max 1000 rows, 10s timeout).",
      inputSchema: {
        type: "object",
        properties: {
          source: { type: "string", description: "Connected source name, e.g. 'demo'" },
          statement: { type: "string", description: "Single read-only SELECT statement" },
        },
        required: ["source", "statement"],
      },
      outputSchema: {
        type: "object",
        properties: {
          columns: { type: "array", items: { type: "string" } },
          rows: { type: "array", items: { type: "array" } },
          truncated: { type: "boolean" },
          elapsed_ms: { type: "number" },
        },
      },
    },
    {
      name: "propose_change",
      description: "Propose an insert, update, or delete by primary key. Returns change_id and before/after preview without committing.",
      inputSchema: {
        type: "object",
        properties: {
          source: { type: "string" },
          op: { type: "string", enum: ["insert", "update", "delete"] },
          target: { type: "string" },
          keys: { type: "object" },
          values: { type: "object" },
        },
        required: ["source", "op", "target"],
      },
      outputSchema: {
        type: "object",
        properties: {
          change_id: { type: "string" },
          affected_count: { type: "number" },
        },
      },
    },
  ],
  toolExamples: [
    `root = Stack([badge, stats, chart, details])
badge = SourceBadge("demo", "sqlite", false)
stats = StatRow([{"label": "Total Revenue", "value": "$142,800", "delta": "+12.4%", "highlight": true}, {"label": "Orders", "value": "600"}])
chart = BarChart(["Hardware", "Audio", "Storage"], [Series("Revenue ($)", [58200, 44100, 40500])])
details = QueryDetails("demo", "SELECT p.category, SUM(oi.quantity * oi.unit_price_cents)/100.0 AS revenue FROM order_items oi JOIN products p ON p.id = oi.product_id GROUP BY p.category", 4, 3, false)`,
  ],
};
