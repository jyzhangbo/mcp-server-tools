# mcp-server-desktop (`mcp-server-db.exe`)

面向 Windows 10/11 的单文件桌面 MCP Server，支持可视化管理多个 **MySQL 8.0+** 与 **StarRocks** 只读数据库连接，带默认库路由、系统托盘与双模式（Streamable HTTP / stdio）MCP 接入。

## 快速使用（分享给同事）

只需将编译好的单个 `mcp-server-db.exe` 发给同事即可，**无需安装 Go、Node.js 或任何数据库驱动**：

1. 双击运行 `mcp-server-db.exe`。
2. 在「连接管理」中添加一个或多个 MySQL / StarRocks 只读连接，并标记一个**默认连接**。
3. 切换到「客户端接入」，一键复制 Cursor / Antigravity / Codex / Claude Desktop 的配置粘贴到对应客户端即可。
4. 关闭窗口后程序会自动最小化到系统托盘，继续在后台提供本地 HTTP MCP 服务；右键托盘图标可重新打开或彻底退出。

## 命令行参数

- 无参数（双击）：打开主窗口 + 系统托盘 + 启动本地 HTTP MCP 服务（默认 `http://127.0.0.1:18080/mcp`）。
- `--minimized`：启动后直接最小化到系统托盘。
- `--mcp`（或 `--stdio`）：纯无头 stdio 模式运行 MCP Server，供仅支持 stdio 的客户端拉起（不弹窗口、不占端口、自动热重载配置变更）。
- `--config <路径>`：指定自定义配置文件路径（默认保存在 `%APPDATA%\mcp-server-db\config.json`，密码使用 Windows DPAPI 加密，分享 `.exe` 不会泄露个人配置）。

## MCP 工具列表（7 个只读工具）

- `list_connections`：列出已配置连接名、类型、库名、备注与默认标识（绝不返回地址或密码）
- `test_connection`：测试指定或默认连接连通性
- `list_tables`：按关键字查询表、视图及注释
- `describe_table`：查看表字段结构
- `list_indexes`：查看表索引（MySQL 与 StarRocks 均兼容）
- `query`：执行单条只读 `SELECT`（默认返回 100 行，上限 1000 行）
- `explain`：查看 `SELECT` 执行计划

所有查询工具均支持可选参数 `connection`：不传时自动使用默认连接，传入连接名时路由到对应数据库。

## 本地开发与重新打包

需要 Go 1.24+、Node.js 22+ 和 Wails v2 CLI（纯 Go `CGO_ENABLED=0`，无需 MSVC）：

```powershell
Set-Location D:\project\mcp-server-tools\mcp-server-desktop
$env:CGO_ENABLED = "0"
go test ./... -v
Set-Location frontend; npm.cmd install; npm.cmd run build; Set-Location ..
wails build -clean -s -ldflags "-s -w"
```

产物位于 `build/bin/mcp-server-db.exe`。
