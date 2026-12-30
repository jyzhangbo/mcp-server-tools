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
		t.Fatalf("NewStore: %v", err)
	}
	snap := store.Snapshot()
	if !snap.HTTPServer.Enabled || snap.HTTPServer.Port != 18081 {
		t.Fatalf("expected default HTTP port 18081, got %+v", snap.HTTPServer)
	}

	mask := true
	updated, err := store.UpsertConnection(ConnectionInput{
		Name:        "dev-nacos",
		ServerAddr:  "127.0.0.1:8848",
		AuthMode:    AuthNone,
		MaskSecrets: &mask,
		Remark:      "开发环境",
	})
	if err != nil {
		t.Fatalf("UpsertConnection: %v", err)
	}
	if updated.DefaultConnection != "dev-nacos" || len(updated.Connections) != 1 {
		t.Fatalf("unexpected updated config: %+v", updated)
	}
	c := updated.Connections[0]
	if c.ServerAddr != "http://127.0.0.1:8848" || c.ContextPath != "/nacos" || c.DefaultGroup != "DEFAULT_GROUP" || !c.MaskSecrets || c.TimeoutMs != 10000 {
		t.Fatalf("unexpected normalized connection: %+v", c)
	}
}

func TestStoreBasicAuthPreservesEncryptedPassword(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	store, _ := NewStore(cfgPath)

	_, err := store.UpsertConnection(ConnectionInput{
		Name:       "prod-nacos",
		ServerAddr: "https://nacos.example.com:8848",
		AuthMode:   AuthBasic,
		Username:   "nacos",
		Password:   "super-secret-nacos-pwd",
	})
	if err != nil {
		t.Fatalf("initial upsert: %v", err)
	}

	// Edit without password -> must preserve existing encrypted password
	_, err = store.UpsertConnection(ConnectionInput{
		OriginalName:     "prod-nacos",
		Name:             "prod-nacos",
		ServerAddr:       "https://nacos.example.com:8848",
		AuthMode:         AuthBasic,
		Username:         "nacos",
		Password:         "",
		DefaultNamespace: "prod",
	})
	if err != nil {
		t.Fatalf("edit upsert: %v", err)
	}

	conn, pwd, err := store.ResolveConnection("prod-nacos")
	if err != nil {
		t.Fatalf("ResolveConnection: %v", err)
	}
	if pwd != "super-secret-nacos-pwd" || conn.DefaultNamespace != "prod" {
		t.Fatalf("expected preserved password & updated namespace, got pwd=%q ns=%q", pwd, conn.DefaultNamespace)
	}

	raw, _ := os.ReadFile(cfgPath)
	if strings.Contains(string(raw), "super-secret-nacos-pwd") {
		t.Fatalf("plaintext password leaked to config.json")
	}
}

func TestStoreValidationAndDeletePromotion(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	store, _ := NewStore(cfgPath)

	// Basic auth without password on create -> error
	if _, err := store.UpsertConnection(ConnectionInput{
		Name: "bad", ServerAddr: "127.0.0.1:8848", AuthMode: AuthBasic, Username: "nacos", Password: "",
	}); err == nil {
		t.Fatalf("expected error for missing password in basic auth")
	}

	_, _ = store.UpsertConnection(ConnectionInput{Name: "c1", ServerAddr: "127.0.0.1:8848", AuthMode: AuthNone})
	_, _ = store.UpsertConnection(ConnectionInput{Name: "c2", ServerAddr: "127.0.0.1:8849", AuthMode: AuthNone})
	cfg, err := store.DeleteConnection("c1")
	if err != nil || cfg.DefaultConnection != "c2" {
		t.Fatalf("expected c2 promoted to default, got %q err=%v", cfg.DefaultConnection, err)
	}
}
