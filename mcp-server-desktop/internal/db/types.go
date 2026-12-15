package db

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"time"

	"github.com/go-sql-driver/mysql"
	"mcp-server-desktop/internal/config"
)

type DataResult struct {
	Connection string  `json:"connection"`
	Fields     []string `json:"fields"`
	Rows       [][]any `json:"rows"`
	RowCount   int     `json:"rowCount"`
	ElapsedMs  int64   `json:"elapsedMs"`
	Truncated  bool    `json:"truncated"`
}

type Database interface {
	TestConnection(ctx context.Context) (*DataResult, error)
	ListTables(ctx context.Context, keyword string) (*DataResult, error)
	DescribeTable(ctx context.Context, tableName string) (*DataResult, error)
	ListIndexes(ctx context.Context, tableName string) (*DataResult, error)
	Query(ctx context.Context, sqlText string, limit int) (*DataResult, error)
	Explain(ctx context.Context, sqlText string) (*DataResult, error)
	Close() error
}

func buildDSN(c config.ConnectionConfig, password string) (string, error) {
	mc := mysql.NewConfig()
	mc.User = c.Username
	mc.Passwd = password
	mc.Net = "tcp"
	mc.Addr = net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
	mc.DBName = c.Database
	mc.Timeout = time.Duration(c.ConnectTimeoutMs) * time.Millisecond
	mc.ReadTimeout = time.Duration(c.QueryTimeoutMs) * time.Millisecond
	mc.WriteTimeout = time.Duration(c.QueryTimeoutMs) * time.Millisecond
	mc.MultiStatements = false
	mc.ParseTime = false
	mc.Collation = "utf8mb4_general_ci"
	mc.Params = map[string]string{
		"charset":         "utf8mb4",
		"multiStatements": "false",
	}
	if c.Type == config.DBTypeStarRocks {
		mc.InterpolateParams = true
		mc.Params["interpolateParams"] = "true"
	}

	switch c.TLSMode {
	case config.TLSDisabled, "":
		mc.TLSConfig = "false"
	case config.TLSPreferred:
		mc.TLSConfig = "preferred"
	case config.TLSRequired:
		mc.TLSConfig = "skip-verify"
	case config.TLSVerifyCA:
		pemBytes, err := os.ReadFile(c.SSLCAPath)
		if err != nil {
			return "", fmt.Errorf("无法读取 CA 证书: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pemBytes) {
			return "", errors.New("CA 证书格式无效")
		}
		h := sha256.Sum256(append([]byte(c.Host+"|"), pemBytes...))
		tlsName := "custom_" + hex.EncodeToString(h[:8])
		if err := mysql.RegisterTLSConfig(tlsName, &tls.Config{
			RootCAs:    pool,
			ServerName: c.Host,
			MinVersion: tls.VersionTLS12,
		}); err != nil {
			return "", fmt.Errorf("注册 TLS 配置失败: %w", err)
		}
		mc.TLSConfig = tlsName
	default:
		return "", errors.New("不支持的 TLS 模式")
	}

	return mc.FormatDSN(), nil
}

func openPool(c config.ConnectionConfig, password string) (*sql.DB, error) {
	dsn, err := buildDSN(c, password)
	if err != nil {
		return nil, err
	}
	pool, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, err
	}
	pool.SetMaxOpenConns(c.PoolSize)
	pool.SetMaxIdleConns(c.PoolSize)
	pool.SetConnMaxIdleTime(5 * time.Minute)
	pool.SetConnMaxLifetime(30 * time.Minute)
	return pool, nil
}

func scanRows(rows *sql.Rows, connName string, capRows int, start time.Time) (*DataResult, error) {
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	outRows := make([][]any, 0)
	truncated := false

	raw := make([]sql.RawBytes, len(cols))
	dest := make([]any, len(cols))
	for i := range raw {
		dest[i] = &raw[i]
	}

	for rows.Next() {
		if capRows > 0 && len(outRows) >= capRows {
			truncated = true
			break
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		row := make([]any, len(cols))
		for i, b := range raw {
			if b == nil {
				row[i] = nil
			} else {
				row[i] = string(b)
			}
		}
		outRows = append(outRows, row)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return &DataResult{
		Connection: connName,
		Fields:     cols,
		Rows:       outRows,
		RowCount:   len(outRows),
		ElapsedMs:  time.Since(start).Milliseconds(),
		Truncated:  truncated,
	}, nil
}
