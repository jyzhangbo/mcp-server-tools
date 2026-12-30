# mcp-server-nacos (`mcp-server-nacos.exe`)

面向 Windows 10/11 的单文件桌面 Nacos MCP Server（Go + Wails v2），支持可视化管理多套 **Nacos 2.x / 1.x** 环境、默认环境与默认命名空间配置、智能敏感信息脱敏、系统托盘常驻以及 **Streamable HTTP / stdio** 双模式只读 MCP 接入。

## 快速使用（可直接分享给同事）

只需将编译好的单个 `mcp-server-nacos.exe` 发给同事即可，**无需安装 Go、Node.js 或其他依赖**：

1. 双击运行 `mcp-server-nacos.exe`。
2. 在「**环境管理**」中添加一套或多套 Nacos 环境（支持无鉴权或账号密码登录 `/v1/auth/login`），设置默认环境及可选默认命名空间/分组。
3. 切换到「**客户端接入**」，一键复制 **Cursor / Antigravity / Codex / Claude Desktop** 的配置粘贴到对应客户端即可。
4. 关闭窗口后程序自动最小化到系统托盘，继续在后台提供本地 HTTP MCP 服务（默认 `http://127.0.0.1:18081/mcp`）。

## 命令行参数

- 无参数（双击）：打开主窗口 + 系统托盘 + 启动本地 HTTP MCP 服务（默认端口 `18081`，严格仅监听 `127.0.0.1`）。
- `--minimized`：启动后直接最小化到系统托盘。
- `--mcp`（或 `--stdio`）：纯无头 stdio 模式运行 MCP Server，供客户端按需拉起（不弹窗口、不占端口、自动热重载配置变更）。
- `--config <路径>`：指定自定义配置文件路径（默认保存在 `%APPDATA%\mcp-server-nacos\config.json`，密码通过 Windows DPAPI 本地加密，分享 `.exe` 不会泄露个人配置）。

## MCP 工具列表（8 个只读工具）

| 工具 | 说明 |
| --- | --- |
| `list_connections` | 列出已配置的 Nacos 环境、默认命名空间/分组、脱敏开关及默认标识（不返回地址或密码） |
| `test_connection` | 测试指定或默认 Nacos 环境连通性与鉴权状态 |
| `list_namespaces` | 列出命名空间列表（含 ID、显示名与配置数量） |
| `list_configs` | 分页模糊搜索配置元数据（支持按命名空间 ID 或显示名、`dataId`、`group` 和内容 `keyword`） |
| `get_config` | 读取指定配置全文（默认自动脱敏密码/密钥/Token，可在桌面端按环境开关） |
| `list_config_history` | 查看配置历史变更版本列表（`nid`、时间、操作人、操作类型） |
| `get_config_history` | 读取指定历史版本 `nid` 的配置内容 |
| `diff_configs` | 对比两份配置的行级差异（支持跨环境对比、跨命名空间对比、线上与历史版本对比） |

## 本地开发与重新打包

需要 Go 1.24+、Node.js 22+ 和 Wails v2 CLI（纯 Go `CGO_ENABLED=0`，无需 MSVC）：

```powershell
Set-Location D:\project\mcp-server-tools\mcp-server-nacos
$env:CGO_ENABLED = "0"
Set-Location frontend; npm.cmd ci; npm.cmd run build; Set-Location ..
go test ./... -v
wails build -clean -s -ldflags "-s -w"
```

打包产物位于 `build/bin/mcp-server-nacos.exe`。
