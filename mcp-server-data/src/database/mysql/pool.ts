import mysql, { type Pool, type PoolConnection } from 'mysql2/promise';
import { readFileSync } from 'node:fs';
import type { Config } from '../../config/index.js';
import { PublicError } from '../../utils/logger.js';

export function createPool(c: Config) {
  return mysql.createPool({
    serverPublicKey: c.DB_SERVER_PUBLIC_KEY ? readFileSync(c.DB_SERVER_PUBLIC_KEY) : undefined,
    ssl: c.DB_SSL_CA ? { ca: readFileSync(c.DB_SSL_CA), rejectUnauthorized: true, verifyIdentity: true } : undefined,
    host: c.DB_HOST, port: c.DB_PORT, database: c.DB_NAME,
    user: c.DB_USER, password: c.DB_PASSWORD,
    connectionLimit: c.DB_POOL_SIZE, connectTimeout: c.DB_CONNECT_TIMEOUT,
    multipleStatements: false, rowsAsArray: true, dateStrings: true,
    supportBigNumbers: true, bigNumberStrings: true, charset: 'utf8mb4',
  });
}

export async function readOnly<T>(pool: Pool, timeout: number, run: (c: PoolConnection) => Promise<T>) {
  const connection = await pool.getConnection();
  let timer: NodeJS.Timeout | undefined;
  async function transaction() {
    await connection.query('SET SESSION max_execution_time = ' + timeout);
    await connection.query('START TRANSACTION READ ONLY');
    const result = await run(connection);
    await connection.rollback();
    return result;
  }
  try {
    const result = await Promise.race([
      transaction(),
      new Promise<never>((_, reject) => {
        timer = setTimeout(() => reject(new PublicError('查询超时，连接已关闭')), timeout);
      }),
    ]);
    connection.release();
    return result;
  } catch (error) {
    // 丢弃事务状态不确定的连接，断开时 MySQL 会自动回滚。
    connection.destroy();
    throw error;
  } finally {
    clearTimeout(timer);
  }
}
