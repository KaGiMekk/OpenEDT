package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/openedt/openedt/internal/graph"
)

func (s *MemoryStore) CreateManufacturingRoute(ctx context.Context, input graph.CreateManufacturingRouteInput) (*graph.ManufacturingRouteResponse, error) {
	input = normalizeManufacturingRouteInput(input)
	if err := graph.ValidateManufacturingRouteInput(input); err != nil {
		return nil, err
	}
	part, err := s.GetNode(ctx, input.ProjectID, input.PartNodeID)
	if err != nil {
		return nil, err
	}
	if err := validateManufacturingPart(part); err != nil {
		return nil, err
	}
	targets, err := s.validateManufacturingOperationTargets(ctx, input)
	if err != nil {
		return nil, err
	}

	response := &graph.ManufacturingRouteResponse{
		Operations: []graph.ManufacturingOperation{},
		Edges:      []*graph.Edge{},
	}
	route, err := s.CreateNode(ctx, graph.CreateNodeInput{
		ProjectID:   input.ProjectID,
		NodeType:    graph.NodeManufacturingRoute,
		ExternalKey: input.RouteKey,
		Title:       input.Title,
		Status:      input.Status,
		CreatedBy:   input.CreatedBy,
		Properties:  routeProperties(input),
	})
	if err != nil {
		return nil, err
	}
	response.Route = route

	edge, err := s.CreateEdge(ctx, graph.CreateEdgeInput{
		ProjectID:  input.ProjectID,
		EdgeType:   graph.EdgeManufacturedBy,
		SrcNodeID:  input.PartNodeID,
		DstNodeID:  route.ID,
		Confidence: 1,
		CreatedBy:  input.CreatedBy,
		Properties: map[string]any{"route_key": input.RouteKey},
	})
	if err != nil {
		return nil, err
	}
	response.Edges = append(response.Edges, edge)

	for _, operationInput := range input.Operations {
		operation, inspectionPlan, operationEdges, err := s.createManufacturingOperation(ctx, input, route.ID, operationInput, targets[operationInput.Sequence])
		if err != nil {
			return nil, err
		}
		response.Operations = append(response.Operations, graph.ManufacturingOperation{Operation: operation, InspectionPlan: inspectionPlan})
		response.Edges = append(response.Edges, operationEdges...)
	}
	return response, nil
}

func (s *MemoryStore) validateManufacturingOperationTargets(ctx context.Context, input graph.CreateManufacturingRouteInput) (map[int]manufacturingOperationTargets, error) {
	targets := map[int]manufacturingOperationTargets{}
	for _, operation := range input.Operations {
		target := manufacturingOperationTargets{}
		if strings.TrimSpace(operation.FeatureNodeID) != "" {
			feature, err := s.GetNode(ctx, input.ProjectID, operation.FeatureNodeID)
			if err != nil {
				return nil, err
			}
			if err := validateManufacturingFeature(feature); err != nil {
				return nil, err
			}
			target.featureNodeID = feature.ID
		}
		if strings.TrimSpace(operation.WorkInstructionNodeID) != "" {
			workInstruction, err := s.GetNode(ctx, input.ProjectID, operation.WorkInstructionNodeID)
			if err != nil {
				return nil, err
			}
			if err := validateWorkInstructionNode(workInstruction); err != nil {
				return nil, err
			}
			target.workInstructionNodeID = workInstruction.ID
		}
		targets[operation.Sequence] = target
	}
	return targets, nil
}

func (s *MemoryStore) createManufacturingOperation(ctx context.Context, routeInput graph.CreateManufacturingRouteInput, routeNodeID string, operationInput graph.CreateRouteOperationInput, targets manufacturingOperationTargets) (*graph.Node, *graph.Node, []*graph.Edge, error) {
	operation, err := s.CreateNode(ctx, graph.CreateNodeInput{
		ProjectID:   routeInput.ProjectID,
		NodeType:    graph.NodeOperation,
		ExternalKey: operationExternalKey(routeInput.RouteKey, operationInput.Sequence),
		Title:       operationTitle(operationInput),
		Status:      operationInput.Status,
		CreatedBy:   routeInput.CreatedBy,
		Properties:  operationProperties(operationInput),
	})
	if err != nil {
		return nil, nil, nil, err
	}
	edges := []*graph.Edge{}
	edge, err := s.CreateEdge(ctx, graph.CreateEdgeInput{
		ProjectID:  routeInput.ProjectID,
		EdgeType:   graph.EdgeHasOperation,
		SrcNodeID:  routeNodeID,
		DstNodeID:  operation.ID,
		Confidence: 1,
		CreatedBy:  routeInput.CreatedBy,
		Properties: map[string]any{"sequence": operationInput.Sequence},
	})
	if err != nil {
		return nil, nil, nil, err
	}
	edges = append(edges, edge)
	if targets.featureNodeID != "" {
		edge, err := s.CreateEdge(ctx, referenceEdge(routeInput.ProjectID, operation.ID, targets.featureNodeID, routeInput.CreatedBy, "operation_feature"))
		if err != nil {
			return nil, nil, nil, err
		}
		edges = append(edges, edge)
	}
	if targets.workInstructionNodeID != "" {
		edge, err := s.CreateEdge(ctx, referenceEdge(routeInput.ProjectID, operation.ID, targets.workInstructionNodeID, routeInput.CreatedBy, "work_instruction"))
		if err != nil {
			return nil, nil, nil, err
		}
		edges = append(edges, edge)
	}

	var inspectionPlan *graph.Node
	if strings.TrimSpace(operationInput.InspectionMethod) != "" {
		inspectionPlan, err = s.CreateNode(ctx, graph.CreateNodeInput{
			ProjectID:   routeInput.ProjectID,
			NodeType:    graph.NodeInspectionPlan,
			ExternalKey: inspectionPlanExternalKey(routeInput.RouteKey, operationInput.Sequence),
			Title:       "Inspect " + operationTitle(operationInput),
			Status:      "draft",
			CreatedBy:   routeInput.CreatedBy,
			Properties:  inspectionPlanProperties(routeInput, operationInput),
		})
		if err != nil {
			return nil, nil, nil, err
		}
		edge, err := s.CreateEdge(ctx, graph.CreateEdgeInput{
			ProjectID:  routeInput.ProjectID,
			EdgeType:   graph.EdgeInspectedBy,
			SrcNodeID:  operation.ID,
			DstNodeID:  inspectionPlan.ID,
			Confidence: 1,
			CreatedBy:  routeInput.CreatedBy,
			Properties: map[string]any{"inspection_method": operationInput.InspectionMethod},
		})
		if err != nil {
			return nil, nil, nil, err
		}
		edges = append(edges, edge)
		if targets.featureNodeID != "" {
			edge, err := s.CreateEdge(ctx, graph.CreateEdgeInput{
				ProjectID:  routeInput.ProjectID,
				EdgeType:   graph.EdgeInspectedBy,
				SrcNodeID:  targets.featureNodeID,
				DstNodeID:  inspectionPlan.ID,
				Confidence: 1,
				CreatedBy:  routeInput.CreatedBy,
				Properties: map[string]any{"inspection_method": operationInput.InspectionMethod},
			})
			if err != nil {
				return nil, nil, nil, err
			}
			edges = append(edges, edge)
		}
	}
	return operation, inspectionPlan, edges, nil
}

func (s *SQLStore) CreateManufacturingRoute(ctx context.Context, input graph.CreateManufacturingRouteInput) (*graph.ManufacturingRouteResponse, error) {
	input = normalizeManufacturingRouteInput(input)
	if err := graph.ValidateManufacturingRouteInput(input); err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer rollback(tx)

	part, err := getNodeTx(ctx, tx, input.ProjectID, input.PartNodeID)
	if err != nil {
		return nil, err
	}
	if err := validateManufacturingPart(part); err != nil {
		return nil, err
	}
	targets, err := validateManufacturingOperationTargetsTx(ctx, tx, input)
	if err != nil {
		return nil, err
	}

	response := &graph.ManufacturingRouteResponse{
		Operations: []graph.ManufacturingOperation{},
		Edges:      []*graph.Edge{},
	}
	route, err := createNodeTx(ctx, tx, graph.CreateNodeInput{
		ProjectID:   input.ProjectID,
		NodeType:    graph.NodeManufacturingRoute,
		ExternalKey: input.RouteKey,
		Title:       input.Title,
		Status:      input.Status,
		CreatedBy:   input.CreatedBy,
		Properties:  routeProperties(input),
	})
	if err != nil {
		return nil, err
	}
	response.Route = route

	edge, err := createEdgeTx(ctx, tx, graph.CreateEdgeInput{
		ProjectID:  input.ProjectID,
		EdgeType:   graph.EdgeManufacturedBy,
		SrcNodeID:  input.PartNodeID,
		DstNodeID:  route.ID,
		Confidence: 1,
		CreatedBy:  input.CreatedBy,
		Properties: map[string]any{"route_key": input.RouteKey},
	})
	if err != nil {
		return nil, err
	}
	response.Edges = append(response.Edges, edge)

	for _, operationInput := range input.Operations {
		operation, inspectionPlan, operationEdges, err := createManufacturingOperationTx(ctx, tx, input, route.ID, operationInput, targets[operationInput.Sequence])
		if err != nil {
			return nil, err
		}
		response.Operations = append(response.Operations, graph.ManufacturingOperation{Operation: operation, InspectionPlan: inspectionPlan})
		response.Edges = append(response.Edges, operationEdges...)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return response, nil
}

func validateManufacturingOperationTargetsTx(ctx context.Context, tx *sql.Tx, input graph.CreateManufacturingRouteInput) (map[int]manufacturingOperationTargets, error) {
	targets := map[int]manufacturingOperationTargets{}
	for _, operation := range input.Operations {
		target := manufacturingOperationTargets{}
		if strings.TrimSpace(operation.FeatureNodeID) != "" {
			feature, err := getNodeTx(ctx, tx, input.ProjectID, operation.FeatureNodeID)
			if err != nil {
				return nil, err
			}
			if err := validateManufacturingFeature(feature); err != nil {
				return nil, err
			}
			target.featureNodeID = feature.ID
		}
		if strings.TrimSpace(operation.WorkInstructionNodeID) != "" {
			workInstruction, err := getNodeTx(ctx, tx, input.ProjectID, operation.WorkInstructionNodeID)
			if err != nil {
				return nil, err
			}
			if err := validateWorkInstructionNode(workInstruction); err != nil {
				return nil, err
			}
			target.workInstructionNodeID = workInstruction.ID
		}
		targets[operation.Sequence] = target
	}
	return targets, nil
}

func createManufacturingOperationTx(ctx context.Context, tx *sql.Tx, routeInput graph.CreateManufacturingRouteInput, routeNodeID string, operationInput graph.CreateRouteOperationInput, targets manufacturingOperationTargets) (*graph.Node, *graph.Node, []*graph.Edge, error) {
	operation, err := createNodeTx(ctx, tx, graph.CreateNodeInput{
		ProjectID:   routeInput.ProjectID,
		NodeType:    graph.NodeOperation,
		ExternalKey: operationExternalKey(routeInput.RouteKey, operationInput.Sequence),
		Title:       operationTitle(operationInput),
		Status:      operationInput.Status,
		CreatedBy:   routeInput.CreatedBy,
		Properties:  operationProperties(operationInput),
	})
	if err != nil {
		return nil, nil, nil, err
	}
	edges := []*graph.Edge{}
	edge, err := createEdgeTx(ctx, tx, graph.CreateEdgeInput{
		ProjectID:  routeInput.ProjectID,
		EdgeType:   graph.EdgeHasOperation,
		SrcNodeID:  routeNodeID,
		DstNodeID:  operation.ID,
		Confidence: 1,
		CreatedBy:  routeInput.CreatedBy,
		Properties: map[string]any{"sequence": operationInput.Sequence},
	})
	if err != nil {
		return nil, nil, nil, err
	}
	edges = append(edges, edge)
	if targets.featureNodeID != "" {
		edge, err := createEdgeTx(ctx, tx, referenceEdge(routeInput.ProjectID, operation.ID, targets.featureNodeID, routeInput.CreatedBy, "operation_feature"))
		if err != nil {
			return nil, nil, nil, err
		}
		edges = append(edges, edge)
	}
	if targets.workInstructionNodeID != "" {
		edge, err := createEdgeTx(ctx, tx, referenceEdge(routeInput.ProjectID, operation.ID, targets.workInstructionNodeID, routeInput.CreatedBy, "work_instruction"))
		if err != nil {
			return nil, nil, nil, err
		}
		edges = append(edges, edge)
	}

	var inspectionPlan *graph.Node
	if strings.TrimSpace(operationInput.InspectionMethod) != "" {
		inspectionPlan, err = createNodeTx(ctx, tx, graph.CreateNodeInput{
			ProjectID:   routeInput.ProjectID,
			NodeType:    graph.NodeInspectionPlan,
			ExternalKey: inspectionPlanExternalKey(routeInput.RouteKey, operationInput.Sequence),
			Title:       "Inspect " + operationTitle(operationInput),
			Status:      "draft",
			CreatedBy:   routeInput.CreatedBy,
			Properties:  inspectionPlanProperties(routeInput, operationInput),
		})
		if err != nil {
			return nil, nil, nil, err
		}
		edge, err := createEdgeTx(ctx, tx, graph.CreateEdgeInput{
			ProjectID:  routeInput.ProjectID,
			EdgeType:   graph.EdgeInspectedBy,
			SrcNodeID:  operation.ID,
			DstNodeID:  inspectionPlan.ID,
			Confidence: 1,
			CreatedBy:  routeInput.CreatedBy,
			Properties: map[string]any{"inspection_method": operationInput.InspectionMethod},
		})
		if err != nil {
			return nil, nil, nil, err
		}
		edges = append(edges, edge)
		if targets.featureNodeID != "" {
			edge, err := createEdgeTx(ctx, tx, graph.CreateEdgeInput{
				ProjectID:  routeInput.ProjectID,
				EdgeType:   graph.EdgeInspectedBy,
				SrcNodeID:  targets.featureNodeID,
				DstNodeID:  inspectionPlan.ID,
				Confidence: 1,
				CreatedBy:  routeInput.CreatedBy,
				Properties: map[string]any{"inspection_method": operationInput.InspectionMethod},
			})
			if err != nil {
				return nil, nil, nil, err
			}
			edges = append(edges, edge)
		}
	}
	return operation, inspectionPlan, edges, nil
}

type manufacturingOperationTargets struct {
	featureNodeID         string
	workInstructionNodeID string
}

func normalizeManufacturingRouteInput(input graph.CreateManufacturingRouteInput) graph.CreateManufacturingRouteInput {
	input.ProjectID = strings.TrimSpace(input.ProjectID)
	input.PartNodeID = strings.TrimSpace(input.PartNodeID)
	input.RouteKey = strings.TrimSpace(input.RouteKey)
	input.Title = strings.TrimSpace(input.Title)
	input.Description = strings.TrimSpace(input.Description)
	input.CreatedBy = strings.TrimSpace(input.CreatedBy)
	if strings.TrimSpace(input.Status) == "" {
		input.Status = "draft"
	} else {
		input.Status = strings.TrimSpace(input.Status)
	}
	input.Operations = append([]graph.CreateRouteOperationInput{}, input.Operations...)
	sort.SliceStable(input.Operations, func(i, j int) bool {
		return input.Operations[i].Sequence < input.Operations[j].Sequence
	})
	for index := range input.Operations {
		operation := &input.Operations[index]
		operation.OperationType = strings.ToLower(strings.TrimSpace(operation.OperationType))
		operation.Title = strings.TrimSpace(operation.Title)
		if strings.TrimSpace(operation.Status) == "" {
			operation.Status = "draft"
		} else {
			operation.Status = strings.TrimSpace(operation.Status)
		}
		operation.Machine = strings.TrimSpace(operation.Machine)
		operation.Tool = strings.TrimSpace(operation.Tool)
		operation.Fixture = strings.TrimSpace(operation.Fixture)
		operation.Setup = strings.TrimSpace(operation.Setup)
		operation.Material = strings.TrimSpace(operation.Material)
		operation.TargetTolerance = strings.TrimSpace(operation.TargetTolerance)
		operation.InspectionMethod = strings.TrimSpace(operation.InspectionMethod)
		operation.FeatureNodeID = strings.TrimSpace(operation.FeatureNodeID)
		operation.WorkInstructionNodeID = strings.TrimSpace(operation.WorkInstructionNodeID)
	}
	return input
}

func routeProperties(input graph.CreateManufacturingRouteInput) map[string]any {
	return map[string]any{
		"route_key":    input.RouteKey,
		"part_node_id": input.PartNodeID,
		"description":  input.Description,
		"source":       "manufacturing_route_api",
	}
}

func operationProperties(operation graph.CreateRouteOperationInput) map[string]any {
	return map[string]any{
		"sequence":                 operation.Sequence,
		"operation_type":           operation.OperationType,
		"machine":                  operation.Machine,
		"tool":                     operation.Tool,
		"fixture":                  operation.Fixture,
		"setup":                    operation.Setup,
		"material":                 operation.Material,
		"target_tolerance":         operation.TargetTolerance,
		"cycle_time_min":           operation.CycleTimeMin,
		"inspection_method":        operation.InspectionMethod,
		"feature_node_id":          operation.FeatureNodeID,
		"process_capability_cp":    operation.ProcessCapabilityCp,
		"process_capability_cpk":   operation.ProcessCapabilityCpk,
		"expected_scrap_rate":      operation.ExpectedScrapRate,
		"work_instruction_node_id": operation.WorkInstructionNodeID,
	}
}

func inspectionPlanProperties(routeInput graph.CreateManufacturingRouteInput, operation graph.CreateRouteOperationInput) map[string]any {
	return map[string]any{
		"route_key":          routeInput.RouteKey,
		"part_node_id":       routeInput.PartNodeID,
		"operation_sequence": operation.Sequence,
		"operation_type":     operation.OperationType,
		"inspection_method":  operation.InspectionMethod,
		"target_tolerance":   operation.TargetTolerance,
		"feature_node_id":    operation.FeatureNodeID,
	}
}

func operationTitle(operation graph.CreateRouteOperationInput) string {
	if operation.Title != "" {
		return operation.Title
	}
	return fmt.Sprintf("Operation %03d %s", operation.Sequence, strings.ReplaceAll(operation.OperationType, "_", " "))
}

func operationExternalKey(routeKey string, sequence int) string {
	return fmt.Sprintf("%s-OP-%03d", routeKey, sequence)
}

func inspectionPlanExternalKey(routeKey string, sequence int) string {
	return fmt.Sprintf("%s-INSP-%03d", routeKey, sequence)
}

func referenceEdge(projectID string, srcNodeID string, dstNodeID string, createdBy string, relation string) graph.CreateEdgeInput {
	return graph.CreateEdgeInput{
		ProjectID:  projectID,
		EdgeType:   graph.EdgeReferences,
		SrcNodeID:  srcNodeID,
		DstNodeID:  dstNodeID,
		Confidence: 1,
		CreatedBy:  createdBy,
		Properties: map[string]any{"relation": relation},
	}
}

func validateManufacturingPart(node *graph.Node) error {
	if node == nil {
		return NotFoundError{Resource: "part node", ID: ""}
	}
	if node.NodeType != graph.NodePart && node.NodeType != graph.NodePartRevision {
		return fmt.Errorf("part_node_id must reference a part or part_revision node")
	}
	return nil
}

func validateManufacturingFeature(node *graph.Node) error {
	if node == nil {
		return NotFoundError{Resource: "feature node", ID: ""}
	}
	if node.NodeType != graph.NodeFeature {
		return fmt.Errorf("feature_node_id must reference a feature node")
	}
	return nil
}

func validateWorkInstructionNode(node *graph.Node) error {
	if node == nil {
		return NotFoundError{Resource: "work instruction node", ID: ""}
	}
	if node.NodeType != graph.NodeArtifact {
		return fmt.Errorf("work_instruction_node_id must reference an artifact node")
	}
	return nil
}

func getNodeTx(ctx context.Context, tx *sql.Tx, projectID string, nodeID string) (*graph.Node, error) {
	node, err := scanNode(tx.QueryRowContext(ctx, nodeSelectSQL+`
		WHERE n.project_id = $1 AND n.id = $2 AND n.archived_at IS NULL
	`, projectID, nodeID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, NotFoundError{Resource: "node", ID: nodeID}
	}
	return node, err
}
