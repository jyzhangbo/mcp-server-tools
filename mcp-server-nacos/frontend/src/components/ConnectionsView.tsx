import { useMemo, useState } from 'react';
import { Copy, Edit3, Layers, Plus, Search, ShieldCheck, ShieldOff, Star, Trash2, Zap } from 'lucide-react';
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
        c.serverAddr.toLowerCase().includes(kw) ||
        c.defaultNamespace.toLowerCase().includes(kw) ||
        c.remark.toLowerCase().includes(kw)
    );
  }, [config, keyword]);

  const handleSetDefault = async (name: string) => {
    try {
      const next = await api.setDefaultConnection(name);
      onConfigChange(next);
      onNotify('ok', `已将「${name}」设为默认 Nacos 环境`);
    } catch (e) {
      onNotify('err', String(e));
    }
  };

  const handleDelete = async (name: string) => {
    if (!window.confirm(`确定删除 Nacos 环境「${name}」吗？`)) return;
    try {
      const next = await api.deleteConnection(name);
      onConfigChange(next);
      onNotify('ok', `已删除环境「${name}」`);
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
        serverAddr: c.serverAddr,
        contextPath: c.contextPath,
        authMode: c.authMode,
        username: c.username,
        password: '',
        defaultNamespace: c.defaultNamespace,
        defaultGroup: c.defaultGroup,
        maskSecrets: c.maskSecrets,
        tlsSkipVerify: c.tlsSkipVerify,
        timeoutMs: c.timeoutMs,
        remark: c.remark,
      };
      const res = await api.testConnection(input);
      onNotify('ok', `环境「${c.name}」连通成功 (${res.elapsedMs}ms) · 共 ${res.namespaceCount} 个命名空间`);
    } catch (e) {
      onNotify('err', `环境「${c.name}」连接失败: ${String(e)}`);
    } finally {
      setTestingName(null);
    }
  };

  return (
    <div>
      <div className="page-header">
        <div>
          <h1 className="page-title">Nacos 环境管理</h1>
          <p className="page-desc">
            支持多套 Nacos 2.x/1.x 环境配置与默认环境路由，支持查看配置、历史版本及跨环境差异对比
          </p>
        </div>
        <div className="toolbar">
          <div className="search-box">
            <Search size={15} />
            <input
              value={keyword}
              onChange={(e) => setKeyword(e.target.value)}
              placeholder="搜索环境名、地址或命名空间..."
            />
          </div>
          <button className="btn btn-primary" onClick={() => setModalState({ mode: 'add' })}>
            <Plus size={15} />
            新增环境
          </button>
        </div>
      </div>

      {list.length === 0 ? (
        <div className="empty-state">
          <Layers size={36} color="#94a3b8" />
          <h3>{keyword ? '未找到匹配的 Nacos 环境' : '还没有配置任何 Nacos 环境'}</h3>
          <p>
            {keyword
              ? '请更换搜索关键字，或清空筛选条件查看全部环境。'
              : '添加一套 Nacos 地址（支持无鉴权或账号密码登录），即可让 AI 帮您搜索配置、查历史版本和对比环境差异。'}
          </p>
          {!keyword && (
            <button className="btn btn-primary" onClick={() => setModalState({ mode: 'add' })}>
              <Plus size={15} />
              新增第一个 Nacos 环境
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
                    {isDefault && (
                      <span className="badge badge-default">
                        <Star size={11} />
                        默认
                      </span>
                    )}
                    <span className={`badge ${c.maskSecrets ? 'badge-ok' : 'badge-err'}`}>
                      {c.maskSecrets ? <ShieldCheck size={11} /> : <ShieldOff size={11} />}
                      {c.maskSecrets ? '智能脱敏' : '原文返回'}
                    </span>
                  </div>
                </div>

                <div className="conn-meta">
                  <div className="mono">
                    {c.serverAddr}
                    {c.contextPath}
                  </div>
                  <div>
                    鉴权：{c.authMode === 'basic' ? `账号 (${c.username})` : '无鉴权'} · 默认命名空间：
                    <strong>{c.defaultNamespace || 'public'}</strong> · 默认分组：{c.defaultGroup}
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
