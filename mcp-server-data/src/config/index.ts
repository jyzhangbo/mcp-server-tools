import { readFileSync } from 'node:fs';
import { parseEnv } from 'node:util';
import { z } from 'zod';

const required = z.string().trim().min(1);
const positive = (fallback: number, max = 2147483647) =>
  z.coerce.number().int().positive().max(max).default(fallback);

const schema = z.object({
  DB_TYPE: z.literal('mysql').default('mysql'),
  DB_HOST: required.default('127.0.0.1'),
  DB_PORT: positive(3306, 65535),
  DB_USER: required,
  DB_PASSWORD: z.string().min(1),
  DB_NAME: required,
  DB_SERVER_PUBLIC_KEY: required.optional(),
  DB_SSL_CA: required.optional(),
  DB_POOL_SIZE: positive(5),
  DB_CONNECT_TIMEOUT: positive(10000),
  DB_QUERY_TIMEOUT: positive(30000),
  DB_MAX_ROWS: positive(1000, 1000),
});

export type Config = z.infer<typeof schema>;

export function loadConfig(env = process.env, file = new URL('../../.env', import.meta.url)): Config {
  let defaults = {};
  try {
    defaults = parseEnv(readFileSync(file, 'utf8'));
  } catch (error) {
    if ((error as NodeJS.ErrnoException).code !== 'ENOENT') throw new Error('无法读取 .env');
  }
  const result = schema.safeParse({ ...defaults, ...env });
  if (!result.success) {
    throw new Error('请检查数据库配置 ' + result.error.issues.map(i => i.path.join('.')).join('、'));
  }
  return result.data;
}
