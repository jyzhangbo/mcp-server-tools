# mcp-server-data

通过 stdio 为本地 MCP 客户端提供 MySQL 8.0 只读查询。一个进程连接一个库，客户端负责启动进程。需要 Node.js 22.19+ 和 npm。

## 快速开始

在 PowerShell 中进入项目目录，首次安装时执行以下命令。已有 .env 时保留原文件。

```powershell
Set-Location D:\project\mcp-server-tools\mcp-server-data
npm ci
npm run build
if (-not (Test-Path .env)) { Copy-Item .env.example .env }
```

在 MySQL 管理工具中由管理员为目标库创建专用只读账号。下面以本机的 sales 库为例，替换库名、来源地址和密码。库名中的下划线和百分号可能被 MySQL 的库级授权当作通配符，需要按服务器授权规则转义并核对授权范围。

```sql
CREATE USER 'mcp_readonly'@'127.0.0.1' IDENTIFIED BY '替换为随机强密码';
GRANT SELECT ON `sales`.* TO 'mcp_readonly'@'127.0.0.1';
SHOW GRANTS FOR 'mcp_readonly'@'127.0.0.1';
```

编辑项目根目录的 `.env`。进程环境变量优先。修改后重启 MCP 进程。请勿提交密码或私钥。

| 变量 | 用途和默认值 |
| --- | --- |
| DB_USER、DB_PASSWORD、DB_NAME | 必填，示例为 mcp_readonly、实际密码、sales |
| DB_TYPE、DB_HOST、DB_PORT | mysql、127.0.0.1、3306 |
| DB_POOL_SIZE | 最大连接数，默认 5 |
| DB_CONNECT_TIMEOUT、DB_QUERY_TIMEOUT | 连接和查询超时，分别为 10000 和 30000 毫秒 |
| DB_MAX_ROWS | 结果行数上限，1 到 1000，默认 1000 |
| DB_SSL_CA | 可选，可信 CA 证书的绝对路径，启用 TLS 并验证主机名 |
| DB_SERVER_PUBLIC_KEY | 可选，可信 MySQL RSA 公钥文件的绝对路径 |

MySQL 8 的 caching_sha2_password 首次认证可能需要 TLS 或服务器公钥。远程连接推荐配置 DB_SSL_CA 并使用证书包含的主机名。本机可从管理员处取得 public_key.pem 并配置 DB_SERVER_PUBLIC_KEY。公钥只用于认证，查询内容仍以明文传输。不要使用私钥文件。

## 客户端接入

以下配置从项目根目录读取 .env。确保客户端能找到 node，必要时将 command 换成 node.exe 的绝对路径。使用编译后的入口，避免 npm 的提示文字干扰 stdio。

### Codex

将以下内容合并到用户目录下的 `.codex/config.toml`，重启客户端。

```toml
[mcp_servers.mcp-server-data]
command = "node"
args = ["D:/project/mcp-server-tools/mcp-server-data/dist/index.js"]
```

### Claude Desktop、Cursor 等 JSON 客户端

```json
{
  "mcpServers": {
    "mcp-server-data": {
      "command": "node",
      "args": ["D:/project/mcp-server-tools/mcp-server-data/dist/index.js"]
    }
  }
}
```

连接多个库时复制服务项，给每项不同的名称，在各自的 env 中覆盖连接配置。Codex 使用 `[mcp_servers.服务名.env]` 表。每个库使用独立的只读账号。

## 工具与结果

先让客户端调用 test_connection，再试“列出当前库所有表，查看 orders 的字段和索引，统计最近 7 天每天的订单量”。

| 工具 | 输入 | 结果 |
| --- | --- | --- |
| test_connection | 无 | 库名和 MySQL 版本 |
| list_tables | 可选 keyword | 按表名子串查表、视图和注释 |
| describe_table | tableName | 字段类型、默认值、键、注释 |
| list_indexes | tableName | 索引名、列序号、唯一性和类型 |
| query | sql、可选 limit | 只读 SELECT，默认 100 行，可指定 1 到 1000 |
| explain | sql | 输入 SELECT 原文，返回执行计划 |

示例调用参数与结果如下。rows 每行按 fields 的列顺序排列，保留同名列。大整数、精确小数和日期可能以字符串返回。

```json
{"sql":"SELECT id FROM orders ORDER BY id","limit":1}
```

```json
{"fields":["id"],"rows":[[1]],"rowCount":1,"elapsedMs":3,"truncated":true}
```

query 在 MySQL 端最多多取一行判断截断，保留 SQL 自带的更小 LIMIT 和偏移量。需要翻页时使用稳定的 ORDER BY 和 LIMIT/OFFSET。行数限制无法限制单个大字段的字节数，建议显式选择需要的列。

服务使用 SQL 语法树、函数白名单、单语句驱动和只读事务。只允许可解析的单条 SELECT，包括常用聚合、关联、子查询及只读 CTE。注释、变量、反斜杠、锁定读取、文件操作和跨库引用会被拒绝，部分包含这些符号的字符串也会被拒绝。请始终限制数据库账号的实际权限，并检查授权视图可见的数据。查询结果会交给 MCP 客户端。

## 测试与调试

- `npm install` 安装依赖，已有锁文件时可用 `npm ci` 重现安装。
- `npm run dev` 直接运行 TypeScript，`npm run build` 编译，`npm start` 启动编译产物。stdio 启动后会等待客户端输入。
- `npm run inspect` 编译并启动 MCP Inspector，连接后在 Tools 中调用 test_connection。发现工具时尚未连接数据库。
- `npm test` 编译并运行离线测试。无需提供真实账号。
- `npm run test:mysql` 使用本地 mysqld 创建临时实例，仅监听回环地址的随机端口，自动生成测试账号和数据，执行六个工具后清理。需要 MySQL 8.0 服务端程序。

```powershell
$env:MYSQLD='C:\Program Files\MySQL\MySQL Server 8.0\bin\mysqld.exe'
npm run test:mysql
```

服务启动失败时检查 stderr 中的配置字段和证书路径。连接失败时检查 MySQL 服务、端口、账号来源地址和授权。查询超时后连接会被丢弃，可缩小时间范围或使用 explain 检查索引。
