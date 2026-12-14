import test from 'node:test';
import assert from 'node:assert/strict';
import { connect } from './client.mjs';
import { readSql } from '../dist/utils/sql-validator.js';
import { loadConfig } from '../dist/config/index.js';
import { readOnly } from '../dist/database/mysql/pool.js';
import { safeMessage } from '../dist/utils/logger.js';

test('配置优先级和范围', () => {
  const file = new URL('../.env.example', import.meta.url);
  assert.equal(loadConfig({ DB_NAME: 'override' }, file).DB_NAME, 'override');
  for (const env of [{DB_MAX_ROWS:'1001'}, {DB_PORT:'0'}, {DB_QUERY_TIMEOUT:'-1'}, {DB_TYPE:'pg'}]) {
    assert.throws(() => loadConfig(env, file), /检查数据库配置/);
  }
  assert.doesNotMatch(safeMessage(new Error('fake-password')), /fake-password/);
});

test('聚合、关联、子查询和行数上限', () => {
  for (const sql of [
    'WITH c AS (SELECT id FROM t) SELECT * FROM c',
    'SELECT a.id, COUNT(*) FROM db.a a JOIN b ON a.id=b.id GROUP BY a.id',
    'SELECT * FROM (SELECT * FROM t LIMIT 9) AS part',
    'SELECT DATE_SUB(CURDATE(), INTERVAL 7 DAY)',
  ]) assert.equal(readSql(sql + ';', 'db', 100), sql + ' LIMIT 101');
  assert.equal(readSql('SELECT 1 LIMIT 8, 9999','db',10),'SELECT 1 LIMIT 8, 11');
  assert.equal(readSql('SELECT 1 LIMIT 2 OFFSET 3','db',10),'SELECT 1 LIMIT 2 OFFSET 3');
  assert.equal(readSql('SELECT 1 UNION ALL SELECT 2 LIMIT 30','db',1),'SELECT 1 UNION ALL SELECT 2 LIMIT 2');
});

test('拒绝非只读、跨库、未知函数与不支持的语句', () => {
  for (const sql of [
    'UPDATE t SET x=2', 'DELETE FROM t', 'DROP TABLE t', 'INSERT INTO t VALUES (1)',
    'SELECT 1; SELECT 2', 'SELECT * FROM t FOR UPDATE','SELECT * FROM t FOR SHARE',
    'SELECT * FROM t LOCK IN SHARE MODE', 'SELECT * FROM other.t',
    'WITH c AS (SELECT * FROM other.t) SELECT * FROM c',
    'SELECT 1 UNION SELECT * FROM other.t', 'SELECT @v:=1',
    "SELECT 1 INTO OUTFILE 'example'", "SELECT LOAD_FILE('example')",
    'SELECT SLEEP(1)', 'SELECT my_func(1)', 'SELECT db.abs(1)', 'SELECT /* comment */ 1',
    'SELECT ('
  ]) assert.throws(() => readSql(sql, 'db', 100), /只读/, sql);
});

test('只读事务结束时归还连接，超时或失败时销毁', async () => {
  const events = [];
  const pool = { getConnection: async () => ({
    query: async sql => events.push(sql), rollback: async () => events.push('rollback'),
    release: () => events.push('release'), destroy: () => events.push('destroy'),
  }) };
  await readOnly(pool, 100, async () => events.push('execute'));
  assert.deepEqual(events, ['SET SESSION max_execution_time = 100','START TRANSACTION READ ONLY','execute','rollback','release']);
  await assert.rejects(readOnly(pool, 10, () => new Promise(() => {})), /超时/);
  assert.equal(events.at(-1), 'destroy');
  await assert.rejects(readOnly(pool, 100, async () => { throw new Error('failed'); }));
  assert.equal(events.at(-1), 'destroy');
});

test('stdio 初始化、工具发现、输入校验和中文错误', async t => {
  const client = await connect(t, { DB_NAME:'fixture', DB_PORT:'1', DB_HOST:'127.0.0.1',
    DB_USER:'reader', DB_PASSWORD:'fake-password', DB_CONNECT_TIMEOUT:'1000' });
  const { tools } = await client.listTools();
  assert.deepEqual(tools.map(x => x.name).sort(), ['describe_table','explain','list_indexes','list_tables','query','test_connection']);
  for (const [name, args, pattern] of [
    ['query',{sql:'DELETE FROM t'},/只读/], ['explain',{sql:'DROP TABLE t'},/只读/],
    ['query',{sql:'SELECT 1',limit:1001},/1000/], ['test_connection',{},/无法连接数据库/]
  ]) {
    const result = await client.callTool({name, arguments:args});
    assert.equal(result.isError, true);
    assert.match(result.content[0].text, pattern);
    assert.doesNotMatch(result.content[0].text, /fake-password|127\.0\.0\.1/);
  }
});
