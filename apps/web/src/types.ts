export type NodeType =
  | "requirement"
  | "part"
  | "assembly"
  | "part_revision"
  | "feature"
  | "bom_item"
  | "design_decision"
  | "artifact"
  | "simulation_run"
  | "test_case"
  | "test_result"
  | "manufacturing_route"
  | "operation"
  | "inspection_plan"
  | "inspection_result"
  | "nonconformity"
  | "supplier"
  | "material"
  | "maintenance_log"
  | "risk"
  | "baseline";

export type CoverageState = "complete" | "attention" | "gap";

export interface TraceNode {
  id: string;
  nodeID?: string;
  type: NodeType;
  title: string;
  status: string;
  coverage: CoverageState;
  owner: string;
  updatedAt: string;
}

export interface RequirementRecord {
  id: string;
  title: string;
  statement: string;
  priority: "must" | "should" | "could" | "n/a";
  status: string;
  coverage: CoverageState;
  allocation: string[];
  verification: string[];
  evidence: string[];
  gaps: string[];
  owner: string;
  updatedAt: string;
}

export interface BomItem {
  itemNumber: string;
  partNumber: string;
  revision: string;
  title: string;
  quantity: number;
  unit: string;
  supplier: string;
  unitCost: number;
  coverage: CoverageState;
}

export interface ImportPreview {
  id: string;
  source: string;
  parser: string;
  status: "preview_ready" | "queued" | "running" | "completed" | "warning" | "committed" | "failed" | "cancelled";
  nodes: number;
  edges: number;
  warnings: number;
  createdAt: string;
  importPreviewID?: string;
  jobID?: string;
  detail?: string;
}

export interface ParserOption {
  id: string;
  label: string;
  accepts: string;
}

export interface ExportAction {
  id: string;
  label: string;
  format: string;
  endpoint: string;
  cli: string;
}

export interface ImpactItem {
  id: string;
  type: NodeType;
  title: string;
  score: number;
  reason: string;
}

export interface ActivityItem {
  id: string;
  label: string;
  detail: string;
  status: "ok" | "warn" | "fail";
}
