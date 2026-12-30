package nacos

import (
	"context"
	"encoding/json"
	"sync"

	"mcp-server-nacos/internal/config"
)

type cachedClient struct {
	fingerprint string
	client      *Client
}

type Manager struct {
	store   *config.Store
	mu      sync.Mutex
	clients map[string]cachedClient
}

func NewManager(store *config.Store) *Manager {
	return &Manager{
		store:   store,
		clients: make(map[string]cachedClient),
	}
}

func configFingerprint(c config.ConnectionConfig) string {
	b, _ := json.Marshal(c)
	return string(b)
}

func (m *Manager) Get(name string) (*Client, string, error) {
	cfg, pwd, err := m.store.ResolveConnection(name)
	if err != nil {
		return nil, "", err
	}
	fp := configFingerprint(cfg)

	m.mu.Lock()
	defer m.mu.Unlock()
	if existing, ok := m.clients[cfg.Name]; ok && existing.fingerprint == fp {
		return existing.client, cfg.Name, nil
	}
	cli := NewClient(cfg, pwd)
	m.clients[cfg.Name] = cachedClient{fingerprint: fp, client: cli}
	return cli, cfg.Name, nil
}

func (m *Manager) TestConfig(ctx context.Context, cfg config.ConnectionConfig, password string) (*TestResult, error) {
	cli := NewClient(cfg, password)
	return cli.TestConnection(ctx)
}

func (m *Manager) Evict(name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.clients, name)
}
