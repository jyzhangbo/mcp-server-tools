# mcp-server-tools

多个 MCP Server 的项目集合。每个服务放在独立目录中，拥有自己的依赖、配置、文档和测试。

## 当前服务

| 目录 | 说明 |
| --- | --- |
| [mcp-server-data](./mcp-server-data) | 通过 stdio 提供 MySQL 只读查询的 MCP Server |

## 项目结构

```text
mcp-server-tools/
├── mcp-server-data/
└── <future-mcp-server>/
```

新增服务时，在仓库根目录创建独立子目录，并在该服务的 README 中记录安装、配置、运行和测试方法。各服务可独立发布和维护。
