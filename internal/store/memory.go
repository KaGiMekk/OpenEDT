package store

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/openedt/openedt/internal/graph"
	"github.com/openedt/openedt/internal/manifest"
)

type MemoryStore struct {
	mu             sync.RWMutex
	users          map[string]*graph.User
	orgs           map[string]*graph.Organization
	orgMembers     map[string]map[string]*graph.OrganizationMember
	projects       map[string]*graph.Project
	projectMembers map[string]map[string]*graph.ProjectMember
	apiKeys        map[string]*memoryAPIKey
	jobs           map[string]*graph.Job
	webhooks       map[string]*memoryWebhookSubscription
	nodes          map[string]*graph.Node
	edges          map[string]*graph.Edge
	baselines      map[string]*graph.Baseline
	blobs          map[string]*graph.ArtifactBlob
	artifacts      map[string]*graph.Artifact
	artifactLinks  map[string]*graph.ArtifactLink
	imports        map[string]*memoryImport
	audit          []*graph.AuditEvent
}

type memoryImport struct {
	preview  *manifest.ImportPreview
	manifest manifest.ImportManifest
}

type memoryAPIKey struct {
	keyHash string
	apiKey  *graph.APIKey
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		users:          map[string]*graph.User{},
		orgs:           map[string]*graph.Organization{},
		orgMembers:     map[string]map[string]*graph.OrganizationMember{},
		projects:       map[string]*graph.Project{},
		projectMembers: map[string]map[string]*graph.ProjectMember{},
		apiKeys:        map[string]*memoryAPIKey{},
		jobs:           map[string]*graph.Job{},
		webhooks:       map[string]*memoryWebhookSubscription{},
		nodes:          map[string]*graph.Node{},
		edges:          map[string]*graph.Edge{},
		baselines:      map[string]*graph.Baseline{},
		blobs:          map[string]*graph.ArtifactBlob{},
		artifacts:      map[string]*graph.Artifact{},
		artifactLinks:  map[string]*graph.ArtifactLink{},
		imports:        map[string]*memoryImport{},
		audit:          []*graph.AuditEvent{},
	}
}

func (s *MemoryStore) Health(context.Context) error {
	return nil
}

func (s *MemoryStore) UpsertUser(_ context.Context, input graph.UpsertUserInput) (*graph.User, error) {
	if err := graph.ValidateUserInput(input); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now().UTC()
	user, ok := s.users[input.ID]
	if !ok {
		user = &graph.User{ID: input.ID, CreatedAt: now}
		s.users[user.ID] = user
	}
	user.Email = input.Email
	user.DisplayName = input.DisplayName
	user.AuthSubject = input.AuthSubject
	return cloneUser(user), nil
}

func (s *MemoryStore) CreateOrganization(_ context.Context, input graph.CreateOrganizationInput) (*graph.Organization, error) {
	if err := graph.ValidateOrganizationInput(input); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, org := range s.orgs {
		if org.Slug == input.Slug {
			return nil, ConflictError{Message: "organization slug already exists"}
		}
	}

	org := &graph.Organization{
		ID:        uuid.NewString(),
		Slug:      input.Slug,
		Name:      input.Name,
		CreatedAt: time.Now().UTC(),
	}
	s.orgs[org.ID] = org
	return cloneOrganization(org), nil
}

func (s *MemoryStore) AddOrganizationMember(_ context.Context, input graph.AddOrganizationMemberInput) (*graph.OrganizationMember, error) {
	if err := graph.ValidateOrganizationMemberInput(input); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.orgs[input.OrgID]; !ok {
		return nil, NotFoundError{Resource: "organization", ID: input.OrgID}
	}
	if _, ok := s.users[input.UserID]; !ok {
		return nil, NotFoundError{Resource: "user", ID: input.UserID}
	}
	if s.orgMembers[input.OrgID] == nil {
		s.orgMembers[input.OrgID] = map[string]*graph.OrganizationMember{}
	}
	member := s.orgMembers[input.OrgID][input.UserID]
	if member == nil {
		member = &graph.OrganizationMember{
			OrgID:     input.OrgID,
			UserID:    input.UserID,
			CreatedAt: time.Now().UTC(),
		}
		s.orgMembers[input.OrgID][input.UserID] = member
	}
	member.Role = input.Role
	return cloneOrganizationMember(member), nil
}

func (s *MemoryStore) GetOrganizationRole(_ context.Context, orgID string, userID string) (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	members := s.orgMembers[orgID]
	if members == nil || members[userID] == nil {
		return "", NotFoundError{Resource: "organization member", ID: orgID + ":" + userID}
	}
	return members[userID].Role, nil
}

func (s *MemoryStore) ListOrganizationMembers(_ context.Context, orgID string) ([]*graph.OrganizationMember, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.orgs[orgID]; !ok {
		return nil, NotFoundError{Resource: "organization", ID: orgID}
	}
	members := make([]*graph.OrganizationMember, 0, len(s.orgMembers[orgID]))
	for _, member := range s.orgMembers[orgID] {
		members = append(members, cloneOrganizationMember(member))
	}
	sort.SliceStable(members, func(i, j int) bool {
		if members[i].CreatedAt.Equal(members[j].CreatedAt) {
			return members[i].UserID < members[j].UserID
		}
		return members[i].CreatedAt.Before(members[j].CreatedAt)
	})
	return members, nil
}

func (s *MemoryStore) CreateProject(_ context.Context, input graph.CreateProjectInput) (*graph.Project, error) {
	if input.UnitSystem == "" {
		input.UnitSystem = "SI"
	}
	if err := graph.ValidateProjectInput(input); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.orgs[input.OrgID]; !ok {
		return nil, NotFoundError{Resource: "organization", ID: input.OrgID}
	}
	for _, project := range s.projects {
		if project.OrgID == input.OrgID && project.Key == input.Key {
			return nil, ConflictError{Message: "project key already exists in organization"}
		}
	}

	project := &graph.Project{
		ID:          uuid.NewString(),
		OrgID:       input.OrgID,
		Key:         input.Key,
		Name:        input.Name,
		Description: input.Description,
		UnitSystem:  input.UnitSystem,
		CreatedAt:   time.Now().UTC(),
	}
	s.projects[project.ID] = project
	return cloneProject(project), nil
}

func (s *MemoryStore) AddProjectMember(_ context.Context, input graph.AddProjectMemberInput) (*graph.ProjectMember, error) {
	if err := graph.ValidateProjectMemberInput(input); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.projects[input.ProjectID]; !ok {
		return nil, NotFoundError{Resource: "project", ID: input.ProjectID}
	}
	if _, ok := s.users[input.UserID]; !ok {
		return nil, NotFoundError{Resource: "user", ID: input.UserID}
	}
	if s.projectMembers[input.ProjectID] == nil {
		s.projectMembers[input.ProjectID] = map[string]*graph.ProjectMember{}
	}
	member := s.projectMembers[input.ProjectID][input.UserID]
	if member == nil {
		member = &graph.ProjectMember{
			ProjectID: input.ProjectID,
			UserID:    input.UserID,
			CreatedAt: time.Now().UTC(),
		}
		s.projectMembers[input.ProjectID][input.UserID] = member
	}
	member.Role = input.Role
	return cloneProjectMember(member), nil
}

func (s *MemoryStore) GetProjectRole(_ context.Context, projectID string, userID string) (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	members := s.projectMembers[projectID]
	if members == nil || members[userID] == nil {
		return "", NotFoundError{Resource: "project member", ID: projectID + ":" + userID}
	}
	return members[userID].Role, nil
}

func (s *MemoryStore) ListProjectMembers(_ context.Context, projectID string) ([]*graph.ProjectMember, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.projects[projectID]; !ok {
		return nil, NotFoundError{Resource: "project", ID: projectID}
	}
	members := make([]*graph.ProjectMember, 0, len(s.projectMembers[projectID]))
	for _, member := range s.projectMembers[projectID] {
		members = append(members, cloneProjectMember(member))
	}
	sort.SliceStable(members, func(i, j int) bool {
		if members[i].CreatedAt.Equal(members[j].CreatedAt) {
			return members[i].UserID < members[j].UserID
		}
		return members[i].CreatedAt.Before(members[j].CreatedAt)
	})
	return members, nil
}

func (s *MemoryStore) GetProject(_ context.Context, projectID string) (*graph.Project, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	project, ok := s.projects[projectID]
	if !ok {
		return nil, NotFoundError{Resource: "project", ID: projectID}
	}
	return cloneProject(project), nil
}

func (s *MemoryStore) CreateNode(_ context.Context, input graph.CreateNodeInput) (*graph.Node, error) {
	if input.Properties == nil {
		input.Properties = map[string]any{}
	}
	if err := graph.ValidateNodeInput(input); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.projects[input.ProjectID]; !ok {
		return nil, NotFoundError{Resource: "project", ID: input.ProjectID}
	}
	if input.ExternalKey != "" {
		for _, node := range s.nodes {
			if node.ProjectID == input.ProjectID && node.ExternalKey == input.ExternalKey {
				return nil, ConflictError{Message: "node external_key already exists in project"}
			}
		}
	}

	now := time.Now().UTC()
	nodeID := uuid.NewString()
	revisionID := uuid.NewString()
	node := &graph.Node{
		ID:          nodeID,
		ProjectID:   input.ProjectID,
		NodeType:    input.NodeType,
		ExternalKey: input.ExternalKey,
		CreatedBy:   input.CreatedBy,
		CreatedAt:   now,
		CurrentRevision: graph.NodeRevision{
			ID:             revisionID,
			NodeID:         nodeID,
			RevisionNumber: 1,
			Title:          input.Title,
			Status:         input.Status,
			Properties:     cloneMap(input.Properties),
			CreatedBy:      input.CreatedBy,
			CreatedAt:      now,
			ChangeReason:   input.ChangeReason,
		},
	}
	s.nodes[node.ID] = node
	return cloneNode(node), nil
}

func (s *MemoryStore) GetNode(_ context.Context, projectID string, nodeID string) (*graph.Node, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	node, ok := s.nodes[nodeID]
	if !ok || node.ProjectID != projectID || node.ArchivedAt != nil {
		return nil, NotFoundError{Resource: "node", ID: nodeID}
	}
	return cloneNode(node), nil
}

func (s *MemoryStore) ListNodes(_ context.Context, projectID string, nodeType string, limit int) ([]*graph.Node, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.projects[projectID]; !ok {
		return nil, NotFoundError{Resource: "project", ID: projectID}
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	nodes := make([]*graph.Node, 0)
	for _, node := range s.nodes {
		if node.ProjectID != projectID || node.ArchivedAt != nil {
			continue
		}
		if nodeType != "" && node.NodeType != nodeType {
			continue
		}
		nodes = append(nodes, cloneNode(node))
	}
	sort.SliceStable(nodes, func(i, j int) bool {
		return nodes[i].CreatedAt.Before(nodes[j].CreatedAt)
	})
	if len(nodes) > limit {
		nodes = nodes[:limit]
	}
	return nodes, nil
}

func (s *MemoryStore) CreateNodeRevision(_ context.Context, input graph.CreateNodeRevisionInput) (*graph.Node, error) {
	if input.Properties == nil {
		input.Properties = map[string]any{}
	}
	if err := graph.ValidateNodeRevisionInput(input); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	node, ok := s.nodes[input.NodeID]
	if !ok || node.ProjectID != input.ProjectID || node.ArchivedAt != nil {
		return nil, NotFoundError{Resource: "node", ID: input.NodeID}
	}
	now := time.Now().UTC()
	revision := graph.NodeRevision{
		ID:             uuid.NewString(),
		NodeID:         node.ID,
		RevisionNumber: node.CurrentRevision.RevisionNumber + 1,
		Title:          input.Title,
		Status:         input.Status,
		Properties:     cloneMap(input.Properties),
		CreatedBy:      input.CreatedBy,
		CreatedAt:      now,
		ChangeReason:   input.ChangeReason,
	}
	node.CurrentRevision = revision
	return cloneNode(node), nil
}

func (s *MemoryStore) ArchiveNode(_ context.Context, projectID string, nodeID string) (*graph.Node, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	node, ok := s.nodes[nodeID]
	if !ok || node.ProjectID != projectID || node.ArchivedAt != nil {
		return nil, NotFoundError{Resource: "node", ID: nodeID}
	}
	archivedAt := time.Now().UTC()
	node.ArchivedAt = &archivedAt
	for _, edge := range s.edges {
		if edge.ProjectID == projectID && edge.ArchivedAt == nil && (edge.SrcNodeID == nodeID || edge.DstNodeID == nodeID) {
			edgeArchivedAt := archivedAt
			edge.ArchivedAt = &edgeArchivedAt
		}
	}
	for _, link := range s.artifactLinks {
		if link.ProjectID == projectID && link.NodeID == nodeID && link.ArchivedAt == nil {
			linkArchivedAt := archivedAt
			link.ArchivedAt = &linkArchivedAt
		}
	}
	return cloneNode(node), nil
}

func (s *MemoryStore) CreateEdge(_ context.Context, input graph.CreateEdgeInput) (*graph.Edge, error) {
	if input.Properties == nil {
		input.Properties = map[string]any{}
	}
	if input.Confidence == 0 {
		input.Confidence = 1.0
	}
	if err := graph.ValidateEdgeInput(input); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	src, ok := s.nodes[input.SrcNodeID]
	if !ok || src.ProjectID != input.ProjectID || src.ArchivedAt != nil {
		return nil, NotFoundError{Resource: "src node", ID: input.SrcNodeID}
	}
	dst, ok := s.nodes[input.DstNodeID]
	if !ok || dst.ProjectID != input.ProjectID || dst.ArchivedAt != nil {
		return nil, NotFoundError{Resource: "dst node", ID: input.DstNodeID}
	}

	now := time.Now().UTC()
	edgeID := uuid.NewString()
	revisionID := uuid.NewString()
	edge := &graph.Edge{
		ID:        edgeID,
		ProjectID: input.ProjectID,
		EdgeType:  input.EdgeType,
		SrcNodeID: input.SrcNodeID,
		DstNodeID: input.DstNodeID,
		CreatedBy: input.CreatedBy,
		CreatedAt: now,
		CurrentRevision: graph.EdgeRevision{
			ID:             revisionID,
			EdgeID:         edgeID,
			RevisionNumber: 1,
			Rationale:      input.Rationale,
			Confidence:     input.Confidence,
			Properties:     cloneMap(input.Properties),
			CreatedBy:      input.CreatedBy,
			CreatedAt:      now,
		},
	}
	s.edges[edge.ID] = edge
	return cloneEdge(edge), nil
}

func (s *MemoryStore) CreateEdgeRevision(_ context.Context, input graph.CreateEdgeRevisionInput) (*graph.Edge, error) {
	if input.Properties == nil {
		input.Properties = map[string]any{}
	}
	if input.Confidence == 0 {
		input.Confidence = 1.0
	}
	if err := graph.ValidateEdgeRevisionInput(input); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	edge, ok := s.edges[input.EdgeID]
	if !ok || edge.ProjectID != input.ProjectID || edge.ArchivedAt != nil {
		return nil, NotFoundError{Resource: "edge", ID: input.EdgeID}
	}
	now := time.Now().UTC()
	revision := graph.EdgeRevision{
		ID:             uuid.NewString(),
		EdgeID:         edge.ID,
		RevisionNumber: edge.CurrentRevision.RevisionNumber + 1,
		Rationale:      input.Rationale,
		Confidence:     input.Confidence,
		Properties:     cloneMap(input.Properties),
		CreatedBy:      input.CreatedBy,
		CreatedAt:      now,
	}
	edge.CurrentRevision = revision
	return cloneEdge(edge), nil
}

func (s *MemoryStore) ArchiveEdge(_ context.Context, projectID string, edgeID string) (*graph.Edge, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	edge, ok := s.edges[edgeID]
	if !ok || edge.ProjectID != projectID || edge.ArchivedAt != nil {
		return nil, NotFoundError{Resource: "edge", ID: edgeID}
	}
	archivedAt := time.Now().UTC()
	edge.ArchivedAt = &archivedAt
	return cloneEdge(edge), nil
}

func (s *MemoryStore) ListEdges(_ context.Context, projectID string) ([]*graph.Edge, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.projects[projectID]; !ok {
		return nil, NotFoundError{Resource: "project", ID: projectID}
	}
	edges := make([]*graph.Edge, 0)
	for _, edge := range s.edges {
		if edge.ProjectID == projectID && edge.ArchivedAt == nil {
			edges = append(edges, cloneEdge(edge))
		}
	}
	sort.SliceStable(edges, func(i, j int) bool { return edges[i].CreatedAt.Before(edges[j].CreatedAt) })
	return edges, nil
}

func (s *MemoryStore) CreateBaseline(_ context.Context, input graph.CreateBaselineInput) (*graph.Baseline, error) {
	if err := graph.ValidateBaselineInput(input); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.projects[input.ProjectID]; !ok {
		return nil, NotFoundError{Resource: "project", ID: input.ProjectID}
	}

	baseline := &graph.Baseline{
		ID:           uuid.NewString(),
		ProjectID:    input.ProjectID,
		Name:         input.Name,
		Description:  input.Description,
		BaselineType: input.BaselineType,
		CreatedBy:    input.CreatedBy,
		CreatedAt:    time.Now().UTC(),
		Locked:       true,
		Items:        []graph.BaselineItem{},
	}
	for _, node := range s.nodes {
		if node.ProjectID == input.ProjectID && node.ArchivedAt == nil {
			baseline.Items = append(baseline.Items, graph.BaselineItem{
				BaselineID: baseline.ID,
				ItemType:   "node",
				ItemID:     node.ID,
				RevisionID: node.CurrentRevision.ID,
			})
		}
	}
	for _, edge := range s.edges {
		if edge.ProjectID == input.ProjectID && edge.ArchivedAt == nil {
			baseline.Items = append(baseline.Items, graph.BaselineItem{
				BaselineID: baseline.ID,
				ItemType:   "edge",
				ItemID:     edge.ID,
				RevisionID: edge.CurrentRevision.ID,
			})
		}
	}
	for _, artifact := range s.artifacts {
		if artifact.ProjectID == input.ProjectID && artifact.ArchivedAt == nil {
			baseline.Items = append(baseline.Items, graph.BaselineItem{
				BaselineID: baseline.ID,
				ItemType:   "artifact",
				ItemID:     artifact.ID,
				RevisionID: artifact.ID,
			})
		}
	}
	sortBaselineItems(baseline.Items)
	s.baselines[baseline.ID] = baseline
	return cloneBaseline(baseline), nil
}

func (s *MemoryStore) CreateBaselineSignature(_ context.Context, input graph.CreateBaselineSignatureInput) (*graph.BaselineSignature, error) {
	input.Decision = strings.ToLower(strings.TrimSpace(input.Decision))
	if err := graph.ValidateBaselineSignatureInput(input); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.projects[input.ProjectID]; !ok {
		return nil, NotFoundError{Resource: "project", ID: input.ProjectID}
	}
	baseline, ok := s.baselines[input.BaselineID]
	if !ok || baseline.ProjectID != input.ProjectID {
		return nil, NotFoundError{Resource: "baseline", ID: input.BaselineID}
	}
	signature := graph.BaselineSignature{
		ID:         uuid.NewString(),
		ProjectID:  input.ProjectID,
		BaselineID: input.BaselineID,
		SignerID:   input.SignerID,
		Decision:   input.Decision,
		Comment:    strings.TrimSpace(input.Comment),
		SignedAt:   time.Now().UTC(),
	}
	baseline.Signatures = append(baseline.Signatures, signature)
	sortBaselineSignatures(baseline.Signatures)
	return cloneBaselineSignature(signature), nil
}

func (s *MemoryStore) GetBaseline(_ context.Context, projectID string, baselineID string) (*graph.Baseline, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	baseline, ok := s.baselines[baselineID]
	if !ok || baseline.ProjectID != projectID {
		return nil, NotFoundError{Resource: "baseline", ID: baselineID}
	}
	return cloneBaseline(baseline), nil
}

func (s *MemoryStore) CompareBaselines(ctx context.Context, projectID string, sourceBaselineID string, targetBaselineID string) (*graph.BaselineCompareResponse, error) {
	source, err := s.GetBaseline(ctx, projectID, sourceBaselineID)
	if err != nil {
		return nil, err
	}
	target, err := s.GetBaseline(ctx, projectID, targetBaselineID)
	if err != nil {
		return nil, err
	}
	response := graph.CompareBaselines(source, target)
	return &response, nil
}

func (s *MemoryStore) CreateArtifact(_ context.Context, input graph.CreateArtifactInput) (*graph.Artifact, error) {
	if input.Metadata == nil {
		input.Metadata = map[string]any{}
	}
	if input.ParserStatus == "" {
		input.ParserStatus = "not_parsed"
	}
	if err := graph.ValidateArtifactInput(input); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.projects[input.ProjectID]; !ok {
		return nil, NotFoundError{Resource: "project", ID: input.ProjectID}
	}
	blob := s.blobs[input.SHA256]
	if blob == nil {
		blob = &graph.ArtifactBlob{
			ID:            uuid.NewString(),
			SHA256:        input.SHA256,
			ByteSize:      input.ByteSize,
			MIMEType:      input.MIMEType,
			StorageBucket: input.StorageBucket,
			StorageKey:    input.StorageKey,
			CreatedAt:     time.Now().UTC(),
		}
		s.blobs[blob.SHA256] = blob
	}
	artifact := &graph.Artifact{
		ID:            uuid.NewString(),
		ProjectID:     input.ProjectID,
		BlobID:        blob.ID,
		Blob:          cloneArtifactBlob(blob),
		ArtifactType:  input.ArtifactType,
		FileName:      input.FileName,
		ParserStatus:  input.ParserStatus,
		ParserName:    input.ParserName,
		ParserVersion: input.ParserVersion,
		Metadata:      cloneMap(input.Metadata),
		UploadedBy:    input.UploadedBy,
		UploadedAt:    time.Now().UTC(),
	}
	s.artifacts[artifact.ID] = artifact
	return cloneArtifact(artifact), nil
}

func (s *MemoryStore) GetArtifact(_ context.Context, projectID string, artifactID string) (*graph.Artifact, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	artifact, ok := s.artifacts[artifactID]
	if !ok || artifact.ProjectID != projectID || artifact.ArchivedAt != nil {
		return nil, NotFoundError{Resource: "artifact", ID: artifactID}
	}
	return cloneArtifact(artifact), nil
}

func (s *MemoryStore) ArchiveArtifact(_ context.Context, projectID string, artifactID string) (*graph.Artifact, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	artifact, ok := s.artifacts[artifactID]
	if !ok || artifact.ProjectID != projectID || artifact.ArchivedAt != nil {
		return nil, NotFoundError{Resource: "artifact", ID: artifactID}
	}
	now := time.Now().UTC()
	artifact.ArchivedAt = &now
	for _, link := range s.artifactLinks {
		if link.ProjectID == projectID && link.ArtifactID == artifactID && link.ArchivedAt == nil {
			archivedAt := now
			link.ArchivedAt = &archivedAt
		}
	}
	return cloneArtifact(artifact), nil
}

func (s *MemoryStore) CreateArtifactLink(_ context.Context, input graph.CreateArtifactLinkInput) (*graph.ArtifactLink, error) {
	if input.LinkType == "" {
		input.LinkType = "evidence"
	}
	input.Rationale = strings.TrimSpace(input.Rationale)
	if err := graph.ValidateArtifactLinkInput(input); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.projects[input.ProjectID]; !ok {
		return nil, NotFoundError{Resource: "project", ID: input.ProjectID}
	}
	artifact, ok := s.artifacts[input.ArtifactID]
	if !ok || artifact.ProjectID != input.ProjectID || artifact.ArchivedAt != nil {
		return nil, NotFoundError{Resource: "artifact", ID: input.ArtifactID}
	}
	node, ok := s.nodes[input.NodeID]
	if !ok || node.ProjectID != input.ProjectID || node.ArchivedAt != nil {
		return nil, NotFoundError{Resource: "node", ID: input.NodeID}
	}
	for _, existing := range s.artifactLinks {
		if existing.ProjectID == input.ProjectID && existing.ArtifactID == input.ArtifactID && existing.NodeID == input.NodeID && existing.LinkType == input.LinkType && existing.ArchivedAt == nil {
			return nil, ConflictError{Message: "artifact link already exists"}
		}
	}
	link := &graph.ArtifactLink{
		ID:         uuid.NewString(),
		ProjectID:  input.ProjectID,
		ArtifactID: input.ArtifactID,
		NodeID:     input.NodeID,
		LinkType:   input.LinkType,
		Rationale:  input.Rationale,
		CreatedBy:  input.CreatedBy,
		CreatedAt:  time.Now().UTC(),
	}
	s.artifactLinks[link.ID] = link
	return cloneArtifactLink(link), nil
}

func (s *MemoryStore) ListArtifactLinks(_ context.Context, projectID string, artifactID string) ([]*graph.ArtifactLink, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	artifact, ok := s.artifacts[artifactID]
	if !ok || artifact.ProjectID != projectID || artifact.ArchivedAt != nil {
		return nil, NotFoundError{Resource: "artifact", ID: artifactID}
	}
	links := []*graph.ArtifactLink{}
	for _, link := range s.artifactLinks {
		if link.ProjectID != projectID || link.ArtifactID != artifactID || link.ArchivedAt != nil {
			continue
		}
		node := s.nodes[link.NodeID]
		if node == nil || node.ArchivedAt != nil {
			continue
		}
		links = append(links, cloneArtifactLink(link))
	}
	sortArtifactLinks(links)
	return links, nil
}

func (s *MemoryStore) ListNodeArtifactLinks(_ context.Context, projectID string, nodeID string) ([]*graph.ArtifactLink, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	node, ok := s.nodes[nodeID]
	if !ok || node.ProjectID != projectID || node.ArchivedAt != nil {
		return nil, NotFoundError{Resource: "node", ID: nodeID}
	}
	links := []*graph.ArtifactLink{}
	for _, link := range s.artifactLinks {
		if link.ProjectID != projectID || link.NodeID != nodeID || link.ArchivedAt != nil {
			continue
		}
		artifact := s.artifacts[link.ArtifactID]
		if artifact == nil || artifact.ArchivedAt != nil {
			continue
		}
		links = append(links, cloneArtifactLink(link))
	}
	sortArtifactLinks(links)
	return links, nil
}

func (s *MemoryStore) CreateImportPreview(_ context.Context, projectID string, imported manifest.ImportManifest) (*manifest.ImportPreview, error) {
	if err := manifest.Validate(imported); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.projects[projectID]; !ok {
		return nil, NotFoundError{Resource: "project", ID: projectID}
	}
	existingNodes := s.existingNodeMap(projectID)
	if err := validateImportPlan(projectID, imported, existingNodes); err != nil {
		return nil, err
	}
	importID := uuid.NewString()
	preview := manifest.BuildPreview(importID, projectID, imported, existingNodes, time.Now().UTC())
	s.imports[importID] = &memoryImport{preview: &preview, manifest: imported}
	return cloneImportPreview(&preview), nil
}

func (s *MemoryStore) GetImportPreview(_ context.Context, projectID string, importID string) (*manifest.ImportPreview, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	record, ok := s.imports[importID]
	if !ok || record.preview.ProjectID != projectID {
		return nil, NotFoundError{Resource: "import", ID: importID}
	}
	return cloneImportPreview(record.preview), nil
}

func (s *MemoryStore) CommitImportPreview(_ context.Context, projectID string, importID string) (*manifest.ImportCommitResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.imports[importID]
	if !ok || record.preview.ProjectID != projectID {
		return nil, NotFoundError{Resource: "import", ID: importID}
	}
	if record.preview.Status == manifest.ImportStatusCommitted {
		return nil, ConflictError{Message: "import preview has already been committed"}
	}

	externalToNodeID := s.existingNodeMap(projectID)
	if err := validateImportPlan(projectID, record.manifest, externalToNodeID); err != nil {
		return nil, err
	}
	createdNodes := 0
	matchedNodes := 0
	now := time.Now().UTC()

	for _, importedNode := range record.manifest.Nodes {
		if existingID := externalToNodeID[importedNode.ExternalKey]; existingID != "" {
			matchedNodes++
			continue
		}
		status := importedNode.Status
		if status == "" {
			status = "draft"
		}
		input := graph.CreateNodeInput{
			ProjectID:   projectID,
			NodeType:    importedNode.NodeType,
			ExternalKey: importedNode.ExternalKey,
			Title:       importedNode.Title,
			Status:      status,
			Properties:  importedNode.Properties,
		}
		if input.Properties == nil {
			input.Properties = map[string]any{}
		}
		if err := graph.ValidateNodeInput(input); err != nil {
			return nil, err
		}
		nodeID := uuid.NewString()
		revisionID := uuid.NewString()
		node := &graph.Node{
			ID:          nodeID,
			ProjectID:   projectID,
			NodeType:    input.NodeType,
			ExternalKey: input.ExternalKey,
			CreatedAt:   now,
			CurrentRevision: graph.NodeRevision{
				ID:             revisionID,
				NodeID:         nodeID,
				RevisionNumber: 1,
				Title:          input.Title,
				Status:         input.Status,
				Properties:     cloneMap(input.Properties),
				CreatedAt:      now,
			},
		}
		s.nodes[node.ID] = node
		externalToNodeID[node.ExternalKey] = node.ID
		createdNodes++
	}

	createdEdges := 0
	for _, importedEdge := range record.manifest.Edges {
		confidence := importedEdge.Confidence
		if confidence == 0 {
			confidence = 1
		}
		input := graph.CreateEdgeInput{
			ProjectID:  projectID,
			EdgeType:   importedEdge.EdgeType,
			SrcNodeID:  externalToNodeID[importedEdge.SrcExternalKey],
			DstNodeID:  externalToNodeID[importedEdge.DstExternalKey],
			Rationale:  importedEdge.Rationale,
			Confidence: confidence,
			Properties: importedEdge.Properties,
		}
		if input.Properties == nil {
			input.Properties = map[string]any{}
		}
		if err := graph.ValidateEdgeInput(input); err != nil {
			return nil, err
		}
		edgeID := uuid.NewString()
		revisionID := uuid.NewString()
		edge := &graph.Edge{
			ID:        edgeID,
			ProjectID: projectID,
			EdgeType:  input.EdgeType,
			SrcNodeID: input.SrcNodeID,
			DstNodeID: input.DstNodeID,
			CreatedAt: now,
			CurrentRevision: graph.EdgeRevision{
				ID:             revisionID,
				EdgeID:         edgeID,
				RevisionNumber: 1,
				Rationale:      input.Rationale,
				Confidence:     input.Confidence,
				Properties:     cloneMap(input.Properties),
				CreatedAt:      now,
			},
		}
		s.edges[edge.ID] = edge
		createdEdges++
	}

	committedAt := time.Now().UTC()
	rebuilt := manifest.BuildPreview(importID, projectID, record.manifest, externalToNodeID, record.preview.CreatedAt)
	rebuilt.Status = manifest.ImportStatusCommitted
	rebuilt.CommittedAt = &committedAt
	record.preview = &rebuilt

	return &manifest.ImportCommitResponse{
		Preview:      cloneImportPreview(record.preview),
		CreatedNodes: createdNodes,
		MatchedNodes: matchedNodes,
		CreatedEdges: createdEdges,
	}, nil
}

func (s *MemoryStore) CreateAuditEvent(_ context.Context, input graph.CreateAuditEventInput) (*graph.AuditEvent, error) {
	if input.Before == nil {
		input.Before = map[string]any{}
	}
	if input.After == nil {
		input.After = map[string]any{}
	}
	if err := graph.ValidateAuditEventInput(input); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	event := &graph.AuditEvent{
		ID:           uuid.NewString(),
		OrgID:        input.OrgID,
		ProjectID:    input.ProjectID,
		ActorID:      input.ActorID,
		Action:       input.Action,
		ResourceType: input.ResourceType,
		ResourceID:   input.ResourceID,
		RequestID:    input.RequestID,
		IPHash:       input.IPHash,
		Before:       cloneMap(input.Before),
		After:        cloneMap(input.After),
		CreatedAt:    time.Now().UTC(),
	}
	s.audit = append(s.audit, event)
	return cloneAuditEvent(event), nil
}

func (s *MemoryStore) ListOrganizationAuditEvents(_ context.Context, orgID string, limit int) ([]*graph.AuditEvent, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.orgs[orgID]; !ok {
		return nil, NotFoundError{Resource: "organization", ID: orgID}
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	events := make([]*graph.AuditEvent, 0)
	for i := len(s.audit) - 1; i >= 0 && len(events) < limit; i-- {
		event := s.audit[i]
		if event.OrgID == orgID {
			events = append(events, cloneAuditEvent(event))
		}
	}
	return events, nil
}

func (s *MemoryStore) ListProjectAuditEvents(_ context.Context, projectID string, limit int) ([]*graph.AuditEvent, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.projects[projectID]; !ok {
		return nil, NotFoundError{Resource: "project", ID: projectID}
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	events := make([]*graph.AuditEvent, 0)
	for i := len(s.audit) - 1; i >= 0 && len(events) < limit; i-- {
		event := s.audit[i]
		if event.ProjectID == projectID {
			events = append(events, cloneAuditEvent(event))
		}
	}
	return events, nil
}

func (s *MemoryStore) RequirementCoverage(ctx context.Context, projectID string) (*graph.RequirementCoverageReport, error) {
	nodes, edges, err := s.projectGraph(ctx, projectID)
	if err != nil {
		return nil, err
	}
	report := graph.BuildRequirementCoverage(projectID, nodes, edges)
	return &report, nil
}

func (s *MemoryStore) QualitySummary(ctx context.Context, projectID string) (*graph.QualitySummaryReport, error) {
	nodes, edges, err := s.projectGraph(ctx, projectID)
	if err != nil {
		return nil, err
	}
	report := graph.BuildQualitySummary(projectID, nodes, edges)
	return &report, nil
}

func (s *MemoryStore) ExportProjectGraph(ctx context.Context, projectID string, format string) (*graph.ExportDocument, error) {
	nodes, edges, err := s.projectGraph(ctx, projectID)
	if err != nil {
		return nil, err
	}
	return graph.BuildProjectGraphExport(projectID, nodes, edges, format)
}

func (s *MemoryStore) ExportTraceability(ctx context.Context, projectID string, format string) (*graph.ExportDocument, error) {
	nodes, edges, err := s.projectGraph(ctx, projectID)
	if err != nil {
		return nil, err
	}
	return graph.BuildTraceabilityExport(projectID, nodes, edges, format)
}

func (s *MemoryStore) ExportImpact(ctx context.Context, req graph.ImpactRequest, format string) (*graph.ExportDocument, error) {
	impact, err := s.Impact(ctx, req)
	if err != nil {
		return nil, err
	}
	return graph.BuildImpactExport(req.ProjectID, impact, format)
}

func (s *MemoryStore) ExportArtifactManifest(_ context.Context, projectID string, format string) (*graph.ExportDocument, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.projects[projectID]; !ok {
		return nil, NotFoundError{Resource: "project", ID: projectID}
	}
	artifacts := []*graph.Artifact{}
	for _, artifact := range s.artifacts {
		if artifact.ProjectID == projectID && artifact.ArchivedAt == nil {
			artifacts = append(artifacts, cloneArtifact(artifact))
		}
	}
	links := []*graph.ArtifactLink{}
	for _, link := range s.artifactLinks {
		if link.ProjectID != projectID || link.ArchivedAt != nil {
			continue
		}
		artifact := s.artifacts[link.ArtifactID]
		node := s.nodes[link.NodeID]
		if artifact == nil || artifact.ArchivedAt != nil || node == nil || node.ArchivedAt != nil {
			continue
		}
		links = append(links, cloneArtifactLink(link))
	}
	return graph.BuildArtifactManifestExport(projectID, artifacts, links, format)
}

func (s *MemoryStore) ExportBaselineManifest(_ context.Context, projectID string, format string) (*graph.ExportDocument, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.projects[projectID]; !ok {
		return nil, NotFoundError{Resource: "project", ID: projectID}
	}
	baselines := []*graph.Baseline{}
	for _, baseline := range s.baselines {
		if baseline.ProjectID == projectID {
			baselines = append(baselines, cloneBaseline(baseline))
		}
	}
	return graph.BuildBaselineManifestExport(projectID, baselines, format)
}

func (s *MemoryStore) Neighborhood(ctx context.Context, req graph.ImpactRequest) (*graph.GraphNeighborhood, error) {
	nodes, edges, err := s.projectGraph(ctx, req.ProjectID)
	if err != nil {
		return nil, err
	}
	result := graph.Traverse(req.StartNodeID, nodes, edges, req)
	out := &graph.GraphNeighborhood{
		Nodes: make([]*graph.Node, 0, len(result.Nodes)),
		Edges: make([]*graph.Edge, 0, len(result.Edges)),
	}
	for _, node := range result.Nodes {
		out.Nodes = append(out.Nodes, cloneNode(node))
	}
	for _, edge := range result.Edges {
		out.Edges = append(out.Edges, cloneEdge(edge))
	}
	sort.SliceStable(out.Nodes, func(i, j int) bool { return out.Nodes[i].ID < out.Nodes[j].ID })
	sort.SliceStable(out.Edges, func(i, j int) bool { return out.Edges[i].ID < out.Edges[j].ID })
	return out, nil
}

func (s *MemoryStore) Impact(ctx context.Context, req graph.ImpactRequest) (*graph.ImpactResponse, error) {
	nodes, edges, err := s.projectGraph(ctx, req.ProjectID)
	if err != nil {
		return nil, err
	}
	result := graph.Traverse(req.StartNodeID, nodes, edges, req)
	if _, ok := result.Nodes[req.StartNodeID]; !ok {
		return nil, NotFoundError{Resource: "node", ID: req.StartNodeID}
	}
	response := graph.BuildImpact(req.StartNodeID, result, req.IncludePaths, req.RiskWeighting)
	return &response, nil
}

func (s *MemoryStore) Search(_ context.Context, projectID string, query string, limit int) ([]graph.SearchResult, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.projects[projectID]; !ok {
		return nil, NotFoundError{Resource: "project", ID: projectID}
	}
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	needle := strings.ToLower(strings.TrimSpace(query))
	results := make([]graph.SearchResult, 0)
	for _, node := range s.nodes {
		if node.ProjectID != projectID || node.ArchivedAt != nil {
			continue
		}
		haystack := strings.ToLower(node.ExternalKey + " " + node.NodeType + " " + node.CurrentRevision.Title + " " + node.CurrentRevision.Status)
		if needle == "" || strings.Contains(haystack, needle) {
			results = append(results, graph.SearchResult{
				ResourceType: "node",
				ResourceID:   node.ID,
				Title:        node.CurrentRevision.Title,
				Snippet:      node.ExternalKey + " " + node.NodeType,
			})
		}
	}
	sort.SliceStable(results, func(i, j int) bool { return results[i].Title < results[j].Title })
	if len(results) > limit {
		results = results[:limit]
	}
	return results, nil
}

func (s *MemoryStore) projectGraph(ctx context.Context, projectID string) ([]*graph.Node, []*graph.Edge, error) {
	_ = ctx
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.projects[projectID]; !ok {
		return nil, nil, NotFoundError{Resource: "project", ID: projectID}
	}
	nodes := make([]*graph.Node, 0)
	for _, node := range s.nodes {
		if node.ProjectID == projectID && node.ArchivedAt == nil {
			nodes = append(nodes, cloneNode(node))
		}
	}
	edges := make([]*graph.Edge, 0)
	for _, edge := range s.edges {
		if edge.ProjectID == projectID && edge.ArchivedAt == nil {
			edges = append(edges, cloneEdge(edge))
		}
	}
	return nodes, edges, nil
}

func (s *MemoryStore) existingNodeMap(projectID string) map[string]string {
	existing := map[string]string{}
	for _, node := range s.nodes {
		if node.ProjectID == projectID && node.ArchivedAt == nil && node.ExternalKey != "" {
			existing[node.ExternalKey] = node.ID
		}
	}
	return existing
}

func cloneOrganization(org *graph.Organization) *graph.Organization {
	if org == nil {
		return nil
	}
	out := *org
	return &out
}

func cloneUser(user *graph.User) *graph.User {
	if user == nil {
		return nil
	}
	out := *user
	return &out
}

func cloneOrganizationMember(member *graph.OrganizationMember) *graph.OrganizationMember {
	if member == nil {
		return nil
	}
	out := *member
	return &out
}

func cloneProjectMember(member *graph.ProjectMember) *graph.ProjectMember {
	if member == nil {
		return nil
	}
	out := *member
	return &out
}

func cloneProject(project *graph.Project) *graph.Project {
	if project == nil {
		return nil
	}
	out := *project
	return &out
}

func cloneNode(node *graph.Node) *graph.Node {
	if node == nil {
		return nil
	}
	out := *node
	out.CurrentRevision = node.CurrentRevision
	out.CurrentRevision.Properties = cloneMap(node.CurrentRevision.Properties)
	return &out
}

func cloneEdge(edge *graph.Edge) *graph.Edge {
	if edge == nil {
		return nil
	}
	out := *edge
	out.CurrentRevision = edge.CurrentRevision
	out.CurrentRevision.Properties = cloneMap(edge.CurrentRevision.Properties)
	return &out
}

func cloneBaseline(baseline *graph.Baseline) *graph.Baseline {
	if baseline == nil {
		return nil
	}
	out := *baseline
	out.Items = append([]graph.BaselineItem{}, baseline.Items...)
	out.Signatures = append([]graph.BaselineSignature{}, baseline.Signatures...)
	return &out
}

func cloneBaselineSignature(signature graph.BaselineSignature) *graph.BaselineSignature {
	out := signature
	return &out
}

func cloneArtifact(artifact *graph.Artifact) *graph.Artifact {
	if artifact == nil {
		return nil
	}
	out := *artifact
	out.Metadata = cloneMap(artifact.Metadata)
	out.Blob = cloneArtifactBlob(artifact.Blob)
	if artifact.ArchivedAt != nil {
		archivedAt := *artifact.ArchivedAt
		out.ArchivedAt = &archivedAt
	}
	return &out
}

func cloneArtifactBlob(blob *graph.ArtifactBlob) *graph.ArtifactBlob {
	if blob == nil {
		return nil
	}
	out := *blob
	return &out
}

func cloneArtifactLink(link *graph.ArtifactLink) *graph.ArtifactLink {
	if link == nil {
		return nil
	}
	out := *link
	if link.ArchivedAt != nil {
		archivedAt := *link.ArchivedAt
		out.ArchivedAt = &archivedAt
	}
	return &out
}

func sortArtifactLinks(links []*graph.ArtifactLink) {
	sort.SliceStable(links, func(i, j int) bool {
		if links[i].CreatedAt.Equal(links[j].CreatedAt) {
			return links[i].ID < links[j].ID
		}
		return links[i].CreatedAt.Before(links[j].CreatedAt)
	})
}

func cloneImportPreview(preview *manifest.ImportPreview) *manifest.ImportPreview {
	if preview == nil {
		return nil
	}
	out := *preview
	out.SourceArtifacts = append([]manifest.SourceArtifact{}, preview.SourceArtifacts...)
	out.Nodes = append([]manifest.NodePreview{}, preview.Nodes...)
	out.Edges = append([]manifest.EdgePreview{}, preview.Edges...)
	out.Warnings = append([]manifest.Warning{}, preview.Warnings...)
	out.Summary = make(map[string]int, len(preview.Summary))
	for key, value := range preview.Summary {
		out.Summary[key] = value
	}
	return &out
}

func cloneAuditEvent(event *graph.AuditEvent) *graph.AuditEvent {
	if event == nil {
		return nil
	}
	out := *event
	out.Before = cloneMap(event.Before)
	out.After = cloneMap(event.After)
	return &out
}

func cloneMap(input map[string]any) map[string]any {
	if input == nil {
		return map[string]any{}
	}
	out := make(map[string]any, len(input))
	for key, value := range input {
		out[key] = value
	}
	return out
}

func sortBaselineItems(items []graph.BaselineItem) {
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].ItemType == items[j].ItemType {
			return items[i].ItemID < items[j].ItemID
		}
		return items[i].ItemType < items[j].ItemType
	})
}

func sortBaselineSignatures(signatures []graph.BaselineSignature) {
	sort.SliceStable(signatures, func(i, j int) bool {
		if signatures[i].SignedAt.Equal(signatures[j].SignedAt) {
			return signatures[i].ID < signatures[j].ID
		}
		return signatures[i].SignedAt.Before(signatures[j].SignedAt)
	})
}
