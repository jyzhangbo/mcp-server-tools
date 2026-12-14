import type { Database } from '../database/interface.js';

export function testConnection(db: Database) {
  return {
    name: 'test_connection',
    description: '测试连接并返回当前数据库名称和 MySQL 版本',
    inputSchema: {  },
    run: db.testConnection.bind(db),
  };
}
