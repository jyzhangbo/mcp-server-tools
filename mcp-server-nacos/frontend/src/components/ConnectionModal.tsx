import { useState } from 'react';
import { ChevronDown, ChevronRight, X, Zap } from 'lucide-react';
import { api, type AppConfigDTO, type AuthMode, type ConnectionDTO, type ConnectionInput } from '../api';

interface Props {
  mode: 'add' | 'edit' | 'copy';
  initial?: ConnectionDTO;
  onClose: () => void;
  onSaved: (cfg: AppConfigDTO, msg: string) => void;
  onNotify: (kind: 'ok' | 'err', text: string) => void;
}

export function ConnectionModal({ mode, initial, onClose, onSaved, onNotify }: Props) {
  const isEdit = mode === 'edit';
  const [name, setName] = useState(
    mode === 'copy' && initial ? `${initial.name}-copy` : initial?.name ?? ''
  );
  const [serverAddr, setServerAddr] = useState(initial?.serverAddr ?? 'http://127.0.0.1:8848');
  const [contextPath, setContextPath] = useState(initial?.contextPath ?? '/nacos');
  const [authMode, setAuthMode] = useState<AuthMode>(initial?.authMode ?? 'basic');
  const [username, setUsername] = useState(initial?.username ?? 'nacos');
  const [password, setPassword] = useState('');
  const [defaultNamespace, setDefaultNamespace] = useState(initial?.defaultNamespace ?? '');
  const [defaultGroup, setDefaultGroup] = useState(initial?.defaultGroup ?? 'DEFAULT_GROUP');
  const [maskSecrets, setMaskSecrets] = useState(initial?.maskSecrets ?? true);
  const [tlsSkipVerify, setTlsSkipVerify] = useState(initial?.tlsSkipVerify ?? false);
  const [timeoutMs, setTimeoutMs] = useState(String(initial?.timeoutMs ?? 10000));
  const [remark, setRemark] = useState(initial?.remark ?? '');
  const [showAdv, setShowAdv] = useState(false);
  const [busy, setBusy] = useState(false);

  const buildInput = (): ConnectionInput => ({
    originalName: isEdit ? initial?.name : undefined,
    name: name.trim(),
    serverAddr: serverAddr.trim(),
    contextPath: contextPath.trim() || '/nacos',
    authMode,
    username: username.trim(),
    password,
    defaultNamespace: defaultNamespace.trim(),
    defaultGroup: defaultGroup.trim() || 'DEFAULT_GROUP',
    maskSecrets,
    tlsSkipVerify,
    timeoutMs: Number(timeoutMs) || 10000,
    remark: remark.trim(),
  });

  const handleTest = async () => {
    setBusy(true);
    try {
      const res = await api.testConnection(buildInput());
      onNotify('ok', `测试成功 (${res.elapsedMs}ms) · 发现 ${res.namespaceCount} 个命名空间`);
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
      onSaved(next, isEdit ? `已更新环境「${name.trim()}」` : `已添加环境「${name.trim()}」`);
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
          <h3>{isEdit ? '编辑 Nacos 环境' : mode === 'copy' ? '复制 Nacos 环境' : '新增 Nacos 环境'}</h3>
          <button type="button" className="btn btn-sm" disabled={busy} onClick={onClose}>
            <X size={15} />
          </button>
        </div>

        <div className="modal-body">
          <div className="form-grid">
            <div className="field">
              <label>环境名称（MCP 调用标识）*</label>
              <input value={name} onChange={(e) => setName(e.target.value)} placeholder="如 dev / test / prod" />
            </div>
            <div className="field">
              <label>鉴权方式 *</label>
              <select value={authMode} onChange={(e) => setAuthMode(e.target.value as AuthMode)}>
                <option value="basic">账号密码登录（/v1/auth/login）</option>
                <option value="none">无鉴权（未开启认证）</option>
              </select>
            </div>
            <div className="field full">
              <label>Nacos 服务地址 *</label>
              <input
                value={serverAddr}
                onChange={(e) => setServerAddr(e.target.value)}
                placeholder="http://127.0.0.1:8848 或 https://nacos.company.com"
              />
            </div>

            {authMode === 'basic' && (
              <>
                <div className="field">
                  <label>用户名 *</label>
                  <input value={username} onChange={(e) => setUsername(e.target.value)} placeholder="nacos" />
                </div>
                <div className="field">
                  <label>密码 {isEdit ? '（留空保持不变）' : '*'}</label>
                  <input
                    type="password"
                    value={password}
                    onChange={(e) => setPassword(e.target.value)}
                    placeholder={isEdit ? '留空保持原密码（DPAPI 加密）' : '输入 Nacos 登录密码'}
                  />
                </div>
              </>
            )}

            <div className="field">
              <label>默认命名空间（留空为 public）</label>
              <input
                value={defaultNamespace}
                onChange={(e) => setDefaultNamespace(e.target.value)}
                placeholder="填命名空间 ID 或名称，如 dev / prod"
              />
            </div>
            <div className="field">
              <label>默认分组</label>
              <input value={defaultGroup} onChange={(e) => setDefaultGroup(e.target.value)} placeholder="DEFAULT_GROUP" />
            </div>

            <div className="field full">
              <label style={{ display: 'flex', alignItems: 'center', gap: 8, cursor: 'pointer', color: 'var(--text)' }}>
                <input
                  type="checkbox"
                  checked={maskSecrets}
                  onChange={(e) => setMaskSecrets(e.target.checked)}
                  style={{ width: 15, height: 15 }}
                />
                <span>开启敏感信息智能脱敏（自动遮蔽 password / secret / token / key 等字段值）</span>
              </label>
            </div>

            <div className="field full">
              <label>备注（可选）</label>
              <input value={remark} onChange={(e) => setRemark(e.target.value)} placeholder="如：测试环境配置中心" />
            </div>
          </div>

          <button type="button" className="advanced-toggle" onClick={() => setShowAdv((v) => !v)}>
            {showAdv ? <ChevronDown size={15} /> : <ChevronRight size={15} />}
            高级选项（Context Path、超时与自签 HTTPS）
          </button>

          {showAdv && (
            <div className="form-grid">
              <div className="field">
                <label>Context Path</label>
                <input value={contextPath} onChange={(e) => setContextPath(e.target.value)} placeholder="/nacos" />
              </div>
              <div className="field">
                <label>请求超时 (ms)</label>
                <input type="number" value={timeoutMs} onChange={(e) => setTimeoutMs(e.target.value)} />
              </div>
              <div className="field full">
                <label style={{ display: 'flex', alignItems: 'center', gap: 8, cursor: 'pointer', color: 'var(--text)' }}>
                  <input
                    type="checkbox"
                    checked={tlsSkipVerify}
                    onChange={(e) => setTlsSkipVerify(e.target.checked)}
                    style={{ width: 15, height: 15 }}
                  />
                  <span>跳过 HTTPS 证书校验（仅限内网自签名证书场景）</span>
                </label>
              </div>
            </div>
          )}
        </div>

        <div className="modal-footer">
          <button type="button" className="btn" disabled={busy} onClick={handleTest}>
            <Zap size={14} />
            测试连接
          </button>
          <div className="toolbar">
            <button type="button" className="btn" disabled={busy} onClick={onClose}>
              取消
            </button>
            <button type="button" className="btn btn-primary" disabled={busy} onClick={handleSave}>
              {busy ? '处理中...' : '保存环境'}
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}
