package mcpserver

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"mcp-server-desktop/internal/config"
	"mcp-server-desktop/internal/db"
	"mcp-server-desktop/internal/logs"
)

type stubDB struct {
	name string
}

func (s *stubDB) TestConnection(context.Context) (*db.DataResult, error) {
	return &db.DataResult{Connection: s.name, Fields: []string{"db", "version"}, Rows: [][]any{{"sales", "8.0.36"}}, RowCount: 1}, nil
}
func (s *stubDB) ListTables(context.Context, string) (*db.DataResult, error) {
	return &db.DataResult{Connection: s.name, Fields: []string{"TABLE_NAME"}, Rows: [][]any{{"orders"}}, RowCount: 1}, nil
}
func (s *stubDB) DescribeTable(context.Context, string) (*db.DataResult, error) {
	return &db.DataResult{Connection: s.name, Fields: []string{"COLUMN_NAME"}, Rows: [][]any{{"id"}}, RowCount: 1}, nil
}
func (s *stubDB) ListIndexes(context.Context, string) (*db.DataResult, error) {
	return &db.DataResult{Connection: s.name, Fields: []string{"INDEX_NAME"}, Rows: [][]any{{"PRIMARY"}}, RowCount: 1}, nil
}
func (s *stubDB) Query(context.Context, string, int) (*db.DataResult, error) {
	return &db.DataResult{Connection: s.name, Fields: []string{"id"}, Rows: [][]any{{"1"}}, RowCount: 1}, nil
}
func (s *stubDB) Explain(context.Context, string) (*db.DataResult, error) {
	return &db.DataResult{Connection: s.name, Fields: []string{"id"}, Rows: [][]any{{"1"}}, RowCount: 1}, nil
}
func (s *stubDB) Close() error { return nil }

type stubResolver struct {
	store *config.Store
}

func (r *stubResolver) Get(name string, dbType config.DBType) (db.Database, string, error) {
	cfg, _, err := r.store.ResolveConnection(name, dbType)
	if err != nil {
		return nil, "", err
	}
	return &stubDB{name: cfg.Name}, cfg.Name, nil
}

func connectInMemory(t *testing.T, svc *Service) *mcp.ClientSession {
	t.Helper()
	ct, st := mcp.NewInMemoryTransports()
	srv := svc.NewMCPServer(false)
	ctx := context.Background()
	ss, err := srv.Connect(ctx, st, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	t.Cleanup(func() { _ = ss.Close() })

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1.0.0"}, nil)
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func TestListConnectionsNeverExposesSecrets(t *testing.T) {
	store, _ := config.NewStore(filepath.Join(t.TempDir(), "config.json"))
	_, _ = store.UpsertConnection(config.ConnectionInput{
		Name: "prod-mysql", Type: config.DBTypeMySQL, Host: "10.9.8.7", Database: "sales", Username: "secret_user", Password: "secret_password", Remark: "主库",
	})
	_, _ = store.UpsertConnection(config.ConnectionInput{
		Name: "bi-sr", Type: config.DBTypeStarRocks, Host: "10.9.8.9", Database: "analytics", Username: "sr_user", Password: "sr_password", Remark: "数仓",
	})

	svc := newWithResolver(store, &stubResolver{store: store}, logs.NewRing(200))
	cs := connectInMemory(t, svc)

	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "list_connections"})
	if err != nil {
		t.Fatalf("CallTool list_connections: %v", err)
	}
	if res.IsError {
		t.Fatalf("unexpected error result: %+v", res.Content)
	}
	text := res.Content[0].(*mcp.TextContent).Text
	if !strings.Contains(text, "prod-mysql") || !strings.Contains(text, "bi-sr") {
		t.Fatalf("expected connection names in response: %s", text)
	}
	for _, forbidden := range []string{"10.9.8.7", "secret_user", "secret_password", "sr_user", "sr_password"} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("secret %q leaked in list_connections: %s", forbidden, text)
		}
	}
}

func TestToolRoutingDefaultAndNamed(t *testing.T) {
	store, _ := config.NewStore(filepath.Join(t.TempDir(), "config.json"))
	_, _ = store.UpsertConnection(config.ConnectionInput{
		Name: "prod-mysql", Type: config.DBTypeMySQL, Host: "127.0.0.1", Database: "sales", Username: "u", Password: "p",
	})
	_, _ = store.UpsertConnection(config.ConnectionInput{
		Name: "bi-sr", Type: config.DBTypeStarRocks, Host: "127.0.0.1", Database: "analytics", Username: "u", Password: "p",
	})

	ring := logs.NewRing(200)
	svc := newWithResolver(store, &stubResolver{store: store}, ring)
	cs := connectInMemory(t, svc)

	// Default connection
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "test_connection"})
	if err != nil || res.IsError {
		t.Fatalf("default test_connection failed: err=%v res=%+v", err, res)
	}
	if !strings.Contains(res.Content[0].(*mcp.TextContent).Text, `"connection":"prod-mysql"`) {
		t.Fatalf("expected default prod-mysql, got %s", res.Content[0].(*mcp.TextContent).Text)
	}

	// Named connection
	res, err = cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "test_connection",
		Arguments: map[string]any{"connection": "bi-sr"},
	})
	if err != nil || res.IsError {
		t.Fatalf("named test_connection failed: err=%v res=%+v", err, res)
	}
	if !strings.Contains(res.Content[0].(*mcp.TextContent).Text, `"connection":"bi-sr"`) {
		t.Fatalf("expected bi-sr, got %s", res.Content[0].(*mcp.TextContent).Text)
	}

	// Route by dbType="starrocks" -> uses starrocks default (bi-sr)
	res, err = cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "test_connection",
		Arguments: map[string]any{"dbType": "starrocks"},
	})
	if err != nil || res.IsError {
		t.Fatalf("dbType starrocks test_connection failed: err=%v res=%+v", err, res)
	}
	if !strings.Contains(res.Content[0].(*mcp.TextContent).Text, `"connection":"bi-sr"`) {
		t.Fatalf("expected bi-sr via dbType=starrocks, got %s", res.Content[0].(*mcp.TextContent).Text)
	}

	// Route by dbType="mysql" -> uses mysql default (prod-mysql)
	res, err = cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "test_connection",
		Arguments: map[string]any{"dbType": "mysql"},
	})
	if err != nil || res.IsError {
		t.Fatalf("dbType mysql test_connection failed: err=%v res=%+v", err, res)
	}
	if !strings.Contains(res.Content[0].(*mcp.TextContent).Text, `"connection":"prod-mysql"`) {
		t.Fatalf("expected prod-mysql via dbType=mysql, got %s", res.Content[0].(*mcp.TextContent).Text)
	}

	// Missing connection
	res, err = cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "test_connection",
		Arguments: map[string]any{"connection": "nonexistent"},
	})
	if err != nil {
		t.Fatalf("unexpected protocol err: %v", err)
	}
	if !res.IsError || !strings.Contains(res.Content[0].(*mcp.TextContent).Text, "prod-mysql") {
		t.Fatalf("expected isError listing available connections, got %+v", res)
	}
	if len(ring.List()) < 3 {
		t.Fatalf("expected calls recorded in ring, got %d", len(ring.List()))
	}
}

func TestUnconfiguredConnectionReturnsClearError(t *testing.T) {
	store, _ := config.NewStore(filepath.Join(t.TempDir(), "config.json"))
	svc := newWithResolver(store, &stubResolver{store: store}, logs.NewRing(200))
	cs := connectInMemory(t, svc)

	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "query",
		Arguments: map[string]any{"sql": "SELECT 1"},
	})
	if err != nil {
		t.Fatalf("unexpected protocol err: %v", err)
	}
	if !res.IsError {
		t.Fatalf("expected isError when no connections exist")
	}
	txt := res.Content[0].(*mcp.TextContent).Text
	if !strings.Contains(txt, "尚未配置") {
		t.Fatalf("expected friendly Chinese guidance, got %q", txt)
	}
}

func TestStreamableHTTPLifecycle(t *testing.T) {
	store, _ := config.NewStore(filepath.Join(t.TempDir(), "config.json"))
	ring := logs.NewRing(200)
	svc := newWithResolver(store, &stubResolver{store: store}, ring)

	if err := svc.StartHTTP(0); err != nil {
		t.Fatalf("StartHTTP(0) failed: %v", err)
	}
	st := svc.Status()
	if !st.Running || st.Port == 0 || !strings.HasPrefix(st.URL, "http://127.0.0.1:") {
		t.Fatalf("unexpected status: %+v", st)
	}

	// Verify initialize + tools/list via StreamableClientTransport
	client := mcp.NewClient(&mcp.Implementation{Name: "http-test", Version: "1.0.0"}, nil)
	cs, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint:   st.URL,
		HTTPClient: &http.Client{},
	}, nil)
	if err != nil {
		t.Fatalf("HTTP client connect failed: %v", err)
	}
	toolsRes, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("ListTools failed: %v", err)
	}
	if len(toolsRes.Tools) != 7 {
		t.Fatalf("expected 7 tools, got %d", len(toolsRes.Tools))
	}
	_ = cs.Close()

	if err := svc.StopHTTP(context.Background()); err != nil {
		t.Fatalf("StopHTTP failed: %v", err)
	}
	if svc.Status().Running {
		t.Fatalf("expected Running=false after StopHTTP")
	}
}

func TestHTTPStopAndRestartWithOpenConnection(t *testing.T) {
	store, _ := config.NewStore(filepath.Join(t.TempDir(), "config.json"))
	svc := newWithResolver(store, &stubResolver{store: store}, logs.NewRing(200))

	if err := svc.StartHTTP(0); err != nil {
		t.Fatalf("StartHTTP(0) failed: %v", err)
	}
	firstURL := svc.Status().URL

	// Connect an MCP Streamable HTTP client (which opens an active session/SSE stream)
	client := mcp.NewClient(&mcp.Implementation{Name: "sse-hold", Version: "1.0.0"}, nil)
	cs, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint:   firstURL,
		HTTPClient: &http.Client{},
	}, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer cs.Close()

	// Restart on a new port while client session is still open; must not hang or deadlock Status()
	done := make(chan error, 1)
	go func() {
		done <- svc.StartHTTP(0)
	}()

	// Status() must remain callable concurrently without deadlocking
	_ = svc.Status()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("restart StartHTTP failed: %v", err)
		}
	case <-context.Background().Done():
	}

	if err := svc.StopHTTP(context.Background()); err != nil {
		t.Fatalf("StopHTTP failed: %v", err)
	}
	if svc.Status().Running {
		t.Fatalf("expected Running=false after StopHTTP")
	}
}

func TestStdioHotReloadAndCleanStdout(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	store1, _ := config.NewStore(cfgPath)
	store2, _ := config.NewStore(cfgPath)

	svc := newWithResolver(store2, &stubResolver{store: store2}, nil)

	inR, inW := io.Pipe()
	var outBuf bytes.Buffer
	outR, outW := io.Pipe()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan error, 1)
	go func() {
		done <- svc.runIO(ctx, inR, outW)
	}()

	// External update to config file before calling list_connections
	_, _ = store1.UpsertConnection(config.ConnectionInput{
		Name: "hot-db", Type: config.DBTypeStarRocks, Host: "127.0.0.1", Database: "bi", Username: "u", Password: "p",
	})

	scanner := bufio.NewScanner(outR)
	send := func(msg string) string {
		t.Helper()
		if _, err := io.WriteString(inW, msg+"\n"); err != nil {
			t.Fatalf("write stdin: %v", err)
		}
		if !scanner.Scan() {
			t.Fatalf("read stdout failed: %v", scanner.Err())
		}
		line := scanner.Text()
		outBuf.WriteString(line + "\n")
		var js map[string]any
		if err := json.Unmarshal([]byte(line), &js); err != nil {
			t.Fatalf("non-JSON-RPC output on stdout: %q", line)
		}
		return line
	}

	_ = send(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`)
	_, _ = io.WriteString(inW, `{"jsonrpc":"2.0","method":"notifications/initialized"}`+"\n")
	resp := send(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"list_connections","arguments":{}}}`)
	if !strings.Contains(resp, "hot-db") {
		t.Fatalf("expected hot-reloaded connection hot-db in stdio response: %s", resp)
	}

	_ = inW.Close()
	cancel()
	<-done
}
