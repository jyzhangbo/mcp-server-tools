package db

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"math"
	"strings"
	"time"

	"mcp-server-desktop/internal/config"
	"mcp-server-desktop/internal/sqlval"
)

type StarRocksAdapter struct {
	cfg  config.ConnectionConfig
	pool *sql.DB
}

func newStarRocksAdapter(cfg config.ConnectionConfig, password string) (*StarRocksAdapter, error) {
	pool, err := openPool(cfg, password)
	if err != nil {
		return nil, err
	}
	return &StarRocksAdapter{cfg: cfg, pool: pool}, nil
}

func newStarRocksAdapterWithDB(cfg config.ConnectionConfig, pool *sql.DB) *StarRocksAdapter {
	return &StarRocksAdapter{cfg: cfg, pool: pool}
}

func (a *StarRocksAdapter) run(ctx context.Context, query string, args []any, capRows int) (*DataResult, error) {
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

	timeoutSec := int(math.Ceil(float64(a.cfg.QueryTimeoutMs) / 1000.0))
	if timeoutSec < 1 {
		timeoutSec = 1
	}
	if _, err := conn.ExecContext(qCtx, fmt.Sprintf("SET SESSION query_timeout = %d", timeoutSec)); err != nil {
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
	dirty = false
	return res, nil
}

func (a *StarRocksAdapter) TestConnection(ctx context.Context) (*DataResult, error) {
	return a.run(ctx, "SELECT DATABASE() AS db, VERSION() AS version", nil, a.cfg.MaxRows)
}

func (a *StarRocksAdapter) ListTables(ctx context.Context, keyword string) (*DataResult, error) {
	sqlText := fmt.Sprintf(`SELECT TABLE_NAME, TABLE_TYPE, TABLE_COMMENT
FROM information_schema.TABLES
WHERE TABLE_SCHEMA = DATABASE() AND LOCATE(?, TABLE_NAME) > 0
ORDER BY TABLE_NAME LIMIT %d`, a.cfg.MaxRows+1)
	return a.run(ctx, sqlText, []any{keyword}, a.cfg.MaxRows)
}

func (a *StarRocksAdapter) DescribeTable(ctx context.Context, tableName string) (*DataResult, error) {
	sqlText := fmt.Sprintf(`SELECT COLUMN_NAME, COLUMN_TYPE, IS_NULLABLE, COLUMN_DEFAULT,
COLUMN_KEY, EXTRA, COLUMN_COMMENT
FROM information_schema.COLUMNS
WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ?
ORDER BY ORDINAL_POSITION LIMIT %d`, a.cfg.MaxRows+1)
	return a.run(ctx, sqlText, []any{tableName}, a.cfg.MaxRows)
}

func (a *StarRocksAdapter) ListIndexes(ctx context.Context, tableName string) (*DataResult, error) {
	if err := sqlval.ValidateIdentifier(tableName); err != nil {
		return nil, err
	}
	rawRes, err := a.run(ctx, fmt.Sprintf("SHOW INDEX FROM `%s`", tableName), nil, a.cfg.MaxRows)
	if err != nil {
		return nil, err
	}
	colIdx := make(map[string]int, len(rawRes.Fields))
	for i, f := range rawRes.Fields {
		colIdx[strings.ToLower(f)] = i
	}
	get := func(row []any, key string) any {
		if idx, ok := colIdx[key]; ok && idx < len(row) {
			return row[idx]
		}
		return nil
	}
	normRows := make([][]any, 0, len(rawRes.Rows))
	for _, r := range rawRes.Rows {
		nonUnique := fmt.Sprint(get(r, "non_unique"))
		isUnique := "0"
		if nonUnique == "0" {
			isUnique = "1"
		}
		normRows = append(normRows, []any{
			get(r, "key_name"),
			get(r, "column_name"),
			get(r, "seq_in_index"),
			isUnique,
			get(r, "index_type"),
		})
	}
	return &DataResult{
		Connection: a.cfg.Name,
		Fields:     []string{"INDEX_NAME", "COLUMN_NAME", "SEQ_IN_INDEX", "IS_UNIQUE", "INDEX_TYPE"},
		Rows:       normRows,
		RowCount:   len(normRows),
		ElapsedMs:  rawRes.ElapsedMs,
		Truncated:  rawRes.Truncated,
	}, nil
}

func (a *StarRocksAdapter) Query(ctx context.Context, sqlText string, limit int) (*DataResult, error) {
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

func (a *StarRocksAdapter) Explain(ctx context.Context, sqlText string) (*DataResult, error) {
	validated, err := sqlval.ValidateReadOnly(sqlText, a.cfg.Database, 0)
	if err != nil {
		return nil, err
	}
	return a.run(ctx, "EXPLAIN "+validated, nil, a.cfg.MaxRows)
}

func (a *StarRocksAdapter) Close() error {
	return a.pool.Close()
}
