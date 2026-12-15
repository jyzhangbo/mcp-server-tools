package main

import (
	"context"
	"embed"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"mcp-server-desktop/internal/config"
	"mcp-server-desktop/internal/tray"
)

//go:embed all:frontend/dist
var assets embed.FS

//go:embed build/windows/icon.ico
var appIcon []byte

const windowTitle = "MCP DB Server"

func main() {
	mcpMode := flag.Bool("mcp", false, "以无头 stdio 模式运行 MCP Server")
	stdioMode := flag.Bool("stdio", false, "同 --mcp，以无头 stdio 模式运行 MCP Server")
	minimized := flag.Bool("minimized", false, "启动后最小化到系统托盘")
	configPath := flag.String("config", "", "指定自定义配置文件路径")
	flag.Parse()

	store, err := config.NewStore(*configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "加载配置失败: %v\n", err)
		os.Exit(1)
	}

	exePath, _ := os.Executable()

	if *mcpMode || *stdioMode {
		app := newApp(store, exePath, false)
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		defer app.manager.CloseAll()
		if err := app.service.RunStdio(ctx); err != nil {
			fmt.Fprintf(os.Stderr, "MCP stdio 运行失败: %v\n", err)
			os.Exit(1)
		}
		return
	}

	release, alreadyRunning := tray.AcquireSingleInstance("Global\\mcp-server-db-single-instance", windowTitle)
	if alreadyRunning {
		return
	}
	defer release()

	app := newApp(store, exePath, true)
	app.iconData = appIcon

	err = wails.Run(&options.App{
		Title:       windowTitle,
		Width:       1060,
		Height:      700,
		MinWidth:    860,
		MinHeight:   580,
		StartHidden: *minimized,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		BackgroundColour: &options.RGBA{R: 248, G: 250, B: 252, A: 1},
		OnStartup:        app.startup,
		OnBeforeClose:    app.beforeClose,
		OnShutdown:       app.shutdown,
		Bind: []any{
			app,
		},
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "启动桌面界面失败: %v\n", err)
		os.Exit(1)
	}
}
