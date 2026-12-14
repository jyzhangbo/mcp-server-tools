import test from 'node:test';
import assert from 'node:assert/strict';
import { spawn, execFileSync } from 'node:child_process';
import { mkdtempSync, writeFileSync, rmSync } from 'node:fs';
import { randomBytes } from 'node:crypto';
import { resolve, dirname } from 'node:path';
import { once } from 'node:events';
import { createServer } from 'node:net';
import { connect } from './client.mjs';

test('独立 MySQL 8 实例 + stdio 六个工具', { timeout: 90000 }, async t => {
  const mysqld = process.env.MYSQLD || 'mysqld';
  const base = resolve('node_modules');
  const dir = mkdtempSync(resolve(base, 'mysql-test-'));
  const init = resolve(dir, 'init.sql');
  const args = ['--no-defaults', '--datadir=' + resolve(dir, 'data'), '--console'];
  const password = randomBytes(24).toString('hex');
  let child;
  t.after(async () => {
    if (child && child.exitCode === null && !child.signalCode) {
      const exit = once(child, 'exit');
      child.kill();
      await exit;
    }
    if (dirname(dir) === base) rmSync(dir, { recursive: true, force: true, maxRetries: 5 });
  });
  execFileSync(mysqld, [...args, '--initialize-insecure'], { windowsHide: true, timeout: 50000 });
  writeFileSync(init, `ALTER USER 'root'@'localhost' ACCOUNT LOCK;
CREATE DATABASE fixture;
CREATE TABLE fixture.orders (id INT PRIMARY KEY, amount INT, KEY idx_amount(amount)) COMMENT 'Orders';
INSERT INTO fixture.orders VALUES (1,20),(2,30),(3,40);
CREATE VIEW fixture.totals AS SELECT SUM(amount) AS total FROM fixture.orders;
CREATE USER 'reader'@'127.0.0.1' IDENTIFIED BY '${password}';
GRANT SELECT ON fixture.* TO 'reader'@'127.0.0.1';
`);
  const socket = createServer().listen(0, '127.0.0.1');
  await once(socket, 'listening');
  const port = String(socket.address().port);
  socket.close();
  child = spawn(mysqld, [...args, ...(process.platform === 'win32' ? ['--no-monitor'] : []),
    '--mysqlx=OFF', '--bind-address=127.0.0.1',
    '--skip-name-resolve', '--port=' + port, '--init-file=' + init], { windowsHide: true });
  await new Promise((done, fail) => {
    child.once('exit', () => fail(new Error('临时 MySQL 启动失败')));
    child.stderr.on('data', data => {
      if (data.toString().includes('ready for connections')) done();
    });
  });
  const client = await connect(t, { DB_HOST:'127.0.0.1', DB_USER:'reader', DB_NAME:'fixture',
    DB_SERVER_PUBLIC_KEY:resolve(dir, 'data/public_key.pem'),
    DB_PORT:port, DB_PASSWORD:password, DB_MAX_ROWS:'1000', DB_POOL_SIZE:'1' });
  async function call(name, args = {}) {
    const res = await client.callTool({ name, arguments: args });
    assert.ok(!res.isError, res.content[0].text);
    return res.structuredContent;
  }
  assert.equal((await call('test_connection')).rows[0][0], 'fixture');
  assert.equal((await call('list_tables')).rowCount, 2);
  assert.equal((await call('list_tables',{keyword:'ord'})).rows[0][2], 'Orders');
  assert.equal((await call('describe_table',{tableName:'orders'})).rowCount, 2);
  assert.equal((await call('list_indexes',{tableName:'orders'})).rowCount, 2);
  const data = await call('query', {sql:'SELECT id FROM orders ORDER BY id LIMIT 100 OFFSET 1',limit:1});
  assert.deepEqual(data.rows, [[2]]);
  assert.equal(data.truncated, true);
  assert.equal((await call('query',{sql:'WITH a AS (SELECT * FROM orders) SELECT SUM(amount) FROM a'})).rows[0][0], '90');
  assert.ok((await call('explain',{sql:'SELECT * FROM orders WHERE id=1'})).rowCount);
});
