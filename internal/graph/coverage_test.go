package graph

import "testing"

func TestBuildRequirementCoverage(t *testing.T) {
	reqComplete := testCoverageNode("req-complete", NodeRequirement, "REQ-001", "Load capacity", "approved")
	reqUnallocated := testCoverageNode("req-unallocated", NodeRequirement, "REQ-002", "Ingress protection", "approved")
	reqUnverified := testCoverageNode("req-unverified", NodeRequirement, "REQ-003", "Weight limit", "approved")
	reqEvidenceMissing := testCoverageNode("req-evidence", NodeRequirement, "REQ-004", "Thermal limit", "approved")
	part := testCoverageNode("part", NodePartRevision, "PRT-001-A", "Bracket Rev A", "released")
	simulation := testCoverageNode("simulation", NodeSimulationRun, "SIM-001", "Static load run", "accepted")
	testCase := testCoverageNode("test-case", NodeTestCase, "TEST-001", "Scale weight test", "approved")
	inspectionPlan := testCoverageNode("inspection-plan", NodeInspectionPlan, "INSP-001", "Thermal inspection", "approved")
	testResult := testCoverageNode("test-result", NodeTestResult, "TR-001", "Static test result", "pass")
	failedInspection := testCoverageNode("inspection-result", NodeInspectionResult, "IR-001", "Thermal result", "fail")

	report := BuildRequirementCoverage("project-1", []*Node{
		reqComplete,
		reqUnallocated,
		reqUnverified,
		reqEvidenceMissing,
		part,
		simulation,
		testCase,
		inspectionPlan,
		testResult,
		failedInspection,
	}, []*Edge{
		testCoverageEdge("e1", EdgeSatisfies, part.ID, reqComplete.ID),
		testCoverageEdge("e2", EdgeVerifiedBy, reqComplete.ID, simulation.ID),
		testCoverageEdge("e3", EdgeEvidencedBy, simulation.ID, testResult.ID),
		testCoverageEdge("e4", EdgeVerifiedBy, reqUnallocated.ID, testCase.ID),
		testCoverageEdge("e5", EdgeEvidencedBy, testCase.ID, testResult.ID),
		testCoverageEdge("e6", EdgeAllocatedTo, reqUnverified.ID, part.ID),
		testCoverageEdge("e7", EdgeAllocatedTo, reqEvidenceMissing.ID, part.ID),
		testCoverageEdge("e8", EdgeVerifiedBy, reqEvidenceMissing.ID, inspectionPlan.ID),
		testCoverageEdge("e9", EdgeResultOf, failedInspection.ID, inspectionPlan.ID),
	})

	if report.Summary["total"] != 4 {
		t.Fatalf("total = %d, want 4", report.Summary["total"])
	}
	wantSummary := map[string]int{
		CoverageComplete:        1,
		CoverageUnallocated:     1,
		CoverageUnverified:      1,
		CoverageEvidenceMissing: 1,
	}
	for key, want := range wantSummary {
		if report.Summary[key] != want {
			t.Fatalf("summary[%s] = %d, want %d", key, report.Summary[key], want)
		}
	}

	coverageByKey := map[string]RequirementCoverage{}
	for _, requirement := range report.Requirements {
		coverageByKey[requirement.ExternalKey] = requirement
	}
	if coverageByKey["REQ-001"].Coverage != CoverageComplete {
		t.Fatalf("REQ-001 coverage = %q", coverageByKey["REQ-001"].Coverage)
	}
	if coverageByKey["REQ-002"].Coverage != CoverageUnallocated {
		t.Fatalf("REQ-002 coverage = %q", coverageByKey["REQ-002"].Coverage)
	}
	if coverageByKey["REQ-003"].Coverage != CoverageUnverified {
		t.Fatalf("REQ-003 coverage = %q", coverageByKey["REQ-003"].Coverage)
	}
	if coverageByKey["REQ-004"].Coverage != CoverageEvidenceMissing {
		t.Fatalf("REQ-004 coverage = %q", coverageByKey["REQ-004"].Coverage)
	}
	if len(coverageByKey["REQ-004"].Evidence) != 1 || coverageByKey["REQ-004"].Evidence[0].Accepted {
		t.Fatalf("REQ-004 evidence = %#v", coverageByKey["REQ-004"].Evidence)
	}
}

func testCoverageNode(id string, nodeType string, externalKey string, title string, status string) *Node {
	return &Node{
		ID:          id,
		NodeType:    nodeType,
		ExternalKey: externalKey,
		CurrentRevision: NodeRevision{
			ID:     id + "-rev",
			NodeID: id,
			Title:  title,
			Status: status,
		},
	}
}

func testCoverageEdge(id string, edgeType string, src string, dst string) *Edge {
	return &Edge{
		ID:        id,
		EdgeType:  edgeType,
		SrcNodeID: src,
		DstNodeID: dst,
		CurrentRevision: EdgeRevision{
			ID:     id + "-rev",
			EdgeID: id,
		},
	}
}
