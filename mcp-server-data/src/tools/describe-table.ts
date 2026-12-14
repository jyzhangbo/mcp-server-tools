import { z } from 'zod';
import type { Database } from '../database/interface.js';

export function describeTable(db: Database) {
  return {
    name: 'describe_table',
    description: '查看字段类型、主键、默认值和注释',
    inputSchema: { tableName: z.string().min(1).max(64).describe("当前库中的表名或视图名") },
    run: db.describeTable.bind(db),
  };
}
