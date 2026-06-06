package graph

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
)

const (
	GraphExportSchemaVersion      = "openedt.graph_export.v1"
	ArtifactManifestSchemaVersion = "openedt.artifact_manifest.v1"
	BaselineManifestSchemaVersion = "openedt.baseline_manifest.v1"
)

func BuildProjectGraphExport(projectID string, nodes []*Node, edges []*Edge, format string) (*ExportDocument, error) {
	switch normalizeExportFormat(format, "jsonl") {
	case "jsonl":
		return buildProjectGraphJSONL(projectID, nodes, edges)
	case "nodes_csv":
		return buildNodesCSV(projectID, nodes)
	case "edges_csv":
		return buildEdgesCSV(projectID, edges)
	default:
		return nil, fmt.Errorf("unsupported graph export format %q", format)
	}
}

func BuildTraceabilityExport(projectID string, nodes []*Node, edges []*Edge, format string) (*ExportDocument, error) {
	coverage := BuildRequirementCoverage(projectID, nodes, edges)
	quality := BuildQualitySummary(projectID, nodes, edges)
	switch normalizeExportFormat(format, "csv") {
	case "csv":
		return buildTraceabilityCSV(projectID, coverage, quality)
	case "markdown", "md":
		return buildTraceabilityMarkdown(projectID, coverage, quality)
	default:
		return nil, fmt.Errorf("unsupported traceability export format %q", format)
	}
}

func BuildImpactExport(projectID string, impact *ImpactResponse, format string) (*ExportDocument, error) {
	if impact == nil {
		return nil, fmt.Errorf("impact response is required")
	}
	switch normalizeExportFormat(format, "markdown") {
	case "markdown", "md":
		return buildImpactMarkdown(projectID, impact)
	case "json":
		body, err := json.MarshalIndent(impact, "", "  ")
		if err != nil {
			return nil, err
		}
		body = append(body, '\n')
		return &ExportDocument{
			FileName:    exportFileName(projectID, "impact", "json"),
			ContentType: "application/json",
			Body:        body,
		}, nil
	default:
		return nil, fmt.Errorf("unsupported impact export format %q", format)
	}
}

func BuildArtifactManifestExport(projectID string, artifacts []*Artifact, artifactLinks []*ArtifactLink, format string) (*ExportDocument, error) {
	if normalizeExportFormat(format, "json") != "json" {
		return nil, fmt.Errorf("unsupported artifact manifest export format %q", format)
	}
	manifest := ArtifactManifestExport{
		SchemaVersion: ArtifactManifestSchemaVersion,
		ProjectID:     projectID,
		Artifacts:     sortedExportArtifacts(artifacts),
		ArtifactBlobs: sortedExportArtifactBlobs(artifacts),
		ArtifactLinks: sortedExportArtifactLinks(artifactLinks),
	}
	body, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return nil, err
	}
	body = append(body, '\n')
	return &ExportDocument{
		FileName:    exportFileName(projectID, "artifact-manifest", "json"),
		ContentType: "application/json",
		Body:        body,
	}, nil
}

func BuildBaselineManifestExport(projectID string, baselines []*Baseline, format string) (*ExportDocument, error) {
	if normalizeExportFormat(format, "json") != "json" {
		return nil, fmt.Errorf("unsupported baseline manifest export format %q", format)
	}
	sortedBaselines := sortedExportBaselines(baselines)
	manifest := BaselineManifestExport{
		SchemaVersion:      BaselineManifestSchemaVersion,
		ProjectID:          projectID,
		Baselines:          sortedBaselines,
		BaselineItems:      flattenedBaselineItems(sortedBaselines),
		BaselineSignatures: flattenedBaselineSignatures(sortedBaselines),
	}
	body, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return nil, err
	}
	body = append(body, '\n')
	return &ExportDocument{
		FileName:    exportFileName(projectID, "baseline-manifest", "json"),
		ContentType: "application/json",
		Body:        body,
	}, nil
}

func buildProjectGraphJSONL(projectID string, nodes []*Node, edges []*Edge) (*ExportDocument, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	for _, node := range sortedExportNodes(nodes) {
		if err := encoder.Encode(map[string]any{
			"schema_version": GraphExportSchemaVersion,
			"project_id":     projectID,
			"record_type":    "node",
			"node":           node,
		}); err != nil {
			return nil, err
		}
	}
	for _, edge := range sortedExportEdges(edges) {
		if err := encoder.Encode(map[string]any{
			"schema_version": GraphExportSchemaVersion,
			"project_id":     projectID,
			"record_type":    "edge",
			"edge":           edge,
		}); err != nil {
			return nil, err
		}
	}
	return &ExportDocument{
		FileName:    exportFileName(projectID, "graph", "jsonl"),
		ContentType: "application/x-ndjson",
		Body:        buffer.Bytes(),
	}, nil
}

func buildNodesCSV(projectID string, nodes []*Node) (*ExportDocument, error) {
	var buffer bytes.Buffer
	writer := csv.NewWriter(&buffer)
	if err := writer.Write([]string{"id", "project_id", "node_type", "external_key", "title", "status", "revision_id", "revision_number", "created_at"}); err != nil {
		return nil, err
	}
	for _, node := range sortedExportNodes(nodes) {
		if err := writer.Write([]string{
			node.ID,
			node.ProjectID,
			node.NodeType,
			node.ExternalKey,
			node.CurrentRevision.Title,
			node.CurrentRevision.Status,
			node.CurrentRevision.ID,
			fmt.Sprint(node.CurrentRevision.RevisionNumber),
			formatExportTime(node.CreatedAt),
		}); err != nil {
			return nil, err
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return nil, err
	}
	return &ExportDocument{
		FileName:    exportFileName(projectID, "nodes", "csv"),
		ContentType: "text/csv; charset=utf-8",
		Body:        buffer.Bytes(),
	}, nil
}

func buildEdgesCSV(projectID string, edges []*Edge) (*ExportDocument, error) {
	var buffer bytes.Buffer
	writer := csv.NewWriter(&buffer)
	if err := writer.Write([]string{"id", "project_id", "edge_type", "src_node_id", "dst_node_id", "rationale", "confidence", "created_at"}); err != nil {
		return nil, err
	}
	for _, edge := range sortedExportEdges(edges) {
		if err := writer.Write([]string{
			edge.ID,
			edge.ProjectID,
			edge.EdgeType,
			edge.SrcNodeID,
			edge.DstNodeID,
			edge.CurrentRevision.Rationale,
			fmt.Sprintf("%.3f", edge.CurrentRevision.Confidence),
			formatExportTime(edge.CreatedAt),
		}); err != nil {
			return nil, err
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return nil, err
	}
	return &ExportDocument{
		FileName:    exportFileName(projectID, "edges", "csv"),
		ContentType: "text/csv; charset=utf-8",
		Body:        buffer.Bytes(),
	}, nil
}

func buildTraceabilityCSV(projectID string, coverage RequirementCoverageReport, quality QualitySummaryReport) (*ExportDocument, error) {
	var buffer bytes.Buffer
	writer := csv.NewWriter(&buffer)
	if err := writer.Write(traceabilityExportColumns()); err != nil {
		return nil, err
	}
	failedByRequirement := failedRequirementMap(quality.RequirementsWithFailedInspections)
	for _, requirement := range coverage.Requirements {
		failed := failedByRequirement[requirement.RequirementID]
		if err := writer.Write([]string{
			requirementIdentifier(requirement),
			requirement.Title,
			requirement.Status,
			joinCoverageLinks(requirement.AllocatedTo, ""),
			joinCoverageLinks(requirement.VerifiedBy, ""),
			joinCoverageLinks(requirement.Evidence, ""),
			joinCoverageLinks(requirement.VerifiedBy, NodeInspectionPlan),
			joinCoverageLinks(requirement.Evidence, NodeInspectionResult),
			requirement.Coverage,
			joinQualityLinks(failed.OpenNonconformities),
		}); err != nil {
			return nil, err
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return nil, err
	}
	return &ExportDocument{
		FileName:    exportFileName(projectID, "traceability", "csv"),
		ContentType: "text/csv; charset=utf-8",
		Body:        buffer.Bytes(),
	}, nil
}

func buildTraceabilityMarkdown(projectID string, coverage RequirementCoverageReport, quality QualitySummaryReport) (*ExportDocument, error) {
	var buffer strings.Builder
	failedByRequirement := failedRequirementMap(quality.RequirementsWithFailedInspections)
	buffer.WriteString("# Requirement Traceability Matrix\n\n")
	buffer.WriteString("| Requirement | Status | Allocated Design Items | Verification Methods | Evidence Items | Inspection Plans | Latest Results | Coverage | Open Nonconformities |\n")
	buffer.WriteString("| --- | --- | --- | --- | --- | --- | --- | --- | --- |\n")
	for _, requirement := range coverage.Requirements {
		failed := failedByRequirement[requirement.RequirementID]
		row := []string{
			requirementIdentifier(requirement),
			requirement.Status,
			joinCoverageLinks(requirement.AllocatedTo, ""),
			joinCoverageLinks(requirement.VerifiedBy, ""),
			joinCoverageLinks(requirement.Evidence, ""),
			joinCoverageLinks(requirement.VerifiedBy, NodeInspectionPlan),
			joinCoverageLinks(requirement.Evidence, NodeInspectionResult),
			requirement.Coverage,
			joinQualityLinks(failed.OpenNonconformities),
		}
		buffer.WriteString("| " + strings.Join(escapeMarkdownCells(row), " | ") + " |\n")
	}
	return &ExportDocument{
		FileName:    exportFileName(projectID, "traceability", "md"),
		ContentType: "text/markdown; charset=utf-8",
		Body:        []byte(buffer.String()),
	}, nil
}

func buildImpactMarkdown(projectID string, impact *ImpactResponse) (*ExportDocument, error) {
	var buffer strings.Builder
	buffer.WriteString("# Change Impact Report\n\n")
	buffer.WriteString("## Change Source\n")
	if impact.StartNode != nil {
		buffer.WriteString("- Node: " + nodeExportLabel(impact.StartNode.ExternalKey, impact.StartNode.CurrentRevision.Title, impact.StartNode.ID) + "\n")
		buffer.WriteString("- Type: " + impact.StartNode.NodeType + "\n")
		buffer.WriteString("- Status: " + impact.StartNode.CurrentRevision.Status + "\n")
	}
	buffer.WriteString("\n## Impact Summary\n")
	for _, key := range sortedSummaryKeys(impact.Summary) {
		buffer.WriteString("- " + key + ": " + fmt.Sprint(impact.Summary[key]) + "\n")
	}
	buffer.WriteString("\n## Impact Items\n")
	buffer.WriteString("| Score | Depth | Type | Title | Status | Reason |\n")
	buffer.WriteString("| ---: | ---: | --- | --- | --- | --- |\n")
	for _, item := range impact.Impacts {
		row := []string{
			fmt.Sprint(item.ImpactScore),
			fmt.Sprint(item.Depth),
			item.NodeType,
			item.Title,
			item.Status,
			item.Reason,
		}
		buffer.WriteString("| " + strings.Join(escapeMarkdownCells(row), " | ") + " |\n")
	}
	return &ExportDocument{
		FileName:    exportFileName(projectID, "impact", "md"),
		ContentType: "text/markdown; charset=utf-8",
		Body:        []byte(buffer.String()),
	}, nil
}

func traceabilityExportColumns() []string {
	return []string{
		"requirement_id",
		"requirement_title",
		"requirement_status",
		"allocated_design_items",
		"verification_methods",
		"evidence_items",
		"inspection_plans",
		"latest_results",
		"coverage_status",
		"open_nonconformities",
	}
}

func failedRequirementMap(requirements []FailedRequirement) map[string]FailedRequirement {
	out := map[string]FailedRequirement{}
	for _, requirement := range requirements {
		out[requirement.RequirementID] = requirement
	}
	return out
}

func requirementIdentifier(requirement RequirementCoverage) string {
	if requirement.ExternalKey != "" {
		return requirement.ExternalKey
	}
	return requirement.RequirementID
}

func joinCoverageLinks(links []CoverageLink, nodeType string) string {
	labels := []string{}
	for _, link := range links {
		if nodeType != "" && link.NodeType != nodeType {
			continue
		}
		labels = append(labels, nodeExportLabel("", link.Title, link.NodeID))
	}
	sort.Strings(labels)
	return strings.Join(labels, "; ")
}

func joinQualityLinks(links []QualityLinkedNode) string {
	labels := []string{}
	for _, link := range links {
		labels = append(labels, nodeExportLabel(link.ExternalKey, link.Title, link.NodeID))
	}
	sort.Strings(labels)
	return strings.Join(labels, "; ")
}

func nodeExportLabel(externalKey string, title string, fallbackID string) string {
	switch {
	case externalKey != "" && title != "":
		return externalKey + " " + title
	case externalKey != "":
		return externalKey
	case title != "":
		return title
	default:
		return fallbackID
	}
}

func escapeMarkdownCells(cells []string) []string {
	out := make([]string, 0, len(cells))
	for _, cell := range cells {
		cleaned := strings.ReplaceAll(cell, "|", "\\|")
		cleaned = strings.ReplaceAll(cleaned, "\r", " ")
		cleaned = strings.ReplaceAll(cleaned, "\n", " ")
		if strings.TrimSpace(cleaned) == "" {
			cleaned = "-"
		}
		out = append(out, cleaned)
	}
	return out
}

func sortedExportNodes(nodes []*Node) []*Node {
	out := make([]*Node, 0, len(nodes))
	for _, node := range nodes {
		if node != nil {
			out = append(out, node)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		left := nodeExportLabel(out[i].ExternalKey, out[i].CurrentRevision.Title, out[i].ID)
		right := nodeExportLabel(out[j].ExternalKey, out[j].CurrentRevision.Title, out[j].ID)
		if left == right {
			return out[i].ID < out[j].ID
		}
		return left < right
	})
	return out
}

func sortedExportEdges(edges []*Edge) []*Edge {
	out := make([]*Edge, 0, len(edges))
	for _, edge := range edges {
		if edge != nil {
			out = append(out, edge)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].EdgeType == out[j].EdgeType {
			return out[i].ID < out[j].ID
		}
		return out[i].EdgeType < out[j].EdgeType
	})
	return out
}

func sortedExportArtifacts(artifacts []*Artifact) []*Artifact {
	out := make([]*Artifact, 0, len(artifacts))
	for _, artifact := range artifacts {
		if artifact != nil {
			out = append(out, artifact)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].FileName == out[j].FileName {
			return out[i].ID < out[j].ID
		}
		return out[i].FileName < out[j].FileName
	})
	return out
}

func sortedExportArtifactBlobs(artifacts []*Artifact) []*ArtifactBlob {
	byID := map[string]*ArtifactBlob{}
	for _, artifact := range artifacts {
		if artifact == nil || artifact.Blob == nil {
			continue
		}
		byID[artifact.Blob.ID] = artifact.Blob
	}
	out := make([]*ArtifactBlob, 0, len(byID))
	for _, blob := range byID {
		out = append(out, blob)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].SHA256 == out[j].SHA256 {
			return out[i].ID < out[j].ID
		}
		return out[i].SHA256 < out[j].SHA256
	})
	return out
}

func sortedExportArtifactLinks(links []*ArtifactLink) []*ArtifactLink {
	out := make([]*ArtifactLink, 0, len(links))
	for _, link := range links {
		if link != nil {
			out = append(out, link)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].ArtifactID == out[j].ArtifactID {
			if out[i].NodeID == out[j].NodeID {
				if out[i].LinkType == out[j].LinkType {
					return out[i].ID < out[j].ID
				}
				return out[i].LinkType < out[j].LinkType
			}
			return out[i].NodeID < out[j].NodeID
		}
		return out[i].ArtifactID < out[j].ArtifactID
	})
	return out
}

func sortedExportBaselines(baselines []*Baseline) []*Baseline {
	out := make([]*Baseline, 0, len(baselines))
	for _, baseline := range baselines {
		if baseline == nil {
			continue
		}
		copy := *baseline
		copy.Items = append([]BaselineItem{}, baseline.Items...)
		copy.Signatures = append([]BaselineSignature{}, baseline.Signatures...)
		sort.SliceStable(copy.Items, func(i, j int) bool {
			if copy.Items[i].ItemType == copy.Items[j].ItemType {
				return copy.Items[i].ItemID < copy.Items[j].ItemID
			}
			return copy.Items[i].ItemType < copy.Items[j].ItemType
		})
		sort.SliceStable(copy.Signatures, func(i, j int) bool {
			if copy.Signatures[i].SignedAt.Equal(copy.Signatures[j].SignedAt) {
				return copy.Signatures[i].ID < copy.Signatures[j].ID
			}
			return copy.Signatures[i].SignedAt.Before(copy.Signatures[j].SignedAt)
		})
		out = append(out, &copy)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID < out[j].ID
		}
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out
}

func flattenedBaselineItems(baselines []*Baseline) []BaselineItem {
	items := []BaselineItem{}
	for _, baseline := range baselines {
		if baseline == nil {
			continue
		}
		items = append(items, baseline.Items...)
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].BaselineID != items[j].BaselineID {
			return items[i].BaselineID < items[j].BaselineID
		}
		if items[i].ItemType != items[j].ItemType {
			return items[i].ItemType < items[j].ItemType
		}
		return items[i].ItemID < items[j].ItemID
	})
	return items
}

func flattenedBaselineSignatures(baselines []*Baseline) []BaselineSignature {
	signatures := []BaselineSignature{}
	for _, baseline := range baselines {
		if baseline == nil {
			continue
		}
		signatures = append(signatures, baseline.Signatures...)
	}
	sort.SliceStable(signatures, func(i, j int) bool {
		if signatures[i].BaselineID != signatures[j].BaselineID {
			return signatures[i].BaselineID < signatures[j].BaselineID
		}
		if signatures[i].SignedAt.Equal(signatures[j].SignedAt) {
			return signatures[i].ID < signatures[j].ID
		}
		return signatures[i].SignedAt.Before(signatures[j].SignedAt)
	})
	return signatures
}

func sortedSummaryKeys(summary map[string]int) []string {
	keys := make([]string, 0, len(summary))
	for key := range summary {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func exportFileName(projectID string, name string, ext string) string {
	prefix := "project"
	if projectID != "" {
		prefix = projectID
	}
	return prefix + "-" + name + "." + ext
}

func normalizeExportFormat(format string, fallback string) string {
	normalized := strings.ToLower(strings.TrimSpace(format))
	if normalized == "" {
		return fallback
	}
	return normalized
}

func formatExportTime(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.UTC().Format(time.RFC3339)
}
