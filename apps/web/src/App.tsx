import { Dispatch, FormEvent, SetStateAction, useEffect, useMemo, useRef, useState } from "react";
import {
  AlertTriangle,
  Boxes,
  CheckCircle2,
  ClipboardCheck,
  Download,
  Factory,
  FileJson,
  FileSearch,
  GitCompareArrows,
  GitBranch,
  LayoutDashboard,
  ListChecks,
  LockKeyhole,
  LogIn,
  LogOut,
  Plus,
  RefreshCw,
  Search,
  ShieldCheck,
  TestTubeDiagonal,
  Trash2,
  Upload,
  UserRound
} from "lucide-react";
import {
  activity,
  bomItems,
  exportActions,
  impactItems,
  importPreviews,
  initialNodes,
  parserOptions,
  requirements
} from "./data";
import { buildCSVBOMImportManifest } from "./csvBomImport";
import { getOpenEDTAccessToken, OpenEDTAuthState, useOpenEDTAuth } from "./auth";
import type { CoverageState, ExportAction, ImportPreview, NodeType, RequirementRecord, TraceNode } from "./types";

const navItems = [
  { id: "dashboard", label: "Dashboard", title: "Modular Drone Sensor Mount", subtitle: "Prototype review digital thread", icon: LayoutDashboard },
  { id: "requirements", label: "Requirements", title: "Requirements", subtitle: "Coverage and linked evidence", icon: ListChecks },
  { id: "structure", label: "Product Structure", title: "Product Structure", subtitle: "BOM, CAD imports, and previews", icon: Boxes },
  { id: "evidence", label: "Evidence", title: "Evidence", subtitle: "Simulation, test, and artifact records", icon: TestTubeDiagonal },
  { id: "manufacturing", label: "Manufacturing", title: "Manufacturing", subtitle: "Routes, operations, and inspection plans", icon: Factory },
  { id: "quality", label: "Quality", title: "Quality", subtitle: "Inspection failures and nonconformities", icon: ShieldCheck },
  { id: "impact", label: "Change Impact", title: "Change Impact", subtitle: "Bounded graph traversal", icon: GitBranch },
  { id: "baselines", label: "Baselines", title: "Baselines", subtitle: "Immutable review snapshots", icon: LockKeyhole },
  { id: "exports", label: "Exports", title: "Exports", subtitle: "Portable project data packages", icon: Download },
  { id: "search", label: "Search", title: "Search", subtitle: "Project graph lookup", icon: Search }
] as const;

type NavID = (typeof navItems)[number]["id"];

const nodeTypes: NodeType[] = [
  "requirement",
  "part",
  "assembly",
  "part_revision",
  "feature",
  "bom_item",
  "design_decision",
  "artifact",
  "simulation_run",
  "test_case",
  "test_result",
  "manufacturing_route",
  "operation",
  "inspection_plan",
  "inspection_result",
  "nonconformity",
  "supplier",
  "material",
  "maintenance_log",
  "risk",
  "baseline"
];

const impactEdgeTypes = [
  "ALLOCATED_TO",
  "SATISFIES",
  "VERIFIED_BY",
  "EVIDENCED_BY",
  "CONTAINS",
  "HAS_FEATURE",
  "USES_MATERIAL",
  "SOURCED_FROM",
  "MANUFACTURED_BY",
  "HAS_OPERATION",
  "INSPECTED_BY",
  "RESULT_OF"
];
const traceEdgeTypes = [
  ...impactEdgeTypes,
  "NONCONFORMITY_AGAINST",
  "JUSTIFIES",
  "AFFECTS",
  "SUPERSEDES",
  "REFERENCES"
];
const manufacturingOperationTypes = [
  "additive_manufacturing",
  "cnc_milling",
  "cnc_turning",
  "laser_cutting",
  "sheet_metal_bending",
  "welding",
  "heat_treatment",
  "surface_finishing",
  "assembly",
  "inspection",
  "packaging",
  "other"
];
let manufacturingOperationDraftCounter = 0;
const webEnv = (import.meta as ImportMeta & { env: Record<string, string | undefined> }).env;
const defaultAPIBaseURL = webEnv.VITE_OPENEDT_API_URL?.trim() || "http://localhost:8080";
const defaultDemoManifestURL = webEnv.VITE_OPENEDT_DEMO_MANIFEST_URL ?? "/demo/import_manifest.json";
const defaultProjectID = webEnv.VITE_OPENEDT_PROJECT_ID ?? "";
const defaultExportStartNodeID = webEnv.VITE_OPENEDT_EXPORT_START_NODE_ID ?? "";
const defaultActorID = webEnv.VITE_OPENEDT_ACTOR_ID ?? "00000000-0000-0000-0000-000000000001";
const defaultActorEmail = webEnv.VITE_OPENEDT_ACTOR_EMAIL ?? "dev@openedt.local";
const defaultActorName = webEnv.VITE_OPENEDT_ACTOR_NAME ?? "OpenEDT Dev";
const defaultAuthSubject = webEnv.VITE_OPENEDT_AUTH_SUBJECT ?? "";
const defaultAPIKey = webEnv.VITE_OPENEDT_API_KEY ?? "";
const parserPluginScripts: Record<string, string> = {
  csv_bom: "plugins/csv_bom/csv_bom.py",
  inspection_csv: "plugins/inspection_csv/inspection_csv.py",
  kicad_bom_csv: "plugins/kicad_bom_csv/kicad_bom_csv.py",
  step_metadata: "plugins/step_metadata/step_metadata.py",
  freecad_metadata: "plugins/freecad_metadata/freecad_metadata.py"
};
const completeStatuses = new Set(["accepted", "approved", "released", "complete", "completed", "pass", "passed", "committed"]);
const attentionStatuses = new Set(["blocked", "fail", "failed", "open", "warning"]);
const emptyRequirement: RequirementRecord = {
  id: "No requirement",
  title: "No requirement selected",
  statement: "No coverage record is selected.",
  priority: "n/a",
  status: "none",
  coverage: "gap",
  allocation: [],
  verification: [],
  evidence: [],
  gaps: [],
  owner: "API",
  updatedAt: ""
};

type APIWorkflowState = {
  status: "idle" | "running" | "success" | "error";
  message: string;
};

type ExportWorkflowState = APIWorkflowState & {
  fileName?: string;
  contentType?: string;
  bytes?: number;
  preview?: string;
  downloadURL?: string;
};

type APIImportManifest = {
  schema_version: string;
  parser: {
    name: string;
    version: string;
  };
  source_artifacts?: APISourceArtifact[];
  nodes: APIManifestNode[];
  edges: unknown[];
  warnings?: unknown[];
};

type APISourceArtifact = {
  file_name?: string;
};

type APIManifestNode = {
  external_key: string;
  node_type: string;
  title: string;
  status?: string;
};

type APIImportPreview = {
  id: string;
  status: string;
  parser: {
    name: string;
    version: string;
  };
  source_artifacts?: APISourceArtifact[];
  nodes: APIPreviewNode[];
  edges: unknown[];
  warnings?: APIImportWarning[];
  created_at: string;
};

type APIImportWarning = {
  code: string;
  message: string;
};

type APIPreviewNode = {
  external_key: string;
  node_type: string;
  title: string;
  status: string;
};

type APIImportCommitResponse = {
  preview: APIImportPreview;
  created_nodes: number;
  matched_nodes: number;
  created_edges: number;
};

type APIArtifact = {
  id: string;
  artifact_type: string;
  file_name: string;
  parser_status: string;
  uploaded_at: string;
  blob?: {
    sha256: string;
    byte_size: number;
    mime_type?: string;
    storage_bucket: string;
    storage_key: string;
  };
};

type APIArtifactLink = {
  id: string;
  artifact_id: string;
  node_id: string;
  link_type: string;
  rationale?: string;
};

type APIArtifactManifest = {
  schema_version: string;
  project_id: string;
  artifacts: APIArtifact[];
  artifact_links: APIArtifactLink[];
};

type APIParserJob = {
  id: string;
  job_type: string;
  status: string;
  payload: Record<string, unknown>;
  attempts: number;
  max_attempts: number;
  error?: string;
  created_at: string;
  finished_at?: string;
};

type APIParserJobList = {
  jobs: APIParserJob[];
};

type APIRequirementCoverageReport = {
  project_id: string;
  summary: Record<string, number>;
  requirements: APIRequirementCoverage[];
};

type APIRequirementCoverage = {
  requirement_id: string;
  external_key?: string;
  title: string;
  status: string;
  coverage: "complete" | "unallocated" | "unverified" | "evidence_missing";
  allocated_to: APICoverageLink[];
  verified_by: APICoverageLink[];
  evidence: APICoverageLink[];
  gaps: string[];
};

type APIImpactNode = {
  id: string;
  external_key?: string;
  node_type: string;
  current_revision: {
    title: string;
    status: string;
  };
};

type APIImpactItem = {
  node_id: string;
  node_type: string;
  title: string;
  status: string;
  depth: number;
  impact_score: number;
  path?: string[];
  reason: string;
};

type APIImpactResponse = {
  start_node: APIImpactNode;
  summary: Record<string, number>;
  impacts: APIImpactItem[];
  meta?: Record<string, unknown>;
};

type ImpactDirection = "in" | "out" | "both";

type APIGraphNode = {
  id: string;
  project_id: string;
  node_type: string;
  external_key?: string;
  current_revision: {
    title: string;
    status: string;
    properties?: Record<string, unknown>;
    created_by?: string;
    created_at?: string;
  };
  created_by?: string;
  created_at: string;
};

type APINodeList = {
  nodes: APIGraphNode[];
};

type APIManufacturingOperation = {
  operation: APIGraphNode;
  inspection_plan?: APIGraphNode;
};

type APIManufacturingRouteResponse = {
  route: APIGraphNode;
  operations: APIManufacturingOperation[];
};

type APIBaselineItem = {
  baseline_id?: string;
  item_type: string;
  item_id: string;
  revision_id: string;
};

type APIBaselineSignature = {
  id: string;
  project_id: string;
  baseline_id: string;
  signer_id: string;
  decision: string;
  comment?: string;
  signed_at: string;
};

type APIBaseline = {
  id: string;
  project_id: string;
  name: string;
  description?: string;
  baseline_type: string;
  created_by?: string;
  created_at: string;
  locked: boolean;
  items?: APIBaselineItem[];
  signatures?: APIBaselineSignature[];
};

type APIBaselineManifest = {
  schema_version: string;
  project_id: string;
  baselines: APIBaseline[];
  baseline_items: APIBaselineItem[];
  baseline_signatures: APIBaselineSignature[];
};

type APIBaselineDiffItem = {
  item_type: string;
  item_id: string;
  from_revision_id?: string;
  to_revision_id?: string;
};

type APIBaselineCompareResponse = {
  source_baseline: APIBaseline;
  target_baseline: APIBaseline;
  summary: Record<string, number>;
  added: APIBaselineDiffItem[];
  removed: APIBaselineDiffItem[];
  changed: APIBaselineDiffItem[];
};

type APIQualityFailureBucket = {
  key: string;
  node_id?: string;
  node_type?: string;
  external_key?: string;
  title: string;
  status?: string;
  part_number?: string;
  revision?: string;
  count: number;
};

type APIFeatureInspectionCoverage = {
  feature_id: string;
  external_key?: string;
  title: string;
  status: string;
  coverage: string;
  inspection_plan_count: number;
  inspection_result_count: number;
  failed_inspection_count: number;
};

type APIFailedRequirement = {
  requirement_id: string;
  external_key?: string;
  title: string;
  status: string;
  failed_inspection_count: number;
  open_nonconformity_count: number;
};

type APIOpenNonconformity = {
  nonconformity_id: string;
  external_key?: string;
  title: string;
  status: string;
  target_nodes: Array<{ node_id: string; node_type: string; external_key?: string; title: string; status: string }>;
};

type APIQualitySummaryReport = {
  project_id: string;
  summary: Record<string, number>;
  failures_by_part_revision: APIQualityFailureBucket[];
  failures_by_feature: APIQualityFailureBucket[];
  failures_by_operation: APIQualityFailureBucket[];
  feature_inspection_coverage: APIFeatureInspectionCoverage[];
  requirements_with_failed_inspections: APIFailedRequirement[];
  open_nonconformities: APIOpenNonconformity[];
};

type APIInspectionResultResponse = {
  result: APIGraphNode;
  nonconformity?: APIGraphNode;
};

type APISearchResult = {
  resource_type: string;
  resource_id: string;
  title: string;
  snippet: string;
};

type APISearchResponse = {
  results: APISearchResult[];
};

type ManufacturingOperationDraft = {
  id: string;
  sequence: string;
  operationType: string;
  title: string;
  machine: string;
  tool: string;
  fixture: string;
  setup: string;
  material: string;
  targetTolerance: string;
  cycleTimeMin: string;
  inspectionMethod: string;
  featureNodeID: string;
  processCapabilityCp: string;
  processCapabilityCpk: string;
  expectedScrapRate: string;
  workInstructionNodeID: string;
};

type APICoverageLink = {
  node_id: string;
  node_type: string;
  title: string;
  status: string;
  edge_id: string;
  edge_type: string;
  accepted?: boolean;
};

type ExportDocumentResult = {
  text: string;
  fileName: string;
  contentType: string;
  bytes: number;
};

export function App() {
  const auth = useOpenEDTAuth();
  const [activeNav, setActiveNav] = useState<NavID>("dashboard");
  const [nodes, setNodes] = useState<TraceNode[]>(initialNodes);
  const [query, setQuery] = useState("");
  const [requirementRecords, setRequirementRecords] = useState<RequirementRecord[]>(requirements);
  const [selectedRequirementID, setSelectedRequirementID] = useState(requirements[0].id);
  const [previews, setPreviews] = useState<ImportPreview[]>(importPreviews);
  const [importFileName, setImportFileName] = useState("");
  const [manifestFile, setManifestFile] = useState<File | null>(null);
  const [csvBOMFile, setCSVBOMFile] = useState<File | null>(null);
  const [parserRunFile, setParserRunFile] = useState<File | null>(null);
  const [selectedParserID, setSelectedParserID] = useState(parserOptions[0].id);
  const [apiBaseURL, setAPIBaseURL] = useState(defaultAPIBaseURL);
  const [projectID, setProjectID] = useState(defaultProjectID);
  const [importWorkflow, setImportWorkflow] = useState<APIWorkflowState>({ status: "idle", message: "" });
  const [requirementsWorkflow, setRequirementsWorkflow] = useState<APIWorkflowState>({ status: "idle", message: "" });
  const [evidenceArtifacts, setEvidenceArtifacts] = useState<APIArtifact[]>([]);
  const [evidenceArtifactLinks, setEvidenceArtifactLinks] = useState<APIArtifactLink[]>([]);
  const [evidenceFile, setEvidenceFile] = useState<File | null>(null);
  const [evidenceArtifactType, setEvidenceArtifactType] = useState("generic_document");
  const [evidenceNodeID, setEvidenceNodeID] = useState("");
  const [evidenceLinkType, setEvidenceLinkType] = useState("evidence");
  const [evidenceRationale, setEvidenceRationale] = useState("");
  const [evidenceWorkflow, setEvidenceWorkflow] = useState<APIWorkflowState>({ status: "idle", message: "" });
  const [evidenceDownloadingID, setEvidenceDownloadingID] = useState("");
  const [selectedExportID, setSelectedExportID] = useState(exportActions[0].id);
  const [exportStartNodeID, setExportStartNodeID] = useState(defaultExportStartNodeID);
  const [exportWorkflow, setExportWorkflow] = useState<ExportWorkflowState>({ status: "idle", message: "" });
  const exportDownloadURLRef = useRef("");
  const [impactStartID, setImpactStartID] = useState(defaultExportStartNodeID);
  const [impactDepth, setImpactDepth] = useState(4);
  const [impactDirection, setImpactDirection] = useState<ImpactDirection>("both");
  const [impactIncludedEdgeTypes, setImpactIncludedEdgeTypes] = useState<string[]>(impactEdgeTypes);
  const [impactRiskWeighting, setImpactRiskWeighting] = useState(true);
  const [impactResult, setImpactResult] = useState<APIImpactResponse | null>(null);
  const [impactWorkflow, setImpactWorkflow] = useState<APIWorkflowState>({ status: "idle", message: "" });
  const [impactExportWorkflow, setImpactExportWorkflow] = useState<ExportWorkflowState>({ status: "idle", message: "" });
  const impactExportDownloadURLRef = useRef("");
  const [graphWorkflow, setGraphWorkflow] = useState<APIWorkflowState>({ status: "idle", message: "" });
  const [traceLinkWorkflow, setTraceLinkWorkflow] = useState<APIWorkflowState>({ status: "idle", message: "" });
  const [draft, setDraft] = useState({
    id: "",
    title: "",
    type: "requirement" as NodeType,
    status: "draft"
  });
  const [traceLinkDraft, setTraceLinkDraft] = useState({
    srcNodeID: "",
    dstNodeID: "",
    edgeType: "SATISFIES",
    rationale: "",
    confidence: "1"
  });

  const filteredNodes = useMemo(() => filterNodes(nodes, query), [nodes, query]);
  const metrics = useMemo(() => buildMetrics(nodes), [nodes]);
  const selectedRequirement = requirementRecords.find((item) => item.id === selectedRequirementID) ?? requirementRecords[0] ?? emptyRequirement;
  const selectedExport = exportActions.find((item) => item.id === selectedExportID) ?? exportActions[0];
  const activeMeta = navItems.find((item) => item.id === activeNav) ?? navItems[0];

  useEffect(() => {
    return () => {
      if (exportDownloadURLRef.current) {
        URL.revokeObjectURL(exportDownloadURLRef.current);
      }
      if (impactExportDownloadURLRef.current) {
        URL.revokeObjectURL(impactExportDownloadURLRef.current);
      }
    };
  }, []);

  async function addNode(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const baseURL = normalizeBaseURL(apiBaseURL);
    const trimmedProjectID = projectID.trim();
    if (!baseURL || !trimmedProjectID || !draft.id.trim() || !draft.title.trim()) {
      setGraphWorkflow({ status: "error", message: "API URL, Project ID, identifier, and title are required." });
      return;
    }
    setGraphWorkflow({ status: "running", message: "Creating graph node." });
    try {
      const node = await postJSON<APIGraphNode>(
        `${baseURL}/api/v1/projects/${encodeURIComponent(trimmedProjectID)}/nodes`,
        {
          node_type: draft.type,
          external_key: draft.id.trim(),
          title: draft.title.trim(),
          status: draft.status.trim() || "draft",
          properties: { source: "web_workbench" }
        },
        buildOpenEDTHeaders()
      );
      const nextNode = traceNodeFromAPI(node);
      setNodes((current) => [nextNode, ...current.filter((item) => item.nodeID !== nextNode.nodeID)]);
      setDraft({ id: "", title: "", type: "requirement", status: "draft" });
      setGraphWorkflow({ status: "success", message: `Created ${nextNode.id}.` });
    } catch (error) {
      setGraphWorkflow({ status: "error", message: errorMessage(error) });
    }
  }

  async function refreshGraphNodes() {
    const baseURL = normalizeBaseURL(apiBaseURL);
    const trimmedProjectID = projectID.trim();
    if (!baseURL || !trimmedProjectID) {
      setGraphWorkflow({ status: "error", message: "API URL and Project ID are required." });
      return;
    }
    setGraphWorkflow({ status: "running", message: "Refreshing project graph." });
    try {
      const response = await getJSON<APINodeList>(
        `${baseURL}/api/v1/projects/${encodeURIComponent(trimmedProjectID)}/nodes?limit=500`,
        buildOpenEDTHeaders()
      );
      const nextNodes = response.nodes.map(traceNodeFromAPI);
      setNodes(nextNodes);
      setGraphWorkflow({ status: "success", message: `Loaded ${nextNodes.length} active graph nodes.` });
    } catch (error) {
      setGraphWorkflow({ status: "error", message: errorMessage(error) });
    }
  }

  async function createTraceLink(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const baseURL = normalizeBaseURL(apiBaseURL);
    const trimmedProjectID = projectID.trim();
    const srcNodeID = traceLinkDraft.srcNodeID.trim();
    const dstNodeID = traceLinkDraft.dstNodeID.trim();
    const confidence = Number(traceLinkDraft.confidence);
    if (!baseURL || !trimmedProjectID || !srcNodeID || !dstNodeID) {
      setTraceLinkWorkflow({ status: "error", message: "API URL, Project ID, source node, and target node are required." });
      return;
    }
    if (!Number.isFinite(confidence) || confidence < 0 || confidence > 1) {
      setTraceLinkWorkflow({ status: "error", message: "Confidence must be between 0 and 1." });
      return;
    }
    setTraceLinkWorkflow({ status: "running", message: "Creating trace link." });
    try {
      await postJSON<unknown>(
        `${baseURL}/api/v1/projects/${encodeURIComponent(trimmedProjectID)}/edges`,
        {
          edge_type: traceLinkDraft.edgeType,
          src_node_id: srcNodeID,
          dst_node_id: dstNodeID,
          rationale: traceLinkDraft.rationale.trim(),
          confidence
        },
        buildOpenEDTHeaders()
      );
      setTraceLinkDraft((current) => ({ ...current, srcNodeID: "", dstNodeID: "", rationale: "", confidence: "1" }));
      setTraceLinkWorkflow({ status: "success", message: `Created ${traceLinkDraft.edgeType} trace link.` });
    } catch (error) {
      setTraceLinkWorkflow({ status: "error", message: errorMessage(error) });
    }
  }

  function createImportPreview(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const parser = parserOptions.find((item) => item.id === selectedParserID) ?? parserOptions[0];
    const source = importFileName || `${parser.id}-upload.csv`;
    setPreviews((current) => [
      {
        id: `IMP-${1000 + current.length + 1}`,
        source,
        parser: parser.label,
        status: "queued",
        nodes: 0,
        edges: 0,
        warnings: 0,
        createdAt: new Date().toISOString().slice(0, 10)
      },
      ...current
    ]);
    setImportFileName("");
  }

  async function importDemoProject() {
    const trimmedProjectID = projectID.trim();
    const baseURL = normalizeBaseURL(apiBaseURL);
    if (!trimmedProjectID) {
      setImportWorkflow({ status: "error", message: "Project ID is required." });
      return;
    }
    if (!baseURL) {
      setImportWorkflow({ status: "error", message: "API URL is required." });
      return;
    }

    setImportWorkflow({ status: "running", message: "Importing demo project." });
    try {
      const manifest = await fetchDemoManifest(defaultDemoManifestURL);
      const commit = await createAndCommitImport(baseURL, trimmedProjectID, manifest);
      applyCommittedImport(commit);
      setImportWorkflow({
        status: "success",
        message: `Committed ${commit.created_nodes} nodes and ${commit.created_edges} edges.`
      });
    } catch (error) {
      setImportWorkflow({ status: "error", message: errorMessage(error) });
    }
  }

  async function importManifestFile() {
    const trimmedProjectID = projectID.trim();
    const baseURL = normalizeBaseURL(apiBaseURL);
    if (!trimmedProjectID) {
      setImportWorkflow({ status: "error", message: "Project ID is required." });
      return;
    }
    if (!baseURL) {
      setImportWorkflow({ status: "error", message: "API URL is required." });
      return;
    }
    if (!manifestFile) {
      setImportWorkflow({ status: "error", message: "Manifest file is required." });
      return;
    }

    setImportWorkflow({ status: "running", message: "Importing manifest." });
    try {
      const manifest = parseImportManifest(await manifestFile.text());
      const commit = await createAndCommitImport(baseURL, trimmedProjectID, manifest);
      applyCommittedImport(commit, manifestFile.name);
      setManifestFile(null);
      setImportWorkflow({
        status: "success",
        message: `Committed ${commit.created_nodes} nodes and ${commit.created_edges} edges.`
      });
    } catch (error) {
      setImportWorkflow({ status: "error", message: errorMessage(error) });
    }
  }

  async function importCSVBOMFile() {
    const trimmedProjectID = projectID.trim();
    const baseURL = normalizeBaseURL(apiBaseURL);
    if (!trimmedProjectID) {
      setImportWorkflow({ status: "error", message: "Project ID is required." });
      return;
    }
    if (!baseURL) {
      setImportWorkflow({ status: "error", message: "API URL is required." });
      return;
    }
    if (!csvBOMFile) {
      setImportWorkflow({ status: "error", message: "CSV BOM file is required." });
      return;
    }

    const sourceFile = csvBOMFile;
    setImportWorkflow({ status: "running", message: "Importing CSV BOM." });
    try {
      const manifest = await buildCSVBOMImportManifest(sourceFile);
      const commit = await createAndCommitImport(baseURL, trimmedProjectID, manifest);
      applyCommittedImport(commit, sourceFile.name);
      setCSVBOMFile(null);
      setImportWorkflow({
        status: "success",
        message: `Committed ${commit.created_nodes} nodes and ${commit.created_edges} edges from CSV BOM.`
      });
    } catch (error) {
      setImportWorkflow({ status: "error", message: errorMessage(error) });
    }
  }

  async function queueUploadedParserJob() {
    const trimmedProjectID = projectID.trim();
    const baseURL = normalizeBaseURL(apiBaseURL);
    const parser = parserOptions.find((item) => item.id === selectedParserID) ?? parserOptions[0];
    const pluginScriptPath = parserPluginScripts[parser.id];
    if (!trimmedProjectID) {
      setImportWorkflow({ status: "error", message: "Project ID is required." });
      return;
    }
    if (!baseURL) {
      setImportWorkflow({ status: "error", message: "API URL is required." });
      return;
    }
    if (!parserRunFile) {
      setImportWorkflow({ status: "error", message: "Parser source file is required." });
      return;
    }
    if (!pluginScriptPath) {
      setImportWorkflow({ status: "error", message: "Parser plugin path is not configured." });
      return;
    }

    const sourceFile = parserRunFile;
    setImportWorkflow({ status: "running", message: "Uploading parser source." });
    try {
      const form = new FormData();
      form.append("file", sourceFile);
      form.append("artifact_type", parser.id);
      const artifact = await postFormData<APIArtifact>(
        `${baseURL}/api/v1/projects/${encodeURIComponent(trimmedProjectID)}/artifacts`,
        form,
        buildOpenEDTHeaders("")
      );
      setImportWorkflow({ status: "running", message: "Queueing parser job." });
      const job = await postJSON<APIParserJob>(
        `${baseURL}/api/v1/projects/${encodeURIComponent(trimmedProjectID)}/parser-jobs`,
        {
          plugin_script_path: pluginScriptPath,
          artifact_id: artifact.id,
          interpreter: "python"
        },
        buildOpenEDTHeaders()
      );
      setPreviews((current) => [
        {
          id: job.id,
          source: artifact.file_name || sourceFile.name,
          parser: parser.label,
          status: importStatus(job.status),
          nodes: 0,
          edges: 0,
          warnings: 0,
          createdAt: dateOnly(job.created_at),
          jobID: job.id,
          detail: parserJobDetail(job)
        },
        ...current
      ]);
      setParserRunFile(null);
      setImportWorkflow({
        status: "success",
        message: `Queued ${parser.label} parser job ${job.id}.`
      });
    } catch (error) {
      setImportWorkflow({ status: "error", message: errorMessage(error) });
    }
  }

  async function commitParserPreview(preview: ImportPreview) {
    const trimmedProjectID = projectID.trim();
    const baseURL = normalizeBaseURL(apiBaseURL);
    const importPreviewID = preview.importPreviewID?.trim();
    if (!trimmedProjectID) {
      setImportWorkflow({ status: "error", message: "Project ID is required." });
      return;
    }
    if (!baseURL) {
      setImportWorkflow({ status: "error", message: "API URL is required." });
      return;
    }
    if (!importPreviewID) {
      setImportWorkflow({ status: "error", message: "Import preview ID is required." });
      return;
    }

    setImportWorkflow({ status: "running", message: `Committing import preview ${importPreviewID}.` });
    try {
      const commit = await postJSON<APIImportCommitResponse>(
        `${baseURL}/api/v1/projects/${encodeURIComponent(trimmedProjectID)}/imports/${encodeURIComponent(importPreviewID)}/commit`,
        {},
        buildOpenEDTHeaders()
      );
      applyCommittedImport(commit, preview.source, [preview.id, preview.jobID ?? ""]);
      setImportWorkflow({
        status: "success",
        message: `Committed ${commit.created_nodes} nodes and ${commit.created_edges} edges from ${preview.source}.`
      });
    } catch (error) {
      setImportWorkflow({ status: "error", message: errorMessage(error) });
    }
  }

  async function refreshParserJobs() {
    const trimmedProjectID = projectID.trim();
    const baseURL = normalizeBaseURL(apiBaseURL);
    if (!trimmedProjectID) {
      setImportWorkflow({ status: "error", message: "Project ID is required." });
      return;
    }
    if (!baseURL) {
      setImportWorkflow({ status: "error", message: "API URL is required." });
      return;
    }

    setImportWorkflow({ status: "running", message: "Refreshing parser jobs." });
    try {
      const result = await fetchParserJobRows(baseURL, trimmedProjectID, buildOpenEDTHeaders());
      setPreviews((current) => mergeParserJobRows(current, result.rows, result.jobIDs));
      const unresolvedMessage = result.unresolvedPreviewCount
        ? ` ${result.unresolvedPreviewCount} referenced preview${result.unresolvedPreviewCount === 1 ? "" : "s"} could not be loaded.`
        : "";
      setImportWorkflow({
        status: "success",
        message: `Loaded ${result.jobCount} parser jobs and ${result.previewCount} import previews.${unresolvedMessage}`
      });
    } catch (error) {
      setImportWorkflow({ status: "error", message: errorMessage(error) });
    }
  }

  async function createAndCommitImport(baseURL: string, importProjectID: string, manifest: APIImportManifest) {
    const headers = buildOpenEDTHeaders();
    const preview = await postJSON<APIImportPreview>(
      `${baseURL}/api/v1/projects/${encodeURIComponent(importProjectID)}/imports`,
      manifest,
      headers
    );
    return postJSON<APIImportCommitResponse>(
      `${baseURL}/api/v1/projects/${encodeURIComponent(importProjectID)}/imports/${encodeURIComponent(preview.id)}/commit`,
      {},
      headers
    );
  }

  function applyCommittedImport(commit: APIImportCommitResponse, sourceOverride?: string, replacedIDs: string[] = []) {
    const removeIDs = new Set([commit.preview.id, ...replacedIDs.filter(Boolean)]);
    setPreviews((current) => [previewFromAPI(commit.preview, sourceOverride), ...current.filter((item) => !removeIDs.has(item.id))]);
    setNodes((current) => mergeImportedNodes(current, commit.preview.nodes));
  }

  async function loadRequirementCoverage() {
    const trimmedProjectID = projectID.trim();
    const baseURL = normalizeBaseURL(apiBaseURL);
    if (!trimmedProjectID) {
      setRequirementsWorkflow({ status: "error", message: "Project ID is required." });
      return;
    }
    if (!baseURL) {
      setRequirementsWorkflow({ status: "error", message: "API URL is required." });
      return;
    }

    setRequirementsWorkflow({ status: "running", message: "Loading coverage." });
    try {
      const report = await getJSON<APIRequirementCoverageReport>(
        `${baseURL}/api/v1/projects/${encodeURIComponent(trimmedProjectID)}/requirements/coverage`,
        buildOpenEDTHeaders()
      );
      const nextRecords = report.requirements.map(requirementFromAPI);
      setRequirementRecords(nextRecords);
      setSelectedRequirementID((current) => {
        if (nextRecords.some((item) => item.id === current)) {
          return current;
        }
        return nextRecords[0]?.id ?? "";
      });
      setRequirementsWorkflow({
        status: "success",
        message: `Loaded ${report.summary.total ?? nextRecords.length} requirements.`
      });
    } catch (error) {
      setRequirementsWorkflow({ status: "error", message: errorMessage(error) });
    }
  }

  async function refreshEvidenceArtifacts() {
    const trimmedProjectID = projectID.trim();
    const baseURL = normalizeBaseURL(apiBaseURL);
    if (!trimmedProjectID) {
      setEvidenceWorkflow({ status: "error", message: "Project ID is required." });
      return;
    }
    if (!baseURL) {
      setEvidenceWorkflow({ status: "error", message: "API URL is required." });
      return;
    }

    setEvidenceWorkflow({ status: "running", message: "Loading artifacts." });
    try {
      const manifest = await fetchArtifactManifest(baseURL, trimmedProjectID);
      setEvidenceArtifacts(manifest.artifacts);
      setEvidenceArtifactLinks(manifest.artifact_links);
      setEvidenceWorkflow({
        status: "success",
        message: `Loaded ${manifest.artifacts.length} artifacts and ${manifest.artifact_links.length} graph links.`
      });
    } catch (error) {
      setEvidenceWorkflow({ status: "error", message: errorMessage(error) });
    }
  }

  async function uploadEvidenceArtifact(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const trimmedProjectID = projectID.trim();
    const baseURL = normalizeBaseURL(apiBaseURL);
    const targetNodeID = evidenceNodeID.trim();
    if (!trimmedProjectID) {
      setEvidenceWorkflow({ status: "error", message: "Project ID is required." });
      return;
    }
    if (!baseURL) {
      setEvidenceWorkflow({ status: "error", message: "API URL is required." });
      return;
    }
    if (!evidenceFile) {
      setEvidenceWorkflow({ status: "error", message: "Evidence file is required." });
      return;
    }

    setEvidenceWorkflow({ status: "running", message: "Uploading evidence artifact." });
    try {
      const form = new FormData();
      form.append("file", evidenceFile);
      form.append("artifact_type", evidenceArtifactType);
      const artifact = await postFormData<APIArtifact>(
        `${baseURL}/api/v1/projects/${encodeURIComponent(trimmedProjectID)}/artifacts`,
        form,
        buildOpenEDTHeaders("")
      );
      if (targetNodeID) {
        setEvidenceWorkflow({ status: "running", message: "Linking artifact to graph node." });
        try {
          await postJSON<APIArtifactLink>(
            `${baseURL}/api/v1/projects/${encodeURIComponent(trimmedProjectID)}/artifacts/${encodeURIComponent(artifact.id)}/links`,
            {
              node_id: targetNodeID,
              link_type: evidenceLinkType,
              rationale: evidenceRationale.trim()
            },
            buildOpenEDTHeaders()
          );
        } catch (linkError) {
          const manifest = await fetchArtifactManifest(baseURL, trimmedProjectID);
          setEvidenceArtifacts(manifest.artifacts);
          setEvidenceArtifactLinks(manifest.artifact_links);
          setEvidenceFile(null);
          setEvidenceWorkflow({
            status: "error",
            message: `Uploaded ${artifact.file_name}, but linking failed: ${errorMessage(linkError)}`
          });
          return;
        }
      }
      const manifest = await fetchArtifactManifest(baseURL, trimmedProjectID);
      setEvidenceArtifacts(manifest.artifacts);
      setEvidenceArtifactLinks(manifest.artifact_links);
      setEvidenceFile(null);
      setEvidenceRationale("");
      setEvidenceWorkflow({
        status: "success",
        message: targetNodeID ? `Uploaded and linked ${artifact.file_name}.` : `Uploaded ${artifact.file_name}.`
      });
    } catch (error) {
      setEvidenceWorkflow({ status: "error", message: errorMessage(error) });
    }
  }

  async function downloadEvidenceArtifact(artifact: APIArtifact) {
    const trimmedProjectID = projectID.trim();
    const baseURL = normalizeBaseURL(apiBaseURL);
    if (!trimmedProjectID || !baseURL) {
      setEvidenceWorkflow({ status: "error", message: "API URL and Project ID are required." });
      return;
    }

    setEvidenceDownloadingID(artifact.id);
    try {
      await downloadArtifactContent(
        `${baseURL}/api/v1/projects/${encodeURIComponent(trimmedProjectID)}/artifacts/${encodeURIComponent(artifact.id)}/content`,
        artifact.file_name,
        buildOpenEDTHeaders("")
      );
    } catch (error) {
      setEvidenceWorkflow({ status: "error", message: errorMessage(error) });
    } finally {
      setEvidenceDownloadingID("");
    }
  }

  async function prepareExport() {
    const trimmedProjectID = projectID.trim();
    const baseURL = normalizeBaseURL(apiBaseURL);
    const trimmedStartNodeID = exportStartNodeID.trim();
    if (!trimmedProjectID) {
      setExportWorkflow({ status: "error", message: "Project ID is required." });
      return;
    }
    if (!baseURL) {
      setExportWorkflow({ status: "error", message: "API URL is required." });
      return;
    }
    if (selectedExport.id === "impact" && !trimmedStartNodeID) {
      setExportWorkflow({ status: "error", message: "Start node ID is required." });
      return;
    }

    setExportWorkflow({ status: "running", message: "Preparing export." });
    try {
      const endpoint = buildExportEndpoint(selectedExport, trimmedProjectID, trimmedStartNodeID);
      const result = await fetchExportDocument(`${baseURL}${endpoint}`, buildOpenEDTHeaders(), exportFallbackFilename(selectedExport));
      if (exportDownloadURLRef.current) {
        URL.revokeObjectURL(exportDownloadURLRef.current);
      }
      const downloadURL = URL.createObjectURL(new Blob([result.text], { type: result.contentType }));
      exportDownloadURLRef.current = downloadURL;
      setExportWorkflow({
        status: "success",
        message: `Prepared ${result.fileName}.`,
        fileName: result.fileName,
        contentType: result.contentType,
        bytes: result.bytes,
        preview: exportPreview(result.text),
        downloadURL
      });
    } catch (error) {
      setExportWorkflow({ status: "error", message: errorMessage(error) });
    }
  }

  async function runImpact(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const trimmedProjectID = projectID.trim();
    const trimmedStartNodeID = impactStartID.trim();
    const baseURL = normalizeBaseURL(apiBaseURL);
    if (!trimmedProjectID) {
      setImpactWorkflow({ status: "error", message: "Project ID is required." });
      return;
    }
    if (!baseURL) {
      setImpactWorkflow({ status: "error", message: "API URL is required." });
      return;
    }
    if (!trimmedStartNodeID) {
      setImpactWorkflow({ status: "error", message: "Start node ID is required." });
      return;
    }
    if (!impactIncludedEdgeTypes.length) {
      setImpactWorkflow({ status: "error", message: "Select at least one edge type." });
      return;
    }

    const boundedDepth = clampImpactDepth(impactDepth);
    setImpactDepth(boundedDepth);
    setImpactResult(null);
    if (impactExportDownloadURLRef.current) {
      URL.revokeObjectURL(impactExportDownloadURLRef.current);
      impactExportDownloadURLRef.current = "";
    }
    setImpactWorkflow({ status: "running", message: "Analyzing project graph." });
    setImpactExportWorkflow({ status: "idle", message: "" });
    try {
      const result = await postJSON<APIImpactResponse>(
        `${baseURL}/api/v1/projects/${encodeURIComponent(trimmedProjectID)}/impact`,
        {
          start_node_id: trimmedStartNodeID,
          max_depth: boundedDepth,
          direction: impactDirection,
          include_edge_types: impactIncludedEdgeTypes,
          include_paths: true,
          risk_weighting: impactRiskWeighting
        },
        buildOpenEDTHeaders()
      );
      setImpactResult(result);
      setImpactWorkflow({
        status: "success",
        message: `Found ${result.summary.total_impacted ?? result.impacts.length} impacted records.`
      });
    } catch (error) {
      setImpactWorkflow({ status: "error", message: errorMessage(error) });
    }
  }

  async function prepareImpactExport() {
    const trimmedProjectID = projectID.trim();
    const trimmedStartNodeID = impactStartID.trim();
    const baseURL = normalizeBaseURL(apiBaseURL);
    if (!trimmedProjectID || !trimmedStartNodeID || !baseURL) {
      setImpactExportWorkflow({ status: "error", message: "API URL, Project ID, and Start node ID are required." });
      return;
    }
    if (!impactIncludedEdgeTypes.length) {
      setImpactExportWorkflow({ status: "error", message: "Select at least one edge type." });
      return;
    }

    const boundedDepth = clampImpactDepth(impactDepth);
    setImpactDepth(boundedDepth);
    if (impactExportDownloadURLRef.current) {
      URL.revokeObjectURL(impactExportDownloadURLRef.current);
      impactExportDownloadURLRef.current = "";
    }
    setImpactExportWorkflow({ status: "running", message: "Preparing impact report." });
    try {
      const params = new URLSearchParams({
        start_node_id: trimmedStartNodeID,
        max_depth: String(boundedDepth),
        direction: impactDirection,
        include_edge_types: impactIncludedEdgeTypes.join(","),
        risk_weighting: String(impactRiskWeighting),
        format: "markdown"
      });
      const result = await fetchExportDocument(
        `${baseURL}/api/v1/projects/${encodeURIComponent(trimmedProjectID)}/exports/impact?${params.toString()}`,
        buildOpenEDTHeaders(),
        "change-impact.md"
      );
      const downloadURL = URL.createObjectURL(new Blob([result.text], { type: result.contentType }));
      impactExportDownloadURLRef.current = downloadURL;
      setImpactExportWorkflow({
        status: "success",
        message: `Prepared ${result.fileName}.`,
        fileName: result.fileName,
        contentType: result.contentType,
        bytes: result.bytes,
        downloadURL
      });
    } catch (error) {
      setImpactExportWorkflow({ status: "error", message: errorMessage(error) });
    }
  }

  function toggleImpactEdgeType(edgeType: string) {
    setImpactIncludedEdgeTypes((current) =>
      current.includes(edgeType) ? current.filter((value) => value !== edgeType) : [...current, edgeType]
    );
  }

  if (auth.enabled && auth.status !== "authenticated") {
    return <AuthenticationGate auth={auth} />;
  }

  return (
    <div className="app-shell">
      <aside className="sidebar" aria-label="Project navigation">
        <div className="brand">
          <div className="brand-mark" aria-hidden="true">
            OE
          </div>
          <div>
            <strong>OpenEDT</strong>
            <span>Digital Thread</span>
          </div>
        </div>
        <nav className="nav-list">
          {navItems.map((item) => {
            const Icon = item.icon;
            return (
              <button
                className={activeNav === item.id ? "nav-item active" : "nav-item"}
                key={item.id}
                type="button"
                onClick={() => setActiveNav(item.id)}
                title={item.label}
              >
                <Icon size={18} aria-hidden="true" />
                <span>{item.label}</span>
              </button>
            );
          })}
        </nav>
      </aside>

      <main className="workspace">
        <header className="topbar">
          <div>
            <h1>{activeMeta.title}</h1>
            <p>{activeMeta.subtitle}</p>
          </div>
          <div className="topbar-actions">
            <label className="search-box">
              <FileSearch size={17} aria-hidden="true" />
              <span className="sr-only">Search graph</span>
              <input
                value={query}
                onChange={(event) => setQuery(event.target.value)}
                placeholder="Search requirements, parts, evidence"
              />
            </label>
            {auth.enabled ? <AuthenticatedUser auth={auth} /> : null}
          </div>
        </header>

        <section className="metric-grid" aria-label="Project health">
          <Metric label="Graph nodes" value={metrics.total} tone="neutral" />
          <Metric label="Complete coverage" value={metrics.complete} tone="good" />
          <Metric label="Needs attention" value={metrics.attention} tone="warn" />
          <Metric label="Open gaps" value={metrics.gaps} tone="danger" />
        </section>

        {activeNav === "dashboard" ? (
          <DashboardView
            nodes={filteredNodes}
            draft={draft}
            traceLinkDraft={traceLinkDraft}
            graphWorkflow={graphWorkflow}
            traceLinkWorkflow={traceLinkWorkflow}
            apiBaseURL={apiBaseURL}
            projectID={projectID}
            setDraft={setDraft}
            setTraceLinkDraft={setTraceLinkDraft}
            setAPIBaseURL={setAPIBaseURL}
            setProjectID={setProjectID}
            addNode={addNode}
            refreshGraphNodes={refreshGraphNodes}
            createTraceLink={createTraceLink}
          />
        ) : null}
        {activeNav === "requirements" ? (
          <RequirementsView
            requirementsList={requirementRecords}
            selectedRequirement={selectedRequirement}
            selectedRequirementID={selectedRequirementID}
            apiBaseURL={apiBaseURL}
            projectID={projectID}
            requirementsWorkflow={requirementsWorkflow}
            setSelectedRequirementID={setSelectedRequirementID}
            setAPIBaseURL={setAPIBaseURL}
            setProjectID={setProjectID}
            loadRequirementCoverage={loadRequirementCoverage}
          />
        ) : null}
        {activeNav === "structure" ? (
          <StructureView
            previews={previews}
            importFileName={importFileName}
            manifestFileName={manifestFile?.name ?? ""}
            csvBOMFileName={csvBOMFile?.name ?? ""}
            parserRunFileName={parserRunFile?.name ?? ""}
            selectedParserID={selectedParserID}
            apiBaseURL={apiBaseURL}
            projectID={projectID}
            importWorkflow={importWorkflow}
            setImportFileName={setImportFileName}
            setManifestFile={setManifestFile}
            setCSVBOMFile={setCSVBOMFile}
            setParserRunFile={setParserRunFile}
            setSelectedParserID={setSelectedParserID}
            setAPIBaseURL={setAPIBaseURL}
            setProjectID={setProjectID}
            createImportPreview={createImportPreview}
            importDemoProject={importDemoProject}
            importManifestFile={importManifestFile}
            importCSVBOMFile={importCSVBOMFile}
            queueUploadedParserJob={queueUploadedParserJob}
            refreshParserJobs={refreshParserJobs}
            commitParserPreview={commitParserPreview}
          />
        ) : null}
        {activeNav === "evidence" ? (
          <EvidenceView
            artifacts={evidenceArtifacts}
            artifactLinks={evidenceArtifactLinks}
            evidenceNodes={filteredNodes.filter((node) =>
              ["artifact", "simulation_run", "test_case", "test_result", "inspection_result"].includes(node.type)
            )}
            evidenceFileName={evidenceFile?.name ?? ""}
            evidenceArtifactType={evidenceArtifactType}
            evidenceNodeID={evidenceNodeID}
            evidenceLinkType={evidenceLinkType}
            evidenceRationale={evidenceRationale}
            evidenceWorkflow={evidenceWorkflow}
            evidenceDownloadingID={evidenceDownloadingID}
            apiBaseURL={apiBaseURL}
            projectID={projectID}
            setEvidenceFile={setEvidenceFile}
            setEvidenceArtifactType={setEvidenceArtifactType}
            setEvidenceNodeID={setEvidenceNodeID}
            setEvidenceLinkType={setEvidenceLinkType}
            setEvidenceRationale={setEvidenceRationale}
            setAPIBaseURL={setAPIBaseURL}
            setProjectID={setProjectID}
            refreshEvidenceArtifacts={refreshEvidenceArtifacts}
            uploadEvidenceArtifact={uploadEvidenceArtifact}
            downloadEvidenceArtifact={downloadEvidenceArtifact}
          />
        ) : null}
        {activeNav === "manufacturing" ? (
          <ManufacturingView
            apiBaseURL={apiBaseURL}
            projectID={projectID}
            setAPIBaseURL={setAPIBaseURL}
            setProjectID={setProjectID}
          />
        ) : null}
        {activeNav === "quality" ? (
          <QualityView
            apiBaseURL={apiBaseURL}
            projectID={projectID}
            setAPIBaseURL={setAPIBaseURL}
            setProjectID={setProjectID}
          />
        ) : null}
        {activeNav === "impact" ? (
          <ImpactView
            impactStartID={impactStartID}
            impactDepth={impactDepth}
            impactDirection={impactDirection}
            impactIncludedEdgeTypes={impactIncludedEdgeTypes}
            impactRiskWeighting={impactRiskWeighting}
            impactResult={impactResult}
            impactWorkflow={impactWorkflow}
            impactExportWorkflow={impactExportWorkflow}
            apiBaseURL={apiBaseURL}
            projectID={projectID}
            setImpactStartID={setImpactStartID}
            setImpactDepth={setImpactDepth}
            setImpactDirection={setImpactDirection}
            setImpactRiskWeighting={setImpactRiskWeighting}
            setAPIBaseURL={setAPIBaseURL}
            setProjectID={setProjectID}
            toggleImpactEdgeType={toggleImpactEdgeType}
            runImpact={runImpact}
            prepareImpactExport={prepareImpactExport}
          />
        ) : null}
        {activeNav === "baselines" ? (
          <BaselinesView
            apiBaseURL={apiBaseURL}
            projectID={projectID}
            setAPIBaseURL={setAPIBaseURL}
            setProjectID={setProjectID}
          />
        ) : null}
        {activeNav === "exports" ? (
          <ExportView
            selectedExport={selectedExport}
            selectedExportID={selectedExportID}
            apiBaseURL={apiBaseURL}
            projectID={projectID}
            exportStartNodeID={exportStartNodeID}
            exportWorkflow={exportWorkflow}
            setSelectedExportID={setSelectedExportID}
            setAPIBaseURL={setAPIBaseURL}
            setProjectID={setProjectID}
            setExportStartNodeID={setExportStartNodeID}
            prepareExport={prepareExport}
          />
        ) : null}
        {activeNav === "search" ? (
          <SearchView
            query={query}
            apiBaseURL={apiBaseURL}
            projectID={projectID}
            setQuery={setQuery}
            setAPIBaseURL={setAPIBaseURL}
            setProjectID={setProjectID}
          />
        ) : null}
      </main>
    </div>
  );
}

function AuthenticationGate({ auth }: { auth: OpenEDTAuthState }) {
  const isLoading = auth.status === "loading";
  return (
    <main className="auth-gate">
      <section className="auth-panel" aria-live="polite">
        <div className="brand auth-brand">
          <div className="brand-mark" aria-hidden="true">
            OE
          </div>
          <div>
            <strong>OpenEDT</strong>
            <span>Digital Thread</span>
          </div>
        </div>
        <h1>Sign in to OpenEDT</h1>
        <p>{auth.message || "Use your organization's identity provider."}</p>
        <button className="primary-button auth-button" type="button" onClick={() => void auth.signIn()} disabled={isLoading}>
          {isLoading ? <RefreshCw size={17} aria-hidden="true" /> : <LogIn size={17} aria-hidden="true" />}
          <span>{isLoading ? "Please wait" : "Sign in"}</span>
        </button>
      </section>
    </main>
  );
}

function AuthenticatedUser({ auth }: { auth: OpenEDTAuthState }) {
  return (
    <div className="auth-user" title={auth.email || auth.displayName}>
      <UserRound size={17} aria-hidden="true" />
      <span>{auth.displayName}</span>
      <button className="icon-button" type="button" onClick={() => void auth.signOut()} title="Sign out" aria-label="Sign out">
        <LogOut size={17} aria-hidden="true" />
      </button>
    </div>
  );
}

function DashboardView({
  nodes,
  draft,
  traceLinkDraft,
  graphWorkflow,
  traceLinkWorkflow,
  apiBaseURL,
  projectID,
  setDraft,
  setTraceLinkDraft,
  setAPIBaseURL,
  setProjectID,
  addNode,
  refreshGraphNodes,
  createTraceLink
}: {
  nodes: TraceNode[];
  draft: { id: string; title: string; type: NodeType; status: string };
  traceLinkDraft: { srcNodeID: string; dstNodeID: string; edgeType: string; rationale: string; confidence: string };
  graphWorkflow: APIWorkflowState;
  traceLinkWorkflow: APIWorkflowState;
  apiBaseURL: string;
  projectID: string;
  setDraft: Dispatch<SetStateAction<{ id: string; title: string; type: NodeType; status: string }>>;
  setTraceLinkDraft: Dispatch<
    SetStateAction<{ srcNodeID: string; dstNodeID: string; edgeType: string; rationale: string; confidence: string }>
  >;
  setAPIBaseURL: Dispatch<SetStateAction<string>>;
  setProjectID: Dispatch<SetStateAction<string>>;
  addNode: (event: FormEvent<HTMLFormElement>) => void;
  refreshGraphNodes: () => void;
  createTraceLink: (event: FormEvent<HTMLFormElement>) => void;
}) {
  return (
    <div className="content-grid">
      <section className="panel wide" aria-labelledby="trace-heading">
        <div className="panel-header">
          <div>
            <h2 id="trace-heading">Traceability Workbench</h2>
            <p>{nodes.length} visible graph records</p>
          </div>
          <button className="secondary-button" type="button" onClick={refreshGraphNodes} disabled={graphWorkflow.status === "running"}>
            <RefreshCw size={17} aria-hidden="true" />
            Refresh graph
          </button>
        </div>
        <TraceTable nodes={nodes} />
      </section>

      <section className="panel" aria-labelledby="create-heading">
        <div className="panel-header">
          <h2 id="create-heading">Create Node</h2>
        </div>
        <form className="node-form" onSubmit={addNode}>
          <label>
            API URL
            <input value={apiBaseURL} onChange={(event) => setAPIBaseURL(event.target.value)} />
          </label>
          <label>
            Project ID
            <input value={projectID} onChange={(event) => setProjectID(event.target.value)} />
          </label>
          <label>
            Identifier
            <input
              value={draft.id}
              onChange={(event) => setDraft((current) => ({ ...current, id: event.target.value }))}
              placeholder="REQ-NEW-001"
            />
          </label>
          <label>
            Type
            <select value={draft.type} onChange={(event) => setDraft((current) => ({ ...current, type: event.target.value as NodeType }))}>
              {nodeTypes.map((type) => (
                <option key={type} value={type}>
                  {formatType(type)}
                </option>
              ))}
            </select>
          </label>
          <label>
            Title
            <input
              value={draft.title}
              onChange={(event) => setDraft((current) => ({ ...current, title: event.target.value }))}
              placeholder="Short engineering title"
            />
          </label>
          <label>
            Status
            <input
              value={draft.status}
              onChange={(event) => setDraft((current) => ({ ...current, status: event.target.value }))}
              placeholder="draft"
            />
          </label>
          <button className="primary-button" type="submit" disabled={graphWorkflow.status === "running"}>
            <Plus size={17} aria-hidden="true" />
            {graphWorkflow.status === "running" ? "Working" : "Create graph node"}
          </button>
          {graphWorkflow.message ? (
            <div className={`status-banner ${graphWorkflow.status}`} role={graphWorkflow.status === "error" ? "alert" : "status"}>
              {graphWorkflow.message}
            </div>
          ) : null}
        </form>
      </section>

      <section className="panel" aria-labelledby="trace-link-heading">
        <div className="panel-header">
          <h2 id="trace-link-heading">Create Trace Link</h2>
        </div>
        <form className="node-form" onSubmit={createTraceLink}>
          <label>
            Source node ID
            <input
              list="dashboard-graph-node-ids"
              value={traceLinkDraft.srcNodeID}
              onChange={(event) => setTraceLinkDraft((current) => ({ ...current, srcNodeID: event.target.value }))}
              placeholder="Graph node UUID"
            />
          </label>
          <label>
            Relationship
            <select
              value={traceLinkDraft.edgeType}
              onChange={(event) => setTraceLinkDraft((current) => ({ ...current, edgeType: event.target.value }))}
            >
              {traceEdgeTypes.map((edgeType) => (
                <option key={edgeType} value={edgeType}>
                  {formatType(edgeType)}
                </option>
              ))}
            </select>
          </label>
          <label>
            Target node ID
            <input
              list="dashboard-graph-node-ids"
              value={traceLinkDraft.dstNodeID}
              onChange={(event) => setTraceLinkDraft((current) => ({ ...current, dstNodeID: event.target.value }))}
              placeholder="Graph node UUID"
            />
          </label>
          <label>
            Confidence
            <input
              type="number"
              min="0"
              max="1"
              step="0.01"
              value={traceLinkDraft.confidence}
              onChange={(event) => setTraceLinkDraft((current) => ({ ...current, confidence: event.target.value }))}
            />
          </label>
          <label>
            Rationale
            <textarea
              rows={2}
              value={traceLinkDraft.rationale}
              onChange={(event) => setTraceLinkDraft((current) => ({ ...current, rationale: event.target.value }))}
            />
          </label>
          <button className="primary-button" type="submit" disabled={traceLinkWorkflow.status === "running"}>
            <GitBranch size={17} aria-hidden="true" />
            {traceLinkWorkflow.status === "running" ? "Working" : "Create trace link"}
          </button>
          {traceLinkWorkflow.message ? (
            <div className={`status-banner ${traceLinkWorkflow.status}`} role={traceLinkWorkflow.status === "error" ? "alert" : "status"}>
              {traceLinkWorkflow.message}
            </div>
          ) : null}
        </form>
      </section>

      <datalist id="dashboard-graph-node-ids">
        {nodes.flatMap((node) => (node.nodeID ? [<option key={node.nodeID} value={node.nodeID}>{node.id}</option>] : []))}
      </datalist>

      <section className="panel" aria-labelledby="impact-heading">
        <div className="panel-header">
          <h2 id="impact-heading">Highest Impact Items</h2>
        </div>
        <DashboardImpactList />
      </section>

      <ActivityPanel />
    </div>
  );
}

function RequirementsView({
  requirementsList,
  selectedRequirement,
  selectedRequirementID,
  apiBaseURL,
  projectID,
  requirementsWorkflow,
  setSelectedRequirementID,
  setAPIBaseURL,
  setProjectID,
  loadRequirementCoverage
}: {
  requirementsList: RequirementRecord[];
  selectedRequirement: RequirementRecord;
  selectedRequirementID: string;
  apiBaseURL: string;
  projectID: string;
  requirementsWorkflow: APIWorkflowState;
  setSelectedRequirementID: (id: string) => void;
  setAPIBaseURL: (value: string) => void;
  setProjectID: (value: string) => void;
  loadRequirementCoverage: () => void;
}) {
  return (
    <div className="content-grid">
      <section className="panel wide" aria-labelledby="requirements-heading">
        <div className="panel-header">
          <div>
            <h2 id="requirements-heading">Coverage Matrix</h2>
            <p>{requirementsList.length} requirements, {requirementsList.filter((item) => item.coverage !== "complete").length} requiring attention</p>
          </div>
        </div>
        <div className="table-wrap">
          <table>
            <thead>
              <tr>
                <th>Requirement</th>
                <th>Priority</th>
                <th>Status</th>
                <th>Allocation</th>
                <th>Verification</th>
                <th>Evidence</th>
                <th>Coverage</th>
              </tr>
            </thead>
            <tbody>
              {requirementsList.length ? (
                requirementsList.map((requirement) => (
                  <tr className={selectedRequirementID === requirement.id ? "selected-row" : ""} key={requirement.id}>
                    <td>
                      <button className="link-button" type="button" onClick={() => setSelectedRequirementID(requirement.id)}>
                        {requirement.id}
                      </button>
                      <span className="cell-subtitle">{requirement.title}</span>
                    </td>
                    <td>{requirement.priority}</td>
                    <td>{requirement.status}</td>
                    <td>{requirement.allocation.length}</td>
                    <td>{requirement.verification.length}</td>
                    <td>{requirement.evidence.length}</td>
                    <td>
                      <CoverageBadge state={requirement.coverage} />
                    </td>
                  </tr>
                ))
              ) : (
                <tr>
                  <td colSpan={7}>No requirements returned for this project.</td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
      </section>

      <section className="panel" aria-labelledby="requirement-detail-heading">
        <div className="panel-header">
          <div>
            <h2 id="requirement-detail-heading">{selectedRequirement.id}</h2>
            <p>{selectedRequirement.owner} owner</p>
          </div>
          <CoverageBadge state={selectedRequirement.coverage} />
        </div>
        <div className="detail-stack">
          <DetailItem label="Statement" value={selectedRequirement.statement} />
          <DetailItem label="Allocation" value={selectedRequirement.allocation.join(", ") || "None"} />
          <DetailItem label="Verification" value={selectedRequirement.verification.join(", ") || "None"} />
          <DetailItem label="Evidence" value={selectedRequirement.evidence.join(", ") || "None"} />
          <DetailItem label="Gaps" value={selectedRequirement.gaps.join(", ") || "None"} />
          <DetailItem label="Updated" value={selectedRequirement.updatedAt} />
        </div>
        <div className="api-control-box">
          <label>
            API URL
            <input value={apiBaseURL} onChange={(event) => setAPIBaseURL(event.target.value)} />
          </label>
          <label>
            Project ID
            <input value={projectID} onChange={(event) => setProjectID(event.target.value)} />
          </label>
          <button className="primary-button" type="button" onClick={loadRequirementCoverage} disabled={requirementsWorkflow.status === "running"}>
            <ListChecks size={17} aria-hidden="true" />
            {requirementsWorkflow.status === "running" ? "Loading" : "Load API coverage"}
          </button>
          {requirementsWorkflow.message ? (
            <div className={`status-banner ${requirementsWorkflow.status}`} role={requirementsWorkflow.status === "error" ? "alert" : "status"}>
              {requirementsWorkflow.message}
            </div>
          ) : null}
        </div>
      </section>
    </div>
  );
}

function StructureView({
  previews,
  importFileName,
  manifestFileName,
  csvBOMFileName,
  parserRunFileName,
  selectedParserID,
  apiBaseURL,
  projectID,
  importWorkflow,
  setImportFileName,
  setManifestFile,
  setCSVBOMFile,
  setParserRunFile,
  setSelectedParserID,
  setAPIBaseURL,
  setProjectID,
  importDemoProject,
  importManifestFile,
  importCSVBOMFile,
  queueUploadedParserJob,
  refreshParserJobs,
  commitParserPreview,
  createImportPreview
}: {
  previews: ImportPreview[];
  importFileName: string;
  manifestFileName: string;
  csvBOMFileName: string;
  parserRunFileName: string;
  selectedParserID: string;
  apiBaseURL: string;
  projectID: string;
  importWorkflow: APIWorkflowState;
  setImportFileName: (value: string) => void;
  setManifestFile: (value: File | null) => void;
  setCSVBOMFile: (value: File | null) => void;
  setParserRunFile: (value: File | null) => void;
  setSelectedParserID: (value: string) => void;
  setAPIBaseURL: (value: string) => void;
  setProjectID: (value: string) => void;
  importDemoProject: () => void;
  importManifestFile: () => void;
  importCSVBOMFile: () => void;
  queueUploadedParserJob: () => void;
  refreshParserJobs: () => void;
  commitParserPreview: (preview: ImportPreview) => void;
  createImportPreview: (event: FormEvent<HTMLFormElement>) => void;
}) {
  const totalCost = bomItems.reduce((sum, item) => sum + item.quantity * item.unitCost, 0);
  return (
    <div className="content-grid">
      <section className="panel wide" aria-labelledby="bom-heading">
        <div className="panel-header">
          <div>
            <h2 id="bom-heading">BOM Tree</h2>
            <p>{bomItems.length} lines, ${totalCost.toFixed(2)} known cost</p>
          </div>
        </div>
        <div className="table-wrap">
          <table>
            <thead>
              <tr>
                <th>Item</th>
                <th>Part</th>
                <th>Title</th>
                <th>Qty</th>
                <th>Supplier</th>
                <th>Unit cost</th>
                <th>Coverage</th>
              </tr>
            </thead>
            <tbody>
              {bomItems.map((item) => (
                <tr key={`${item.itemNumber}-${item.partNumber}`}>
                  <td>{item.itemNumber}</td>
                  <td className="identifier">{item.partNumber}-{item.revision}</td>
                  <td>{item.title}</td>
                  <td>{item.quantity} {item.unit}</td>
                  <td>{item.supplier}</td>
                  <td>${item.unitCost.toFixed(2)}</td>
                  <td>
                    <CoverageBadge state={item.coverage} />
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </section>

      <section className="panel" aria-labelledby="import-heading">
        <div className="panel-header">
          <h2 id="import-heading">Import Preview</h2>
        </div>
        <form className="node-form" onSubmit={createImportPreview}>
          <label>
            Source file
            <input type="file" onChange={(event) => setImportFileName(event.target.files?.[0]?.name ?? "")} />
          </label>
          <label>
            Parser
            <select value={selectedParserID} onChange={(event) => setSelectedParserID(event.target.value)}>
              {parserOptions.map((option) => (
                <option key={option.id} value={option.id}>
                  {option.label}
                </option>
              ))}
            </select>
          </label>
          <div className="file-chip">{importFileName || parserOptions.find((item) => item.id === selectedParserID)?.accepts}</div>
          <button className="primary-button" type="submit">
            <Upload size={17} aria-hidden="true" />
            Create preview
          </button>
        </form>
        <div className="api-control-box">
          <label>
            API URL
            <input value={apiBaseURL} onChange={(event) => setAPIBaseURL(event.target.value)} />
          </label>
          <label>
            Project ID
            <input value={projectID} onChange={(event) => setProjectID(event.target.value)} />
          </label>
          <label>
            Parser job
            <select value={selectedParserID} onChange={(event) => setSelectedParserID(event.target.value)}>
              {parserOptions.map((option) => (
                <option key={option.id} value={option.id}>
                  {option.label}
                </option>
              ))}
            </select>
          </label>
          <label>
            Parser source
            <input accept={parserOptions.find((item) => item.id === selectedParserID)?.accepts} type="file" onChange={(event) => setParserRunFile(event.target.files?.[0] ?? null)} />
          </label>
          <div className="file-chip">{parserRunFileName || "uploaded artifact parser input"}</div>
          <button className="primary-button" type="button" onClick={queueUploadedParserJob} disabled={importWorkflow.status === "running"}>
            <Upload size={17} aria-hidden="true" />
            Queue parser job
          </button>
          <button className="secondary-button" type="button" onClick={refreshParserJobs} disabled={importWorkflow.status === "running"}>
            <RefreshCw size={17} aria-hidden="true" />
            Refresh parser jobs
          </button>
          <label>
            CSV BOM
            <input accept=".csv,.tsv,text/csv,text/tab-separated-values" type="file" onChange={(event) => setCSVBOMFile(event.target.files?.[0] ?? null)} />
          </label>
          <div className="file-chip">{csvBOMFileName || "csv_bom source file"}</div>
          <button className="primary-button" type="button" onClick={importCSVBOMFile} disabled={importWorkflow.status === "running"}>
            <Upload size={17} aria-hidden="true" />
            Import CSV BOM
          </button>
          <label>
            Import manifest
            <input accept="application/json,.json" type="file" onChange={(event) => setManifestFile(event.target.files?.[0] ?? null)} />
          </label>
          <div className="file-chip">{manifestFileName || "openedt.import_manifest.v1 JSON"}</div>
          <button className="primary-button" type="button" onClick={importManifestFile} disabled={importWorkflow.status === "running"}>
            <Upload size={17} aria-hidden="true" />
            Import manifest
          </button>
          <button className="primary-button" type="button" onClick={importDemoProject} disabled={importWorkflow.status === "running"}>
            <Upload size={17} aria-hidden="true" />
            {importWorkflow.status === "running" ? "Importing" : "Import demo project"}
          </button>
          {importWorkflow.message ? (
            <div className={`status-banner ${importWorkflow.status}`} role={importWorkflow.status === "error" ? "alert" : "status"}>
              {importWorkflow.message}
            </div>
          ) : null}
        </div>
      </section>

      <section className="panel" aria-labelledby="queue-heading">
        <div className="panel-header">
          <h2 id="queue-heading">Parser Queue</h2>
        </div>
        <ImportQueue previews={previews} commitParserPreview={commitParserPreview} disabled={importWorkflow.status === "running"} />
      </section>
    </div>
  );
}

function EvidenceView({
  artifacts,
  artifactLinks,
  evidenceNodes,
  evidenceFileName,
  evidenceArtifactType,
  evidenceNodeID,
  evidenceLinkType,
  evidenceRationale,
  evidenceWorkflow,
  evidenceDownloadingID,
  apiBaseURL,
  projectID,
  setEvidenceFile,
  setEvidenceArtifactType,
  setEvidenceNodeID,
  setEvidenceLinkType,
  setEvidenceRationale,
  setAPIBaseURL,
  setProjectID,
  refreshEvidenceArtifacts,
  uploadEvidenceArtifact,
  downloadEvidenceArtifact
}: {
  artifacts: APIArtifact[];
  artifactLinks: APIArtifactLink[];
  evidenceNodes: TraceNode[];
  evidenceFileName: string;
  evidenceArtifactType: string;
  evidenceNodeID: string;
  evidenceLinkType: string;
  evidenceRationale: string;
  evidenceWorkflow: APIWorkflowState;
  evidenceDownloadingID: string;
  apiBaseURL: string;
  projectID: string;
  setEvidenceFile: (value: File | null) => void;
  setEvidenceArtifactType: (value: string) => void;
  setEvidenceNodeID: (value: string) => void;
  setEvidenceLinkType: (value: string) => void;
  setEvidenceRationale: (value: string) => void;
  setAPIBaseURL: (value: string) => void;
  setProjectID: (value: string) => void;
  refreshEvidenceArtifacts: () => void;
  uploadEvidenceArtifact: (event: FormEvent<HTMLFormElement>) => void;
  downloadEvidenceArtifact: (artifact: APIArtifact) => void;
}) {
  const linkCounts = new Map<string, number>();
  for (const link of artifactLinks) {
    linkCounts.set(link.artifact_id, (linkCounts.get(link.artifact_id) ?? 0) + 1);
  }

  return (
    <div className="content-grid">
      <section className="panel wide" aria-labelledby="artifact-registry-heading">
        <div className="panel-header">
          <div>
            <h2 id="artifact-registry-heading">Artifact Registry</h2>
            <p>{artifacts.length} active artifacts, {artifactLinks.length} graph links</p>
          </div>
          <button
            className="secondary-button"
            type="button"
            onClick={refreshEvidenceArtifacts}
            disabled={evidenceWorkflow.status === "running"}
          >
            <RefreshCw size={17} aria-hidden="true" />
            Refresh
          </button>
        </div>
        <div className="table-wrap">
          <table className="artifact-table">
            <thead>
              <tr>
                <th>File</th>
                <th>Type</th>
                <th>Size</th>
                <th>SHA-256</th>
                <th>Links</th>
                <th>Uploaded</th>
                <th aria-label="Actions" />
              </tr>
            </thead>
            <tbody>
              {artifacts.length ? (
                artifacts.map((artifact) => (
                  <tr key={artifact.id}>
                    <td>
                      <strong>{artifact.file_name}</strong>
                      <span className="cell-subtitle">{artifact.blob?.mime_type || artifact.parser_status}</span>
                    </td>
                    <td>{formatType(artifact.artifact_type)}</td>
                    <td>{bytesLabel(artifact.blob?.byte_size ?? 0)}</td>
                    <td className="artifact-hash" title={artifact.blob?.sha256}>
                      {shortHash(artifact.blob?.sha256)}
                    </td>
                    <td>{linkCounts.get(artifact.id) ?? 0}</td>
                    <td>{dateOnly(artifact.uploaded_at)}</td>
                    <td>
                      <button
                        className="icon-button table-icon-button"
                        type="button"
                        onClick={() => downloadEvidenceArtifact(artifact)}
                        disabled={evidenceDownloadingID === artifact.id}
                        title={`Download ${artifact.file_name}`}
                        aria-label={`Download ${artifact.file_name}`}
                      >
                        {evidenceDownloadingID === artifact.id ? (
                          <RefreshCw size={17} aria-hidden="true" />
                        ) : (
                          <Download size={17} aria-hidden="true" />
                        )}
                      </button>
                    </td>
                  </tr>
                ))
              ) : (
                <tr>
                  <td colSpan={7}>No active artifacts loaded.</td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
      </section>

      <section className="panel" aria-labelledby="artifact-upload-heading">
        <div className="panel-header">
          <h2 id="artifact-upload-heading">Upload Evidence</h2>
        </div>
        <form className="node-form" onSubmit={uploadEvidenceArtifact}>
          <label>
            API URL
            <input value={apiBaseURL} onChange={(event) => setAPIBaseURL(event.target.value)} />
          </label>
          <label>
            Project ID
            <input value={projectID} onChange={(event) => setProjectID(event.target.value)} />
          </label>
          <label>
            Evidence file
            <input type="file" onChange={(event) => setEvidenceFile(event.target.files?.[0] ?? null)} />
          </label>
          <div className="file-chip">{evidenceFileName || "CAD, simulation, test, inspection, or document artifact"}</div>
          <label>
            Artifact type
            <select value={evidenceArtifactType} onChange={(event) => setEvidenceArtifactType(event.target.value)}>
              <option value="generic_document">Generic document</option>
              <option value="simulation_report">Simulation report</option>
              <option value="test_report">Test report</option>
              <option value="inspection_record">Inspection record</option>
              <option value="work_instruction">Work instruction</option>
              <option value="cad">CAD file</option>
              <option value="bom">BOM</option>
            </select>
          </label>
          <label>
            Link to node ID
            <input value={evidenceNodeID} onChange={(event) => setEvidenceNodeID(event.target.value)} placeholder="Optional graph node UUID" />
          </label>
          <label>
            Link type
            <select value={evidenceLinkType} onChange={(event) => setEvidenceLinkType(event.target.value)} disabled={!evidenceNodeID.trim()}>
              <option value="evidence">Evidence</option>
              <option value="reference">Reference</option>
              <option value="simulation_result">Simulation result</option>
              <option value="inspection_record">Inspection record</option>
              <option value="work_instruction">Work instruction</option>
              <option value="source">Source</option>
            </select>
          </label>
          <label>
            Rationale
            <input
              value={evidenceRationale}
              onChange={(event) => setEvidenceRationale(event.target.value)}
              placeholder="Why this artifact supports the target node"
              disabled={!evidenceNodeID.trim()}
            />
          </label>
          <button className="primary-button" type="submit" disabled={evidenceWorkflow.status === "running"}>
            <Upload size={17} aria-hidden="true" />
            {evidenceWorkflow.status === "running" ? "Working" : evidenceNodeID.trim() ? "Upload and link" : "Upload artifact"}
          </button>
          {evidenceWorkflow.message ? (
            <div className={`status-banner ${evidenceWorkflow.status}`} role={evidenceWorkflow.status === "error" ? "alert" : "status"}>
              {evidenceWorkflow.message}
            </div>
          ) : null}
        </form>
      </section>

      <section className="panel" aria-labelledby="evidence-graph-heading">
        <div className="panel-header">
          <div>
            <h2 id="evidence-graph-heading">Evidence Graph Records</h2>
            <p>{evidenceNodes.length} visible simulation, test, inspection, and artifact nodes</p>
          </div>
        </div>
        <CompactNodeList nodes={evidenceNodes} />
      </section>
    </div>
  );
}

function ManufacturingView({
  apiBaseURL,
  projectID,
  setAPIBaseURL,
  setProjectID
}: {
  apiBaseURL: string;
  projectID: string;
  setAPIBaseURL: Dispatch<SetStateAction<string>>;
  setProjectID: Dispatch<SetStateAction<string>>;
}) {
  const [records, setRecords] = useState<APIGraphNode[]>([]);
  const [workflow, setWorkflow] = useState<APIWorkflowState>({ status: "idle", message: "" });
  const [routeDraft, setRouteDraft] = useState({
    partNodeID: "",
    routeKey: "",
    title: "",
    status: "draft",
    description: ""
  });
  const [operations, setOperations] = useState<ManufacturingOperationDraft[]>(() => [createManufacturingOperationDraft(10)]);

  const routeCount = records.filter((node) => node.node_type === "manufacturing_route").length;
  const operationCount = records.filter((node) => node.node_type === "operation").length;
  const inspectionPlanCount = records.filter((node) => node.node_type === "inspection_plan").length;

  function updateOperation(id: string, patch: Partial<ManufacturingOperationDraft>) {
    setOperations((current) => current.map((operation) => (operation.id === id ? { ...operation, ...patch } : operation)));
  }

  function addOperation() {
    setOperations((current) => {
      const maxSequence = current.reduce((maximum, operation) => Math.max(maximum, Number(operation.sequence) || 0), 0);
      return [...current, createManufacturingOperationDraft(maxSequence + 10)];
    });
  }

  function removeOperation(id: string) {
    setOperations((current) => (current.length === 1 ? current : current.filter((operation) => operation.id !== id)));
  }

  async function refreshRecords() {
    const baseURL = normalizeBaseURL(apiBaseURL);
    const trimmedProjectID = projectID.trim();
    if (!baseURL || !trimmedProjectID) {
      setWorkflow({ status: "error", message: "API URL and Project ID are required." });
      return;
    }
    setWorkflow({ status: "running", message: "Refreshing manufacturing records." });
    try {
      const nextRecords = await fetchManufacturingRecords(baseURL, trimmedProjectID, buildOpenEDTHeaders());
      setRecords(nextRecords);
      setWorkflow({ status: "success", message: `Loaded ${nextRecords.length} manufacturing records.` });
    } catch (error) {
      setWorkflow({ status: "error", message: errorMessage(error) });
    }
  }

  async function createRoute(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const baseURL = normalizeBaseURL(apiBaseURL);
    const trimmedProjectID = projectID.trim();
    const trimmedPartNodeID = routeDraft.partNodeID.trim();
    const trimmedRouteKey = routeDraft.routeKey.trim();
    const trimmedTitle = routeDraft.title.trim();
    if (!baseURL || !trimmedProjectID || !trimmedPartNodeID || !trimmedRouteKey || !trimmedTitle) {
      setWorkflow({ status: "error", message: "API URL, Project ID, part node ID, route key, and title are required." });
      return;
    }

    const sequences = operations.map((operation) => Number(operation.sequence));
    if (sequences.some((sequence) => !Number.isInteger(sequence) || sequence <= 0)) {
      setWorkflow({ status: "error", message: "Every operation sequence must be a positive integer." });
      return;
    }
    if (new Set(sequences).size !== sequences.length) {
      setWorkflow({ status: "error", message: "Operation sequences must be unique." });
      return;
    }

    setWorkflow({ status: "running", message: "Creating manufacturing route." });
    try {
      const response = await postJSON<APIManufacturingRouteResponse>(
        `${baseURL}/api/v1/projects/${encodeURIComponent(trimmedProjectID)}/manufacturing-routes`,
        {
          part_node_id: trimmedPartNodeID,
          route_key: trimmedRouteKey,
          title: trimmedTitle,
          status: routeDraft.status.trim() || "draft",
          description: routeDraft.description.trim(),
          operations: operations.map((operation) => ({
            sequence: Number(operation.sequence),
            operation_type: operation.operationType,
            title: operation.title.trim(),
            machine: operation.machine.trim(),
            tool: operation.tool.trim(),
            fixture: operation.fixture.trim(),
            setup: operation.setup.trim(),
            material: operation.material.trim(),
            target_tolerance: operation.targetTolerance.trim(),
            cycle_time_min: optionalNumber(operation.cycleTimeMin),
            inspection_method: operation.inspectionMethod.trim(),
            feature_node_id: operation.featureNodeID.trim(),
            process_capability_cp: optionalNumber(operation.processCapabilityCp),
            process_capability_cpk: optionalNumber(operation.processCapabilityCpk),
            expected_scrap_rate: optionalNumber(operation.expectedScrapRate),
            work_instruction_node_id: operation.workInstructionNodeID.trim()
          }))
        },
        buildOpenEDTHeaders()
      );

      const createdNodes = [
        response.route,
        ...response.operations.flatMap((operation) =>
          operation.inspection_plan ? [operation.operation, operation.inspection_plan] : [operation.operation]
        )
      ];
      const planCount = response.operations.filter((operation) => operation.inspection_plan).length;
      try {
        setRecords(await fetchManufacturingRecords(baseURL, trimmedProjectID, buildOpenEDTHeaders()));
        setWorkflow({
          status: "success",
          message: `Created ${response.route.external_key || response.route.id} with ${response.operations.length} operations and ${planCount} inspection plans.`
        });
      } catch (refreshError) {
        setRecords((current) => mergeManufacturingRecords(current, createdNodes));
        setWorkflow({
          status: "success",
          message: `Route created, but the registry refresh failed: ${errorMessage(refreshError)}`
        });
      }
      setRouteDraft((current) => ({ ...current, routeKey: "", title: "", description: "" }));
      setOperations([createManufacturingOperationDraft(10)]);
    } catch (error) {
      setWorkflow({ status: "error", message: errorMessage(error) });
    }
  }

  return (
    <div className="manufacturing-workspace">
      <section className="panel" aria-labelledby="manufacturing-create-heading">
        <div className="panel-header">
          <div>
            <h2 id="manufacturing-create-heading">Create Manufacturing Route</h2>
            <p>{operations.length} operations</p>
          </div>
          <button className="secondary-button" type="button" onClick={addOperation}>
            <Plus size={17} aria-hidden="true" />
            Add operation
          </button>
        </div>
        <form className="node-form" onSubmit={createRoute}>
          <div className="manufacturing-route-grid">
            <label>
              API URL
              <input value={apiBaseURL} onChange={(event) => setAPIBaseURL(event.target.value)} />
            </label>
            <label>
              Project ID
              <input value={projectID} onChange={(event) => setProjectID(event.target.value)} />
            </label>
            <label>
              Part node ID
              <input
                value={routeDraft.partNodeID}
                onChange={(event) => setRouteDraft((current) => ({ ...current, partNodeID: event.target.value }))}
                placeholder="Part or part revision UUID"
              />
            </label>
            <label>
              Route key
              <input
                value={routeDraft.routeKey}
                onChange={(event) => setRouteDraft((current) => ({ ...current, routeKey: event.target.value }))}
                placeholder="ROUTE-PRT-0008-B"
              />
            </label>
            <label>
              Title
              <input
                value={routeDraft.title}
                onChange={(event) => setRouteDraft((current) => ({ ...current, title: event.target.value }))}
                placeholder="Bracket machining route"
              />
            </label>
            <label>
              Status
              <select value={routeDraft.status} onChange={(event) => setRouteDraft((current) => ({ ...current, status: event.target.value }))}>
                <option value="draft">Draft</option>
                <option value="review">Review</option>
                <option value="approved">Approved</option>
                <option value="released">Released</option>
              </select>
            </label>
          </div>
          <label>
            Description
            <textarea
              value={routeDraft.description}
              onChange={(event) => setRouteDraft((current) => ({ ...current, description: event.target.value }))}
              rows={2}
            />
          </label>

          <div className="operation-editor-list">
            {operations.map((operation, index) => (
              <div className="operation-editor" key={operation.id}>
                <div className="operation-editor-header">
                  <strong>Operation {index + 1}</strong>
                  <button
                    className="icon-button"
                    type="button"
                    onClick={() => removeOperation(operation.id)}
                    disabled={operations.length === 1}
                    title="Remove operation"
                    aria-label={`Remove operation ${index + 1}`}
                  >
                    <Trash2 size={17} aria-hidden="true" />
                  </button>
                </div>
                <div className="operation-primary-grid">
                  <label>
                    Sequence
                    <input
                      type="number"
                      min="1"
                      step="1"
                      value={operation.sequence}
                      onChange={(event) => updateOperation(operation.id, { sequence: event.target.value })}
                    />
                  </label>
                  <label>
                    Operation type
                    <select
                      value={operation.operationType}
                      onChange={(event) => updateOperation(operation.id, { operationType: event.target.value })}
                    >
                      {manufacturingOperationTypes.map((operationType) => (
                        <option key={operationType} value={operationType}>
                          {formatType(operationType)}
                        </option>
                      ))}
                    </select>
                  </label>
                  <label>
                    Title
                    <input value={operation.title} onChange={(event) => updateOperation(operation.id, { title: event.target.value })} />
                  </label>
                  <label>
                    Inspection method
                    <input
                      value={operation.inspectionMethod}
                      onChange={(event) => updateOperation(operation.id, { inspectionMethod: event.target.value })}
                      placeholder="CMM"
                    />
                  </label>
                </div>
                <details className="operation-details">
                  <summary>Process details</summary>
                  <div className="operation-detail-grid">
                    <label>
                      Machine
                      <input value={operation.machine} onChange={(event) => updateOperation(operation.id, { machine: event.target.value })} />
                    </label>
                    <label>
                      Tool
                      <input value={operation.tool} onChange={(event) => updateOperation(operation.id, { tool: event.target.value })} />
                    </label>
                    <label>
                      Fixture
                      <input value={operation.fixture} onChange={(event) => updateOperation(operation.id, { fixture: event.target.value })} />
                    </label>
                    <label>
                      Material
                      <input value={operation.material} onChange={(event) => updateOperation(operation.id, { material: event.target.value })} />
                    </label>
                    <label>
                      Target tolerance
                      <input
                        value={operation.targetTolerance}
                        onChange={(event) => updateOperation(operation.id, { targetTolerance: event.target.value })}
                        placeholder="+/- 0.05 mm"
                      />
                    </label>
                    <label>
                      Cycle time (min)
                      <input
                        type="number"
                        min="0"
                        step="0.1"
                        value={operation.cycleTimeMin}
                        onChange={(event) => updateOperation(operation.id, { cycleTimeMin: event.target.value })}
                      />
                    </label>
                    <label>
                      Feature node ID
                      <input
                        value={operation.featureNodeID}
                        onChange={(event) => updateOperation(operation.id, { featureNodeID: event.target.value })}
                      />
                    </label>
                    <label>
                      Work instruction node ID
                      <input
                        value={operation.workInstructionNodeID}
                        onChange={(event) => updateOperation(operation.id, { workInstructionNodeID: event.target.value })}
                      />
                    </label>
                    <label>
                      Cp
                      <input
                        type="number"
                        min="0"
                        step="0.01"
                        value={operation.processCapabilityCp}
                        onChange={(event) => updateOperation(operation.id, { processCapabilityCp: event.target.value })}
                      />
                    </label>
                    <label>
                      Cpk
                      <input
                        type="number"
                        min="0"
                        step="0.01"
                        value={operation.processCapabilityCpk}
                        onChange={(event) => updateOperation(operation.id, { processCapabilityCpk: event.target.value })}
                      />
                    </label>
                    <label>
                      Expected scrap rate (0-1)
                      <input
                        type="number"
                        min="0"
                        max="1"
                        step="0.01"
                        value={operation.expectedScrapRate}
                        onChange={(event) => updateOperation(operation.id, { expectedScrapRate: event.target.value })}
                      />
                    </label>
                    <label className="operation-setup-field">
                      Setup
                      <textarea
                        rows={2}
                        value={operation.setup}
                        onChange={(event) => updateOperation(operation.id, { setup: event.target.value })}
                      />
                    </label>
                  </div>
                </details>
              </div>
            ))}
          </div>

          <button className="primary-button" type="submit" disabled={workflow.status === "running"}>
            <Factory size={17} aria-hidden="true" />
            {workflow.status === "running" ? "Working" : "Create route"}
          </button>
          {workflow.message ? (
            <div className={`status-banner ${workflow.status}`} role={workflow.status === "error" ? "alert" : "status"}>
              {workflow.message}
            </div>
          ) : null}
        </form>
      </section>

      <section className="panel" aria-labelledby="manufacturing-registry-heading">
        <div className="panel-header">
          <div>
            <h2 id="manufacturing-registry-heading">Manufacturing Registry</h2>
            <p>{routeCount} routes / {operationCount} operations / {inspectionPlanCount} inspection plans</p>
          </div>
          <button className="secondary-button" type="button" onClick={() => void refreshRecords()} disabled={workflow.status === "running"}>
            <RefreshCw size={17} aria-hidden="true" />
            Refresh
          </button>
        </div>
        <div className="table-wrap">
          <table className="manufacturing-table">
            <thead>
              <tr>
                <th>Type</th>
                <th>Identifier</th>
                <th>Title</th>
                <th>Status</th>
                <th>Process</th>
                <th>Created</th>
              </tr>
            </thead>
            <tbody>
              {records.length ? (
                records.map((node) => (
                  <tr key={node.id}>
                    <td>{formatType(node.node_type)}</td>
                    <td>
                      <span className="identifier">{node.external_key || node.id}</span>
                      <span className="cell-subtitle">{node.id}</span>
                    </td>
                    <td>{node.current_revision.title}</td>
                    <td><StatusBadge value={node.current_revision.status} /></td>
                    <td>{manufacturingRecordDetail(node)}</td>
                    <td>{dateOnly(node.created_at)}</td>
                  </tr>
                ))
              ) : (
                <tr>
                  <td colSpan={6}>No manufacturing records loaded.</td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
      </section>
    </div>
  );
}

function BaselinesView({
  apiBaseURL,
  projectID,
  setAPIBaseURL,
  setProjectID
}: {
  apiBaseURL: string;
  projectID: string;
  setAPIBaseURL: Dispatch<SetStateAction<string>>;
  setProjectID: Dispatch<SetStateAction<string>>;
}) {
  const [baselines, setBaselines] = useState<APIBaseline[]>([]);
  const [baselineItems, setBaselineItems] = useState<APIBaselineItem[]>([]);
  const [signatures, setSignatures] = useState<APIBaselineSignature[]>([]);
  const [workflow, setWorkflow] = useState<APIWorkflowState>({ status: "idle", message: "" });
  const [compareWorkflow, setCompareWorkflow] = useState<APIWorkflowState>({ status: "idle", message: "" });
  const [reviewWorkflow, setReviewWorkflow] = useState<APIWorkflowState>({ status: "idle", message: "" });
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [baselineType, setBaselineType] = useState("design_review");
  const [sourceBaselineID, setSourceBaselineID] = useState("");
  const [targetBaselineID, setTargetBaselineID] = useState("");
  const [reviewDecision, setReviewDecision] = useState("approved");
  const [reviewComment, setReviewComment] = useState("");
  const [comparison, setComparison] = useState<APIBaselineCompareResponse | null>(null);

  const comparisonRows = comparison
    ? [
        ...comparison.added.map((item) => ({ ...item, change: "added" })),
        ...comparison.removed.map((item) => ({ ...item, change: "removed" })),
        ...comparison.changed.map((item) => ({ ...item, change: "changed" }))
      ]
    : [];

  function applyBaselineManifest(manifest: APIBaselineManifest) {
    setBaselines(manifest.baselines);
    setBaselineItems(manifest.baseline_items);
    setSignatures(manifest.baseline_signatures);
    setSourceBaselineID((current) => (manifest.baselines.some((baseline) => baseline.id === current) ? current : manifest.baselines[0]?.id ?? ""));
    setTargetBaselineID((current) => {
      if (manifest.baselines.some((baseline) => baseline.id === current)) {
        return current;
      }
      return manifest.baselines[1]?.id ?? manifest.baselines[0]?.id ?? "";
    });
  }

  async function refreshBaselines() {
    const baseURL = normalizeBaseURL(apiBaseURL);
    const trimmedProjectID = projectID.trim();
    if (!baseURL || !trimmedProjectID) {
      setWorkflow({ status: "error", message: "API URL and Project ID are required." });
      return;
    }
    setWorkflow({ status: "running", message: "Refreshing baseline registry." });
    try {
      const manifest = await fetchBaselineManifest(baseURL, trimmedProjectID, buildOpenEDTHeaders());
      applyBaselineManifest(manifest);
      setWorkflow({ status: "success", message: `Loaded ${manifest.baselines.length} baselines.` });
    } catch (error) {
      setWorkflow({ status: "error", message: errorMessage(error) });
    }
  }

  async function createBaseline(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const baseURL = normalizeBaseURL(apiBaseURL);
    const trimmedProjectID = projectID.trim();
    if (!baseURL || !trimmedProjectID || !name.trim()) {
      setWorkflow({ status: "error", message: "API URL, Project ID, and baseline name are required." });
      return;
    }
    setWorkflow({ status: "running", message: "Creating immutable baseline." });
    try {
      const baseline = await postJSON<APIBaseline>(
        `${baseURL}/api/v1/projects/${encodeURIComponent(trimmedProjectID)}/baselines`,
        { name: name.trim(), description: description.trim(), baseline_type: baselineType },
        buildOpenEDTHeaders()
      );
      try {
        const manifest = await fetchBaselineManifest(baseURL, trimmedProjectID, buildOpenEDTHeaders());
        applyBaselineManifest(manifest);
      } catch (refreshError) {
        setBaselines((current) => [baseline, ...current.filter((item) => item.id !== baseline.id)]);
        setBaselineItems((current) => [...(baseline.items ?? []), ...current]);
        setWorkflow({ status: "success", message: `Baseline created, but registry refresh failed: ${errorMessage(refreshError)}` });
        setName("");
        setDescription("");
        setSourceBaselineID(baseline.id);
        return;
      }
      setName("");
      setDescription("");
      setSourceBaselineID(baseline.id);
      setWorkflow({ status: "success", message: `Created locked baseline ${baseline.name} with ${baseline.items?.length ?? 0} items.` });
    } catch (error) {
      setWorkflow({ status: "error", message: errorMessage(error) });
    }
  }

  async function compareBaselines(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const baseURL = normalizeBaseURL(apiBaseURL);
    const trimmedProjectID = projectID.trim();
    if (!baseURL || !trimmedProjectID || !sourceBaselineID || !targetBaselineID) {
      setCompareWorkflow({ status: "error", message: "Source and target baselines are required." });
      return;
    }
    if (sourceBaselineID === targetBaselineID) {
      setCompareWorkflow({ status: "error", message: "Select two different baselines." });
      return;
    }
    setComparison(null);
    setCompareWorkflow({ status: "running", message: "Comparing immutable snapshots." });
    try {
      const result = await getJSON<APIBaselineCompareResponse>(
        `${baseURL}/api/v1/projects/${encodeURIComponent(trimmedProjectID)}/baselines/${encodeURIComponent(sourceBaselineID)}/compare?target_baseline_id=${encodeURIComponent(targetBaselineID)}`,
        buildOpenEDTHeaders()
      );
      setComparison(result);
      setCompareWorkflow({
        status: "success",
        message: `${result.summary.added ?? 0} added, ${result.summary.removed ?? 0} removed, ${result.summary.changed ?? 0} changed.`
      });
    } catch (error) {
      setCompareWorkflow({ status: "error", message: errorMessage(error) });
    }
  }

  async function signBaseline(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const baseURL = normalizeBaseURL(apiBaseURL);
    const trimmedProjectID = projectID.trim();
    if (!baseURL || !trimmedProjectID || !sourceBaselineID) {
      setReviewWorkflow({ status: "error", message: "Select a baseline to review." });
      return;
    }
    setReviewWorkflow({ status: "running", message: "Recording review decision." });
    try {
      const signature = await postJSON<APIBaselineSignature>(
        `${baseURL}/api/v1/projects/${encodeURIComponent(trimmedProjectID)}/baselines/${encodeURIComponent(sourceBaselineID)}/sign`,
        { decision: reviewDecision, comment: reviewComment.trim() },
        buildOpenEDTHeaders()
      );
      setSignatures((current) => [signature, ...current.filter((item) => item.id !== signature.id)]);
      setReviewComment("");
      setReviewWorkflow({ status: "success", message: `Baseline ${reviewDecision}.` });
    } catch (error) {
      setReviewWorkflow({ status: "error", message: errorMessage(error) });
    }
  }

  return (
    <div className="baseline-workspace">
      <section className="panel" aria-labelledby="baseline-registry-heading">
        <div className="panel-header">
          <div>
            <h2 id="baseline-registry-heading">Baseline Registry</h2>
            <p>{baselines.length} immutable snapshots / {signatures.length} review signatures</p>
          </div>
          <button className="secondary-button" type="button" onClick={() => void refreshBaselines()} disabled={workflow.status === "running"}>
            <RefreshCw size={17} aria-hidden="true" />
            Refresh
          </button>
        </div>
        <div className="table-wrap">
          <table className="baseline-table">
            <thead>
              <tr>
                <th>Name</th>
                <th>Type</th>
                <th>Locked</th>
                <th>Items</th>
                <th>Reviews</th>
                <th>Created</th>
              </tr>
            </thead>
            <tbody>
              {baselines.length ? (
                baselines.map((baseline) => (
                  <tr key={baseline.id}>
                    <td>
                      <strong>{baseline.name}</strong>
                      <span className="cell-subtitle">{baseline.id}</span>
                    </td>
                    <td>{formatType(baseline.baseline_type)}</td>
                    <td>{baseline.locked ? <LockKeyhole size={17} aria-label="Locked" /> : "No"}</td>
                    <td>{baselineItems.filter((item) => item.baseline_id === baseline.id).length || baseline.items?.length || 0}</td>
                    <td>{signatures.filter((signature) => signature.baseline_id === baseline.id).length}</td>
                    <td>{dateOnly(baseline.created_at)}</td>
                  </tr>
                ))
              ) : (
                <tr>
                  <td colSpan={6}>No baselines loaded.</td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
        {workflow.message ? (
          <div className={`status-banner ${workflow.status} baseline-status`} role={workflow.status === "error" ? "alert" : "status"}>
            {workflow.message}
          </div>
        ) : null}
      </section>

      <div className="baseline-control-grid">
        <section className="panel" aria-labelledby="baseline-create-heading">
          <div className="panel-header">
            <h2 id="baseline-create-heading">Create Baseline</h2>
          </div>
          <form className="node-form" onSubmit={createBaseline}>
            <label>
              API URL
              <input value={apiBaseURL} onChange={(event) => setAPIBaseURL(event.target.value)} />
            </label>
            <label>
              Project ID
              <input value={projectID} onChange={(event) => setProjectID(event.target.value)} />
            </label>
            <label>
              Name
              <input value={name} onChange={(event) => setName(event.target.value)} placeholder="Prototype Review A" />
            </label>
            <label>
              Type
              <select value={baselineType} onChange={(event) => setBaselineType(event.target.value)}>
                <option value="concept_review">Concept review</option>
                <option value="prototype_review">Prototype review</option>
                <option value="design_review">Design review</option>
                <option value="manufacturing_release">Manufacturing release</option>
                <option value="customer_release">Customer release</option>
                <option value="audit_snapshot">Audit snapshot</option>
              </select>
            </label>
            <label>
              Description
              <textarea rows={2} value={description} onChange={(event) => setDescription(event.target.value)} />
            </label>
            <button className="primary-button" type="submit" disabled={workflow.status === "running"}>
              <LockKeyhole size={17} aria-hidden="true" />
              {workflow.status === "running" ? "Working" : "Create baseline"}
            </button>
          </form>
        </section>

        <section className="panel" aria-labelledby="baseline-compare-heading">
          <div className="panel-header">
            <h2 id="baseline-compare-heading">Compare Baselines</h2>
          </div>
          <form className="node-form" onSubmit={compareBaselines}>
            <label>
              Source
              <select value={sourceBaselineID} onChange={(event) => setSourceBaselineID(event.target.value)}>
                <option value="">Select baseline</option>
                {baselines.map((baseline) => <option key={baseline.id} value={baseline.id}>{baseline.name}</option>)}
              </select>
            </label>
            <label>
              Target
              <select value={targetBaselineID} onChange={(event) => setTargetBaselineID(event.target.value)}>
                <option value="">Select baseline</option>
                {baselines.map((baseline) => <option key={baseline.id} value={baseline.id}>{baseline.name}</option>)}
              </select>
            </label>
            <button className="primary-button" type="submit" disabled={compareWorkflow.status === "running" || baselines.length < 2}>
              <GitCompareArrows size={17} aria-hidden="true" />
              {compareWorkflow.status === "running" ? "Comparing" : "Compare"}
            </button>
            {compareWorkflow.message ? (
              <div className={`status-banner ${compareWorkflow.status}`} role={compareWorkflow.status === "error" ? "alert" : "status"}>
                {compareWorkflow.message}
              </div>
            ) : null}
          </form>
        </section>

        <section className="panel" aria-labelledby="baseline-review-heading">
          <div className="panel-header">
            <h2 id="baseline-review-heading">Review Baseline</h2>
          </div>
          <form className="node-form" onSubmit={signBaseline}>
            <label>
              Baseline
              <select value={sourceBaselineID} onChange={(event) => setSourceBaselineID(event.target.value)}>
                <option value="">Select baseline</option>
                {baselines.map((baseline) => <option key={baseline.id} value={baseline.id}>{baseline.name}</option>)}
              </select>
            </label>
            <label>
              Decision
              <select value={reviewDecision} onChange={(event) => setReviewDecision(event.target.value)}>
                <option value="approved">Approved</option>
                <option value="rejected">Rejected</option>
              </select>
            </label>
            <label>
              Comment
              <textarea rows={2} value={reviewComment} onChange={(event) => setReviewComment(event.target.value)} />
            </label>
            <button className="primary-button" type="submit" disabled={reviewWorkflow.status === "running" || !sourceBaselineID}>
              <ShieldCheck size={17} aria-hidden="true" />
              {reviewWorkflow.status === "running" ? "Recording" : "Record decision"}
            </button>
            {reviewWorkflow.message ? (
              <div className={`status-banner ${reviewWorkflow.status}`} role={reviewWorkflow.status === "error" ? "alert" : "status"}>
                {reviewWorkflow.message}
              </div>
            ) : null}
          </form>
        </section>
      </div>

      {comparison ? (
        <section className="panel" aria-labelledby="baseline-diff-heading">
          <div className="panel-header">
            <div>
              <h2 id="baseline-diff-heading">Comparison Results</h2>
              <p>{comparison.source_baseline.name} to {comparison.target_baseline.name}</p>
            </div>
          </div>
          <div className="impact-summary" aria-label="Baseline comparison summary">
            {[
              ["Source items", comparison.summary.source_items ?? 0],
              ["Target items", comparison.summary.target_items ?? 0],
              ["Added", comparison.summary.added ?? 0],
              ["Removed", comparison.summary.removed ?? 0],
              ["Changed", comparison.summary.changed ?? 0]
            ].map(([label, value]) => (
              <div className="impact-summary-item" key={label}>
                <span>{label}</span>
                <strong>{value}</strong>
              </div>
            ))}
          </div>
          <div className="table-wrap">
            <table className="baseline-diff-table">
              <thead>
                <tr>
                  <th>Change</th>
                  <th>Item type</th>
                  <th>Item ID</th>
                  <th>From revision</th>
                  <th>To revision</th>
                </tr>
              </thead>
              <tbody>
                {comparisonRows.length ? (
                  comparisonRows.map((item) => (
                    <tr key={`${item.change}-${item.item_type}-${item.item_id}`}>
                      <td><span className={`change-badge ${item.change}`}>{formatType(item.change)}</span></td>
                      <td>{formatType(item.item_type)}</td>
                      <td className="artifact-hash">{item.item_id}</td>
                      <td className="artifact-hash">{item.from_revision_id || "n/a"}</td>
                      <td className="artifact-hash">{item.to_revision_id || "n/a"}</td>
                    </tr>
                  ))
                ) : (
                  <tr>
                    <td colSpan={5}>No added, removed, or changed items.</td>
                  </tr>
                )}
              </tbody>
            </table>
          </div>
        </section>
      ) : null}
    </div>
  );
}

function QualityView({
  apiBaseURL,
  projectID,
  setAPIBaseURL,
  setProjectID
}: {
  apiBaseURL: string;
  projectID: string;
  setAPIBaseURL: Dispatch<SetStateAction<string>>;
  setProjectID: Dispatch<SetStateAction<string>>;
}) {
  const [report, setReport] = useState<APIQualitySummaryReport | null>(null);
  const [workflow, setWorkflow] = useState<APIWorkflowState>({ status: "idle", message: "" });
  const [recordWorkflow, setRecordWorkflow] = useState<APIWorkflowState>({ status: "idle", message: "" });
  const [draft, setDraft] = useState({
    inspectionPlanNodeID: "",
    featureNodeID: "",
    operationNodeID: "",
    resultKey: "",
    title: "",
    result: "computed",
    partNumber: "",
    revision: "",
    featureID: "",
    nominal: "",
    lowerTolerance: "",
    upperTolerance: "",
    measured: "",
    unit: "mm",
    machine: "",
    operator: "",
    measuredAt: ""
  });

  const failureRows = report
    ? [
        ...report.failures_by_part_revision.map((bucket) => ({ ...bucket, scope: "Part revision" })),
        ...report.failures_by_feature.map((bucket) => ({ ...bucket, scope: "Feature" })),
        ...report.failures_by_operation.map((bucket) => ({ ...bucket, scope: "Operation" }))
      ]
    : [];

  async function refreshQuality() {
    const baseURL = normalizeBaseURL(apiBaseURL);
    const trimmedProjectID = projectID.trim();
    if (!baseURL || !trimmedProjectID) {
      setWorkflow({ status: "error", message: "API URL and Project ID are required." });
      return;
    }
    setWorkflow({ status: "running", message: "Refreshing quality summary." });
    try {
      const nextReport = await getJSON<APIQualitySummaryReport>(
        `${baseURL}/api/v1/projects/${encodeURIComponent(trimmedProjectID)}/quality/summary`,
        buildOpenEDTHeaders()
      );
      setReport(nextReport);
      setWorkflow({ status: "success", message: `Loaded ${nextReport.summary.total_inspection_results ?? 0} inspection results.` });
    } catch (error) {
      setWorkflow({ status: "error", message: errorMessage(error) });
    }
  }

  async function recordInspectionResult(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const baseURL = normalizeBaseURL(apiBaseURL);
    const trimmedProjectID = projectID.trim();
    if (!baseURL || !trimmedProjectID || !draft.inspectionPlanNodeID.trim() || !draft.resultKey.trim()) {
      setRecordWorkflow({ status: "error", message: "API URL, Project ID, inspection plan node ID, and result key are required." });
      return;
    }
    if (
      draft.result === "computed" &&
      [draft.nominal, draft.lowerTolerance, draft.upperTolerance, draft.measured].some((value) => !value.trim())
    ) {
      setRecordWorkflow({ status: "error", message: "Computed results require nominal, both tolerances, and measured value." });
      return;
    }
    let measuredAt = "";
    if (draft.measuredAt) {
      const parsed = new Date(draft.measuredAt);
      if (Number.isNaN(parsed.getTime())) {
        setRecordWorkflow({ status: "error", message: "Measured at must be a valid date and time." });
        return;
      }
      measuredAt = parsed.toISOString();
    }

    setRecordWorkflow({ status: "running", message: "Recording inspection result." });
    try {
      const response = await postJSON<APIInspectionResultResponse>(
        `${baseURL}/api/v1/projects/${encodeURIComponent(trimmedProjectID)}/inspection-results`,
        {
          inspection_plan_node_id: draft.inspectionPlanNodeID.trim(),
          feature_node_id: draft.featureNodeID.trim(),
          operation_node_id: draft.operationNodeID.trim(),
          result_key: draft.resultKey.trim(),
          title: draft.title.trim(),
          result: draft.result === "computed" ? undefined : draft.result,
          part_number: draft.partNumber.trim(),
          revision: draft.revision.trim(),
          feature_id: draft.featureID.trim(),
          nominal: optionalNumber(draft.nominal),
          lower_tol: optionalNumber(draft.lowerTolerance),
          upper_tol: optionalNumber(draft.upperTolerance),
          measured: optionalNumber(draft.measured),
          unit: draft.unit.trim(),
          machine: draft.machine.trim(),
          operator: draft.operator.trim(),
          measured_at: measuredAt
        },
        buildOpenEDTHeaders()
      );
      try {
        setReport(
          await getJSON<APIQualitySummaryReport>(
            `${baseURL}/api/v1/projects/${encodeURIComponent(trimmedProjectID)}/quality/summary`,
            buildOpenEDTHeaders()
          )
        );
        setRecordWorkflow({
          status: "success",
          message: response.nonconformity
            ? `Recorded ${response.result.external_key || response.result.id}; an open nonconformity was created.`
            : `Recorded ${response.result.external_key || response.result.id}.`
        });
      } catch (refreshError) {
        setRecordWorkflow({
          status: "success",
          message: `Inspection result recorded, but quality refresh failed: ${errorMessage(refreshError)}`
        });
      }
      setDraft((current) => ({
        ...current,
        resultKey: "",
        title: "",
        measured: "",
        measuredAt: ""
      }));
    } catch (error) {
      setRecordWorkflow({ status: "error", message: errorMessage(error) });
    }
  }

  return (
    <div className="quality-workspace">
      <div className="content-grid">
        <section className="panel wide" aria-labelledby="quality-heading">
          <div className="panel-header">
            <div>
              <h2 id="quality-heading">Quality Summary</h2>
              <p>{report ? `${report.summary.failed_inspection_results ?? 0} failed / ${report.summary.open_nonconformities ?? 0} open nonconformities` : "No API summary loaded"}</p>
            </div>
            <button className="secondary-button" type="button" onClick={() => void refreshQuality()} disabled={workflow.status === "running"}>
              <RefreshCw size={17} aria-hidden="true" />
              Refresh
            </button>
          </div>
          <div className="quality-metrics">
            {[
              ["Inspection results", report?.summary.total_inspection_results ?? 0],
              ["Passed", report?.summary.passed_inspection_results ?? 0],
              ["Failed", report?.summary.failed_inspection_results ?? 0],
              ["Covered features", report?.summary.features_with_inspection_results ?? 0],
              ["Open NCs", report?.summary.open_nonconformities ?? 0]
            ].map(([label, value]) => (
              <div className="impact-summary-item" key={label}>
                <span>{label}</span>
                <strong>{value}</strong>
              </div>
            ))}
          </div>
          {workflow.message ? (
            <div className={`status-banner ${workflow.status}`} role={workflow.status === "error" ? "alert" : "status"}>
              {workflow.message}
            </div>
          ) : null}
        </section>

        <section className="panel" aria-labelledby="inspection-record-heading">
          <div className="panel-header">
            <h2 id="inspection-record-heading">Record Inspection Result</h2>
          </div>
          <form className="node-form" onSubmit={recordInspectionResult}>
            <label>
              API URL
              <input value={apiBaseURL} onChange={(event) => setAPIBaseURL(event.target.value)} />
            </label>
            <label>
              Project ID
              <input value={projectID} onChange={(event) => setProjectID(event.target.value)} />
            </label>
            <label>
              Inspection plan node ID
              <input value={draft.inspectionPlanNodeID} onChange={(event) => setDraft((current) => ({ ...current, inspectionPlanNodeID: event.target.value }))} />
            </label>
            <label>
              Result key
              <input value={draft.resultKey} onChange={(event) => setDraft((current) => ({ ...current, resultKey: event.target.value }))} placeholder="INS-0031-WIDTH-03" />
            </label>
            <label>
              Result
              <select value={draft.result} onChange={(event) => setDraft((current) => ({ ...current, result: event.target.value }))}>
                <option value="computed">Computed</option>
                <option value="pass">Pass</option>
                <option value="fail">Fail</option>
                <option value="pending">Pending</option>
              </select>
            </label>
            <div className="inspection-measurement-grid">
              <label>
                Nominal
                <input type="number" step="any" value={draft.nominal} onChange={(event) => setDraft((current) => ({ ...current, nominal: event.target.value }))} />
              </label>
              <label>
                Lower tolerance
                <input type="number" step="any" value={draft.lowerTolerance} onChange={(event) => setDraft((current) => ({ ...current, lowerTolerance: event.target.value }))} />
              </label>
              <label>
                Upper tolerance
                <input type="number" step="any" value={draft.upperTolerance} onChange={(event) => setDraft((current) => ({ ...current, upperTolerance: event.target.value }))} />
              </label>
              <label>
                Measured
                <input type="number" step="any" value={draft.measured} onChange={(event) => setDraft((current) => ({ ...current, measured: event.target.value }))} />
              </label>
            </div>
            <details className="operation-details">
              <summary>Inspection context</summary>
              <div className="inspection-context-grid">
                <label>
                  Title
                  <input value={draft.title} onChange={(event) => setDraft((current) => ({ ...current, title: event.target.value }))} />
                </label>
                <label>
                  Part number
                  <input value={draft.partNumber} onChange={(event) => setDraft((current) => ({ ...current, partNumber: event.target.value }))} />
                </label>
                <label>
                  Revision
                  <input value={draft.revision} onChange={(event) => setDraft((current) => ({ ...current, revision: event.target.value }))} />
                </label>
                <label>
                  Feature ID
                  <input value={draft.featureID} onChange={(event) => setDraft((current) => ({ ...current, featureID: event.target.value }))} />
                </label>
                <label>
                  Feature node ID
                  <input value={draft.featureNodeID} onChange={(event) => setDraft((current) => ({ ...current, featureNodeID: event.target.value }))} />
                </label>
                <label>
                  Operation node ID
                  <input value={draft.operationNodeID} onChange={(event) => setDraft((current) => ({ ...current, operationNodeID: event.target.value }))} />
                </label>
                <label>
                  Unit
                  <input value={draft.unit} onChange={(event) => setDraft((current) => ({ ...current, unit: event.target.value }))} />
                </label>
                <label>
                  Machine
                  <input value={draft.machine} onChange={(event) => setDraft((current) => ({ ...current, machine: event.target.value }))} />
                </label>
                <label>
                  Operator
                  <input value={draft.operator} onChange={(event) => setDraft((current) => ({ ...current, operator: event.target.value }))} />
                </label>
                <label>
                  Measured at
                  <input type="datetime-local" value={draft.measuredAt} onChange={(event) => setDraft((current) => ({ ...current, measuredAt: event.target.value }))} />
                </label>
              </div>
            </details>
            <button className="primary-button" type="submit" disabled={recordWorkflow.status === "running"}>
              <ClipboardCheck size={17} aria-hidden="true" />
              {recordWorkflow.status === "running" ? "Recording" : "Record result"}
            </button>
            {recordWorkflow.message ? (
              <div className={`status-banner ${recordWorkflow.status}`} role={recordWorkflow.status === "error" ? "alert" : "status"}>
                {recordWorkflow.message}
              </div>
            ) : null}
          </form>
        </section>
      </div>

      <section className="panel" aria-labelledby="quality-failures-heading">
        <div className="panel-header">
          <div>
            <h2 id="quality-failures-heading">Failure Concentration</h2>
            <p>{failureRows.length} affected part, feature, and operation buckets</p>
          </div>
        </div>
        <div className="table-wrap">
          <table className="quality-table">
            <thead><tr><th>Scope</th><th>Identifier</th><th>Title</th><th>Status</th><th>Failures</th></tr></thead>
            <tbody>
              {failureRows.length ? failureRows.map((bucket) => (
                <tr key={`${bucket.scope}-${bucket.key}`}>
                  <td>{bucket.scope}</td>
                  <td className="identifier">{bucket.external_key || bucket.part_number || bucket.node_id || bucket.key}</td>
                  <td>{bucket.title}</td>
                  <td>{bucket.status ? <StatusBadge value={bucket.status} /> : "n/a"}</td>
                  <td>{bucket.count}</td>
                </tr>
              )) : <tr><td colSpan={5}>No failed-inspection buckets loaded.</td></tr>}
            </tbody>
          </table>
        </div>
      </section>

      <div className="quality-detail-grid">
        <section className="panel" aria-labelledby="feature-coverage-heading">
          <div className="panel-header"><h2 id="feature-coverage-heading">Feature Inspection Coverage</h2></div>
          <div className="table-wrap">
            <table className="quality-table">
              <thead><tr><th>Feature</th><th>Coverage</th><th>Plans</th><th>Results</th><th>Failed</th></tr></thead>
              <tbody>
                {report?.feature_inspection_coverage.length ? report.feature_inspection_coverage.map((feature) => (
                  <tr key={feature.feature_id}>
                    <td><strong>{feature.external_key || feature.feature_id}</strong><span className="cell-subtitle">{feature.title}</span></td>
                    <td><QualityCoverageBadge value={feature.coverage} /></td>
                    <td>{feature.inspection_plan_count}</td><td>{feature.inspection_result_count}</td><td>{feature.failed_inspection_count}</td>
                  </tr>
                )) : <tr><td colSpan={5}>No feature coverage loaded.</td></tr>}
              </tbody>
            </table>
          </div>
        </section>

        <section className="panel" aria-labelledby="nonconformities-heading">
          <div className="panel-header"><h2 id="nonconformities-heading">Open Nonconformities</h2></div>
          <div className="table-wrap">
            <table className="quality-table">
              <thead><tr><th>Identifier</th><th>Title</th><th>Status</th><th>Targets</th></tr></thead>
              <tbody>
                {report?.open_nonconformities.length ? report.open_nonconformities.map((item) => (
                  <tr key={item.nonconformity_id}>
                    <td className="identifier">{item.external_key || item.nonconformity_id}</td>
                    <td>{item.title}</td>
                    <td><StatusBadge value={item.status} /></td>
                    <td>{item.target_nodes.map((target) => target.external_key || target.title).join(", ") || "n/a"}</td>
                  </tr>
                )) : <tr><td colSpan={4}>No open nonconformities loaded.</td></tr>}
              </tbody>
            </table>
          </div>
        </section>
      </div>

      <section className="panel" aria-labelledby="failed-requirements-heading">
        <div className="panel-header"><h2 id="failed-requirements-heading">Requirements With Failed Inspections</h2></div>
        <div className="table-wrap">
          <table className="quality-table">
            <thead><tr><th>Requirement</th><th>Title</th><th>Status</th><th>Failed inspections</th><th>Open NCs</th></tr></thead>
            <tbody>
              {report?.requirements_with_failed_inspections.length ? report.requirements_with_failed_inspections.map((requirement) => (
                <tr key={requirement.requirement_id}>
                  <td className="identifier">{requirement.external_key || requirement.requirement_id}</td>
                  <td>{requirement.title}</td><td><StatusBadge value={requirement.status} /></td>
                  <td>{requirement.failed_inspection_count}</td><td>{requirement.open_nonconformity_count}</td>
                </tr>
              )) : <tr><td colSpan={5}>No requirements with failed inspections loaded.</td></tr>}
            </tbody>
          </table>
        </div>
      </section>
    </div>
  );
}

function ImpactView({
  impactStartID,
  impactDepth,
  impactDirection,
  impactIncludedEdgeTypes,
  impactRiskWeighting,
  impactResult,
  impactWorkflow,
  impactExportWorkflow,
  apiBaseURL,
  projectID,
  setImpactStartID,
  setImpactDepth,
  setImpactDirection,
  setImpactRiskWeighting,
  setAPIBaseURL,
  setProjectID,
  toggleImpactEdgeType,
  runImpact,
  prepareImpactExport
}: {
  impactStartID: string;
  impactDepth: number;
  impactDirection: ImpactDirection;
  impactIncludedEdgeTypes: string[];
  impactRiskWeighting: boolean;
  impactResult: APIImpactResponse | null;
  impactWorkflow: APIWorkflowState;
  impactExportWorkflow: ExportWorkflowState;
  apiBaseURL: string;
  projectID: string;
  setImpactStartID: (value: string) => void;
  setImpactDepth: (value: number) => void;
  setImpactDirection: (value: ImpactDirection) => void;
  setImpactRiskWeighting: (value: boolean) => void;
  setAPIBaseURL: (value: string) => void;
  setProjectID: (value: string) => void;
  toggleImpactEdgeType: (edgeType: string) => void;
  runImpact: (event: FormEvent<HTMLFormElement>) => void;
  prepareImpactExport: () => void;
}) {
  const summaryItems = impactResult
    ? [
        ["Impacted", impactResult.summary.total_impacted ?? impactResult.impacts.length],
        ["Verification gaps", impactResult.summary.verification_gaps ?? 0],
        ["Operations", impactResult.summary.operations ?? 0],
        ["Inspections", impactResult.summary.inspections ?? 0]
      ]
    : [];
  return (
    <div className="content-grid">
      <section className="panel" aria-labelledby="impact-run-heading">
        <div className="panel-header">
          <h2 id="impact-run-heading">Impact Run</h2>
        </div>
        <form className="node-form" onSubmit={runImpact}>
          <label>
            API URL
            <input value={apiBaseURL} onChange={(event) => setAPIBaseURL(event.target.value)} />
          </label>
          <label>
            Project ID
            <input value={projectID} onChange={(event) => setProjectID(event.target.value)} />
          </label>
          <label>
            Start node ID
            <input value={impactStartID} onChange={(event) => setImpactStartID(event.target.value)} placeholder="Graph node UUID" />
          </label>
          <label>
            Max depth
            <input
              min="1"
              max="8"
              type="number"
              value={impactDepth}
              onChange={(event) => setImpactDepth(clampImpactDepth(Number(event.target.value)))}
            />
          </label>
          <label>
            Direction
            <select value={impactDirection} onChange={(event) => setImpactDirection(event.target.value as ImpactDirection)}>
              <option value="both">Both</option>
              <option value="out">Downstream</option>
              <option value="in">Upstream</option>
            </select>
          </label>
          <div className="check-grid" aria-label="Included edge types">
            {impactEdgeTypes.map((edgeType) => (
              <label key={edgeType}>
                <input
                  type="checkbox"
                  checked={impactIncludedEdgeTypes.includes(edgeType)}
                  onChange={() => toggleImpactEdgeType(edgeType)}
                />
                {edgeType}
              </label>
            ))}
          </div>
          <label className="toggle-control">
            <input
              type="checkbox"
              checked={impactRiskWeighting}
              onChange={(event) => setImpactRiskWeighting(event.target.checked)}
            />
            Risk weighting
          </label>
          <button className="primary-button" type="submit" disabled={impactWorkflow.status === "running"}>
            <GitBranch size={17} aria-hidden="true" />
            {impactWorkflow.status === "running" ? "Analyzing" : "Analyze impact"}
          </button>
          {impactWorkflow.message ? (
            <div className={`status-banner ${impactWorkflow.status}`} role={impactWorkflow.status === "error" ? "alert" : "status"}>
              {impactWorkflow.message}
            </div>
          ) : null}
        </form>
      </section>
      <section className="panel wide" aria-labelledby="impact-results-heading">
        <div className="panel-header">
          <div>
            <h2 id="impact-results-heading">Impact Results</h2>
            <p>
              {impactResult
                ? `${impactResult.start_node.external_key || impactResult.start_node.id}, depth ${impactDepth}, ${formatType(impactDirection)}`
                : "No API impact run loaded"}
            </p>
          </div>
          <button
            className="secondary-button"
            type="button"
            onClick={prepareImpactExport}
            disabled={!impactResult || impactExportWorkflow.status === "running"}
          >
            <Download size={17} aria-hidden="true" />
            {impactExportWorkflow.status === "running" ? "Preparing" : "Export report"}
          </button>
        </div>
        {impactResult ? (
          <>
            <div className="impact-summary" aria-label="Impact summary">
              {summaryItems.map(([label, value]) => (
                <div className="impact-summary-item" key={label}>
                  <span>{label}</span>
                  <strong>{value}</strong>
                </div>
              ))}
            </div>
            <div className="table-wrap">
              <table className="impact-table">
                <thead>
                  <tr>
                    <th>Score</th>
                    <th>Node</th>
                    <th>Type</th>
                    <th>Status</th>
                    <th>Depth</th>
                    <th>Reason</th>
                    <th>Path</th>
                  </tr>
                </thead>
                <tbody>
                  {impactResult.impacts.length ? (
                    impactResult.impacts.map((impact) => (
                      <tr key={impact.node_id}>
                        <td><span className="impact-score">{impact.impact_score}</span></td>
                        <td>
                          <strong>{impact.title}</strong>
                          <span className="cell-subtitle identifier">{impact.node_id}</span>
                        </td>
                        <td>{formatType(impact.node_type)}</td>
                        <td>{formatType(impact.status)}</td>
                        <td>{impact.depth}</td>
                        <td>{impact.reason}</td>
                        <td className="impact-path">{impact.path?.join(" -> ") || "Not requested"}</td>
                      </tr>
                    ))
                  ) : (
                    <tr>
                      <td colSpan={7}>No graph records are reachable with the selected traversal filters.</td>
                    </tr>
                  )}
                </tbody>
              </table>
            </div>
            {impactExportWorkflow.message ? (
              <div className={`status-banner ${impactExportWorkflow.status}`} role={impactExportWorkflow.status === "error" ? "alert" : "status"}>
                {impactExportWorkflow.message}
              </div>
            ) : null}
            {impactExportWorkflow.downloadURL && impactExportWorkflow.fileName ? (
              <a className="secondary-button impact-download" href={impactExportWorkflow.downloadURL} download={impactExportWorkflow.fileName}>
                <Download size={17} aria-hidden="true" />
                Download {impactExportWorkflow.fileName}
              </a>
            ) : null}
          </>
        ) : (
          <div className="empty-state">Run impact analysis to load scored graph records.</div>
        )}
      </section>
    </div>
  );
}

function ExportView({
  selectedExport,
  selectedExportID,
  apiBaseURL,
  projectID,
  exportStartNodeID,
  exportWorkflow,
  setSelectedExportID,
  setAPIBaseURL,
  setProjectID,
  setExportStartNodeID,
  prepareExport
}: {
  selectedExport: ExportAction;
  selectedExportID: string;
  apiBaseURL: string;
  projectID: string;
  exportStartNodeID: string;
  exportWorkflow: ExportWorkflowState;
  setSelectedExportID: (value: string) => void;
  setAPIBaseURL: (value: string) => void;
  setProjectID: (value: string) => void;
  setExportStartNodeID: (value: string) => void;
  prepareExport: () => void;
}) {
  return (
    <div className="content-grid">
      <section className="panel wide" aria-labelledby="exports-heading">
        <div className="panel-header">
          <div>
            <h2 id="exports-heading">Export Actions</h2>
            <p>{exportActions.length} checked-in export paths</p>
          </div>
        </div>
        <div className="action-grid">
          {exportActions.map((action) => (
            <button
              className={selectedExportID === action.id ? "action-row active" : "action-row"}
              key={action.id}
              type="button"
              onClick={() => setSelectedExportID(action.id)}
            >
              <Download size={18} aria-hidden="true" />
              <span>
                <strong>{action.label}</strong>
                <em>{action.format}</em>
              </span>
            </button>
          ))}
        </div>
      </section>
      <section className="panel" aria-labelledby="export-detail-heading">
        <div className="panel-header">
          <h2 id="export-detail-heading">{selectedExport.label}</h2>
        </div>
        <div className="command-block">
          <span>API</span>
          <code>{selectedExport.endpoint}</code>
        </div>
        <div className="command-block">
          <span>CLI</span>
          <code>{selectedExport.cli}</code>
        </div>
        <div className="api-control-box">
          <label>
            API URL
            <input value={apiBaseURL} onChange={(event) => setAPIBaseURL(event.target.value)} />
          </label>
          <label>
            Project ID
            <input value={projectID} onChange={(event) => setProjectID(event.target.value)} />
          </label>
          {selectedExport.id === "impact" ? (
            <label>
              Start node ID
              <input value={exportStartNodeID} onChange={(event) => setExportStartNodeID(event.target.value)} />
            </label>
          ) : null}
          <button className="primary-button" type="button" onClick={prepareExport} disabled={exportWorkflow.status === "running"}>
            <FileJson size={17} aria-hidden="true" />
            {exportWorkflow.status === "running" ? "Preparing" : "Prepare export"}
          </button>
          {exportWorkflow.message ? (
            <div className={`status-banner ${exportWorkflow.status}`} role={exportWorkflow.status === "error" ? "alert" : "status"}>
              {exportWorkflow.message}
            </div>
          ) : null}
          {exportWorkflow.status === "success" ? (
            <div className="export-result">
              <DetailItem label="File" value={exportWorkflow.fileName ?? "export"} />
              <DetailItem label="Type" value={exportWorkflow.contentType ?? "application/octet-stream"} />
              <DetailItem label="Size" value={bytesLabel(exportWorkflow.bytes ?? 0)} />
              {exportWorkflow.downloadURL && exportWorkflow.fileName ? (
                <a className="secondary-button" href={exportWorkflow.downloadURL} download={exportWorkflow.fileName}>
                  <Download size={17} aria-hidden="true" />
                  Download
                </a>
              ) : null}
              {exportWorkflow.preview ? <pre className="export-preview">{exportWorkflow.preview}</pre> : null}
            </div>
          ) : null}
        </div>
      </section>
    </div>
  );
}

function SearchView({
  query,
  apiBaseURL,
  projectID,
  setQuery,
  setAPIBaseURL,
  setProjectID
}: {
  query: string;
  apiBaseURL: string;
  projectID: string;
  setQuery: Dispatch<SetStateAction<string>>;
  setAPIBaseURL: Dispatch<SetStateAction<string>>;
  setProjectID: Dispatch<SetStateAction<string>>;
}) {
  const [results, setResults] = useState<APISearchResult[]>([]);
  const [workflow, setWorkflow] = useState<APIWorkflowState>({ status: "idle", message: "" });

  async function searchProject(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const baseURL = normalizeBaseURL(apiBaseURL);
    const trimmedProjectID = projectID.trim();
    if (!baseURL || !trimmedProjectID) {
      setWorkflow({ status: "error", message: "API URL and Project ID are required." });
      return;
    }
    setWorkflow({ status: "running", message: "Searching project graph." });
    try {
      const response = await getJSON<APISearchResponse>(
        `${baseURL}/api/v1/projects/${encodeURIComponent(trimmedProjectID)}/search?q=${encodeURIComponent(query.trim())}&limit=100`,
        buildOpenEDTHeaders()
      );
      setResults(response.results);
      setWorkflow({ status: "success", message: `Found ${response.results.length} records.` });
    } catch (error) {
      setWorkflow({ status: "error", message: errorMessage(error) });
    }
  }

  return (
    <div className="search-workspace">
      <section className="panel" aria-labelledby="search-controls-heading">
        <div className="panel-header">
          <h2 id="search-controls-heading">Project Search</h2>
        </div>
        <form className="search-control-grid" onSubmit={searchProject}>
          <label>
            API URL
            <input value={apiBaseURL} onChange={(event) => setAPIBaseURL(event.target.value)} />
          </label>
          <label>
            Project ID
            <input value={projectID} onChange={(event) => setProjectID(event.target.value)} />
          </label>
          <label>
            Query
            <input value={query} onChange={(event) => setQuery(event.target.value)} placeholder="Requirement, part, status, or node type" />
          </label>
          <button className="primary-button" type="submit" disabled={workflow.status === "running"}>
            <Search size={17} aria-hidden="true" />
            {workflow.status === "running" ? "Searching" : "Search"}
          </button>
        </form>
        {workflow.message ? (
          <div className={`status-banner ${workflow.status} search-status`} role={workflow.status === "error" ? "alert" : "status"}>
            {workflow.message}
          </div>
        ) : null}
      </section>

      <section className="panel" aria-labelledby="search-heading">
        <div className="panel-header">
          <div>
            <h2 id="search-heading">Search Results</h2>
            <p>{results.length} persisted graph records</p>
          </div>
        </div>
        <div className="table-wrap">
          <table className="search-results-table">
            <thead><tr><th>Type</th><th>Title</th><th>Context</th><th>Resource ID</th></tr></thead>
            <tbody>
              {results.length ? results.map((result) => (
                <tr key={`${result.resource_type}-${result.resource_id}`}>
                  <td>{formatType(result.resource_type)}</td>
                  <td><strong>{result.title}</strong></td>
                  <td>{result.snippet}</td>
                  <td className="artifact-hash">{result.resource_id}</td>
                </tr>
              )) : <tr><td colSpan={4}>No API search results loaded.</td></tr>}
            </tbody>
          </table>
        </div>
      </section>
    </div>
  );
}

function ActivityPanel() {
  return (
    <section className="panel" aria-labelledby="activity-heading">
      <div className="panel-header">
        <h2 id="activity-heading">Recent Activity</h2>
      </div>
      <ul className="activity-list">
        {activity.map((item) => (
          <li key={item.id}>
            <span className={`status-dot ${item.status}`} aria-hidden="true" />
            <div>
              <strong>{item.label}</strong>
              <span>{item.detail}</span>
            </div>
          </li>
        ))}
      </ul>
    </section>
  );
}

function Metric({ label, value, tone }: { label: string; value: number; tone: "neutral" | "good" | "warn" | "danger" }) {
  return (
    <div className={`metric ${tone}`}>
      <span>{label}</span>
      <strong>{value}</strong>
    </div>
  );
}

function TraceTable({ nodes }: { nodes: TraceNode[] }) {
  return (
    <div className="table-wrap">
      <table>
        <thead>
          <tr>
            <th>Identifier</th>
            <th>Type</th>
            <th>Title</th>
            <th>Status</th>
            <th>Coverage</th>
            <th>Owner</th>
            <th>Updated</th>
          </tr>
        </thead>
        <tbody>
          {nodes.length ? (
            nodes.map((node) => (
              <tr key={node.nodeID || node.id}>
                <td>
                  <span className="identifier">{node.id}</span>
                  {node.nodeID ? <span className="cell-subtitle">{node.nodeID}</span> : null}
                </td>
                <td>{formatType(node.type)}</td>
                <td>{node.title}</td>
                <td>{node.status}</td>
                <td>
                  <CoverageBadge state={node.coverage} />
                </td>
                <td>{node.owner}</td>
                <td>{node.updatedAt}</td>
              </tr>
            ))
          ) : (
            <tr>
              <td colSpan={7}>No graph records match the current filter.</td>
            </tr>
          )}
        </tbody>
      </table>
    </div>
  );
}

function CompactNodeList({ nodes }: { nodes: TraceNode[] }) {
  if (!nodes.length) {
    return <div className="empty-state">No records match the current filter.</div>;
  }
  return (
    <div className="compact-list">
      {nodes.map((node) => (
        <div className="compact-row" key={node.id}>
          <span className="identifier">{node.id}</span>
          <strong>{node.title}</strong>
          <CoverageBadge state={node.coverage} />
        </div>
      ))}
    </div>
  );
}

function ImportQueue({
  previews,
  commitParserPreview,
  disabled
}: {
  previews: ImportPreview[];
  commitParserPreview: (preview: ImportPreview) => void;
  disabled: boolean;
}) {
  return (
    <div className="compact-list">
      {previews.map((preview) => (
        <div className="compact-row import-row" key={preview.id}>
          <StatusIcon status={importPreviewTone(preview)} />
          <div>
            <strong>{preview.source}</strong>
            <span>{preview.parser}, {preview.nodes} nodes, {preview.edges} edges, {preview.warnings} warnings</span>
            {preview.detail ? <span className={`import-detail ${preview.status}`}>{preview.detail}</span> : null}
          </div>
          <div className="import-row-actions">
            <small>{formatType(preview.status)}</small>
            {preview.importPreviewID && preview.status === "preview_ready" ? (
              <button className="queue-action-button" type="button" onClick={() => commitParserPreview(preview)} disabled={disabled}>
                <CheckCircle2 size={15} aria-hidden="true" />
                Commit
              </button>
            ) : null}
          </div>
        </div>
      ))}
    </div>
  );
}

function DashboardImpactList() {
  return (
    <div className="compact-list">
      {impactItems.map((item) => (
        <div className="compact-row" key={item.id}>
          <span className="impact-score">{item.score}</span>
          <div>
            <strong>{item.title}</strong>
            <span>{item.reason}</span>
          </div>
          <small>{formatType(item.type)}</small>
        </div>
      ))}
    </div>
  );
}

function DetailItem({ label, value }: { label: string; value: string }) {
  return (
    <div className="detail-item">
      <span>{label}</span>
      <strong>{value}</strong>
    </div>
  );
}

function CoverageBadge({ state }: { state: CoverageState }) {
  return <span className={`coverage ${state}`}>{state}</span>;
}

function StatusBadge({ value }: { value: string }) {
  return <span className={`coverage ${coverageFromStatus(value)}`}>{formatType(value)}</span>;
}

function QualityCoverageBadge({ value }: { value: string }) {
  const state: CoverageState = value === "inspected" ? "complete" : value === "planned" ? "attention" : "gap";
  return <span className={`coverage ${state}`}>{formatType(value)}</span>;
}

function StatusIcon({ status }: { status: "ok" | "warn" | "fail" }) {
  if (status === "ok") {
    return <CheckCircle2 className="status-icon ok" size={19} aria-hidden="true" />;
  }
  if (status === "warn") {
    return <AlertTriangle className="status-icon warn" size={19} aria-hidden="true" />;
  }
  return <ClipboardCheck className="status-icon fail" size={19} aria-hidden="true" />;
}

function filterNodes(nodes: TraceNode[], query: string) {
  const needle = query.trim().toLowerCase();
  if (!needle) {
    return nodes;
  }
  return nodes.filter((node) =>
    `${node.id} ${node.nodeID ?? ""} ${node.type} ${node.title} ${node.status} ${node.owner}`.toLowerCase().includes(needle)
  );
}

function buildMetrics(nodes: TraceNode[]) {
  const total = nodes.length;
  const complete = nodes.filter((node) => node.coverage === "complete").length;
  const attention = nodes.filter((node) => node.coverage === "attention").length;
  const gaps = nodes.filter((node) => node.coverage === "gap").length;
  return { total, complete, attention, gaps };
}

async function fetchDemoManifest(url: string) {
  const response = await fetch(url);
  if (!response.ok) {
    throw new Error(`Demo manifest fetch failed: ${await apiErrorMessage(response)}`);
  }
  const value = (await response.json()) as unknown;
  if (!isImportManifest(value)) {
    throw new Error("Demo manifest is invalid.");
  }
  return value;
}

function parseImportManifest(text: string) {
  let value: unknown;
  try {
    value = JSON.parse(text);
  } catch {
    throw new Error("Import manifest is not valid JSON.");
  }
  if (!isImportManifest(value)) {
    throw new Error("Import manifest must use openedt.import_manifest.v1.");
  }
  return value;
}

async function getJSON<T>(url: string, headers: Record<string, string>) {
  const response = await fetch(url, {
    method: "GET",
    headers
  });
  if (!response.ok) {
    throw new Error(await apiErrorMessage(response));
  }
  return (await response.json()) as T;
}

async function fetchManufacturingRecords(baseURL: string, projectID: string, headers: Record<string, string>) {
  const nodeTypes = ["manufacturing_route", "operation", "inspection_plan"];
  const responses = await Promise.all(
    nodeTypes.map((nodeType) =>
      getJSON<APINodeList>(
        `${baseURL}/api/v1/projects/${encodeURIComponent(projectID)}/nodes?node_type=${encodeURIComponent(nodeType)}&limit=500`,
        headers
      )
    )
  );
  return sortManufacturingRecords(responses.flatMap((response) => response.nodes));
}

async function fetchBaselineManifest(baseURL: string, projectID: string, headers: Record<string, string>) {
  const manifest = await getJSON<APIBaselineManifest>(
    `${baseURL}/api/v1/projects/${encodeURIComponent(projectID)}/exports/baselines`,
    headers
  );
  if (
    manifest.schema_version !== "openedt.baseline_manifest.v1" ||
    !Array.isArray(manifest.baselines) ||
    !Array.isArray(manifest.baseline_items) ||
    !Array.isArray(manifest.baseline_signatures)
  ) {
    throw new Error("Baseline manifest response is invalid.");
  }
  return manifest;
}

async function fetchParserJobRows(baseURL: string, projectID: string, headers: Record<string, string>) {
  const response = await getJSON<APIParserJobList>(
    `${baseURL}/api/v1/projects/${encodeURIComponent(projectID)}/parser-jobs?limit=50`,
    headers
  );
  const resolved = await Promise.all(
    response.jobs.map(async (job) => {
      const previewID = payloadString(job.payload, "import_preview_id");
      if (!previewID) {
        return { row: parserJobRow(job), previewLoaded: false, previewReferenced: false };
      }
      try {
        const preview = await getJSON<APIImportPreview>(
          `${baseURL}/api/v1/projects/${encodeURIComponent(projectID)}/imports/${encodeURIComponent(previewID)}`,
          headers
        );
        return {
          row: {
            ...previewFromAPI(preview, parserJobSource(job)),
            jobID: job.id,
            detail: appendDetail(previewWarningDetail(preview.warnings), parserJobDetail(job))
          },
          previewLoaded: true,
          previewReferenced: true
        };
      } catch (error) {
        const row = parserJobRow(job);
        return {
          row: {
            ...row,
            detail: appendDetail(row.detail, `Preview ${previewID} could not be loaded: ${errorText(error)}`)
          },
          previewLoaded: false,
          previewReferenced: true
        };
      }
    })
  );
  return {
    rows: resolved.map((item) => item.row),
    jobIDs: response.jobs.map((job) => job.id),
    jobCount: response.jobs.length,
    previewCount: resolved.filter((item) => item.previewLoaded).length,
    unresolvedPreviewCount: resolved.filter((item) => item.previewReferenced && !item.previewLoaded).length
  };
}

async function fetchExportDocument(url: string, headers: Record<string, string>, fallbackFileName: string): Promise<ExportDocumentResult> {
  const response = await fetch(url, {
    method: "GET",
    headers
  });
  if (!response.ok) {
    throw new Error(await apiErrorMessage(response));
  }
  const text = await response.text();
  return {
    text,
    fileName: fileNameFromContentDisposition(response.headers.get("Content-Disposition")) || fallbackFileName,
    contentType: response.headers.get("Content-Type") || "application/octet-stream",
    bytes: new TextEncoder().encode(text).length
  };
}

async function fetchArtifactManifest(baseURL: string, projectID: string) {
  const manifest = await getJSON<APIArtifactManifest>(
    `${baseURL}/api/v1/projects/${encodeURIComponent(projectID)}/exports/artifacts?format=json`,
    buildOpenEDTHeaders()
  );
  if (manifest.schema_version !== "openedt.artifact_manifest.v1" || !Array.isArray(manifest.artifacts) || !Array.isArray(manifest.artifact_links)) {
    throw new Error("Artifact manifest response is invalid.");
  }
  return manifest;
}

async function downloadArtifactContent(url: string, fallbackFileName: string, headers: Record<string, string>) {
  const response = await fetch(url, {
    method: "GET",
    headers
  });
  if (!response.ok) {
    throw new Error(await apiErrorMessage(response));
  }
  const content = await response.blob();
  const objectURL = URL.createObjectURL(content);
  const link = document.createElement("a");
  link.href = objectURL;
  link.download = fileNameFromContentDisposition(response.headers.get("Content-Disposition")) || fallbackFileName;
  document.body.appendChild(link);
  link.click();
  link.remove();
  window.setTimeout(() => URL.revokeObjectURL(objectURL), 0);
}

async function postJSON<T>(url: string, payload: unknown, headers: Record<string, string>) {
  const response = await fetch(url, {
    method: "POST",
    headers,
    body: JSON.stringify(payload)
  });
  if (!response.ok) {
    throw new Error(await apiErrorMessage(response));
  }
  return (await response.json()) as T;
}

async function postFormData<T>(url: string, payload: FormData, headers: Record<string, string>) {
  const response = await fetch(url, {
    method: "POST",
    headers,
    body: payload
  });
  if (!response.ok) {
    throw new Error(await apiErrorMessage(response));
  }
  return (await response.json()) as T;
}

function buildOpenEDTHeaders(contentType = "application/json") {
  const headers: Record<string, string> = {};
  if (contentType) {
    headers["Content-Type"] = contentType;
  }
  const bearerToken = getOpenEDTAccessToken() || defaultAPIKey.trim();
  if (bearerToken) {
    headers.Authorization = `Bearer ${bearerToken}`;
  } else {
    headers["X-OpenEDT-Actor-ID"] = defaultActorID;
    headers["X-OpenEDT-User-Email"] = defaultActorEmail;
    headers["X-OpenEDT-User-Name"] = defaultActorName;
    if (defaultAuthSubject.trim()) {
      headers["X-OpenEDT-Auth-Subject"] = defaultAuthSubject.trim();
    }
  }
  return headers;
}

function buildExportEndpoint(action: ExportAction, projectID: string, startNodeID: string) {
  return action.endpoint
    .replace("{project_id}", encodeURIComponent(projectID))
    .replace("{node_id}", encodeURIComponent(startNodeID));
}

function fileNameFromContentDisposition(value: string | null) {
  if (!value) {
    return "";
  }
  const utf8Match = /filename\*=UTF-8''([^;]+)/i.exec(value);
  if (utf8Match) {
    return decodeURIComponent(utf8Match[1].trim());
  }
  const quotedMatch = /filename="([^"]+)"/i.exec(value);
  if (quotedMatch) {
    return quotedMatch[1].trim();
  }
  const bareMatch = /filename=([^;]+)/i.exec(value);
  return bareMatch?.[1].trim() ?? "";
}

function exportFallbackFilename(action: ExportAction) {
  const extension = action.format.toLowerCase() === "markdown" ? "md" : action.format.toLowerCase();
  return `${action.id}.${extension}`;
}

function exportPreview(text: string) {
  const trimmed = text.trim();
  if (!trimmed) {
    return "";
  }
  return trimmed.length > 900 ? `${trimmed.slice(0, 900)}...` : trimmed;
}

function shortHash(value?: string) {
  if (!value) {
    return "n/a";
  }
  return value.length > 16 ? `${value.slice(0, 8)}...${value.slice(-8)}` : value;
}

function clampImpactDepth(value: number) {
  if (!Number.isFinite(value)) {
    return 4;
  }
  return Math.min(8, Math.max(1, Math.trunc(value)));
}

function createManufacturingOperationDraft(sequence: number): ManufacturingOperationDraft {
  manufacturingOperationDraftCounter += 1;
  return {
    id: `manufacturing-operation-${manufacturingOperationDraftCounter}`,
    sequence: String(sequence),
    operationType: "cnc_milling",
    title: "",
    machine: "",
    tool: "",
    fixture: "",
    setup: "",
    material: "",
    targetTolerance: "",
    cycleTimeMin: "",
    inspectionMethod: "",
    featureNodeID: "",
    processCapabilityCp: "",
    processCapabilityCpk: "",
    expectedScrapRate: "",
    workInstructionNodeID: ""
  };
}

function optionalNumber(value: string) {
  if (!value.trim()) {
    return undefined;
  }
  const parsed = Number(value);
  return Number.isFinite(parsed) ? parsed : undefined;
}

function mergeManufacturingRecords(current: APIGraphNode[], created: APIGraphNode[]) {
  const byID = new Map(current.map((node) => [node.id, node]));
  created.forEach((node) => byID.set(node.id, node));
  return sortManufacturingRecords([...byID.values()]);
}

function sortManufacturingRecords(records: APIGraphNode[]) {
  const typeOrder = new Map([
    ["manufacturing_route", 0],
    ["operation", 1],
    ["inspection_plan", 2]
  ]);
  return [...records].sort((left, right) => {
    const typeDifference = (typeOrder.get(left.node_type) ?? 99) - (typeOrder.get(right.node_type) ?? 99);
    if (typeDifference !== 0) {
      return typeDifference;
    }
    return (left.external_key || left.id).localeCompare(right.external_key || right.id);
  });
}

function manufacturingRecordDetail(node: APIGraphNode) {
  const properties = node.current_revision.properties ?? {};
  if (node.node_type === "manufacturing_route") {
    return propertyText(properties, "part_node_id") || "Route";
  }
  if (node.node_type === "operation") {
    return [
      propertyText(properties, "sequence") ? `Seq ${propertyText(properties, "sequence")}` : "",
      formatType(propertyText(properties, "operation_type")),
      propertyText(properties, "machine")
    ]
      .filter(Boolean)
      .join(" / ");
  }
  return [propertyText(properties, "inspection_method"), propertyText(properties, "target_tolerance")].filter(Boolean).join(" / ");
}

function propertyText(properties: Record<string, unknown>, key: string) {
  const value = properties[key];
  if (typeof value === "string") {
    return value.trim();
  }
  if (typeof value === "number" && Number.isFinite(value)) {
    return String(value);
  }
  return "";
}

function traceNodeFromAPI(node: APIGraphNode): TraceNode {
  return {
    id: node.external_key?.trim() || node.id,
    nodeID: node.id,
    type: node.node_type as NodeType,
    title: node.current_revision.title,
    status: node.current_revision.status,
    coverage: coverageFromStatus(node.current_revision.status),
    owner: node.current_revision.created_by || node.created_by || "API",
    updatedAt: dateOnly(node.current_revision.created_at || node.created_at)
  };
}

function requirementFromAPI(requirement: APIRequirementCoverage): RequirementRecord {
  const id = requirement.external_key?.trim() || requirement.requirement_id;
  return {
    id,
    title: requirement.title,
    statement: requirement.title,
    priority: "n/a",
    status: requirement.coverage,
    coverage: coverageFromRequirement(requirement.coverage),
    allocation: requirement.allocated_to.map(coverageLinkLabel),
    verification: requirement.verified_by.map(coverageLinkLabel),
    evidence: requirement.evidence.map(coverageLinkLabel),
    gaps: requirement.gaps,
    owner: "API",
    updatedAt: dateOnly(new Date().toISOString())
  };
}

function bytesLabel(bytes: number) {
  if (bytes < 1024) {
    return `${bytes} B`;
  }
  if (bytes < 1024 * 1024) {
    return `${(bytes / 1024).toFixed(1)} KB`;
  }
  return `${(bytes / 1024 / 1024).toFixed(1)} MB`;
}

function coverageLinkLabel(link: APICoverageLink) {
  const title = link.title.trim() || link.node_id;
  const accepted = typeof link.accepted === "boolean" ? `, ${link.accepted ? "accepted" : "not accepted"}` : "";
  return `${title} (${formatType(link.node_type)}${accepted})`;
}

function coverageFromRequirement(coverage: APIRequirementCoverage["coverage"]): CoverageState {
  if (coverage === "complete") {
    return "complete";
  }
  if (coverage === "unallocated") {
    return "gap";
  }
  return "attention";
}

function previewFromAPI(preview: APIImportPreview, sourceOverride?: string): ImportPreview {
  return {
    id: preview.id,
    source: sourceOverride?.trim() || sourceLabel(preview.source_artifacts),
    parser: `${preview.parser.name} ${preview.parser.version}`,
    status: importStatus(preview.status),
    nodes: preview.nodes.length,
    edges: preview.edges.length,
    warnings: preview.warnings?.length ?? 0,
    createdAt: dateOnly(preview.created_at),
    importPreviewID: preview.id,
    detail: previewWarningDetail(preview.warnings)
  };
}

function parserJobRow(job: APIParserJob): ImportPreview {
  const previewStatus = payloadString(job.payload, "import_preview_status");
  const importPreviewID = payloadString(job.payload, "import_preview_id");
  return {
    id: job.id,
    source: parserJobSource(job),
    parser: parserJobParser(job),
    status: importStatus(previewStatus || job.status),
    nodes: payloadNumber(job.payload, "preview_nodes"),
    edges: payloadNumber(job.payload, "preview_edges"),
    warnings: payloadNumber(job.payload, "preview_warnings"),
    createdAt: dateOnly(job.created_at),
    importPreviewID: importPreviewID || undefined,
    jobID: job.id,
    detail: parserJobDetail(job)
  };
}

function parserJobSource(job: APIParserJob) {
  const sourceFileName = payloadString(job.payload, "source_file_name");
  if (sourceFileName) {
    return sourceFileName;
  }
  const inputPath = payloadString(job.payload, "input_path");
  if (inputPath) {
    return fileNameFromPath(inputPath);
  }
  return payloadString(job.payload, "artifact_id") || "parser job";
}

function parserJobParser(job: APIParserJob) {
  const parserName = payloadString(job.payload, "parser_name");
  const parserVersion = payloadString(job.payload, "parser_version");
  if (parserName) {
    return parserVersion ? `${parserName} ${parserVersion}` : parserName;
  }
  const pluginScriptPath = payloadString(job.payload, "plugin_script_path");
  const parserID = Object.entries(parserPluginScripts).find(([, path]) => path === pluginScriptPath)?.[0];
  return parserOptions.find((option) => option.id === parserID)?.label || fileNameFromPath(pluginScriptPath) || "Parser";
}

function mergeParserJobRows(current: ImportPreview[], rows: ImportPreview[], jobIDs: string[]) {
  const refreshedIDs = new Set(rows.map((row) => row.id));
  const replacedJobIDs = new Set(jobIDs);
  return [...rows, ...current.filter((row) => !refreshedIDs.has(row.id) && !replacedJobIDs.has(row.id))];
}

function parserJobDetail(job: APIParserJob) {
  const jobError = job.error?.trim();
  if (jobError) {
    return jobError;
  }
  if (job.status === "running") {
    return `Attempt ${Math.max(job.attempts, 1)} of ${job.max_attempts || 1} is running.`;
  }
  if (job.status === "queued" && job.attempts > 0) {
    return `Retry queued after ${job.attempts} failed attempt${job.attempts === 1 ? "" : "s"}.`;
  }
  if (job.status === "failed") {
    return "Parser job failed without an error message.";
  }
  if (job.status === "cancelled") {
    return "Parser job was cancelled.";
  }
  return "";
}

function appendDetail(current: string | undefined, next: string) {
  if (!next) {
    return current ?? "";
  }
  return current ? `${current} ${next}` : next;
}

function sourceLabel(artifacts: APISourceArtifact[] | undefined) {
  const names = artifacts?.map((artifact) => artifact.file_name).filter((name): name is string => Boolean(name?.trim())) ?? [];
  if (!names.length) {
    return "design-to-inspection demo";
  }
  if (names.length === 1) {
    return names[0];
  }
  return `${names[0]} +${names.length - 1}`;
}

function importStatus(status: string): ImportPreview["status"] {
  if (
    status === "committed" ||
    status === "preview_ready" ||
    status === "warning" ||
    status === "queued" ||
    status === "running" ||
    status === "completed" ||
    status === "failed" ||
    status === "cancelled"
  ) {
    return status;
  }
  return "queued";
}

function importStatusTone(status: ImportPreview["status"]): "ok" | "warn" | "fail" {
  if (status === "failed" || status === "cancelled") {
    return "fail";
  }
  if (status === "warning" || status === "queued" || status === "running") {
    return "warn";
  }
  return "ok";
}

function importPreviewTone(preview: ImportPreview): "ok" | "warn" | "fail" {
  if (preview.warnings > 0 && preview.status !== "failed" && preview.status !== "cancelled") {
    return "warn";
  }
  return importStatusTone(preview.status);
}

function previewWarningDetail(warnings: APIImportWarning[] | undefined) {
  return warnings
    ?.map((warning) => {
      const message = warning.message.trim();
      const code = warning.code.trim();
      if (code && message) {
        return `${code}: ${message}`;
      }
      return message || code;
    })
    .filter(Boolean)
    .join("; ") ?? "";
}

function payloadString(payload: Record<string, unknown>, key: string) {
  const value = payload[key];
  return typeof value === "string" ? value.trim() : "";
}

function payloadNumber(payload: Record<string, unknown>, key: string) {
  const value = payload[key];
  return typeof value === "number" && Number.isFinite(value) ? value : 0;
}

function fileNameFromPath(value: string) {
  return value.split(/[\\/]/).filter(Boolean).pop() ?? "";
}

function mergeImportedNodes(current: TraceNode[], imported: APIPreviewNode[]) {
  const existing = new Set(current.map((node) => node.id));
  const today = new Date().toISOString().slice(0, 10);
  const next: TraceNode[] = [];
  for (const importedNode of imported) {
    const id = importedNode.external_key.trim();
    if (!id || existing.has(id)) {
      continue;
    }
    next.push({
      id,
      type: toNodeType(importedNode.node_type),
      title: importedNode.title,
      status: importedNode.status || "draft",
      coverage: coverageFromStatus(importedNode.status),
      owner: "API import",
      updatedAt: today
    });
    existing.add(id);
  }
  return [...next, ...current];
}

function toNodeType(value: string): NodeType {
  return nodeTypes.includes(value as NodeType) ? (value as NodeType) : "artifact";
}

function coverageFromStatus(status: string): CoverageState {
  const normalized = status.trim().toLowerCase();
  if (completeStatuses.has(normalized)) {
    return "complete";
  }
  if (attentionStatuses.has(normalized)) {
    return "attention";
  }
  return "gap";
}

function normalizeBaseURL(value: string) {
  return value.trim().replace(/\/+$/, "");
}

function dateOnly(value: string) {
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) {
    return value.slice(0, 10);
  }
  return date.toISOString().slice(0, 10);
}

function isImportManifest(value: unknown): value is APIImportManifest {
  if (!isRecord(value) || value.schema_version !== "openedt.import_manifest.v1") {
    return false;
  }
  if (!isRecord(value.parser) || typeof value.parser.name !== "string" || typeof value.parser.version !== "string") {
    return false;
  }
  return Array.isArray(value.nodes) && Array.isArray(value.edges);
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null;
}

async function apiErrorMessage(response: Response) {
  const fallback = `${response.status} ${response.statusText}`.trim();
  const text = await response.text();
  if (!text) {
    return fallback;
  }
  try {
    const body = JSON.parse(text) as unknown;
    if (isRecord(body) && typeof body.message === "string") {
      return body.message;
    }
    if (isRecord(body) && typeof body.error === "string") {
      return body.error;
    }
  } catch {
    return text;
  }
  return fallback;
}

function errorMessage(error: unknown) {
  return error instanceof Error ? error.message : "Import failed.";
}

function errorText(error: unknown) {
  return error instanceof Error ? error.message : "Unknown error.";
}

function formatType(type: string) {
  return type
    .split("_")
    .map((part) => part[0].toUpperCase() + part.slice(1))
    .join(" ");
}
