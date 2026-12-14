import { McpServer } from '@modelcontextprotocol/sdk/server/mcp.js';
import type { Database } from './database/interface.js';
import { registerTools } from './tools/index.js';

export function createServer(db: Database) {
  const server = new McpServer({ name: 'mcp-server-data', version: '1.0.0' });
  registerTools(server, db);
  return server;
}
