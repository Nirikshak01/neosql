// Shared bridge between custom OpenUI components and the Ember React shell.
export type PendingEditEvent = {
  source: string;
  table: string;
  primaryKey: string;
  changes: Array<{
    op: "insert" | "update" | "delete";
    target: string;
    keys?: Record<string, unknown>;
    values?: Record<string, unknown>;
    rowIndex: number;
  }>;
};

export const emberBridge = {
  onPendingEdits: null as ((ev: PendingEditEvent) => void) | null,
  onApplyChange: null as ((changeId: string) => Promise<void>) | null,
  onCancelChange: null as ((changeId: string) => void) | null,
};
