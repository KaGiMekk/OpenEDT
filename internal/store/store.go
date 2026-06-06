package store

import (
	"context"

	"github.com/openedt/openedt/internal/graph"
	"github.com/openedt/openedt/internal/manifest"
)

type GraphStore interface {
	Health(ctx context.Context) error
	UpsertUser(ctx context.Context, input graph.UpsertUserInput) (*graph.User, error)
	CreateOrganization(ctx context.Context, input graph.CreateOrganizationInput) (*graph.Organization, error)
	AddOrganizationMember(ctx context.Context, input graph.AddOrganizationMemberInput) (*graph.OrganizationMember, error)
	GetOrganizationRole(ctx context.Context, orgID string, userID string) (string, error)
	ListOrganizationMembers(ctx context.Context, orgID string) ([]*graph.OrganizationMember, error)
	CreateProject(ctx context.Context, input graph.CreateProjectInput) (*graph.Project, error)
	AddProjectMember(ctx context.Context, input graph.AddProjectMemberInput) (*graph.ProjectMember, error)
	GetProjectRole(ctx context.Context, projectID string, userID string) (string, error)
	ListProjectMembers(ctx context.Context, projectID string) ([]*graph.ProjectMember, error)
	CreateProjectAPIKey(ctx context.Context, input graph.CreateProjectAPIKeyInput) (*graph.CreateProjectAPIKeyResponse, error)
	ListProjectAPIKeys(ctx context.Context, projectID string) ([]*graph.APIKey, error)
	RevokeProjectAPIKey(ctx context.Context, projectID string, apiKeyID string) (*graph.APIKey, error)
	ResolveAPIKey(ctx context.Context, token string) (*graph.APIKey, *graph.User, error)
	CreateParserJob(ctx context.Context, input graph.CreateParserJobInput) (*graph.Job, error)
	ListProjectJobs(ctx context.Context, projectID string, jobType string, limit int) ([]*graph.Job, error)
	CreateWebhookSubscription(ctx context.Context, input graph.CreateWebhookSubscriptionInput) (*graph.WebhookSubscription, error)
	ListProjectWebhookSubscriptions(ctx context.Context, projectID string) ([]*graph.WebhookSubscription, error)
	ArchiveWebhookSubscription(ctx context.Context, projectID string, webhookID string) (*graph.WebhookSubscription, error)
	EnqueueWebhookDeliveries(ctx context.Context, event graph.WebhookDeliveryEvent) ([]*graph.Job, error)
	GetProject(ctx context.Context, projectID string) (*graph.Project, error)
	CreateNode(ctx context.Context, input graph.CreateNodeInput) (*graph.Node, error)
	GetNode(ctx context.Context, projectID string, nodeID string) (*graph.Node, error)
	ListNodes(ctx context.Context, projectID string, nodeType string, limit int) ([]*graph.Node, error)
	CreateNodeRevision(ctx context.Context, input graph.CreateNodeRevisionInput) (*graph.Node, error)
	ArchiveNode(ctx context.Context, projectID string, nodeID string) (*graph.Node, error)
	CreateEdge(ctx context.Context, input graph.CreateEdgeInput) (*graph.Edge, error)
	CreateEdgeRevision(ctx context.Context, input graph.CreateEdgeRevisionInput) (*graph.Edge, error)
	ArchiveEdge(ctx context.Context, projectID string, edgeID string) (*graph.Edge, error)
	ListEdges(ctx context.Context, projectID string) ([]*graph.Edge, error)
	CreateBaseline(ctx context.Context, input graph.CreateBaselineInput) (*graph.Baseline, error)
	CreateBaselineSignature(ctx context.Context, input graph.CreateBaselineSignatureInput) (*graph.BaselineSignature, error)
	GetBaseline(ctx context.Context, projectID string, baselineID string) (*graph.Baseline, error)
	CompareBaselines(ctx context.Context, projectID string, sourceBaselineID string, targetBaselineID string) (*graph.BaselineCompareResponse, error)
	CreateArtifact(ctx context.Context, input graph.CreateArtifactInput) (*graph.Artifact, error)
	GetArtifact(ctx context.Context, projectID string, artifactID string) (*graph.Artifact, error)
	ArchiveArtifact(ctx context.Context, projectID string, artifactID string) (*graph.Artifact, error)
	CreateArtifactLink(ctx context.Context, input graph.CreateArtifactLinkInput) (*graph.ArtifactLink, error)
	ListArtifactLinks(ctx context.Context, projectID string, artifactID string) ([]*graph.ArtifactLink, error)
	ListNodeArtifactLinks(ctx context.Context, projectID string, nodeID string) ([]*graph.ArtifactLink, error)
	CreateManufacturingRoute(ctx context.Context, input graph.CreateManufacturingRouteInput) (*graph.ManufacturingRouteResponse, error)
	CreateInspectionResult(ctx context.Context, input graph.CreateInspectionResultInput) (*graph.InspectionResultResponse, error)
	CreateImportPreview(ctx context.Context, projectID string, imported manifest.ImportManifest) (*manifest.ImportPreview, error)
	GetImportPreview(ctx context.Context, projectID string, importID string) (*manifest.ImportPreview, error)
	CommitImportPreview(ctx context.Context, projectID string, importID string) (*manifest.ImportCommitResponse, error)
	CreateAuditEvent(ctx context.Context, input graph.CreateAuditEventInput) (*graph.AuditEvent, error)
	ListOrganizationAuditEvents(ctx context.Context, orgID string, limit int) ([]*graph.AuditEvent, error)
	ListProjectAuditEvents(ctx context.Context, projectID string, limit int) ([]*graph.AuditEvent, error)
	RequirementCoverage(ctx context.Context, projectID string) (*graph.RequirementCoverageReport, error)
	QualitySummary(ctx context.Context, projectID string) (*graph.QualitySummaryReport, error)
	ExportProjectGraph(ctx context.Context, projectID string, format string) (*graph.ExportDocument, error)
	ExportTraceability(ctx context.Context, projectID string, format string) (*graph.ExportDocument, error)
	ExportImpact(ctx context.Context, req graph.ImpactRequest, format string) (*graph.ExportDocument, error)
	ExportArtifactManifest(ctx context.Context, projectID string, format string) (*graph.ExportDocument, error)
	ExportBaselineManifest(ctx context.Context, projectID string, format string) (*graph.ExportDocument, error)
	Neighborhood(ctx context.Context, req graph.ImpactRequest) (*graph.GraphNeighborhood, error)
	Impact(ctx context.Context, req graph.ImpactRequest) (*graph.ImpactResponse, error)
	Search(ctx context.Context, projectID string, query string, limit int) ([]graph.SearchResult, error)
}

type NotFoundError struct {
	Resource string
	ID       string
}

func (e NotFoundError) Error() string {
	return e.Resource + " not found: " + e.ID
}

type ConflictError struct {
	Message string
}

func (e ConflictError) Error() string {
	return e.Message
}
