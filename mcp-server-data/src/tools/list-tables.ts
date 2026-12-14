import { z } from 'zod';
import type { Database } from '../database/interface.js';

export function listTables(db: Database) {
  return {
    name: 'list_tables',
    description: '列出当前库的表、视图和注释',
    inputSchema: { keyword: z.string().max(64).optional().describe("表名包含的关键词") },
    run: db.listTables.bind(db),
  };
}
