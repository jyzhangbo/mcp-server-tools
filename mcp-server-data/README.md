# mcp-server-data (`mcp-server-db.exe`)

面向 Windows 10/11 的单文件桌面 MCP Server（Go + Wails v2），支持可视化分组管理多个 **MySQL 8.0+** 与 **StarRocks** 只读数据库连接，支持按数据库类型独立配置默认连接、系统托盘常驻以及 **Streamable HTTP / stdio** 双模式 MCP 接入。

## 快速使用（可直接分享给同事）

只需将编译好的单个 `mcp-server-db.exe` 发给同事即可，**无需安装 Go、Node.js 或任何数据库驱动**：

1. 双击运行 `mcp-server-db.exe`。
2. 在「**连接管理**」中按 **MySQL** / **StarRocks** 分组添加只读连接，并可为每种数据库各自指定一个**默认连接**。
3. 切换到「**客户端接入**」，一键复制 **Cursor / Antigravity / Codex / Claude Desktop** 的配置粘贴到对应客户端即可。
4. 关闭窗口后程序会自动最小化到系统托盘，继续在后台提供本地 HTTP MCP 服务；右键托盘图标可重新打开或彻底退出。

## 命令行参数

- 无参数（双击）：打开主窗口 + 系统托盘 + 启动本地 HTTP MCP 服务（默认 `http://127.0.0.1:18080/mcp`，严格仅监听本机回环）。
- `--minimized`：启动后直接最小化到系统托盘。
- `--mcp`（或 `--stdio`）：纯无头 stdio 模式运行 MCP Server，供客户端按需拉起（不弹窗口、不占端口、自动热重载配置变更）。
- `--config <路径>`：指定自定义配置文件路径（默认保存在 `%APPDATA%\mcp-server-db\config.json`，密码使用 Windows DPAPI 本地加密，分享 `.exe` 不会泄露个人配置）。

## MCP 工具列表（7 个只读工具）

| 工具 | 说明 |
| --- | --- |
| `list_connections` | 列出已配置连接名、类型、库名、备注以及各类型默认标识（绝不返回地址或密码） |
| `test_connection` | 测试指定连接或默认连接的连通性 |
| `list_tables` | 按关键字查询表、视图及注释 |
| `describe_table` | 查看表字段结构 |
| `list_indexes` | 查看表索引（MySQL 与 StarRocks 均兼容） |
| `query` | 执行单条只读 `SELECT`（默认返回 100 行，上限 1000 行） |
| `explain` | 查看 `SELECT` 执行计划 |

**连接路由规则**：所有查询与元数据工具均支持可选参数 `connection` 和 `dbType`（`mysql` / `starrocks`）：
- 传入 `connection`：直接使用指定名称的连接；
- 未传 `connection` 但传入 `dbType`：自动使用对应数据库类型的默认连接（如“查 MySQL”走 MySQL 默认库、“查 StarRocks”走 StarRocks 默认库）；
- 均未传：使用全局默认连接。

## 本地开发与重新打包

需要 Go 1.24+、Node.js 22+ 和 Wails v2 CLI（纯 Go `CGO_ENABLED=0`，无需 MSVC）：

```powershell
Set-Location D:\project\mcp-server-tools\mcp-server-data
$env:CGO_ENABLED = "0"
go test ./... -v
Set-Location frontend; npm.cmd install; npm.cmd run build; Set-Location ..
wails build -clean -s -ldflags "-s -w"
```

打包产物位于 `build/bin/mcp-server-db.exe`。
