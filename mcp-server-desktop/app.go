package main

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync/atomic"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
	"mcp-server-desktop/internal/config"
	"mcp-server-desktop/internal/crypto"
	"mcp-server-desktop/internal/db"
	"mcp-server-desktop/internal/logs"
	"mcp-server-desktop/internal/mcpserver"
	"mcp-server-desktop/internal/tray"
)

type ConnectionDTO struct {
	Name             string         `json:"name"`
	Type             config.DBType  `json:"type"`
	Host             string         `json:"host"`
	Port             int            `json:"port"`
	Database         string         `json:"database"`
	Username         string         `json:"username"`
	HasPassword      bool           `json:"hasPassword"`
	TLSMode          config.TLSMode `json:"tlsMode"`
	SSLCAPath        string         `json:"sslCaPath"`
	PoolSize         int            `json:"poolSize"`
	ConnectTimeoutMs int            `json:"connectTimeoutMs"`
	QueryTimeoutMs   int            `json:"queryTimeoutMs"`
	MaxRows          int            `json:"maxRows"`
	Remark           string         `json:"remark"`
}

type AppConfigDTO struct {
	ConfigPath         string                   `json:"configPath"`
	HTTPServer         config.HTTPServerConfig  `json:"httpServer"`
	DefaultConnection  string                   `json:"defaultConnection"`
	DefaultConnections map[config.DBType]string `json:"defaultConnections"`
	Connections        []ConnectionDTO          `json:"connections"`
}

type ClientSnippet struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	FileHint     string `json:"fileHint"`
	Format       string `json:"format"`
	SupportsHTTP bool   `json:"supportsHttp"`
	HTTPNote     string `json:"httpNote"`
	HTTPConfig   string `json:"httpConfig"`
	StdioConfig  string `json:"stdioConfig"`
}

type App struct {
	ctx      context.Context
	store    *config.Store
	manager  *db.Manager
	ring     *logs.Ring
	service  *mcpserver.Service
	exePath  string
	iconData []byte
	stopTray func()
	quitting atomic.Bool
}

func newApp(store *config.Store, exePath string, enableRing bool) *App {
	var ring *logs.Ring
	if enableRing {
		ring = logs.NewRing(200)
	}
	mgr := db.NewManager(store)
	svc := mcpserver.New(store, mgr, ring)
	return &App{
		store:   store,
		manager: mgr,
		ring:    ring,
		service: svc,
		exePath: exePath,
	}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	if a.ring != nil {
		a.ring.OnAdd(func(e logs.Entry) {
			if a.ctx != nil {
				wailsruntime.EventsEmit(a.ctx, "mcp:log", e)
			}
		})
	}

	snap := a.store.Snapshot()
	if snap.HTTPServer.Enabled {
		_ = a.service.StartHTTP(snap.HTTPServer.Port)
	}

	stop, err := tray.Start(a.iconData, "MCP DB Server", tray.Callbacks{
		OnShow: func() {
			if a.ctx != nil {
				wailsruntime.WindowShow(a.ctx)
				wailsruntime.WindowUnminimise(a.ctx)
			}
		},
		OnQuit: func() {
			a.QuitApp()
		},
		StatusLabel: func() string {
			st := a.service.Status()
			if st.Running {
				return fmt.Sprintf("MCP HTTP: 127.0.0.1:%d", st.Port)
			}
			return "MCP HTTP: 已停止"
		},
	})
	if err == nil {
		a.stopTray = stop
	}
}

func (a *App) beforeClose(ctx context.Context) bool {
	if a.quitting.Load() {
		return false
	}
	wailsruntime.WindowHide(ctx)
	return true
}

func (a *App) shutdown(ctx context.Context) {
	if a.stopTray != nil {
		a.stopTray()
	}
	_ = a.service.StopHTTP(ctx)
	a.manager.CloseAll()
}

func (a *App) QuitApp() {
	a.quitting.Store(true)
	if a.ctx != nil {
		wailsruntime.Quit(a.ctx)
	}
}

func (a *App) toDTO(cfg config.Config) AppConfigDTO {
	conns := make([]ConnectionDTO, 0, len(cfg.Connections))
	for _, c := range cfg.Connections {
		conns = append(conns, ConnectionDTO{
			Name:             c.Name,
			Type:             c.Type,
			Host:             c.Host,
			Port:             c.Port,
			Database:         c.Database,
			Username:         c.Username,
			HasPassword:      c.PasswordEncrypted != "",
			TLSMode:          c.TLSMode,
			SSLCAPath:        c.SSLCAPath,
			PoolSize:         c.PoolSize,
			ConnectTimeoutMs: c.ConnectTimeoutMs,
			QueryTimeoutMs:   c.QueryTimeoutMs,
			MaxRows:          c.MaxRows,
			Remark:           c.Remark,
		})
	}
	return AppConfigDTO{
		ConfigPath:         a.store.Path(),
		HTTPServer:         cfg.HTTPServer,
		DefaultConnection:  cfg.DefaultConnection,
		DefaultConnections: cfg.DefaultConnections,
		Connections:        conns,
	}
}

func (a *App) GetConfig() AppConfigDTO {
	return a.toDTO(a.store.Snapshot())
}

func (a *App) SaveConnection(in config.ConnectionInput) (AppConfigDTO, error) {
	oldName := strings.TrimSpace(in.OriginalName)
	newName := strings.TrimSpace(in.Name)
	cfg, err := a.store.UpsertConnection(in)
	if err != nil {
		return AppConfigDTO{}, err
	}
	if oldName != "" {
		a.manager.Evict(oldName)
	}
	if newName != "" {
		a.manager.Evict(newName)
	}
	return a.toDTO(cfg), nil
}

func (a *App) DeleteConnection(name string) (AppConfigDTO, error) {
	cfg, err := a.store.DeleteConnection(name)
	if err != nil {
		return AppConfigDTO{}, err
	}
	a.manager.Evict(name)
	return a.toDTO(cfg), nil
}

func (a *App) SetDefaultConnection(name string) (AppConfigDTO, error) {
	cfg, err := a.store.SetDefault(name)
	if err != nil {
		return AppConfigDTO{}, err
	}
	return a.toDTO(cfg), nil
}

func (a *App) TestConnection(in config.ConnectionInput) (*db.DataResult, error) {
	var existingEnc string
	lookup := strings.TrimSpace(in.OriginalName)
	if lookup == "" {
		lookup = strings.TrimSpace(in.Name)
	}
	if lookup != "" {
		for _, c := range a.store.Snapshot().Connections {
			if c.Name == lookup {
				existingEnc = c.PasswordEncrypted
				break
			}
		}
	}
	connCfg, err := config.NormalizeAndValidateInput(in, existingEnc)
	if err != nil {
		return nil, err
	}
	pwd, err := crypto.Decrypt(connCfg.PasswordEncrypted)
	if err != nil {
		return nil, err
	}
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return a.manager.TestConfig(ctx, connCfg, pwd)
}

func (a *App) GetServerStatus() mcpserver.HTTPStatus {
	return a.service.Status()
}

func (a *App) ToggleServer(enable bool) (mcpserver.HTTPStatus, error) {
	snap := a.store.Snapshot()
	snap.HTTPServer.Enabled = enable
	if _, err := a.store.UpdateHTTPServer(snap.HTTPServer); err != nil {
		return a.service.Status(), err
	}
	if enable {
		if err := a.service.StartHTTP(snap.HTTPServer.Port); err != nil {
			return a.service.Status(), err
		}
	} else {
		_ = a.service.StopHTTP(context.Background())
	}
	return a.service.Status(), nil
}

func (a *App) UpdateHTTPPort(port int) (mcpserver.HTTPStatus, error) {
	snap := a.store.Snapshot()
	snap.HTTPServer.Port = port
	if _, err := a.store.UpdateHTTPServer(snap.HTTPServer); err != nil {
		return a.service.Status(), err
	}
	if snap.HTTPServer.Enabled {
		if err := a.service.StartHTTP(port); err != nil {
			return a.service.Status(), err
		}
	}
	return a.service.Status(), nil
}

func (a *App) GetClientSnippets() []ClientSnippet {
	snap := a.store.Snapshot()
	port := snap.HTTPServer.Port
	if st := a.service.Status(); st.Running && st.Port > 0 {
		port = st.Port
	}
	url := fmt.Sprintf("http://127.0.0.1:%d/mcp", port)
	exeSlash := filepath.ToSlash(a.exePath)

	jsonStdio := fmt.Sprintf(`{
  "mcpServers": {
    "mcp-server-db": {
      "command": %q,
      "args": ["--mcp"]
    }
  }
}`, exeSlash)

	return []ClientSnippet{
		{
			ID:           "cursor",
			Name:         "Cursor",
			FileHint:     ".cursor/mcp.json",
			Format:       "json",
			SupportsHTTP: true,
			HTTPConfig: fmt.Sprintf(`{
  "mcpServers": {
    "mcp-server-db": {
      "url": %q
    }
  }
}`, url),
			StdioConfig: jsonStdio,
		},
		{
			ID:           "antigravity",
			Name:         "Antigravity",
			FileHint:     "mcp_config.json",
			Format:       "json",
			SupportsHTTP: true,
			HTTPConfig: fmt.Sprintf(`{
  "mcpServers": {
    "mcp-server-db": {
      "serverUrl": %q
    }
  }
}`, url),
			StdioConfig: jsonStdio,
		},
		{
			ID:           "codex",
			Name:         "Codex",
			FileHint:     "~/.codex/config.toml",
			Format:       "toml",
			SupportsHTTP: true,
			HTTPConfig: fmt.Sprintf(`[mcp_servers.mcp-server-db]
url = %q`, url),
			StdioConfig: fmt.Sprintf(`[mcp_servers.mcp-server-db]
command = %q
args = ["--mcp"]`, exeSlash),
		},
		{
			ID:           "claude-desktop",
			Name:         "Claude Desktop",
			FileHint:     "claude_desktop_config.json",
			Format:       "json",
			SupportsHTTP: false,
			HTTPNote:     "Claude Desktop 本地配置原生仅支持 stdio 模式，请直接复制下方 stdio 配置。",
			HTTPConfig:   jsonStdio,
			StdioConfig:  jsonStdio,
		},
	}
}

func (a *App) GetLogs() []logs.Entry {
	if a.ring == nil {
		return []logs.Entry{}
	}
	return a.ring.List()
}

func (a *App) ClearLogs() {
	if a.ring != nil {
		a.ring.Clear()
	}
}
