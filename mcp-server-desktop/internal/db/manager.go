package db

import (
	"context"
	"encoding/json"
	"errors"
	"sync"

	"mcp-server-desktop/internal/config"
)

type adapterFactory func(cfg config.ConnectionConfig, password string) (Database, error)

type cachedEntry struct {
	fingerprint string
	db          Database
}

type Manager struct {
	store   *config.Store
	factory adapterFactory

	mu    sync.Mutex
	pools map[string]cachedEntry
}

func defaultFactory(cfg config.ConnectionConfig, password string) (Database, error) {
	switch cfg.Type {
	case config.DBTypeMySQL:
		return newMySQLAdapter(cfg, password)
	case config.DBTypeStarRocks:
		return newStarRocksAdapter(cfg, password)
	default:
		return nil, errors.New("不支持该数据库类型")
	}
}

func NewManager(store *config.Store) *Manager {
	return newManagerWithFactory(store, defaultFactory)
}

func newManagerWithFactory(store *config.Store, factory adapterFactory) *Manager {
	return &Manager{
		store:   store,
		factory: factory,
		pools:   make(map[string]cachedEntry),
	}
}

func configFingerprint(c config.ConnectionConfig) string {
	b, _ := json.Marshal(c)
	return string(b)
}

func (m *Manager) Get(connectionName string, dbType config.DBType) (Database, string, error) {
	cfg, password, err := m.store.ResolveConnection(connectionName, dbType)
	if err != nil {
		return nil, "", err
	}
	fp := configFingerprint(cfg)

	m.mu.Lock()
	defer m.mu.Unlock()

	if existing, ok := m.pools[cfg.Name]; ok {
		if existing.fingerprint == fp {
			return existing.db, cfg.Name, nil
		}
		_ = existing.db.Close()
		delete(m.pools, cfg.Name)
	}

	dbImpl, err := m.factory(cfg, password)
	if err != nil {
		return nil, "", err
	}
	m.pools[cfg.Name] = cachedEntry{fingerprint: fp, db: dbImpl}
	return dbImpl, cfg.Name, nil
}

func (m *Manager) TestConfig(ctx context.Context, cfg config.ConnectionConfig, password string) (*DataResult, error) {
	dbImpl, err := m.factory(cfg, password)
	if err != nil {
		return nil, err
	}
	defer dbImpl.Close()
	return dbImpl.TestConnection(ctx)
}

func (m *Manager) Evict(name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if existing, ok := m.pools[name]; ok {
		_ = existing.db.Close()
		delete(m.pools, name)
	}
}

func (m *Manager) CloseAll() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for name, entry := range m.pools {
		_ = entry.db.Close()
		delete(m.pools, name)
	}
}
