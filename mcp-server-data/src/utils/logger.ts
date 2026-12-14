export class PublicError extends Error {}

export function safeMessage(error: unknown): string {
  if (error instanceof PublicError) return error.message;
  switch ((error as NodeJS.ErrnoException)?.code) {
    case 'PUBLIC_KEY_RETRIEVAL_NOT_ALLOWED': return 'MySQL 认证需要配置 DB_SSL_CA 或可信的 DB_SERVER_PUBLIC_KEY';
    case 'ER_ACCESS_DENIED_ERROR':
    case 'ER_DBACCESS_DENIED_ERROR': return '数据库拒绝访问，请检查账号、密码和权限';
    case 'ER_BAD_DB_ERROR': return '目标数据库不存在';
    case 'ER_NO_SUCH_TABLE': return '表不存在';
    case 'ER_BAD_FIELD_ERROR': return '字段不存在，请检查表结构';
    case 'ER_PARSE_ERROR': return '请检查 MySQL 查询语法';
    case 'ER_QUERY_TIMEOUT':
    case 'PROTOCOL_SEQUENCE_TIMEOUT': return '查询超时';
    case 'ECONNREFUSED':
    case 'ENOTFOUND':
    case 'ETIMEDOUT':
    case 'ECONNRESET': return '无法连接数据库，请检查地址、端口及服务状态';
    default: return '数据库操作失败，请检查连接、查询和只读权限';
  }
}

export function log(message: string) {
  console.error('[mcp-server-data]', message);
}
