import { Trash2 } from 'lucide-react';
import type { LogEntry } from '../api';

interface Props {
  logs: LogEntry[];
  onClear: () => void;
}

export function LogsView({ logs, onClear }: Props) {
  return (
    <div>
      <div className="page-header">
        <div>
          <h1 className="page-title">HTTP MCP 调用日志</h1>
          <p className="page-desc">仅在内存中保留最近 200 条调用记录，退出即清空，绝不落盘或记录密码</p>
        </div>
        <button className="btn btn-sm" disabled={logs.length === 0} onClick={onClear}>
          <Trash2 size={13} />
          清空日志
        </button>
      </div>

      <div className="panel" style={{ padding: 0, overflow: 'hidden' }}>
        {logs.length === 0 ? (
          <div style={{ padding: 40, textAlign: 'center', color: 'var(--text-muted)', fontSize: 13 }}>
            暂无调用记录。当 AI 客户端通过本地 HTTP 调用工具时，这里会实时显示。
          </div>
        ) : (
          <table className="logs-table">
            <thead>
              <tr>
                <th style={{ width: 90 }}>时间</th>
                <th style={{ width: 130 }}>连接</th>
                <th style={{ width: 150 }}>工具</th>
                <th style={{ width: 80 }}>耗时</th>
                <th style={{ width: 76 }}>状态</th>
                <th>摘要</th>
              </tr>
            </thead>
            <tbody>
              {logs.map((item) => (
                <tr key={item.id}>
                  <td className="mono">{item.timestamp}</td>
                  <td className="mono">{item.connection || '-'}</td>
                  <td className="mono">{item.tool}</td>
                  <td className="mono">{item.elapsedMs}ms</td>
                  <td>
                    <span className={`badge ${item.success ? 'badge-ok' : 'badge-err'}`}>
                      {item.success ? '成功' : '失败'}
                    </span>
                  </td>
                  <td style={{ color: item.success ? 'var(--text-secondary)' : 'var(--danger)' }}>
                    {item.summary}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
    </div>
  );
}
