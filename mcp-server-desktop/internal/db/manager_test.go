package db

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"io"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"mcp-server-desktop/internal/config"
)

type recordedQuery struct {
	query string
	args  []driver.NamedValue
}

type stubState struct {
	mu      sync.Mutex
	queries []recordedQuery
	cols    []string
	rows    [][]driver.Value
	closed  int
}

func (s *stubState) record(q string, args []driver.NamedValue) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.queries = append(s.queries, recordedQuery{query: q, args: args})
}

type stubDriver struct{ state *stubState }
type stubConn struct{ state *stubState }
type stubRows struct {
	cols []string
	rows [][]driver.Value
	idx  int
}

func (d *stubDriver) Open(name string) (driver.Conn, error) { return &stubConn{state: d.state}, nil }
func (c *stubConn) Prepare(query string) (driver.Stmt, error) {
	return nil, driver.ErrSkip
}
func (c *stubConn) Close() error {
	c.state.mu.Lock()
	c.state.closed++
	c.state.mu.Unlock()
	return nil
}
func (c *stubConn) Begin() (driver.Tx, error) { return nil, driver.ErrSkip }
func (c *stubConn) ExecContext(_ context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	c.state.record(query, args)
	return driver.RowsAffected(0), nil
}
func (c *stubConn) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	c.state.record(query, args)
	c.state.mu.Lock()
	cols := append([]string(nil), c.state.cols...)
	rows := append([][]driver.Value(nil), c.state.rows...)
	c.state.mu.Unlock()
	return &stubRows{cols: cols, rows: rows}, nil
}
func (r *stubRows) Columns() []string { return r.cols }
func (r *stubRows) Close() error      { return nil }
func (r *stubRows) Next(dest []driver.Value) error {
	if r.idx >= len(r.rows) {
		return io.EOF
	}
	copy(dest, r.rows[r.idx])
	r.idx++
	return nil
}

func openStubDB(t *testing.T, state *stubState) *sql.DB {
	t.Helper()
	drvName := "stub_" + strings.ReplaceAll(t.Name(), "/", "_")
	sql.Register(drvName, &stubDriver{state: state})
	db, err := sql.Open(drvName, "")
	if err != nil {
		t.Fatalf("sql.Open stub: %v", err)
	}
	return db
}

func TestMySQLAdapterReadOnlyFlow(t *testing.T) {
	state := &stubState{
		cols: []string{"id", "name"},
		rows: [][]driver.Value{
			{[]byte("1"), []byte("alice")},
			{[]byte("2"), []byte("bob")},
			{[]byte("3"), []byte("charlie")},
		},
	}
	sqlDB := openStubDB(t, state)
	defer sqlDB.Close()

	adapter := newMySQLAdapterWithDB(config.ConnectionConfig{
		Name:           "prod-mysql",
		Type:           config.DBTypeMySQL,
		Database:       "sales",
		QueryTimeoutMs: 5000,
		MaxRows:        100,
	}, sqlDB)

	res, err := adapter.Query(context.Background(), "SELECT id, name FROM orders", 2)
	if err != nil {
		t.Fatalf("Query failed: %v", err)
	}
	if !res.Truncated || res.RowCount != 2 || res.Connection != "prod-mysql" {
		t.Fatalf("unexpected result: %+v", res)
	}
	if res.Rows[0][0] != "1" || res.Rows[0][1] != "alice" {
		t.Fatalf("unexpected row values: %+v", res.Rows[0])
	}

	var sawTimeout, sawTx, sawRollback bool
	for _, q := range state.queries {
		if strings.Contains(q.query, "SET SESSION max_execution_time = 5000") {
			sawTimeout = true
		}
		if strings.Contains(q.query, "START TRANSACTION READ ONLY") {
			sawTx = true
		}
		if strings.EqualFold(strings.TrimSpace(q.query), "ROLLBACK") {
			sawRollback = true
		}
	}
	if !sawTimeout || !sawTx || !sawRollback {
		t.Fatalf("expected MySQL read-only sequence, got queries: %+v", state.queries)
	}
}

func TestStarRocksAdapterFlow(t *testing.T) {
	state := &stubState{
		cols: []string{"Table", "Non_unique", "Key_name", "Seq_in_index", "Column_name", "Collation", "Cardinality", "Sub_part", "Packed", "Null", "Index_type", "Comment"},
		rows: [][]driver.Value{
			{[]byte("orders"), []byte("1"), []byte("idx_uid"), []byte("1"), []byte("user_id"), nil, nil, nil, nil, []byte("YES"), []byte("BITMAP"), []byte("")},
		},
	}
	sqlDB := openStubDB(t, state)
	defer sqlDB.Close()

	adapter := newStarRocksAdapterWithDB(config.ConnectionConfig{
		Name:           "bi-sr",
		Type:           config.DBTypeStarRocks,
		Database:       "analytics",
		QueryTimeoutMs: 5500,
		MaxRows:        100,
	}, sqlDB)

	res, err := adapter.ListIndexes(context.Background(), "orders")
	if err != nil {
		t.Fatalf("ListIndexes failed: %v", err)
	}
	wantFields := []string{"INDEX_NAME", "COLUMN_NAME", "SEQ_IN_INDEX", "IS_UNIQUE", "INDEX_TYPE"}
	if strings.Join(res.Fields, ",") != strings.Join(wantFields, ",") {
		t.Fatalf("unexpected fields: %+v", res.Fields)
	}
	if res.RowCount != 1 || res.Rows[0][0] != "idx_uid" || res.Rows[0][4] != "BITMAP" {
		t.Fatalf("unexpected index row: %+v", res.Rows)
	}

	var sawQueryTimeout, sawShowIndex, sawReadOnlyTx bool
	for _, q := range state.queries {
		if strings.Contains(q.query, "SET SESSION query_timeout = 6") {
			sawQueryTimeout = true
		}
		if strings.Contains(q.query, "SHOW INDEX FROM `orders`") {
			sawShowIndex = true
		}
		if strings.Contains(q.query, "START TRANSACTION READ ONLY") {
			sawReadOnlyTx = true
		}
	}
	if !sawQueryTimeout || !sawShowIndex || sawReadOnlyTx {
		t.Fatalf("unexpected StarRocks queries: %+v", state.queries)
	}
}

func TestStarRocksListIndexesRejectsUnsafeTableName(t *testing.T) {
	state := &stubState{}
	sqlDB := openStubDB(t, state)
	defer sqlDB.Close()

	adapter := newStarRocksAdapterWithDB(config.ConnectionConfig{
		Name:           "bi-sr",
		Type:           config.DBTypeStarRocks,
		Database:       "analytics",
		QueryTimeoutMs: 5000,
		MaxRows:        100,
	}, sqlDB)

	if _, err := adapter.ListIndexes(context.Background(), "orders`; DROP TABLE users"); err == nil {
		t.Fatalf("expected unsafe table name to be rejected")
	}
	if len(state.queries) != 0 {
		t.Fatalf("expected zero DB queries on invalid identifier, got %d", len(state.queries))
	}
}

func TestPoolManagerEvictsOnConfigChange(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	store, err := config.NewStore(cfgPath)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	_, err = store.UpsertConnection(config.ConnectionInput{
		Name: "db1", Type: config.DBTypeMySQL, Host: "127.0.0.1", Database: "sales", Username: "u", Password: "p",
	})
	if err != nil {
		t.Fatalf("UpsertConnection: %v", err)
	}

	created := 0
	closed := 0
	mgr := newManagerWithFactory(store, func(cfg config.ConnectionConfig, _ string) (Database, error) {
		created++
		return &fakeCloseDB{onClose: func() { closed++ }}, nil
	})

	if _, name, err := mgr.Get("", ""); err != nil || name != "db1" {
		t.Fatalf("first Get failed: name=%q err=%v", name, err)
	}
	if _, _, err := mgr.Get("db1", ""); err != nil {
		t.Fatalf("second Get failed: %v", err)
	}
	if created != 1 {
		t.Fatalf("expected cached pool (created=1), got %d", created)
	}

	mgr.Evict("db1")
	if closed != 1 {
		t.Fatalf("expected evicted pool closed=1, got %d", closed)
	}

	if _, _, err := mgr.Get("db1", ""); err != nil {
		t.Fatalf("third Get failed: %v", err)
	}
	if created != 2 {
		t.Fatalf("expected recreated pool (created=2), got %d", created)
	}
}

func TestDSNBuilder(t *testing.T) {
	mysqlDSN, err := buildDSN(config.ConnectionConfig{
		Type: config.DBTypeMySQL, Host: "127.0.0.1", Port: 3306, Database: "sales", Username: "ro",
		TLSMode: config.TLSPreferred, ConnectTimeoutMs: 5000,
	}, "pw")
	if err != nil {
		t.Fatalf("mysql buildDSN: %v", err)
	}
	if !strings.Contains(mysqlDSN, "multiStatements=false") || strings.Contains(mysqlDSN, "interpolateParams=true") {
		t.Fatalf("unexpected mysql DSN: %s", mysqlDSN)
	}

	srDSN, err := buildDSN(config.ConnectionConfig{
		Type: config.DBTypeStarRocks, Host: "127.0.0.1", Port: 9030, Database: "bi", Username: "ro",
		TLSMode: config.TLSDisabled, ConnectTimeoutMs: 5000,
	}, "pw")
	if err != nil {
		t.Fatalf("starrocks buildDSN: %v", err)
	}
	if !strings.Contains(srDSN, "interpolateParams=true") || !strings.Contains(srDSN, "multiStatements=false") {
		t.Fatalf("unexpected starrocks DSN: %s", srDSN)
	}
}

type fakeCloseDB struct{ onClose func() }

func (f *fakeCloseDB) TestConnection(context.Context) (*DataResult, error)          { return nil, nil }
func (f *fakeCloseDB) ListTables(context.Context, string) (*DataResult, error)      { return nil, nil }
func (f *fakeCloseDB) DescribeTable(context.Context, string) (*DataResult, error)   { return nil, nil }
func (f *fakeCloseDB) ListIndexes(context.Context, string) (*DataResult, error)     { return nil, nil }
func (f *fakeCloseDB) Query(context.Context, string, int) (*DataResult, error)      { return nil, nil }
func (f *fakeCloseDB) Explain(context.Context, string) (*DataResult, error)         { return nil, nil }
func (f *fakeCloseDB) Close() error                                                 { f.onClose(); return nil }
