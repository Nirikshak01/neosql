package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Nirikshak01/neosql-ui/demo"
	"github.com/Nirikshak01/neosql-ui/internal/connectors"
	"github.com/Nirikshak01/neosql-ui/internal/openuitui"
)

func TestAccuracyEval25(t *testing.T) {
	ctx := context.Background()
	conn, err := connectors.NewSQLiteConnector("demo", ":memory:", false)
	if err != nil {
		t.Fatalf("sqlite: %v", err)
	}
	defer conn.Close()
	if err := conn.ExecInit(ctx, demo.ShopSQL); err != nil {
		t.Fatalf("seed demo: %v", err)
	}

	reg := connectors.NewRegistry()
	reg.Add(conn)
	proposals := connectors.NewProposalStore()
	runner := &ToolRunner{Registry: reg, Proposals: proposals, NoSamples: true}

	queryScalar := func(sql string) string {
		t.Helper()
		res, err := conn.Query(ctx, sql)
		if err != nil {
			t.Fatalf("expected SQL failed (%s): %v", sql, err)
		}
		if len(res.Rows) == 0 || len(res.Rows[0]) == 0 || res.Rows[0][0] == nil {
			return ""
		}
		return fmt.Sprintf("%v", res.Rows[0][0])
	}

	renderScreen := func(src string) string {
		t.Helper()
		m := openuitui.NewModel(100, 30)
		m.SetQueryExecutor(func(source, statement string) (map[string]any, error) {
			res, err := conn.Query(ctx, statement)
			if err != nil {
				return nil, err
			}
			return map[string]any{
				"columns":    res.Columns,
				"rows":       res.Rows,
				"truncated":  res.Truncated,
				"elapsed_ms": res.ElapsedMs,
			}, nil
		})
		m.SetProposalLookup(func(id string) (openuitui.ProposalInfo, bool) {
			p, ok := proposals.Get(id)
			if !ok || p.Preview == nil {
				return openuitui.ProposalInfo{}, false
			}
			return openuitui.ProposalInfo{
				ChangeID:       p.ChangeID,
				Source:         p.Source,
				Op:             string(p.Preview.Change.Op),
				Target:         p.Preview.Change.Target,
				AffectedCount:  p.Preview.AffectedCount,
				CascadeDeletes: p.Preview.CascadeDeletes,
				Before:         p.Preview.Before,
				After:          p.Preview.After,
				Applied:        p.Applied,
			}, true
		})
		m.SetInput(src)
		m.Finalize()
		return m.View()
	}

	thisMonth := time.Now().Format("2006-01")
	latestMonth := queryScalar("SELECT MAX(substr(created_at, 1, 7)) FROM orders")

	type evalCase struct {
		name  string
		check func(t *testing.T)
	}

	cases := []evalCase{
		// 1-4: Totals
		{"01_total_customers", func(t *testing.T) {
			exp := queryScalar("SELECT COUNT(*) FROM customers")
			out := renderScreen(`q = Query("query", {"source": "demo", "statement": "SELECT COUNT(*) AS cnt FROM customers"}, {"columns": [], "rows": []})
root = Stack([StatRow([{"label": "Customers", "value": "" + q.rows[0].cnt, "highlight": true}])])`)
			if !strings.Contains(out, exp) {
				t.Fatalf("want %s in:\n%s", exp, out)
			}
		}},
		{"02_total_orders", func(t *testing.T) {
			exp := queryScalar("SELECT COUNT(*) FROM orders")
			out := renderScreen(`q = Query("query", {"source": "demo", "statement": "SELECT COUNT(*) AS cnt FROM orders"}, {"columns": [], "rows": []})
root = Stack([StatRow([{"label": "Orders", "value": "" + q.rows[0].cnt}])])`)
			if !strings.Contains(out, exp) {
				t.Fatalf("want %s in:\n%s", exp, out)
			}
		}},
		{"03_total_products", func(t *testing.T) {
			exp := queryScalar("SELECT COUNT(*) FROM products")
			out := renderScreen(`q = Query("query", {"source": "demo", "statement": "SELECT COUNT(*) AS cnt FROM products"}, {"columns": [], "rows": []})
root = Stack([StatRow([{"label": "Products", "value": "" + q.rows[0].cnt}])])`)
			if !strings.Contains(out, exp) {
				t.Fatalf("want %s in:\n%s", exp, out)
			}
		}},
		{"04_total_revenue", func(t *testing.T) {
			exp := queryScalar("SELECT CAST(ROUND(SUM(total_cents)/100.0, 0) AS INTEGER) FROM orders")
			out := renderScreen(`q = Query("query", {"source": "demo", "statement": "SELECT CAST(ROUND(SUM(total_cents)/100.0, 0) AS INTEGER) AS rev FROM orders"}, {"columns": [], "rows": []})
root = Stack([StatRow([{"label": "Revenue", "value": "₹" + q.rows[0].rev, "highlight": true}])])`)
			if !strings.Contains(out, exp) {
				t.Fatalf("want %s in:\n%s", exp, out)
			}
		}},

		// 5-8: Top N
		{"05_top5_customers", func(t *testing.T) {
			topName := queryScalar("SELECT c.name FROM customers c JOIN orders o ON o.customer_id = c.id GROUP BY c.id ORDER BY SUM(o.total_cents) DESC LIMIT 1")
			out := renderScreen(`q = Query("query", {"source": "demo", "statement": "SELECT c.name AS name, SUM(o.total_cents)/100 AS spent FROM customers c JOIN orders o ON o.customer_id = c.id GROUP BY c.id ORDER BY spent DESC LIMIT 5"}, {"columns": [], "rows": []})
root = Stack([Table([Col("Customer", q.rows.name), Col("Spent (₹)", q.rows.spent, "number")])])`)
			if !strings.Contains(out, topName) {
				t.Fatalf("want top customer %q in:\n%s", topName, out)
			}
		}},
		{"06_top3_products", func(t *testing.T) {
			topProd := queryScalar("SELECT p.name FROM products p JOIN order_items oi ON oi.product_id = p.id GROUP BY p.id ORDER BY SUM(oi.quantity * oi.unit_price_cents) DESC LIMIT 1")
			out := renderScreen(`q = Query("query", {"source": "demo", "statement": "SELECT p.name AS name, SUM(oi.quantity * oi.unit_price_cents)/100 AS rev FROM products p JOIN order_items oi ON oi.product_id = p.id GROUP BY p.id ORDER BY rev DESC LIMIT 3"}, {"columns": [], "rows": []})
root = Stack([BarChart(q.rows.name, [Series("Revenue (₹)", q.rows.rev)])])`)
			if !strings.Contains(out, topProd[:min(10, len(topProd))]) {
				t.Fatalf("want top product %q in:\n%s", topProd, out)
			}
		}},
		{"07_top5_categories", func(t *testing.T) {
			topCat := queryScalar("SELECT p.category FROM products p JOIN order_items oi ON oi.product_id = p.id GROUP BY p.category ORDER BY SUM(oi.quantity) DESC LIMIT 1")
			out := renderScreen(`q = Query("query", {"source": "demo", "statement": "SELECT p.category AS category, SUM(oi.quantity) AS qty FROM products p JOIN order_items oi ON oi.product_id = p.id GROUP BY p.category ORDER BY qty DESC LIMIT 5"}, {"columns": [], "rows": []})
root = Stack([Table([Col("Category", q.rows.category), Col("Qty", q.rows.qty, "number")])])`)
			if !strings.Contains(out, topCat) {
				t.Fatalf("want %q in:\n%s", topCat, out)
			}
		}},
		{"08_top3_countries", func(t *testing.T) {
			topCountry := queryScalar("SELECT country FROM customers GROUP BY country ORDER BY COUNT(*) DESC LIMIT 1")
			out := renderScreen(`q = Query("query", {"source": "demo", "statement": "SELECT country, COUNT(*) AS cnt FROM customers GROUP BY country ORDER BY cnt DESC LIMIT 3"}, {"columns": [], "rows": []})
root = Stack([PieChart(q.rows.country, q.rows.cnt)])`)
			if !strings.Contains(out, topCountry) {
				t.Fatalf("want %q in:\n%s", topCountry, out)
			}
		}},

		// 9-12: Month filters & "this month"
		{"09_this_month_offline_fallback", func(t *testing.T) {
			ag := NewAgent(runner, LLMConfig{Offline: true})
			raw, err := ag.Run(ctx, "demo", "give me a this month data", nil, nil, func(StreamEvent) {})
			if err != nil {
				t.Fatalf("offline run: %v", err)
			}
			out := renderScreen(raw)
			if !strings.Contains(out, thisMonth) || !strings.Contains(out, latestMonth) {
				t.Fatalf("expected thisMonth (%s) and latestMonth (%s) in:\n%s", thisMonth, latestMonth, out)
			}
		}},
		{"10_month_2026_10_count", func(t *testing.T) {
			exp := queryScalar("SELECT COUNT(*) FROM orders WHERE substr(created_at, 1, 7) = '2026-10'")
			out := renderScreen(`q = Query("query", {"source": "demo", "statement": "SELECT COUNT(*) AS cnt FROM orders WHERE substr(created_at, 1, 7) = '2026-10'"}, {"columns": [], "rows": []})
root = Stack([StatRow([{"label": "Oct 2026 Orders", "value": "" + q.rows[0].cnt}])])`)
			if !strings.Contains(out, exp) {
				t.Fatalf("want %s in:\n%s", exp, out)
			}
		}},
		{"11_month_2026_09_rev", func(t *testing.T) {
			exp := queryScalar("SELECT CAST(ROUND(SUM(total_cents)/100.0, 0) AS INTEGER) FROM orders WHERE substr(created_at, 1, 7) = '2026-09'")
			out := renderScreen(`q = Query("query", {"source": "demo", "statement": "SELECT CAST(ROUND(SUM(total_cents)/100.0, 0) AS INTEGER) AS rev FROM orders WHERE substr(created_at, 1, 7) = '2026-09'"}, {"columns": [], "rows": []})
root = Stack([StatRow([{"label": "Sep 2026 Rev", "value": "₹" + q.rows[0].rev}])])`)
			if !strings.Contains(out, exp) {
				t.Fatalf("want %s in:\n%s", exp, out)
			}
		}},
		{"12_monthly_trend", func(t *testing.T) {
			out := renderScreen(`q = Query("query", {"source": "demo", "statement": "SELECT substr(created_at, 1, 7) AS month, SUM(total_cents)/100 AS rev FROM orders GROUP BY month ORDER BY month"}, {"columns": [], "rows": []})
root = Stack([LineChart(q.rows.month, [Series("Revenue (₹)", q.rows.rev)])])`)
			if !strings.Contains(out, latestMonth) {
				t.Fatalf("want %s in:\n%s", latestMonth, out)
			}
		}},

		// 13-16: Joins
		{"13_join_orders_customers", func(t *testing.T) {
			expName := queryScalar("SELECT c.name FROM orders o JOIN customers c ON c.id = o.customer_id ORDER BY o.id LIMIT 1")
			out := renderScreen(`q = Query("query", {"source": "demo", "statement": "SELECT o.id AS id, c.name AS customer_name, o.status AS status FROM orders o JOIN customers c ON c.id = o.customer_id ORDER BY o.id LIMIT 5"}, {"columns": [], "rows": []})
root = Stack([Table([Col("ID", q.rows.id, "number"), Col("Customer", q.rows.customer_name), Col("Status", q.rows.status)])])`)
			if !strings.Contains(out, expName) {
				t.Fatalf("want %q in:\n%s", expName, out)
			}
		}},
		{"14_join_order_items_products", func(t *testing.T) {
			expProd := queryScalar("SELECT p.name FROM order_items oi JOIN products p ON p.id = oi.product_id ORDER BY oi.id LIMIT 1")
			out := renderScreen(`q = Query("query", {"source": "demo", "statement": "SELECT oi.id AS id, p.name AS product, oi.quantity AS qty FROM order_items oi JOIN products p ON p.id = oi.product_id ORDER BY oi.id LIMIT 5"}, {"columns": [], "rows": []})
root = Stack([Table([Col("ID", q.rows.id, "number"), Col("Product", q.rows.product), Col("Qty", q.rows.qty, "number")])])`)
			if !strings.Contains(out, expProd[:min(10, len(expProd))]) {
				t.Fatalf("want %q in:\n%s", expProd, out)
			}
		}},
		{"15_join_revenue_by_segment", func(t *testing.T) {
			expSeg := queryScalar("SELECT c.segment FROM customers c JOIN orders o ON o.customer_id = c.id GROUP BY c.segment ORDER BY SUM(o.total_cents) DESC LIMIT 1")
			out := renderScreen(`q = Query("query", {"source": "demo", "statement": "SELECT c.segment AS segment, SUM(o.total_cents)/100 AS rev FROM customers c JOIN orders o ON o.customer_id = c.id GROUP BY c.segment ORDER BY rev DESC"}, {"columns": [], "rows": []})
root = Stack([BarChart(q.rows.segment, [Series("Revenue (₹)", q.rows.rev)])])`)
			if !strings.Contains(out, expSeg) {
				t.Fatalf("want %q in:\n%s", expSeg, out)
			}
		}},
		{"16_orders_by_status", func(t *testing.T) {
			paidCnt := queryScalar("SELECT COUNT(*) FROM orders WHERE status = 'paid'")
			out := renderScreen(`q = Query("query", {"source": "demo", "statement": "SELECT status, COUNT(*) AS cnt FROM orders GROUP BY status ORDER BY cnt DESC"}, {"columns": [], "rows": []})
root = Stack([Table([Col("Status", q.rows.status), Col("Count", q.rows.cnt, "number")])])`)
			if !strings.Contains(out, paidCnt) {
				t.Fatalf("want paid count %s in:\n%s", paidCnt, out)
			}
		}},

		// 17-19: Empty results
		{"17_empty_country_zz", func(t *testing.T) {
			exp := queryScalar("SELECT COUNT(*) FROM customers WHERE country = 'ZZ'")
			if exp != "0" {
				t.Fatalf("expected 0, got %s", exp)
			}
			out := renderScreen(`q = Query("query", {"source": "demo", "statement": "SELECT id, name FROM customers WHERE country = 'ZZ'"}, {"columns": [], "rows": []})
root = Stack([@Count(q.rows) == 0 ? Callout("info", "No Results", "0 customers found in country ZZ.") : Table([Col("Name", q.rows.name)])])`)
			if !strings.Contains(out, "0 customers found") {
				t.Fatalf("want empty notice in:\n%s", out)
			}
		}},
		{"18_empty_future_month", func(t *testing.T) {
			out := renderScreen(`q = Query("query", {"source": "demo", "statement": "SELECT id FROM orders WHERE substr(created_at, 1, 7) = '2099-01'"}, {"columns": [], "rows": []})
root = Stack([@Count(q.rows) == 0 ? Callout("info", "No Orders", "No orders for 2099-01.") : Table([Col("ID", q.rows.id)])])`)
			if !strings.Contains(out, "No orders for 2099-01") {
				t.Fatalf("want empty notice in:\n%s", out)
			}
		}},
		{"19_empty_expensive_products", func(t *testing.T) {
			out := renderScreen(`q = Query("query", {"source": "demo", "statement": "SELECT name FROM products WHERE price_cents > 9999999"}, {"columns": [], "rows": []})
root = Stack([@Count(q.rows) == 0 ? TextContent("No matching products found.") : Table([Col("Name", q.rows.name)])])`)
			if !strings.Contains(out, "No matching products found") {
				t.Fatalf("want empty message in:\n%s", out)
			}
		}},

		// 20-23: Add, Edit, Delete, Cascade
		{"20_propose_add_customer", func(t *testing.T) {
			resJSON, err := runner.Execute(ctx, "propose_change", `{"source":"demo","change":{"op":"insert","target":"customers","values":{"id":999,"name":"Test Buyer","email":"tb999@example.com","country":"IN","segment":"pro","created_at":"2026-12-13"}}}`)
			if err != nil {
				t.Fatalf("propose insert: %v", err)
			}
			var outMap map[string]any
			_ = json.Unmarshal([]byte(resJSON), &outMap)
			cid := outMap["change_id"].(string)
			out := renderScreen(fmt.Sprintf(`root = Stack([ConfirmChange(%q, "demo", "insert", "customers", 1, "Add Test Buyer")])`, cid))
			if !strings.Contains(out, "Test Buyer") || !strings.Contains(out, "Apply") {
				t.Fatalf("expected ConfirmChange card with Test Buyer, got:\n%s", out)
			}
		}},
		{"21_propose_edit_order", func(t *testing.T) {
			resJSON, err := runner.Execute(ctx, "propose_change", `{"source":"demo","change":{"op":"update","target":"orders","keys":{"id":1},"values":{"status":"paid"}}}`)
			if err != nil {
				t.Fatalf("propose update: %v", err)
			}
			var outMap map[string]any
			_ = json.Unmarshal([]byte(resJSON), &outMap)
			cid := outMap["change_id"].(string)
			out := renderScreen(fmt.Sprintf(`root = Stack([ConfirmChange(%q, "demo", "update", "orders", 1, "Mark order 1 paid")])`, cid))
			if !strings.Contains(out, "UPDATE on demo.orders") || !strings.Contains(out, "Apply") {
				t.Fatalf("expected ConfirmChange update card, got:\n%s", out)
			}
		}},
		{"22_propose_delete_order_item", func(t *testing.T) {
			resJSON, err := runner.Execute(ctx, "propose_change", `{"source":"demo","change":{"op":"delete","target":"order_items","keys":{"id":1}}}`)
			if err != nil {
				t.Fatalf("propose delete: %v", err)
			}
			var outMap map[string]any
			_ = json.Unmarshal([]byte(resJSON), &outMap)
			cid := outMap["change_id"].(string)
			out := renderScreen(fmt.Sprintf(`root = Stack([ConfirmChange(%q, "demo", "delete", "order_items", 1, "Delete item 1")])`, cid))
			if !strings.Contains(out, "DELETE on demo.order_items") {
				t.Fatalf("expected ConfirmChange delete card, got:\n%s", out)
			}
		}},
		{"23_propose_delete_customer_fk_linked", func(t *testing.T) {
			_, err := runner.Execute(ctx, "propose_change", `{"source":"demo","change":{"op":"delete","target":"customers","keys":{"id":1}}}`)
			if err == nil || !strings.Contains(err.Error(), "FOREIGN KEY") {
				t.Fatalf("expected FOREIGN KEY constraint error on customer with linked orders, got: %v", err)
			}
			out := renderScreen(fmt.Sprintf(`root = Stack([Callout("error", "Cannot Delete Customer #1", %q)])`, err.Error()))
			if !strings.Contains(out, "FOREIGN KEY") {
				t.Fatalf("expected FK explanation in Callout, got:\n%s", out)
			}
		}},

		// 24-25: Duplicate names
		{"24_duplicate_name_chloe_smith", func(t *testing.T) {
			cnt := queryScalar("SELECT COUNT(*) FROM customers WHERE name = 'Chloe Smith'")
			if cnt != "2" {
				t.Fatalf("expected 2 Chloe Smith rows in demo.sql, got %s", cnt)
			}
			out := renderScreen(`q = Query("query", {"source": "demo", "statement": "SELECT id, name, email, country FROM customers WHERE name = 'Chloe Smith' ORDER BY id"}, {"columns": [], "rows": []})
root = Stack([Callout("warning", "Multiple Matches", "Found " + @Count(q.rows) + " customers named Chloe Smith. Pick an ID."), Table([Col("ID", q.rows.id, "number"), Col("Name", q.rows.name), Col("Email", q.rows.email), Col("Country", q.rows.country)])])`)
			if !strings.Contains(out, "32") || !strings.Contains(out, "34") || !strings.Contains(out, "Found 2") {
				t.Fatalf("expected both Chloe Smith IDs (32, 34) and count 2, got:\n%s", out)
			}
		}},
		{"25_duplicate_prefix_aarav", func(t *testing.T) {
			cnt := queryScalar("SELECT COUNT(*) FROM customers WHERE name LIKE 'Aarav%'")
			out := renderScreen(`q = Query("query", {"source": "demo", "statement": "SELECT id, name, segment FROM customers WHERE name LIKE 'Aarav%' ORDER BY id LIMIT 10"}, {"columns": [], "rows": []})
root = Stack([StatRow([{"label": "Aarav Matches", "value": "" + @Count(q.rows)}]), Table([Col("ID", q.rows.id, "number"), Col("Name", q.rows.name), Col("Segment", q.rows.segment)])])`)
			if !strings.Contains(out, "Aarav") {
				t.Fatalf("expected Aarav matches (SQL count=%s) in:\n%s", cnt, out)
			}
		}},
	}

	passed := 0
	for _, tc := range cases {
		ok := t.Run(tc.name, tc.check)
		if ok {
			passed++
		}
	}
	t.Logf("Phase 3 Accuracy Eval Pass Rate: %d/%d (%.1f%%)", passed, len(cases), float64(passed)*100.0/float64(len(cases)))
	if passed != len(cases) {
		t.Fatalf("accuracy eval pass rate %d/%d < 100%%", passed, len(cases))
	}
}
