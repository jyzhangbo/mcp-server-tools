package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStoreDefaultsAndUpsert(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	store, err := NewStore(cfgPath)
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}
	snap := store.Snapshot()
	if !snap.HTTPServer.Enabled || snap.HTTPServer.Port != 18080 {
		t.Fatalf("unexpected default httpServer: %+v", snap.HTTPServer)
	}

	updated, err := store.UpsertConnection(ConnectionInput{
		Name:     "bi-sr",
		Type:     DBTypeStarRocks,
		Host:     "10.0.0.8",
		Database: "analytics",
		Username: "ro_user",
		Password: "pw1",
		Remark:   "BI库",
	})
	if err != nil {
		t.Fatalf("UpsertConnection failed: %v", err)
	}
	if updated.DefaultConnection != "bi-sr" {
		t.Fatalf("first connection should become default, got %q", updated.DefaultConnection)
	}
	if len(updated.Connections) != 1 {
		t.Fatalf("expected 1 connection, got %d", len(updated.Connections))
	}
	c := updated.Connections[0]
	if c.Port != 9030 || c.TLSMode != TLSDisabled || c.PoolSize != 5 || c.MaxRows != 1000 {
		t.Fatalf("unexpected starrocks defaults: %+v", c)
	}
}

func TestStoreEditPreservesPasswordWhenEmpty(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	store, err := NewStore(cfgPath)
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}
	_, err = store.UpsertConnection(ConnectionInput{
		Name:     "prod-mysql",
		Type:     DBTypeMySQL,
		Host:     "127.0.0.1",
		Database: "sales",
		Username: "mcp_ro",
		Password: "topsecret-password",
	})
	if err != nil {
		t.Fatalf("initial UpsertConnection failed: %v", err)
	}

	// Edit without supplying password
	_, err = store.UpsertConnection(ConnectionInput{
		Name:     "prod-mysql",
		Type:     DBTypeMySQL,
		Host:     "127.0.0.1",
		Port:     3307,
		Database: "sales",
		Username: "mcp_ro",
		Password: "",
		Remark:   "updated remark",
	})
	if err != nil {
		t.Fatalf("edit UpsertConnection failed: %v", err)
	}

	conn, pwd, err := store.ResolveConnection("prod-mysql")
	if err != nil {
		t.Fatalf("ResolveConnection failed: %v", err)
	}
	if pwd != "topsecret-password" {
		t.Fatalf("expected preserved password, got %q", pwd)
	}
	if conn.Port != 3307 || conn.Remark != "updated remark" {
		t.Fatalf("unexpected updated connection: %+v", conn)
	}

	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}
	if strings.Contains(string(raw), "topsecret-password") {
		t.Fatalf("plaintext password leaked to config.json")
	}
}

func TestStoreDeleteDefaultPromotesNext(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	store, _ := NewStore(cfgPath)
	_, _ = store.UpsertConnection(ConnectionInput{
		Name: "c1", Type: DBTypeMySQL, Host: "127.0.0.1", Database: "d1", Username: "u1", Password: "p1",
	})
	_, _ = store.UpsertConnection(ConnectionInput{
		Name: "c2", Type: DBTypeStarRocks, Host: "127.0.0.1", Database: "d2", Username: "u2", Password: "p2",
	})
	cfg, err := store.DeleteConnection("c1")
	if err != nil {
		t.Fatalf("DeleteConnection c1 failed: %v", err)
	}
	if cfg.DefaultConnection != "c2" {
		t.Fatalf("expected c2 to become default, got %q", cfg.DefaultConnection)
	}
	cfg, err = store.DeleteConnection("c2")
	if err != nil {
		t.Fatalf("DeleteConnection c2 failed: %v", err)
	}
	if cfg.DefaultConnection != "" {
		t.Fatalf("expected empty default when no connections left, got %q", cfg.DefaultConnection)
	}
}

func TestStoreValidation(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	store, _ := NewStore(cfgPath)

	cases := []struct {
		name string
		in   ConnectionInput
	}{
		{"empty name", ConnectionInput{Name: "   ", Type: DBTypeMySQL, Host: "127.0.0.1", Database: "d", Username: "u", Password: "p"}},
		{"too long name", ConnectionInput{Name: strings.Repeat("a", 65), Type: DBTypeMySQL, Host: "127.0.0.1", Database: "d", Username: "u", Password: "p"}},
		{"invalid type", ConnectionInput{Name: "x", Type: "postgres", Host: "127.0.0.1", Database: "d", Username: "u", Password: "p"}},
		{"maxRows > 1000", ConnectionInput{Name: "x", Type: DBTypeMySQL, Host: "127.0.0.1", Database: "d", Username: "u", Password: "p", MaxRows: 1001}},
		{"poolSize > 50", ConnectionInput{Name: "x", Type: DBTypeMySQL, Host: "127.0.0.1", Database: "d", Username: "u", Password: "p", PoolSize: 51}},
		{"verify-ca missing path", ConnectionInput{Name: "x", Type: DBTypeMySQL, Host: "127.0.0.1", Database: "d", Username: "u", Password: "p", TLSMode: TLSVerifyCA}},
	}
	for _, tc := range cases {
		if _, err := store.UpsertConnection(tc.in); err == nil {
			t.Errorf("case %q: expected validation error", tc.name)
		}
	}

	if _, err := store.UpdateHTTPServer(HTTPServerConfig{Enabled: true, Port: 0}); err == nil {
		t.Errorf("expected error for port 0")
	}
	if _, err := store.UpdateHTTPServer(HTTPServerConfig{Enabled: true, Port: 70000}); err == nil {
		t.Errorf("expected error for port 70000")
	}
}

func TestStoreReloadIfChanged(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	store1, _ := NewStore(cfgPath)
	_, _ = store1.UpsertConnection(ConnectionInput{
		Name: "c1", Type: DBTypeMySQL, Host: "127.0.0.1", Database: "d1", Username: "u1", Password: "p1",
	})

	store2, err := NewStore(cfgPath)
	if err != nil {
		t.Fatalf("store2 NewStore failed: %v", err)
	}
	if changed, err := store2.ReloadIfChanged(); err != nil || changed {
		t.Fatalf("expected no change initially, got changed=%v err=%v", changed, err)
	}

	// External update via store1
	_, err = store1.UpsertConnection(ConnectionInput{
		Name: "c2", Type: DBTypeStarRocks, Host: "127.0.0.1", Database: "d2", Username: "u2", Password: "p2",
	})
	if err != nil {
		t.Fatalf("store1 upsert c2 failed: %v", err)
	}

	changed, err := store2.ReloadIfChanged()
	if err != nil || !changed {
		t.Fatalf("expected reload to detect change, got changed=%v err=%v", changed, err)
	}
	if len(store2.Snapshot().Connections) != 2 {
		t.Fatalf("expected 2 connections after reload, got %d", len(store2.Snapshot().Connections))
	}
}
