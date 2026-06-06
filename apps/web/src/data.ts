import type {
  ActivityItem,
  BomItem,
  ExportAction,
  ImpactItem,
  ImportPreview,
  ParserOption,
  RequirementRecord,
  TraceNode
} from "./types";

export const initialNodes: TraceNode[] = [
  {
    id: "REQ-LOAD-001",
    type: "requirement",
    title: "Bracket withstands 500 N axial load",
    status: "approved",
    coverage: "complete",
    owner: "Design",
    updatedAt: "2026-06-02"
  },
  {
    id: "REQ-CLEAR-014",
    type: "requirement",
    title: "Maintain sensor cable clearance",
    status: "reviewed",
    coverage: "attention",
    owner: "Systems",
    updatedAt: "2026-06-01"
  },
  {
    id: "REQ-QC-021",
    type: "requirement",
    title: "Load-critical features have CMM evidence",
    status: "approved",
    coverage: "gap",
    owner: "Quality",
    updatedAt: "2026-05-31"
  },
  {
    id: "ASM-001-A",
    type: "assembly",
    title: "Drone sensor mount assembly",
    status: "review",
    coverage: "attention",
    owner: "Mechanical",
    updatedAt: "2026-06-02"
  },
  {
    id: "PRT-0008-B",
    type: "part_revision",
    title: "Sensor bracket revision B",
    status: "released",
    coverage: "attention",
    owner: "Mechanical",
    updatedAt: "2026-06-01"
  },
  {
    id: "FEAT-HOLE-01",
    type: "feature",
    title: "M4 mounting hole pattern",
    status: "released",
    coverage: "complete",
    owner: "Mechanical",
    updatedAt: "2026-05-29"
  },
  {
    id: "SIM-0017",
    type: "simulation_run",
    title: "CalculiX static load run",
    status: "accepted",
    coverage: "complete",
    owner: "Analysis",
    updatedAt: "2026-05-28"
  },
  {
    id: "ROUTE-008-B",
    type: "manufacturing_route",
    title: "CNC route for bracket revision B",
    status: "review",
    coverage: "gap",
    owner: "Manufacturing",
    updatedAt: "2026-05-29"
  },
  {
    id: "INS-0031",
    type: "inspection_result",
    title: "Width feature CMM result",
    status: "fail",
    coverage: "attention",
    owner: "Quality",
    updatedAt: "2026-05-30"
  },
  {
    id: "NC-0004",
    type: "nonconformity",
    title: "Width feature out of tolerance",
    status: "open",
    coverage: "attention",
    owner: "Quality",
    updatedAt: "2026-05-30"
  }
];

export const requirements: RequirementRecord[] = [
  {
    id: "REQ-LOAD-001",
    title: "Axial load capacity",
    statement: "The bracket shall withstand 500 N axial load without permanent deformation.",
    priority: "must",
    status: "approved",
    coverage: "complete",
    allocation: ["PRT-0008-B", "FEAT-HOLE-01"],
    verification: ["SIM-0017", "INSP-LOAD-01"],
    evidence: ["ART-FEA-017", "INS-0030"],
    gaps: [],
    owner: "Design",
    updatedAt: "2026-06-02"
  },
  {
    id: "REQ-CLEAR-014",
    title: "Assembly clearance",
    statement: "The mount shall maintain clearance to the sensor cable harness.",
    priority: "should",
    status: "reviewed",
    coverage: "attention",
    allocation: ["ASM-001-A", "PRT-0008-B"],
    verification: ["INSP-CLEAR-02"],
    evidence: ["INS-0031"],
    gaps: ["linked evidence has failed result"],
    owner: "Systems",
    updatedAt: "2026-06-01"
  },
  {
    id: "REQ-QC-021",
    title: "Inspection coverage",
    statement: "Load-critical bracket features shall have CMM inspection evidence.",
    priority: "must",
    status: "approved",
    coverage: "gap",
    allocation: ["FEAT-HOLE-01"],
    verification: ["INSP-LOAD-01"],
    evidence: [],
    gaps: ["accepted inspection result missing"],
    owner: "Quality",
    updatedAt: "2026-05-31"
  }
];

export const bomItems: BomItem[] = [
  {
    itemNumber: "10",
    partNumber: "ASM-001",
    revision: "A",
    title: "Drone sensor mount assembly",
    quantity: 1,
    unit: "each",
    supplier: "Internal",
    unitCost: 0,
    coverage: "attention"
  },
  {
    itemNumber: "20",
    partNumber: "PRT-0008",
    revision: "B",
    title: "Sensor bracket",
    quantity: 2,
    unit: "each",
    supplier: "OpenMachine",
    unitCost: 18.5,
    coverage: "attention"
  },
  {
    itemNumber: "30",
    partNumber: "PRT-0012",
    revision: "A",
    title: "M4 socket head bolt",
    quantity: 8,
    unit: "each",
    supplier: "FastenerCo",
    unitCost: 0.18,
    coverage: "complete"
  },
  {
    itemNumber: "40",
    partNumber: "PRT-0015",
    revision: "A",
    title: "Vibration isolator",
    quantity: 4,
    unit: "each",
    supplier: "MotionParts",
    unitCost: 1.9,
    coverage: "complete"
  }
];

export const parserOptions: ParserOption[] = [
  { id: "csv_bom", label: "CSV BOM", accepts: ".csv, .tsv" },
  { id: "inspection_csv", label: "Inspection CSV", accepts: ".csv, .tsv" },
  { id: "kicad_bom_csv", label: "KiCad BOM CSV", accepts: ".csv" },
  { id: "step_metadata", label: "STEP metadata", accepts: ".step, .stp" },
  { id: "freecad_metadata", label: "FreeCAD metadata", accepts: ".FCStd, .xml" }
];

export const importPreviews: ImportPreview[] = [
  {
    id: "IMP-1007",
    source: "bom.csv",
    parser: "CSV BOM",
    status: "preview_ready",
    nodes: 5,
    edges: 4,
    warnings: 1,
    createdAt: "2026-06-03"
  },
  {
    id: "IMP-1008",
    source: "kicad_bom.csv",
    parser: "KiCad BOM CSV",
    status: "warning",
    nodes: 8,
    edges: 8,
    warnings: 3,
    createdAt: "2026-06-03"
  },
  {
    id: "IMP-1009",
    source: "bracket.step",
    parser: "STEP metadata",
    status: "preview_ready",
    nodes: 3,
    edges: 2,
    warnings: 0,
    createdAt: "2026-06-03"
  }
];

export const exportActions: ExportAction[] = [
  {
    id: "traceability",
    label: "Traceability matrix",
    format: "CSV",
    endpoint: "/api/v1/projects/{project_id}/exports/traceability?format=csv",
    cli: "openedt export-traceability --project-id UUID --format csv --output traceability.csv"
  },
  {
    id: "impact",
    label: "Impact report",
    format: "Markdown",
    endpoint: "/api/v1/projects/{project_id}/exports/impact?start_node_id={node_id}&format=markdown",
    cli: "openedt export-impact --project-id UUID --start-node-id UUID --format markdown --output impact.md"
  },
  {
    id: "graph",
    label: "Graph package",
    format: "JSONL",
    endpoint: "/api/v1/projects/{project_id}/exports/graph?format=jsonl",
    cli: "openedt export-graph --project-id UUID --format jsonl --output graph.jsonl"
  },
  {
    id: "artifacts",
    label: "Artifact manifest",
    format: "JSON",
    endpoint: "/api/v1/projects/{project_id}/exports/artifacts",
    cli: "openedt export-artifacts --project-id UUID --output artifact-manifest.json"
  },
  {
    id: "baselines",
    label: "Baseline manifest",
    format: "JSON",
    endpoint: "/api/v1/projects/{project_id}/exports/baselines",
    cli: "openedt export-baselines --project-id UUID --output baseline-manifest.json"
  }
];

export const impactItems: ImpactItem[] = [
  {
    id: "PRT-0008-B",
    type: "part_revision",
    title: "Sensor bracket revision B",
    score: 14,
    reason: "Released part revision linked directly to the changed requirement."
  },
  {
    id: "SIM-0017",
    type: "simulation_run",
    title: "CalculiX static load run",
    score: 11,
    reason: "Accepted verification evidence must be rerun for the new load case."
  },
  {
    id: "ROUTE-008-B",
    type: "manufacturing_route",
    title: "CNC route for bracket revision B",
    score: 8,
    reason: "Route may change if material or rib thickness changes."
  },
  {
    id: "INS-0031",
    type: "inspection_result",
    title: "Width feature CMM result",
    score: 8,
    reason: "Failed inspection remains connected to the affected part revision."
  }
];

export const activity: ActivityItem[] = [
  { id: "a1", label: "CSV BOM parsed", detail: "5 nodes, 4 contains links", status: "ok" },
  { id: "a2", label: "KiCad import warnings", detail: "2 rows missing MPN, 1 DNP skipped", status: "warn" },
  { id: "a3", label: "Baseline locked", detail: "Prototype review snapshot", status: "ok" },
  { id: "a4", label: "Open nonconformity", detail: "WIDTH-03 is out of tolerance", status: "fail" }
];
