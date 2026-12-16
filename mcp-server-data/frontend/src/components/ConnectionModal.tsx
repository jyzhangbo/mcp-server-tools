import { useState } from 'react';
import { ChevronDown, ChevronRight, X, Zap } from 'lucide-react';
import { api, type AppConfigDTO, type ConnectionDTO, type ConnectionInput, type DBType, type TLSMode } from '../api';

interface Props {
  mode: 'add' | 'edit' | 'copy';
  initial?: ConnectionDTO;
  defaultType?: DBType;
  onClose: () => void;
  onSaved: (cfg: AppConfigDTO, savedType: DBType, msg: string) => void;
  onNotify: (kind: 'ok' | 'err', text: string) => void;
}

export function ConnectionModal({ mode, initial, defaultType, onClose, onSaved, onNotify }: Props) {
  const isEdit = mode === 'edit';
  const initType: DBType = initial?.type ?? defaultType ?? 'mysql';
  const [name, setName] = useState(
    mode === 'copy' && initial ? `${initial.name}-copy` : initial?.name ?? ''
  );
  const [type, setType] = useState<DBType>(initType);
  const [host, setHost] = useState(initial?.host ?? '127.0.0.1');
  const [port, setPort] = useState(String(initial?.port ?? (initType === 'starrocks' ? 9030 : 3306)));
  const [database, setDatabase] = useState(initial?.database ?? '');
  const [username, setUsername] = useState(initial?.username ?? 'mcp_readonly');
  const [password, setPassword] = useState('');
  const [remark, setRemark] = useState(initial?.remark ?? '');
  const [tlsMode, setTlsMode] = useState<TLSMode>(initial?.tlsMode ?? (initType === 'starrocks' ? 'disabled' : 'preferred'));
  const [sslCaPath, setSslCaPath] = useState(initial?.sslCaPath ?? '');
  const [poolSize, setPoolSize] = useState(String(initial?.poolSize ?? 5));
  const [connectTimeoutMs, setConnectTimeoutMs] = useState(String(initial?.connectTimeoutMs ?? 10000));
  const [queryTimeoutMs, setQueryTimeoutMs] = useState(String(initial?.queryTimeoutMs ?? 30000));
  const [maxRows, setMaxRows] = useState(String(initial?.maxRows ?? 1000));
  const [showAdv, setShowAdv] = useState(false);
  const [busy, setBusy] = useState(false);

  const handleTypeChange = (next: DBType) => {
    setType(next);
    if (next === 'starrocks' && port === '3306') {
      setPort('9030');
      if (tlsMode === 'preferred') setTlsMode('disabled');
    } else if (next === 'mysql' && port === '9030') {
      setPort('3306');
      if (tlsMode === 'disabled') setTlsMode('preferred');
    }
  };

  const buildInput = (): ConnectionInput => ({
    originalName: isEdit ? initial?.name : undefined,
    name: name.trim(),
    type,
    host: host.trim(),
    port: Number(port) || (type === 'starrocks' ? 9030 : 3306),
    database: database.trim(),
    username: username.trim(),
    password,
    tlsMode,
    sslCaPath: sslCaPath.trim(),
    poolSize: Number(poolSize) || 5,
    connectTimeoutMs: Number(connectTimeoutMs) || 10000,
    queryTimeoutMs: Number(queryTimeoutMs) || 30000,
    maxRows: Number(maxRows) || 1000,
    remark: remark.trim(),
  });

  const handleTest = async () => {
    setBusy(true);
    try {
      const res = await api.testConnection(buildInput());
      const version = res.rows?.[0]?.[1] ? String(res.rows[0][1]) : '连接成功';
      onNotify('ok', `测试成功 (${res.elapsedMs}ms) · ${version}`);
    } catch (e) {
      onNotify('err', `测试失败: ${String(e)}`);
    } finally {
      setBusy(false);
    }
  };

  const handleSave = async () => {
    setBusy(true);
    try {
      const next = await api.saveConnection(buildInput());
      onSaved(next, type, isEdit ? `已更新连接「${name.trim()}」` : `已添加连接「${name.trim()}」`);
    } catch (e) {
      onNotify('err', String(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="modal-backdrop">
      <div className="modal">
        <div className="modal-header">
          <h3>{isEdit ? '编辑数据库连接' : mode === 'copy' ? '复制数据库连接' : '新增数据库连接'}</h3>
          <button type="button" className="btn btn-sm" disabled={busy} onClick={onClose}>
            <X size={15} />
          </button>
        </div>

        <div className="modal-body">
          <div className="form-grid">
            <div className="field">
              <label>连接名称（MCP 调用标识）*</label>
              <input value={name} onChange={(e) => setName(e.target.value)} placeholder="如 prod-mysql / bi-starrocks" />
            </div>
            <div className="field">
              <label>数据库类型 *</label>
              <select value={type} onChange={(e) => handleTypeChange(e.target.value as DBType)}>
                <option value="mysql">MySQL 8.0+</option>
                <option value="starrocks">StarRocks</option>
              </select>
            </div>
            <div className="field">
              <label>主机地址 *</label>
              <input value={host} onChange={(e) => setHost(e.target.value)} placeholder="127.0.0.1" />
            </div>
            <div className="field">
              <label>端口 *</label>
              <input type="number" value={port} onChange={(e) => setPort(e.target.value)} />
            </div>
            <div className="field">
              <label>数据库名 *</label>
              <input value={database} onChange={(e) => setDatabase(e.target.value)} placeholder="sales" />
            </div>
            <div className="field">
              <label>只读账号 *</label>
              <input value={username} onChange={(e) => setUsername(e.target.value)} placeholder="mcp_readonly" />
            </div>
            <div className="field full">
              <label>密码 {isEdit ? '（留空保持原密码不变）' : '*'}</label>
              <input
                type="password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                placeholder={isEdit ? '留空保持原密码不变（DPAPI 本地加密存储）' : '输入只读账号密码'}
              />
            </div>
            <div className="field full">
              <label>备注（可选）</label>
              <input value={remark} onChange={(e) => setRemark(e.target.value)} placeholder="如：生产订单只读库 / 数仓分析库" />
            </div>
          </div>

          <button type="button" className="advanced-toggle" onClick={() => setShowAdv((v) => !v)}>
            {showAdv ? <ChevronDown size={15} /> : <ChevronRight size={15} />}
            高级选项（TLS、连接池、超时与行数上限）
          </button>

          {showAdv && (
            <div className="form-grid">
              <div className="field">
                <label>TLS 模式</label>
                <select value={tlsMode} onChange={(e) => setTlsMode(e.target.value as TLSMode)}>
                  <option value="disabled">disabled（禁用）</option>
                  <option value="preferred">preferred（优先）</option>
                  <option value="required">required（强制加密）</option>
                  <option value="verify-ca">verify-ca（校验 CA 证书）</option>
                </select>
              </div>
              <div className="field">
                <label>最大连接数 (1-50)</label>
                <input type="number" value={poolSize} onChange={(e) => setPoolSize(e.target.value)} />
              </div>
              {tlsMode === 'verify-ca' && (
                <div className="field full">
                  <label>CA 证书绝对路径 *</label>
                  <input value={sslCaPath} onChange={(e) => setSslCaPath(e.target.value)} placeholder="D:/certs/ca.pem" />
                </div>
              )}
              <div className="field">
                <label>连接超时 (ms)</label>
                <input type="number" value={connectTimeoutMs} onChange={(e) => setConnectTimeoutMs(e.target.value)} />
              </div>
              <div className="field">
                <label>查询超时 (ms)</label>
                <input type="number" value={queryTimeoutMs} onChange={(e) => setQueryTimeoutMs(e.target.value)} />
              </div>
              <div className="field">
                <label>单次最大返回行数 (1-1000)</label>
                <input type="number" value={maxRows} onChange={(e) => setMaxRows(e.target.value)} />
              </div>
            </div>
          )}
        </div>

        <div className="modal-footer">
          <button className="btn" disabled={busy} onClick={handleTest}>
            <Zap size={14} />
            测试连接
          </button>
          <div className="toolbar">
            <button type="button" className="btn" disabled={busy} onClick={onClose}>
              取消
            </button>
            <button className="btn btn-primary" disabled={busy} onClick={handleSave}>
              {busy ? '处理中...' : '保存连接'}
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}
