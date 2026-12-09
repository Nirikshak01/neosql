export type SourceSummary = {
  name: string;
  engine: string;
  read_only: boolean;
};

export type ColumnMeta = {
  name: string;
  type: string;
  nullable: boolean;
  primary_key?: boolean;
  foreign_key?: string;
};

export type TableMeta = {
  name: string;
  columns: ColumnMeta[];
  primary_key?: string[];
  row_count: number;
};

export type SchemaInfo = {
  source: string;
  engine: string;
  tables: TableMeta[];
};

export type TableRowsResponse = {
  source: string;
  table: string;
  engine: string;
  read_only: boolean;
  has_primary_key: boolean;
  primary_key: string[];
  columns: ColumnMeta[];
  rows: Array<Array<string | number | boolean | null>>;
  page: number;
  limit: number;
  total_rows: number;
  total_pages: number;
};

export type ChildRef = {
  table: string;
  column: string;
  ref_column: string;
  row_count: number;
};

export type PinnedView = {
  id: string;
  title: string;
  source: string;
  prompt: string;
  code: string;
  updated_at: string;
};

export type ChartDataset = {
  title: string;
  source: string;
  columns: string[];
  rows: Array<Array<string | number | boolean | null>>;
  sql?: string;
};
