package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"mcp-server-desktop/internal/crypto"
)

type DBType string

const (
	DBTypeMySQL     DBType = "mysql"
	DBTypeStarRocks DBType = "starrocks"
)

type TLSMode string

const (
	TLSDisabled  TLSMode = "disabled"
	TLSPreferred TLSMode = "preferred"
	TLSRequired  TLSMode = "required"
	TLSVerifyCA  TLSMode = "verify-ca"
)

type HTTPServerConfig struct {
	Enabled bool `json:"enabled"`
	Port    int  `json:"port"`
}

type ConnectionConfig struct {
	Name              string  `json:"name"`
	Type              DBType  `json:"type"`
	Host              string  `json:"host"`
	Port              int     `json:"port"`
	Database          string  `json:"database"`
	Username          string  `json:"username"`
	PasswordEncrypted string  `json:"passwordEncrypted"`
	TLSMode           TLSMode `json:"tlsMode"`
	SSLCAPath         string  `json:"sslCaPath"`
	PoolSize          int     `json:"poolSize"`
	ConnectTimeoutMs  int     `json:"connectTimeoutMs"`
	QueryTimeoutMs    int     `json:"queryTimeoutMs"`
	MaxRows           int     `json:"maxRows"`
	Remark            string  `json:"remark"`
}

type Config struct {
	Version            int                `json:"version"`
	HTTPServer         HTTPServerConfig   `json:"httpServer"`
	DefaultConnection  string             `json:"defaultConnection"`
	DefaultConnections map[DBType]string  `json:"defaultConnections"`
	Connections        []ConnectionConfig `json:"connections"`
}

// ConnectionInput is used by UI/tests to create or update a connection.
// When editing an existing connection, empty Password preserves PasswordEncrypted.
type ConnectionInput struct {
	OriginalName     string  `json:"originalName,omitempty"`
	Name             string  `json:"name"`
	Type             DBType  `json:"type"`
	Host             string  `json:"host"`
	Port             int     `json:"port"`
	Database         string  `json:"database"`
	Username         string  `json:"username"`
	Password         string  `json:"password"`
	TLSMode          TLSMode `json:"tlsMode"`
	SSLCAPath        string  `json:"sslCaPath"`
	PoolSize         int     `json:"poolSize"`
	ConnectTimeoutMs int     `json:"connectTimeoutMs"`
	QueryTimeoutMs   int     `json:"queryTimeoutMs"`
	MaxRows          int     `json:"maxRows"`
	Remark           string  `json:"remark"`
	SetAsDefault     bool    `json:"setAsDefault,omitempty"`
}

func DefaultConfigPath() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("无法获取用户配置目录: %w", err)
	}
	return filepath.Join(base, "mcp-server-db", "config.json"), nil
}

func defaultConfig() Config {
	return Config{
		Version: 1,
		HTTPServer: HTTPServerConfig{
			Enabled: true,
			Port:    18080,
		},
		DefaultConnections: map[DBType]string{},
		Connections:        []ConnectionConfig{},
	}
}

type Store struct {
	mu       sync.RWMutex
	path     string
	cfg      Config
	lastMod  time.Time
	lastSize int64
}

func NewStore(path string) (*Store, error) {
	if strings.TrimSpace(path) == "" {
		var err error
		path, err = DefaultConfigPath()
		if err != nil {
			return nil, err
		}
	}
	s := &Store{
		path: path,
		cfg:  defaultConfig(),
	}
	if err := s.loadLocked(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) Path() string {
	return s.path
}

func (s *Store) loadLocked() error {
	info, err := os.Stat(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			s.cfg = defaultConfig()
			s.lastMod = time.Time{}
			s.lastSize = 0
			return nil
		}
		return fmt.Errorf("无法读取配置文件: %w", err)
	}
	raw, err := os.ReadFile(s.path)
	if err != nil {
		return fmt.Errorf("无法读取配置文件: %w", err)
	}
	var loaded Config
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return fmt.Errorf("配置文件格式错误: %w", err)
	}
	if loaded.Version == 0 {
		loaded.Version = 1
	}
	if loaded.HTTPServer.Port == 0 {
		loaded.HTTPServer.Port = 18080
	}
	if loaded.Connections == nil {
		loaded.Connections = []ConnectionConfig{}
	}
	reconcileDefaults(&loaded)
	s.cfg = loaded
	s.lastMod = info.ModTime()
	s.lastSize = info.Size()
	return nil
}

func reconcileDefaults(c *Config) {
	if c.DefaultConnections == nil {
		c.DefaultConnections = map[DBType]string{}
	}
	byName := make(map[string]ConnectionConfig, len(c.Connections))
	firstByType := make(map[DBType]string)
	for _, conn := range c.Connections {
		byName[conn.Name] = conn
		if _, ok := firstByType[conn.Type]; !ok {
			firstByType[conn.Type] = conn.Name
		}
	}
	// Migrate legacy DefaultConnection if its type has no default yet
	if defConn, ok := byName[c.DefaultConnection]; ok {
		if c.DefaultConnections[defConn.Type] == "" {
			c.DefaultConnections[defConn.Type] = defConn.Name
		}
	} else {
		c.DefaultConnection = ""
	}
	// Clean stale type defaults and fill missing ones with first connection of that type
	for t, name := range c.DefaultConnections {
		if conn, ok := byName[name]; !ok || conn.Type != t {
			delete(c.DefaultConnections, t)
		}
	}
	for t, first := range firstByType {
		if c.DefaultConnections[t] == "" {
			c.DefaultConnections[t] = first
		}
	}
	if c.DefaultConnection == "" && len(c.Connections) > 0 {
		c.DefaultConnection = c.Connections[0].Name
	}
}

func (s *Store) saveLocked() error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("无法创建配置目录: %w", err)
	}
	data, err := json.MarshalIndent(s.cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "config-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		os.Remove(tmpName)
		return err
	}
	if info, err := os.Stat(s.path); err == nil {
		s.lastMod = info.ModTime()
		s.lastSize = info.Size()
	}
	return nil
}

func cloneConfig(c Config) Config {
	out := c
	out.DefaultConnections = make(map[DBType]string, len(c.DefaultConnections))
	for k, v := range c.DefaultConnections {
		out.DefaultConnections[k] = v
	}
	out.Connections = make([]ConnectionConfig, len(c.Connections))
	copy(out.Connections, c.Connections)
	return out
}

func (s *Store) Snapshot() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneConfig(s.cfg)
}

func (s *Store) ReloadIfChanged() (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	info, err := os.Stat(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			if len(s.cfg.Connections) > 0 {
				s.cfg = defaultConfig()
				s.lastMod = time.Time{}
				s.lastSize = 0
				return true, nil
			}
			return false, nil
		}
		return false, err
	}
	if info.ModTime().Equal(s.lastMod) && info.Size() == s.lastSize {
		return false, nil
	}
	if err := s.loadLocked(); err != nil {
		return false, err
	}
	return true, nil
}

func NormalizeAndValidateInput(in ConnectionInput, existingEncPassword string) (ConnectionConfig, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" || len([]rune(name)) > 64 {
		return ConnectionConfig{}, errors.New("连接名称不能为空且长度不能超过 64 个字符")
	}
	if in.Type != DBTypeMySQL && in.Type != DBTypeStarRocks {
		return ConnectionConfig{}, errors.New("数据库类型仅支持 mysql 或 starrocks")
	}
	host := strings.TrimSpace(in.Host)
	if host == "" {
		host = "127.0.0.1"
	}
	port := in.Port
	if port == 0 {
		if in.Type == DBTypeStarRocks {
			port = 9030
		} else {
			port = 3306
		}
	}
	if port < 1 || port > 65535 {
		return ConnectionConfig{}, errors.New("端口必须在 1 到 65535 之间")
	}
	database := strings.TrimSpace(in.Database)
	if database == "" {
		return ConnectionConfig{}, errors.New("数据库名不能为空")
	}
	username := strings.TrimSpace(in.Username)
	if username == "" {
		return ConnectionConfig{}, errors.New("用户名不能为空")
	}

	var encPwd string
	if in.Password != "" {
		var err error
		encPwd, err = crypto.Encrypt(in.Password)
		if err != nil {
			return ConnectionConfig{}, err
		}
	} else if existingEncPassword != "" {
		encPwd = existingEncPassword
	} else {
		return ConnectionConfig{}, errors.New("密码不能为空")
	}

	tlsMode := in.TLSMode
	if tlsMode == "" {
		if in.Type == DBTypeStarRocks {
			tlsMode = TLSDisabled
		} else {
			tlsMode = TLSPreferred
		}
	}
	switch tlsMode {
	case TLSDisabled, TLSPreferred, TLSRequired, TLSVerifyCA:
	default:
		return ConnectionConfig{}, errors.New("不支持的 TLS 模式")
	}
	sslCA := strings.TrimSpace(in.SSLCAPath)
	if tlsMode == TLSVerifyCA && sslCA == "" {
		return ConnectionConfig{}, errors.New("verify-ca 模式必须提供 CA 证书路径")
	}

	poolSize := in.PoolSize
	if poolSize == 0 {
		poolSize = 5
	}
	if poolSize < 1 || poolSize > 50 {
		return ConnectionConfig{}, errors.New("连接池大小必须在 1 到 50 之间")
	}

	connectTimeout := in.ConnectTimeoutMs
	if connectTimeout == 0 {
		connectTimeout = 10000
	}
	if connectTimeout < 500 || connectTimeout > 300000 {
		return ConnectionConfig{}, errors.New("连接超时必须在 500 到 300000 毫秒之间")
	}

	queryTimeout := in.QueryTimeoutMs
	if queryTimeout == 0 {
		queryTimeout = 30000
	}
	if queryTimeout < 1000 || queryTimeout > 600000 {
		return ConnectionConfig{}, errors.New("查询超时必须在 1000 到 600000 毫秒之间")
	}

	maxRows := in.MaxRows
	if maxRows == 0 {
		maxRows = 1000
	}
	if maxRows < 1 || maxRows > 1000 {
		return ConnectionConfig{}, errors.New("最大返回行数必须在 1 到 1000 之间")
	}

	return ConnectionConfig{
		Name:              name,
		Type:              in.Type,
		Host:              host,
		Port:              port,
		Database:          database,
		Username:          username,
		PasswordEncrypted: encPwd,
		TLSMode:           tlsMode,
		SSLCAPath:         sslCA,
		PoolSize:          poolSize,
		ConnectTimeoutMs:  connectTimeout,
		QueryTimeoutMs:    queryTimeout,
		MaxRows:           maxRows,
		Remark:            strings.TrimSpace(in.Remark),
	}, nil
}

func (s *Store) UpsertConnection(in ConnectionInput) (Config, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	lookupName := strings.TrimSpace(in.OriginalName)
	if lookupName == "" {
		lookupName = strings.TrimSpace(in.Name)
	}

	existingIdx := -1
	var existingEnc string
	for i, c := range s.cfg.Connections {
		if c.Name == lookupName {
			existingIdx = i
			existingEnc = c.PasswordEncrypted
			break
		}
	}

	newName := strings.TrimSpace(in.Name)
	if existingIdx >= 0 && newName != lookupName {
		for _, c := range s.cfg.Connections {
			if c.Name == newName {
				return Config{}, fmt.Errorf("连接名称 %q 已存在", newName)
			}
		}
	}

	conn, err := NormalizeAndValidateInput(in, existingEnc)
	if err != nil {
		return Config{}, err
	}

	if existingIdx >= 0 {
		oldConn := s.cfg.Connections[existingIdx]
		s.cfg.Connections[existingIdx] = conn
		if s.cfg.DefaultConnection == oldConn.Name {
			s.cfg.DefaultConnection = conn.Name
		}
		if s.cfg.DefaultConnections[oldConn.Type] == oldConn.Name {
			if oldConn.Type == conn.Type {
				s.cfg.DefaultConnections[conn.Type] = conn.Name
			} else {
				delete(s.cfg.DefaultConnections, oldConn.Type)
			}
		}
	} else {
		s.cfg.Connections = append(s.cfg.Connections, conn)
	}

	if s.cfg.DefaultConnections == nil {
		s.cfg.DefaultConnections = map[DBType]string{}
	}
	if s.cfg.DefaultConnections[conn.Type] == "" || in.SetAsDefault {
		s.cfg.DefaultConnections[conn.Type] = conn.Name
	}
	if s.cfg.DefaultConnection == "" || in.SetAsDefault {
		s.cfg.DefaultConnection = conn.Name
	}
	reconcileDefaults(&s.cfg)

	if err := s.saveLocked(); err != nil {
		return Config{}, err
	}
	return cloneConfig(s.cfg), nil
}

func (s *Store) DeleteConnection(name string) (Config, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	idx := -1
	for i, c := range s.cfg.Connections {
		if c.Name == name {
			idx = i
			break
		}
	}
	if idx < 0 {
		return Config{}, fmt.Errorf("未找到连接 %q", name)
	}
	deleted := s.cfg.Connections[idx]
	s.cfg.Connections = append(s.cfg.Connections[:idx], s.cfg.Connections[idx+1:]...)
	if s.cfg.DefaultConnections[deleted.Type] == name {
		delete(s.cfg.DefaultConnections, deleted.Type)
	}
	if s.cfg.DefaultConnection == name {
		s.cfg.DefaultConnection = ""
	}
	reconcileDefaults(&s.cfg)
	if err := s.saveLocked(); err != nil {
		return Config{}, err
	}
	return cloneConfig(s.cfg), nil
}

func (s *Store) SetDefault(name string) (Config, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var targetConn ConnectionConfig
	found := false
	for _, c := range s.cfg.Connections {
		if c.Name == name {
			targetConn = c
			found = true
			break
		}
	}
	if !found {
		return Config{}, fmt.Errorf("未找到连接 %q", name)
	}
	if s.cfg.DefaultConnections == nil {
		s.cfg.DefaultConnections = map[DBType]string{}
	}
	s.cfg.DefaultConnections[targetConn.Type] = name
	s.cfg.DefaultConnection = name
	if err := s.saveLocked(); err != nil {
		return Config{}, err
	}
	return cloneConfig(s.cfg), nil
}

func (s *Store) UpdateHTTPServer(cfg HTTPServerConfig) (Config, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if cfg.Port < 1 || cfg.Port > 65535 {
		return Config{}, errors.New("HTTP 端口必须在 1 到 65535 之间")
	}
	s.cfg.HTTPServer = cfg
	if err := s.saveLocked(); err != nil {
		return Config{}, err
	}
	return cloneConfig(s.cfg), nil
}

func (s *Store) ResolveConnection(name string, dbType DBType) (ConnectionConfig, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	target := strings.TrimSpace(name)
	reqType := DBType(strings.ToLower(strings.TrimSpace(string(dbType))))

	if target == "" {
		if reqType != "" {
			if reqType != DBTypeMySQL && reqType != DBTypeStarRocks {
				return ConnectionConfig{}, "", fmt.Errorf("不支持的数据库类型 %q，仅支持 mysql 或 starrocks", dbType)
			}
			target = s.cfg.DefaultConnections[reqType]
			if target == "" {
				return ConnectionConfig{}, "", fmt.Errorf("尚未配置 %s 类型的默认连接，请先打开桌面端添加 %s 连接", reqType, reqType)
			}
		} else {
			target = s.cfg.DefaultConnection
		}
	}
	if target == "" {
		return ConnectionConfig{}, "", errors.New("尚未配置任何数据库连接，请先打开桌面端添加并设置默认连接")
	}
	names := make([]string, 0, len(s.cfg.Connections))
	for _, c := range s.cfg.Connections {
		names = append(names, fmt.Sprintf("%s(%s)", c.Name, c.Type))
		if c.Name == target {
			pwd, err := crypto.Decrypt(c.PasswordEncrypted)
			if err != nil {
				return ConnectionConfig{}, "", fmt.Errorf("连接 %q 的密码解密失败: %w", c.Name, err)
			}
			return c, pwd, nil
		}
	}
	if len(names) == 0 {
		return ConnectionConfig{}, "", errors.New("尚未配置任何数据库连接，请先打开桌面端添加连接")
	}
	return ConnectionConfig{}, "", fmt.Errorf("未找到名为 %q 的连接，当前可用连接：%s", target, strings.Join(names, "、"))
}
