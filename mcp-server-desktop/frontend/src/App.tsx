import { useCallback, useEffect, useState } from 'react';
import { Database, Plug, ScrollText } from 'lucide-react';
import { api, type AppConfigDTO, type ClientSnippet, type HTTPStatus, type LogEntry } from './api';
import { ConnectionsView } from './components/ConnectionsView';
import { McpSetupView } from './components/McpSetupView';
import { LogsView } from './components/LogsView';

type Tab = 'connections' | 'setup' | 'logs';

export function App() {
  const [tab, setTab] = useState<Tab>('connections');
  const [config, setConfig] = useState<AppConfigDTO | null>(null);
  const [status, setStatus] = useState<HTTPStatus>({ running: false, port: 18080, url: '', lastError: '' });
  const [snippets, setSnippets] = useState<ClientSnippet[]>([]);
  const [logs, setLogs] = useState<LogEntry[]>([]);
  const [toast, setToast] = useState<{ kind: 'ok' | 'err'; text: string } | null>(null);

  const showToast = useCallback((kind: 'ok' | 'err', text: string) => {
    setToast({ kind, text });
  }, []);

  useEffect(() => {
    if (!toast) return;
    const t = setTimeout(() => setToast(null), 3500);
    return () => clearTimeout(t);
  }, [toast]);

  const refreshAll = useCallback(async () => {
    try {
      const [cfg, st, sn, lg] = await Promise.all([
        api.getConfig(),
        api.getServerStatus(),
        api.getClientSnippets(),
        api.getLogs(),
      ]);
      setConfig(cfg);
      setStatus(st);
      setSnippets(sn);
      setLogs(lg);
    } catch (e) {
      showToast('err', String(e));
    }
  }, [showToast]);

  useEffect(() => {
    void refreshAll();
    const off = api.onLog((entry) => {
      setLogs((prev) => [entry, ...prev].slice(0, 200));
    });
    return off;
  }, [refreshAll]);

  return (
    <div className="layout">
      <aside className="sidebar">
        <div className="brand">
          <div className="brand-icon">
            <Database size={18} />
          </div>
          <div>
            <div className="brand-title">MCP DB Server</div>
            <div className="brand-sub">MySQL · StarRocks 只读</div>
          </div>
        </div>

        <nav className="nav">
          <button className={`nav-item ${tab === 'connections' ? 'active' : ''}`} onClick={() => setTab('connections')}>
            <Database size={16} />
            <span>连接管理</span>
            <span className="nav-badge">{config?.connections.length ?? 0}</span>
          </button>
          <button className={`nav-item ${tab === 'setup' ? 'active' : ''}`} onClick={() => setTab('setup')}>
            <Plug size={16} />
            <span>客户端接入</span>
          </button>
          <button className={`nav-item ${tab === 'logs' ? 'active' : ''}`} onClick={() => setTab('logs')}>
            <ScrollText size={16} />
            <span>调用日志</span>
            <span className="nav-badge">{logs.length}</span>
          </button>
        </nav>

        <div className="sidebar-status">
          <div className="status-row">
            <span className={`dot ${status.running ? 'on' : 'off'}`} />
            <span>{status.running ? 'HTTP MCP 运行中' : 'HTTP MCP 已停止'}</span>
          </div>
          <div className="status-addr">
            {status.running ? status.url : `端口 ${config?.httpServer.port ?? 18080}`}
          </div>
        </div>
      </aside>

      <main className="main">
        {tab === 'connections' && (
          <ConnectionsView
            config={config}
            onConfigChange={(next) => {
              setConfig(next);
              void api.getClientSnippets().then(setSnippets);
            }}
            onNotify={showToast}
          />
        )}
        {tab === 'setup' && (
          <McpSetupView
            config={config}
            status={status}
            snippets={snippets}
            onStatusChange={async (st) => {
              setStatus(st);
              const [cfg, sn] = await Promise.all([api.getConfig(), api.getClientSnippets()]);
              setConfig(cfg);
              setSnippets(sn);
            }}
            onNotify={showToast}
          />
        )}
        {tab === 'logs' && (
          <LogsView
            logs={logs}
            onClear={async () => {
              await api.clearLogs();
              setLogs([]);
              showToast('ok', '调用日志已清空');
            }}
          />
        )}
      </main>

      {toast && <div className={`toast ${toast.kind}`}>{toast.text}</div>}
    </div>
  );
}
