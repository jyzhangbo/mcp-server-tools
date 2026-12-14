import type { Config } from '../../config/index.js';
import type { Database, DataResult } from '../interface.js';
import { readSql } from '../../utils/sql-validator.js';
import { createPool, readOnly } from './pool.js';

export class MysqlAdapter implements Database {
  constructor(private readonly config: Config, private readonly pool = createPool(config)) {}

  private async run(sql: string, params: string[] = [], cap = this.config.DB_MAX_ROWS): Promise<DataResult> {
    const start = performance.now();
    return readOnly(this.pool, this.config.DB_QUERY_TIMEOUT, async connection => {
      const [data, fields] = await connection.execute(sql, params);
      const result = data as unknown as unknown[][];
      const rows = result.slice(0, cap);
      return {
        fields: fields.map(f => f.name), rows, rowCount: rows.length,
        elapsedMs: Math.round(performance.now() - start), truncated: result.length > cap,
      };
    });
  }

  testConnection() {
    return this.run('SELECT DATABASE() AS db, VERSION() AS version');
  }

  private metadata(sql: string, value: string) {
    return this.run(sql + ' LIMIT ' + (this.config.DB_MAX_ROWS + 1), [value]);
  }

  listTables(keyword = '') {
    return this.metadata(`SELECT TABLE_NAME, TABLE_TYPE, TABLE_COMMENT
      FROM information_schema.TABLES WHERE TABLE_SCHEMA = DATABASE()
      AND LOCATE(?, TABLE_NAME) > 0 ORDER BY TABLE_NAME`, keyword);
  }

  describeTable(tableName: string) {
    return this.metadata(`SELECT COLUMN_NAME, COLUMN_TYPE, IS_NULLABLE, COLUMN_DEFAULT,
      COLUMN_KEY, EXTRA, COLUMN_COMMENT FROM information_schema.COLUMNS
      WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? ORDER BY ORDINAL_POSITION`, tableName);
  }

  listIndexes(tableName: string) {
    return this.metadata(`SELECT INDEX_NAME, COLUMN_NAME, SEQ_IN_INDEX, NON_UNIQUE = 0 AS IS_UNIQUE,
      INDEX_TYPE FROM information_schema.STATISTICS WHERE TABLE_SCHEMA = DATABASE()
      AND TABLE_NAME = ? ORDER BY INDEX_NAME, SEQ_IN_INDEX`, tableName);
  }

  async query(sql: string, limit = 100) {
    const cap = Math.min(limit, this.config.DB_MAX_ROWS);
    return this.run(readSql(sql, this.config.DB_NAME, cap), [], cap);
  }

  async explain(sql: string) {
    return this.run('EXPLAIN ' + readSql(sql, this.config.DB_NAME));
  }

  close() { return this.pool.end(); }
}
