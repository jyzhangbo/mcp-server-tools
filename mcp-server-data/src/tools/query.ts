import { z } from 'zod';
import type { Database } from '../database/interface.js';

export function query(db: Database) {
  return {
    name: 'query',
    description: '执行当前库的只读 SELECT，默认返回最多 100 行',
    inputSchema: { sql: z.string().min(1).max(32768).describe("单条只读 SELECT，可含 WITH"),
    limit: z.number().int().min(1).max(1000).optional().describe("最多返回行数，受服务配置限制") },
    run: db.query.bind(db),
  };
}
