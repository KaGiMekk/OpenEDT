package manifest

import "time"

const (
	ImportStatusPreviewReady = "preview_ready"
	ImportStatusCommitted    = "committed"

	ImportActionCreate        = "create"
	ImportActionMatchExisting = "match_existing"
)

type ImportPreview struct {
	ID              string           `json:"id"`
	ProjectID       string           `json:"project_id"`
	Status          string           `json:"status"`
	Parser          ParserInfo       `json:"parser"`
	SourceArtifacts []SourceArtifact `json:"source_artifacts"`
	Nodes           []NodePreview    `json:"nodes"`
	Edges           []EdgePreview    `json:"edges"`
	Warnings        []Warning        `json:"warnings,omitempty"`
	Summary         map[string]int   `json:"summary"`
	CreatedAt       time.Time        `json:"created_at"`
	CommittedAt     *time.Time       `json:"committed_at,omitempty"`
}

type NodePreview struct {
	ExternalKey    string         `json:"external_key"`
	NodeType       string         `json:"node_type"`
	Title          string         `json:"title"`
	Status         string         `json:"status"`
	Action         string         `json:"action"`
	ExistingNodeID string         `json:"existing_node_id,omitempty"`
	Properties     map[string]any `json:"properties,omitempty"`
}

type EdgePreview struct {
	EdgeType       string         `json:"edge_type"`
	SrcExternalKey string         `json:"src_external_key"`
	DstExternalKey string         `json:"dst_external_key"`
	SrcNodeID      string         `json:"src_node_id,omitempty"`
	DstNodeID      string         `json:"dst_node_id,omitempty"`
	Action         string         `json:"action"`
	Rationale      string         `json:"rationale,omitempty"`
	Confidence     float64        `json:"confidence"`
	Properties     map[string]any `json:"properties,omitempty"`
}

type ImportCommitResponse struct {
	Preview      *ImportPreview `json:"preview"`
	CreatedNodes int            `json:"created_nodes"`
	MatchedNodes int            `json:"matched_nodes"`
	CreatedEdges int            `json:"created_edges"`
}

func BuildPreview(id string, projectID string, imported ImportManifest, existingNodes map[string]string, createdAt time.Time) ImportPreview {
	preview := ImportPreview{
		ID:              id,
		ProjectID:       projectID,
		Status:          ImportStatusPreviewReady,
		Parser:          imported.Parser,
		SourceArtifacts: append([]SourceArtifact{}, imported.SourceArtifacts...),
		Nodes:           make([]NodePreview, 0, len(imported.Nodes)),
		Edges:           make([]EdgePreview, 0, len(imported.Edges)),
		Warnings:        append([]Warning{}, imported.Warnings...),
		Summary: map[string]int{
			"nodes_to_create": 0,
			"nodes_to_match":  0,
			"edges_to_create": 0,
			"warnings":        len(imported.Warnings),
		},
		CreatedAt: createdAt,
	}
	for _, node := range imported.Nodes {
		status := node.Status
		if status == "" {
			status = "draft"
		}
		nodePreview := NodePreview{
			ExternalKey: node.ExternalKey,
			NodeType:    node.NodeType,
			Title:       node.Title,
			Status:      status,
			Action:      ImportActionCreate,
			Properties:  node.Properties,
		}
		if existingID := existingNodes[node.ExternalKey]; existingID != "" {
			nodePreview.Action = ImportActionMatchExisting
			nodePreview.ExistingNodeID = existingID
			preview.Summary["nodes_to_match"]++
		} else {
			preview.Summary["nodes_to_create"]++
		}
		preview.Nodes = append(preview.Nodes, nodePreview)
	}
	for _, edge := range imported.Edges {
		confidence := edge.Confidence
		if confidence == 0 {
			confidence = 1
		}
		edgePreview := EdgePreview{
			EdgeType:       edge.EdgeType,
			SrcExternalKey: edge.SrcExternalKey,
			DstExternalKey: edge.DstExternalKey,
			SrcNodeID:      existingNodes[edge.SrcExternalKey],
			DstNodeID:      existingNodes[edge.DstExternalKey],
			Action:         ImportActionCreate,
			Rationale:      edge.Rationale,
			Confidence:     confidence,
			Properties:     edge.Properties,
		}
		preview.Edges = append(preview.Edges, edgePreview)
		preview.Summary["edges_to_create"]++
	}
	return preview
}
