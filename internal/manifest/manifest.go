package manifest

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

const SchemaVersion = "openedt.import_manifest.v1"

type ImportManifest struct {
	SchemaVersion   string            `json:"schema_version"`
	Parser          ParserInfo        `json:"parser"`
	SourceArtifacts []SourceArtifact  `json:"source_artifacts"`
	Units           map[string]string `json:"units,omitempty"`
	Nodes           []Node            `json:"nodes"`
	Edges           []Edge            `json:"edges"`
	Warnings        []Warning         `json:"warnings,omitempty"`
}

type ParserInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type SourceArtifact struct {
	ArtifactID string `json:"artifact_id,omitempty"`
	SHA256     string `json:"sha256,omitempty"`
	FileName   string `json:"file_name,omitempty"`
}

type Node struct {
	ExternalKey string         `json:"external_key"`
	NodeType    string         `json:"node_type"`
	Title       string         `json:"title"`
	Status      string         `json:"status,omitempty"`
	Properties  map[string]any `json:"properties,omitempty"`
}

type Edge struct {
	EdgeType       string         `json:"edge_type"`
	SrcExternalKey string         `json:"src_external_key"`
	DstExternalKey string         `json:"dst_external_key"`
	Properties     map[string]any `json:"properties,omitempty"`
	Rationale      string         `json:"rationale,omitempty"`
	Confidence     float64        `json:"confidence,omitempty"`
}

type Warning struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func Decode(reader io.Reader) (*ImportManifest, error) {
	var manifest ImportManifest
	decoder := json.NewDecoder(reader)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&manifest); err != nil {
		return nil, err
	}
	if err := Validate(manifest); err != nil {
		return nil, err
	}
	return &manifest, nil
}

func Validate(manifest ImportManifest) error {
	if manifest.SchemaVersion != SchemaVersion {
		return fmt.Errorf("schema_version must be %s", SchemaVersion)
	}
	if strings.TrimSpace(manifest.Parser.Name) == "" {
		return errors.New("parser.name is required")
	}
	if strings.TrimSpace(manifest.Parser.Version) == "" {
		return errors.New("parser.version is required")
	}
	keys := map[string]struct{}{}
	for i, node := range manifest.Nodes {
		if strings.TrimSpace(node.ExternalKey) == "" {
			return fmt.Errorf("nodes[%d].external_key is required", i)
		}
		if _, exists := keys[node.ExternalKey]; exists {
			return fmt.Errorf("duplicate node external_key %q", node.ExternalKey)
		}
		keys[node.ExternalKey] = struct{}{}
		if strings.TrimSpace(node.NodeType) == "" {
			return fmt.Errorf("nodes[%d].node_type is required", i)
		}
		if strings.TrimSpace(node.Title) == "" {
			return fmt.Errorf("nodes[%d].title is required", i)
		}
	}
	for i, edge := range manifest.Edges {
		if strings.TrimSpace(edge.EdgeType) == "" {
			return fmt.Errorf("edges[%d].edge_type is required", i)
		}
		if _, exists := keys[edge.SrcExternalKey]; !exists {
			return fmt.Errorf("edges[%d].src_external_key references unknown node %q", i, edge.SrcExternalKey)
		}
		if _, exists := keys[edge.DstExternalKey]; !exists {
			return fmt.Errorf("edges[%d].dst_external_key references unknown node %q", i, edge.DstExternalKey)
		}
		if edge.Confidence < 0 || edge.Confidence > 1 {
			return fmt.Errorf("edges[%d].confidence must be between 0 and 1", i)
		}
	}
	return nil
}
