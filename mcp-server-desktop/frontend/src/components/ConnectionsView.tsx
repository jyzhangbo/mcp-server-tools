import { useMemo, useState } from 'react';
import { Copy, Database, Edit3, Plus, Search, Star, Trash2, Zap } from 'lucide-react';
import { api, type AppConfigDTO, type ConnectionDTO, type ConnectionInput } from '../api';
import { ConnectionModal } from './ConnectionModal';

interface Props {
  config: AppConfigDTO | null;
  onConfigChange: (cfg: AppConfigDTO) => void;
  onNotify: (kind: 'ok' | 'err', text: string) => void;
}

export function ConnectionsView({ config, onConfigChange, onNotify }: Props) {
  const [keyword, setKeyword] = useState('');
  const [modalState, setModalState] = useState<{ mode: 'add' | 'edit' | 'copy'; conn?: ConnectionDTO } | null>(null);
  const [testingName, setTestingName] = useState<string | null>(null);

  const list = useMemo(() => {
    const conns = config?.connections ?? [];
    const kw = keyword.trim().toLowerCase();
    if (!kw) return conns;
    return conns.filter(
      (c) =>
        c.name.toLowerCase().includes(kw) ||
        c.host.toLowerCase().includes(kw) ||
        c.database.toLowerCase().includes(kw) ||
        c.remark.toLowerCase().includes(kw)
    );
  }, [config, keyword]);

  const handleSetDefault = async (name: string) => {
    try {
      const next = await api.setDefaultConnection(name);
      onConfigChange(next);
      onNotify('ok', `已将「${name}」设为默认连接`);
    } catch (e) {
      onNotify('err', String(e));
    }
  };

  const handleDelete = async (name: string) => {
    if (!window.confirm(`确定删除连接「${name}」吗？`)) return;
    try {
      const next = await api.deleteConnection(name);
      onConfigChange(next);
      onNotify('ok', `已删除连接「${name}」`);
    } catch (e) {
      onNotify('err', String(e));
    }
  };

  const handleQuickTest = async (c: ConnectionDTO) => {
    setTestingName(c.name);
    try {
      const input: ConnectionInput = {
        originalName: c.name,
        name: c.name,
        type: c.type,
        host: c.host,
        port: c.port,
        database: c.database,
        username: c.username,
        password: '',
        tlsMode: c.tlsMode,
        sslCaPath: c.sslCaPath,
        poolSize: c.poolSize,
        connectTimeoutMs: c.connectTimeoutMs,
        queryTimeoutMs: c.queryTimeoutMs,
        maxRows: c.maxRows,
        remark: c.remark,
      };
      const res = await api.testConnection(input);
      const version = res.rows?.[0]?.[1] ? String(res.rows[0][1]) : '已连通';
      onNotify('ok', `连接「${c.name}」成功 (${res.elapsedMs}ms) · ${version}`);
    } catch (e) {
      onNotify('err', `连接「${c.name}」失败: ${String(e)}`);
    } finally {
      setTestingName(null);
    }
  };

  return (
    <div>
      <div className="page-header">
        <div>
          <h1 className="page-title">数据库连接管理</h1>
          <p className="page-desc">
            支持多套 MySQL 与 StarRocks 只读连接，MCP 查询未指定连接名时自动使用默认库
          </p>
        </div>
        <div className="toolbar">
          <div className="search-box">
            <Search size={15} />
            <input
              value={keyword}
              onChange={(e) => setKeyword(e.target.value)}
              placeholder="搜索连接名、地址或库名..."
            />
          </div>
          <button className="btn btn-primary" onClick={() => setModalState({ mode: 'add' })}>
            <Plus size={15} />
            新增连接
          </button>
        </div>
      </div>

      {list.length === 0 ? (
        <div className="empty-state">
          <Database size={36} color="#94a3b8" />
          <h3>{keyword ? '未找到匹配的连接' : '还没有配置任何数据库连接'}</h3>
          <p>
            {keyword
              ? '请更换搜索关键字，或清空筛选条件查看全部连接。'
              : '添加一个 MySQL 或 StarRocks 只读账号，即可在 Cursor、Antigravity、Codex 等客户端中使用。'}
          </p>
          {!keyword && (
            <button className="btn btn-primary" onClick={() => setModalState({ mode: 'add' })}>
              <Plus size={15} />
              新增第一个连接
            </button>
          )}
        </div>
      ) : (
        <div className="card-grid">
          {list.map((c) => {
            const isDefault = config?.defaultConnection === c.name;
            return (
              <div key={c.name} className={`conn-card ${isDefault ? 'is-default' : ''}`}>
                <div className="conn-head">
                  <div className="conn-name-row">
                    <span className="conn-name">{c.name}</span>
                    <span className={`badge ${c.type === 'starrocks' ? 'badge-starrocks' : 'badge-mysql'}`}>
                      {c.type === 'starrocks' ? 'StarRocks' : 'MySQL'}
                    </span>
                    {isDefault && (
                      <span className="badge badge-default">
                        <Star size={11} />
                        默认
                      </span>
                    )}
                  </div>
                </div>

                <div className="conn-meta">
                  <div className="mono">
                    {c.host}:{c.port} / <strong>{c.database}</strong>
                  </div>
                  <div>
                    账号：{c.username} · 最大 {c.maxRows} 行 · 超时 {Math.round(c.queryTimeoutMs / 1000)}s
                  </div>
                  {c.remark && <div>备注：{c.remark}</div>}
                </div>

                <div className="conn-actions">
                  {!isDefault && (
                    <button className="btn btn-sm" onClick={() => handleSetDefault(c.name)}>
                      <Star size={13} />
                      设为默认
                    </button>
                  )}
                  <button
                    className="btn btn-sm"
                    disabled={testingName === c.name}
                    onClick={() => handleQuickTest(c)}
                  >
                    <Zap size={13} />
                    {testingName === c.name ? '测试中...' : '测试连接'}
                  </button>
                  <button className="btn btn-sm" onClick={() => setModalState({ mode: 'edit', conn: c })}>
                    <Edit3 size={13} />
                    编辑
                  </button>
                  <button className="btn btn-sm" onClick={() => setModalState({ mode: 'copy', conn: c })}>
                    <Copy size={13} />
                    复制
                  </button>
                  <button className="btn btn-sm btn-danger" onClick={() => handleDelete(c.name)}>
                    <Trash2 size={13} />
                    删除
                  </button>
                </div>
              </div>
            );
          })}
        </div>
      )}

      {modalState && (
        <ConnectionModal
          mode={modalState.mode}
          initial={modalState.conn}
          onClose={() => setModalState(null)}
          onSaved={(next, msg) => {
            onConfigChange(next);
            setModalState(null);
            onNotify('ok', msg);
          }}
          onNotify={onNotify}
        />
      )}
    </div>
  );
}
