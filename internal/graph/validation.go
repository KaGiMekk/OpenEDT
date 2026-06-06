package graph

import (
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
)

var slugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,62}[a-z0-9]$`)
var projectKeyPattern = regexp.MustCompile(`^[A-Z][A-Z0-9-]{1,16}$`)
var emailPattern = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)

var validNodeTypes = map[string]struct{}{
	NodeRequirement: {}, NodePart: {}, NodePartRevision: {}, NodeAssembly: {},
	NodeFeature: {}, NodeBOMItem: {}, NodeDesignDecision: {}, NodeSimulationRun: {},
	NodeTestCase: {}, NodeTestResult: {}, NodeManufacturingRoute: {}, NodeOperation: {},
	NodeInspectionPlan: {}, NodeInspectionResult: {}, NodeNonconformity: {}, NodeSupplier: {},
	NodeMaterial: {}, NodeMaintenanceLog: {}, NodeRisk: {}, NodeArtifact: {}, NodeBaseline: {},
}

var validEdgeTypes = map[string]struct{}{
	EdgeDerivesFrom: {}, EdgeSatisfies: {}, EdgeAllocatedTo: {}, EdgeVerifiedBy: {},
	EdgeEvidencedBy: {}, EdgeContains: {}, EdgeHasFeature: {}, EdgeUsesMaterial: {},
	EdgeSourcedFrom: {}, EdgeManufacturedBy: {}, EdgeHasOperation: {}, EdgeInspectedBy: {},
	EdgeResultOf: {}, EdgeNonconformityAgainst: {}, EdgeJustifies: {}, EdgeAffects: {},
	EdgeSupersedes: {}, EdgeReferences: {},
}

var validRoles = map[string]struct{}{
	"owner": {}, "admin": {}, "engineer": {}, "reviewer": {}, "viewer": {}, "service_account": {},
}

var validAPIKeyScopes = map[string]struct{}{
	"project.read":     {},
	"project.write":    {},
	"artifact.upload":  {},
	"graph.write":      {},
	"baseline.compare": {},
	"review.approve":   {},
	"parser.enqueue":   {},
	"webhook.manage":   {},
}

var validArtifactLinkTypes = map[string]struct{}{
	"evidence":          {},
	"reference":         {},
	"work_instruction":  {},
	"source":            {},
	"simulation_result": {},
	"inspection_record": {},
}

var validOperationTypes = map[string]struct{}{
	"additive_manufacturing": {}, "cnc_milling": {}, "cnc_turning": {}, "laser_cutting": {},
	"sheet_metal_bending": {}, "welding": {}, "heat_treatment": {}, "surface_finishing": {},
	"assembly": {}, "inspection": {}, "packaging": {}, "other": {},
}

var validWebhookEventTypes = map[string]struct{}{
	WebhookEventImportCommitted: {},
	WebhookEventBaselineCreated: {},
	WebhookEventImpactCompleted: {},
}

func ValidateUserInput(input UpsertUserInput) error {
	if strings.TrimSpace(input.ID) == "" {
		return errors.New("id is required")
	}
	if !emailPattern.MatchString(strings.TrimSpace(input.Email)) {
		return errors.New("email must be valid")
	}
	if strings.TrimSpace(input.DisplayName) == "" {
		return errors.New("display_name is required")
	}
	return nil
}

func ValidateOrganizationMemberInput(input AddOrganizationMemberInput) error {
	if strings.TrimSpace(input.OrgID) == "" {
		return errors.New("org_id is required")
	}
	if strings.TrimSpace(input.UserID) == "" {
		return errors.New("user_id is required")
	}
	if _, ok := validRoles[input.Role]; !ok {
		return fmt.Errorf("unsupported role %q", input.Role)
	}
	return nil
}

func ValidateProjectMemberInput(input AddProjectMemberInput) error {
	if strings.TrimSpace(input.ProjectID) == "" {
		return errors.New("project_id is required")
	}
	if strings.TrimSpace(input.UserID) == "" {
		return errors.New("user_id is required")
	}
	if _, ok := validRoles[input.Role]; !ok {
		return fmt.Errorf("unsupported role %q", input.Role)
	}
	return nil
}

func DefaultAPIKeyScopes() []string {
	return []string{"project.read", "project.write", "artifact.upload", "graph.write", "baseline.compare"}
}

func ValidateProjectAPIKeyInput(input CreateProjectAPIKeyInput) error {
	if strings.TrimSpace(input.ProjectID) == "" {
		return errors.New("project_id is required")
	}
	if strings.TrimSpace(input.Name) == "" {
		return errors.New("name is required")
	}
	if len(input.Scopes) == 0 {
		return errors.New("at least one scope is required")
	}
	seen := map[string]struct{}{}
	for index, scope := range input.Scopes {
		scope = strings.TrimSpace(scope)
		if scope == "" {
			return fmt.Errorf("scopes[%d] is required", index)
		}
		if _, ok := validAPIKeyScopes[scope]; !ok {
			return fmt.Errorf("unsupported scope %q", scope)
		}
		if _, exists := seen[scope]; exists {
			return fmt.Errorf("scopes[%d] duplicates another scope", index)
		}
		seen[scope] = struct{}{}
	}
	return nil
}

func ValidateParserJobInput(input CreateParserJobInput) error {
	if strings.TrimSpace(input.ProjectID) == "" {
		return errors.New("project_id is required")
	}
	if strings.TrimSpace(input.PluginScriptPath) == "" {
		return errors.New("plugin_script_path is required")
	}
	if strings.TrimSpace(input.InputPath) == "" && strings.TrimSpace(input.ArtifactID) == "" {
		return errors.New("input_path or artifact_id is required")
	}
	for label, value := range map[string]string{
		"plugin_script_path": input.PluginScriptPath,
		"input_path":         input.InputPath,
		"artifact_id":        input.ArtifactID,
		"interpreter":        input.Interpreter,
	} {
		if strings.ContainsRune(value, '\x00') {
			return fmt.Errorf("%s must not contain NUL bytes", label)
		}
	}
	return nil
}

func ValidateOrganizationInput(input CreateOrganizationInput) error {
	if !slugPattern.MatchString(input.Slug) {
		return errors.New("slug must be 3-64 lowercase letters, numbers, or dashes")
	}
	if strings.TrimSpace(input.Name) == "" {
		return errors.New("name is required")
	}
	return nil
}

func ValidateProjectInput(input CreateProjectInput) error {
	if input.OrgID == "" {
		return errors.New("org_id is required")
	}
	if !projectKeyPattern.MatchString(input.Key) {
		return errors.New("key must be 2-17 uppercase letters, numbers, or dashes and start with a letter")
	}
	if strings.TrimSpace(input.Name) == "" {
		return errors.New("name is required")
	}
	if input.UnitSystem != "" && input.UnitSystem != "SI" && input.UnitSystem != "US" && input.UnitSystem != "mixed" {
		return errors.New("unit_system must be SI, US, or mixed")
	}
	return nil
}

func ValidateWebhookSubscriptionInput(input CreateWebhookSubscriptionInput) error {
	if strings.TrimSpace(input.ProjectID) == "" {
		return errors.New("project_id is required")
	}
	if strings.TrimSpace(input.CreatedBy) == "" {
		return errors.New("created_by is required")
	}
	if _, ok := validWebhookEventTypes[strings.TrimSpace(input.EventType)]; !ok {
		return fmt.Errorf("unsupported event_type %q", input.EventType)
	}
	parsed, err := url.Parse(strings.TrimSpace(input.TargetURL))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return errors.New("target_url must be an absolute URL")
	}
	if parsed.Scheme != "https" && parsed.Scheme != "http" {
		return errors.New("target_url scheme must be http or https")
	}
	if strings.TrimSpace(input.Secret) != "" && len(strings.TrimSpace(input.Secret)) < 16 {
		return errors.New("secret must be at least 16 characters when provided")
	}
	return nil
}

func ValidateNodeInput(input CreateNodeInput) error {
	if input.ProjectID == "" {
		return errors.New("project_id is required")
	}
	if _, ok := validNodeTypes[input.NodeType]; !ok {
		return fmt.Errorf("unsupported node_type %q", input.NodeType)
	}
	if strings.TrimSpace(input.Title) == "" {
		return errors.New("title is required")
	}
	if strings.TrimSpace(input.Status) == "" {
		return errors.New("status is required")
	}
	return nil
}

func ValidateNodeRevisionInput(input CreateNodeRevisionInput) error {
	if input.ProjectID == "" {
		return errors.New("project_id is required")
	}
	if strings.TrimSpace(input.NodeID) == "" {
		return errors.New("node_id is required")
	}
	if strings.TrimSpace(input.Title) == "" {
		return errors.New("title is required")
	}
	if strings.TrimSpace(input.Status) == "" {
		return errors.New("status is required")
	}
	return nil
}

func ValidateRequirementApprovalInput(_ ApproveRequirementInput) error {
	return nil
}

func ValidateEvidenceReviewInput(input ReviewEvidenceInput) error {
	switch strings.ToLower(strings.TrimSpace(input.Decision)) {
	case "accepted", "rejected":
		return nil
	case "":
		return errors.New("decision is required")
	default:
		return errors.New("decision must be accepted or rejected")
	}
}

func ValidateEdgeInput(input CreateEdgeInput) error {
	if input.ProjectID == "" {
		return errors.New("project_id is required")
	}
	if _, ok := validEdgeTypes[input.EdgeType]; !ok {
		return fmt.Errorf("unsupported edge_type %q", input.EdgeType)
	}
	if input.SrcNodeID == "" {
		return errors.New("src_node_id is required")
	}
	if input.DstNodeID == "" {
		return errors.New("dst_node_id is required")
	}
	if input.SrcNodeID == input.DstNodeID {
		return errors.New("edge cannot link a node to itself")
	}
	if input.Confidence < 0 || input.Confidence > 1 {
		return errors.New("confidence must be between 0 and 1")
	}
	return nil
}

func ValidateEdgeRevisionInput(input CreateEdgeRevisionInput) error {
	if input.ProjectID == "" {
		return errors.New("project_id is required")
	}
	if strings.TrimSpace(input.EdgeID) == "" {
		return errors.New("edge_id is required")
	}
	if input.Confidence < 0 || input.Confidence > 1 {
		return errors.New("confidence must be between 0 and 1")
	}
	return nil
}

func ValidateBaselineInput(input CreateBaselineInput) error {
	if input.ProjectID == "" {
		return errors.New("project_id is required")
	}
	if strings.TrimSpace(input.Name) == "" {
		return errors.New("name is required")
	}
	switch input.BaselineType {
	case "concept_review", "prototype_review", "design_review", "manufacturing_release", "customer_release", "audit_snapshot":
		return nil
	case "":
		return errors.New("baseline_type is required")
	default:
		return fmt.Errorf("unsupported baseline_type %q", input.BaselineType)
	}
}

func ValidateBaselineSignatureInput(input CreateBaselineSignatureInput) error {
	if input.ProjectID == "" {
		return errors.New("project_id is required")
	}
	if input.BaselineID == "" {
		return errors.New("baseline_id is required")
	}
	if input.SignerID == "" {
		return errors.New("signer_id is required")
	}
	switch strings.ToLower(strings.TrimSpace(input.Decision)) {
	case "approved", "rejected":
		return nil
	case "":
		return errors.New("decision is required")
	default:
		return errors.New("decision must be approved or rejected")
	}
}

func ValidateArtifactInput(input CreateArtifactInput) error {
	if input.ProjectID == "" {
		return errors.New("project_id is required")
	}
	if strings.TrimSpace(input.SHA256) == "" {
		return errors.New("sha256 is required")
	}
	if len(input.SHA256) != 64 {
		return errors.New("sha256 must be a 64 character hex digest")
	}
	if input.ByteSize < 0 {
		return errors.New("byte_size must be non-negative")
	}
	if strings.TrimSpace(input.StorageBucket) == "" {
		return errors.New("storage_bucket is required")
	}
	if strings.TrimSpace(input.StorageKey) == "" {
		return errors.New("storage_key is required")
	}
	if strings.TrimSpace(input.ArtifactType) == "" {
		return errors.New("artifact_type is required")
	}
	if strings.TrimSpace(input.FileName) == "" {
		return errors.New("file_name is required")
	}
	if filepath.Base(input.FileName) != input.FileName {
		return errors.New("file_name must not include a path")
	}
	if input.ParserStatus != "" {
		switch input.ParserStatus {
		case "not_parsed", "queued", "parsed", "failed":
		default:
			return fmt.Errorf("unsupported parser_status %q", input.ParserStatus)
		}
	}
	return nil
}

func ValidateArtifactLinkInput(input CreateArtifactLinkInput) error {
	if input.ProjectID == "" {
		return errors.New("project_id is required")
	}
	if strings.TrimSpace(input.ArtifactID) == "" {
		return errors.New("artifact_id is required")
	}
	if strings.TrimSpace(input.NodeID) == "" {
		return errors.New("node_id is required")
	}
	if strings.TrimSpace(input.LinkType) == "" {
		return errors.New("link_type is required")
	}
	if _, ok := validArtifactLinkTypes[input.LinkType]; !ok {
		return fmt.Errorf("unsupported link_type %q", input.LinkType)
	}
	return nil
}

func ValidateManufacturingRouteInput(input CreateManufacturingRouteInput) error {
	if strings.TrimSpace(input.ProjectID) == "" {
		return errors.New("project_id is required")
	}
	if strings.TrimSpace(input.PartNodeID) == "" {
		return errors.New("part_node_id is required")
	}
	if strings.TrimSpace(input.RouteKey) == "" {
		return errors.New("route_key is required")
	}
	if filepath.Base(input.RouteKey) != input.RouteKey {
		return errors.New("route_key must not include a path")
	}
	if strings.TrimSpace(input.Title) == "" {
		return errors.New("title is required")
	}
	if strings.TrimSpace(input.Status) == "" {
		return errors.New("status is required")
	}
	if len(input.Operations) == 0 {
		return errors.New("at least one operation is required")
	}
	seenSequences := map[int]struct{}{}
	for index, operation := range input.Operations {
		if operation.Sequence <= 0 {
			return fmt.Errorf("operations[%d].sequence must be positive", index)
		}
		if _, exists := seenSequences[operation.Sequence]; exists {
			return fmt.Errorf("operations[%d].sequence duplicates another operation", index)
		}
		seenSequences[operation.Sequence] = struct{}{}
		if _, ok := validOperationTypes[operation.OperationType]; !ok {
			return fmt.Errorf("operations[%d].operation_type is unsupported", index)
		}
		if strings.TrimSpace(operation.Status) == "" {
			return fmt.Errorf("operations[%d].status is required", index)
		}
		if operation.CycleTimeMin < 0 {
			return fmt.Errorf("operations[%d].cycle_time_min must be non-negative", index)
		}
		if operation.ProcessCapabilityCp < 0 || operation.ProcessCapabilityCpk < 0 {
			return fmt.Errorf("operations[%d].process capability values must be non-negative", index)
		}
		if operation.ExpectedScrapRate < 0 || operation.ExpectedScrapRate > 1 {
			return fmt.Errorf("operations[%d].expected_scrap_rate must be between 0 and 1", index)
		}
	}
	return nil
}

func ValidateInspectionResultInput(input CreateInspectionResultInput) error {
	if strings.TrimSpace(input.ProjectID) == "" {
		return errors.New("project_id is required")
	}
	if strings.TrimSpace(input.InspectionPlanNodeID) == "" {
		return errors.New("inspection_plan_node_id is required")
	}
	if strings.TrimSpace(input.ResultKey) == "" {
		return errors.New("result_key is required")
	}
	if filepath.Base(input.ResultKey) != input.ResultKey {
		return errors.New("result_key must not include a path")
	}
	switch strings.TrimSpace(input.Result) {
	case "", "pass", "fail", "pending":
	default:
		return errors.New("result must be pass, fail, or pending")
	}
	if input.Nominal != nil && input.LowerTolerance != nil && input.UpperTolerance != nil && input.Measured != nil {
		return nil
	}
	if strings.TrimSpace(input.Result) == "" {
		return errors.New("result is required when nominal, lower_tol, upper_tol, and measured are not all provided")
	}
	return nil
}

func ValidateAuditEventInput(input CreateAuditEventInput) error {
	if strings.TrimSpace(input.OrgID) == "" {
		return errors.New("org_id is required")
	}
	if strings.TrimSpace(input.Action) == "" {
		return errors.New("action is required")
	}
	if strings.TrimSpace(input.ResourceType) == "" {
		return errors.New("resource_type is required")
	}
	return nil
}
