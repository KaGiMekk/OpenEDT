package store

import (
	"context"
	"strings"
	"testing"

	"github.com/openedt/openedt/internal/graph"
	"github.com/openedt/openedt/internal/manifest"
)

func TestMemoryStoreImpactTraversal(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()

	org, err := st.CreateOrganization(ctx, graph.CreateOrganizationInput{Slug: "open-lab", Name: "Open Lab"})
	if err != nil {
		t.Fatalf("create org: %v", err)
	}
	project, err := st.CreateProject(ctx, graph.CreateProjectInput{OrgID: org.ID, Key: "DRONE", Name: "Drone Mount"})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	req, err := st.CreateNode(ctx, graph.CreateNodeInput{
		ProjectID:   project.ID,
		NodeType:    graph.NodeRequirement,
		ExternalKey: "REQ-LOAD-001",
		Title:       "Axial load capacity",
		Status:      "approved",
	})
	if err != nil {
		t.Fatalf("create requirement: %v", err)
	}
	part, err := st.CreateNode(ctx, graph.CreateNodeInput{
		ProjectID:   project.ID,
		NodeType:    graph.NodePartRevision,
		ExternalKey: "PRT-0008-B",
		Title:       "Sensor bracket revision B",
		Status:      "released",
	})
	if err != nil {
		t.Fatalf("create part: %v", err)
	}
	if _, err := st.CreateEdge(ctx, graph.CreateEdgeInput{
		ProjectID:  project.ID,
		EdgeType:   graph.EdgeSatisfies,
		SrcNodeID:  part.ID,
		DstNodeID:  req.ID,
		Confidence: 1,
	}); err != nil {
		t.Fatalf("create edge: %v", err)
	}

	impact, err := st.Impact(ctx, graph.ImpactRequest{
		ProjectID:    project.ID,
		StartNodeID:  req.ID,
		MaxDepth:     2,
		Direction:    "both",
		IncludePaths: true,
	})
	if err != nil {
		t.Fatalf("impact: %v", err)
	}
	if impact.Summary["total_impacted"] != 1 {
		t.Fatalf("total_impacted = %d", impact.Summary["total_impacted"])
	}
	if impact.Impacts[0].NodeID != part.ID {
		t.Fatalf("impact node = %s, want %s", impact.Impacts[0].NodeID, part.ID)
	}
	if impact.Impacts[0].ImpactScore < 10 {
		t.Fatalf("impact score too low: %d", impact.Impacts[0].ImpactScore)
	}
}

func TestMemoryStoreMembershipRoles(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()

	user, err := st.UpsertUser(ctx, graph.UpsertUserInput{
		ID:          "00000000-0000-0000-0000-000000000001",
		Email:       "owner@openedt.local",
		DisplayName: "OpenEDT Owner",
	})
	if err != nil {
		t.Fatalf("upsert user: %v", err)
	}
	org, err := st.CreateOrganization(ctx, graph.CreateOrganizationInput{Slug: "open-lab", Name: "Open Lab"})
	if err != nil {
		t.Fatalf("create org: %v", err)
	}
	orgMember, err := st.AddOrganizationMember(ctx, graph.AddOrganizationMemberInput{OrgID: org.ID, UserID: user.ID, Role: "owner"})
	if err != nil {
		t.Fatalf("add org member: %v", err)
	}
	if orgMember.Role != "owner" {
		t.Fatalf("org member role = %q", orgMember.Role)
	}
	orgRole, err := st.GetOrganizationRole(ctx, org.ID, user.ID)
	if err != nil {
		t.Fatalf("get org role: %v", err)
	}
	if orgRole != "owner" {
		t.Fatalf("org role = %q", orgRole)
	}

	project, err := st.CreateProject(ctx, graph.CreateProjectInput{OrgID: org.ID, Key: "DRONE", Name: "Drone Mount"})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	projectMember, err := st.AddProjectMember(ctx, graph.AddProjectMemberInput{ProjectID: project.ID, UserID: user.ID, Role: "viewer"})
	if err != nil {
		t.Fatalf("add project member: %v", err)
	}
	if projectMember.Role != "viewer" {
		t.Fatalf("project member role = %q", projectMember.Role)
	}
	projectMember, err = st.AddProjectMember(ctx, graph.AddProjectMemberInput{ProjectID: project.ID, UserID: user.ID, Role: "admin"})
	if err != nil {
		t.Fatalf("update project member: %v", err)
	}
	if projectMember.Role != "admin" {
		t.Fatalf("updated project member role = %q", projectMember.Role)
	}
	projectRole, err := st.GetProjectRole(ctx, project.ID, user.ID)
	if err != nil {
		t.Fatalf("get project role: %v", err)
	}
	if projectRole != "admin" {
		t.Fatalf("project role = %q", projectRole)
	}
	members, err := st.ListProjectMembers(ctx, project.ID)
	if err != nil {
		t.Fatalf("list project members: %v", err)
	}
	if len(members) != 1 {
		t.Fatalf("member count = %d, want 1", len(members))
	}
}

func TestMemoryStoreBaselineCompareAddedItems(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()

	org, err := st.CreateOrganization(ctx, graph.CreateOrganizationInput{Slug: "open-lab", Name: "Open Lab"})
	if err != nil {
		t.Fatalf("create org: %v", err)
	}
	project, err := st.CreateProject(ctx, graph.CreateProjectInput{OrgID: org.ID, Key: "DRONE", Name: "Drone Mount"})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	req, err := st.CreateNode(ctx, graph.CreateNodeInput{
		ProjectID:   project.ID,
		NodeType:    graph.NodeRequirement,
		ExternalKey: "REQ-LOAD-001",
		Title:       "Axial load capacity",
		Status:      "approved",
	})
	if err != nil {
		t.Fatalf("create requirement: %v", err)
	}

	first, err := st.CreateBaseline(ctx, graph.CreateBaselineInput{
		ProjectID:    project.ID,
		Name:         "Prototype Review",
		BaselineType: "prototype_review",
	})
	if err != nil {
		t.Fatalf("create first baseline: %v", err)
	}
	if len(first.Items) != 1 {
		t.Fatalf("first baseline items = %d, want 1", len(first.Items))
	}

	sim, err := st.CreateNode(ctx, graph.CreateNodeInput{
		ProjectID:   project.ID,
		NodeType:    graph.NodeSimulationRun,
		ExternalKey: "SIM-0017",
		Title:       "Static load simulation",
		Status:      "accepted",
	})
	if err != nil {
		t.Fatalf("create simulation: %v", err)
	}
	if _, err := st.CreateEdge(ctx, graph.CreateEdgeInput{
		ProjectID:  project.ID,
		EdgeType:   graph.EdgeVerifiedBy,
		SrcNodeID:  req.ID,
		DstNodeID:  sim.ID,
		Confidence: 0.95,
	}); err != nil {
		t.Fatalf("create edge: %v", err)
	}

	second, err := st.CreateBaseline(ctx, graph.CreateBaselineInput{
		ProjectID:    project.ID,
		Name:         "Design Review",
		BaselineType: "design_review",
	})
	if err != nil {
		t.Fatalf("create second baseline: %v", err)
	}
	comparison, err := st.CompareBaselines(ctx, project.ID, first.ID, second.ID)
	if err != nil {
		t.Fatalf("compare baselines: %v", err)
	}
	if comparison.Summary["source_items"] != 1 || comparison.Summary["target_items"] != 3 {
		t.Fatalf("summary = %#v", comparison.Summary)
	}
	if comparison.Summary["added"] != 2 {
		t.Fatalf("added = %d, want 2", comparison.Summary["added"])
	}
}

func TestMemoryStoreBaselineIsImmutableSnapshot(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()

	org, err := st.CreateOrganization(ctx, graph.CreateOrganizationInput{Slug: "open-lab", Name: "Open Lab"})
	if err != nil {
		t.Fatalf("create org: %v", err)
	}
	project, err := st.CreateProject(ctx, graph.CreateProjectInput{OrgID: org.ID, Key: "DRONE", Name: "Drone Mount"})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	req, err := st.CreateNode(ctx, graph.CreateNodeInput{
		ProjectID:   project.ID,
		NodeType:    graph.NodeRequirement,
		ExternalKey: "REQ-LOAD-001",
		Title:       "Axial load capacity",
		Status:      "approved",
	})
	if err != nil {
		t.Fatalf("create requirement: %v", err)
	}
	first, err := st.CreateBaseline(ctx, graph.CreateBaselineInput{
		ProjectID:    project.ID,
		Name:         "Prototype Review",
		BaselineType: "prototype_review",
	})
	if err != nil {
		t.Fatalf("create first baseline: %v", err)
	}
	if !first.Locked {
		t.Fatal("baseline was not locked")
	}
	if len(first.Items) != 1 {
		t.Fatalf("first baseline items = %d, want 1", len(first.Items))
	}
	originalRevisionID := first.Items[0].RevisionID

	first.Locked = false
	first.Items[0].RevisionID = "tampered"
	first.Items = append(first.Items, graph.BaselineItem{ItemType: "node", ItemID: "tampered", RevisionID: "tampered"})

	fetched, err := st.GetBaseline(ctx, project.ID, first.ID)
	if err != nil {
		t.Fatalf("get first baseline: %v", err)
	}
	if !fetched.Locked {
		t.Fatal("stored baseline lock was mutated by caller")
	}
	if len(fetched.Items) != 1 {
		t.Fatalf("stored baseline item count = %d, want 1", len(fetched.Items))
	}
	if fetched.Items[0].RevisionID != originalRevisionID {
		t.Fatalf("stored baseline revision = %q, want %q", fetched.Items[0].RevisionID, originalRevisionID)
	}

	sim, err := st.CreateNode(ctx, graph.CreateNodeInput{
		ProjectID:   project.ID,
		NodeType:    graph.NodeSimulationRun,
		ExternalKey: "SIM-0017",
		Title:       "Static load simulation",
		Status:      "accepted",
	})
	if err != nil {
		t.Fatalf("create simulation: %v", err)
	}
	if _, err := st.CreateEdge(ctx, graph.CreateEdgeInput{
		ProjectID:  project.ID,
		EdgeType:   graph.EdgeVerifiedBy,
		SrcNodeID:  req.ID,
		DstNodeID:  sim.ID,
		Confidence: 0.95,
	}); err != nil {
		t.Fatalf("create edge: %v", err)
	}
	fetchedAfterGraphChange, err := st.GetBaseline(ctx, project.ID, first.ID)
	if err != nil {
		t.Fatalf("get first baseline after graph change: %v", err)
	}
	if len(fetchedAfterGraphChange.Items) != 1 {
		t.Fatalf("first baseline changed after later graph writes: %d items", len(fetchedAfterGraphChange.Items))
	}
	second, err := st.CreateBaseline(ctx, graph.CreateBaselineInput{
		ProjectID:    project.ID,
		Name:         "Design Review",
		BaselineType: "design_review",
	})
	if err != nil {
		t.Fatalf("create second baseline: %v", err)
	}
	if len(second.Items) != 3 {
		t.Fatalf("second baseline items = %d, want 3", len(second.Items))
	}
	comparison, err := st.CompareBaselines(ctx, project.ID, first.ID, second.ID)
	if err != nil {
		t.Fatalf("compare baselines: %v", err)
	}
	if comparison.Summary["source_items"] != 1 || comparison.Summary["target_items"] != 3 || comparison.Summary["added"] != 2 {
		t.Fatalf("comparison summary = %#v", comparison.Summary)
	}
}

func TestMemoryStoreBaselineSignaturesAreStoredAndExported(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()

	org, err := st.CreateOrganization(ctx, graph.CreateOrganizationInput{Slug: "open-lab", Name: "Open Lab"})
	if err != nil {
		t.Fatalf("create org: %v", err)
	}
	project, err := st.CreateProject(ctx, graph.CreateProjectInput{OrgID: org.ID, Key: "DRONE", Name: "Drone Mount"})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	if _, err := st.CreateNode(ctx, graph.CreateNodeInput{
		ProjectID:   project.ID,
		NodeType:    graph.NodeRequirement,
		ExternalKey: "REQ-LOAD-001",
		Title:       "Axial load capacity",
		Status:      "approved",
	}); err != nil {
		t.Fatalf("create requirement: %v", err)
	}
	baseline, err := st.CreateBaseline(ctx, graph.CreateBaselineInput{
		ProjectID:    project.ID,
		Name:         "Design Review",
		BaselineType: "design_review",
	})
	if err != nil {
		t.Fatalf("create baseline: %v", err)
	}
	signature, err := st.CreateBaselineSignature(ctx, graph.CreateBaselineSignatureInput{
		ProjectID:  project.ID,
		BaselineID: baseline.ID,
		SignerID:   "00000000-0000-0000-0000-000000000012",
		Decision:   "APPROVED",
		Comment:    "  release criteria met  ",
	})
	if err != nil {
		t.Fatalf("create baseline signature: %v", err)
	}
	if signature.Decision != "approved" || signature.Comment != "release criteria met" {
		t.Fatalf("signature normalization failed: %#v", signature)
	}
	fetched, err := st.GetBaseline(ctx, project.ID, baseline.ID)
	if err != nil {
		t.Fatalf("get baseline: %v", err)
	}
	if len(fetched.Signatures) != 1 || fetched.Signatures[0].ID != signature.ID {
		t.Fatalf("baseline signatures = %#v", fetched.Signatures)
	}
	fetched.Signatures[0].Decision = "tampered"
	fetchedAgain, err := st.GetBaseline(ctx, project.ID, baseline.ID)
	if err != nil {
		t.Fatalf("get baseline again: %v", err)
	}
	if fetchedAgain.Signatures[0].Decision != "approved" {
		t.Fatalf("stored signature was mutated by caller: %#v", fetchedAgain.Signatures[0])
	}
	exported, err := st.ExportBaselineManifest(ctx, project.ID, "json")
	if err != nil {
		t.Fatalf("export baseline manifest: %v", err)
	}
	for _, needle := range []string{`"baseline_signatures"`, signature.ID, signature.SignerID, "release criteria met"} {
		if !strings.Contains(string(exported.Body), needle) {
			t.Fatalf("baseline export missing %q: %s", needle, string(exported.Body))
		}
	}
}

func TestMemoryStoreNodeRevisionChangesBaselineCompare(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()

	org, err := st.CreateOrganization(ctx, graph.CreateOrganizationInput{Slug: "open-lab", Name: "Open Lab"})
	if err != nil {
		t.Fatalf("create org: %v", err)
	}
	project, err := st.CreateProject(ctx, graph.CreateProjectInput{OrgID: org.ID, Key: "DRONE", Name: "Drone Mount"})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	req, err := st.CreateNode(ctx, graph.CreateNodeInput{
		ProjectID:   project.ID,
		NodeType:    graph.NodeRequirement,
		ExternalKey: "REQ-LOAD-001",
		Title:       "Axial load",
		Status:      "draft",
		Properties:  map[string]any{"priority": "must"},
	})
	if err != nil {
		t.Fatalf("create requirement: %v", err)
	}
	first, err := st.CreateBaseline(ctx, graph.CreateBaselineInput{
		ProjectID:    project.ID,
		Name:         "Draft Review",
		BaselineType: "concept_review",
	})
	if err != nil {
		t.Fatalf("create first baseline: %v", err)
	}
	updated, err := st.CreateNodeRevision(ctx, graph.CreateNodeRevisionInput{
		ProjectID:    project.ID,
		NodeID:       req.ID,
		Title:        "Axial load capacity",
		Status:       "approved",
		Properties:   map[string]any{"priority": "must", "load_n": 500},
		ChangeReason: "Approved for design review.",
	})
	if err != nil {
		t.Fatalf("create node revision: %v", err)
	}
	if updated.CurrentRevision.RevisionNumber != 2 || updated.CurrentRevision.ID == req.CurrentRevision.ID {
		t.Fatalf("updated revision = %#v, original = %#v", updated.CurrentRevision, req.CurrentRevision)
	}
	second, err := st.CreateBaseline(ctx, graph.CreateBaselineInput{
		ProjectID:    project.ID,
		Name:         "Design Review",
		BaselineType: "design_review",
	})
	if err != nil {
		t.Fatalf("create second baseline: %v", err)
	}
	comparison, err := st.CompareBaselines(ctx, project.ID, first.ID, second.ID)
	if err != nil {
		t.Fatalf("compare baselines: %v", err)
	}
	if comparison.Summary["changed"] != 1 || len(comparison.Changed) != 1 {
		t.Fatalf("comparison changed = %#v", comparison)
	}
	if comparison.Changed[0].ItemID != req.ID || comparison.Changed[0].FromRevisionID != req.CurrentRevision.ID || comparison.Changed[0].ToRevisionID != updated.CurrentRevision.ID {
		t.Fatalf("changed item = %#v", comparison.Changed[0])
	}
}

func TestMemoryStoreEdgeRevisionChangesBaselineCompare(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()

	org, err := st.CreateOrganization(ctx, graph.CreateOrganizationInput{Slug: "open-lab", Name: "Open Lab"})
	if err != nil {
		t.Fatalf("create org: %v", err)
	}
	project, err := st.CreateProject(ctx, graph.CreateProjectInput{OrgID: org.ID, Key: "DRONE", Name: "Drone Mount"})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	req, err := st.CreateNode(ctx, graph.CreateNodeInput{
		ProjectID:   project.ID,
		NodeType:    graph.NodeRequirement,
		ExternalKey: "REQ-LOAD-001",
		Title:       "Axial load",
		Status:      "approved",
	})
	if err != nil {
		t.Fatalf("create requirement: %v", err)
	}
	sim, err := st.CreateNode(ctx, graph.CreateNodeInput{
		ProjectID:   project.ID,
		NodeType:    graph.NodeSimulationRun,
		ExternalKey: "SIM-0017",
		Title:       "Static load simulation",
		Status:      "accepted",
	})
	if err != nil {
		t.Fatalf("create simulation: %v", err)
	}
	edge, err := st.CreateEdge(ctx, graph.CreateEdgeInput{
		ProjectID:  project.ID,
		EdgeType:   graph.EdgeVerifiedBy,
		SrcNodeID:  req.ID,
		DstNodeID:  sim.ID,
		Rationale:  "Initial FEA verifies the load case.",
		Confidence: 0.75,
	})
	if err != nil {
		t.Fatalf("create edge: %v", err)
	}
	first, err := st.CreateBaseline(ctx, graph.CreateBaselineInput{
		ProjectID:    project.ID,
		Name:         "Draft Review",
		BaselineType: "concept_review",
	})
	if err != nil {
		t.Fatalf("create first baseline: %v", err)
	}
	updated, err := st.CreateEdgeRevision(ctx, graph.CreateEdgeRevisionInput{
		ProjectID:  project.ID,
		EdgeID:     edge.ID,
		Rationale:  "Reviewer accepted FEA evidence for the load case.",
		Confidence: 0.95,
		Properties: map[string]any{"source": "review"},
	})
	if err != nil {
		t.Fatalf("create edge revision: %v", err)
	}
	if updated.CurrentRevision.RevisionNumber != 2 || updated.CurrentRevision.ID == edge.CurrentRevision.ID {
		t.Fatalf("updated edge revision = %#v, original = %#v", updated.CurrentRevision, edge.CurrentRevision)
	}
	second, err := st.CreateBaseline(ctx, graph.CreateBaselineInput{
		ProjectID:    project.ID,
		Name:         "Design Review",
		BaselineType: "design_review",
	})
	if err != nil {
		t.Fatalf("create second baseline: %v", err)
	}
	comparison, err := st.CompareBaselines(ctx, project.ID, first.ID, second.ID)
	if err != nil {
		t.Fatalf("compare baselines: %v", err)
	}
	if comparison.Summary["changed"] != 1 || len(comparison.Changed) != 1 {
		t.Fatalf("comparison changed = %#v", comparison)
	}
	if comparison.Changed[0].ItemType != "edge" || comparison.Changed[0].ItemID != edge.ID || comparison.Changed[0].FromRevisionID != edge.CurrentRevision.ID || comparison.Changed[0].ToRevisionID != updated.CurrentRevision.ID {
		t.Fatalf("changed item = %#v", comparison.Changed[0])
	}
}

func TestMemoryStoreArchiveEdgeRemovesItFromActiveGraphAndBaselines(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()

	org, err := st.CreateOrganization(ctx, graph.CreateOrganizationInput{Slug: "open-lab", Name: "Open Lab"})
	if err != nil {
		t.Fatalf("create org: %v", err)
	}
	project, err := st.CreateProject(ctx, graph.CreateProjectInput{OrgID: org.ID, Key: "DRONE", Name: "Drone Mount"})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	req, err := st.CreateNode(ctx, graph.CreateNodeInput{
		ProjectID:   project.ID,
		NodeType:    graph.NodeRequirement,
		ExternalKey: "REQ-LOAD-001",
		Title:       "Axial load",
		Status:      "approved",
	})
	if err != nil {
		t.Fatalf("create requirement: %v", err)
	}
	sim, err := st.CreateNode(ctx, graph.CreateNodeInput{
		ProjectID:   project.ID,
		NodeType:    graph.NodeSimulationRun,
		ExternalKey: "SIM-0017",
		Title:       "Static load simulation",
		Status:      "accepted",
	})
	if err != nil {
		t.Fatalf("create simulation: %v", err)
	}
	edge, err := st.CreateEdge(ctx, graph.CreateEdgeInput{
		ProjectID:  project.ID,
		EdgeType:   graph.EdgeVerifiedBy,
		SrcNodeID:  req.ID,
		DstNodeID:  sim.ID,
		Confidence: 0.95,
	})
	if err != nil {
		t.Fatalf("create edge: %v", err)
	}
	first, err := st.CreateBaseline(ctx, graph.CreateBaselineInput{
		ProjectID:    project.ID,
		Name:         "Design Review",
		BaselineType: "design_review",
	})
	if err != nil {
		t.Fatalf("create first baseline: %v", err)
	}
	archived, err := st.ArchiveEdge(ctx, project.ID, edge.ID)
	if err != nil {
		t.Fatalf("archive edge: %v", err)
	}
	if archived.ArchivedAt == nil {
		t.Fatalf("archived edge missing archived_at: %#v", archived)
	}
	edges, err := st.ListEdges(ctx, project.ID)
	if err != nil {
		t.Fatalf("list edges: %v", err)
	}
	if len(edges) != 0 {
		t.Fatalf("archived edge remained active: %#v", edges)
	}
	second, err := st.CreateBaseline(ctx, graph.CreateBaselineInput{
		ProjectID:    project.ID,
		Name:         "Manufacturing Release",
		BaselineType: "manufacturing_release",
	})
	if err != nil {
		t.Fatalf("create second baseline: %v", err)
	}
	comparison, err := st.CompareBaselines(ctx, project.ID, first.ID, second.ID)
	if err != nil {
		t.Fatalf("compare baselines: %v", err)
	}
	if comparison.Summary["removed"] != 1 || len(comparison.Removed) != 1 {
		t.Fatalf("comparison removed = %#v", comparison)
	}
	if comparison.Removed[0].ItemType != "edge" || comparison.Removed[0].ItemID != edge.ID || comparison.Removed[0].FromRevisionID != edge.CurrentRevision.ID {
		t.Fatalf("removed item = %#v", comparison.Removed[0])
	}
	if _, err := st.ArchiveEdge(ctx, project.ID, edge.ID); err == nil {
		t.Fatal("second edge archive unexpectedly succeeded")
	}
}

func TestMemoryStoreArchiveNodeCascadesActiveLinks(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()

	org, err := st.CreateOrganization(ctx, graph.CreateOrganizationInput{Slug: "open-lab", Name: "Open Lab"})
	if err != nil {
		t.Fatalf("create org: %v", err)
	}
	project, err := st.CreateProject(ctx, graph.CreateProjectInput{OrgID: org.ID, Key: "DRONE", Name: "Drone Mount"})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	req, err := st.CreateNode(ctx, graph.CreateNodeInput{
		ProjectID:   project.ID,
		NodeType:    graph.NodeRequirement,
		ExternalKey: "REQ-LOAD-001",
		Title:       "Axial load",
		Status:      "approved",
	})
	if err != nil {
		t.Fatalf("create requirement: %v", err)
	}
	sim, err := st.CreateNode(ctx, graph.CreateNodeInput{
		ProjectID:   project.ID,
		NodeType:    graph.NodeSimulationRun,
		ExternalKey: "SIM-0017",
		Title:       "Static load simulation",
		Status:      "accepted",
	})
	if err != nil {
		t.Fatalf("create simulation: %v", err)
	}
	edge, err := st.CreateEdge(ctx, graph.CreateEdgeInput{
		ProjectID:  project.ID,
		EdgeType:   graph.EdgeVerifiedBy,
		SrcNodeID:  req.ID,
		DstNodeID:  sim.ID,
		Confidence: 0.95,
	})
	if err != nil {
		t.Fatalf("create edge: %v", err)
	}
	artifact, err := st.CreateArtifact(ctx, graph.CreateArtifactInput{
		ProjectID:     project.ID,
		SHA256:        strings.Repeat("e", 64),
		ByteSize:      512,
		MIMEType:      "application/pdf",
		StorageBucket: "local-artifacts",
		StorageKey:    "ee/" + strings.Repeat("e", 64),
		ArtifactType:  "simulation_report",
		FileName:      "fea-report.pdf",
	})
	if err != nil {
		t.Fatalf("create artifact: %v", err)
	}
	if _, err := st.CreateArtifactLink(ctx, graph.CreateArtifactLinkInput{
		ProjectID:  project.ID,
		ArtifactID: artifact.ID,
		NodeID:     req.ID,
		LinkType:   "evidence",
	}); err != nil {
		t.Fatalf("create artifact link: %v", err)
	}
	first, err := st.CreateBaseline(ctx, graph.CreateBaselineInput{
		ProjectID:    project.ID,
		Name:         "Design Review",
		BaselineType: "design_review",
	})
	if err != nil {
		t.Fatalf("create first baseline: %v", err)
	}

	archived, err := st.ArchiveNode(ctx, project.ID, req.ID)
	if err != nil {
		t.Fatalf("archive node: %v", err)
	}
	if archived.ArchivedAt == nil {
		t.Fatalf("archived node missing archived_at: %#v", archived)
	}
	if _, err := st.GetNode(ctx, project.ID, req.ID); err == nil {
		t.Fatal("archived node remained readable")
	}
	edges, err := st.ListEdges(ctx, project.ID)
	if err != nil {
		t.Fatalf("list edges: %v", err)
	}
	if len(edges) != 0 {
		t.Fatalf("incident edge remained active: %#v", edges)
	}
	artifactLinks, err := st.ListArtifactLinks(ctx, project.ID, artifact.ID)
	if err != nil {
		t.Fatalf("list artifact links: %v", err)
	}
	if len(artifactLinks) != 0 {
		t.Fatalf("artifact link to archived node remained active: %#v", artifactLinks)
	}
	results, err := st.Search(ctx, project.ID, "Axial", 10)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(results) != 0 {
		t.Fatalf("archived node remained searchable: %#v", results)
	}

	second, err := st.CreateBaseline(ctx, graph.CreateBaselineInput{
		ProjectID:    project.ID,
		Name:         "Manufacturing Release",
		BaselineType: "manufacturing_release",
	})
	if err != nil {
		t.Fatalf("create second baseline: %v", err)
	}
	comparison, err := st.CompareBaselines(ctx, project.ID, first.ID, second.ID)
	if err != nil {
		t.Fatalf("compare baselines: %v", err)
	}
	removed := map[string]graph.BaselineDiffItem{}
	for _, item := range comparison.Removed {
		removed[item.ItemType+":"+item.ItemID] = item
	}
	if comparison.Summary["removed"] != 2 || removed["node:"+req.ID].FromRevisionID != req.CurrentRevision.ID || removed["edge:"+edge.ID].FromRevisionID != edge.CurrentRevision.ID {
		t.Fatalf("removed items = %#v, summary = %#v", comparison.Removed, comparison.Summary)
	}
	if _, err := st.ArchiveNode(ctx, project.ID, req.ID); err == nil {
		t.Fatal("second node archive unexpectedly succeeded")
	}
}

func TestMemoryStoreArtifactBlobDeduplication(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()

	org, err := st.CreateOrganization(ctx, graph.CreateOrganizationInput{Slug: "open-lab", Name: "Open Lab"})
	if err != nil {
		t.Fatalf("create org: %v", err)
	}
	project, err := st.CreateProject(ctx, graph.CreateProjectInput{OrgID: org.ID, Key: "DRONE", Name: "Drone Mount"})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	input := graph.CreateArtifactInput{
		ProjectID:     project.ID,
		SHA256:        strings.Repeat("a", 64),
		ByteSize:      128,
		MIMEType:      "text/csv",
		StorageBucket: "local-artifacts",
		StorageKey:    "aa/" + strings.Repeat("a", 64),
		ArtifactType:  "bom",
		FileName:      "bom.csv",
	}
	first, err := st.CreateArtifact(ctx, input)
	if err != nil {
		t.Fatalf("create first artifact: %v", err)
	}
	second, err := st.CreateArtifact(ctx, input)
	if err != nil {
		t.Fatalf("create second artifact: %v", err)
	}
	if first.ID == second.ID {
		t.Fatal("artifact metadata records should be distinct")
	}
	if first.BlobID != second.BlobID {
		t.Fatalf("blob IDs differ: %s != %s", first.BlobID, second.BlobID)
	}
}

func TestMemoryStoreArchiveArtifactHidesArtifact(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()

	org, err := st.CreateOrganization(ctx, graph.CreateOrganizationInput{Slug: "open-lab", Name: "Open Lab"})
	if err != nil {
		t.Fatalf("create org: %v", err)
	}
	project, err := st.CreateProject(ctx, graph.CreateProjectInput{OrgID: org.ID, Key: "DRONE", Name: "Drone Mount"})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	artifact, err := st.CreateArtifact(ctx, graph.CreateArtifactInput{
		ProjectID:     project.ID,
		SHA256:        strings.Repeat("b", 64),
		ByteSize:      256,
		MIMEType:      "text/csv",
		StorageBucket: "local-artifacts",
		StorageKey:    "bb/" + strings.Repeat("b", 64),
		ArtifactType:  "bom",
		FileName:      "bom.csv",
	})
	if err != nil {
		t.Fatalf("create artifact: %v", err)
	}
	archived, err := st.ArchiveArtifact(ctx, project.ID, artifact.ID)
	if err != nil {
		t.Fatalf("archive artifact: %v", err)
	}
	if archived.ArchivedAt == nil {
		t.Fatalf("archived artifact missing archived_at: %#v", archived)
	}
	if _, err := st.GetArtifact(ctx, project.ID, artifact.ID); err == nil {
		t.Fatal("archived artifact remained readable")
	}
	if _, err := st.ArchiveArtifact(ctx, project.ID, artifact.ID); err == nil {
		t.Fatal("second archive unexpectedly succeeded")
	}
	exported, err := st.ExportArtifactManifest(ctx, project.ID, "json")
	if err != nil {
		t.Fatalf("export artifacts: %v", err)
	}
	for _, unexpected := range []string{artifact.ID, artifact.BlobID, "bom.csv"} {
		if strings.Contains(string(exported.Body), unexpected) {
			t.Fatalf("artifact export included archived value %q: %s", unexpected, string(exported.Body))
		}
	}
}

func TestMemoryStoreArtifactLinks(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()

	org, err := st.CreateOrganization(ctx, graph.CreateOrganizationInput{Slug: "open-lab", Name: "Open Lab"})
	if err != nil {
		t.Fatalf("create org: %v", err)
	}
	project, err := st.CreateProject(ctx, graph.CreateProjectInput{OrgID: org.ID, Key: "DRONE", Name: "Drone Mount"})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	node, err := st.CreateNode(ctx, graph.CreateNodeInput{
		ProjectID:   project.ID,
		NodeType:    graph.NodeRequirement,
		ExternalKey: "REQ-LOAD-001",
		Title:       "Axial load",
		Status:      "approved",
	})
	if err != nil {
		t.Fatalf("create node: %v", err)
	}
	artifact, err := st.CreateArtifact(ctx, graph.CreateArtifactInput{
		ProjectID:     project.ID,
		SHA256:        strings.Repeat("c", 64),
		ByteSize:      512,
		MIMEType:      "application/pdf",
		StorageBucket: "local-artifacts",
		StorageKey:    "cc/" + strings.Repeat("c", 64),
		ArtifactType:  "simulation_report",
		FileName:      "fea-report.pdf",
	})
	if err != nil {
		t.Fatalf("create artifact: %v", err)
	}
	link, err := st.CreateArtifactLink(ctx, graph.CreateArtifactLinkInput{
		ProjectID:  project.ID,
		ArtifactID: artifact.ID,
		NodeID:     node.ID,
		Rationale:  "Supports requirement verification.",
	})
	if err != nil {
		t.Fatalf("create artifact link: %v", err)
	}
	if link.LinkType != "evidence" {
		t.Fatalf("default link type = %q", link.LinkType)
	}
	if _, err := st.CreateArtifactLink(ctx, graph.CreateArtifactLinkInput{
		ProjectID:  project.ID,
		ArtifactID: artifact.ID,
		NodeID:     node.ID,
		LinkType:   "evidence",
	}); err == nil {
		t.Fatal("duplicate artifact link unexpectedly succeeded")
	}
	artifactLinks, err := st.ListArtifactLinks(ctx, project.ID, artifact.ID)
	if err != nil {
		t.Fatalf("list artifact links: %v", err)
	}
	nodeLinks, err := st.ListNodeArtifactLinks(ctx, project.ID, node.ID)
	if err != nil {
		t.Fatalf("list node artifact links: %v", err)
	}
	if len(artifactLinks) != 1 || artifactLinks[0].ID != link.ID || len(nodeLinks) != 1 || nodeLinks[0].ID != link.ID {
		t.Fatalf("links by artifact = %#v, links by node = %#v", artifactLinks, nodeLinks)
	}
	exported, err := st.ExportArtifactManifest(ctx, project.ID, "json")
	if err != nil {
		t.Fatalf("export artifacts: %v", err)
	}
	for _, needle := range []string{`"artifact_links"`, link.ID, node.ID, artifact.ID, "Supports requirement verification."} {
		if !strings.Contains(string(exported.Body), needle) {
			t.Fatalf("artifact export missing %q: %s", needle, string(exported.Body))
		}
	}
	baseline, err := st.CreateBaseline(ctx, graph.CreateBaselineInput{
		ProjectID:    project.ID,
		Name:         "Evidence Review",
		BaselineType: "design_review",
	})
	if err != nil {
		t.Fatalf("create baseline: %v", err)
	}
	foundArtifactItem := false
	for _, item := range baseline.Items {
		if item.ItemType == "artifact" && item.ItemID == artifact.ID && item.RevisionID == artifact.ID {
			foundArtifactItem = true
		}
	}
	if !foundArtifactItem {
		t.Fatalf("baseline did not include artifact item: %#v", baseline.Items)
	}
	if _, err := st.ArchiveArtifact(ctx, project.ID, artifact.ID); err != nil {
		t.Fatalf("archive artifact: %v", err)
	}
	nodeLinks, err = st.ListNodeArtifactLinks(ctx, project.ID, node.ID)
	if err != nil {
		t.Fatalf("list node artifact links after archive: %v", err)
	}
	if len(nodeLinks) != 0 {
		t.Fatalf("archived artifact link remained visible: %#v", nodeLinks)
	}
}

func TestMemoryStoreParserJobs(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()

	org, err := st.CreateOrganization(ctx, graph.CreateOrganizationInput{Slug: "open-lab", Name: "Open Lab"})
	if err != nil {
		t.Fatalf("create org: %v", err)
	}
	project, err := st.CreateProject(ctx, graph.CreateProjectInput{OrgID: org.ID, Key: "DRONE", Name: "Drone Mount"})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	artifact, err := st.CreateArtifact(ctx, graph.CreateArtifactInput{
		ProjectID:     project.ID,
		SHA256:        strings.Repeat("d", 64),
		ByteSize:      1024,
		MIMEType:      "text/csv",
		StorageBucket: "local-artifacts",
		StorageKey:    "dd/" + strings.Repeat("d", 64),
		ArtifactType:  "bom",
		FileName:      "bom.csv",
	})
	if err != nil {
		t.Fatalf("create artifact: %v", err)
	}
	job, err := st.CreateParserJob(ctx, graph.CreateParserJobInput{
		ProjectID:        project.ID,
		PluginScriptPath: "plugins/csv_bom/csv_bom.py",
		InputPath:        "examples/design-to-inspection-demo/artifacts/bom.csv",
		ArtifactID:       artifact.ID,
		Interpreter:      "python",
	})
	if err != nil {
		t.Fatalf("create parser job: %v", err)
	}
	if job.JobType != "parser.run" || job.Status != "queued" || job.Payload["artifact_id"] != artifact.ID {
		t.Fatalf("parser job = %#v", job)
	}
	if _, err := st.CreateParserJob(ctx, graph.CreateParserJobInput{
		ProjectID:        project.ID,
		PluginScriptPath: "plugins/csv_bom/csv_bom.py",
		InputPath:        "examples/design-to-inspection-demo/artifacts/missing.csv",
		ArtifactID:       "missing-artifact",
	}); err == nil {
		t.Fatal("parser job with missing artifact unexpectedly succeeded")
	}
	jobs, err := st.ListProjectJobs(ctx, project.ID, "parser.run", 10)
	if err != nil {
		t.Fatalf("list jobs: %v", err)
	}
	if len(jobs) != 1 || jobs[0].ID != job.ID {
		t.Fatalf("jobs = %#v", jobs)
	}
}

func TestMemoryStoreWebhooksCreateArchiveAndEnqueueDeliveries(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()

	org, err := st.CreateOrganization(ctx, graph.CreateOrganizationInput{Slug: "open-lab", Name: "Open Lab"})
	if err != nil {
		t.Fatalf("create org: %v", err)
	}
	project, err := st.CreateProject(ctx, graph.CreateProjectInput{OrgID: org.ID, Key: "DRONE", Name: "Drone Mount"})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	subscription, err := st.CreateWebhookSubscription(ctx, graph.CreateWebhookSubscriptionInput{
		ProjectID: project.ID,
		EventType: graph.WebhookEventBaselineCreated,
		TargetURL: "https://hooks.example.test/openedt",
		Secret:    "0123456789abcdef",
		CreatedBy: "00000000-0000-0000-0000-000000000001",
	})
	if err != nil {
		t.Fatalf("create webhook subscription: %v", err)
	}
	if !subscription.HasSecret {
		t.Fatalf("subscription did not record has_secret: %#v", subscription)
	}
	subscriptions, err := st.ListProjectWebhookSubscriptions(ctx, project.ID)
	if err != nil {
		t.Fatalf("list webhooks: %v", err)
	}
	if len(subscriptions) != 1 || subscriptions[0].ID != subscription.ID || subscriptions[0].HasSecret != true {
		t.Fatalf("webhooks = %#v", subscriptions)
	}
	queued, err := st.EnqueueWebhookDeliveries(ctx, graph.WebhookDeliveryEvent{
		EventType:    graph.WebhookEventBaselineCreated,
		ProjectID:    project.ID,
		ResourceType: "baseline",
		ResourceID:   "00000000-0000-0000-0000-000000000099",
		Data:         map[string]any{"item_count": 4},
	})
	if err != nil {
		t.Fatalf("enqueue webhooks: %v", err)
	}
	if len(queued) != 1 || queued[0].JobType != graph.JobTypeWebhookDeliver {
		t.Fatalf("queued webhooks = %#v", queued)
	}
	if queued[0].Payload["secret"] != "0123456789abcdef" {
		t.Fatalf("webhook job payload missing secret for worker signing: %#v", queued[0].Payload)
	}
	archived, err := st.ArchiveWebhookSubscription(ctx, project.ID, subscription.ID)
	if err != nil {
		t.Fatalf("archive webhook: %v", err)
	}
	if archived.ArchivedAt == nil {
		t.Fatalf("archived webhook missing archived_at: %#v", archived)
	}
	queued, err = st.EnqueueWebhookDeliveries(ctx, graph.WebhookDeliveryEvent{
		EventType:    graph.WebhookEventBaselineCreated,
		ProjectID:    project.ID,
		ResourceType: "baseline",
	})
	if err != nil {
		t.Fatalf("enqueue webhooks after archive: %v", err)
	}
	if len(queued) != 0 {
		t.Fatalf("archived webhook still queued deliveries: %#v", queued)
	}
}

func TestMemoryStoreImportPreviewAndCommit(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()

	org, err := st.CreateOrganization(ctx, graph.CreateOrganizationInput{Slug: "open-lab", Name: "Open Lab"})
	if err != nil {
		t.Fatalf("create org: %v", err)
	}
	project, err := st.CreateProject(ctx, graph.CreateProjectInput{OrgID: org.ID, Key: "DRONE", Name: "Drone Mount"})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	existing, err := st.CreateNode(ctx, graph.CreateNodeInput{
		ProjectID:   project.ID,
		NodeType:    graph.NodeAssembly,
		ExternalKey: "ASM-001",
		Title:       "Drone mount assembly",
		Status:      "draft",
	})
	if err != nil {
		t.Fatalf("create existing node: %v", err)
	}
	imported := manifest.ImportManifest{
		SchemaVersion: manifest.SchemaVersion,
		Parser:        manifest.ParserInfo{Name: "csv_bom", Version: "0.1.0"},
		SourceArtifacts: []manifest.SourceArtifact{
			{FileName: "bom.csv", SHA256: strings.Repeat("b", 64)},
		},
		Nodes: []manifest.Node{
			{ExternalKey: "ASM-001", NodeType: graph.NodeAssembly, Title: "Drone mount assembly", Status: "draft"},
			{ExternalKey: "PRT-0008-B", NodeType: graph.NodePartRevision, Title: "Sensor bracket revision B", Status: "concept"},
		},
		Edges: []manifest.Edge{
			{EdgeType: graph.EdgeContains, SrcExternalKey: "ASM-001", DstExternalKey: "PRT-0008-B", Properties: map[string]any{"quantity": 2}},
		},
	}
	preview, err := st.CreateImportPreview(ctx, project.ID, imported)
	if err != nil {
		t.Fatalf("create import preview: %v", err)
	}
	if preview.Summary["nodes_to_match"] != 1 || preview.Summary["nodes_to_create"] != 1 || preview.Summary["edges_to_create"] != 1 {
		t.Fatalf("preview summary = %#v", preview.Summary)
	}
	if preview.Nodes[0].ExistingNodeID != existing.ID {
		t.Fatalf("existing node id = %q, want %q", preview.Nodes[0].ExistingNodeID, existing.ID)
	}
	commit, err := st.CommitImportPreview(ctx, project.ID, preview.ID)
	if err != nil {
		t.Fatalf("commit import: %v", err)
	}
	if commit.CreatedNodes != 1 || commit.MatchedNodes != 1 || commit.CreatedEdges != 1 {
		t.Fatalf("commit counts = %#v", commit)
	}
	nodes, err := st.ListNodes(ctx, project.ID, "", 100)
	if err != nil {
		t.Fatalf("list nodes: %v", err)
	}
	if len(nodes) != 2 {
		t.Fatalf("node count = %d, want 2", len(nodes))
	}
	edges, err := st.ListEdges(ctx, project.ID)
	if err != nil {
		t.Fatalf("list edges: %v", err)
	}
	if len(edges) != 1 {
		t.Fatalf("edge count = %d, want 1", len(edges))
	}
}

func TestMemoryStoreRejectsInvalidImportPreview(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()

	org, err := st.CreateOrganization(ctx, graph.CreateOrganizationInput{Slug: "open-lab", Name: "Open Lab"})
	if err != nil {
		t.Fatalf("create org: %v", err)
	}
	project, err := st.CreateProject(ctx, graph.CreateProjectInput{OrgID: org.ID, Key: "DRONE", Name: "Drone Mount"})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	imported := manifest.ImportManifest{
		SchemaVersion:   manifest.SchemaVersion,
		Parser:          manifest.ParserInfo{Name: "csv_bom", Version: "0.1.0"},
		SourceArtifacts: []manifest.SourceArtifact{{FileName: "bom.csv"}},
		Nodes: []manifest.Node{
			{ExternalKey: "BAD-001", NodeType: "unsupported_type", Title: "Bad node", Status: "draft"},
		},
		Edges: []manifest.Edge{},
	}
	if _, err := st.CreateImportPreview(ctx, project.ID, imported); err == nil || !strings.Contains(err.Error(), "unsupported node_type") {
		t.Fatalf("expected unsupported node_type error, got %v", err)
	}
}

func TestMemoryStoreFailedImportCommitDoesNotPartiallyMutateGraph(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()

	org, err := st.CreateOrganization(ctx, graph.CreateOrganizationInput{Slug: "open-lab", Name: "Open Lab"})
	if err != nil {
		t.Fatalf("create org: %v", err)
	}
	project, err := st.CreateProject(ctx, graph.CreateProjectInput{OrgID: org.ID, Key: "DRONE", Name: "Drone Mount"})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	imported := manifest.ImportManifest{
		SchemaVersion:   manifest.SchemaVersion,
		Parser:          manifest.ParserInfo{Name: "csv_bom", Version: "0.1.0"},
		SourceArtifacts: []manifest.SourceArtifact{{FileName: "bom.csv"}},
		Nodes: []manifest.Node{
			{ExternalKey: "ASM-ROLLBACK", NodeType: graph.NodeAssembly, Title: "Rollback assembly", Status: "draft"},
			{ExternalKey: "PRT-ROLLBACK", NodeType: graph.NodePartRevision, Title: "Rollback part", Status: "concept"},
		},
		Edges: []manifest.Edge{
			{EdgeType: graph.EdgeContains, SrcExternalKey: "ASM-ROLLBACK", DstExternalKey: "PRT-ROLLBACK"},
		},
	}
	preview, err := st.CreateImportPreview(ctx, project.ID, imported)
	if err != nil {
		t.Fatalf("create import preview: %v", err)
	}

	st.mu.Lock()
	st.imports[preview.ID].manifest.Edges[0].EdgeType = "NOT_ALLOWED"
	st.mu.Unlock()

	if _, err := st.CommitImportPreview(ctx, project.ID, preview.ID); err == nil || !strings.Contains(err.Error(), "unsupported edge_type") {
		t.Fatalf("expected unsupported edge_type error, got %v", err)
	}
	nodes, err := st.ListNodes(ctx, project.ID, "", 100)
	if err != nil {
		t.Fatalf("list nodes: %v", err)
	}
	if len(nodes) != 0 {
		t.Fatalf("failed import left %d nodes behind: %#v", len(nodes), nodes)
	}
	edges, err := st.ListEdges(ctx, project.ID)
	if err != nil {
		t.Fatalf("list edges: %v", err)
	}
	if len(edges) != 0 {
		t.Fatalf("failed import left %d edges behind: %#v", len(edges), edges)
	}
	fetched, err := st.GetImportPreview(ctx, project.ID, preview.ID)
	if err != nil {
		t.Fatalf("get import preview: %v", err)
	}
	if fetched.Status != manifest.ImportStatusPreviewReady {
		t.Fatalf("preview status = %q, want %q", fetched.Status, manifest.ImportStatusPreviewReady)
	}
}
