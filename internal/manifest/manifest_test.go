package manifest

import (
	"strings"
	"testing"
)

func TestDecodeValidManifest(t *testing.T) {
	body := `{
		"schema_version": "openedt.import_manifest.v1",
		"parser": {"name": "csv_bom", "version": "0.1.0"},
		"source_artifacts": [{"file_name": "bom.csv"}],
		"nodes": [
			{"external_key": "ASM-001", "node_type": "assembly", "title": "Assembly"},
			{"external_key": "PRT-001", "node_type": "part_revision", "title": "Part"}
		],
		"edges": [
			{"edge_type": "CONTAINS", "src_external_key": "ASM-001", "dst_external_key": "PRT-001", "confidence": 0.9}
		]
	}`
	manifest, err := Decode(strings.NewReader(body))
	if err != nil {
		t.Fatalf("Decode returned error: %v", err)
	}
	if manifest.Parser.Name != "csv_bom" {
		t.Fatalf("parser name = %q", manifest.Parser.Name)
	}
}

func TestValidateRejectsUnknownEdgeReference(t *testing.T) {
	err := Validate(ImportManifest{
		SchemaVersion: SchemaVersion,
		Parser:        ParserInfo{Name: "test", Version: "0.1.0"},
		Nodes: []Node{
			{ExternalKey: "REQ-001", NodeType: "requirement", Title: "Requirement"},
		},
		Edges: []Edge{
			{EdgeType: "VERIFIED_BY", SrcExternalKey: "REQ-001", DstExternalKey: "MISSING"},
		},
	})
	if err == nil {
		t.Fatal("expected validation error")
	}
}
