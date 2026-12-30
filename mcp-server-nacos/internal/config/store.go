package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"mcp-server-nacos/internal/crypto"
)

type AuthMode string

const (
	AuthNone  AuthMode = "none"
	AuthBasic AuthMode = "basic"
)

type HTTPServerConfig struct {
	Enabled bool `json:"enabled"`
	Port    int  `json:"port"`
}

type ConnectionConfig struct {
	Name              string   `json:"name"`
	ServerAddr        string   `json:"serverAddr"`
	ContextPath       string   `json:"contextPath"`
	AuthMode          AuthMode `json:"authMode"`
	Username          string   `json:"username"`
	PasswordEncrypted string   `json:"passwordEncrypted"`
	DefaultNamespace  string   `json:"defaultNamespace"`
	DefaultGroup      string   `json:"defaultGroup"`
	MaskSecrets       bool     `json:"maskSecrets"`
	TLSSkipVerify     bool     `json:"tlsSkipVerify"`
	TimeoutMs         int      `json:"timeoutMs"`
	Remark            string   `json:"remark"`
}

type Config struct {
	Version           int                `json:"version"`
	HTTPServer        HTTPServerConfig   `json:"httpServer"`
	DefaultConnection string             `json:"defaultConnection"`
	Connections       []ConnectionConfig `json:"connections"`
}

type ConnectionInput struct {
	OriginalName     string   `json:"originalName,omitempty"`
	Name             string   `json:"name"`
	ServerAddr       string   `json:"serverAddr"`
	ContextPath      string   `json:"contextPath"`
	AuthMode         AuthMode `json:"authMode"`
	Username         string   `json:"username"`
	Password         string   `json:"password"`
	DefaultNamespace string   `json:"defaultNamespace"`
	DefaultGroup     string   `json:"defaultGroup"`
	MaskSecrets      *bool    `json:"maskSecrets,omitempty"`
	TLSSkipVerify    bool     `json:"tlsSkipVerify"`
	TimeoutMs        int      `json:"timeoutMs"`
	Remark           string   `json:"remark"`
	SetAsDefault     bool     `json:"setAsDefault,omitempty"`
}

func DefaultConfigPath() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("无法获取用户配置目录: %w", err)
	}
	return filepath.Join(base, "mcp-server-nacos", "config.json"), nil
}

func defaultConfig() Config {
	return Config{
		Version: 1,
		HTTPServer: HTTPServerConfig{
			Enabled: true,
			Port:    18081,
		},
		Connections: []ConnectionConfig{},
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
		loaded.HTTPServer.Port = 18081
	}
	if loaded.Connections == nil {
		loaded.Connections = []ConnectionConfig{}
	}
	s.cfg = loaded
	s.lastMod = info.ModTime()
	s.lastSize = info.Size()
	return nil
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
		return ConnectionConfig{}, errors.New("环境名称不能为空且长度不能超过 64 个字符")
	}

	addr := strings.TrimSpace(in.ServerAddr)
	if addr == "" {
		return ConnectionConfig{}, errors.New("Nacos 服务地址不能为空")
	}
	if !strings.HasPrefix(addr, "http://") && !strings.HasPrefix(addr, "https://") {
		addr = "http://" + addr
	}
	addr = strings.TrimRight(addr, "/")
	u, err := url.Parse(addr)
	if err != nil || u.Host == "" {
		return ConnectionConfig{}, errors.New("Nacos 服务地址格式无效，示例：http://127.0.0.1:8848")
	}

	ctxPath := strings.TrimSpace(in.ContextPath)
	if ctxPath == "" {
		ctxPath = "/nacos"
	}
	if !strings.HasPrefix(ctxPath, "/") {
		ctxPath = "/" + ctxPath
	}
	ctxPath = strings.TrimRight(ctxPath, "/")

	authMode := in.AuthMode
	if authMode == "" {
		authMode = AuthBasic
	}
	if authMode != AuthNone && authMode != AuthBasic {
		return ConnectionConfig{}, errors.New("鉴权模式仅支持 none 或 basic")
	}

	username := strings.TrimSpace(in.Username)
	var encPwd string
	if authMode == AuthBasic {
		if username == "" {
			return ConnectionConfig{}, errors.New("开启账号密码鉴权时，用户名不能为空")
		}
		if in.Password != "" {
			encPwd, err = crypto.Encrypt(in.Password)
			if err != nil {
				return ConnectionConfig{}, err
			}
		} else if existingEncPassword != "" {
			encPwd = existingEncPassword
		} else {
			return ConnectionConfig{}, errors.New("密码不能为空")
		}
	}

	defGroup := strings.TrimSpace(in.DefaultGroup)
	if defGroup == "" {
		defGroup = "DEFAULT_GROUP"
	}

	maskSecrets := true
	if in.MaskSecrets != nil {
		maskSecrets = *in.MaskSecrets
	}

	timeoutMs := in.TimeoutMs
	if timeoutMs == 0 {
		timeoutMs = 10000
	}
	if timeoutMs < 1000 || timeoutMs > 120000 {
		return ConnectionConfig{}, errors.New("请求超时必须在 1000 到 120000 毫秒之间")
	}

	return ConnectionConfig{
		Name:              name,
		ServerAddr:        addr,
		ContextPath:       ctxPath,
		AuthMode:          authMode,
		Username:          username,
		PasswordEncrypted: encPwd,
		DefaultNamespace:  strings.TrimSpace(in.DefaultNamespace),
		DefaultGroup:      defGroup,
		MaskSecrets:       maskSecrets,
		TLSSkipVerify:     in.TLSSkipVerify,
		TimeoutMs:         timeoutMs,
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
				return Config{}, fmt.Errorf("环境名称 %q 已存在", newName)
			}
		}
	}

	conn, err := NormalizeAndValidateInput(in, existingEnc)
	if err != nil {
		return Config{}, err
	}

	if existingIdx >= 0 {
		oldName := s.cfg.Connections[existingIdx].Name
		s.cfg.Connections[existingIdx] = conn
		if s.cfg.DefaultConnection == oldName {
			s.cfg.DefaultConnection = conn.Name
		}
	} else {
		s.cfg.Connections = append(s.cfg.Connections, conn)
	}

	if s.cfg.DefaultConnection == "" || in.SetAsDefault {
		s.cfg.DefaultConnection = conn.Name
	}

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
		return Config{}, fmt.Errorf("未找到环境 %q", name)
	}
	s.cfg.Connections = append(s.cfg.Connections[:idx], s.cfg.Connections[idx+1:]...)
	if s.cfg.DefaultConnection == name {
		if len(s.cfg.Connections) > 0 {
			s.cfg.DefaultConnection = s.cfg.Connections[0].Name
		} else {
			s.cfg.DefaultConnection = ""
		}
	}
	if err := s.saveLocked(); err != nil {
		return Config{}, err
	}
	return cloneConfig(s.cfg), nil
}

func (s *Store) SetDefault(name string) (Config, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	found := false
	for _, c := range s.cfg.Connections {
		if c.Name == name {
			found = true
			break
		}
	}
	if !found {
		return Config{}, fmt.Errorf("未找到环境 %q", name)
	}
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

func (s *Store) ResolveConnection(name string) (ConnectionConfig, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	target := strings.TrimSpace(name)
	if target == "" {
		target = s.cfg.DefaultConnection
	}
	if target == "" {
		return ConnectionConfig{}, "", errors.New("尚未配置任何 Nacos 环境，请先打开桌面端添加并设置默认环境")
	}
	names := make([]string, 0, len(s.cfg.Connections))
	for _, c := range s.cfg.Connections {
		names = append(names, c.Name)
		if c.Name == target {
			var pwd string
			if c.AuthMode == AuthBasic && c.PasswordEncrypted != "" {
				var err error
				pwd, err = crypto.Decrypt(c.PasswordEncrypted)
				if err != nil {
					return ConnectionConfig{}, "", fmt.Errorf("环境 %q 的密码解密失败: %w", c.Name, err)
				}
			}
			return c, pwd, nil
		}
	}
	if len(names) == 0 {
		return ConnectionConfig{}, "", errors.New("尚未配置任何 Nacos 环境，请先打开桌面端添加环境")
	}
	return ConnectionConfig{}, "", fmt.Errorf("未找到名为 %q 的 Nacos 环境，当前可用环境：%s", target, strings.Join(names, "、"))
}
