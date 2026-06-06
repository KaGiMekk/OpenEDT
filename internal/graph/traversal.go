package graph

import (
	"fmt"
	"sort"
	"strings"
)

type TraversalResult struct {
	Nodes       map[string]*Node
	Edges       map[string]*Edge
	DepthByNode map[string]int
	Paths       map[string][]string
}

type adjacencyStep struct {
	edge       *Edge
	neighborID string
}

func Traverse(startNodeID string, nodes []*Node, edges []*Edge, req ImpactRequest) TraversalResult {
	maxDepth := req.MaxDepth
	if maxDepth <= 0 {
		maxDepth = 4
	}
	if maxDepth > 8 {
		maxDepth = 8
	}
	direction := req.Direction
	if direction == "" {
		direction = "both"
	}

	includeEdgeTypes := toSet(req.IncludeEdgeTypes)
	excludeNodeTypes := toSet(req.ExcludeNodeTypes)
	nodeByID := make(map[string]*Node, len(nodes))
	for _, node := range nodes {
		nodeByID[node.ID] = node
	}
	adjacency := buildAdjacency(edges, includeEdgeTypes, direction)

	result := TraversalResult{
		Nodes:       map[string]*Node{},
		Edges:       map[string]*Edge{},
		DepthByNode: map[string]int{startNodeID: 0},
		Paths:       map[string][]string{startNodeID: {startNodeID}},
	}
	if start, ok := nodeByID[startNodeID]; ok {
		result.Nodes[startNodeID] = start
	}

	frontier := []string{startNodeID}
	for depth := 1; depth <= maxDepth && len(frontier) > 0; depth++ {
		next := make([]string, 0)
		for _, currentID := range frontier {
			for _, step := range adjacency[currentID] {
				neighbor, exists := nodeByID[step.neighborID]
				if !exists {
					continue
				}
				if _, excluded := excludeNodeTypes[neighbor.NodeType]; excluded {
					continue
				}

				result.Edges[step.edge.ID] = step.edge
				if _, seen := result.DepthByNode[step.neighborID]; seen {
					continue
				}
				result.DepthByNode[step.neighborID] = depth
				result.Nodes[step.neighborID] = neighbor
				result.Paths[step.neighborID] = append(append([]string{}, result.Paths[currentID]...), step.neighborID)
				next = append(next, step.neighborID)
			}
		}
		frontier = next
	}
	return result
}

func buildAdjacency(edges []*Edge, includeEdgeTypes map[string]struct{}, direction string) map[string][]adjacencyStep {
	adjacency := make(map[string][]adjacencyStep, len(edges))
	for _, edge := range edges {
		if edge == nil {
			continue
		}
		if len(includeEdgeTypes) > 0 {
			if _, ok := includeEdgeTypes[edge.EdgeType]; !ok {
				continue
			}
		}
		switch direction {
		case "out":
			adjacency[edge.SrcNodeID] = append(adjacency[edge.SrcNodeID], adjacencyStep{edge: edge, neighborID: edge.DstNodeID})
		case "in":
			adjacency[edge.DstNodeID] = append(adjacency[edge.DstNodeID], adjacencyStep{edge: edge, neighborID: edge.SrcNodeID})
		default:
			adjacency[edge.SrcNodeID] = append(adjacency[edge.SrcNodeID], adjacencyStep{edge: edge, neighborID: edge.DstNodeID})
			adjacency[edge.DstNodeID] = append(adjacency[edge.DstNodeID], adjacencyStep{edge: edge, neighborID: edge.SrcNodeID})
		}
	}
	return adjacency
}

func BuildImpact(startNodeID string, traversal TraversalResult, includePaths bool, riskWeighting bool) ImpactResponse {
	startNode := traversal.Nodes[startNodeID]
	impacts := make([]Impact, 0, len(traversal.Nodes))
	summary := map[string]int{"total_impacted": 0, "verification_gaps": 0}
	verifiedRequirementIDs := verifiedSourceSet(traversal.Edges)

	for nodeID, node := range traversal.Nodes {
		if nodeID == startNodeID {
			continue
		}
		depth := traversal.DepthByNode[nodeID]
		score := impactScore(node, depth, riskWeighting)
		path := []string(nil)
		if includePaths {
			path = traversal.Paths[nodeID]
		}
		impact := Impact{
			NodeID:      node.ID,
			NodeType:    node.NodeType,
			Title:       node.CurrentRevision.Title,
			Status:      node.CurrentRevision.Status,
			Depth:       depth,
			ImpactScore: score,
			Path:        path,
			Reason:      impactReason(node, depth),
		}
		impacts = append(impacts, impact)
		summary["total_impacted"]++
		summary[summaryKey(node.NodeType)]++
		if node.NodeType == NodeRequirement {
			if _, verified := verifiedRequirementIDs[node.ID]; !verified {
				summary["verification_gaps"]++
			}
		}
	}

	sort.Slice(impacts, func(i, j int) bool {
		if impacts[i].ImpactScore == impacts[j].ImpactScore {
			return impacts[i].Title < impacts[j].Title
		}
		return impacts[i].ImpactScore > impacts[j].ImpactScore
	})

	edges := make([]*Edge, 0, len(traversal.Edges))
	for _, edge := range traversal.Edges {
		edges = append(edges, edge)
	}
	sort.Slice(edges, func(i, j int) bool { return edges[i].ID < edges[j].ID })

	return ImpactResponse{
		StartNode: startNode,
		Summary:   summary,
		Impacts:   impacts,
		Edges:     edges,
		Meta: map[string]any{
			"scoring": "relationship depth + lifecycle status + optional risk weighting",
		},
	}
}

func impactScore(node *Node, depth int, riskWeighting bool) int {
	score := 1
	switch {
	case depth <= 1:
		score += 5
	case depth == 2:
		score += 3
	default:
		score += 1
	}

	switch node.CurrentRevision.Status {
	case "released":
		score += 5
	case "approved":
		score += 4
	case "review":
		score += 3
	case "fail", "retest_required":
		score += 5
	}

	if riskWeighting && node.NodeType == NodeRisk {
		score += 5
	}
	if node.NodeType == NodeNonconformity || node.NodeType == NodeInspectionResult && node.CurrentRevision.Status == "fail" {
		score += 4
	}
	if node.CurrentRevision.Properties != nil {
		if criticality, ok := node.CurrentRevision.Properties["criticality"].(string); ok && criticality == "high" {
			score += 3
		}
	}
	return score
}

func impactReason(node *Node, depth int) string {
	if depth <= 1 {
		return fmt.Sprintf("Directly linked %s is affected by the selected change source.", strings.ReplaceAll(node.NodeType, "_", " "))
	}
	return fmt.Sprintf("Reachable %s appears at graph depth %d from the selected change source.", strings.ReplaceAll(node.NodeType, "_", " "), depth)
}

func verifiedSourceSet(edges map[string]*Edge) map[string]struct{} {
	verified := map[string]struct{}{}
	for _, edge := range edges {
		if edge.EdgeType == EdgeVerifiedBy {
			verified[edge.SrcNodeID] = struct{}{}
		}
	}
	return verified
}

func toSet(values []string) map[string]struct{} {
	out := make(map[string]struct{}, len(values))
	for _, value := range values {
		if value != "" {
			out[value] = struct{}{}
		}
	}
	return out
}

func summaryKey(nodeType string) string {
	switch nodeType {
	case NodeRequirement:
		return "requirements"
	case NodePart, NodePartRevision:
		return "parts"
	case NodeFeature:
		return "features"
	case NodeSimulationRun:
		return "simulations"
	case NodeTestCase, NodeTestResult:
		return "tests"
	case NodeManufacturingRoute, NodeOperation:
		return "operations"
	case NodeInspectionPlan, NodeInspectionResult:
		return "inspections"
	case NodeSupplier:
		return "suppliers"
	case NodeRisk:
		return "risks"
	default:
		return strings.ReplaceAll(nodeType, "_", "-")
	}
}
