package main

import (
	"path/filepath"
	"strings"
	"testing"

	"mcp-server-nacos/internal/config"
)

func TestGetClientSnippets(t *testing.T) {
	store, _ := config.NewStore(filepath.Join(t.TempDir(), "config.json"))
	app := newApp(store, `D:\tools\mcp-server-nacos.exe`, false)
	snippets := app.GetClientSnippets()
	if len(snippets) != 4 {
		t.Fatalf("expected 4 snippets, got %d", len(snippets))
	}
	if !strings.Contains(snippets[0].HTTPConfig, "http://127.0.0.1:18081/mcp") {
		t.Fatalf("expected default port 18081, got %s", snippets[0].HTTPConfig)
	}
	if !strings.Contains(snippets[3].StdioConfig, "mcp-server-nacos.exe") {
		t.Fatalf("expected exe path in stdio snippet, got %s", snippets[3].StdioConfig)
	}
}
