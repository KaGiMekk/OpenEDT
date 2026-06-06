package graph

import (
	"fmt"
	"testing"
	"time"
)

func TestImpactTraversalLargeProjectSmoke(t *testing.T) {
	const (
		nodeCount        = 50000
		edgeCount        = 250000
		maxDepth         = 4
		targetDuration   = 2500 * time.Millisecond
		projectID        = "project-performance-smoke"
		startNodeID      = "node-00000"
		expectedImpacted = nodeCount - 1
	)

	nodes, edges := syntheticImpactGraph(projectID, nodeCount, edgeCount)
	started := time.Now()
	traversal := Traverse(startNodeID, nodes, edges, ImpactRequest{
		ProjectID:    projectID,
		StartNodeID:  startNodeID,
		MaxDepth:     maxDepth,
		Direction:    "out",
		IncludePaths: false,
	})
	impact := BuildImpact(startNodeID, traversal, false, true)
	elapsed := time.Since(started)

	if len(nodes) != nodeCount || len(edges) != edgeCount {
		t.Fatalf("synthetic graph size = %d nodes/%d edges, want %d/%d", len(nodes), len(edges), nodeCount, edgeCount)
	}
	if impact.StartNode == nil || impact.StartNode.ID != startNodeID {
		t.Fatalf("start node = %#v", impact.StartNode)
	}
	if impact.Summary["total_impacted"] != expectedImpacted {
		t.Fatalf("total impacted = %d, want %d", impact.Summary["total_impacted"], expectedImpacted)
	}
	if len(impact.Impacts) != expectedImpacted {
		t.Fatalf("impact count = %d, want %d", len(impact.Impacts), expectedImpacted)
	}
	if len(impact.Edges) == 0 {
		t.Fatal("impact response did not include traversed edges")
	}
	if elapsed > targetDuration {
		t.Fatalf("large impact traversal took %s, target <= %s for %d nodes/%d edges/depth %d", elapsed, targetDuration, nodeCount, edgeCount, maxDepth)
	}
	t.Logf("large impact traversal completed in %s for %d nodes/%d edges/depth %d", elapsed, nodeCount, edgeCount, maxDepth)
}

func syntheticImpactGraph(projectID string, nodeCount int, edgeCount int) ([]*Node, []*Edge) {
	nodes := make([]*Node, nodeCount)
	for i := range nodes {
		id := fmt.Sprintf("node-%05d", i)
		nodes[i] = &Node{
			ID:          id,
			ProjectID:   projectID,
			NodeType:    syntheticNodeType(i),
			ExternalKey: fmt.Sprintf("SYN-%05d", i),
			CurrentRevision: NodeRevision{
				ID:             fmt.Sprintf("node-rev-%05d", i),
				NodeID:         id,
				RevisionNumber: 1,
				Title:          fmt.Sprintf("Synthetic node %05d", i),
				Status:         syntheticStatus(i),
				Properties:     syntheticProperties(i),
			},
		}
	}

	edges := make([]*Edge, 0, edgeCount)
	for i := 1; i < nodeCount && len(edges) < edgeCount; i++ {
		parent := syntheticParentIndex(i)
		edges = append(edges, syntheticEdge(projectID, len(edges), parent, i))
	}
	for i := 1; len(edges) < edgeCount; i++ {
		src := i % nodeCount
		if src == 0 {
			src = 1
		}
		dst := 1 + ((i*7919 + len(edges)*104729) % (nodeCount - 1))
		if dst == src {
			dst = 1 + (dst % (nodeCount - 1))
		}
		edges = append(edges, syntheticEdge(projectID, len(edges), src, dst))
	}
	return nodes, edges
}

func syntheticParentIndex(index int) int {
	switch {
	case index < 400:
		return 0
	case index < 4000:
		return 1 + ((index - 400) / 10)
	case index < 16000:
		return 400 + ((index - 4000) / 4)
	default:
		return 4000 + ((index - 16000) / 3)
	}
}

func syntheticEdge(projectID string, index int, src int, dst int) *Edge {
	id := fmt.Sprintf("edge-%06d", index)
	return &Edge{
		ID:        id,
		ProjectID: projectID,
		EdgeType:  syntheticEdgeType(index),
		SrcNodeID: fmt.Sprintf("node-%05d", src),
		DstNodeID: fmt.Sprintf("node-%05d", dst),
		CurrentRevision: EdgeRevision{
			ID:             fmt.Sprintf("edge-rev-%06d", index),
			EdgeID:         id,
			RevisionNumber: 1,
			Confidence:     1,
			Properties:     map[string]any{},
		},
	}
}

func syntheticNodeType(index int) string {
	switch index % 10 {
	case 0:
		return NodeRequirement
	case 1:
		return NodePartRevision
	case 2:
		return NodeFeature
	case 3:
		return NodeSimulationRun
	case 4:
		return NodeTestCase
	case 5:
		return NodeOperation
	case 6:
		return NodeInspectionPlan
	case 7:
		return NodeInspectionResult
	case 8:
		return NodeSupplier
	default:
		return NodeRisk
	}
}

func syntheticEdgeType(index int) string {
	switch index % 8 {
	case 0:
		return EdgeAllocatedTo
	case 1:
		return EdgeSatisfies
	case 2:
		return EdgeVerifiedBy
	case 3:
		return EdgeContains
	case 4:
		return EdgeHasFeature
	case 5:
		return EdgeManufacturedBy
	case 6:
		return EdgeInspectedBy
	default:
		return EdgeSourcedFrom
	}
}

func syntheticStatus(index int) string {
	switch index % 6 {
	case 0:
		return "approved"
	case 1:
		return "released"
	case 2:
		return "review"
	case 3:
		return "fail"
	case 4:
		return "accepted"
	default:
		return "draft"
	}
}

func syntheticProperties(index int) map[string]any {
	if index%97 == 0 {
		return map[string]any{"criticality": "high"}
	}
	return map[string]any{}
}
