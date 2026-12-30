# mcp-server-tools

多个 MCP Server 的项目集合。每个服务放在独立目录中，拥有自己的依赖、配置、文档和测试，统一通过 Go + Wails v2 打包为可一键分享的 Windows 单文件 `.exe`。

## 当前服务

| 目录 | 产物 | 说明 |
| --- | --- | --- |
| [mcp-server-data](./mcp-server-data) | `mcp-server-db.exe` | 支持 **MySQL 8.0+** 与 **StarRocks** 分组多连接管理、按类型独立默认连接、系统托盘及 HTTP / stdio 双模式的只读数据库 MCP Server |
| [mcp-server-nacos](./mcp-server-nacos) | `mcp-server-nacos.exe` | 支持 **Nacos 2.x / 1.x** 多环境管理、命名空间自动解析、智能敏感字段脱敏、配置搜索、历史版本与跨环境 Diff 的只读配置中心 MCP Server |

## 项目结构

```text
mcp-server-tools/
├── mcp-server-data/
├── mcp-server-nacos/
└── <future-mcp-server>/
```

新增服务时，在仓库根目录创建独立子目录，并在该服务的 README 中记录安装、配置、运行和测试方法。各服务可独立发布和维护。
