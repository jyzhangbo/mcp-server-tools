package mcpserver

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"mcp-server-nacos/internal/config"
	"mcp-server-nacos/internal/logs"
	"mcp-server-nacos/internal/nacos"
)

func TestMCPToolsAndHTTP(t *testing.T) {
	mockNacos := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/nacos/v1/console/namespaces":
			_, _ = w.Write([]byte(`{"code":200,"data":[{"namespace":"","namespaceShowName":"public","configCount":1},{"namespace":"prod-id","namespaceShowName":"prod","configCount":1}]}`))
		case "/nacos/v1/cs/configs":
			if r.URL.Query().Get("search") == "blur" {
				_, _ = w.Write([]byte(`{"totalCount":1,"pageNumber":1,"pagesAvailable":1,"pageItems":[{"id":"1","dataId":"app.yaml","group":"DEFAULT_GROUP","tenant":"prod-id","type":"yaml"}]}`))
				return
			}
			if r.URL.Query().Get("tenant") == "prod-id" {
				_, _ = w.Write([]byte("env: prod\npassword: prod-secret\n"))
			} else {
				_, _ = w.Write([]byte("env: dev\npassword: dev-secret\n"))
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockNacos.Close()

	store, _ := config.NewStore(filepath.Join(t.TempDir(), "config.json"))
	_, err := store.UpsertConnection(config.ConnectionInput{
		Name:       "company-nacos",
		ServerAddr: mockNacos.URL,
		AuthMode:   config.AuthNone,
	})
	if err != nil {
		t.Fatalf("UpsertConnection: %v", err)
	}

	ring := logs.NewRing(200)
	svc := New(store, nacos.NewManager(store), ring)

	if err := svc.StartHTTP(0); err != nil {
		t.Fatalf("StartHTTP: %v", err)
	}
	defer svc.StopHTTP(context.Background())

	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	cs, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint:   svc.Status().URL,
		HTTPClient: &http.Client{},
	}, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer cs.Close()

	tools, err := cs.ListTools(context.Background(), nil)
	if err != nil || len(tools.Tools) != 8 {
		t.Fatalf("expected 8 tools, got %d err=%v", len(tools.Tools), err)
	}

	// diff_configs across public vs prod namespaces
	diffRes, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "diff_configs",
		Arguments: map[string]any{
			"leftNamespace":  "public",
			"leftDataId":     "app.yaml",
			"rightNamespace": "prod",
		},
	})
	if err != nil || diffRes.IsError {
		t.Fatalf("diff_configs failed: err=%v res=%+v", err, diffRes)
	}
	txt := diffRes.Content[0].(*mcp.TextContent).Text
	if !strings.Contains(txt, "-env: dev") || !strings.Contains(txt, "+env: prod") {
		t.Fatalf("expected env diff, got: %s", txt)
	}
	if strings.Contains(txt, "prod-secret") || strings.Contains(txt, "dev-secret") {
		t.Fatalf("secret leaked in diff_configs: %s", txt)
	}
}
