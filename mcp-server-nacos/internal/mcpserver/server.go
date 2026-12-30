package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"mcp-server-nacos/internal/config"
	"mcp-server-nacos/internal/logs"
	"mcp-server-nacos/internal/nacos"
	"mcp-server-nacos/internal/redact"
)

type Service struct {
	store   *config.Store
	manager *nacos.Manager
	ring    *logs.Ring

	httpMu     sync.Mutex
	httpStatus HTTPStatus
	httpStop   func(context.Context) error
}

func New(store *config.Store, manager *nacos.Manager, ring *logs.Ring) *Service {
	return &Service{
		store:   store,
		manager: manager,
		ring:    ring,
	}
}

type connectionItem struct {
	Name             string `json:"name"`
	DefaultNamespace string `json:"defaultNamespace"`
	DefaultGroup     string `json:"defaultGroup"`
	MaskSecrets      bool   `json:"maskSecrets"`
	Remark           string `json:"remark"`
	IsDefault        bool   `json:"isDefault"`
}

type listConnectionsOut struct {
	DefaultConnection string           `json:"defaultConnection"`
	Connections       []connectionItem `json:"connections"`
}

type connOnlyIn struct {
	Connection string `json:"connection,omitempty" jsonschema:"可选，Nacos 环境名称；省略时使用默认环境"`
}

type listConfigsIn struct {
	Connection string `json:"connection,omitempty" jsonschema:"可选，Nacos 环境名称；省略时使用默认环境"`
	Namespace  string `json:"namespace,omitempty" jsonschema:"可选，命名空间 ID 或名称（如 dev/prod/public）；省略时使用环境默认命名空间"`
	DataID     string `json:"dataId,omitempty" jsonschema:"可选，dataId 模糊搜索关键字"`
	Group      string `json:"group,omitempty" jsonschema:"可选，group 模糊搜索关键字"`
	Keyword    string `json:"keyword,omitempty" jsonschema:"可选，配置内容关键字搜索（Nacos 2.x config_detail）"`
	PageNo     int    `json:"pageNo,omitempty" jsonschema:"页码，默认 1"`
	PageSize   int    `json:"pageSize,omitempty" jsonschema:"每页条数，1 到 100，默认 20"`
}

type getConfigIn struct {
	Connection string `json:"connection,omitempty" jsonschema:"可选，Nacos 环境名称；省略时使用默认环境"`
	Namespace  string `json:"namespace,omitempty" jsonschema:"可选，命名空间 ID 或名称；省略时使用环境默认命名空间"`
	DataID     string `json:"dataId" jsonschema:"必填，配置 dataId"`
	Group      string `json:"group,omitempty" jsonschema:"可选，分组名，默认使用环境默认分组（DEFAULT_GROUP）"`
}

type listHistoryIn struct {
	Connection string `json:"connection,omitempty" jsonschema:"可选，Nacos 环境名称；省略时使用默认环境"`
	Namespace  string `json:"namespace,omitempty" jsonschema:"可选，命名空间 ID 或名称"`
	DataID     string `json:"dataId" jsonschema:"必填，配置 dataId"`
	Group      string `json:"group,omitempty" jsonschema:"可选，分组名，默认 DEFAULT_GROUP"`
	PageNo     int    `json:"pageNo,omitempty" jsonschema:"页码，默认 1"`
	PageSize   int    `json:"pageSize,omitempty" jsonschema:"每页条数，1 到 100，默认 20"`
}

type getHistoryIn struct {
	Connection string `json:"connection,omitempty" jsonschema:"可选，Nacos 环境名称；省略时使用默认环境"`
	Namespace  string `json:"namespace,omitempty" jsonschema:"可选，命名空间 ID 或名称"`
	DataID     string `json:"dataId" jsonschema:"必填，配置 dataId"`
	Group      string `json:"group,omitempty" jsonschema:"可选，分组名，默认 DEFAULT_GROUP"`
	NID        string `json:"nid" jsonschema:"必填，历史版本 ID（从 list_config_history 获取）"`
}

type diffConfigsIn struct {
	LeftConnection  string `json:"leftConnection,omitempty" jsonschema:"左侧环境名；省略用默认环境"`
	LeftNamespace   string `json:"leftNamespace,omitempty" jsonschema:"左侧命名空间 ID 或名称"`
	LeftDataID      string `json:"leftDataId" jsonschema:"必填，左侧配置 dataId"`
	LeftGroup       string `json:"leftGroup,omitempty" jsonschema:"左侧分组，默认 DEFAULT_GROUP"`
	LeftNID         string `json:"leftNid,omitempty" jsonschema:"可选，若指定则对比左侧该历史版本而非线上当前配置"`
	RightConnection string `json:"rightConnection,omitempty" jsonschema:"右侧环境名；省略时同左侧环境"`
	RightNamespace  string `json:"rightNamespace,omitempty" jsonschema:"右侧命名空间 ID 或名称；省略且右侧环境与左侧相同时复用左侧命名空间"`
	RightDataID     string `json:"rightDataId,omitempty" jsonschema:"右侧配置 dataId；省略时同 leftDataId"`
	RightGroup      string `json:"rightGroup,omitempty" jsonschema:"右侧分组；省略时同 leftGroup"`
	RightNID        string `json:"rightNid,omitempty" jsonschema:"可选，若指定则对比右侧该历史版本而非线上当前配置"`
}

func boolPtr(v bool) *bool { return &v }

func (s *Service) record(conn, tool string, start time.Time, err error, summary string) {
	if s.ring == nil {
		return
	}
	entry := logs.Entry{
		Connection: conn,
		Tool:       tool,
		ElapsedMs:  time.Since(start).Milliseconds(),
		Success:    err == nil,
		Summary:    summary,
	}
	if err != nil {
		entry.Summary = err.Error()
	}
	s.ring.Add(entry)
}

func errorResult(err error) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		IsError: true,
		Content: []mcp.Content{&mcp.TextContent{Text: err.Error()}},
	}
}

func jsonResult(v any) (*mcp.CallToolResult, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return errorResult(err), nil
	}
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: string(b)}},
	}, nil
}

func (s *Service) NewMCPServer(reloadOnCall bool) *mcp.Server {
	srv := mcp.NewServer(&mcp.Implementation{
		Name:    "mcp-server-nacos",
		Version: "1.0.0",
	}, nil)

	annotations := &mcp.ToolAnnotations{
		ReadOnlyHint:    true,
		DestructiveHint: boolPtr(false),
	}

	maybeReload := func() {
		if reloadOnCall {
			_, _ = s.store.ReloadIfChanged()
		}
	}

	// 1. list_connections
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "list_connections",
		Description: "列出当前已配置的全部 Nacos 环境名称、默认命名空间、默认分组、脱敏开关及默认标识（绝不返回地址或凭证）",
		Annotations: annotations,
	}, func(_ context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
		start := time.Now()
		maybeReload()
		snap := s.store.Snapshot()
		items := make([]connectionItem, 0, len(snap.Connections))
		for _, c := range snap.Connections {
			items = append(items, connectionItem{
				Name:             c.Name,
				DefaultNamespace: c.DefaultNamespace,
				DefaultGroup:     c.DefaultGroup,
				MaskSecrets:      c.MaskSecrets,
				Remark:           c.Remark,
				IsDefault:        c.Name == snap.DefaultConnection,
			})
		}
		out := listConnectionsOut{
			DefaultConnection: snap.DefaultConnection,
			Connections:       items,
		}
		s.record("-", "list_connections", start, nil, fmt.Sprintf("返回 %d 个环境", len(items)))
		res, err := jsonResult(out)
		return res, nil, err
	})

	// 2. test_connection
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "test_connection",
		Description: "测试指定或默认 Nacos 环境的连通性与鉴权状态",
		Annotations: annotations,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in connOnlyIn) (*mcp.CallToolResult, any, error) {
		start := time.Now()
		maybeReload()
		cli, name, err := s.manager.Get(in.Connection)
		if err != nil {
			s.record(in.Connection, "test_connection", start, err, "")
			return errorResult(err), nil, nil
		}
		resData, err := cli.TestConnection(ctx)
		if err != nil {
			s.record(name, "test_connection", start, err, "")
			return errorResult(err), nil, nil
		}
		s.record(name, "test_connection", start, nil, fmt.Sprintf("已连通 (%d 个命名空间)", resData.NamespaceCount))
		res, err := jsonResult(resData)
		return res, nil, err
	})

	// 3. list_namespaces
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "list_namespaces",
		Description: "列出指定或默认 Nacos 环境下的全部命名空间（含 ID、显示名和配置数量）",
		Annotations: annotations,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in connOnlyIn) (*mcp.CallToolResult, any, error) {
		start := time.Now()
		maybeReload()
		cli, name, err := s.manager.Get(in.Connection)
		if err != nil {
			s.record(in.Connection, "list_namespaces", start, err, "")
			return errorResult(err), nil, nil
		}
		nss, err := cli.ListNamespaces(ctx)
		if err != nil {
			s.record(name, "list_namespaces", start, err, "")
			return errorResult(err), nil, nil
		}
		s.record(name, "list_namespaces", start, nil, fmt.Sprintf("返回 %d 个命名空间", len(nss)))
		res, err := jsonResult(map[string]any{"connection": name, "namespaces": nss})
		return res, nil, err
	})

	// 4. list_configs
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "list_configs",
		Description: "分页搜索 Nacos 配置元数据列表（支持按命名空间 ID/名称、dataId、group 和内容 keyword 模糊搜索）",
		Annotations: annotations,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in listConfigsIn) (*mcp.CallToolResult, any, error) {
		start := time.Now()
		maybeReload()
		cli, name, err := s.manager.Get(in.Connection)
		if err != nil {
			s.record(in.Connection, "list_configs", start, err, "")
			return errorResult(err), nil, nil
		}
		out, err := cli.ListConfigs(ctx, in.Namespace, in.DataID, in.Group, in.Keyword, in.PageNo, in.PageSize)
		if err != nil {
			s.record(name, "list_configs", start, err, "")
			return errorResult(err), nil, nil
		}
		s.record(name, "list_configs", start, nil, fmt.Sprintf("匹配 %d 条（本页 %d 条）", out.TotalCount, len(out.Items)))
		res, err := jsonResult(out)
		return res, nil, err
	})

	// 5. get_config
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "get_config",
		Description: "读取指定 Nacos 配置全文（默认对敏感密码/密钥字段自动脱敏，可在桌面端按环境开关）",
		Annotations: annotations,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in getConfigIn) (*mcp.CallToolResult, any, error) {
		start := time.Now()
		maybeReload()
		cli, name, err := s.manager.Get(in.Connection)
		if err != nil {
			s.record(in.Connection, "get_config", start, err, "")
			return errorResult(err), nil, nil
		}
		out, err := cli.GetConfig(ctx, in.Namespace, in.DataID, in.Group)
		if err != nil {
			s.record(name, "get_config", start, err, "")
			return errorResult(err), nil, nil
		}
		s.record(name, "get_config", start, nil, fmt.Sprintf("%s (%s)", out.DataID, out.Group))
		res, err := jsonResult(out)
		return res, nil, err
	})

	// 6. list_config_history
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "list_config_history",
		Description: "查看指定配置的历史变更版本列表（包含版本号 nid、变更时间、操作类型与操作人）",
		Annotations: annotations,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in listHistoryIn) (*mcp.CallToolResult, any, error) {
		start := time.Now()
		maybeReload()
		cli, name, err := s.manager.Get(in.Connection)
		if err != nil {
			s.record(in.Connection, "list_config_history", start, err, "")
			return errorResult(err), nil, nil
		}
		out, err := cli.ListConfigHistory(ctx, in.Namespace, in.DataID, in.Group, in.PageNo, in.PageSize)
		if err != nil {
			s.record(name, "list_config_history", start, err, "")
			return errorResult(err), nil, nil
		}
		s.record(name, "list_config_history", start, nil, fmt.Sprintf("%s 共 %d 条历史", out.DataID, out.TotalCount))
		res, err := jsonResult(out)
		return res, nil, err
	})

	// 7. get_config_history
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "get_config_history",
		Description: "根据 nid 读取指定配置某一次历史版本的配置内容（自动遵循环境脱敏开关）",
		Annotations: annotations,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in getHistoryIn) (*mcp.CallToolResult, any, error) {
		start := time.Now()
		maybeReload()
		cli, name, err := s.manager.Get(in.Connection)
		if err != nil {
			s.record(in.Connection, "get_config_history", start, err, "")
			return errorResult(err), nil, nil
		}
		out, err := cli.GetConfigHistory(ctx, in.Namespace, in.DataID, in.Group, in.NID)
		if err != nil {
			s.record(name, "get_config_history", start, err, "")
			return errorResult(err), nil, nil
		}
		s.record(name, "get_config_history", start, nil, fmt.Sprintf("%s nid=%s", out.DataID, out.NID))
		res, err := jsonResult(out)
		return res, nil, err
	})

	// 8. diff_configs
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "diff_configs",
		Description: "对比两份 Nacos 配置的行级差异（支持跨环境对比、跨命名空间对比、线上与历史版本对比或两个历史版本对比）",
		Annotations: annotations,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in diffConfigsIn) (*mcp.CallToolResult, any, error) {
		start := time.Now()
		maybeReload()
		leftCli, leftName, err := s.manager.Get(in.LeftConnection)
		if err != nil {
			s.record(in.LeftConnection, "diff_configs", start, err, "")
			return errorResult(err), nil, nil
		}

		rightConnReq := in.RightConnection
		if rightConnReq == "" {
			rightConnReq = leftName
		}
		rightCli, rightName, err := s.manager.Get(rightConnReq)
		if err != nil {
			s.record(rightConnReq, "diff_configs", start, err, "")
			return errorResult(err), nil, nil
		}

		rightDataID := in.RightDataID
		if rightDataID == "" {
			rightDataID = in.LeftDataID
		}
		rightGroup := in.RightGroup
		if rightGroup == "" {
			rightGroup = in.LeftGroup
		}
		rightNS := in.RightNamespace
		if rightNS == "" && rightName == leftName {
			rightNS = in.LeftNamespace
		}

		fetchSide := func(cli *nacos.Client, connName, ns, dataID, group, nid string) (string, string, error) {
			if nid != "" {
				h, err := cli.GetConfigHistory(ctx, ns, dataID, group, nid)
				if err != nil {
					return "", "", err
				}
				return fmt.Sprintf("%s/%s/%s@nid:%s", connName, nsLabel(h.Namespace), h.DataID, nid), h.Content, nil
			}
			c, err := cli.GetConfig(ctx, ns, dataID, group)
			if err != nil {
				return "", "", err
			}
			return fmt.Sprintf("%s/%s/%s", connName, nsLabel(c.Namespace), c.DataID), c.Content, nil
		}

		leftLabel, leftContent, err := fetchSide(leftCli, leftName, in.LeftNamespace, in.LeftDataID, in.LeftGroup, in.LeftNID)
		if err != nil {
			s.record(leftName, "diff_configs", start, err, "")
			return errorResult(err), nil, nil
		}
		rightLabel, rightContent, err := fetchSide(rightCli, rightName, rightNS, rightDataID, rightGroup, in.RightNID)
		if err != nil {
			s.record(rightName, "diff_configs", start, err, "")
			return errorResult(err), nil, nil
		}

		// If either side requires masking, ensure both sides are masked consistently so diffs don't show fake secret diffs
		masked := leftCli.Config().MaskSecrets || rightCli.Config().MaskSecrets
		if masked {
			if !leftCli.Config().MaskSecrets {
				leftContent = redact.MaskContent(leftContent)
			}
			if !rightCli.Config().MaskSecrets {
				rightContent = redact.MaskContent(rightContent)
			}
		}

		diff := nacos.DiffLines(leftLabel, leftContent, rightLabel, rightContent, masked)
		s.record(leftName+"↔"+rightName, "diff_configs", start, nil, fmt.Sprintf("+%d -%d", diff.Added, diff.Removed))
		res, err := jsonResult(diff)
		return res, nil, err
	})

	return srv
}

func nsLabel(ns string) string {
	if ns == "" {
		return "public"
	}
	return ns
}

func (s *Service) RunStdio(ctx context.Context) error {
	srv := s.NewMCPServer(true)
	return srv.Run(ctx, &mcp.StdioTransport{})
}

func (s *Service) runIO(ctx context.Context, r io.ReadCloser, w io.WriteCloser) error {
	srv := s.NewMCPServer(true)
	return srv.Run(ctx, &mcp.IOTransport{Reader: r, Writer: w})
}
