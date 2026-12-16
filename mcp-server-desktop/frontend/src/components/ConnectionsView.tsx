import { useMemo, useState } from 'react';
import { Copy, Database, Edit3, Plus, Search, Star, Trash2, Zap } from 'lucide-react';
import { api, type AppConfigDTO, type ConnectionDTO, type ConnectionInput, type DBType } from '../api';
import { ConnectionModal } from './ConnectionModal';

interface Props {
  config: AppConfigDTO | null;
  onConfigChange: (cfg: AppConfigDTO) => void;
  onNotify: (kind: 'ok' | 'err', text: string) => void;
}

const DB_TABS: { type: DBType; label: string; desc: string; dotClass: string }[] = [
  { type: 'mysql', label: 'MySQL', desc: 'MySQL 8.0+ 只读连接', dotClass: 'mysql' },
  { type: 'starrocks', label: 'StarRocks', desc: 'StarRocks OLAP 只读连接', dotClass: 'starrocks' },
];

export function ConnectionsView({ config, onConfigChange, onNotify }: Props) {
  const [activeType, setActiveType] = useState<DBType>('mysql');
  const [keyword, setKeyword] = useState('');
  const [modalState, setModalState] = useState<{ mode: 'add' | 'edit' | 'copy'; conn?: ConnectionDTO; defaultType?: DBType } | null>(null);
  const [testingName, setTestingName] = useState<string | null>(null);

  const counts = useMemo(() => {
    const conns = config?.connections ?? [];
    return {
      mysql: conns.filter((c) => c.type === 'mysql').length,
      starrocks: conns.filter((c) => c.type === 'starrocks').length,
    };
  }, [config]);

  const list = useMemo(() => {
    const conns = (config?.connections ?? []).filter((c) => c.type === activeType);
    const kw = keyword.trim().toLowerCase();
    if (!kw) return conns;
    return conns.filter(
      (c) =>
        c.name.toLowerCase().includes(kw) ||
        c.host.toLowerCase().includes(kw) ||
        c.database.toLowerCase().includes(kw) ||
        c.remark.toLowerCase().includes(kw)
    );
  }, [config, activeType, keyword]);

  const typeDefaultName = config?.defaultConnections?.[activeType] ?? '';
  const activeMeta = DB_TABS.find((t) => t.type === activeType)!;

  const handleSetDefault = async (name: string) => {
    try {
      const next = await api.setDefaultConnection(name);
      onConfigChange(next);
      onNotify('ok', `已将「${name}」设为 ${activeMeta.label} 默认连接`);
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
            MySQL 与 StarRocks 分组管理，各自可设置独立默认连接；AI 查询时说“查 MySQL”或“查 StarRocks”自动走对应默认库
          </p>
        </div>
        <div className="toolbar">
          <div className="search-box">
            <Search size={15} />
            <input
              value={keyword}
              onChange={(e) => setKeyword(e.target.value)}
              placeholder={`搜索 ${activeMeta.label} 连接...`}
            />
          </div>
          <button
            className="btn btn-primary"
            onClick={() => setModalState({ mode: 'add', defaultType: activeType })}
          >
            <Plus size={15} />
            新增 {activeMeta.label} 连接
          </button>
        </div>
      </div>

      <div className="db-type-tabs">
        {DB_TABS.map((t) => {
          const isActive = activeType === t.type;
          const defName = config?.defaultConnections?.[t.type];
          return (
            <button
              key={t.type}
              type="button"
              className={`db-type-tab ${t.dotClass} ${isActive ? 'active' : ''}`}
              onClick={() => setActiveType(t.type)}
            >
              <div className="db-type-tab-top">
                <span className={`db-dot ${t.dotClass}`} />
                <span className="db-type-tab-title">{t.label}</span>
                <span className="nav-badge">{counts[t.type]}</span>
              </div>
              <div className="db-type-tab-sub">
                {defName ? `默认：${defName}` : '尚未设置默认连接'}
              </div>
            </button>
          );
        })}
      </div>

      {list.length === 0 ? (
        <div className="empty-state">
          <Database size={36} color="#94a3b8" />
          <h3>{keyword ? `未找到匹配的 ${activeMeta.label} 连接` : `还没有配置 ${activeMeta.label} 连接`}</h3>
          <p>
            {keyword
              ? '请更换搜索关键字，或清空筛选条件查看全部连接。'
              : `添加一个 ${activeMeta.label} 只读账号并设为默认，即可在 AI 客户端中直接通过“查 ${activeMeta.label}”使用。`}
          </p>
          {!keyword && (
            <button
              className="btn btn-primary"
              onClick={() => setModalState({ mode: 'add', defaultType: activeType })}
            >
              <Plus size={15} />
              新增第一个 {activeMeta.label} 连接
            </button>
          )}
        </div>
      ) : (
        <div className="card-grid">
          {list.map((c) => {
            const isTypeDefault = typeDefaultName === c.name;
            return (
              <div key={c.name} className={`conn-card ${isTypeDefault ? 'is-default' : ''}`}>
                <div className="conn-head">
                  <div className="conn-name-row">
                    <span className="conn-name">{c.name}</span>
                    <span className={`badge ${c.type === 'starrocks' ? 'badge-starrocks' : 'badge-mysql'}`}>
                      {c.type === 'starrocks' ? 'StarRocks' : 'MySQL'}
                    </span>
                    {isTypeDefault && (
                      <span className="badge badge-default">
                        <Star size={11} />
                        {activeMeta.label} 默认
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
                  {!isTypeDefault && (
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
          defaultType={modalState.defaultType}
          onClose={() => setModalState(null)}
          onSaved={(next, savedType, msg) => {
            onConfigChange(next);
            setActiveType(savedType);
            setModalState(null);
            onNotify('ok', msg);
          }}
          onNotify={onNotify}
        />
      )}
    </div>
  );
}
