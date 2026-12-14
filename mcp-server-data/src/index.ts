import { StdioServerTransport } from '@modelcontextprotocol/sdk/server/stdio.js';
import { loadConfig } from './config/index.js';
import { createDatabase } from './database/factory.js';
import { createServer } from './server.js';
import { log } from './utils/logger.js';

async function main() {
  const config = loadConfig();
  const db = createDatabase(config);
  const server = createServer(db);
  const transport = new StdioServerTransport();
  let closing: Promise<void> | undefined;
  function shutdown() {
    closing ??= Promise.resolve().then(async () => {
      await server.close();
      await db.close();
      process.stdin.pause();
    }).catch(() => { log('关闭服务失败'); process.exitCode = 1; });
  }
  process.once('SIGINT', shutdown);
  process.once('SIGTERM', shutdown);
  process.stdin.once('end', shutdown);
  await server.connect(transport);
}

main().catch(error => {
  log(error instanceof Error && /^(请检查数据库配置|无法读取)/.test(error.message)
    ? error.message : '服务启动失败');
  process.exitCode = 1;
});
