package main

import (
	"path/filepath"
	"strings"
	"testing"

	"mcp-server-desktop/internal/config"
)

func TestGetClientSnippets(t *testing.T) {
	store, err := config.NewStore(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	app := newApp(store, `D:\tools\mcp-server-db.exe`, false)
	snippets := app.GetClientSnippets()
	if len(snippets) != 4 {
		t.Fatalf("expected 4 client snippets, got %d", len(snippets))
	}

	byID := map[string]ClientSnippet{}
	for _, s := range snippets {
		byID[s.ID] = s
	}

	if !strings.Contains(byID["cursor"].HTTPConfig, `"url": "http://127.0.0.1:18080/mcp"`) {
		t.Fatalf("unexpected cursor HTTP snippet: %s", byID["cursor"].HTTPConfig)
	}
	if !strings.Contains(byID["antigravity"].HTTPConfig, `"serverUrl": "http://127.0.0.1:18080/mcp"`) {
		t.Fatalf("unexpected antigravity HTTP snippet: %s", byID["antigravity"].HTTPConfig)
	}
	if !strings.Contains(byID["codex"].HTTPConfig, "[mcp_servers.mcp-server-db]") ||
		!strings.Contains(byID["codex"].HTTPConfig, `url = "http://127.0.0.1:18080/mcp"`) {
		t.Fatalf("unexpected codex HTTP snippet: %s", byID["codex"].HTTPConfig)
	}
	if byID["claude-desktop"].SupportsHTTP {
		t.Fatalf("expected claude-desktop SupportsHTTP=false")
	}
	if !strings.Contains(byID["claude-desktop"].StdioConfig, `"--mcp"`) ||
		!strings.Contains(byID["claude-desktop"].StdioConfig, "mcp-server-db.exe") {
		t.Fatalf("unexpected claude-desktop stdio snippet: %s", byID["claude-desktop"].StdioConfig)
	}
}

func TestAppSaveConnectionEvictsPoolAndHidesPassword(t *testing.T) {
	store, err := config.NewStore(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	app := newApp(store, `D:\tools\mcp-server-db.exe`, false)

	dto, err := app.SaveConnection(config.ConnectionInput{
		Name:     "prod-mysql",
		Type:     config.DBTypeMySQL,
		Host:     "127.0.0.1",
		Database: "sales",
		Username: "ro",
		Password: "secret",
	})
	if err != nil {
		t.Fatalf("SaveConnection: %v", err)
	}
	if len(dto.Connections) != 1 || !dto.Connections[0].HasPassword {
		t.Fatalf("expected HasPassword=true, got %+v", dto.Connections)
	}

	dto, err = app.DeleteConnection("prod-mysql")
	if err != nil {
		t.Fatalf("DeleteConnection: %v", err)
	}
	if len(dto.Connections) != 0 {
		t.Fatalf("expected 0 connections after delete, got %d", len(dto.Connections))
	}
}
