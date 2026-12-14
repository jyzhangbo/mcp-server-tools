import parserModule from 'node-sql-parser';
import { PublicError } from './logger.js';

const parser = new parserModule.Parser();
const functions = new Set(`
  COUNT AVG SUM MIN MAX GROUP_CONCAT STDDEV VARIANCE JSON_ARRAYAGG JSON_OBJECTAGG
  ABS CEIL CEILING FLOOR ROUND MOD POWER SQRT TRUNCATE GREATEST LEAST
  IF IFNULL NULLIF COALESCE CAST CONVERT CONCAT CONCAT_WS LENGTH CHAR_LENGTH
  LOWER UPPER TRIM LTRIM RTRIM SUBSTRING SUBSTR LEFT RIGHT REPLACE LOCATE
  DATE TIME DATE_FORMAT DATE_ADD DATE_SUB TIMESTAMPDIFF TIMESTAMPADD DATEDIFF
  NOW CURDATE CURTIME CURRENT_DATE CURRENT_TIMESTAMP YEAR MONTH DAY DAYOFMONTH
  DAYOFWEEK WEEK QUARTER HOUR MINUTE SECOND LAST_DAY FROM_UNIXTIME UNIX_TIMESTAMP
  JSON_EXTRACT JSON_UNQUOTE JSON_LENGTH JSON_CONTAINS ROW_NUMBER RANK DENSE_RANK
  LAG LEAD FIRST_VALUE LAST_VALUE DATABASE VERSION
`.trim().split(/\s+/));

function reject(): never {
  throw new PublicError('仅支持当前库的单条只读 SELECT，请检查语法、函数、注释及锁定子句');
}

function inspect(value: unknown, database: string): void {
  if (!value || typeof value !== 'object') return;
  const node = value as Record<string, unknown>;
  if (node.db != null && node.db !== database) reject();
  if (node.locking_read || node.options || node.type === 'var' || node.type === 'assign') reject();
  if (node.into && Object.values(node.into).some(v => v != null)) reject();
  if (['function', 'aggr_func', 'window_func'].includes(String(node.type))) {
    const name = node.name as string | { schema?: unknown; name: { value: string; type: string }[] };
    if (typeof name !== 'string' &&
      (name.schema || name.name.length !== 1 || name.name[0].type !== 'default')) reject();
    const fn = typeof name === 'string' ? name : name.name[0].value;
    if (!functions.has(fn.toUpperCase())) reject();
  }
  for (const child of Object.values(node)) inspect(child, database);
}

// 保留原始字面量和别名，仅调整最外层 LIMIT，多取一行判断是否截断。
export function readSql(input: string, database: string, cap?: number): string {
  const sql = input.trim().replace(/;$/, '').trimEnd();
  if (!sql || sql.length > 32768 || /\/\*|--|#|@|:=|\\|\0/.test(sql)) reject();
  try {
    const ast = parser.astify(sql, { database: 'MySQL' });
    if (Array.isArray(ast) || ast.type !== 'select') reject();
    inspect(ast, database);
    if (cap === undefined) return sql;
    if (!Number.isSafeInteger(cap) || cap < 1 || cap > 1000) reject();
    let last = ast;
    while (last._next) last = last._next;
    if (!last.limit && !ast._limit) return sql + ' LIMIT ' + (cap + 1);
    const match = /\blimit\s+(?:(\d+)\s*,\s*)?(\d+)(\s+offset\s+\d+)?$/i.exec(sql);
    if (!match) reject();
    return sql.slice(0, match.index) + 'LIMIT ' + (match[1] ? match[1] + ', ' : '') +
      Math.min(Number(match[2]), cap + 1) + (match[3] ?? '');
  } catch {
    reject();
  }
}
