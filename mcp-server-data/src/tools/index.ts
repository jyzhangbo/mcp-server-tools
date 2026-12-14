import type { McpServer } from '@modelcontextprotocol/sdk/server/mcp.js';
import type { Database, DataResult } from '../database/interface.js';
import { safeMessage } from '../utils/logger.js';
import { testConnection } from './test-connection.js';
import { listTables } from './list-tables.js';
import { describeTable } from './describe-table.js';
import { listIndexes } from './list-indexes.js';
import { query } from './query.js';
import { explain } from './explain.js';

async function respond(call: () => Promise<DataResult>) {
  try {
    const result = await call();
    return { content: [{ type: 'text' as const, text: JSON.stringify(result) }], structuredContent: { ...result } };
  } catch (error) {
    return { isError: true, content: [{ type: 'text' as const, text: safeMessage(error) }] };
  }
}

export function registerTools(server: McpServer, db: Database) {
  const annotations = { readOnlyHint: true, destructiveHint: false };
  {
    const { name, description, inputSchema, run } = testConnection(db);
    server.registerTool(name, { description, inputSchema, annotations },
      () => respond(() => run()));
  }
  {
    const { name, description, inputSchema, run } = listTables(db);
    server.registerTool(name, { description, inputSchema, annotations },
      ({ keyword }) => respond(() => run(keyword)));
  }
  {
    const { name, description, inputSchema, run } = describeTable(db);
    server.registerTool(name, { description, inputSchema, annotations },
      ({ tableName }) => respond(() => run(tableName)));
  }
  {
    const { name, description, inputSchema, run } = listIndexes(db);
    server.registerTool(name, { description, inputSchema, annotations },
      ({ tableName }) => respond(() => run(tableName)));
  }
  {
    const { name, description, inputSchema, run } = query(db);
    server.registerTool(name, { description, inputSchema, annotations },
      ({ sql, limit }) => respond(() => run(sql, limit)));
  }
  {
    const { name, description, inputSchema, run } = explain(db);
    server.registerTool(name, { description, inputSchema, annotations },
      ({ sql }) => respond(() => run(sql)));
  }
}
