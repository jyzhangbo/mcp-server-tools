export type DBType = 'mysql' | 'starrocks';
export type TLSMode = 'disabled' | 'preferred' | 'required' | 'verify-ca';

export interface ConnectionDTO {
  name: string;
  type: DBType;
  host: string;
  port: number;
  database: string;
  username: string;
  hasPassword: boolean;
  tlsMode: TLSMode;
  sslCaPath: string;
  poolSize: number;
  connectTimeoutMs: number;
  queryTimeoutMs: number;
  maxRows: number;
  remark: string;
}

export interface ConnectionInput {
  originalName?: string;
  name: string;
  type: DBType;
  host: string;
  port: number;
  database: string;
  username: string;
  password: string;
  tlsMode: TLSMode;
  sslCaPath: string;
  poolSize: number;
  connectTimeoutMs: number;
  queryTimeoutMs: number;
  maxRows: number;
  remark: string;
  setAsDefault?: boolean;
}

export interface HTTPServerConfig {
  enabled: boolean;
  port: number;
}

export interface AppConfigDTO {
  configPath: string;
  httpServer: HTTPServerConfig;
  defaultConnection: string;
  defaultConnections: Record<string, string>;
  connections: ConnectionDTO[];
}

export interface HTTPStatus {
  running: boolean;
  port: number;
  url: string;
  lastError: string;
}

export interface DataResult {
  connection: string;
  fields: string[];
  rows: unknown[][];
  rowCount: number;
  elapsedMs: number;
  truncated: boolean;
}

export interface ClientSnippet {
  id: string;
  name: string;
  fileHint: string;
  format: string;
  supportsHttp: boolean;
  httpNote: string;
  httpConfig: string;
  stdioConfig: string;
}

export interface LogEntry {
  id: number;
  timestamp: string;
  connection: string;
  tool: string;
  elapsedMs: number;
  success: boolean;
  summary: string;
}

interface WailsApp {
  GetConfig(): Promise<AppConfigDTO>;
  SaveConnection(input: ConnectionInput): Promise<AppConfigDTO>;
  DeleteConnection(name: string): Promise<AppConfigDTO>;
  SetDefaultConnection(name: string): Promise<AppConfigDTO>;
  TestConnection(input: ConnectionInput): Promise<DataResult>;
  GetServerStatus(): Promise<HTTPStatus>;
  ToggleServer(enable: boolean): Promise<HTTPStatus>;
  UpdateHTTPPort(port: number): Promise<HTTPStatus>;
  GetClientSnippets(): Promise<ClientSnippet[]>;
  GetLogs(): Promise<LogEntry[]>;
  ClearLogs(): Promise<void>;
  QuitApp(): Promise<void>;
}

declare global {
  interface Window {
    go?: { main?: { App?: WailsApp } };
    runtime?: {
      EventsOn?: (event: string, cb: (data: unknown) => void) => () => void;
    };
  }
}

function getApp(): WailsApp {
  const app = window.go?.main?.App;
  if (!app) {
    throw new Error('Wails 运行时未就绪');
  }
  return app;
}

export const api = {
  getConfig: () => getApp().GetConfig(),
  saveConnection: (input: ConnectionInput) => getApp().SaveConnection(input),
  deleteConnection: (name: string) => getApp().DeleteConnection(name),
  setDefaultConnection: (name: string) => getApp().SetDefaultConnection(name),
  testConnection: (input: ConnectionInput) => getApp().TestConnection(input),
  getServerStatus: () => getApp().GetServerStatus(),
  toggleServer: (enable: boolean) => getApp().ToggleServer(enable),
  updateHttpPort: (port: number) => getApp().UpdateHTTPPort(port),
  getClientSnippets: () => getApp().GetClientSnippets(),
  getLogs: () => getApp().GetLogs(),
  clearLogs: () => getApp().ClearLogs(),
  onLog: (cb: (entry: LogEntry) => void): (() => void) => {
    const off = window.runtime?.EventsOn?.('mcp:log', (data) => cb(data as LogEntry));
    return off ?? (() => {});
  },
};
