package graph

import (
	"sort"
	"strings"
)

func BuildRequirementCoverage(projectID string, nodes []*Node, edges []*Edge) RequirementCoverageReport {
	nodeByID := make(map[string]*Node, len(nodes))
	requirements := make([]*Node, 0)
	for _, node := range nodes {
		if node == nil {
			continue
		}
		nodeByID[node.ID] = node
		if node.NodeType == NodeRequirement {
			requirements = append(requirements, node)
		}
	}
	sort.SliceStable(requirements, func(i, j int) bool {
		left := requirementSortKey(requirements[i])
		right := requirementSortKey(requirements[j])
		return left < right
	})

	report := RequirementCoverageReport{
		ProjectID: projectID,
		Summary: map[string]int{
			"total":                 0,
			CoverageComplete:        0,
			CoverageUnallocated:     0,
			CoverageUnverified:      0,
			CoverageEvidenceMissing: 0,
		},
		Requirements: make([]RequirementCoverage, 0, len(requirements)),
	}

	for _, requirement := range requirements {
		coverage := buildSingleRequirementCoverage(requirement, nodeByID, edges)
		report.Requirements = append(report.Requirements, coverage)
		report.Summary["total"]++
		report.Summary[coverage.Coverage]++
	}
	return report
}

func buildSingleRequirementCoverage(requirement *Node, nodeByID map[string]*Node, edges []*Edge) RequirementCoverage {
	coverage := RequirementCoverage{
		RequirementID: requirement.ID,
		ExternalKey:   requirement.ExternalKey,
		Title:         requirement.CurrentRevision.Title,
		Status:        requirement.CurrentRevision.Status,
		AllocatedTo:   []CoverageLink{},
		VerifiedBy:    []CoverageLink{},
		Evidence:      []CoverageLink{},
		Gaps:          []string{},
	}

	allocatedIDs := map[string]struct{}{}
	verifierIDs := map[string]struct{}{}
	for _, edge := range edges {
		if edge == nil {
			continue
		}
		switch edge.EdgeType {
		case EdgeAllocatedTo:
			if edge.SrcNodeID == requirement.ID {
				addCoverageLink(&coverage.AllocatedTo, allocatedIDs, nodeByID[edge.DstNodeID], edge, false)
			}
		case EdgeSatisfies:
			if edge.DstNodeID == requirement.ID {
				addCoverageLink(&coverage.AllocatedTo, allocatedIDs, nodeByID[edge.SrcNodeID], edge, false)
			}
		case EdgeVerifiedBy:
			if edge.SrcNodeID == requirement.ID {
				addCoverageLink(&coverage.VerifiedBy, verifierIDs, nodeByID[edge.DstNodeID], edge, false)
			}
		}
	}

	evidenceSourceIDs := map[string]struct{}{requirement.ID: {}}
	for verifierID := range verifierIDs {
		evidenceSourceIDs[verifierID] = struct{}{}
	}
	evidenceIDs := map[string]struct{}{}
	hasAcceptedEvidence := false
	for _, edge := range edges {
		if edge == nil {
			continue
		}
		switch edge.EdgeType {
		case EdgeEvidencedBy:
			if _, ok := evidenceSourceIDs[edge.SrcNodeID]; ok {
				if link, added := coverageLink(nodeByID[edge.DstNodeID], edge, true); added {
					if _, seen := evidenceIDs[link.NodeID]; !seen {
						coverage.Evidence = append(coverage.Evidence, link)
						evidenceIDs[link.NodeID] = struct{}{}
					}
					hasAcceptedEvidence = hasAcceptedEvidence || link.Accepted
				}
			}
		case EdgeResultOf:
			if _, ok := verifierIDs[edge.DstNodeID]; ok {
				if link, added := coverageLink(nodeByID[edge.SrcNodeID], edge, true); added {
					if _, seen := evidenceIDs[link.NodeID]; !seen {
						coverage.Evidence = append(coverage.Evidence, link)
						evidenceIDs[link.NodeID] = struct{}{}
					}
					hasAcceptedEvidence = hasAcceptedEvidence || link.Accepted
				}
			}
		}
	}

	sortCoverageLinks(coverage.AllocatedTo)
	sortCoverageLinks(coverage.VerifiedBy)
	sortCoverageLinks(coverage.Evidence)

	switch {
	case len(coverage.AllocatedTo) == 0:
		coverage.Coverage = CoverageUnallocated
		coverage.Gaps = append(coverage.Gaps, "no allocation through ALLOCATED_TO or SATISFIES")
	case len(coverage.VerifiedBy) == 0:
		coverage.Coverage = CoverageUnverified
		coverage.Gaps = append(coverage.Gaps, "no verification method through VERIFIED_BY")
	case !hasAcceptedEvidence:
		coverage.Coverage = CoverageEvidenceMissing
		coverage.Gaps = append(coverage.Gaps, "no accepted evidence through EVIDENCED_BY or RESULT_OF")
	default:
		coverage.Coverage = CoverageComplete
	}
	return coverage
}

func addCoverageLink(links *[]CoverageLink, seen map[string]struct{}, node *Node, edge *Edge, includeAccepted bool) {
	link, ok := coverageLink(node, edge, includeAccepted)
	if !ok {
		return
	}
	if _, exists := seen[link.NodeID]; exists {
		return
	}
	*links = append(*links, link)
	seen[link.NodeID] = struct{}{}
}

func coverageLink(node *Node, edge *Edge, includeAccepted bool) (CoverageLink, bool) {
	if node == nil || edge == nil {
		return CoverageLink{}, false
	}
	link := CoverageLink{
		NodeID:   node.ID,
		NodeType: node.NodeType,
		Title:    node.CurrentRevision.Title,
		Status:   node.CurrentRevision.Status,
		EdgeID:   edge.ID,
		EdgeType: edge.EdgeType,
	}
	if includeAccepted {
		link.Accepted = acceptedEvidenceStatus(node)
	}
	return link, true
}

func acceptedEvidenceStatus(node *Node) bool {
	if node == nil {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(node.CurrentRevision.Status)) {
	case "accepted", "approved", "released", "complete", "completed", "pass", "passed":
		return true
	default:
		return false
	}
}

func sortCoverageLinks(links []CoverageLink) {
	sort.SliceStable(links, func(i, j int) bool {
		if links[i].Title == links[j].Title {
			return links[i].NodeID < links[j].NodeID
		}
		return links[i].Title < links[j].Title
	})
}

func requirementSortKey(node *Node) string {
	if node.ExternalKey != "" {
		return node.ExternalKey
	}
	return node.CurrentRevision.Title + node.ID
}
