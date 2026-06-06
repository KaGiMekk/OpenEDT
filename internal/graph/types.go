package graph

import "time"

const (
	NodeRequirement        = "requirement"
	NodePart               = "part"
	NodePartRevision       = "part_revision"
	NodeAssembly           = "assembly"
	NodeFeature            = "feature"
	NodeBOMItem            = "bom_item"
	NodeDesignDecision     = "design_decision"
	NodeSimulationRun      = "simulation_run"
	NodeTestCase           = "test_case"
	NodeTestResult         = "test_result"
	NodeManufacturingRoute = "manufacturing_route"
	NodeOperation          = "operation"
	NodeInspectionPlan     = "inspection_plan"
	NodeInspectionResult   = "inspection_result"
	NodeNonconformity      = "nonconformity"
	NodeSupplier           = "supplier"
	NodeMaterial           = "material"
	NodeMaintenanceLog     = "maintenance_log"
	NodeRisk               = "risk"
	NodeArtifact           = "artifact"
	NodeBaseline           = "baseline"
)

const (
	EdgeDerivesFrom          = "DERIVES_FROM"
	EdgeSatisfies            = "SATISFIES"
	EdgeAllocatedTo          = "ALLOCATED_TO"
	EdgeVerifiedBy           = "VERIFIED_BY"
	EdgeEvidencedBy          = "EVIDENCED_BY"
	EdgeContains             = "CONTAINS"
	EdgeHasFeature           = "HAS_FEATURE"
	EdgeUsesMaterial         = "USES_MATERIAL"
	EdgeSourcedFrom          = "SOURCED_FROM"
	EdgeManufacturedBy       = "MANUFACTURED_BY"
	EdgeHasOperation         = "HAS_OPERATION"
	EdgeInspectedBy          = "INSPECTED_BY"
	EdgeResultOf             = "RESULT_OF"
	EdgeNonconformityAgainst = "NONCONFORMITY_AGAINST"
	EdgeJustifies            = "JUSTIFIES"
	EdgeAffects              = "AFFECTS"
	EdgeSupersedes           = "SUPERSEDES"
	EdgeReferences           = "REFERENCES"
)

type Organization struct {
	ID        string    `json:"id"`
	Slug      string    `json:"slug"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
}

type Project struct {
	ID          string    `json:"id"`
	OrgID       string    `json:"org_id"`
	Key         string    `json:"key"`
	Name        string    `json:"name"`
	Description string    `json:"description,omitempty"`
	UnitSystem  string    `json:"unit_system"`
	CreatedAt   time.Time `json:"created_at"`
}

type User struct {
	ID          string    `json:"id"`
	Email       string    `json:"email"`
	DisplayName string    `json:"display_name"`
	AuthSubject string    `json:"auth_subject,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

type OrganizationMember struct {
	OrgID     string    `json:"org_id"`
	UserID    string    `json:"user_id"`
	Role      string    `json:"role"`
	CreatedAt time.Time `json:"created_at"`
}

type ProjectMember struct {
	ProjectID string    `json:"project_id"`
	UserID    string    `json:"user_id"`
	Role      string    `json:"role"`
	CreatedAt time.Time `json:"created_at"`
}

type APIKey struct {
	ID         string     `json:"id"`
	ProjectID  string     `json:"project_id"`
	UserID     string     `json:"user_id"`
	Name       string     `json:"name"`
	KeyPrefix  string     `json:"key_prefix"`
	Scopes     []string   `json:"scopes"`
	CreatedBy  string     `json:"created_by,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	RevokedAt  *time.Time `json:"revoked_at,omitempty"`
}

type Job struct {
	ID          string         `json:"id"`
	ProjectID   string         `json:"project_id,omitempty"`
	JobType     string         `json:"job_type"`
	Status      string         `json:"status"`
	Priority    int            `json:"priority"`
	Payload     map[string]any `json:"payload,omitempty"`
	Attempts    int            `json:"attempts"`
	MaxAttempts int            `json:"max_attempts"`
	RunAfter    time.Time      `json:"run_after"`
	LockedBy    string         `json:"locked_by,omitempty"`
	LockedAt    *time.Time     `json:"locked_at,omitempty"`
	Error       string         `json:"error,omitempty"`
	CreatedAt   time.Time      `json:"created_at"`
	FinishedAt  *time.Time     `json:"finished_at,omitempty"`
}

const (
	JobTypeWebhookDeliver       = "webhook.deliver"
	WebhookDeliverySchemaV1     = "openedt.webhook_delivery.v1"
	WebhookEventImportCommitted = "import.committed"
	WebhookEventBaselineCreated = "baseline.created"
	WebhookEventImpactCompleted = "impact.completed"
)

type CreateWebhookSubscriptionInput struct {
	ProjectID string `json:"project_id,omitempty"`
	EventType string `json:"event_type"`
	TargetURL string `json:"target_url"`
	Secret    string `json:"secret,omitempty"`
	CreatedBy string `json:"created_by,omitempty"`
}

type WebhookSubscription struct {
	ID         string     `json:"id"`
	ProjectID  string     `json:"project_id"`
	EventType  string     `json:"event_type"`
	TargetURL  string     `json:"target_url"`
	HasSecret  bool       `json:"has_secret"`
	CreatedBy  string     `json:"created_by,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	ArchivedAt *time.Time `json:"archived_at,omitempty"`
}

type WebhookDeliveryEvent struct {
	SchemaVersion string         `json:"schema_version"`
	EventType     string         `json:"event_type"`
	ProjectID     string         `json:"project_id"`
	ResourceType  string         `json:"resource_type"`
	ResourceID    string         `json:"resource_id,omitempty"`
	OccurredAt    time.Time      `json:"occurred_at"`
	Data          map[string]any `json:"data,omitempty"`
}

type WebhookDeliveryJobPayload struct {
	SubscriptionID string               `json:"subscription_id"`
	TargetURL      string               `json:"target_url"`
	Secret         string               `json:"secret,omitempty"`
	Event          WebhookDeliveryEvent `json:"event"`
}

type UpsertUserInput struct {
	ID          string `json:"id"`
	Email       string `json:"email"`
	DisplayName string `json:"display_name"`
	AuthSubject string `json:"auth_subject,omitempty"`
}

type AddOrganizationMemberInput struct {
	OrgID  string `json:"org_id"`
	UserID string `json:"user_id"`
	Role   string `json:"role"`
}

type AddOrganizationMemberRequest struct {
	UserID      string `json:"user_id"`
	Email       string `json:"email"`
	DisplayName string `json:"display_name"`
	Role        string `json:"role"`
}

type AddProjectMemberInput struct {
	ProjectID string `json:"project_id"`
	UserID    string `json:"user_id"`
	Role      string `json:"role"`
}

type AddProjectMemberRequest struct {
	UserID      string `json:"user_id"`
	Email       string `json:"email"`
	DisplayName string `json:"display_name"`
	Role        string `json:"role"`
}

type CreateProjectAPIKeyInput struct {
	ProjectID string   `json:"project_id,omitempty"`
	Name      string   `json:"name"`
	Scopes    []string `json:"scopes,omitempty"`
	CreatedBy string   `json:"created_by,omitempty"`
}

type CreateProjectAPIKeyResponse struct {
	APIKey *APIKey `json:"api_key"`
	Token  string  `json:"token"`
}

type CreateParserJobInput struct {
	ProjectID        string `json:"project_id,omitempty"`
	PluginScriptPath string `json:"plugin_script_path"`
	InputPath        string `json:"input_path"`
	ArtifactID       string `json:"artifact_id,omitempty"`
	Interpreter      string `json:"interpreter,omitempty"`
}

type Node struct {
	ID              string       `json:"id"`
	ProjectID       string       `json:"project_id"`
	NodeType        string       `json:"node_type"`
	ExternalKey     string       `json:"external_key,omitempty"`
	CurrentRevision NodeRevision `json:"current_revision"`
	CreatedBy       string       `json:"created_by,omitempty"`
	CreatedAt       time.Time    `json:"created_at"`
	ArchivedAt      *time.Time   `json:"archived_at,omitempty"`
}

type NodeRevision struct {
	ID             string         `json:"id"`
	NodeID         string         `json:"node_id"`
	RevisionNumber int            `json:"revision_number"`
	Title          string         `json:"title"`
	Status         string         `json:"status"`
	Properties     map[string]any `json:"properties"`
	CreatedBy      string         `json:"created_by,omitempty"`
	CreatedAt      time.Time      `json:"created_at"`
	ChangeReason   string         `json:"change_reason,omitempty"`
}

type Edge struct {
	ID              string       `json:"id"`
	ProjectID       string       `json:"project_id"`
	EdgeType        string       `json:"edge_type"`
	SrcNodeID       string       `json:"src_node_id"`
	DstNodeID       string       `json:"dst_node_id"`
	CurrentRevision EdgeRevision `json:"current_revision"`
	CreatedBy       string       `json:"created_by,omitempty"`
	CreatedAt       time.Time    `json:"created_at"`
	ArchivedAt      *time.Time   `json:"archived_at,omitempty"`
}

type EdgeRevision struct {
	ID             string         `json:"id"`
	EdgeID         string         `json:"edge_id"`
	RevisionNumber int            `json:"revision_number"`
	Rationale      string         `json:"rationale,omitempty"`
	Confidence     float64        `json:"confidence"`
	Properties     map[string]any `json:"properties"`
	CreatedBy      string         `json:"created_by,omitempty"`
	CreatedAt      time.Time      `json:"created_at"`
}

type CreateOrganizationInput struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
}

type CreateProjectInput struct {
	OrgID       string `json:"org_id"`
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	UnitSystem  string `json:"unit_system,omitempty"`
}

type CreateNodeInput struct {
	ProjectID    string         `json:"project_id,omitempty"`
	NodeType     string         `json:"node_type"`
	ExternalKey  string         `json:"external_key,omitempty"`
	Title        string         `json:"title"`
	Status       string         `json:"status"`
	Properties   map[string]any `json:"properties,omitempty"`
	CreatedBy    string         `json:"created_by,omitempty"`
	ChangeReason string         `json:"change_reason,omitempty"`
}

type CreateNodeRevisionInput struct {
	ProjectID    string         `json:"project_id,omitempty"`
	NodeID       string         `json:"node_id,omitempty"`
	Title        string         `json:"title"`
	Status       string         `json:"status"`
	Properties   map[string]any `json:"properties,omitempty"`
	CreatedBy    string         `json:"created_by,omitempty"`
	ChangeReason string         `json:"change_reason,omitempty"`
}

type ApproveRequirementInput struct {
	Comment string `json:"comment,omitempty"`
}

type ReviewEvidenceInput struct {
	Decision string `json:"decision"`
	Comment  string `json:"comment,omitempty"`
}

type CreateEdgeInput struct {
	ProjectID  string         `json:"project_id,omitempty"`
	EdgeType   string         `json:"edge_type"`
	SrcNodeID  string         `json:"src_node_id"`
	DstNodeID  string         `json:"dst_node_id"`
	Rationale  string         `json:"rationale,omitempty"`
	Confidence float64        `json:"confidence,omitempty"`
	Properties map[string]any `json:"properties,omitempty"`
	CreatedBy  string         `json:"created_by,omitempty"`
}

type CreateEdgeRevisionInput struct {
	ProjectID  string         `json:"project_id,omitempty"`
	EdgeID     string         `json:"edge_id,omitempty"`
	Rationale  string         `json:"rationale,omitempty"`
	Confidence float64        `json:"confidence,omitempty"`
	Properties map[string]any `json:"properties,omitempty"`
	CreatedBy  string         `json:"created_by,omitempty"`
}

type CreateBaselineInput struct {
	ProjectID    string `json:"project_id,omitempty"`
	Name         string `json:"name"`
	Description  string `json:"description,omitempty"`
	BaselineType string `json:"baseline_type"`
	CreatedBy    string `json:"created_by,omitempty"`
}

type CreateBaselineSignatureInput struct {
	ProjectID  string `json:"project_id,omitempty"`
	BaselineID string `json:"baseline_id,omitempty"`
	Decision   string `json:"decision"`
	Comment    string `json:"comment,omitempty"`
	SignerID   string `json:"signer_id,omitempty"`
}

type Baseline struct {
	ID           string              `json:"id"`
	ProjectID    string              `json:"project_id"`
	Name         string              `json:"name"`
	Description  string              `json:"description,omitempty"`
	BaselineType string              `json:"baseline_type"`
	CreatedBy    string              `json:"created_by,omitempty"`
	CreatedAt    time.Time           `json:"created_at"`
	Locked       bool                `json:"locked"`
	Items        []BaselineItem      `json:"items,omitempty"`
	Signatures   []BaselineSignature `json:"signatures,omitempty"`
}

type BaselineItem struct {
	BaselineID string `json:"baseline_id,omitempty"`
	ItemType   string `json:"item_type"`
	ItemID     string `json:"item_id"`
	RevisionID string `json:"revision_id"`
}

type BaselineSignature struct {
	ID         string    `json:"id"`
	ProjectID  string    `json:"project_id"`
	BaselineID string    `json:"baseline_id"`
	SignerID   string    `json:"signer_id"`
	Decision   string    `json:"decision"`
	Comment    string    `json:"comment,omitempty"`
	SignedAt   time.Time `json:"signed_at"`
}

type BaselineCompareResponse struct {
	SourceBaseline *Baseline          `json:"source_baseline"`
	TargetBaseline *Baseline          `json:"target_baseline"`
	Summary        map[string]int     `json:"summary"`
	Added          []BaselineDiffItem `json:"added"`
	Removed        []BaselineDiffItem `json:"removed"`
	Changed        []BaselineDiffItem `json:"changed"`
}

type BaselineDiffItem struct {
	ItemType       string `json:"item_type"`
	ItemID         string `json:"item_id"`
	FromRevisionID string `json:"from_revision_id,omitempty"`
	ToRevisionID   string `json:"to_revision_id,omitempty"`
}

type ArtifactBlob struct {
	ID            string    `json:"id"`
	SHA256        string    `json:"sha256"`
	Blake3        string    `json:"blake3,omitempty"`
	ByteSize      int64     `json:"byte_size"`
	MIMEType      string    `json:"mime_type,omitempty"`
	StorageBucket string    `json:"storage_bucket"`
	StorageKey    string    `json:"storage_key"`
	CreatedAt     time.Time `json:"created_at"`
}

type Artifact struct {
	ID            string         `json:"id"`
	ProjectID     string         `json:"project_id"`
	BlobID        string         `json:"blob_id"`
	Blob          *ArtifactBlob  `json:"blob,omitempty"`
	ArtifactType  string         `json:"artifact_type"`
	FileName      string         `json:"file_name"`
	ParserStatus  string         `json:"parser_status"`
	ParserName    string         `json:"parser_name,omitempty"`
	ParserVersion string         `json:"parser_version,omitempty"`
	Metadata      map[string]any `json:"metadata"`
	UploadedBy    string         `json:"uploaded_by,omitempty"`
	UploadedAt    time.Time      `json:"uploaded_at"`
	ArchivedAt    *time.Time     `json:"archived_at,omitempty"`
}

type ArtifactLink struct {
	ID         string     `json:"id"`
	ProjectID  string     `json:"project_id"`
	ArtifactID string     `json:"artifact_id"`
	NodeID     string     `json:"node_id"`
	LinkType   string     `json:"link_type"`
	Rationale  string     `json:"rationale,omitempty"`
	CreatedBy  string     `json:"created_by,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	ArchivedAt *time.Time `json:"archived_at,omitempty"`
}

type AuditEvent struct {
	ID           string         `json:"id"`
	OrgID        string         `json:"org_id"`
	ProjectID    string         `json:"project_id,omitempty"`
	ActorID      string         `json:"actor_id,omitempty"`
	Action       string         `json:"action"`
	ResourceType string         `json:"resource_type"`
	ResourceID   string         `json:"resource_id,omitempty"`
	RequestID    string         `json:"request_id,omitempty"`
	IPHash       string         `json:"ip_hash,omitempty"`
	Before       map[string]any `json:"before,omitempty"`
	After        map[string]any `json:"after,omitempty"`
	CreatedAt    time.Time      `json:"created_at"`
}

type CreateAuditEventInput struct {
	OrgID        string         `json:"org_id"`
	ProjectID    string         `json:"project_id,omitempty"`
	ActorID      string         `json:"actor_id,omitempty"`
	Action       string         `json:"action"`
	ResourceType string         `json:"resource_type"`
	ResourceID   string         `json:"resource_id,omitempty"`
	RequestID    string         `json:"request_id,omitempty"`
	IPHash       string         `json:"ip_hash,omitempty"`
	Before       map[string]any `json:"before,omitempty"`
	After        map[string]any `json:"after,omitempty"`
}

type CreateArtifactInput struct {
	ProjectID     string         `json:"project_id,omitempty"`
	SHA256        string         `json:"sha256"`
	ByteSize      int64          `json:"byte_size"`
	MIMEType      string         `json:"mime_type,omitempty"`
	StorageBucket string         `json:"storage_bucket"`
	StorageKey    string         `json:"storage_key"`
	ArtifactType  string         `json:"artifact_type"`
	FileName      string         `json:"file_name"`
	ParserStatus  string         `json:"parser_status,omitempty"`
	ParserName    string         `json:"parser_name,omitempty"`
	ParserVersion string         `json:"parser_version,omitempty"`
	Metadata      map[string]any `json:"metadata,omitempty"`
	UploadedBy    string         `json:"uploaded_by,omitempty"`
}

type CreateArtifactLinkInput struct {
	ProjectID  string `json:"project_id,omitempty"`
	ArtifactID string `json:"artifact_id,omitempty"`
	NodeID     string `json:"node_id"`
	LinkType   string `json:"link_type,omitempty"`
	Rationale  string `json:"rationale,omitempty"`
	CreatedBy  string `json:"created_by,omitempty"`
}

type CreateManufacturingRouteInput struct {
	ProjectID   string                      `json:"project_id,omitempty"`
	PartNodeID  string                      `json:"part_node_id"`
	RouteKey    string                      `json:"route_key"`
	Title       string                      `json:"title"`
	Status      string                      `json:"status,omitempty"`
	Description string                      `json:"description,omitempty"`
	Operations  []CreateRouteOperationInput `json:"operations"`
	CreatedBy   string                      `json:"created_by,omitempty"`
}

type CreateRouteOperationInput struct {
	Sequence              int     `json:"sequence"`
	OperationType         string  `json:"operation_type"`
	Title                 string  `json:"title,omitempty"`
	Status                string  `json:"status,omitempty"`
	Machine               string  `json:"machine,omitempty"`
	Tool                  string  `json:"tool,omitempty"`
	Fixture               string  `json:"fixture,omitempty"`
	Setup                 string  `json:"setup,omitempty"`
	Material              string  `json:"material,omitempty"`
	TargetTolerance       string  `json:"target_tolerance,omitempty"`
	CycleTimeMin          float64 `json:"cycle_time_min,omitempty"`
	InspectionMethod      string  `json:"inspection_method,omitempty"`
	FeatureNodeID         string  `json:"feature_node_id,omitempty"`
	ProcessCapabilityCp   float64 `json:"process_capability_cp,omitempty"`
	ProcessCapabilityCpk  float64 `json:"process_capability_cpk,omitempty"`
	ExpectedScrapRate     float64 `json:"expected_scrap_rate,omitempty"`
	WorkInstructionNodeID string  `json:"work_instruction_node_id,omitempty"`
}

type ManufacturingRouteResponse struct {
	Route      *Node                    `json:"route"`
	Operations []ManufacturingOperation `json:"operations"`
	Edges      []*Edge                  `json:"edges"`
}

type ManufacturingOperation struct {
	Operation      *Node `json:"operation"`
	InspectionPlan *Node `json:"inspection_plan,omitempty"`
}

type CreateInspectionResultInput struct {
	ProjectID            string   `json:"project_id,omitempty"`
	InspectionPlanNodeID string   `json:"inspection_plan_node_id"`
	FeatureNodeID        string   `json:"feature_node_id,omitempty"`
	OperationNodeID      string   `json:"operation_node_id,omitempty"`
	ResultKey            string   `json:"result_key"`
	Title                string   `json:"title,omitempty"`
	Result               string   `json:"result,omitempty"`
	PartNumber           string   `json:"part_number,omitempty"`
	Revision             string   `json:"revision,omitempty"`
	FeatureID            string   `json:"feature_id,omitempty"`
	Nominal              *float64 `json:"nominal,omitempty"`
	LowerTolerance       *float64 `json:"lower_tol,omitempty"`
	UpperTolerance       *float64 `json:"upper_tol,omitempty"`
	Measured             *float64 `json:"measured,omitempty"`
	Unit                 string   `json:"unit,omitempty"`
	Machine              string   `json:"machine,omitempty"`
	Operator             string   `json:"operator,omitempty"`
	MeasuredAt           string   `json:"measured_at,omitempty"`
	CreatedBy            string   `json:"created_by,omitempty"`
}

type InspectionResultResponse struct {
	Result        *Node   `json:"result"`
	Nonconformity *Node   `json:"nonconformity,omitempty"`
	Edges         []*Edge `json:"edges"`
}

type GraphNeighborhood struct {
	Nodes []*Node `json:"nodes"`
	Edges []*Edge `json:"edges"`
}

type QualitySummaryReport struct {
	ProjectID                         string                      `json:"project_id"`
	Summary                           map[string]int              `json:"summary"`
	FailuresByPartRevision            []QualityFailureBucket      `json:"failures_by_part_revision"`
	FailuresByFeature                 []QualityFailureBucket      `json:"failures_by_feature"`
	FailuresByOperation               []QualityFailureBucket      `json:"failures_by_operation"`
	FeatureInspectionCoverage         []FeatureInspectionCoverage `json:"feature_inspection_coverage"`
	RequirementsWithFailedInspections []FailedRequirement         `json:"requirements_with_failed_inspections"`
	OpenNonconformities               []OpenNonconformity         `json:"open_nonconformities"`
}

type QualityFailureBucket struct {
	Key         string `json:"key"`
	NodeID      string `json:"node_id,omitempty"`
	NodeType    string `json:"node_type,omitempty"`
	ExternalKey string `json:"external_key,omitempty"`
	Title       string `json:"title"`
	Status      string `json:"status,omitempty"`
	PartNumber  string `json:"part_number,omitempty"`
	Revision    string `json:"revision,omitempty"`
	Count       int    `json:"count"`
}

type FeatureInspectionCoverage struct {
	FeatureID             string `json:"feature_id"`
	ExternalKey           string `json:"external_key,omitempty"`
	Title                 string `json:"title"`
	Status                string `json:"status"`
	Coverage              string `json:"coverage"`
	InspectionPlanCount   int    `json:"inspection_plan_count"`
	InspectionResultCount int    `json:"inspection_result_count"`
	FailedInspectionCount int    `json:"failed_inspection_count"`
}

type FailedRequirement struct {
	RequirementID          string              `json:"requirement_id"`
	ExternalKey            string              `json:"external_key,omitempty"`
	Title                  string              `json:"title"`
	Status                 string              `json:"status"`
	FailedInspectionCount  int                 `json:"failed_inspection_count"`
	OpenNonconformityCount int                 `json:"open_nonconformity_count"`
	FailedInspections      []QualityLinkedNode `json:"failed_inspections"`
	OpenNonconformities    []QualityLinkedNode `json:"open_nonconformities"`
}

type OpenNonconformity struct {
	NonconformityID  string              `json:"nonconformity_id"`
	ExternalKey      string              `json:"external_key,omitempty"`
	Title            string              `json:"title"`
	Status           string              `json:"status"`
	InspectionResult *QualityLinkedNode  `json:"inspection_result,omitempty"`
	TargetNodes      []QualityLinkedNode `json:"target_nodes"`
}

type QualityLinkedNode struct {
	NodeID      string `json:"node_id"`
	NodeType    string `json:"node_type"`
	ExternalKey string `json:"external_key,omitempty"`
	Title       string `json:"title"`
	Status      string `json:"status"`
}

const (
	CoverageComplete        = "complete"
	CoverageUnallocated     = "unallocated"
	CoverageUnverified      = "unverified"
	CoverageEvidenceMissing = "evidence_missing"
)

type RequirementCoverageReport struct {
	ProjectID    string                `json:"project_id"`
	Summary      map[string]int        `json:"summary"`
	Requirements []RequirementCoverage `json:"requirements"`
}

type RequirementCoverage struct {
	RequirementID string         `json:"requirement_id"`
	ExternalKey   string         `json:"external_key,omitempty"`
	Title         string         `json:"title"`
	Status        string         `json:"status"`
	Coverage      string         `json:"coverage"`
	AllocatedTo   []CoverageLink `json:"allocated_to"`
	VerifiedBy    []CoverageLink `json:"verified_by"`
	Evidence      []CoverageLink `json:"evidence"`
	Gaps          []string       `json:"gaps"`
}

type CoverageLink struct {
	NodeID   string `json:"node_id"`
	NodeType string `json:"node_type"`
	Title    string `json:"title"`
	Status   string `json:"status"`
	EdgeID   string `json:"edge_id"`
	EdgeType string `json:"edge_type"`
	Accepted bool   `json:"accepted,omitempty"`
}

type ImpactRequest struct {
	ProjectID        string   `json:"project_id,omitempty"`
	StartNodeID      string   `json:"start_node_id"`
	MaxDepth         int      `json:"max_depth"`
	Direction        string   `json:"direction"`
	IncludeEdgeTypes []string `json:"include_edge_types,omitempty"`
	ExcludeNodeTypes []string `json:"exclude_node_types,omitempty"`
	IncludePaths     bool     `json:"include_paths"`
	RiskWeighting    bool     `json:"risk_weighting"`
}

type ImpactResponse struct {
	StartNode *Node          `json:"start_node"`
	Summary   map[string]int `json:"summary"`
	Impacts   []Impact       `json:"impacts"`
	Edges     []*Edge        `json:"edges,omitempty"`
	Meta      map[string]any `json:"meta,omitempty"`
}

type Impact struct {
	NodeID      string   `json:"node_id"`
	NodeType    string   `json:"node_type"`
	Title       string   `json:"title"`
	Status      string   `json:"status"`
	Depth       int      `json:"depth"`
	ImpactScore int      `json:"impact_score"`
	Path        []string `json:"path,omitempty"`
	Reason      string   `json:"reason"`
}

type SearchResult struct {
	ResourceType string `json:"resource_type"`
	ResourceID   string `json:"resource_id"`
	Title        string `json:"title"`
	Snippet      string `json:"snippet"`
}

type ArtifactManifestExport struct {
	SchemaVersion string          `json:"schema_version"`
	ProjectID     string          `json:"project_id"`
	Artifacts     []*Artifact     `json:"artifacts"`
	ArtifactBlobs []*ArtifactBlob `json:"artifact_blobs"`
	ArtifactLinks []*ArtifactLink `json:"artifact_links"`
}

type BaselineManifestExport struct {
	SchemaVersion      string              `json:"schema_version"`
	ProjectID          string              `json:"project_id"`
	Baselines          []*Baseline         `json:"baselines"`
	BaselineItems      []BaselineItem      `json:"baseline_items"`
	BaselineSignatures []BaselineSignature `json:"baseline_signatures"`
}

type ExportDocument struct {
	FileName    string `json:"file_name"`
	ContentType string `json:"content_type"`
	Body        []byte `json:"-"`
}
