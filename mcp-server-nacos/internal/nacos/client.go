package nacos

import (
	"context"
	"crypto/md5"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"mcp-server-nacos/internal/config"
	"mcp-server-nacos/internal/redact"
)

const maxConfigBytes = 256 * 1024

type TestResult struct {
	Connection     string `json:"connection"`
	ServerAddr     string `json:"serverAddr"`
	NamespaceCount int    `json:"namespaceCount"`
	ElapsedMs      int64  `json:"elapsedMs"`
}

type NamespaceInfo struct {
	Namespace         string `json:"namespace"`
	NamespaceShowName string `json:"namespaceShowName"`
	Quota             int    `json:"quota"`
	ConfigCount       int    `json:"configCount"`
	Type              int    `json:"type"`
}

type ConfigMeta struct {
	ID      string `json:"id"`
	DataID  string `json:"dataId"`
	Group   string `json:"group"`
	Tenant  string `json:"tenant"`
	AppName string `json:"appName"`
	Type    string `json:"type"`
	MD5     string `json:"md5"`
}

type ConfigListResult struct {
	Connection     string       `json:"connection"`
	Namespace      string       `json:"namespace"`
	TotalCount     int          `json:"totalCount"`
	PageNumber     int          `json:"pageNumber"`
	PagesAvailable int          `json:"pagesAvailable"`
	Items          []ConfigMeta `json:"items"`
	ElapsedMs      int64        `json:"elapsedMs"`
}

type ConfigContentResult struct {
	Connection  string `json:"connection"`
	Namespace   string `json:"namespace"`
	DataID      string `json:"dataId"`
	Group       string `json:"group"`
	Content     string `json:"content"`
	MD5         string `json:"md5"`
	ContentType string `json:"contentType"`
	Masked      bool   `json:"masked"`
	Truncated   bool   `json:"truncated"`
	ElapsedMs   int64  `json:"elapsedMs"`
}

type HistoryMeta struct {
	ID               string `json:"id"`
	DataID           string `json:"dataId"`
	Group            string `json:"group"`
	Tenant           string `json:"tenant"`
	MD5              string `json:"md5"`
	OpType           string `json:"opType"`
	SrcUser          string `json:"srcUser"`
	LastModifiedTime string `json:"lastModifiedTime"`
}

type HistoryListResult struct {
	Connection     string        `json:"connection"`
	Namespace      string        `json:"namespace"`
	DataID         string        `json:"dataId"`
	Group          string        `json:"group"`
	TotalCount     int           `json:"totalCount"`
	PageNumber     int           `json:"pageNumber"`
	PagesAvailable int           `json:"pagesAvailable"`
	Items          []HistoryMeta `json:"items"`
	ElapsedMs      int64         `json:"elapsedMs"`
}

type HistoryDetailResult struct {
	Connection       string `json:"connection"`
	Namespace        string `json:"namespace"`
	NID              string `json:"nid"`
	DataID           string `json:"dataId"`
	Group            string `json:"group"`
	OpType           string `json:"opType"`
	SrcUser          string `json:"srcUser"`
	LastModifiedTime string `json:"lastModifiedTime"`
	Content          string `json:"content"`
	MD5              string `json:"md5"`
	Masked           bool   `json:"masked"`
	Truncated        bool   `json:"truncated"`
	ElapsedMs        int64  `json:"elapsedMs"`
}

type Client struct {
	cfg      config.ConnectionConfig
	password string
	httpCli  *http.Client

	authMu      sync.Mutex
	accessToken string
	tokenExpiry time.Time

	nsMu      sync.Mutex
	nsCache   []NamespaceInfo
	nsFetched time.Time
}

func NewClient(cfg config.ConnectionConfig, password string) *Client {
	tr := &http.Transport{
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: cfg.TLSSkipVerify, //nolint:gosec // user-controlled option for internal self-signed Nacos
			MinVersion:         tls.VersionTLS12,
		},
	}
	timeout := time.Duration(cfg.TimeoutMs) * time.Millisecond
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	return &Client{
		cfg:      cfg,
		password: password,
		httpCli:  &http.Client{Transport: tr, Timeout: timeout},
	}
}

func (c *Client) Config() config.ConnectionConfig {
	return c.cfg
}

func (c *Client) baseURL() string {
	return c.cfg.ServerAddr + c.cfg.ContextPath
}

func (c *Client) getToken(ctx context.Context, forceRefresh bool) (string, error) {
	if c.cfg.AuthMode != config.AuthBasic {
		return "", nil
	}
	c.authMu.Lock()
	defer c.authMu.Unlock()

	if !forceRefresh && c.accessToken != "" && time.Now().Before(c.tokenExpiry) {
		return c.accessToken, nil
	}

	form := url.Values{}
	form.Set("username", c.cfg.Username)
	form.Set("password", c.password)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL()+"/v1/auth/login", strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := c.httpCli.Do(req)
	if err != nil {
		return "", fmt.Errorf("Nacos 登录请求失败: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Nacos 登录失败 (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var loginResp struct {
		AccessToken string `json:"accessToken"`
		TokenTTL    int64  `json:"tokenTtl"`
	}
	if err := json.Unmarshal(body, &loginResp); err != nil || loginResp.AccessToken == "" {
		return "", fmt.Errorf("Nacos 登录响应解析失败: %s", strings.TrimSpace(string(body)))
	}
	ttl := loginResp.TokenTTL
	if ttl <= 120 {
		ttl = 300
	}
	c.accessToken = loginResp.AccessToken
	c.tokenExpiry = time.Now().Add(time.Duration(ttl-60) * time.Second)
	return c.accessToken, nil
}

func (c *Client) doGet(ctx context.Context, path string, query url.Values) ([]byte, http.Header, int, error) {
	runOnce := func(forceRefresh bool) ([]byte, http.Header, int, error) {
		token, err := c.getToken(ctx, forceRefresh)
		if err != nil {
			return nil, nil, 0, err
		}
		q := url.Values{}
		for k, vs := range query {
			q[k] = append([]string(nil), vs...)
		}
		if token != "" {
			q.Set("accessToken", token)
		}
		endpoint := c.baseURL() + path
		if encoded := q.Encode(); encoded != "" {
			endpoint += "?" + encoded
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, nil, 0, err
		}
		resp, err := c.httpCli.Do(req)
		if err != nil {
			return nil, nil, 0, fmt.Errorf("请求 Nacos 失败: %w", err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(io.LimitReader(resp.Body, maxConfigBytes+1024))
		if err != nil {
			return nil, nil, resp.StatusCode, err
		}
		return body, resp.Header, resp.StatusCode, nil
	}

	body, hdr, status, err := runOnce(false)
	if err != nil {
		return nil, nil, status, err
	}
	if (status == http.StatusUnauthorized || status == http.StatusForbidden) && c.cfg.AuthMode == config.AuthBasic {
		return runOnce(true)
	}
	return body, hdr, status, nil
}

func (c *Client) TestConnection(ctx context.Context) (*TestResult, error) {
	start := time.Now()
	nss, err := c.ListNamespaces(ctx)
	if err != nil {
		return nil, err
	}
	return &TestResult{
		Connection:     c.cfg.Name,
		ServerAddr:     c.cfg.ServerAddr,
		NamespaceCount: len(nss),
		ElapsedMs:      time.Since(start).Milliseconds(),
	}, nil
}

func (c *Client) ListNamespaces(ctx context.Context) ([]NamespaceInfo, error) {
	body, _, status, err := c.doGet(ctx, "/v1/console/namespaces", nil)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("获取命名空间失败 (HTTP %d): %s", status, strings.TrimSpace(string(body)))
	}
	var resp struct {
		Code int             `json:"code"`
		Data []NamespaceInfo `json:"data"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("解析命名空间响应失败: %w", err)
	}
	c.nsMu.Lock()
	c.nsCache = append([]NamespaceInfo(nil), resp.Data...)
	c.nsFetched = time.Now()
	c.nsMu.Unlock()
	return resp.Data, nil
}

// ResolveNamespace resolves empty -> defaultNamespace, "public" -> "", or matches by ID or namespaceShowName.
func (c *Client) ResolveNamespace(ctx context.Context, input string) (string, error) {
	target := strings.TrimSpace(input)
	if target == "" {
		target = strings.TrimSpace(c.cfg.DefaultNamespace)
	}
	if target == "" || strings.EqualFold(target, "public") {
		return "", nil
	}

	c.nsMu.Lock()
	cached := append([]NamespaceInfo(nil), c.nsCache...)
	stale := time.Since(c.nsFetched) > time.Minute || len(cached) == 0
	c.nsMu.Unlock()

	if stale {
		fresh, err := c.ListNamespaces(ctx)
		if err == nil {
			cached = fresh
		}
	}
	if len(cached) == 0 {
		return target, nil
	}
	for _, ns := range cached {
		if ns.Namespace == target {
			return ns.Namespace, nil
		}
	}
	for _, ns := range cached {
		if strings.EqualFold(ns.NamespaceShowName, target) {
			return ns.Namespace, nil
		}
	}
	avail := make([]string, 0, len(cached))
	for _, ns := range cached {
		id := ns.Namespace
		if id == "" {
			id = "public"
		}
		avail = append(avail, fmt.Sprintf("%s(%s)", ns.NamespaceShowName, id))
	}
	return "", fmt.Errorf("未找到命名空间 %q，当前可用命名空间：%s", target, strings.Join(avail, "、"))
}

func (c *Client) resolveGroup(group string) string {
	g := strings.TrimSpace(group)
	if g != "" {
		return g
	}
	if c.cfg.DefaultGroup != "" {
		return c.cfg.DefaultGroup
	}
	return "DEFAULT_GROUP"
}

func (c *Client) ListConfigs(ctx context.Context, namespace, dataID, group, keyword string, pageNo, pageSize int) (*ConfigListResult, error) {
	start := time.Now()
	ns, err := c.ResolveNamespace(ctx, namespace)
	if err != nil {
		return nil, err
	}
	if pageNo < 1 {
		pageNo = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}

	q := url.Values{}
	q.Set("pageNo", strconv.Itoa(pageNo))
	q.Set("pageSize", strconv.Itoa(pageSize))
	q.Set("search", "blur")
	q.Set("tenant", ns)
	if d := strings.TrimSpace(dataID); d != "" {
		q.Set("dataId", "*"+strings.Trim(d, "*")+"*")
	} else {
		q.Set("dataId", "")
	}
	if g := strings.TrimSpace(group); g != "" {
		q.Set("group", "*"+strings.Trim(g, "*")+"*")
	} else {
		q.Set("group", "")
	}
	if kw := strings.TrimSpace(keyword); kw != "" {
		q.Set("config_detail", kw)
	}

	body, _, status, err := c.doGet(ctx, "/v1/cs/configs", q)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("查询配置列表失败 (HTTP %d): %s", status, strings.TrimSpace(string(body)))
	}
	var resp struct {
		TotalCount     int          `json:"totalCount"`
		PageNumber     int          `json:"pageNumber"`
		PagesAvailable int          `json:"pagesAvailable"`
		PageItems      []ConfigMeta `json:"pageItems"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("解析配置列表响应失败: %w", err)
	}
	if resp.PageItems == nil {
		resp.PageItems = []ConfigMeta{}
	}
	return &ConfigListResult{
		Connection:     c.cfg.Name,
		Namespace:      ns,
		TotalCount:     resp.TotalCount,
		PageNumber:     resp.PageNumber,
		PagesAvailable: resp.PagesAvailable,
		Items:          resp.PageItems,
		ElapsedMs:      time.Since(start).Milliseconds(),
	}, nil
}

func formatContent(raw string, mask bool) (content string, truncated bool) {
	if len(raw) > maxConfigBytes {
		raw = raw[:maxConfigBytes]
		truncated = true
	}
	if mask {
		raw = redact.MaskContent(raw)
	}
	return raw, truncated
}

func (c *Client) GetConfig(ctx context.Context, namespace, dataID, group string) (*ConfigContentResult, error) {
	start := time.Now()
	d := strings.TrimSpace(dataID)
	if d == "" {
		return nil, errors.New("dataId 不能为空")
	}
	ns, err := c.ResolveNamespace(ctx, namespace)
	if err != nil {
		return nil, err
	}
	g := c.resolveGroup(group)

	q := url.Values{}
	q.Set("dataId", d)
	q.Set("group", g)
	if ns != "" {
		q.Set("tenant", ns)
	}

	body, hdr, status, err := c.doGet(ctx, "/v1/cs/configs", q)
	if err != nil {
		return nil, err
	}
	if status == http.StatusNotFound {
		return nil, fmt.Errorf("未找到配置 dataId=%q group=%q namespace=%q", d, g, ns)
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("读取配置失败 (HTTP %d): %s", status, strings.TrimSpace(string(body)))
	}

	sum := md5.Sum(body)
	md5Hex := hdr.Get("Content-MD5")
	if md5Hex == "" {
		md5Hex = hex.EncodeToString(sum[:])
	}
	contentType := hdr.Get("Config-Type")
	if contentType == "" {
		contentType = hdr.Get("Content-Type")
	}

	content, truncated := formatContent(string(body), c.cfg.MaskSecrets)
	return &ConfigContentResult{
		Connection:  c.cfg.Name,
		Namespace:   ns,
		DataID:      d,
		Group:       g,
		Content:     content,
		MD5:         md5Hex,
		ContentType: contentType,
		Masked:      c.cfg.MaskSecrets,
		Truncated:   truncated,
		ElapsedMs:   time.Since(start).Milliseconds(),
	}, nil
}

func (c *Client) ListConfigHistory(ctx context.Context, namespace, dataID, group string, pageNo, pageSize int) (*HistoryListResult, error) {
	start := time.Now()
	d := strings.TrimSpace(dataID)
	if d == "" {
		return nil, errors.New("dataId 不能为空")
	}
	ns, err := c.ResolveNamespace(ctx, namespace)
	if err != nil {
		return nil, err
	}
	g := c.resolveGroup(group)
	if pageNo < 1 {
		pageNo = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}

	q := url.Values{}
	q.Set("search", "accurate")
	q.Set("dataId", d)
	q.Set("group", g)
	q.Set("tenant", ns)
	q.Set("pageNo", strconv.Itoa(pageNo))
	q.Set("pageSize", strconv.Itoa(pageSize))

	body, _, status, err := c.doGet(ctx, "/v1/cs/history", q)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("查询配置历史失败 (HTTP %d): %s", status, strings.TrimSpace(string(body)))
	}
	var resp struct {
		TotalCount     int           `json:"totalCount"`
		PageNumber     int           `json:"pageNumber"`
		PagesAvailable int           `json:"pagesAvailable"`
		PageItems      []HistoryMeta `json:"pageItems"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("解析历史版本响应失败: %w", err)
	}
	if resp.PageItems == nil {
		resp.PageItems = []HistoryMeta{}
	}
	return &HistoryListResult{
		Connection:     c.cfg.Name,
		Namespace:      ns,
		DataID:         d,
		Group:          g,
		TotalCount:     resp.TotalCount,
		PageNumber:     resp.PageNumber,
		PagesAvailable: resp.PagesAvailable,
		Items:          resp.PageItems,
		ElapsedMs:      time.Since(start).Milliseconds(),
	}, nil
}

func (c *Client) GetConfigHistory(ctx context.Context, namespace, dataID, group, nid string) (*HistoryDetailResult, error) {
	start := time.Now()
	d := strings.TrimSpace(dataID)
	n := strings.TrimSpace(nid)
	if d == "" || n == "" {
		return nil, errors.New("dataId 和 nid 均不能为空")
	}
	ns, err := c.ResolveNamespace(ctx, namespace)
	if err != nil {
		return nil, err
	}
	g := c.resolveGroup(group)

	q := url.Values{}
	q.Set("nid", n)
	q.Set("dataId", d)
	q.Set("group", g)
	q.Set("tenant", ns)

	body, _, status, err := c.doGet(ctx, "/v1/cs/history", q)
	if err != nil {
		return nil, err
	}
	if status == http.StatusNotFound {
		return nil, fmt.Errorf("未找到历史版本 nid=%q dataId=%q", n, d)
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("读取历史版本失败 (HTTP %d): %s", status, strings.TrimSpace(string(body)))
	}
	var resp struct {
		ID               json.RawMessage `json:"id"`
		DataID           string          `json:"dataId"`
		Group            string          `json:"group"`
		Content          string          `json:"content"`
		MD5              string          `json:"md5"`
		OpType           string          `json:"opType"`
		SrcUser          string          `json:"srcUser"`
		LastModifiedTime string          `json:"lastModifiedTime"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("解析历史版本详情失败: %w", err)
	}
	content, truncated := formatContent(resp.Content, c.cfg.MaskSecrets)
	return &HistoryDetailResult{
		Connection:       c.cfg.Name,
		Namespace:        ns,
		NID:              n,
		DataID:           d,
		Group:            g,
		OpType:           strings.TrimSpace(resp.OpType),
		SrcUser:          resp.SrcUser,
		LastModifiedTime: resp.LastModifiedTime,
		Content:          content,
		MD5:              resp.MD5,
		Masked:           c.cfg.MaskSecrets,
		Truncated:        truncated,
		ElapsedMs:        time.Since(start).Milliseconds(),
	}, nil
}
