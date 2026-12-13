package guard

import "testing"

func TestValidateSQL_AllowsValidSelects(t *testing.T) {
	valid := []string{
		"SELECT * FROM customers",
		"select id, name from orders where status = 'DROP TABLE users';",
		"  WITH top AS (SELECT * FROM orders LIMIT 10) SELECT * FROM top  ",
		"/* leading comment */ SELECT count(*) FROM products -- trailing",
		"SELECT 'DELETE FROM orders' AS note FROM customers",
	}
	for _, q := range valid {
		if _, err := ValidateSQL(q); err != nil {
			t.Errorf("expected valid query %q, got error: %v", q, err)
		}
	}
}

func TestValidateSQL_RejectsWritesAndTricks(t *testing.T) {
	invalid := []string{
		"",
		"   -- only comment",
		"DROP TABLE customers",
		"DELETE FROM orders WHERE id = 1",
		"UPDATE customers SET email = 'x' WHERE id = 1",
		"INSERT INTO customers (name) VALUES ('a')",
		"ALTER TABLE customers ADD COLUMN x TEXT",
		"CREATE TABLE evil (id INT)",
		"TRUNCATE TABLE orders",
		"PRAGMA table_info(customers)",
		"ATTACH DATABASE '/tmp/x.db' AS x",
		"SELECT * FROM customers; DROP TABLE customers",
		"SELECT 1; --\nDELETE FROM orders",
		"/* comment */ DROP TABLE customers",
		"SELECT/*comment*/1;UPDATE customers SET name='a'",
		"WITH cte AS (DELETE FROM orders RETURNING *) SELECT * FROM cte",
		"SELECT * INTO new_table FROM customers",
	}
	for _, q := range invalid {
		if _, err := ValidateSQL(q); err == nil {
			t.Errorf("expected error for dangerous query %q, got nil", q)
		}
	}
}

func TestValidateMongo(t *testing.T) {
	if err := ValidateMongo("find", `{"status":"paid"}`); err != nil {
		t.Errorf("expected valid find, got %v", err)
	}
	if err := ValidateMongo("aggregate", `[{"$match":{"status":"paid"}},{"$group":{"_id":"$city","total":{"$sum":1}}}]`); err != nil {
		t.Errorf("expected valid aggregate, got %v", err)
	}
	if err := ValidateMongo("aggregate", `[{"$match":{}},{"$out":"evil"}]`); err == nil {
		t.Errorf("expected $out to be rejected")
	}
	if err := ValidateMongo("aggregate", `[{"$merge":{"into":"evil"}}]`); err == nil {
		t.Errorf("expected $merge to be rejected")
	}
	if err := ValidateMongo("deleteMany", `{}`); err == nil {
		t.Errorf("expected deleteMany to be rejected")
	}
}

func TestValidateSQL_BypassAttempts(t *testing.T) {
	bypasses := []string{
		"\ufeffDELETE FROM customers",
		"/*!50000 DROP TABLE customers */",
		"DO $$ BEGIN DELETE FROM customers; END $$",
		"SELECT * FROM customers FOR UPDATE",
		"COPY customers TO '/tmp/out.csv'",
		"CALL dangerous_proc()",
		"EXPLAIN DELETE FROM customers",
		"SELECT $$a;b$$; DROP TABLE customers",
		"WITH x AS (UPDATE orders SET status='x' RETURNING *) SELECT * FROM x",
	}
	for _, q := range bypasses {
		if _, err := ValidateSQL(q); err == nil {
			t.Errorf("BYPASS VULNERABILITY: expected %q to be rejected", q)
		}
	}
}
