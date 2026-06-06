package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/openedt/openedt/internal/artifacts"
	"github.com/openedt/openedt/internal/config"
	"github.com/openedt/openedt/internal/graph"
	"github.com/openedt/openedt/internal/manifest"
	"github.com/openedt/openedt/internal/pluginsandbox"
	"github.com/openedt/openedt/internal/store"
)

type Server struct {
	store     store.GraphStore
	blobStore artifacts.BlobStore
	log       *slog.Logger
	cfg       config.API
	metrics   *metricsRegistry
	oidc      *oidcVerifier
	rateLimit *fixedWindowRateLimiter
	scanner   artifacts.MalwareScanner
}

const (
	headerActorID     = "X-OpenEDT-Actor-ID"
	headerActorEmail  = "X-OpenEDT-User-Email"
	headerActorName   = "X-OpenEDT-User-Name"
	headerAuthSubject = "X-OpenEDT-Auth-Subject"

	permissionProjectRead            = "project.read"
	permissionProjectWrite           = "project.write"
	permissionArtifactUpload         = "artifact.upload"
	permissionArtifactDeleteMetadata = "artifact.delete_metadata"
	permissionGraphWrite             = "graph.write"
	permissionBaselineCreate         = "baseline.create"
	permissionBaselineCompare        = "baseline.compare"
	permissionReviewApprove          = "review.approve"
	permissionParserEnqueue          = "parser.enqueue"
	permissionWebhookManage          = "webhook.manage"
	permissionAdminManageMembers     = "admin.manage_members"
)

type apiKeyContextKey struct{}

var rolePermissions = map[string]map[string]struct{}{
	"owner": {
		permissionProjectRead:            {},
		permissionProjectWrite:           {},
		permissionArtifactUpload:         {},
		permissionArtifactDeleteMetadata: {},
		permissionGraphWrite:             {},
		permissionBaselineCreate:         {},
		permissionBaselineCompare:        {},
		permissionReviewApprove:          {},
		permissionParserEnqueue:          {},
		permissionWebhookManage:          {},
		permissionAdminManageMembers:     {},
	},
	"admin": {
		permissionProjectRead:            {},
		permissionProjectWrite:           {},
		permissionArtifactUpload:         {},
		permissionArtifactDeleteMetadata: {},
		permissionGraphWrite:             {},
		permissionBaselineCreate:         {},
		permissionBaselineCompare:        {},
		permissionReviewApprove:          {},
		permissionParserEnqueue:          {},
		permissionWebhookManage:          {},
		permissionAdminManageMembers:     {},
	},
	"engineer": {
		permissionProjectRead:     {},
		permissionProjectWrite:    {},
		permissionArtifactUpload:  {},
		permissionGraphWrite:      {},
		permissionBaselineCompare: {},
	},
	"reviewer": {
		permissionProjectRead:     {},
		permissionBaselineCompare: {},
		permissionReviewApprove:   {},
	},
	"viewer": {
		permissionProjectRead:     {},
		permissionBaselineCompare: {},
	},
	"service_account": {
		permissionProjectRead:     {},
		permissionProjectWrite:    {},
		permissionArtifactUpload:  {},
		permissionGraphWrite:      {},
		permissionBaselineCompare: {},
		permissionReviewApprove:   {},
		permissionParserEnqueue:   {},
		permissionWebhookManage:   {},
	},
}

func New(cfg config.API, st store.GraphStore, logger *slog.Logger) http.Handler {
	handler, err := NewChecked(cfg, st, logger)
	if err == nil {
		return handler
	}
	if logger == nil {
		logger = slog.Default()
	}
	logger.Error("configure artifact storage", "error", err)
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "OpenEDT artifact storage is not configured", http.StatusInternalServerError)
	})
}

func NewChecked(cfg config.API, st store.GraphStore, logger *slog.Logger) (http.Handler, error) {
	if logger == nil {
		logger = slog.Default()
	}
	blobStore, err := artifacts.NewBlobStore(artifacts.BlobStoreConfig{
		Backend:        cfg.ArtifactStorageBackend,
		LocalPath:      cfg.ArtifactStoragePath,
		S3Endpoint:     cfg.ArtifactS3Endpoint,
		S3AccessKey:    cfg.ArtifactS3AccessKey,
		S3SecretKey:    cfg.ArtifactS3SecretKey,
		S3Bucket:       cfg.ArtifactS3Bucket,
		S3Region:       cfg.ArtifactS3Region,
		S3UseSSL:       cfg.ArtifactS3UseSSL,
		S3BucketLookup: cfg.ArtifactS3BucketLookup,
	})
	if err != nil {
		return nil, err
	}
	scanner, err := artifacts.NewHTTPMalwareScanner(cfg.MalwareScanURL, cfg.MalwareScanToken, cfg.MalwareScanTimeout)
	if err != nil {
		return nil, err
	}
	server := &Server{
		store:     st,
		blobStore: blobStore,
		log:       logger,
		cfg:       cfg,
		metrics:   newMetricsRegistry(),
		oidc:      newOIDCVerifier(cfg),
		rateLimit: newFixedWindowRateLimiter(cfg.RateLimitRequests, cfg.RateLimitWindow),
		scanner:   scanner,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", server.health)
	mux.HandleFunc("GET /metrics", server.metricsEndpoint)
	mux.HandleFunc("POST /api/v1/orgs", server.createOrganization)
	mux.HandleFunc("GET /api/v1/orgs/{org_id}/members", server.listOrganizationMembers)
	mux.HandleFunc("POST /api/v1/orgs/{org_id}/members", server.addOrganizationMember)
	mux.HandleFunc("GET /api/v1/orgs/{org_id}/audit-events", server.listOrganizationAuditEvents)
	mux.HandleFunc("POST /api/v1/projects", server.createProject)
	mux.HandleFunc("GET /api/v1/projects/{project_id}", server.getProject)
	mux.HandleFunc("POST /api/v1/projects/{project_id}/nodes", server.createNode)
	mux.HandleFunc("GET /api/v1/projects/{project_id}/nodes", server.listNodes)
	mux.HandleFunc("GET /api/v1/projects/{project_id}/nodes/{node_id}", server.getNode)
	mux.HandleFunc("PATCH /api/v1/projects/{project_id}/nodes/{node_id}", server.createNodeRevision)
	mux.HandleFunc("DELETE /api/v1/projects/{project_id}/nodes/{node_id}", server.archiveNode)
	mux.HandleFunc("GET /api/v1/projects/{project_id}/nodes/{node_id}/artifacts", server.listNodeArtifactLinks)
	mux.HandleFunc("POST /api/v1/projects/{project_id}/requirements/{node_id}/approve", server.approveRequirement)
	mux.HandleFunc("POST /api/v1/projects/{project_id}/evidence/{node_id}/review", server.reviewEvidence)
	mux.HandleFunc("POST /api/v1/projects/{project_id}/edges", server.createEdge)
	mux.HandleFunc("PATCH /api/v1/projects/{project_id}/edges/{edge_id}", server.createEdgeRevision)
	mux.HandleFunc("DELETE /api/v1/projects/{project_id}/edges/{edge_id}", server.archiveEdge)
	mux.HandleFunc("GET /api/v1/projects/{project_id}/members", server.listProjectMembers)
	mux.HandleFunc("POST /api/v1/projects/{project_id}/members", server.addProjectMember)
	mux.HandleFunc("GET /api/v1/projects/{project_id}/api-keys", server.listProjectAPIKeys)
	mux.HandleFunc("POST /api/v1/projects/{project_id}/api-keys", server.createProjectAPIKey)
	mux.HandleFunc("DELETE /api/v1/projects/{project_id}/api-keys/{api_key_id}", server.revokeProjectAPIKey)
	mux.HandleFunc("GET /api/v1/projects/{project_id}/parser-jobs", server.listParserJobs)
	mux.HandleFunc("POST /api/v1/projects/{project_id}/parser-jobs", server.createParserJob)
	mux.HandleFunc("GET /api/v1/projects/{project_id}/webhooks", server.listWebhooks)
	mux.HandleFunc("POST /api/v1/projects/{project_id}/webhooks", server.createWebhook)
	mux.HandleFunc("DELETE /api/v1/projects/{project_id}/webhooks/{webhook_id}", server.archiveWebhook)
	mux.HandleFunc("GET /api/v1/projects/{project_id}/requirements/coverage", server.requirementCoverage)
	mux.HandleFunc("GET /api/v1/projects/{project_id}/quality/summary", server.qualitySummary)
	mux.HandleFunc("POST /api/v1/projects/{project_id}/manufacturing-routes", server.createManufacturingRoute)
	mux.HandleFunc("POST /api/v1/projects/{project_id}/inspection-results", server.createInspectionResult)
	mux.HandleFunc("GET /api/v1/projects/{project_id}/graph/neighborhood", server.neighborhood)
	mux.HandleFunc("POST /api/v1/projects/{project_id}/impact", server.impact)
	mux.HandleFunc("GET /api/v1/projects/{project_id}/exports/graph", server.exportProjectGraph)
	mux.HandleFunc("GET /api/v1/projects/{project_id}/exports/traceability", server.exportTraceability)
	mux.HandleFunc("GET /api/v1/projects/{project_id}/exports/impact", server.exportImpact)
	mux.HandleFunc("GET /api/v1/projects/{project_id}/exports/artifacts", server.exportArtifactManifest)
	mux.HandleFunc("GET /api/v1/projects/{project_id}/exports/baselines", server.exportBaselineManifest)
	mux.HandleFunc("GET /api/v1/projects/{project_id}/search", server.search)
	mux.HandleFunc("GET /api/v1/projects/{project_id}/audit-events", server.listAuditEvents)
	mux.HandleFunc("POST /api/v1/projects/{project_id}/baselines", server.createBaseline)
	mux.HandleFunc("GET /api/v1/projects/{project_id}/baselines/{baseline_id}", server.getBaseline)
	mux.HandleFunc("POST /api/v1/projects/{project_id}/baselines/{baseline_id}/sign", server.signBaseline)
	mux.HandleFunc("GET /api/v1/projects/{project_id}/baselines/{baseline_id}/compare", server.compareBaseline)
	mux.HandleFunc("POST /api/v1/projects/{project_id}/artifacts", server.createArtifact)
	mux.HandleFunc("GET /api/v1/projects/{project_id}/artifacts/{artifact_id}", server.getArtifact)
	mux.HandleFunc("DELETE /api/v1/projects/{project_id}/artifacts/{artifact_id}", server.archiveArtifact)
	mux.HandleFunc("GET /api/v1/projects/{project_id}/artifacts/{artifact_id}/content", server.downloadArtifact)
	mux.HandleFunc("GET /api/v1/projects/{project_id}/artifacts/{artifact_id}/links", server.listArtifactLinks)
	mux.HandleFunc("POST /api/v1/projects/{project_id}/artifacts/{artifact_id}/links", server.createArtifactLink)
	mux.HandleFunc("POST /api/v1/projects/{project_id}/imports", server.createImportPreview)
	mux.HandleFunc("GET /api/v1/projects/{project_id}/imports/{import_id}", server.getImportPreview)
	mux.HandleFunc("POST /api/v1/projects/{project_id}/imports/{import_id}/commit", server.commitImportPreview)
	return server.recover(server.cors(server.requestLog(server.rateLimitRequests(mux)))), nil
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	if err := s.store.Health(r.Context()); err != nil {
		s.writeError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok",
		"time":   time.Now().UTC(),
	})
}

func (s *Server) metricsEndpoint(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write([]byte(s.metrics.render())); err != nil {
		s.log.Error("write metrics response", "error", err)
	}
}

func (s *Server) createOrganization(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireActor(w, r)
	if !ok {
		return
	}
	var input graph.CreateOrganizationInput
	if !s.decode(w, r, &input) {
		return
	}
	org, err := s.store.CreateOrganization(r.Context(), input)
	if err != nil {
		s.writeError(w, err)
		return
	}
	if _, err := s.store.AddOrganizationMember(r.Context(), graph.AddOrganizationMemberInput{
		OrgID:  org.ID,
		UserID: actor.ID,
		Role:   "owner",
	}); err != nil {
		s.writeError(w, err)
		return
	}
	s.audit(r, org.ID, "", "organization.create", "organization", org.ID, nil, org)
	s.writeJSON(w, http.StatusCreated, org)
}

func (s *Server) createProject(w http.ResponseWriter, r *http.Request) {
	var input graph.CreateProjectInput
	if !s.decode(w, r, &input) {
		return
	}
	actor, ok := s.requireOrganizationPermission(w, r, input.OrgID, permissionAdminManageMembers)
	if !ok {
		return
	}
	project, err := s.store.CreateProject(r.Context(), input)
	if err != nil {
		s.writeError(w, err)
		return
	}
	if _, err := s.store.AddProjectMember(r.Context(), graph.AddProjectMemberInput{
		ProjectID: project.ID,
		UserID:    actor.ID,
		Role:      "owner",
	}); err != nil {
		s.writeError(w, err)
		return
	}
	s.audit(r, project.OrgID, project.ID, "project.create", "project", project.ID, nil, project)
	s.writeJSON(w, http.StatusCreated, project)
}

func (s *Server) listOrganizationMembers(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireOrganizationPermission(w, r, r.PathValue("org_id"), permissionAdminManageMembers); !ok {
		return
	}
	members, err := s.store.ListOrganizationMembers(r.Context(), r.PathValue("org_id"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"members": members})
}

func (s *Server) addOrganizationMember(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireOrganizationPermission(w, r, r.PathValue("org_id"), permissionAdminManageMembers); !ok {
		return
	}
	var input graph.AddOrganizationMemberRequest
	if !s.decode(w, r, &input) {
		return
	}
	targetUserID, err := uuid.Parse(strings.TrimSpace(input.UserID))
	if err != nil {
		s.writeError(w, fmt.Errorf("user_id must be a UUID"))
		return
	}
	user, err := s.store.UpsertUser(r.Context(), graph.UpsertUserInput{
		ID:          targetUserID.String(),
		Email:       strings.TrimSpace(input.Email),
		DisplayName: strings.TrimSpace(input.DisplayName),
	})
	if err != nil {
		s.writeError(w, err)
		return
	}
	member, err := s.store.AddOrganizationMember(r.Context(), graph.AddOrganizationMemberInput{
		OrgID:  r.PathValue("org_id"),
		UserID: user.ID,
		Role:   strings.TrimSpace(input.Role),
	})
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.audit(r, member.OrgID, "", "organization.member.add", "organization_member", member.UserID, nil, member)
	s.writeJSON(w, http.StatusCreated, member)
}

func (s *Server) listOrganizationAuditEvents(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireOrganizationPermission(w, r, r.PathValue("org_id"), permissionAdminManageMembers); !ok {
		return
	}
	events, err := s.store.ListOrganizationAuditEvents(r.Context(), r.PathValue("org_id"), parseLimit(r, 100))
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"events": events})
}

func (s *Server) getProject(w http.ResponseWriter, r *http.Request) {
	_, project, ok := s.requireProjectPermission(w, r, r.PathValue("project_id"), permissionProjectRead)
	if !ok {
		return
	}
	s.writeJSON(w, http.StatusOK, project)
}

func (s *Server) createNode(w http.ResponseWriter, r *http.Request) {
	actor, _, ok := s.requireProjectPermission(w, r, r.PathValue("project_id"), permissionGraphWrite)
	if !ok {
		return
	}
	var input graph.CreateNodeInput
	if !s.decode(w, r, &input) {
		return
	}
	input.ProjectID = r.PathValue("project_id")
	input.CreatedBy = actor.ID
	node, err := s.store.CreateNode(r.Context(), input)
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.auditProject(r, node.ProjectID, "graph.node.create", "node", node.ID, nil, node)
	s.writeJSON(w, http.StatusCreated, node)
}

func (s *Server) listNodes(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.requireProjectPermission(w, r, r.PathValue("project_id"), permissionProjectRead); !ok {
		return
	}
	limit := parseLimit(r, 100)
	nodes, err := s.store.ListNodes(r.Context(), r.PathValue("project_id"), r.URL.Query().Get("node_type"), limit)
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"nodes": nodes})
}

func (s *Server) getNode(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.requireProjectPermission(w, r, r.PathValue("project_id"), permissionProjectRead); !ok {
		return
	}
	node, err := s.store.GetNode(r.Context(), r.PathValue("project_id"), r.PathValue("node_id"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, node)
}

func (s *Server) createNodeRevision(w http.ResponseWriter, r *http.Request) {
	actor, _, ok := s.requireProjectPermission(w, r, r.PathValue("project_id"), permissionGraphWrite)
	if !ok {
		return
	}
	var input graph.CreateNodeRevisionInput
	if !s.decode(w, r, &input) {
		return
	}
	input.ProjectID = r.PathValue("project_id")
	input.NodeID = r.PathValue("node_id")
	input.CreatedBy = actor.ID
	node, err := s.store.CreateNodeRevision(r.Context(), input)
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.auditProject(r, node.ProjectID, "graph.node.revise", "node", node.ID, nil, node)
	s.writeJSON(w, http.StatusOK, node)
}

func (s *Server) archiveNode(w http.ResponseWriter, r *http.Request) {
	_, _, ok := s.requireProjectPermission(w, r, r.PathValue("project_id"), permissionGraphWrite)
	if !ok {
		return
	}
	node, err := s.store.ArchiveNode(r.Context(), r.PathValue("project_id"), r.PathValue("node_id"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.auditProject(r, node.ProjectID, "graph.node.archive", "node", node.ID, nil, node)
	s.writeJSON(w, http.StatusOK, node)
}

func (s *Server) approveRequirement(w http.ResponseWriter, r *http.Request) {
	actor, _, ok := s.requireProjectPermission(w, r, r.PathValue("project_id"), permissionReviewApprove)
	if !ok {
		return
	}
	var input graph.ApproveRequirementInput
	if !s.decode(w, r, &input) {
		return
	}
	if err := graph.ValidateRequirementApprovalInput(input); err != nil {
		s.writeError(w, err)
		return
	}
	projectID := r.PathValue("project_id")
	nodeID := r.PathValue("node_id")
	current, err := s.store.GetNode(r.Context(), projectID, nodeID)
	if err != nil {
		s.writeError(w, err)
		return
	}
	if current.NodeType != graph.NodeRequirement {
		s.writeError(w, fmt.Errorf("node %s is not a requirement", nodeID))
		return
	}
	node, err := s.store.CreateNodeRevision(r.Context(), graph.CreateNodeRevisionInput{
		ProjectID:    projectID,
		NodeID:       nodeID,
		Title:        current.CurrentRevision.Title,
		Status:       "approved",
		Properties:   copyProperties(current.CurrentRevision.Properties),
		CreatedBy:    actor.ID,
		ChangeReason: strings.TrimSpace(input.Comment),
	})
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.auditProject(r, node.ProjectID, "requirement.approve", "node", node.ID, current, node)
	s.writeJSON(w, http.StatusOK, node)
}

func (s *Server) reviewEvidence(w http.ResponseWriter, r *http.Request) {
	actor, _, ok := s.requireProjectPermission(w, r, r.PathValue("project_id"), permissionReviewApprove)
	if !ok {
		return
	}
	var input graph.ReviewEvidenceInput
	if !s.decode(w, r, &input) {
		return
	}
	input.Decision = strings.ToLower(strings.TrimSpace(input.Decision))
	if err := graph.ValidateEvidenceReviewInput(input); err != nil {
		s.writeError(w, err)
		return
	}
	projectID := r.PathValue("project_id")
	nodeID := r.PathValue("node_id")
	current, err := s.store.GetNode(r.Context(), projectID, nodeID)
	if err != nil {
		s.writeError(w, err)
		return
	}
	if !isReviewableEvidenceNodeType(current.NodeType) {
		s.writeError(w, fmt.Errorf("node %s is not a reviewable evidence node", nodeID))
		return
	}
	node, err := s.store.CreateNodeRevision(r.Context(), graph.CreateNodeRevisionInput{
		ProjectID:    projectID,
		NodeID:       nodeID,
		Title:        current.CurrentRevision.Title,
		Status:       input.Decision,
		Properties:   copyProperties(current.CurrentRevision.Properties),
		CreatedBy:    actor.ID,
		ChangeReason: strings.TrimSpace(input.Comment),
	})
	if err != nil {
		s.writeError(w, err)
		return
	}
	action := "evidence.reject"
	if input.Decision == "accepted" {
		action = "evidence.accept"
	}
	s.auditProject(r, node.ProjectID, action, "node", node.ID, current, node)
	s.writeJSON(w, http.StatusOK, node)
}

func (s *Server) listNodeArtifactLinks(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.requireProjectPermission(w, r, r.PathValue("project_id"), permissionProjectRead); !ok {
		return
	}
	links, err := s.store.ListNodeArtifactLinks(r.Context(), r.PathValue("project_id"), r.PathValue("node_id"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"artifact_links": links})
}

func (s *Server) createEdge(w http.ResponseWriter, r *http.Request) {
	actor, _, ok := s.requireProjectPermission(w, r, r.PathValue("project_id"), permissionGraphWrite)
	if !ok {
		return
	}
	var input graph.CreateEdgeInput
	if !s.decode(w, r, &input) {
		return
	}
	input.ProjectID = r.PathValue("project_id")
	input.CreatedBy = actor.ID
	edge, err := s.store.CreateEdge(r.Context(), input)
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.auditProject(r, edge.ProjectID, "graph.edge.create", "edge", edge.ID, nil, edge)
	s.writeJSON(w, http.StatusCreated, edge)
}

func (s *Server) createEdgeRevision(w http.ResponseWriter, r *http.Request) {
	actor, _, ok := s.requireProjectPermission(w, r, r.PathValue("project_id"), permissionGraphWrite)
	if !ok {
		return
	}
	var input graph.CreateEdgeRevisionInput
	if !s.decode(w, r, &input) {
		return
	}
	input.ProjectID = r.PathValue("project_id")
	input.EdgeID = r.PathValue("edge_id")
	input.CreatedBy = actor.ID
	edge, err := s.store.CreateEdgeRevision(r.Context(), input)
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.auditProject(r, edge.ProjectID, "graph.edge.revise", "edge", edge.ID, nil, edge)
	s.writeJSON(w, http.StatusOK, edge)
}

func (s *Server) archiveEdge(w http.ResponseWriter, r *http.Request) {
	_, _, ok := s.requireProjectPermission(w, r, r.PathValue("project_id"), permissionGraphWrite)
	if !ok {
		return
	}
	edge, err := s.store.ArchiveEdge(r.Context(), r.PathValue("project_id"), r.PathValue("edge_id"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.auditProject(r, edge.ProjectID, "graph.edge.archive", "edge", edge.ID, nil, edge)
	s.writeJSON(w, http.StatusOK, edge)
}

func (s *Server) listProjectMembers(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.requireProjectPermission(w, r, r.PathValue("project_id"), permissionAdminManageMembers); !ok {
		return
	}
	members, err := s.store.ListProjectMembers(r.Context(), r.PathValue("project_id"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"members": members})
}

func (s *Server) addProjectMember(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.requireProjectPermission(w, r, r.PathValue("project_id"), permissionAdminManageMembers); !ok {
		return
	}
	var input graph.AddProjectMemberRequest
	if !s.decode(w, r, &input) {
		return
	}
	targetUserID, err := uuid.Parse(strings.TrimSpace(input.UserID))
	if err != nil {
		s.writeError(w, fmt.Errorf("user_id must be a UUID"))
		return
	}
	user, err := s.store.UpsertUser(r.Context(), graph.UpsertUserInput{
		ID:          targetUserID.String(),
		Email:       strings.TrimSpace(input.Email),
		DisplayName: strings.TrimSpace(input.DisplayName),
	})
	if err != nil {
		s.writeError(w, err)
		return
	}
	member, err := s.store.AddProjectMember(r.Context(), graph.AddProjectMemberInput{
		ProjectID: r.PathValue("project_id"),
		UserID:    user.ID,
		Role:      strings.TrimSpace(input.Role),
	})
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.auditProject(r, member.ProjectID, "project.member.add", "project_member", member.UserID, nil, member)
	s.writeJSON(w, http.StatusCreated, member)
}

func (s *Server) listProjectAPIKeys(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.requireProjectPermission(w, r, r.PathValue("project_id"), permissionAdminManageMembers); !ok {
		return
	}
	keys, err := s.store.ListProjectAPIKeys(r.Context(), r.PathValue("project_id"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"api_keys": keys})
}

func (s *Server) createProjectAPIKey(w http.ResponseWriter, r *http.Request) {
	actor, _, ok := s.requireProjectPermission(w, r, r.PathValue("project_id"), permissionAdminManageMembers)
	if !ok {
		return
	}
	var input graph.CreateProjectAPIKeyInput
	if !s.decode(w, r, &input) {
		return
	}
	input.ProjectID = r.PathValue("project_id")
	input.CreatedBy = actor.ID
	response, err := s.store.CreateProjectAPIKey(r.Context(), input)
	if err != nil {
		s.writeError(w, err)
		return
	}
	if response.APIKey != nil {
		s.auditProject(r, response.APIKey.ProjectID, "api_key.create", "api_key", response.APIKey.ID, nil, response.APIKey)
	}
	s.writeJSON(w, http.StatusCreated, response)
}

func (s *Server) revokeProjectAPIKey(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.requireProjectPermission(w, r, r.PathValue("project_id"), permissionAdminManageMembers); !ok {
		return
	}
	apiKey, err := s.store.RevokeProjectAPIKey(r.Context(), r.PathValue("project_id"), r.PathValue("api_key_id"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.auditProject(r, apiKey.ProjectID, "api_key.revoke", "api_key", apiKey.ID, nil, apiKey)
	s.writeJSON(w, http.StatusOK, apiKey)
}

func (s *Server) listParserJobs(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.requireProjectPermission(w, r, r.PathValue("project_id"), permissionParserEnqueue); !ok {
		return
	}
	limit := parseLimit(r, 50)
	jobs, err := s.store.ListProjectJobs(r.Context(), r.PathValue("project_id"), pluginsandbox.JobTypeParserRun, limit)
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"jobs": jobs})
}

func (s *Server) createParserJob(w http.ResponseWriter, r *http.Request) {
	_, _, ok := s.requireProjectPermission(w, r, r.PathValue("project_id"), permissionParserEnqueue)
	if !ok {
		return
	}
	var input graph.CreateParserJobInput
	if !s.decode(w, r, &input) {
		return
	}
	input.ProjectID = r.PathValue("project_id")
	job, err := s.store.CreateParserJob(r.Context(), input)
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.auditProject(r, job.ProjectID, "parser.job.enqueue", "job", job.ID, nil, job)
	s.writeJSON(w, http.StatusCreated, job)
}

func (s *Server) listWebhooks(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.requireProjectPermission(w, r, r.PathValue("project_id"), permissionWebhookManage); !ok {
		return
	}
	subscriptions, err := s.store.ListProjectWebhookSubscriptions(r.Context(), r.PathValue("project_id"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"webhooks": subscriptions})
}

func (s *Server) createWebhook(w http.ResponseWriter, r *http.Request) {
	actor, _, ok := s.requireProjectPermission(w, r, r.PathValue("project_id"), permissionWebhookManage)
	if !ok {
		return
	}
	var input graph.CreateWebhookSubscriptionInput
	if !s.decode(w, r, &input) {
		return
	}
	input.ProjectID = r.PathValue("project_id")
	input.CreatedBy = actor.ID
	subscription, err := s.store.CreateWebhookSubscription(r.Context(), input)
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.auditProject(r, subscription.ProjectID, "webhook.create", "webhook", subscription.ID, nil, subscription)
	s.writeJSON(w, http.StatusCreated, subscription)
}

func (s *Server) archiveWebhook(w http.ResponseWriter, r *http.Request) {
	_, _, ok := s.requireProjectPermission(w, r, r.PathValue("project_id"), permissionWebhookManage)
	if !ok {
		return
	}
	subscription, err := s.store.ArchiveWebhookSubscription(r.Context(), r.PathValue("project_id"), r.PathValue("webhook_id"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.auditProject(r, subscription.ProjectID, "webhook.archive", "webhook", subscription.ID, nil, subscription)
	s.writeJSON(w, http.StatusOK, subscription)
}

func (s *Server) requirementCoverage(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.requireProjectPermission(w, r, r.PathValue("project_id"), permissionProjectRead); !ok {
		return
	}
	report, err := s.store.RequirementCoverage(r.Context(), r.PathValue("project_id"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, report)
}

func (s *Server) qualitySummary(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.requireProjectPermission(w, r, r.PathValue("project_id"), permissionProjectRead); !ok {
		return
	}
	report, err := s.store.QualitySummary(r.Context(), r.PathValue("project_id"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, report)
}

func (s *Server) createManufacturingRoute(w http.ResponseWriter, r *http.Request) {
	actor, _, ok := s.requireProjectPermission(w, r, r.PathValue("project_id"), permissionGraphWrite)
	if !ok {
		return
	}
	var input graph.CreateManufacturingRouteInput
	if !s.decode(w, r, &input) {
		return
	}
	input.ProjectID = r.PathValue("project_id")
	input.CreatedBy = actor.ID
	response, err := s.store.CreateManufacturingRoute(r.Context(), input)
	if err != nil {
		s.writeError(w, err)
		return
	}
	if response.Route != nil {
		s.auditProject(r, response.Route.ProjectID, "manufacturing_route.create", "manufacturing_route", response.Route.ID, nil, response)
	}
	s.writeJSON(w, http.StatusCreated, response)
}

func (s *Server) createInspectionResult(w http.ResponseWriter, r *http.Request) {
	actor, _, ok := s.requireProjectPermission(w, r, r.PathValue("project_id"), permissionGraphWrite)
	if !ok {
		return
	}
	var input graph.CreateInspectionResultInput
	if !s.decode(w, r, &input) {
		return
	}
	input.ProjectID = r.PathValue("project_id")
	input.CreatedBy = actor.ID
	response, err := s.store.CreateInspectionResult(r.Context(), input)
	if err != nil {
		s.writeError(w, err)
		return
	}
	if response.Result != nil {
		s.auditProject(r, response.Result.ProjectID, "inspection_result.create", "inspection_result", response.Result.ID, nil, response)
	}
	s.writeJSON(w, http.StatusCreated, response)
}

func (s *Server) neighborhood(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.requireProjectPermission(w, r, r.PathValue("project_id"), permissionProjectRead); !ok {
		return
	}
	req := graph.ImpactRequest{
		ProjectID:        r.PathValue("project_id"),
		StartNodeID:      r.URL.Query().Get("start_node_id"),
		Direction:        r.URL.Query().Get("direction"),
		MaxDepth:         parseInt(r.URL.Query().Get("max_depth"), 2),
		IncludeEdgeTypes: splitQueryList(r.URL.Query().Get("include_edge_types")),
		ExcludeNodeTypes: splitQueryList(r.URL.Query().Get("exclude_node_types")),
	}
	if req.StartNodeID == "" {
		s.writeError(w, fmt.Errorf("start_node_id is required"))
		return
	}
	neighborhood, err := s.store.Neighborhood(r.Context(), req)
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, neighborhood)
}

func (s *Server) impact(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.requireProjectPermission(w, r, r.PathValue("project_id"), permissionProjectRead); !ok {
		return
	}
	var req graph.ImpactRequest
	if !s.decode(w, r, &req) {
		return
	}
	req.ProjectID = r.PathValue("project_id")
	if req.StartNodeID == "" {
		s.writeError(w, fmt.Errorf("start_node_id is required"))
		return
	}
	started := time.Now()
	impact, err := s.store.Impact(r.Context(), req)
	s.metrics.recordImpactDuration(time.Since(started))
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.enqueueWebhookDeliveries(r, graph.WebhookDeliveryEvent{
		EventType:    graph.WebhookEventImpactCompleted,
		ProjectID:    req.ProjectID,
		ResourceType: "impact_report",
		ResourceID:   req.StartNodeID,
		Data: map[string]any{
			"start_node_id": req.StartNodeID,
			"direction":     req.Direction,
			"max_depth":     req.MaxDepth,
			"summary":       impact.Summary,
		},
	})
	s.writeJSON(w, http.StatusOK, impact)
}

func (s *Server) exportProjectGraph(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.requireProjectPermission(w, r, r.PathValue("project_id"), permissionProjectRead); !ok {
		return
	}
	doc, err := s.store.ExportProjectGraph(r.Context(), r.PathValue("project_id"), r.URL.Query().Get("format"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.writeExport(w, doc)
}

func (s *Server) exportTraceability(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.requireProjectPermission(w, r, r.PathValue("project_id"), permissionProjectRead); !ok {
		return
	}
	doc, err := s.store.ExportTraceability(r.Context(), r.PathValue("project_id"), r.URL.Query().Get("format"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.writeExport(w, doc)
}

func (s *Server) exportImpact(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.requireProjectPermission(w, r, r.PathValue("project_id"), permissionProjectRead); !ok {
		return
	}
	req := graph.ImpactRequest{
		ProjectID:        r.PathValue("project_id"),
		StartNodeID:      r.URL.Query().Get("start_node_id"),
		Direction:        r.URL.Query().Get("direction"),
		MaxDepth:         parseInt(r.URL.Query().Get("max_depth"), 4),
		IncludeEdgeTypes: splitQueryList(r.URL.Query().Get("include_edge_types")),
		ExcludeNodeTypes: splitQueryList(r.URL.Query().Get("exclude_node_types")),
		IncludePaths:     true,
		RiskWeighting:    r.URL.Query().Get("risk_weighting") == "true",
	}
	if req.StartNodeID == "" {
		s.writeError(w, fmt.Errorf("start_node_id is required"))
		return
	}
	doc, err := s.store.ExportImpact(r.Context(), req, r.URL.Query().Get("format"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.writeExport(w, doc)
}

func (s *Server) exportArtifactManifest(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.requireProjectPermission(w, r, r.PathValue("project_id"), permissionProjectRead); !ok {
		return
	}
	doc, err := s.store.ExportArtifactManifest(r.Context(), r.PathValue("project_id"), r.URL.Query().Get("format"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.writeExport(w, doc)
}

func (s *Server) exportBaselineManifest(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.requireProjectPermission(w, r, r.PathValue("project_id"), permissionProjectRead); !ok {
		return
	}
	doc, err := s.store.ExportBaselineManifest(r.Context(), r.PathValue("project_id"), r.URL.Query().Get("format"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.writeExport(w, doc)
}

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.requireProjectPermission(w, r, r.PathValue("project_id"), permissionProjectRead); !ok {
		return
	}
	results, err := s.store.Search(r.Context(), r.PathValue("project_id"), r.URL.Query().Get("q"), parseLimit(r, 25))
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"results": results})
}

func (s *Server) listAuditEvents(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.requireProjectPermission(w, r, r.PathValue("project_id"), permissionAdminManageMembers); !ok {
		return
	}
	events, err := s.store.ListProjectAuditEvents(r.Context(), r.PathValue("project_id"), parseLimit(r, 100))
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"events": events})
}

func (s *Server) createBaseline(w http.ResponseWriter, r *http.Request) {
	actor, _, ok := s.requireProjectPermission(w, r, r.PathValue("project_id"), permissionBaselineCreate)
	if !ok {
		return
	}
	var input graph.CreateBaselineInput
	if !s.decode(w, r, &input) {
		return
	}
	input.ProjectID = r.PathValue("project_id")
	input.CreatedBy = actor.ID
	started := time.Now()
	baseline, err := s.store.CreateBaseline(r.Context(), input)
	s.metrics.recordBaselineDuration(time.Since(started))
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.auditProject(r, baseline.ProjectID, "baseline.create", "baseline", baseline.ID, nil, baseline)
	s.enqueueWebhookDeliveries(r, graph.WebhookDeliveryEvent{
		EventType:    graph.WebhookEventBaselineCreated,
		ProjectID:    baseline.ProjectID,
		ResourceType: "baseline",
		ResourceID:   baseline.ID,
		Data: map[string]any{
			"name":          baseline.Name,
			"baseline_type": baseline.BaselineType,
			"item_count":    len(baseline.Items),
		},
	})
	s.writeJSON(w, http.StatusCreated, baseline)
}

func (s *Server) getBaseline(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.requireProjectPermission(w, r, r.PathValue("project_id"), permissionProjectRead); !ok {
		return
	}
	baseline, err := s.store.GetBaseline(r.Context(), r.PathValue("project_id"), r.PathValue("baseline_id"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, baseline)
}

func (s *Server) signBaseline(w http.ResponseWriter, r *http.Request) {
	actor, _, ok := s.requireProjectPermission(w, r, r.PathValue("project_id"), permissionReviewApprove)
	if !ok {
		return
	}
	var input graph.CreateBaselineSignatureInput
	if !s.decode(w, r, &input) {
		return
	}
	input.ProjectID = r.PathValue("project_id")
	input.BaselineID = r.PathValue("baseline_id")
	input.SignerID = actor.ID
	input.Decision = strings.ToLower(strings.TrimSpace(input.Decision))
	if err := graph.ValidateBaselineSignatureInput(input); err != nil {
		s.writeError(w, err)
		return
	}
	signature, err := s.store.CreateBaselineSignature(r.Context(), input)
	if err != nil {
		s.writeError(w, err)
		return
	}
	action := "baseline.reject"
	if signature.Decision == "approved" {
		action = "baseline.approve"
	}
	s.auditProject(r, signature.ProjectID, action, "baseline", signature.BaselineID, nil, signature)
	s.writeJSON(w, http.StatusCreated, signature)
}

func (s *Server) compareBaseline(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.requireProjectPermission(w, r, r.PathValue("project_id"), permissionBaselineCompare); !ok {
		return
	}
	targetBaselineID := r.URL.Query().Get("target_baseline_id")
	if targetBaselineID == "" {
		s.writeError(w, fmt.Errorf("target_baseline_id is required"))
		return
	}
	comparison, err := s.store.CompareBaselines(r.Context(), r.PathValue("project_id"), r.PathValue("baseline_id"), targetBaselineID)
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, comparison)
}

func (s *Server) createArtifact(w http.ResponseWriter, r *http.Request) {
	actor, _, ok := s.requireProjectPermission(w, r, r.PathValue("project_id"), permissionArtifactUpload)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, s.cfg.MaxUploadBytes+1)
	file, header, err := r.FormFile("file")
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"error": "bad_request", "message": "multipart field \"file\" is required"})
		return
	}
	defer file.Close()

	stored, err := s.blobStore.Store(r.Context(), header.Filename, file, s.cfg.MaxUploadBytes, s.cfg.AllowedUploadExts)
	if err != nil {
		s.writeError(w, err)
		return
	}
	scanStatus := "not_configured"
	if s.scanner != nil {
		localPath, cleanup, err := s.blobStore.Materialize(r.Context(), stored.StorageBucket, stored.StorageKey, header.Filename)
		if err != nil {
			s.log.Error("artifact_scan_materialize_failed", "sha256", stored.SHA256, "error", err)
			s.writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "malware_scan_unavailable", "message": "artifact malware scan could not be prepared"})
			return
		}
		defer cleanup()
		if err := s.scanner.Scan(r.Context(), localPath, header.Filename, stored.SHA256); err != nil {
			var detected artifacts.MalwareDetectedError
			if errors.As(err, &detected) {
				s.log.Warn("artifact_malware_detected", "sha256", stored.SHA256, "threat", detected.Threat)
				s.writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": "malware_detected", "message": detected.Error()})
				return
			}
			s.log.Error("artifact_malware_scan_failed", "sha256", stored.SHA256, "error", err)
			s.writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "malware_scan_unavailable", "message": "artifact malware scan failed"})
			return
		}
		scanStatus = "clean"
	}
	s.metrics.recordArtifactUploadBytes(stored.ByteSize)
	artifactType := strings.TrimSpace(r.FormValue("artifact_type"))
	if artifactType == "" {
		artifactType = "generic_document"
	}
	artifact, err := s.store.CreateArtifact(r.Context(), graph.CreateArtifactInput{
		ProjectID:     r.PathValue("project_id"),
		SHA256:        stored.SHA256,
		ByteSize:      stored.ByteSize,
		MIMEType:      stored.MIMEType,
		StorageBucket: stored.StorageBucket,
		StorageKey:    stored.StorageKey,
		ArtifactType:  artifactType,
		FileName:      header.Filename,
		UploadedBy:    actor.ID,
		Metadata: map[string]any{
			"source":               "multipart_upload",
			"original_header_size": header.Size,
			"malware_scan":         scanStatus,
		},
	})
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.auditProject(r, artifact.ProjectID, "artifact.upload", "artifact", artifact.ID, nil, artifact)
	s.writeJSON(w, http.StatusCreated, artifact)
}

func (s *Server) getArtifact(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.requireProjectPermission(w, r, r.PathValue("project_id"), permissionProjectRead); !ok {
		return
	}
	artifact, err := s.store.GetArtifact(r.Context(), r.PathValue("project_id"), r.PathValue("artifact_id"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, artifact)
}

func (s *Server) downloadArtifact(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.requireProjectPermission(w, r, r.PathValue("project_id"), permissionProjectRead); !ok {
		return
	}
	artifact, err := s.store.GetArtifact(r.Context(), r.PathValue("project_id"), r.PathValue("artifact_id"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	if artifact.Blob == nil {
		s.log.Error("artifact blob metadata missing", "project_id", artifact.ProjectID, "artifact_id", artifact.ID)
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "internal_server_error"})
		return
	}

	fileName := artifactDownloadFileName(artifact)
	etag := `"` + strings.ToLower(artifact.Blob.SHA256) + `"`
	contentType := strings.TrimSpace(artifact.Blob.MIMEType)
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	contentDisposition := mime.FormatMediaType("attachment", map[string]string{"filename": fileName})
	if contentDisposition == "" {
		contentDisposition = "attachment"
	}
	w.Header().Set("Cache-Control", "private, max-age=0, must-revalidate")
	w.Header().Set("Content-Disposition", contentDisposition)
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("ETag", etag)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if requestETagMatches(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}

	filePath, cleanup, err := s.blobStore.Materialize(
		r.Context(),
		artifact.Blob.StorageBucket,
		artifact.Blob.StorageKey,
		fileName,
	)
	if err != nil {
		s.log.Error("materialize artifact content", "project_id", artifact.ProjectID, "artifact_id", artifact.ID, "error", err)
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "internal_server_error"})
		return
	}
	defer cleanup()

	file, err := os.Open(filePath)
	if err != nil {
		s.log.Error("open artifact content", "project_id", artifact.ProjectID, "artifact_id", artifact.ID, "error", err)
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "internal_server_error"})
		return
	}
	defer file.Close()
	http.ServeContent(w, r, fileName, artifact.Blob.CreatedAt, file)
}

func (s *Server) archiveArtifact(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.requireProjectPermission(w, r, r.PathValue("project_id"), permissionArtifactDeleteMetadata); !ok {
		return
	}
	artifact, err := s.store.ArchiveArtifact(r.Context(), r.PathValue("project_id"), r.PathValue("artifact_id"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.auditProject(r, artifact.ProjectID, "artifact.archive", "artifact", artifact.ID, nil, artifact)
	s.writeJSON(w, http.StatusOK, artifact)
}

func (s *Server) listArtifactLinks(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.requireProjectPermission(w, r, r.PathValue("project_id"), permissionProjectRead); !ok {
		return
	}
	links, err := s.store.ListArtifactLinks(r.Context(), r.PathValue("project_id"), r.PathValue("artifact_id"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"artifact_links": links})
}

func (s *Server) createArtifactLink(w http.ResponseWriter, r *http.Request) {
	actor, _, ok := s.requireProjectPermission(w, r, r.PathValue("project_id"), permissionGraphWrite)
	if !ok {
		return
	}
	var input graph.CreateArtifactLinkInput
	if !s.decode(w, r, &input) {
		return
	}
	input.ProjectID = r.PathValue("project_id")
	input.ArtifactID = r.PathValue("artifact_id")
	input.CreatedBy = actor.ID
	link, err := s.store.CreateArtifactLink(r.Context(), input)
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.auditProject(r, link.ProjectID, "artifact.link", "artifact_link", link.ID, nil, link)
	s.writeJSON(w, http.StatusCreated, link)
}

func (s *Server) createImportPreview(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.requireProjectPermission(w, r, r.PathValue("project_id"), permissionGraphWrite); !ok {
		return
	}
	var imported manifest.ImportManifest
	if !s.decode(w, r, &imported) {
		return
	}
	preview, err := s.store.CreateImportPreview(r.Context(), r.PathValue("project_id"), imported)
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.auditProject(r, preview.ProjectID, "import.preview.create", "import", preview.ID, nil, preview)
	s.writeJSON(w, http.StatusCreated, preview)
}

func (s *Server) getImportPreview(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.requireProjectPermission(w, r, r.PathValue("project_id"), permissionProjectRead); !ok {
		return
	}
	preview, err := s.store.GetImportPreview(r.Context(), r.PathValue("project_id"), r.PathValue("import_id"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, preview)
}

func (s *Server) commitImportPreview(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.requireProjectPermission(w, r, r.PathValue("project_id"), permissionGraphWrite); !ok {
		return
	}
	response, err := s.store.CommitImportPreview(r.Context(), r.PathValue("project_id"), r.PathValue("import_id"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	if response.Preview != nil {
		s.auditProject(r, response.Preview.ProjectID, "import.commit", "import", response.Preview.ID, nil, response)
		s.enqueueWebhookDeliveries(r, graph.WebhookDeliveryEvent{
			EventType:    graph.WebhookEventImportCommitted,
			ProjectID:    response.Preview.ProjectID,
			ResourceType: "import",
			ResourceID:   response.Preview.ID,
			Data: map[string]any{
				"status":        response.Preview.Status,
				"created_nodes": response.CreatedNodes,
				"created_edges": response.CreatedEdges,
				"parser":        response.Preview.Parser.Name,
			},
		})
	}
	s.writeJSON(w, http.StatusOK, response)
}

func (s *Server) notImplemented(feature string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		s.writeJSON(w, http.StatusNotImplemented, map[string]any{
			"error":   "not_implemented",
			"message": feature + " endpoint is reserved by the v1 API shape and not implemented yet",
		})
	}
}

func (s *Server) requireActor(w http.ResponseWriter, r *http.Request) (*graph.User, bool) {
	if token := bearerToken(r); token != "" {
		apiKey, user, err := s.store.ResolveAPIKey(r.Context(), token)
		if err == nil {
			r.Header.Set(headerActorID, user.ID)
			r.Header.Set(headerActorEmail, user.Email)
			r.Header.Set(headerActorName, user.DisplayName)
			*r = *r.WithContext(context.WithValue(r.Context(), apiKeyContextKey{}, apiKey))
			return user, true
		}
		if s.authMode() == "oidc" {
			return s.requireOIDCActor(w, r, token)
		}
		if err != nil {
			s.writeUnauthorized(w, "invalid or revoked API key")
			return nil, false
		}
	}
	if s.authMode() == "api_key" {
		s.writeUnauthorized(w, "Authorization bearer API key is required")
		return nil, false
	}
	if s.authMode() == "oidc" {
		s.writeUnauthorized(w, "Authorization bearer OIDC token is required")
		return nil, false
	}
	if s.authMode() != "dev" {
		s.writeJSON(w, http.StatusNotImplemented, map[string]any{
			"error":   "auth_mode_not_implemented",
			"message": "supported OPENEDT_AUTH_MODE values are dev, api_key, and oidc",
		})
		return nil, false
	}
	actorID := strings.TrimSpace(r.Header.Get(headerActorID))
	if actorID == "" {
		s.writeUnauthorized(w, headerActorID+" header is required")
		return nil, false
	}
	parsedActorID, err := uuid.Parse(actorID)
	if err != nil {
		s.writeUnauthorized(w, headerActorID+" must be a UUID")
		return nil, false
	}
	actorID = parsedActorID.String()
	email := strings.TrimSpace(r.Header.Get(headerActorEmail))
	if email == "" {
		email = actorID + "@dev.openedt.local"
	}
	displayName := strings.TrimSpace(r.Header.Get(headerActorName))
	if displayName == "" {
		displayName = email
	}
	user, err := s.store.UpsertUser(r.Context(), graph.UpsertUserInput{
		ID:          actorID,
		Email:       email,
		DisplayName: displayName,
		AuthSubject: strings.TrimSpace(r.Header.Get(headerAuthSubject)),
	})
	if err != nil {
		s.writeError(w, err)
		return nil, false
	}
	r.Header.Set(headerActorID, user.ID)
	return user, true
}

func (s *Server) requireOIDCActor(w http.ResponseWriter, r *http.Request, token string) (*graph.User, bool) {
	claims, err := s.oidc.verify(r.Context(), token, time.Now())
	if err != nil {
		s.writeUnauthorized(w, "invalid OIDC token: "+err.Error())
		return nil, false
	}
	userID := oidcUserID(claims.Issuer, claims.Subject)
	email := oidcEmail(claims, userID)
	displayName := oidcDisplayName(claims, email)
	user, err := s.store.UpsertUser(r.Context(), graph.UpsertUserInput{
		ID:          userID,
		Email:       email,
		DisplayName: displayName,
		AuthSubject: oidcAuthSubject(claims.Issuer, claims.Subject),
	})
	if err != nil {
		s.writeError(w, err)
		return nil, false
	}
	r.Header.Set(headerActorID, user.ID)
	r.Header.Set(headerActorEmail, user.Email)
	r.Header.Set(headerActorName, user.DisplayName)
	r.Header.Set(headerAuthSubject, user.AuthSubject)
	return user, true
}

func (s *Server) requireOrganizationPermission(w http.ResponseWriter, r *http.Request, orgID string, permission string) (*graph.User, bool) {
	actor, ok := s.requireActor(w, r)
	if !ok {
		return nil, false
	}
	role, err := s.store.GetOrganizationRole(r.Context(), orgID, actor.ID)
	if err != nil {
		var notFound store.NotFoundError
		if errors.As(err, &notFound) {
			s.writeForbidden(w, "organization role does not permit "+permission)
			return nil, false
		}
		s.writeError(w, err)
		return nil, false
	}
	if !hasRolePermission(role, permission) {
		s.writeForbidden(w, "organization role does not permit "+permission)
		return nil, false
	}
	return actor, true
}

func (s *Server) requireProjectPermission(w http.ResponseWriter, r *http.Request, projectID string, permission string) (*graph.User, *graph.Project, bool) {
	actor, ok := s.requireActor(w, r)
	if !ok {
		return nil, nil, false
	}
	project, err := s.store.GetProject(r.Context(), projectID)
	if err != nil {
		s.writeError(w, err)
		return nil, nil, false
	}
	role, err := s.store.GetProjectRole(r.Context(), projectID, actor.ID)
	if err != nil {
		var notFound store.NotFoundError
		if errors.As(err, &notFound) {
			s.writeForbidden(w, "project role does not permit "+permission)
			return nil, nil, false
		}
		s.writeError(w, err)
		return nil, nil, false
	}
	if !hasRolePermission(role, permission) {
		s.writeForbidden(w, "project role does not permit "+permission)
		return nil, nil, false
	}
	if apiKey := apiKeyFromContext(r.Context()); apiKey != nil {
		if apiKey.ProjectID != projectID {
			s.writeForbidden(w, "API key is not scoped to this project")
			return nil, nil, false
		}
		if !apiKeyHasScope(apiKey, permission) {
			s.writeForbidden(w, "API key scope does not permit "+permission)
			return nil, nil, false
		}
	}
	return actor, project, true
}

func (s *Server) authMode() string {
	if strings.TrimSpace(s.cfg.AuthMode) == "" {
		return "dev"
	}
	return strings.ToLower(strings.TrimSpace(s.cfg.AuthMode))
}

func hasRolePermission(role string, permission string) bool {
	permissions := rolePermissions[role]
	if permissions == nil {
		return false
	}
	_, ok := permissions[permission]
	return ok
}

func bearerToken(r *http.Request) string {
	value := strings.TrimSpace(r.Header.Get("Authorization"))
	if value == "" {
		return ""
	}
	parts := strings.SplitN(value, " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return ""
	}
	return strings.TrimSpace(parts[1])
}

func apiKeyFromContext(ctx context.Context) *graph.APIKey {
	apiKey, _ := ctx.Value(apiKeyContextKey{}).(*graph.APIKey)
	return apiKey
}

func apiKeyHasScope(apiKey *graph.APIKey, permission string) bool {
	if apiKey == nil {
		return false
	}
	for _, scope := range apiKey.Scopes {
		if scope == permission {
			return true
		}
	}
	return false
}

func (s *Server) decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	defer r.Body.Close()
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"error": "bad_request", "message": err.Error()})
		return false
	}
	return true
}

func (s *Server) writeError(w http.ResponseWriter, err error) {
	status := http.StatusBadRequest
	var notFound store.NotFoundError
	var conflict store.ConflictError
	switch {
	case errors.As(err, &notFound):
		status = http.StatusNotFound
	case errors.As(err, &conflict):
		status = http.StatusConflict
	}
	s.writeJSON(w, status, map[string]any{
		"error":   http.StatusText(status),
		"message": err.Error(),
	})
}

func (s *Server) writeUnauthorized(w http.ResponseWriter, message string) {
	s.writeJSON(w, http.StatusUnauthorized, map[string]any{
		"error":   "unauthorized",
		"message": message,
	})
}

func (s *Server) writeForbidden(w http.ResponseWriter, message string) {
	s.writeJSON(w, http.StatusForbidden, map[string]any{
		"error":   "forbidden",
		"message": message,
	})
}

func (s *Server) writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		s.log.Error("write response", "error", err)
	}
}

func (s *Server) writeExport(w http.ResponseWriter, doc *graph.ExportDocument) {
	if doc == nil {
		s.writeError(w, fmt.Errorf("export document is required"))
		return
	}
	contentType := strings.TrimSpace(doc.ContentType)
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", contentType)
	if strings.TrimSpace(doc.FileName) != "" {
		w.Header().Set("Content-Disposition", `attachment; filename="`+strings.ReplaceAll(doc.FileName, `"`, "")+`"`)
	}
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write(doc.Body); err != nil {
		s.log.Error("write export response", "error", err)
	}
}

func (s *Server) auditProject(r *http.Request, projectID string, action string, resourceType string, resourceID string, before any, after any) {
	project, err := s.store.GetProject(r.Context(), projectID)
	if err != nil {
		s.log.Error("audit_project_lookup_failed", "project_id", projectID, "action", action, "error", err)
		return
	}
	s.audit(r, project.OrgID, project.ID, action, resourceType, resourceID, before, after)
}

func (s *Server) enqueueWebhookDeliveries(r *http.Request, event graph.WebhookDeliveryEvent) {
	jobs, err := s.store.EnqueueWebhookDeliveries(r.Context(), event)
	if err != nil {
		s.log.Warn("webhook_enqueue_failed", "project_id", event.ProjectID, "event_type", event.EventType, "error", err)
		return
	}
	if len(jobs) > 0 {
		s.log.Info("webhook_deliveries_enqueued", "project_id", event.ProjectID, "event_type", event.EventType, "count", len(jobs))
	}
}

func (s *Server) audit(r *http.Request, orgID string, projectID string, action string, resourceType string, resourceID string, before any, after any) {
	_, err := s.store.CreateAuditEvent(r.Context(), graph.CreateAuditEventInput{
		OrgID:        orgID,
		ProjectID:    projectID,
		ActorID:      r.Header.Get(headerActorID),
		Action:       action,
		ResourceType: resourceType,
		ResourceID:   resourceID,
		RequestID:    r.Header.Get("X-Request-ID"),
		IPHash:       clientIPHash(r, s.cfg.TrustProxyHeaders),
		Before:       payloadMap(before),
		After:        payloadMap(after),
	})
	if err != nil {
		s.log.Error("audit_write_failed", "action", action, "resource_type", resourceType, "resource_id", resourceID, "error", err)
	}
}

func payloadMap(value any) map[string]any {
	if value == nil {
		return map[string]any{}
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return map[string]any{"error": "payload_marshal_failed"}
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return map[string]any{"value": string(raw)}
	}
	return out
}

func clientIPHash(r *http.Request, trustProxyHeaders bool) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || host == "" {
		host = r.RemoteAddr
	}
	if trustProxyHeaders {
		forwarded := strings.TrimSpace(r.Header.Get("X-Forwarded-For"))
		if forwarded != "" {
			host = strings.TrimSpace(strings.Split(forwarded, ",")[0])
		}
	}
	if host == "" {
		return ""
	}
	digest := sha256.Sum256([]byte(host))
	return hex.EncodeToString(digest[:])
}

func (s *Server) requestLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		rec := &statusRecorder{ResponseWriter: w}
		next.ServeHTTP(rec, r)
		duration := time.Since(started)
		route := r.Pattern
		if route == "" {
			route = r.URL.Path
		}
		s.metrics.recordHTTP(r.Method, route, rec.status, duration)
		s.log.Info("http_request", "method", r.Method, "path", r.URL.Path, "route", route, "status", rec.status, "duration_ms", duration.Milliseconds())
	})
}

func (s *Server) cors(next http.Handler) http.Handler {
	allowed := map[string]struct{}{}
	for _, origin := range s.cfg.CORSAllowedOrigins {
		allowed[origin] = struct{}{}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if _, ok := allowed[origin]; ok {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Request-ID, "+headerActorID+", "+headerActorEmail+", "+headerActorName+", "+headerAuthSubject)
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Expose-Headers", "Accept-Ranges, Content-Disposition, Content-Length, Content-Range, Content-Type, ETag, Retry-After, X-RateLimit-Limit, X-RateLimit-Remaining, X-RateLimit-Reset")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) recover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if recovered := recover(); recovered != nil {
				s.log.Error("panic", "value", recovered)
				s.writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "internal_server_error"})
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func parseLimit(r *http.Request, fallback int) int {
	limit := parseInt(r.URL.Query().Get("limit"), fallback)
	if limit <= 0 {
		return fallback
	}
	return limit
}

func artifactDownloadFileName(artifact *graph.Artifact) string {
	fileName := path.Base(strings.ReplaceAll(strings.TrimSpace(artifact.FileName), "\\", "/"))
	if fileName == "" || fileName == "." || fileName == "/" {
		return artifact.ID
	}
	return fileName
}

func requestETagMatches(header string, etag string) bool {
	for _, candidate := range strings.Split(header, ",") {
		candidate = strings.TrimSpace(candidate)
		if candidate == "*" || candidate == etag || strings.TrimPrefix(candidate, "W/") == etag {
			return true
		}
	}
	return false
}

func parseInt(value string, fallback int) int {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return fallback
	}
	return parsed
}

func isReviewableEvidenceNodeType(nodeType string) bool {
	switch nodeType {
	case graph.NodeSimulationRun, graph.NodeTestResult, graph.NodeInspectionResult, graph.NodeArtifact:
		return true
	default:
		return false
	}
}

func copyProperties(input map[string]any) map[string]any {
	out := make(map[string]any, len(input))
	for key, value := range input {
		out[key] = value
	}
	return out
}

func splitQueryList(value string) []string {
	if value == "" {
		return nil
	}
	parts := strings.Split(value, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
