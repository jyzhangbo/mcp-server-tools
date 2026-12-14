import { z } from 'zod';
import type { Database } from '../database/interface.js';

export function listIndexes(db: Database) {
  return {
    name: 'list_indexes',
    description: '按索引和列序号列出索引及唯一性',
    inputSchema: { tableName: z.string().min(1).max(64).describe("当前库中的表名") },
    run: db.listIndexes.bind(db),
  };
}
