package store

import (
	"encoding/json"
	"fmt"

	"github.com/openedt/openedt/internal/graph"
	"github.com/openedt/openedt/internal/manifest"
)

func validateImportPlan(projectID string, imported manifest.ImportManifest, existingNodeIDs map[string]string) error {
	if err := manifest.Validate(imported); err != nil {
		return err
	}
	plannedNodeIDs := map[string]string{}
	for externalKey, nodeID := range existingNodeIDs {
		plannedNodeIDs[externalKey] = nodeID
	}
	for index, importedNode := range imported.Nodes {
		status := importedNode.Status
		if status == "" {
			status = "draft"
		}
		if err := graph.ValidateNodeInput(graph.CreateNodeInput{
			ProjectID:   projectID,
			NodeType:    importedNode.NodeType,
			ExternalKey: importedNode.ExternalKey,
			Title:       importedNode.Title,
			Status:      status,
			Properties:  importedNode.Properties,
		}); err != nil {
			return fmt.Errorf("nodes[%d]: %w", index, err)
		}
		if _, err := json.Marshal(importedNode.Properties); err != nil {
			return fmt.Errorf("nodes[%d].properties must be JSON-serializable: %w", index, err)
		}
		if plannedNodeIDs[importedNode.ExternalKey] == "" {
			plannedNodeIDs[importedNode.ExternalKey] = "planned:" + importedNode.ExternalKey
		}
	}
	for index, importedEdge := range imported.Edges {
		confidence := importedEdge.Confidence
		if confidence == 0 {
			confidence = 1
		}
		if err := graph.ValidateEdgeInput(graph.CreateEdgeInput{
			ProjectID:  projectID,
			EdgeType:   importedEdge.EdgeType,
			SrcNodeID:  plannedNodeIDs[importedEdge.SrcExternalKey],
			DstNodeID:  plannedNodeIDs[importedEdge.DstExternalKey],
			Rationale:  importedEdge.Rationale,
			Confidence: confidence,
			Properties: importedEdge.Properties,
		}); err != nil {
			return fmt.Errorf("edges[%d]: %w", index, err)
		}
		if _, err := json.Marshal(importedEdge.Properties); err != nil {
			return fmt.Errorf("edges[%d].properties must be JSON-serializable: %w", index, err)
		}
	}
	return nil
}
