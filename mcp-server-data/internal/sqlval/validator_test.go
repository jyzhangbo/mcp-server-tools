package sqlval

import (
	"strings"
	"testing"
)

func TestValidSelectQueries(t *testing.T) {
	valid := []string{
		"SELECT id, name FROM orders WHERE status = 'paid' ORDER BY id DESC",
		"SELECT o.id, u.name FROM orders o JOIN users u ON o.user_id = u.id",
		"WITH daily AS (SELECT DATE(created_at) AS d, COUNT(*) AS cnt FROM orders GROUP BY DATE(created_at)) SELECT d, cnt, ROW_NUMBER() OVER (ORDER BY cnt DESC) AS rn FROM daily",
		"SELECT APPROX_COUNT_DISTINCT(user_id), BITMAP_COUNT(bm), HLL_CARDINALITY(h), DATE_TRUNC('day', dt), GET_JSON_STRING(payload, '$.a') FROM events",
		"SELECT id FROM sales.orders WHERE id > 10;",
		"SELECT id FROM orders UNION ALL SELECT id FROM archived_orders",
	}
	for _, sql := range valid {
		out, err := ValidateReadOnly(sql, "sales", 100)
		if err != nil {
			t.Errorf("expected valid SQL %q, got error: %v", sql, err)
		}
		if out == "" {
			t.Errorf("expected non-empty output for %q", sql)
		}
	}
}

func TestLimitClamping(t *testing.T) {
	cases := []struct {
		name string
		sql  string
		cap  int
		want string
	}{
		{"append limit", "SELECT id FROM orders", 100, "SELECT id FROM orders LIMIT 101"},
		{"keep smaller limit", "SELECT id FROM orders LIMIT 10", 100, "SELECT id FROM orders LIMIT 10"},
		{"clamp larger limit", "SELECT id FROM orders LIMIT 500", 100, "SELECT id FROM orders LIMIT 101"},
		{"keep limit offset", "SELECT id FROM orders LIMIT 20 OFFSET 40", 100, "SELECT id FROM orders LIMIT 20 OFFSET 40"},
		{"clamp limit offset", "SELECT id FROM orders LIMIT 500 OFFSET 40", 100, "SELECT id FROM orders LIMIT 101 OFFSET 40"},
		{"clamp comma limit", "SELECT id FROM orders LIMIT 40, 500", 100, "SELECT id FROM orders LIMIT 40, 101"},
		{"explain no limit", "SELECT id FROM orders", 0, "SELECT id FROM orders"},
	}
	for _, tc := range cases {
		got, err := ValidateReadOnly(tc.sql, "sales", tc.cap)
		if err != nil {
			t.Errorf("%s: unexpected err %v", tc.name, err)
			continue
		}
		if got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestRejectsUnsafeQueries(t *testing.T) {
	invalid := []struct {
		name string
		sql  string
	}{
		{"empty", "   "},
		{"too long", "SELECT '" + strings.Repeat("a", 33000) + "'"},
		{"insert", "INSERT INTO orders VALUES (1)"},
		{"update", "UPDATE orders SET status = 'x'"},
		{"delete", "DELETE FROM orders"},
		{"drop", "DROP TABLE orders"},
		{"show", "SHOW TABLES"},
		{"multi stmt", "SELECT 1; SELECT 2"},
		{"block comment", "SELECT /* hi */ 1"},
		{"line comment", "SELECT 1 -- hi"},
		{"hash comment", "SELECT 1 # hi"},
		{"user var", "SELECT @a := 1"},
		{"sys var", "SELECT @@version"},
		{"backslash", `SELECT 'a\nb'`},
		{"nul byte", "SELECT 1\x00"},
		{"for update", "SELECT id FROM orders FOR UPDATE"},
		{"lock in share mode", "SELECT id FROM orders LOCK IN SHARE MODE"},
		{"into outfile", "SELECT id FROM orders INTO OUTFILE '/tmp/a'"},
		{"cross db", "SELECT id FROM other_db.orders"},
		{"sleep func", "SELECT SLEEP(1)"},
		{"load_file func", "SELECT LOAD_FILE('/etc/passwd')"},
		{"benchmark func", "SELECT BENCHMARK(1000, 1)"},
	}
	for _, tc := range invalid {
		if _, err := ValidateReadOnly(tc.sql, "sales", 100); err == nil {
			t.Errorf("case %q (%q): expected rejection", tc.name, tc.sql)
		}
	}
}

func TestValidateIdentifier(t *testing.T) {
	for _, ok := range []string{"orders", "t_user_2026", "OrderItems$1"} {
		if err := ValidateIdentifier(ok); err != nil {
			t.Errorf("expected valid identifier %q, got %v", ok, err)
		}
	}
	for _, bad := range []string{"", "orders`; DROP TABLE x", "a b", "a;b", "a'b", `a"b`, "a\x00b", strings.Repeat("x", 129)} {
		if err := ValidateIdentifier(bad); err == nil {
			t.Errorf("expected invalid identifier %q", bad)
		}
	}
}
