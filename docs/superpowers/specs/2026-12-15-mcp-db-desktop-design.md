# mcp-server-desktop 设计文档（MySQL & StarRocks 单文件桌面 MCP 工具）

## 1. 背景与目标

现有的 `mcp-server-data` 是一个基于 Node.js 的 stdio MCP Server，仅支持通过 `.env` 配置单个 MySQL 数据库。它存在以下使用门槛：
- 需要使用方安装 Node.js 并手动编辑 `.env`；
- 多库场景下必须在 MCP 客户端中重复配置多条服务项；
- 仅支持 MySQL，无法连接 StarRocks；
- 缺乏可视化界面，不方便直接分享给团队成员使用。

本项目旨在构建一个**可一键分享的 Windows 单文件 `.exe` 桌面小工具**（位于 `mcp-server-desktop/`，保留原有 `mcp-server-data/` 不做破坏性修改），具备原生桌面窗口与系统托盘、美观易用的多连接管理界面，并同时支持 **MySQL 8.0+** 和 **StarRocks** 的安全只读 MCP 查询。

---

## 2. 范围界定

### Goals（目标）
- **单文件零依赖分发**：编译为单个 Windows x64 `.exe`（约 10–15 MB），终端用户无需安装 Go、Node.js 或数据库客户端，双击即可运行（复用 Windows 10/11 自带的 Edge WebView2）。
- **多连接 + 默认连接管理**：支持配置多个命名连接（每个连接可选 `mysql` 或 `starrocks`），指定其中一个为默认连接；MCP 工具调用时不传连接名走默认连接，传入连接名则路由到对应连接。
- **双模式 MCP 接入**：
  - **常驻 HTTP 模式（主推）**：软件启动后自动在 `127.0.0.1:<port>/mcp` 提供 Streamable HTTP MCP 服务；界面中增删改连接或切换默认库后立即生效，无需重启 AI 客户端。
  - **stdio 模式（兼容）**：支持通过 `mcp-server-db.exe --mcp` 以无头 stdio 模式运行，兼容仅支持 stdio 的 MCP 客户端。
- **原生桌面体验**：带系统托盘（关闭窗口默认最小化到托盘，托盘菜单支持打开主界面、查看服务状态、退出程序），支持 `--minimized` 启动参数。
- **安全只读与凭证保护**：继承并扩展 `mcp-server-data` 的只读 SQL 校验机制；配置文件存于用户目录 `%APPDATA%\mcp-server-db\config.json`（分享 `.exe` 不会带出个人配置），密码使用 Windows DPAPI 加密存储，绝不以明文落盘或通过 MCP 工具暴露。

### Non-Goals（非目标）
- 不支持写操作（INSERT / UPDATE / DELETE / DDL / 管理命令）。
- v1 不支持 macOS / Linux 构建，仅面向 Windows 10/11 x64（代码结构保持平台隔离，便于未来扩展）。
- v1 仅支持 MySQL 与 StarRocks，不纳入 PostgreSQL / SQL Server / Oracle（但数据库适配层保持接口可扩展）。
- 不支持将 HTTP MCP 服务暴露到局域网或公网（严格仅监听 `127.0.0.1`）。

### Anti-Goals（反目标）
- 终端用户不得需要安装任何运行时或编译工具。
- 密码不得以明文保存，也不得出现在 MCP 返回值、UI 复制配置或日志中。
- `--mcp` stdio 模式下严禁向 `stdout` 输出任何非 JSON-RPC 日志。
- 不破坏现有 `mcp-server-data/` 目录的代码与测试。

---

## 3. 约束条件

- **运行环境**：Windows 10 / 11 x64（系统自带 Edge WebView2）。
- **构建环境**：当前开发机已安装 Node.js 22 与 `winget`，未安装 Go 与 MSVC。采用 **`CGO_ENABLED=0`** 纯 Go 构建（仅需安装 Go 与 Wails v2 CLI，无需安装 Visual Studio C++ Build Tools / MinGW）。因此所有依赖（包括 WebView2、系统托盘、DPAPI 加密、SQL 解析器）都必须兼容 `CGO_ENABLED=0`。
- **配置文件位置**：默认 `%APPDATA%\mcp-server-db\config.json`，可通过 `--config <path>` 覆盖。

---

## 4. 技术方案对比（Approaches）

| 方案 | 说明 | 权衡 |
| --- | --- | --- |
| **方案 1：Go + Wails v2（已选定）** | Go 后端 + Wails v2 调用系统 WebView2 渲染前端，纯 Go 编译为单 `.exe` | 约 10–15 MB 单文件，原生窗口 + 托盘，`CGO_ENABLED=0` 只需装 Go（~150 MB）无需 MSVC，编译快；`go-sql-driver/mysql` 原生兼容 MySQL 和 StarRocks。 |
| 方案 2：Rust + Tauri v2 | 与参考工具 `ds-mcp-server.exe` 同栈 | 体积最小（~6–10 MB），但需额外安装 Rust 及 2–4 GB MSVC Build Tools，环境与编译成本更高。 |
| 方案 3：Node.js 22 SEA + 本地 Web UI | 复用现有 TS 代码打包单 `.exe`，用 Edge `--app` 窗口打开 | 无需装新工具链，但单文件约 70–90 MB，且无原生系统托盘。 |

**选定方案 1（Go + Wails v2）**：在单文件体积、原生桌面托盘体验和本机环境成本之间取得了最佳平衡。

---

## 5. 功能与架构设计

### 5.1 启动模式与 CLI 参数
同一个 `.exe`（产物名 `mcp-server-db.exe`）支持以下模式：
- **默认模式（双击运行）**：启动 Wails 主窗口 + 系统托盘 + 自动启动本地 HTTP MCP 服务（若配置启用）。具备单实例检测：若已有 GUI 实例运行，再次双击时唤起已有窗口而非重复启动。
- `--minimized`：启动后直接驻留系统托盘并开启 HTTP MCP 服务，不弹出主窗口。
- `--mcp`（别名 `--stdio`）：纯无头 stdio MCP Server 模式，不初始化 Wails 窗口、不创建托盘、不启动 HTTP 端口；仅通过 `stdin`/`stdout` 通信，错误日志输出到 `stderr`。每次解析连接时检查配置文件修改时间并在变更时热重载。
- `--config <path>`：指定自定义配置文件路径（适用于所有模式）。

### 5.2 配置模型与密码加密
配置文件为 JSON（`%APPDATA%\mcp-server-db\config.json`）：
```json
{
  "version": 1,
  "httpServer": {
    "enabled": true,
    "port": 18080
  },
  "defaultConnection": "prod-mysql",
  "connections": [
    {
      "name": "prod-mysql",
      "type": "mysql",
      "host": "127.0.0.1",
      "port": 3306,
      "database": "sales",
      "username": "mcp_readonly",
      "passwordEncrypted": "dpapi:...",
      "tlsMode": "preferred",
      "sslCaPath": "",
      "poolSize": 5,
      "connectTimeoutMs": 10000,
      "queryTimeoutMs": 30000,
      "maxRows": 1000,
      "remark": "生产只读库"
    }
  ]
}
```
- **密码加密**：调用 Windows `crypt32.dll` 的 `CryptProtectData` / `CryptUnprotectData`（当前用户作用域），以 `dpapi:<base64>` 形式持久化。前端编辑已有连接时，若用户未修改密码框则保留原密文。
- **默认值校验**：
  - `name` 唯一、去首尾空白后非空（长度 1–64）；
  - `type` 为 `mysql`（默认端口 `3306`，默认 `tlsMode: "preferred"`）或 `starrocks`（默认端口 `9030`，默认 `tlsMode: "disabled"`）；
  - `maxRows` 范围 `1..1000`（默认 `1000`），`poolSize` 范围 `1..50`（默认 `5`）；
  - 当删除当前默认连接时，自动将剩余列表的第一个连接设为默认（若为空则置空）；首次添加连接时自动设为默认。

### 5.3 数据库适配层（MySQL & StarRocks）
- **连接池管理（`PoolManager`）**：按连接名懒加载创建连接池；当某连接配置被修改或删除时，立即关闭并淘汰对应旧连接池；程序退出时统一关闭所有连接池。
- **统一返回结构**：
  ```json
  {
    "connection": "prod-mysql",
    "fields": ["id", "name"],
    "rows": [[1, "alice"]],
    "rowCount": 1,
    "elapsedMs": 12,
    "truncated": false
  }
  ```
  大整数、精确小数、日期时间统一按字符串/安全 JSON 值返回，避免前端或 JS 客户端精度丢失。
- **MySQL 8.0+ 适配器**：
  - 使用 `go-sql-driver/mysql`（`multiStatements=false`、`charset=utf8mb4`）。
  - 只读执行：获取连接后设置 `SET SESSION max_execution_time = <ms>`，开启 `START TRANSACTION READ ONLY`，执行查询后 `ROLLBACK`；若超时或出错则直接废弃该连接。
  - 元数据查询：`SELECT DATABASE() AS db, VERSION() AS version`、`information_schema.TABLES`、`information_schema.COLUMNS`、`information_schema.STATISTICS`。
- **StarRocks 适配器**：
  - 使用 `go-sql-driver/mysql` 并开启 `interpolateParams=true`（使用文本协议替代服务端预处理语句，规避 StarRocks 对 `COM_STMT_PREPARE` 的兼容性限制），`multiStatements=false`。
  - 只读执行：不使用 `START TRANSACTION READ ONLY`（StarRocks OLAP 不支持），改为 `SET SESSION query_timeout = <ceil(ms/1000)>` + Go `context.WithTimeout` 控制超时，配合严格 SQL 校验器和只读账号保障安全。
  - 元数据查询：`test_connection`、`list_tables`、`describe_table` 与 MySQL 一致；`list_indexes` 使用 `SHOW INDEX FROM \`<tableName>\``（对表名做严格标识符校验与反引号转义），并将返回列统一映射为 `INDEX_NAME`、`COLUMN_NAME`、`SEQ_IN_INDEX`、`IS_UNIQUE`、`INDEX_TYPE`。

### 5.4 只读 SQL 安全校验
保留与 `mcp-server-data` 一致的安全防线：
- 最大长度 32768 字符；
- 拒绝注释（`/*`、`--`、`#`）、用户/系统变量（`@`、`:=`）、反斜杠 `\`、NUL 字节；
- 通过 MySQL 方言 SQL AST 解析器验证：**仅允许单条 `SELECT`**（支持常用聚合、JOIN、子查询、窗口函数和只读 CTE）；
- 拒绝锁定读（`FOR UPDATE` / `LOCK IN SHARE MODE`）、文件导出（`INTO OUTFILE` / `INTO DUMPFILE`）、跨库表引用（限定当前连接的 `database`）；
- 函数白名单校验：包含 `mcp-server-data` 原有全部只读函数，并补充 StarRocks 常用只读分析函数（如 `APPROX_COUNT_DISTINCT`、`BITMAP_COUNT`、`HLL_CARDINALITY`、`DATE_TRUNC`、`SPLIT`、`ARRAY_LENGTH`、`JSON_QUERY`、`GET_JSON_STRING`、`GET_JSON_INT`、`GET_JSON_DOUBLE`、`PARSE_JSON`）；
- 行数限制：自动对最外层 `LIMIT` 封顶为 `min(limit, maxRows) + 1`，多取一行用于准确判断 `truncated`。

### 5.5 MCP 工具定义（共 7 个）
所有工具均标记 `readOnlyHint: true`、`destructiveHint: false`。

| 工具名 | 参数 | 说明 |
| --- | --- | --- |
| `list_connections` | 无 | 列出所有已配置连接（仅返回 `name`、`type`、`database`、`remark`、`isDefault`，绝不返回地址和账号密码） |
| `test_connection` | `connection?: string` | 测试指定/默认连接连通性，返回库名、版本及耗时 |
| `list_tables` | `connection?: string`, `keyword?: string` | 按表名子串查询表、视图与注释 |
| `describe_table` | `connection?: string`, `tableName: string` | 查看字段类型、可空性、默认值、键和注释 |
| `list_indexes` | `connection?: string`, `tableName: string` | 查看表索引信息 |
| `query` | `connection?: string`, `sql: string`, `limit?: number (1..1000, 默认 100)` | 执行只读 `SELECT` 查询 |
| `explain` | `connection?: string`, `sql: string` | 查看 `SELECT` 执行计划 |

**连接路由规则**：
- `connection` 省略或为空字符串 → 使用 `defaultConnection`；若尚未配置默认连接，返回友好错误提示用户在桌面端配置。
- `connection` 指定了名称 → 查找同名连接；若不存在，返回错误信息并附上当前可用连接名列表，方便 AI 自动纠正。

### 5.6 桌面界面设计
界面追求现代、清爽、上手零成本，分为 3 个主要视图（左侧简洁导航栏 + 右侧主内容区）：
1. **连接管理（默认首页）**：
   - 顶部工具栏：搜索过滤 + “+ 新增连接”按钮。
   - 卡片/列表展示所有连接：清晰区分 **MySQL**（蓝）与 **StarRocks**（紫）标签，默认连接带高亮徽标；每项提供“设为默认”、“测试连接”（直接显示版本号与毫秒耗时）、“编辑”、“复制”、“删除”。
   - 新增/编辑弹窗：切换数据库类型时自动联动默认端口（3306 ↔ 9030）与默认 TLS 选项；基础字段（名称、类型、地址、端口、库名、用户名、密码、备注）直接展示，高级参数（TLS/CA 证书路径、连接池大小、超时、最大行数）折叠收纳；弹窗内支持“测试连接”后再保存。
2. **MCP 服务与客户端接入**：
   - 展示本地 HTTP MCP 服务状态（运行中 / 已停止）、监听地址 `http://127.0.0.1:<port>/mcp`、启停开关与端口修改。
   - 一键复制常用客户端配置，提供 **HTTP 模式（推荐）** 与 **stdio 模式（自动填入当前 `.exe` 真实路径）** 切换（以下各客户端模板格式为设计默认决定）：
     - **Cursor**（JSON）：HTTP 使用 `{"mcpServers":{"mcp-server-db":{"url":"http://127.0.0.1:<port>/mcp"}}}`；stdio 使用 `command` + `args: ["--mcp"]`。
     - **Antigravity**（JSON）：HTTP 使用 `{"mcpServers":{"mcp-server-db":{"serverUrl":"http://127.0.0.1:<port>/mcp"}}}`；stdio 使用 `command` + `args: ["--mcp"]`。
     - **Codex**（TOML）：HTTP 使用 `[mcp_servers.mcp-server-db]` + `url = "http://127.0.0.1:<port>/mcp"`；stdio 使用 `command` + `args = ["--mcp"]`。
     - **Claude Desktop**（JSON）：其本地配置仅原生支持 stdio，界面自动给出 `command` + `args: ["--mcp"]` 配置，并在 HTTP 视图下提示改用 stdio 接入。
3. **调用日志**（设计默认决定）：
   - 仅在 GUI 进程内使用内存环形缓冲区保存最近 200 条 HTTP MCP 调用记录（时间、连接名、工具名、耗时、成功/失败摘要），退出即清空，不落盘、不做跨进程 `--mcp` 子进程日志聚合；`--mcp` stdio 模式的错误日志按 MCP 规范输出至 `stderr`；所有日志自动脱敏，不记录密码。

---

## 6. 留给实现者决定的事项

以下细节由实现阶段根据 Go 生态实测择优敲定（前提是严格满足 `CGO_ENABLED=0`）：
- MCP Go SDK 选型（如官方 `github.com/modelcontextprotocol/go-sdk` 或 `github.com/mark3labs/mcp-go`，需原生支持 Streamable HTTP 与 stdio）；
- Go MySQL 方言 SQL AST 解析器选型（需支持 CTE、窗口函数及 `CGO_ENABLED=0`）；
- 无 CGO 的 Windows 系统托盘库（如 `github.com/energye/systray` 或纯 Win32 `Shell_NotifyIconW` 封装）与单实例互斥锁（Windows `CreateMutexW`）；
- 前端 UI 具体框架（React/Vue/Vanilla + Tailwind 或轻量 CSS）及构建目录结构。
