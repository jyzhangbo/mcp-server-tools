export interface DataResult {
  fields: string[];
  rows: unknown[][];
  rowCount: number;
  elapsedMs: number;
  truncated: boolean;
}

export interface Database {
  testConnection(): Promise<DataResult>;
  listTables(keyword?: string): Promise<DataResult>;
  describeTable(tableName: string): Promise<DataResult>;
  listIndexes(tableName: string): Promise<DataResult>;
  query(sql: string, limit?: number): Promise<DataResult>;
  explain(sql: string): Promise<DataResult>;
  close(): Promise<void>;
}
