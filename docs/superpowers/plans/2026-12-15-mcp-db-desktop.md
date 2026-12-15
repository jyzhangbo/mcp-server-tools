# mcp-server-desktop Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build a shareable, standalone single-file Windows `.exe` (`mcp-server-db.exe`) using Go + Wails v2 that provides a modern desktop UI + system tray to manage multiple named MySQL 8.0+ and StarRocks connections (with a default connection) and exposes 7 read-only MCP tools over both Streamable HTTP and stdio.

**Architecture:** All new code lives under `mcp-server-desktop/` (leaving `mcp-server-data/` untouched). A pure-Go (`CGO_ENABLED=0`) backend handles Windows DPAPI credential encryption, JSON config storage in `%APPDATA%\mcp-server-db\config.json`, TiDB SQL AST read-only validation, lazy MySQL/StarRocks connection pooling, and MCP serving via the official Go MCP SDK (`StreamableHTTP` on `127.0.0.1:<port>/mcp` and headless `--mcp` stdio). A React + TypeScript + Vite frontend is embedded into the Wails v2 binary and paired with a pure-Go Win32 system tray and single-instance mutex.

**Tech Stack:** Go 1.24+, Wails v2 (`CGO_ENABLED=0`), `github.com/go-sql-driver/mysql`, `github.com/modelcontextprotocol/go-sdk`, `github.com/pingcap/tidb/pkg/parser`, `golang.org/x/sys/windows`, React + Vite + TypeScript.

**Spec:** [2026-12-15-mcp-db-desktop-design.md](file:///d:/project/mcp-server-tools/docs/superpowers/specs/2026-12-15-mcp-db-desktop-design.md)

## Global Constraints

- Target platform: Windows 10/11 x64 single `.exe` (`mcp-server-db.exe`), relying only on built-in Edge WebView2.
- Pure-Go build: `CGO_ENABLED=0` across all packages, tests, and final Wails build (no MSVC/MinGW required).
- Keep `mcp-server-data/` completely unmodified.
- Default config path: `%APPDATA%\mcp-server-db\config.json` (overrideable via `--config <path>`).
- Passwords must be encrypted at rest with Windows DPAPI (`dpapi:<base64>`) and never returned by MCP tools, logs, or UI copy snippets.
- HTTP MCP server must strictly bind to `127.0.0.1:<port>` (never `0.0.0.0`).
- `--mcp` / `--stdio` mode must never initialize Wails/tray/HTTP or write non-JSON-RPC output to `stdout`.
- Strictly read-only: single `SELECT` only, max SQL length `32768`, row cap `1..1000` (default `100` for `query`, `1000` max).

## Review Focus

- Calling any DB MCP tool when no connections are configured or `defaultConnection` is empty must return a clear, actionable Chinese error without panicking (pinned in Task 5).
- Editing an existing connection with an empty password input must preserve the existing `passwordEncrypted` DPAPI value rather than erasing it (pinned in Task 2).
- Updating or deleting a connection must immediately close and evict its cached `*sql.DB` pool so subsequent calls use the updated target (pinned in Task 4).
- StarRocks `list_indexes` (`SHOW INDEX FROM \`<table>\``) must reject table names with backticks, quotes, spaces, or semicolons before SQL interpolation (pinned in Task 4).
- `--mcp` stdio mode must produce zero non-JSON-RPC bytes on `stdout` and hot-reload `config.json` when updated externally (pinned in Task 5 & Task 8).

---

## File Structure

- `mcp-server-desktop/go.mod`, `wails.json`, `build/windows/icon.ico` — Go module, Wails v2 project config, app/tray icon
- `mcp-server-desktop/internal/crypto/dpapi_windows.go`, `dpapi_other.go`, `dpapi_test.go` — Windows DPAPI encrypt/decrypt (`dpapi:<base64>`)
- `mcp-server-desktop/internal/config/store.go`, `store_test.go` — Config schema, defaults, validation, atomic save/load, mtime-based reload
- `mcp-server-desktop/internal/sqlval/validator.go`, `validator_test.go` — TiDB MySQL 8.0 AST read-only `SELECT` validator, MySQL + StarRocks function allowlist, outer `LIMIT` clamping
- `mcp-server-desktop/internal/db/types.go`, `mysql.go`, `starrocks.go`, `manager.go`, `manager_test.go` — `Database` interface, `DataResult`, MySQL adapter, StarRocks adapter, lazy `PoolManager`
- `mcp-server-desktop/internal/logs/ring.go`, `ring_test.go` — Thread-safe in-memory ring buffer (cap 200) for HTTP MCP call logs
- `mcp-server-desktop/internal/mcpserver/server.go`, `http.go`, `server_test.go` — 7 MCP tools, connection routing, Streamable HTTP lifecycle controller, stdio runner
- `mcp-server-desktop/internal/tray/tray_windows.go`, `tray_other.go`, `single_instance_windows.go`, `single_instance_other.go` — Pure-Go Win32 system tray (`Shell_NotifyIconW`) and single-instance mutex (`CreateMutexW`)
- `mcp-server-desktop/app.go`, `app_test.go`, `main.go` — Wails bound methods, client snippet generator (Cursor/Antigravity/Codex/Claude Desktop), CLI mode dispatch
- `mcp-server-desktop/frontend/` — Vite + React + TypeScript desktop UI (Connections, MCP Service & Client Setup, Call Logs)

---

### Task 1: Toolchain Setup & Go Module Bootstrap

**Files:**
- Create: `mcp-server-desktop/go.mod`
- Create: `mcp-server-desktop/wails.json`
- Create: `mcp-server-desktop/build/windows/icon.ico`

**Interfaces:**
- Consumes: none
- Produces: Go 1.24+ and Wails v2 CLI installed on host; initialized `mcp-server-desktop` Go module verified with `CGO_ENABLED=0`.

- [ ] **Step 1: Install Go and Wails v2 CLI**

Run in PowerShell:
```powershell
winget install -e --id GoLang.Go --accept-package-agreements --accept-source-agreements
```
Refresh `PATH` in subsequent shells (`$env:PATH = "$env:ProgramFiles\Go\bin;$env:USERPROFILE\go\bin;$env:PATH"`), then install Wails v2 CLI:
```powershell
$env:CGO_ENABLED="0"
go install github.com/wailsapp/wails/v2/cmd/wails@latest
```
Expected: `go version` prints `go1.2x.x windows/amd64` and `wails version` prints `v2.x.x`.

- [ ] **Step 2: Initialize `mcp-server-desktop/go.mod` and fetch core dependencies**

Create `mcp-server-desktop/go.mod` with module `mcp-server-desktop` and fetch:
- `github.com/go-sql-driver/mysql`
- `github.com/modelcontextprotocol/go-sdk`
- `github.com/pingcap/tidb/pkg/parser`
- `github.com/wailsapp/wails/v2`
- `golang.org/x/sys`

Run: `go mod tidy` (with `CGO_ENABLED=0`).
Expected: exits 0, `go.sum` generated.

- [ ] **Step 3: Create `mcp-server-desktop/wails.json` and valid `build/windows/icon.ico`**

Configure `wails.json` with `name: "mcp-server-db"`, `outputfilename: "mcp-server-db"`, `frontend:install: "npm.cmd install"`, `frontend:build: "npm.cmd run build"`, `author.name: "mcp-server-tools"`. Generate a clean 32x32 RGBA `.ico` file at `mcp-server-desktop/build/windows/icon.ico` (used by both Wails exe icon and Win32 system tray).

- [ ] **Step 4: Commit**

```powershell
git add docs/superpowers/specs/2026-12-15-mcp-db-desktop-design.md docs/superpowers/plans/2026-12-15-mcp-db-desktop.md mcp-server-desktop/go.mod mcp-server-desktop/go.sum mcp-server-desktop/wails.json mcp-server-desktop/build/windows/icon.ico
git commit -m "chore: bootstrap mcp-server-desktop Go module and Wails config"
```

---

### Task 2: DPAPI Secret Encryption & Multi-Connection Config Store

**Files:**
- Create: `mcp-server-desktop/internal/crypto/dpapi_windows.go`
- Create: `mcp-server-desktop/internal/crypto/dpapi_other.go`
- Create: `mcp-server-desktop/internal/crypto/dpapi_test.go`
- Create: `mcp-server-desktop/internal/config/store.go`
- Create: `mcp-server-desktop/internal/config/store_test.go`

**Interfaces:**
- Consumes: `golang.org/x/sys/windows`
- Produces:
  - `crypto.Encrypt(plaintext string) (string, error)` (returns `"dpapi:<base64>"`)
  - `crypto.Decrypt(ciphertext string) (string, error)`
  - `config.DBType` (`"mysql"` | `"starrocks"`), `config.TLSMode` (`"disabled"` | `"preferred"` | `"required"` | `"verify-ca"`)
  - `config.HTTPServerConfig`, `config.ConnectionConfig`, `config.Config`, `config.ConnectionInput`
  - `config.DefaultConfigPath() (string, error)` (`%APPDATA%\mcp-server-db\config.json`)
  - `config.NewStore(path string) (*Store, error)`
  - `(*Store).Snapshot() Config`
  - `(*Store).ReloadIfChanged() (bool, error)`
  - `(*Store).UpsertConnection(in ConnectionInput) (Config, error)`
  - `(*Store).DeleteConnection(name string) (Config, error)`
  - `(*Store).SetDefault(name string) (Config, error)`
  - `(*Store).UpdateHTTPServer(cfg HTTPServerConfig) (Config, error)`
  - `(*Store).ResolveConnection(name string) (ConnectionConfig, string, error)` (returns config + decrypted password)

- [ ] **Step 1: Write failing DPAPI and Config Store tests**

In `internal/crypto/dpapi_test.go`:
- `TestEncryptDecryptRoundTrip`: asserts `Encrypt("s3cr3t!@#")` has prefix `"dpapi:"`, does not contain `"s3cr3t"`, and `Decrypt` returns `"s3cr3t!@#"`.
- `TestDecryptRejectsInvalidPrefix`: asserts `Decrypt("plain:abc")` returns an error.

In `internal/config/store_test.go`:
- `TestStoreDefaultsAndUpsert`: creates store in `t.TempDir()`, asserts initial `HTTPServer` is `{Enabled: true, Port: 18080}`; upserting first connection (`type: "starrocks"`, `port: 0`) defaults `Port` to `9030`, `TLSMode` to `"disabled"`, `PoolSize` to `5`, `MaxRows` to `1000`, and automatically sets `DefaultConnection` to that connection's name.
- `TestStoreEditPreservesPasswordWhenEmpty` *(Review Focus #2)*: upserts connection with password `"topsecret"`, then calls `UpsertConnection` with same `Name`, updated `Remark`, and empty `Password: ""`; asserts `ResolveConnection` still decrypts `"topsecret"` and on-disk JSON never contains `"topsecret"`.
- `TestStoreDeleteDefaultPromotesNext`: with 2 connections, deletes default and asserts remaining connection becomes `DefaultConnection`; deletes last connection and asserts `DefaultConnection == ""`.
- `TestStoreValidation`: rejects empty name, name > 64 chars, invalid `type`, `maxRows > 1000`, `poolSize > 50`, `verify-ca` without `sslCaPath`, invalid HTTP port (`0` or `70000`).
- `TestStoreReloadIfChanged`: modifies file externally and asserts `ReloadIfChanged()` returns `true` and reflects the new connection.

- [ ] **Step 2: Run tests to verify they fail**

Run: `$env:CGO_ENABLED="0"; go test ./internal/crypto/... ./internal/config/... -v`
Expected: FAIL (packages/functions not defined).

- [ ] **Step 3: Implement `internal/crypto` and `internal/config`**

- `internal/crypto/dpapi_windows.go`: call `crypt32.dll` `CryptProtectData` / `CryptUnprotectData` via `windows.NewLazySystemDLL("crypt32.dll")` with `LocalFree` on output buffers; encode/decode with `dpapi:` + standard base64.
- `internal/config/store.go`: thread-safe (`sync.RWMutex`) `Store` with atomic temp-file + rename persistence, automatic directory creation (`os.MkdirAll`), validation for all spec fields, and `ReloadIfChanged()` using `os.Stat` modtime + size.

- [ ] **Step 4: Run tests to verify they pass**

Run: `$env:CGO_ENABLED="0"; go test ./internal/crypto/... ./internal/config/... -v`
Expected: PASS (all tests green).

- [ ] **Step 5: Commit**

```powershell
git add mcp-server-desktop/internal/crypto mcp-server-desktop/internal/config
git commit -m "feat(desktop): add Windows DPAPI encryption and multi-connection config store"
```

---

### Task 3: Read-Only SQL AST Validator (MySQL & StarRocks)

**Files:**
- Create: `mcp-server-desktop/internal/sqlval/validator.go`
- Create: `mcp-server-desktop/internal/sqlval/validator_test.go`

**Interfaces:**
- Consumes: `github.com/pingcap/tidb/pkg/parser` (+ `test_driver` blank import for AST value exprs)
- Produces:
  - `sqlval.ValidateReadOnly(input string, database string, capLimit int) (string, error)` (`capLimit == 0` means no limit clamping, used by `explain`; `capLimit > 0` clamps outer `LIMIT` to `capLimit + 1` for truncation detection)
  - `sqlval.ValidateIdentifier(name string) error` (rejects empty, > 128 chars, backticks, quotes, semicolons, whitespace, NUL)

- [ ] **Step 1: Write failing validator tests**

In `internal/sqlval/validator_test.go`:
- `TestValidSelectQueries`: passes simple `SELECT`, `JOIN`, subqueries, `WITH cte AS (...) SELECT ...`, window functions (`ROW_NUMBER() OVER (...)`), and StarRocks analytics functions (`APPROX_COUNT_DISTINCT`, `BITMAP_COUNT`, `HLL_CARDINALITY`, `DATE_TRUNC`, `GET_JSON_STRING`, `PARSE_JSON`).
- `TestLimitClamping`:
  - No `LIMIT` with `capLimit=100` → appends `LIMIT 101`.
  - `LIMIT 10` with `capLimit=100` → keeps `LIMIT 10`.
  - `LIMIT 500` with `capLimit=100` → clamps to `LIMIT 101`.
  - `LIMIT 20 OFFSET 40` with `capLimit=100` → keeps `LIMIT 20 OFFSET 40`; `LIMIT 500 OFFSET 40` with `capLimit=100` → `LIMIT 101 OFFSET 40`.
  - `capLimit=0` (for `explain`) → leaves SQL without adding `LIMIT`.
- `TestRejectsUnsafeQueries`: rejects `INSERT`, `UPDATE`, `DELETE`, `DROP`, `SHOW`, multi-statement `SELECT 1; SELECT 2`, comments (`/* */`, `--`, `#`), variables (`@a`, `:=`), backslash `\`, NUL `\x00`, `FOR UPDATE`, `LOCK IN SHARE MODE`, `INTO OUTFILE`, cross-database `other_db.orders`, disallowed functions (`SLEEP(1)`, `LOAD_FILE('x')`, `BENCHMARK(10,1)`), and SQL > 32768 bytes.
- `TestValidateIdentifier`: accepts `orders`, `t_user_2026`; rejects ``orders` ; DROP TABLE x``, `a b`, `""`, `a;b`.

- [ ] **Step 2: Run tests to verify they fail**

Run: `$env:CGO_ENABLED="0"; go test ./internal/sqlval/... -v`
Expected: FAIL.

- [ ] **Step 3: Implement `internal/sqlval/validator.go`**

Use `github.com/pingcap/tidb/pkg/parser` (`parser.New().Parse(sql, "", "")`) and an AST `ast.Visitor` walking the single `*ast.SelectStmt` / `*ast.SetOprStmt`:
- Reject pre-parse if empty, > 32768 chars, or contains `/*`, `--`, `#`, `@`, `:=`, `\`, `\x00`.
- Require exactly 1 parsed statement of type `*ast.SelectStmt` or `*ast.SetOprStmt`.
- Visitor checks: reject `SelectStmt.LockInfo != nil`, `SelectStmt.IntoOpt != nil`, `TableName.Schema.L != "" && !strings.EqualFold(TableName.Schema.L, database)`, `VariableExpr`, and any `FuncCallExpr` / `AggregateFuncExpr` / `WindowFuncExpr` whose uppercase function name is not in the MySQL + StarRocks read-only allowlist.
- Clamp outer `LIMIT` preserving original SQL text & offsets, appending `LIMIT <cap+1>` when omitted.

- [ ] **Step 4: Run tests to verify they pass**

Run: `$env:CGO_ENABLED="0"; go test ./internal/sqlval/... -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```powershell
git add mcp-server-desktop/internal/sqlval
git commit -m "feat(desktop): add MySQL and StarRocks read-only SQL AST validator"
```

---

### Task 4: MySQL & StarRocks Adapters and Pool Manager

**Files:**
- Create: `mcp-server-desktop/internal/db/types.go`
- Create: `mcp-server-desktop/internal/db/mysql.go`
- Create: `mcp-server-desktop/internal/db/starrocks.go`
- Create: `mcp-server-desktop/internal/db/manager.go`
- Create: `mcp-server-desktop/internal/db/manager_test.go`

**Interfaces:**
- Consumes: `internal/config`, `internal/sqlval`, `github.com/go-sql-driver/mysql`
- Produces:
  - `db.DataResult` (`Connection`, `Fields`, `Rows`, `RowCount`, `ElapsedMs`, `Truncated`)
  - `db.Database` interface (`TestConnection`, `ListTables`, `DescribeTable`, `ListIndexes`, `Query`, `Explain`, `Close`)
  - `db.NewManager(store *config.Store) *Manager`
  - `(*Manager).Get(connectionName string) (Database, string, error)` (resolves default when empty, returns concrete `Database` + resolved connection name)
  - `(*Manager).TestConfig(cfg config.ConnectionConfig, password string) (*DataResult, error)` (one-off test without saving to store)
  - `(*Manager).Evict(name string)`
  - `(*Manager).CloseAll()`

- [ ] **Step 1: Write failing unit tests for adapters and PoolManager**

In `internal/db/manager_test.go` (using a lightweight in-process `database/sql/driver` stub so tests run offline with zero external DB):
- `TestMySQLAdapterReadOnlyFlow`: verifies `SET SESSION max_execution_time = ...`, `START TRANSACTION READ ONLY`, query execution, `ROLLBACK`, `truncated` detection when `rows == cap+1`, and string conversion of `[]byte` values.
- `TestStarRocksAdapterFlow`: verifies `SET SESSION query_timeout = <ceil_seconds>`, NO `START TRANSACTION READ ONLY`, and `ListIndexes` issues `SHOW INDEX FROM \`orders\`` and normalizes columns to `INDEX_NAME`, `COLUMN_NAME`, `SEQ_IN_INDEX`, `IS_UNIQUE`, `INDEX_TYPE`.
- `TestStarRocksListIndexesRejectsUnsafeTableName` *(Review Focus #4)*: passes ``orders`; DROP TABLE users`` and asserts error before any DB query is executed.
- `TestPoolManagerEvictsOnConfigChange` *(Review Focus #3)*: gets adapter for `"db1"`, calls `Evict("db1")` (or updates config), asserts old pool's `Close()` was invoked and next `Get("db1")` creates a fresh adapter.
- `TestDSNBuilder`: verifies MySQL sets `multiStatements=false`, `charset=utf8mb4`; StarRocks additionally sets `interpolateParams=true`; `verify-ca` registers custom TLS config with CA PEM.

- [ ] **Step 2: Run tests to verify they fail**

Run: `$env:CGO_ENABLED="0"; go test ./internal/db/... -v`
Expected: FAIL.

- [ ] **Step 3: Implement `internal/db` adapters and `Manager`**

- `internal/db/types.go`: `DataResult`, `Database` interface, shared row scanner (`sql.RawBytes` → string/nil/number safely preserving bigints, decimals, and dates as strings) and DSN builder with TLS (`disabled`/`preferred`/`required`/`verify-ca`).
- `internal/db/mysql.go`: `MySQLAdapter` implementing `Database` with `SET SESSION max_execution_time`, `START TRANSACTION READ ONLY`, `ROLLBACK`, and `information_schema` metadata queries.
- `internal/db/starrocks.go`: `StarRocksAdapter` implementing `Database` with `interpolateParams=true`, `SET SESSION query_timeout`, `context.WithTimeout`, `information_schema.TABLES`/`COLUMNS`, and validated `SHOW INDEX FROM \`<table>\`` normalization.
- `internal/db/manager.go`: thread-safe lazy pool cache keyed by connection name + config fingerprint (auto-evicts if config changed on disk in stdio mode), `Evict(name)`, `CloseAll()`, and `TestConfig`.

- [ ] **Step 4: Run tests to verify they pass**

Run: `$env:CGO_ENABLED="0"; go test ./internal/db/... -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```powershell
git add mcp-server-desktop/internal/db
git commit -m "feat(desktop): implement MySQL and StarRocks adapters and lazy pool manager"
```

---

### Task 5: In-Memory Call Log Ring Buffer & MCP Server (7 Tools + HTTP + stdio)

**Files:**
- Create: `mcp-server-desktop/internal/logs/ring.go`
- Create: `mcp-server-desktop/internal/logs/ring_test.go`
- Create: `mcp-server-desktop/internal/mcpserver/server.go`
- Create: `mcp-server-desktop/internal/mcpserver/http.go`
- Create: `mcp-server-desktop/internal/mcpserver/server_test.go`

**Interfaces:**
- Consumes: `internal/config`, `internal/db`, `github.com/modelcontextprotocol/go-sdk/mcp`
- Produces:
  - `logs.Entry` (`ID`, `Timestamp`, `Connection`, `Tool`, `ElapsedMs`, `Success`, `Summary`)
  - `logs.NewRing(capacity int) *Ring` (`Add`, `List`, `Clear`, `OnAdd(func(Entry))`)
  - `mcpserver.New(store *config.Store, manager *db.Manager, ring *logs.Ring) *Service`
  - `(*Service).RunStdio(ctx context.Context) error`
  - `(*Service).StartHTTP(port int) error`
  - `(*Service).StopHTTP(ctx context.Context) error`
  - `(*Service).Status() HTTPStatus` (`Running`, `Port`, `URL`, `LastError`)

- [ ] **Step 1: Write failing tests for Ring Buffer and MCP Server**

In `internal/logs/ring_test.go`:
- `TestRingCapacityAndOrder`: inserts 250 entries into capacity-200 ring, asserts `len(List()) == 200`, newest first, and `Clear()` empties it.

In `internal/mcpserver/server_test.go`:
- `TestListConnectionsNeverExposesSecrets`: registers 2 connections (one default), calls `list_connections` via MCP client/in-memory transport, asserts response contains `name`, `type`, `database`, `remark`, `isDefault`, and does NOT contain `host`, `username`, or `password`.
- `TestToolRoutingDefaultAndNamed`: calls `test_connection` with no `connection` (routes to default) and with `connection: "sr-bi"` (routes to `"sr-bi"`), and with `connection: "nonexistent"` (returns `isError: true` listing available connection names).
- `TestUnconfiguredConnectionReturnsClearError` *(Review Focus #1)*: with empty store, calls `query` with no `connection` and asserts `isError: true` with friendly Chinese guidance (no panic).
- `TestStreamableHTTPLifecycle`: starts HTTP server on ephemeral port (`127.0.0.1:0` or free port), verifies `POST /mcp` responds to MCP `initialize` and `tools/list` returning all 7 tools, verifies call is recorded in `logs.Ring`, then calls `StopHTTP` and verifies `Status().Running == false`.
- `TestStdioHotReloadAndCleanStdout` *(Review Focus #5)*: runs `Service` over in-memory/pipe `stdin`/`stdout`, updates config file externally, calls `list_connections`, asserts new connection appears and every line written to `stdout` is valid JSON-RPC.

- [ ] **Step 2: Run tests to verify they fail**

Run: `$env:CGO_ENABLED="0"; go test ./internal/logs/... ./internal/mcpserver/... -v`
Expected: FAIL.

- [ ] **Step 3: Implement `internal/logs` and `internal/mcpserver`**

- `internal/logs/ring.go`: mutex-protected ring buffer of 200 `Entry` items with optional callback for pushing live events to Wails UI.
- `internal/mcpserver/server.go`: register all 7 tools (`list_connections`, `test_connection`, `list_tables`, `describe_table`, `list_indexes`, `query`, `explain`) with `ReadOnlyHint: true`, `DestructiveHint: false`; call `store.ReloadIfChanged()` before resolving connections in stdio mode; record every call to `ring` (if non-nil).
- `internal/mcpserver/http.go`: bind `net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))` strictly on loopback, mount `mcp.NewStreamableHTTPHandler(...)` at `/mcp`, manage start/stop safely with mutex.

- [ ] **Step 4: Run tests to verify they pass**

Run: `$env:CGO_ENABLED="0"; go test ./internal/logs/... ./internal/mcpserver/... -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```powershell
git add mcp-server-desktop/internal/logs mcp-server-desktop/internal/mcpserver
git commit -m "feat(desktop): add call log ring buffer and 7-tool HTTP/stdio MCP server"
```

---

### Task 6: Pure-Go Windows System Tray, Single-Instance Guard & Wails App Backend

**Files:**
- Create: `mcp-server-desktop/internal/tray/tray_windows.go`
- Create: `mcp-server-desktop/internal/tray/tray_other.go`
- Create: `mcp-server-desktop/internal/tray/single_instance_windows.go`
- Create: `mcp-server-desktop/internal/tray/single_instance_other.go`
- Create: `mcp-server-desktop/app.go`
- Create: `mcp-server-desktop/app_test.go`
- Create: `mcp-server-desktop/main.go`

**Interfaces:**
- Consumes: `internal/config`, `internal/db`, `internal/logs`, `internal/mcpserver`, `github.com/wailsapp/wails/v2`
- Produces:
  - `tray.AcquireSingleInstance(name string) (release func(), alreadyRunning bool)`
  - `tray.Start(iconBytes []byte, tooltip string, callbacks tray.Callbacks) (stop func(), err error)` (pure Win32 `Shell_NotifyIconW` + hidden message window + popup menu: Open Window, Status line, Quit)
  - Wails-bound `App` methods:
    - `GetConfig() AppConfigDTO` (sanitized: `hasPassword: bool`, never plaintext or ciphertext)
    - `SaveConnection(in config.ConnectionInput) (AppConfigDTO, error)`
    - `DeleteConnection(name string) (AppConfigDTO, error)`
    - `SetDefaultConnection(name string) (AppConfigDTO, error)`
    - `TestConnection(in config.ConnectionInput) (*db.DataResult, error)`
    - `GetServerStatus() mcpserver.HTTPStatus`
    - `ToggleServer(enable bool) (mcpserver.HTTPStatus, error)`
    - `UpdateHTTPPort(port int) (mcpserver.HTTPStatus, error)`
    - `GetClientSnippets() []ClientSnippet` (Cursor, Antigravity, Codex, Claude Desktop — exact HTTP & stdio templates from spec)
    - `GetLogs() []logs.Entry`
    - `ClearLogs()`
    - `QuitApp()`

- [ ] **Step 1: Write failing tests for `App` bindings and client snippet generator**

In `app_test.go`:
- `TestGetClientSnippets`: asserts 4 clients returned (`cursor`, `antigravity`, `codex`, `claude-desktop`):
  - Cursor HTTP snippet contains `"url": "http://127.0.0.1:18080/mcp"`.
  - Antigravity HTTP snippet contains `"serverUrl": "http://127.0.0.1:18080/mcp"`.
  - Codex HTTP snippet contains `[mcp_servers.mcp-server-db]` and `url = "http://127.0.0.1:18080/mcp"`.
  - Claude Desktop `supportsHTTP == false` and stdio snippet contains `"--mcp"` and executable path.
- `TestAppSaveConnectionEvictsPoolAndHidesPassword`: calls `SaveConnection`, verifies `GetConfig()` sets `HasPassword: true` and has no password string field; verifies `DeleteConnection` cleans up.

- [ ] **Step 2: Run tests to verify they fail**

Run: `$env:CGO_ENABLED="0"; go test . -v`
Expected: FAIL.

- [ ] **Step 3: Implement `internal/tray`, `app.go`, and `main.go`**

- `internal/tray/single_instance_windows.go`: Win32 `CreateMutexW` (`Global\mcp-server-db-single-instance`); if `ERROR_ALREADY_EXISTS`, find existing window by title `"MCP DB Server"` via `FindWindowW` and call `ShowWindow(SW_RESTORE)` + `SetForegroundWindow`.
- `internal/tray/tray_windows.go`: Pure-Go Win32 message-only window (`RegisterClassExW`, `CreateWindowExW`, `Shell_NotifyIconW`, `CreatePopupMenu`, `TrackPopupMenu`) on a locked OS thread (`runtime.LockOSThread`), zero CGO. Left-double-click or "打开主界面" invokes `OnShow()`, "退出" invokes `OnQuit()`.
- `app.go`: wire `Store`, `Manager`, `Service`, `Ring`; emit Wails event `"mcp:log"` on new log entries; on `OnBeforeClose`, hide window to tray unless `quitting` flag is set.
- `main.go`: parse `--mcp`, `--stdio`, `--minimized`, `--config`. If `--mcp` or `--stdio`, run `service.RunStdio(ctx)` directly and return without touching Wails/tray/HTTP. Otherwise acquire single-instance lock, embed `frontend/dist` and `build/windows/icon.ico`, and launch Wails with `StartHidden: minimized`.

- [ ] **Step 4: Run tests to verify they pass**

Run: `$env:CGO_ENABLED="0"; go test ./... -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```powershell
git add mcp-server-desktop/internal/tray mcp-server-desktop/app.go mcp-server-desktop/app_test.go mcp-server-desktop/main.go
git commit -m "feat(desktop): add Win32 tray, single-instance guard, and Wails app bindings"
```

---

### Task 7: Modern Desktop Frontend UI (Connections, MCP Setup, Call Logs)

**Files:**
- Create: `mcp-server-desktop/frontend/package.json`
- Create: `mcp-server-desktop/frontend/vite.config.ts`
- Create: `mcp-server-desktop/frontend/tsconfig.json`
- Create: `mcp-server-desktop/frontend/index.html`
- Create: `mcp-server-desktop/frontend/src/main.tsx`
- Create: `mcp-server-desktop/frontend/src/styles.css`
- Create: `mcp-server-desktop/frontend/src/api.ts` (typed wrapper around `window.go.main.App` + Wails runtime events)
- Create: `mcp-server-desktop/frontend/src/App.tsx`
- Create: `mcp-server-desktop/frontend/src/components/ConnectionsView.tsx`
- Create: `mcp-server-desktop/frontend/src/components/ConnectionModal.tsx`
- Create: `mcp-server-desktop/frontend/src/components/McpSetupView.tsx`
- Create: `mcp-server-desktop/frontend/src/components/LogsView.tsx`

**Interfaces:**
- Consumes: Wails-bound `App` methods from Task 6 (`GetConfig`, `SaveConnection`, `DeleteConnection`, `SetDefaultConnection`, `TestConnection`, `GetServerStatus`, `ToggleServer`, `UpdateHTTPPort`, `GetClientSnippets`, `GetLogs`, `ClearLogs`) and `"mcp:log"` event.
- Produces: Static production bundle in `mcp-server-desktop/frontend/dist/` embedded into Go binary.

- [ ] **Step 1: Scaffold Vite + React + TypeScript frontend and install dependencies**

Create `package.json` (React 18/19, Vite 6, TypeScript 5, `lucide-react` for crisp icons), `vite.config.ts`, `tsconfig.json`, `index.html`.
Run: `npm.cmd install` in `mcp-server-desktop/frontend`.
Expected: exits 0.

- [ ] **Step 2: Implement modern, cohesive UI components**

Design aesthetic: clean light desktop dashboard with subtle slate surfaces, crisp 1px borders, MySQL blue (`#2563eb`) & StarRocks violet (`#7c3aed`) badges, smooth modal transitions, responsive card grid, and live status pill in the left sidebar:
- `App.tsx`: left sidebar (App brand + live HTTP status dot + 3 nav tabs: 连接管理 / 客户端接入 / 调用日志) + main content area + global toast notifications.
- `ConnectionsView.tsx`: search filter, "+ 新增连接" button, empty-state onboarding card, connection cards with DB type badge, default star badge, `host:port / database`, remark, and quick buttons (设为默认 / 测试连接 showing version + ms / 编辑 / 复制 / 删除 with confirmation).
- `ConnectionModal.tsx`: form for add/edit/duplicate; switching MySQL ↔ StarRocks auto-updates port (`3306` ↔ `9030`) and default TLS mode when unchanged; password input shows placeholder `"留空保持原密码不变"` when editing; collapsible "高级选项" (TLS mode, CA cert path, poolSize, connectTimeoutMs, queryTimeoutMs, maxRows); inline "测试连接" button + "保存" button.
- `McpSetupView.tsx`: HTTP server status card (Start/Stop switch, editable port with Save & Restart, copyable endpoint URL `http://127.0.0.1:<port>/mcp`), and tabbed client config cards (Cursor / Antigravity / Codex / Claude Desktop) with HTTP / stdio toggle, one-click Copy button, and clear note on Claude Desktop stdio-only support.
- `LogsView.tsx`: live-updating table of recent 200 HTTP MCP calls (timestamp, connection badge, tool name, elapsed ms, status badge, summary) + "清空日志" button.

- [ ] **Step 3: Build frontend and verify zero TypeScript/Vite errors**

Run: `npm.cmd run build` in `mcp-server-desktop/frontend`.
Expected: exits 0 and emits `frontend/dist/index.html` + assets.

- [ ] **Step 4: Commit**

```powershell
git add mcp-server-desktop/frontend
git commit -m "feat(desktop): build React desktop UI for connections, MCP setup, and logs"
```

---

### Task 8: Single-File `.exe` Build, Packaging & End-to-End Verification

**Files:**
- Modify: `mcp-server-desktop/README.md` (create user-facing quickstart for sharing `.exe`)
- Verify: `mcp-server-desktop/build/bin/mcp-server-db.exe`

**Interfaces:**
- Consumes: all prior tasks
- Produces: standalone `mcp-server-desktop/build/bin/mcp-server-db.exe` verified in both `--mcp` stdio mode and unit/integration test suites.

- [ ] **Step 1: Run full Go test suite with `CGO_ENABLED=0`**

Run in `mcp-server-desktop`:
```powershell
$env:CGO_ENABLED="0"
go test ./... -v
```
Expected: all tests PASS.

- [ ] **Step 2: Build standalone single-file `.exe` via Wails**

Run in `mcp-server-desktop`:
```powershell
$env:CGO_ENABLED="0"
wails build -clean -ldflags "-s -w"
```
Expected: exits 0 and produces `mcp-server-desktop/build/bin/mcp-server-db.exe` (~10–20 MB).

- [ ] **Step 3: End-to-end smoke test of `mcp-server-db.exe --mcp` *(Review Focus #5)***

Pipe MCP JSON-RPC `initialize` and `tools/list` requests into `mcp-server-db.exe --mcp --config <temp-config.json>` and verify:
- Every line on `stdout` is valid JSON-RPC (no stray text/logs).
- `tools/list` returns all 7 tools (`list_connections`, `test_connection`, `list_tables`, `describe_table`, `list_indexes`, `query`, `explain`).
- `tools/call` for `list_connections` returns empty list cleanly; `tools/call` for `test_connection` returns `isError: true` with friendly Chinese prompt (no panic).

- [ ] **Step 4: Write `mcp-server-desktop/README.md` and commit**

Document how to run/share `mcp-server-db.exe`, supported CLI flags (`--minimized`, `--mcp`, `--config`), where config is stored (`%APPDATA%\mcp-server-db\config.json`), and how to rebuild.
Add `build/bin/` to `mcp-server-desktop/.gitignore` so compiled binaries are not committed to git.

```powershell
git add mcp-server-desktop/README.md mcp-server-desktop/.gitignore
git commit -m "docs(desktop): add usage guide and gitignore for build artifacts"
```
