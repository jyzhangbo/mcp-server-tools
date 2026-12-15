package db

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"time"

	"mcp-server-desktop/internal/config"
	"mcp-server-desktop/internal/sqlval"
)

type MySQLAdapter struct {
	cfg  config.ConnectionConfig
	pool *sql.DB
}

func newMySQLAdapter(cfg config.ConnectionConfig, password string) (*MySQLAdapter, error) {
	pool, err := openPool(cfg, password)
	if err != nil {
		return nil, err
	}
	return &MySQLAdapter{cfg: cfg, pool: pool}, nil
}

func newMySQLAdapterWithDB(cfg config.ConnectionConfig, pool *sql.DB) *MySQLAdapter {
	return &MySQLAdapter{cfg: cfg, pool: pool}
}

func (a *MySQLAdapter) run(ctx context.Context, query string, args []any, capRows int) (*DataResult, error) {
	start := time.Now()
	qCtx, cancel := context.WithTimeout(ctx, time.Duration(a.cfg.QueryTimeoutMs)*time.Millisecond)
	defer cancel()

	conn, err := a.pool.Conn(qCtx)
	if err != nil {
		return nil, err
	}
	dirty := true
	defer func() {
		if dirty {
			_ = conn.Raw(func(_ any) error { return driver.ErrBadConn })
		}
		_ = conn.Close()
	}()

	if _, err := conn.ExecContext(qCtx, fmt.Sprintf("SET SESSION max_execution_time = %d", a.cfg.QueryTimeoutMs)); err != nil {
		return nil, err
	}
	if _, err := conn.ExecContext(qCtx, "START TRANSACTION READ ONLY"); err != nil {
		return nil, err
	}

	rows, err := conn.QueryContext(qCtx, query, args...)
	if err != nil {
		return nil, err
	}
	res, scanErr := scanRows(rows, a.cfg.Name, capRows, start)
	_ = rows.Close()
	if scanErr != nil {
		return nil, scanErr
	}

	if _, err := conn.ExecContext(qCtx, "ROLLBACK"); err != nil {
		return nil, err
	}
	dirty = false
	return res, nil
}

func (a *MySQLAdapter) TestConnection(ctx context.Context) (*DataResult, error) {
	return a.run(ctx, "SELECT DATABASE() AS db, VERSION() AS version", nil, a.cfg.MaxRows)
}

func (a *MySQLAdapter) ListTables(ctx context.Context, keyword string) (*DataResult, error) {
	sqlText := fmt.Sprintf(`SELECT TABLE_NAME, TABLE_TYPE, TABLE_COMMENT
FROM information_schema.TABLES
WHERE TABLE_SCHEMA = DATABASE() AND LOCATE(?, TABLE_NAME) > 0
ORDER BY TABLE_NAME LIMIT %d`, a.cfg.MaxRows+1)
	return a.run(ctx, sqlText, []any{keyword}, a.cfg.MaxRows)
}

func (a *MySQLAdapter) DescribeTable(ctx context.Context, tableName string) (*DataResult, error) {
	sqlText := fmt.Sprintf(`SELECT COLUMN_NAME, COLUMN_TYPE, IS_NULLABLE, COLUMN_DEFAULT,
COLUMN_KEY, EXTRA, COLUMN_COMMENT
FROM information_schema.COLUMNS
WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ?
ORDER BY ORDINAL_POSITION LIMIT %d`, a.cfg.MaxRows+1)
	return a.run(ctx, sqlText, []any{tableName}, a.cfg.MaxRows)
}

func (a *MySQLAdapter) ListIndexes(ctx context.Context, tableName string) (*DataResult, error) {
	sqlText := fmt.Sprintf(`SELECT INDEX_NAME, COLUMN_NAME, SEQ_IN_INDEX, NON_UNIQUE = 0 AS IS_UNIQUE, INDEX_TYPE
FROM information_schema.STATISTICS
WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ?
ORDER BY INDEX_NAME, SEQ_IN_INDEX LIMIT %d`, a.cfg.MaxRows+1)
	return a.run(ctx, sqlText, []any{tableName}, a.cfg.MaxRows)
}

func (a *MySQLAdapter) Query(ctx context.Context, sqlText string, limit int) (*DataResult, error) {
	if limit <= 0 {
		limit = 100
	}
	if limit > a.cfg.MaxRows {
		limit = a.cfg.MaxRows
	}
	validated, err := sqlval.ValidateReadOnly(sqlText, a.cfg.Database, limit)
	if err != nil {
		return nil, err
	}
	return a.run(ctx, validated, nil, limit)
}

func (a *MySQLAdapter) Explain(ctx context.Context, sqlText string) (*DataResult, error) {
	validated, err := sqlval.ValidateReadOnly(sqlText, a.cfg.Database, 0)
	if err != nil {
		return nil, err
	}
	return a.run(ctx, "EXPLAIN "+validated, nil, a.cfg.MaxRows)
}

func (a *MySQLAdapter) Close() error {
	return a.pool.Close()
}
