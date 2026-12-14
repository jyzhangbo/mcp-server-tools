import { z } from 'zod';
import type { Database } from '../database/interface.js';

export function explain(db: Database) {
  return {
    name: 'explain',
    description: '查看只读查询的 MySQL 执行计划',
    inputSchema: { sql: z.string().min(1).max(32768).describe("单条只读 SELECT，无需 EXPLAIN 前缀") },
    run: db.explain.bind(db),
  };
}
