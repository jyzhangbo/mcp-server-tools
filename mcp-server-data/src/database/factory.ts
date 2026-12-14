import type { Config } from '../config/index.js';
import type { Database } from './interface.js';
import { MysqlAdapter } from './mysql/adapter.js';

export function createDatabase(config: Config): Database {
  switch (config.DB_TYPE) {
    case 'mysql': return new MysqlAdapter(config);
    default: throw new Error('不支持该数据库类型');
  }
}
