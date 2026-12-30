package nacos

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"mcp-server-nacos/internal/config"
)

func TestNacosClientAuthNamespaceAndConfigs(t *testing.T) {
	var loginCount atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/nacos/v1/auth/login":
			loginCount.Add(1)
			_ = r.ParseForm()
			if r.FormValue("username") != "nacos" || r.FormValue("password") != "pass" {
				http.Error(w, "bad creds", http.StatusForbidden)
				return
			}
			_, _ = w.Write([]byte(`{"accessToken":"tok-123","tokenTtl":18000}`))
		case "/nacos/v1/console/namespaces":
			if r.URL.Query().Get("accessToken") != "tok-123" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"code":200,"data":[{"namespace":"","namespaceShowName":"public","configCount":2},{"namespace":"ns-dev-id","namespaceShowName":"dev","configCount":5}]}`))
		case "/nacos/v1/cs/configs":
			if r.URL.Query().Get("search") == "blur" {
				if r.URL.Query().Get("tenant") != "ns-dev-id" {
					t.Errorf("expected resolved tenant ns-dev-id, got %q", r.URL.Query().Get("tenant"))
				}
				_, _ = w.Write([]byte(`{"totalCount":1,"pageNumber":1,"pagesAvailable":1,"pageItems":[{"id":"1","dataId":"order.yaml","group":"DEFAULT_GROUP","tenant":"ns-dev-id","type":"yaml","md5":"abc"}]}`))
				return
			}
			w.Header().Set("Config-Type", "yaml")
			_, _ = w.Write([]byte("server:\n  port: 8080\ndb:\n  password: RealPassword123\n"))
		case "/nacos/v1/cs/history":
			if r.URL.Query().Get("nid") != "" {
				_, _ = w.Write([]byte(`{"id":99,"dataId":"order.yaml","group":"DEFAULT_GROUP","content":"server:\n  port: 8081\ndb:\n  password: OldPassword\n","opType":"U","srcUser":"admin","lastModifiedTime":"2026-12-30 10:00:00"}`))
				return
			}
			_, _ = w.Write([]byte(`{"totalCount":1,"pageNumber":1,"pagesAvailable":1,"pageItems":[{"id":"99","dataId":"order.yaml","group":"DEFAULT_GROUP","opType":"U","srcUser":"admin","lastModifiedTime":"2026-12-30 10:00:00"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cli := NewClient(config.ConnectionConfig{
		Name:         "dev",
		ServerAddr:   srv.URL,
		ContextPath:  "/nacos",
		AuthMode:     config.AuthBasic,
		Username:     "nacos",
		DefaultGroup: "DEFAULT_GROUP",
		MaskSecrets:  true,
		TimeoutMs:    5000,
	}, "pass")

	ctx := context.Background()
	tr, err := cli.TestConnection(ctx)
	if err != nil || tr.NamespaceCount != 2 {
		t.Fatalf("TestConnection failed: %+v err=%v", tr, err)
	}

	// Pass human-readable namespaceShowName "dev" -> resolves to "ns-dev-id"
	listRes, err := cli.ListConfigs(ctx, "dev", "order", "", "", 1, 20)
	if err != nil || listRes.TotalCount != 1 || listRes.Items[0].DataID != "order.yaml" {
		t.Fatalf("ListConfigs failed: %+v err=%v", listRes, err)
	}

	cfgRes, err := cli.GetConfig(ctx, "dev", "order.yaml", "")
	if err != nil {
		t.Fatalf("GetConfig failed: %v", err)
	}
	if strings.Contains(cfgRes.Content, "RealPassword123") || !strings.Contains(cfgRes.Content, "******") {
		t.Fatalf("expected password masked, got:\n%s", cfgRes.Content)
	}

	histList, err := cli.ListConfigHistory(ctx, "dev", "order.yaml", "", 1, 20)
	if err != nil || len(histList.Items) != 1 || histList.Items[0].ID != "99" {
		t.Fatalf("ListConfigHistory failed: %+v err=%v", histList, err)
	}

	histDetail, err := cli.GetConfigHistory(ctx, "dev", "order.yaml", "", "99")
	if err != nil || strings.Contains(histDetail.Content, "OldPassword") {
		t.Fatalf("GetConfigHistory failed or leaked password: %+v err=%v", histDetail, err)
	}

	diff := DiffLines("live", cfgRes.Content, "nid:99", histDetail.Content, true)
	if diff.Identical || diff.Added != 1 || diff.Removed != 1 || !strings.Contains(diff.Diff, "-  port: 8080") || !strings.Contains(diff.Diff, "+  port: 8081") {
		t.Fatalf("unexpected diff: %+v", diff)
	}

	// Login token should be cached and reused (only 1 login call!)
	if loginCount.Load() != 1 {
		t.Fatalf("expected 1 cached login, got %d", loginCount.Load())
	}
}
