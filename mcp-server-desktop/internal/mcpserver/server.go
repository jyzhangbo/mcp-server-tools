package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"mcp-server-desktop/internal/config"
	"mcp-server-desktop/internal/db"
	"mcp-server-desktop/internal/logs"
)

type dbResolver interface {
	Get(connectionName string, dbType config.DBType) (db.Database, string, error)
}

type Service struct {
	store    *config.Store
	resolver dbResolver
	ring     *logs.Ring

	httpMu     sync.Mutex
	httpStatus HTTPStatus
	httpStop   func(context.Context) error
}

func New(store *config.Store, manager *db.Manager, ring *logs.Ring) *Service {
	return newWithResolver(store, manager, ring)
}

func newWithResolver(store *config.Store, resolver dbResolver, ring *logs.Ring) *Service {
	return &Service{
		store:    store,
		resolver: resolver,
		ring:     ring,
	}
}

type connectionItem struct {
	Name          string        `json:"name"`
	Type          config.DBType `json:"type"`
	Database      string        `json:"database"`
	Remark        string        `json:"remark"`
	IsDefault     bool          `json:"isDefault"`
	IsTypeDefault bool          `json:"isTypeDefault"`
}

type listConnectionsOut struct {
	DefaultConnection  string                   `json:"defaultConnection"`
	DefaultConnections map[config.DBType]string `json:"defaultConnections"`
	Connections        []connectionItem         `json:"connections"`
}

type connOnlyIn struct {
	Connection string        `json:"connection,omitempty" jsonschema:"可选，连接名称；省略时按 dbType 使用对应类型默认连接，均省略时使用全局默认连接"`
	DBType     config.DBType `json:"dbType,omitempty" jsonschema:"可选，数据库类型（mysql 或 starrocks）；未指定 connection 时使用该类型的默认连接"`
}

type listTablesIn struct {
	Connection string        `json:"connection,omitempty" jsonschema:"可选，连接名称；省略时按 dbType 使用对应类型默认连接"`
	DBType     config.DBType `json:"dbType,omitempty" jsonschema:"可选，数据库类型（mysql 或 starrocks）；未指定 connection 时使用该类型的默认连接"`
	Keyword    string        `json:"keyword,omitempty" jsonschema:"可选，表名子串过滤条件"`
}

type tableNameIn struct {
	Connection string        `json:"connection,omitempty" jsonschema:"可选，连接名称；省略时按 dbType 使用对应类型默认连接"`
	DBType     config.DBType `json:"dbType,omitempty" jsonschema:"可选，数据库类型（mysql 或 starrocks）；未指定 connection 时使用该类型的默认连接"`
	TableName  string        `json:"tableName" jsonschema:"目标表名"`
}

type queryIn struct {
	Connection string        `json:"connection,omitempty" jsonschema:"可选，连接名称；省略时按 dbType 使用对应类型默认连接"`
	DBType     config.DBType `json:"dbType,omitempty" jsonschema:"可选，数据库类型（mysql 或 starrocks）；未指定 connection 时使用该类型的默认连接"`
	SQL        string        `json:"sql" jsonschema:"单条只读 SELECT 查询语句"`
	Limit      int           `json:"limit,omitempty" jsonschema:"最大返回行数，1 到 1000，默认 100"`
}

type explainIn struct {
	Connection string        `json:"connection,omitempty" jsonschema:"可选，连接名称；省略时按 dbType 使用对应类型默认连接"`
	DBType     config.DBType `json:"dbType,omitempty" jsonschema:"可选，数据库类型（mysql 或 starrocks）；未指定 connection 时使用该类型的默认连接"`
	SQL        string        `json:"sql" jsonschema:"单条只读 SELECT 查询语句"`
}

func boolPtr(v bool) *bool { return &v }

func (s *Service) record(conn, tool string, start time.Time, err error, summary string) {
	if s.ring == nil {
		return
	}
	entry := logs.Entry{
		Connection: conn,
		Tool:       tool,
		ElapsedMs:  time.Since(start).Milliseconds(),
		Success:    err == nil,
		Summary:    summary,
	}
	if err != nil {
		entry.Summary = err.Error()
	}
	s.ring.Add(entry)
}

func errorResult(err error) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		IsError: true,
		Content: []mcp.Content{&mcp.TextContent{Text: err.Error()}},
	}
}

func jsonResult(v any) (*mcp.CallToolResult, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return errorResult(err), nil
	}
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: string(b)}},
	}, nil
}

// NewMCPServer builds an MCP server wired with all 7 read-only database tools.
// When reloadOnCall is true (stdio mode), each call checks config.json mtime for external updates.
func (s *Service) NewMCPServer(reloadOnCall bool) *mcp.Server {
	srv := mcp.NewServer(&mcp.Implementation{
		Name:    "mcp-server-db",
		Version: "1.0.0",
	}, nil)

	annotations := &mcp.ToolAnnotations{
		ReadOnlyHint:    true,
		DestructiveHint: boolPtr(false),
	}

	maybeReload := func() {
		if reloadOnCall {
			_, _ = s.store.ReloadIfChanged()
		}
	}

	// 1. list_connections
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "list_connections",
		Description: "列出当前已配置的全部 MySQL / StarRocks 数据库连接名称、类型、库名及默认标识（不包含地址和凭证）",
		Annotations: annotations,
	}, func(_ context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
		start := time.Now()
		maybeReload()
		snap := s.store.Snapshot()
		items := make([]connectionItem, 0, len(snap.Connections))
		for _, c := range snap.Connections {
			items = append(items, connectionItem{
				Name:          c.Name,
				Type:          c.Type,
				Database:      c.Database,
				Remark:        c.Remark,
				IsDefault:     c.Name == snap.DefaultConnection,
				IsTypeDefault: snap.DefaultConnections[c.Type] == c.Name,
			})
		}
		out := listConnectionsOut{
			DefaultConnection:  snap.DefaultConnection,
			DefaultConnections: snap.DefaultConnections,
			Connections:        items,
		}
		s.record("-", "list_connections", start, nil, fmt.Sprintf("返回 %d 个连接", len(items)))
		res, err := jsonResult(out)
		return res, nil, err
	})

	runDBTool := func(ctx context.Context, toolName, connReq string, dbType config.DBType, fn func(db.Database) (*db.DataResult, error)) (*mcp.CallToolResult, any, error) {
		start := time.Now()
		maybeReload()
		database, resolvedName, err := s.resolver.Get(connReq, dbType)
		if err != nil {
			label := connReq
			if label == "" && dbType != "" {
				label = string(dbType) + "(默认)"
			}
			s.record(label, toolName, start, err, "")
			return errorResult(err), nil, nil
		}
		data, err := fn(database)
		if err != nil {
			s.record(resolvedName, toolName, start, err, "")
			return errorResult(err), nil, nil
		}
		s.record(resolvedName, toolName, start, nil, fmt.Sprintf("返回 %d 行", data.RowCount))
		res, err := jsonResult(data)
		return res, nil, err
	}

	// 2. test_connection
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "test_connection",
		Description: "测试指定连接、指定类型默认连接（dbType: mysql/starrocks）或全局默认连接的数据库连通性",
		Annotations: annotations,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in connOnlyIn) (*mcp.CallToolResult, any, error) {
		return runDBTool(ctx, "test_connection", in.Connection, in.DBType, func(d db.Database) (*db.DataResult, error) {
			return d.TestConnection(ctx)
		})
	})

	// 3. list_tables
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "list_tables",
		Description: "列出数据库中的表、视图及注释；可按 connection 指定连接名，或按 dbType（mysql/starrocks）走对应类型默认库",
		Annotations: annotations,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in listTablesIn) (*mcp.CallToolResult, any, error) {
		return runDBTool(ctx, "list_tables", in.Connection, in.DBType, func(d db.Database) (*db.DataResult, error) {
			return d.ListTables(ctx, in.Keyword)
		})
	})

	// 4. describe_table
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "describe_table",
		Description: "查看指定表的字段类型、可空性、默认值、键与注释；支持 connection 或 dbType（mysql/starrocks）路由",
		Annotations: annotations,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in tableNameIn) (*mcp.CallToolResult, any, error) {
		return runDBTool(ctx, "describe_table", in.Connection, in.DBType, func(d db.Database) (*db.DataResult, error) {
			return d.DescribeTable(ctx, in.TableName)
		})
	})

	// 5. list_indexes
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "list_indexes",
		Description: "查看指定表的索引定义（兼容 MySQL 与 StarRocks）；支持 connection 或 dbType 路由",
		Annotations: annotations,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in tableNameIn) (*mcp.CallToolResult, any, error) {
		return runDBTool(ctx, "list_indexes", in.Connection, in.DBType, func(d db.Database) (*db.DataResult, error) {
			return d.ListIndexes(ctx, in.TableName)
		})
	})

	// 6. query
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "query",
		Description: "执行单条只读 SELECT 查询（默认 100 行，上限 1000 行）；传 connection 指定连接名，传 dbType（mysql/starrocks）走该类型默认连接",
		Annotations: annotations,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in queryIn) (*mcp.CallToolResult, any, error) {
		return runDBTool(ctx, "query", in.Connection, in.DBType, func(d db.Database) (*db.DataResult, error) {
			return d.Query(ctx, in.SQL, in.Limit)
		})
	})

	// 7. explain
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "explain",
		Description: "查看单条只读 SELECT 语句的执行计划；支持 connection 或 dbType（mysql/starrocks）路由",
		Annotations: annotations,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in explainIn) (*mcp.CallToolResult, any, error) {
		return runDBTool(ctx, "explain", in.Connection, in.DBType, func(d db.Database) (*db.DataResult, error) {
			return d.Explain(ctx, in.SQL)
		})
	})

	return srv
}

func (s *Service) RunStdio(ctx context.Context) error {
	srv := s.NewMCPServer(true)
	return srv.Run(ctx, &mcp.StdioTransport{})
}

func (s *Service) runIO(ctx context.Context, r io.ReadCloser, w io.WriteCloser) error {
	srv := s.NewMCPServer(true)
	return srv.Run(ctx, &mcp.IOTransport{Reader: r, Writer: w})
}
