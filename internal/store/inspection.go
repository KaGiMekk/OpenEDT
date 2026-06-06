package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/openedt/openedt/internal/graph"
)

func (s *MemoryStore) CreateInspectionResult(ctx context.Context, input graph.CreateInspectionResultInput) (*graph.InspectionResultResponse, error) {
	input = normalizeInspectionResultInput(input)
	if err := graph.ValidateInspectionResultInput(input); err != nil {
		return nil, err
	}
	targets, err := s.validateInspectionTargets(ctx, input)
	if err != nil {
		return nil, err
	}

	result, err := s.CreateNode(ctx, graph.CreateNodeInput{
		ProjectID:   input.ProjectID,
		NodeType:    graph.NodeInspectionResult,
		ExternalKey: input.ResultKey,
		Title:       inspectionResultTitle(input),
		Status:      input.Result,
		CreatedBy:   input.CreatedBy,
		Properties:  inspectionResultProperties(input),
	})
	if err != nil {
		return nil, err
	}
	response := &graph.InspectionResultResponse{Result: result, Edges: []*graph.Edge{}}
	edges, err := s.createInspectionResultEdges(ctx, input, targets, result.ID)
	if err != nil {
		return nil, err
	}
	response.Edges = append(response.Edges, edges...)
	if input.Result == "fail" {
		nonconformity, ncEdges, err := s.createInspectionNonconformity(ctx, input, targets, result.ID)
		if err != nil {
			return nil, err
		}
		response.Nonconformity = nonconformity
		response.Edges = append(response.Edges, ncEdges...)
	}
	return response, nil
}

func (s *MemoryStore) validateInspectionTargets(ctx context.Context, input graph.CreateInspectionResultInput) (inspectionTargets, error) {
	targets := inspectionTargets{}
	plan, err := s.GetNode(ctx, input.ProjectID, input.InspectionPlanNodeID)
	if err != nil {
		return targets, err
	}
	if err := validateInspectionPlan(plan); err != nil {
		return targets, err
	}
	targets.planNodeID = plan.ID
	if strings.TrimSpace(input.FeatureNodeID) != "" {
		feature, err := s.GetNode(ctx, input.ProjectID, input.FeatureNodeID)
		if err != nil {
			return targets, err
		}
		if err := validateManufacturingFeature(feature); err != nil {
			return targets, err
		}
		targets.featureNodeID = feature.ID
	}
	if strings.TrimSpace(input.OperationNodeID) != "" {
		operation, err := s.GetNode(ctx, input.ProjectID, input.OperationNodeID)
		if err != nil {
			return targets, err
		}
		if err := validateInspectionOperation(operation); err != nil {
			return targets, err
		}
		targets.operationNodeID = operation.ID
	}
	return targets, nil
}

func (s *MemoryStore) createInspectionResultEdges(ctx context.Context, input graph.CreateInspectionResultInput, targets inspectionTargets, resultNodeID string) ([]*graph.Edge, error) {
	edges := []*graph.Edge{}
	edge, err := s.CreateEdge(ctx, graph.CreateEdgeInput{
		ProjectID:  input.ProjectID,
		EdgeType:   graph.EdgeResultOf,
		SrcNodeID:  resultNodeID,
		DstNodeID:  targets.planNodeID,
		Confidence: 1,
		CreatedBy:  input.CreatedBy,
		Properties: map[string]any{"result_key": input.ResultKey},
	})
	if err != nil {
		return nil, err
	}
	edges = append(edges, edge)
	if targets.featureNodeID != "" {
		edge, err := s.CreateEdge(ctx, inspectionEvidenceEdge(input, targets.featureNodeID, resultNodeID))
		if err != nil {
			return nil, err
		}
		edges = append(edges, edge)
	}
	if targets.operationNodeID != "" {
		edge, err := s.CreateEdge(ctx, inspectionEvidenceEdge(input, targets.operationNodeID, resultNodeID))
		if err != nil {
			return nil, err
		}
		edges = append(edges, edge)
	}
	return edges, nil
}

func (s *MemoryStore) createInspectionNonconformity(ctx context.Context, input graph.CreateInspectionResultInput, targets inspectionTargets, resultNodeID string) (*graph.Node, []*graph.Edge, error) {
	nonconformity, err := s.CreateNode(ctx, graph.CreateNodeInput{
		ProjectID:   input.ProjectID,
		NodeType:    graph.NodeNonconformity,
		ExternalKey: input.ResultKey + "-NC",
		Title:       nonconformityTitle(input),
		Status:      "open",
		CreatedBy:   input.CreatedBy,
		Properties:  nonconformityProperties(input, resultNodeID),
	})
	if err != nil {
		return nil, nil, err
	}
	edges := []*graph.Edge{}
	for _, targetID := range nonconformityTargetIDs(targets) {
		edge, err := s.CreateEdge(ctx, nonconformityEdge(input, nonconformity.ID, targetID))
		if err != nil {
			return nil, nil, err
		}
		edges = append(edges, edge)
	}
	edge, err := s.CreateEdge(ctx, referenceEdge(input.ProjectID, nonconformity.ID, resultNodeID, input.CreatedBy, "inspection_result"))
	if err != nil {
		return nil, nil, err
	}
	edges = append(edges, edge)
	return nonconformity, edges, nil
}

func (s *SQLStore) CreateInspectionResult(ctx context.Context, input graph.CreateInspectionResultInput) (*graph.InspectionResultResponse, error) {
	input = normalizeInspectionResultInput(input)
	if err := graph.ValidateInspectionResultInput(input); err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer rollback(tx)

	targets, err := validateInspectionTargetsTx(ctx, tx, input)
	if err != nil {
		return nil, err
	}
	result, err := createNodeTx(ctx, tx, graph.CreateNodeInput{
		ProjectID:   input.ProjectID,
		NodeType:    graph.NodeInspectionResult,
		ExternalKey: input.ResultKey,
		Title:       inspectionResultTitle(input),
		Status:      input.Result,
		CreatedBy:   input.CreatedBy,
		Properties:  inspectionResultProperties(input),
	})
	if err != nil {
		return nil, err
	}
	response := &graph.InspectionResultResponse{Result: result, Edges: []*graph.Edge{}}
	edges, err := createInspectionResultEdgesTx(ctx, tx, input, targets, result.ID)
	if err != nil {
		return nil, err
	}
	response.Edges = append(response.Edges, edges...)
	if input.Result == "fail" {
		nonconformity, ncEdges, err := createInspectionNonconformityTx(ctx, tx, input, targets, result.ID)
		if err != nil {
			return nil, err
		}
		response.Nonconformity = nonconformity
		response.Edges = append(response.Edges, ncEdges...)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return response, nil
}

func validateInspectionTargetsTx(ctx context.Context, tx *sql.Tx, input graph.CreateInspectionResultInput) (inspectionTargets, error) {
	targets := inspectionTargets{}
	plan, err := getNodeTx(ctx, tx, input.ProjectID, input.InspectionPlanNodeID)
	if err != nil {
		return targets, err
	}
	if err := validateInspectionPlan(plan); err != nil {
		return targets, err
	}
	targets.planNodeID = plan.ID
	if strings.TrimSpace(input.FeatureNodeID) != "" {
		feature, err := getNodeTx(ctx, tx, input.ProjectID, input.FeatureNodeID)
		if err != nil {
			return targets, err
		}
		if err := validateManufacturingFeature(feature); err != nil {
			return targets, err
		}
		targets.featureNodeID = feature.ID
	}
	if strings.TrimSpace(input.OperationNodeID) != "" {
		operation, err := getNodeTx(ctx, tx, input.ProjectID, input.OperationNodeID)
		if err != nil {
			return targets, err
		}
		if err := validateInspectionOperation(operation); err != nil {
			return targets, err
		}
		targets.operationNodeID = operation.ID
	}
	return targets, nil
}

func createInspectionResultEdgesTx(ctx context.Context, tx *sql.Tx, input graph.CreateInspectionResultInput, targets inspectionTargets, resultNodeID string) ([]*graph.Edge, error) {
	edges := []*graph.Edge{}
	edge, err := createEdgeTx(ctx, tx, graph.CreateEdgeInput{
		ProjectID:  input.ProjectID,
		EdgeType:   graph.EdgeResultOf,
		SrcNodeID:  resultNodeID,
		DstNodeID:  targets.planNodeID,
		Confidence: 1,
		CreatedBy:  input.CreatedBy,
		Properties: map[string]any{"result_key": input.ResultKey},
	})
	if err != nil {
		return nil, err
	}
	edges = append(edges, edge)
	if targets.featureNodeID != "" {
		edge, err := createEdgeTx(ctx, tx, inspectionEvidenceEdge(input, targets.featureNodeID, resultNodeID))
		if err != nil {
			return nil, err
		}
		edges = append(edges, edge)
	}
	if targets.operationNodeID != "" {
		edge, err := createEdgeTx(ctx, tx, inspectionEvidenceEdge(input, targets.operationNodeID, resultNodeID))
		if err != nil {
			return nil, err
		}
		edges = append(edges, edge)
	}
	return edges, nil
}

func createInspectionNonconformityTx(ctx context.Context, tx *sql.Tx, input graph.CreateInspectionResultInput, targets inspectionTargets, resultNodeID string) (*graph.Node, []*graph.Edge, error) {
	nonconformity, err := createNodeTx(ctx, tx, graph.CreateNodeInput{
		ProjectID:   input.ProjectID,
		NodeType:    graph.NodeNonconformity,
		ExternalKey: input.ResultKey + "-NC",
		Title:       nonconformityTitle(input),
		Status:      "open",
		CreatedBy:   input.CreatedBy,
		Properties:  nonconformityProperties(input, resultNodeID),
	})
	if err != nil {
		return nil, nil, err
	}
	edges := []*graph.Edge{}
	for _, targetID := range nonconformityTargetIDs(targets) {
		edge, err := createEdgeTx(ctx, tx, nonconformityEdge(input, nonconformity.ID, targetID))
		if err != nil {
			return nil, nil, err
		}
		edges = append(edges, edge)
	}
	edge, err := createEdgeTx(ctx, tx, referenceEdge(input.ProjectID, nonconformity.ID, resultNodeID, input.CreatedBy, "inspection_result"))
	if err != nil {
		return nil, nil, err
	}
	edges = append(edges, edge)
	return nonconformity, edges, nil
}

type inspectionTargets struct {
	planNodeID      string
	featureNodeID   string
	operationNodeID string
}

func normalizeInspectionResultInput(input graph.CreateInspectionResultInput) graph.CreateInspectionResultInput {
	input.ProjectID = strings.TrimSpace(input.ProjectID)
	input.InspectionPlanNodeID = strings.TrimSpace(input.InspectionPlanNodeID)
	input.FeatureNodeID = strings.TrimSpace(input.FeatureNodeID)
	input.OperationNodeID = strings.TrimSpace(input.OperationNodeID)
	input.ResultKey = strings.TrimSpace(input.ResultKey)
	input.Title = strings.TrimSpace(input.Title)
	input.Result = strings.ToLower(strings.TrimSpace(input.Result))
	input.PartNumber = strings.TrimSpace(input.PartNumber)
	input.Revision = strings.TrimSpace(input.Revision)
	input.FeatureID = strings.TrimSpace(input.FeatureID)
	input.Unit = strings.TrimSpace(input.Unit)
	input.Machine = strings.TrimSpace(input.Machine)
	input.Operator = strings.TrimSpace(input.Operator)
	input.MeasuredAt = strings.TrimSpace(input.MeasuredAt)
	input.CreatedBy = strings.TrimSpace(input.CreatedBy)
	if input.Result == "" && input.Nominal != nil && input.LowerTolerance != nil && input.UpperTolerance != nil && input.Measured != nil {
		if *input.Nominal+*input.LowerTolerance <= *input.Measured && *input.Measured <= *input.Nominal+*input.UpperTolerance {
			input.Result = "pass"
		} else {
			input.Result = "fail"
		}
	}
	return input
}

func inspectionResultTitle(input graph.CreateInspectionResultInput) string {
	if input.Title != "" {
		return input.Title
	}
	if input.FeatureID != "" {
		return fmt.Sprintf("%s inspection result %s", input.FeatureID, input.Result)
	}
	return fmt.Sprintf("Inspection result %s", input.ResultKey)
}

func inspectionResultProperties(input graph.CreateInspectionResultInput) map[string]any {
	return map[string]any{
		"result_key":              input.ResultKey,
		"inspection_plan_node_id": input.InspectionPlanNodeID,
		"feature_node_id":         input.FeatureNodeID,
		"operation_node_id":       input.OperationNodeID,
		"part_number":             input.PartNumber,
		"revision":                input.Revision,
		"feature_id":              input.FeatureID,
		"nominal":                 floatPointerValue(input.Nominal),
		"lower_tol":               floatPointerValue(input.LowerTolerance),
		"upper_tol":               floatPointerValue(input.UpperTolerance),
		"measured":                floatPointerValue(input.Measured),
		"unit":                    input.Unit,
		"machine":                 input.Machine,
		"operator":                input.Operator,
		"measured_at":             input.MeasuredAt,
		"source":                  "inspection_result_api",
	}
}

func nonconformityProperties(input graph.CreateInspectionResultInput, resultNodeID string) map[string]any {
	properties := inspectionResultProperties(input)
	properties["inspection_result_node_id"] = resultNodeID
	properties["source"] = "inspection_result_api"
	return properties
}

func floatPointerValue(value *float64) any {
	if value == nil {
		return nil
	}
	return *value
}

func inspectionEvidenceEdge(input graph.CreateInspectionResultInput, sourceNodeID string, resultNodeID string) graph.CreateEdgeInput {
	return graph.CreateEdgeInput{
		ProjectID:  input.ProjectID,
		EdgeType:   graph.EdgeEvidencedBy,
		SrcNodeID:  sourceNodeID,
		DstNodeID:  resultNodeID,
		Confidence: 1,
		CreatedBy:  input.CreatedBy,
		Properties: map[string]any{"result_key": input.ResultKey, "result": input.Result},
	}
}

func nonconformityEdge(input graph.CreateInspectionResultInput, nonconformityNodeID string, targetNodeID string) graph.CreateEdgeInput {
	return graph.CreateEdgeInput{
		ProjectID:  input.ProjectID,
		EdgeType:   graph.EdgeNonconformityAgainst,
		SrcNodeID:  nonconformityNodeID,
		DstNodeID:  targetNodeID,
		Confidence: 1,
		CreatedBy:  input.CreatedBy,
		Properties: map[string]any{"result_key": input.ResultKey},
	}
}

func nonconformityTargetIDs(targets inspectionTargets) []string {
	out := []string{}
	if targets.featureNodeID != "" {
		out = append(out, targets.featureNodeID)
	}
	if targets.operationNodeID != "" {
		out = append(out, targets.operationNodeID)
	}
	if len(out) == 0 && targets.planNodeID != "" {
		out = append(out, targets.planNodeID)
	}
	return out
}

func nonconformityTitle(input graph.CreateInspectionResultInput) string {
	if input.FeatureID != "" {
		return input.FeatureID + " out of tolerance"
	}
	return "Inspection result " + input.ResultKey + " failed"
}

func validateInspectionPlan(node *graph.Node) error {
	if node == nil {
		return NotFoundError{Resource: "inspection plan node", ID: ""}
	}
	if node.NodeType != graph.NodeInspectionPlan {
		return fmt.Errorf("inspection_plan_node_id must reference an inspection_plan node")
	}
	return nil
}

func validateInspectionOperation(node *graph.Node) error {
	if node == nil {
		return NotFoundError{Resource: "operation node", ID: ""}
	}
	if node.NodeType != graph.NodeOperation {
		return fmt.Errorf("operation_node_id must reference an operation node")
	}
	return nil
}
