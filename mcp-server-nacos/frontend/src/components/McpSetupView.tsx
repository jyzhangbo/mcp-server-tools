import { useEffect, useState } from 'react';
import { Check, Copy, Power, Server } from 'lucide-react';
import { api, type AppConfigDTO, type ClientSnippet, type HTTPStatus } from '../api';

interface Props {
  config: AppConfigDTO | null;
  status: HTTPStatus;
  snippets: ClientSnippet[];
  onStatusChange: (status: HTTPStatus) => Promise<void>;
  onNotify: (kind: 'ok' | 'err', text: string) => void;
}

export function McpSetupView({ config, status, snippets, onStatusChange, onNotify }: Props) {
  const [portInput, setPortInput] = useState(String(config?.httpServer.port ?? 18081));
  const [selectedClient, setSelectedClient] = useState('cursor');
  const [mode, setMode] = useState<'http' | 'stdio'>('http');
  const [copied, setCopied] = useState(false);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (config?.httpServer.port) {
      setPortInput(String(config.httpServer.port));
    }
  }, [config?.httpServer.port]);

  const current = snippets.find((s) => s.id === selectedClient) ?? snippets[0];
  const codeText = current
    ? mode === 'http' && current.supportsHttp
      ? current.httpConfig
      : current.stdioConfig
    : '';

  const copyText = async (text: string, label: string) => {
    try {
      await navigator.clipboard.writeText(text);
      setCopied(true);
      onNotify('ok', `已复制${label}`);
      setTimeout(() => setCopied(false), 1800);
    } catch {
      onNotify('err', '复制失败，请手动选中复制');
    }
  };

  const handleToggle = async () => {
    setBusy(true);
    try {
      const st = await api.toggleServer(!status.running);
      await onStatusChange(st);
      onNotify('ok', st.running ? `HTTP MCP 服务已启动 (${st.url})` : 'HTTP MCP 服务已停止');
    } catch (e) {
      onNotify('err', String(e));
      const latest = await api.getServerStatus().catch(() => null);
      if (latest) await onStatusChange(latest);
    } finally {
      setBusy(false);
    }
  };

  const handleSavePort = async () => {
    const p = Number(portInput);
    if (!Number.isInteger(p) || p < 1 || p > 65535) {
      onNotify('err', '端口必须是 1 到 65535 之间的整数');
      return;
    }
    setBusy(true);
    try {
      const st = await api.updateHttpPort(p);
      await onStatusChange(st);
      onNotify('ok', `端口已更新为 ${p}`);
    } catch (e) {
      onNotify('err', String(e));
      const latest = await api.getServerStatus().catch(() => null);
      if (latest) await onStatusChange(latest);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div>
      <div className="page-header">
        <div>
          <h1 className="page-title">MCP 服务与客户端接入</h1>
          <p className="page-desc">
            推荐使用本地 HTTP 常驻模式，在界面修改连接或默认环境后立即生效，无需重启 AI 客户端
          </p>
        </div>
      </div>

      <div className="panel">
        <div className="panel-title">
          <Server size={16} />
          <span>本地 Streamable HTTP 服务（仅监听 127.0.0.1）</span>
          <span className={`badge ${status.running ? 'badge-ok' : 'badge-err'}`} style={{ marginLeft: 'auto' }}>
            {status.running ? '运行中' : '已停止'}
          </span>
        </div>

        <div className="toolbar" style={{ flexWrap: 'wrap', justifyContent: 'space-between' }}>
          <div className="toolbar">
            <span style={{ fontSize: 13, color: 'var(--text-secondary)' }}>监听端口：</span>
            <input
              type="number"
              value={portInput}
              onChange={(e) => setPortInput(e.target.value)}
              style={{
                width: 100,
                padding: '7px 10px',
                border: '1px solid var(--border)',
                borderRadius: 8,
                fontSize: 13,
              }}
            />
            <button className="btn btn-sm" disabled={busy} onClick={handleSavePort}>
              保存端口
            </button>
            {status.running && (
              <button className="btn btn-sm" onClick={() => copyText(status.url, ' MCP 地址')}>
                <Copy size={13} />
                {status.url}
              </button>
            )}
          </div>

          <button className={`btn ${status.running ? 'btn-danger' : 'btn-primary'}`} disabled={busy} onClick={handleToggle}>
            <Power size={14} />
            {status.running ? '停止服务' : '启动服务'}
          </button>
        </div>

        {status.lastError && <div className="note-box">错误：{status.lastError}</div>}
        {config?.configPath && (
          <div style={{ marginTop: 10, fontSize: 12, color: 'var(--text-muted)' }}>
            配置文件路径：<span className="mono">{config.configPath}</span>（发给同事时仅需分享 .exe，配置互不干扰）
          </div>
        )}
      </div>

      <div className="panel">
        <div className="toolbar" style={{ justifyContent: 'space-between', marginBottom: 10 }}>
          <div className="panel-title" style={{ margin: 0 }}>
            一键复制客户端配置
          </div>
          <div className="seg">
            <button className={mode === 'http' ? 'active' : ''} onClick={() => setMode('http')}>
              HTTP 模式（推荐）
            </button>
            <button className={mode === 'stdio' ? 'active' : ''} onClick={() => setMode('stdio')}>
              stdio 模式（--mcp）
            </button>
          </div>
        </div>

        <div className="tabs">
          {snippets.map((s) => (
            <button
              key={s.id}
              className={`tab-btn ${selectedClient === s.id ? 'active' : ''}`}
              onClick={() => setSelectedClient(s.id)}
            >
              {s.name}
            </button>
          ))}
        </div>

        {current && (
          <div>
            <div className="toolbar" style={{ justifyContent: 'space-between' }}>
              <span style={{ fontSize: 12.5, color: 'var(--text-secondary)' }}>
                配置文件：<span className="mono">{current.fileHint}</span>
              </span>
              <button className="btn btn-sm btn-primary" onClick={() => copyText(codeText, `${current.name} 配置`)}>
                {copied ? <Check size={13} /> : <Copy size={13} />}
                {copied ? '已复制' : '复制配置'}
              </button>
            </div>

            {mode === 'http' && !current.supportsHttp && current.httpNote && (
              <div className="note-box">{current.httpNote}</div>
            )}

            <pre className="code-block">{codeText}</pre>
          </div>
        )}
      </div>
    </div>
  );
}
