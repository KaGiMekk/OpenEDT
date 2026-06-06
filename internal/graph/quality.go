package graph

import (
	"fmt"
	"sort"
	"strings"
)

const (
	FeatureCoverageUncovered = "uncovered"
	FeatureCoveragePlanned   = "planned"
	FeatureCoverageInspected = "inspected"
	FeatureCoverageFailing   = "failing"
)

func BuildQualitySummary(projectID string, nodes []*Node, edges []*Edge) QualitySummaryReport {
	idx := newQualityIndex(nodes, edges)
	report := QualitySummaryReport{
		ProjectID: projectID,
		Summary: map[string]int{
			"total_inspection_results":             0,
			"passed_inspection_results":            0,
			"failed_inspection_results":            0,
			"pending_inspection_results":           0,
			"features":                             0,
			"features_with_inspection_plans":       0,
			"features_with_inspection_results":     0,
			"open_nonconformities":                 0,
			"requirements_with_failed_inspections": 0,
		},
		FailuresByPartRevision:            []QualityFailureBucket{},
		FailuresByFeature:                 []QualityFailureBucket{},
		FailuresByOperation:               []QualityFailureBucket{},
		FeatureInspectionCoverage:         []FeatureInspectionCoverage{},
		RequirementsWithFailedInspections: []FailedRequirement{},
		OpenNonconformities:               []OpenNonconformity{},
	}

	partBuckets := map[string]*QualityFailureBucket{}
	featureBuckets := map[string]*QualityFailureBucket{}
	operationBuckets := map[string]*QualityFailureBucket{}
	failedRequirements := map[string]*failedRequirementBuilder{}

	for _, result := range sortedQualityNodes(idx.nodesByType[NodeInspectionResult]) {
		status := normalizedStatus(result)
		report.Summary["total_inspection_results"]++
		switch status {
		case "pass", "passed":
			report.Summary["passed_inspection_results"]++
		case "fail", "failed":
			report.Summary["failed_inspection_results"]++
			idx.addFailedInspectionBuckets(partBuckets, featureBuckets, operationBuckets, result)
			idx.addFailedRequirementResults(failedRequirements, result)
		case "pending":
			report.Summary["pending_inspection_results"]++
		}
	}

	for _, feature := range sortedQualityNodes(idx.nodesByType[NodeFeature]) {
		coverage := idx.buildFeatureCoverage(feature)
		report.FeatureInspectionCoverage = append(report.FeatureInspectionCoverage, coverage)
		report.Summary["features"]++
		if coverage.InspectionPlanCount > 0 {
			report.Summary["features_with_inspection_plans"]++
		}
		if coverage.InspectionResultCount > 0 {
			report.Summary["features_with_inspection_results"]++
		}
	}

	for _, nonconformity := range sortedQualityNodes(idx.nodesByType[NodeNonconformity]) {
		if !isOpenNonconformity(nonconformity) {
			continue
		}
		report.OpenNonconformities = append(report.OpenNonconformities, idx.buildOpenNonconformity(nonconformity))
	}
	report.Summary["open_nonconformities"] = len(report.OpenNonconformities)

	report.FailuresByPartRevision = sortedQualityBuckets(partBuckets)
	report.FailuresByFeature = sortedQualityBuckets(featureBuckets)
	report.FailuresByOperation = sortedQualityBuckets(operationBuckets)
	report.RequirementsWithFailedInspections = sortedFailedRequirements(failedRequirements)
	report.Summary["requirements_with_failed_inspections"] = len(report.RequirementsWithFailedInspections)
	return report
}

type qualityIndex struct {
	nodeByID              map[string]*Node
	nodesByType           map[string][]*Node
	outgoing              map[string][]*Edge
	routeParts            map[string]map[string]struct{}
	operationRoutes       map[string]map[string]struct{}
	operationParts        map[string]map[string]struct{}
	operationFeatures     map[string]map[string]struct{}
	operationPlans        map[string]map[string]struct{}
	planFeatures          map[string]map[string]struct{}
	planOperations        map[string]map[string]struct{}
	planParts             map[string]map[string]struct{}
	resultPlans           map[string]map[string]struct{}
	resultFeatures        map[string]map[string]struct{}
	resultOperations      map[string]map[string]struct{}
	resultParts           map[string]map[string]struct{}
	resultNonconformities map[string]map[string]struct{}
	featurePlans          map[string]map[string]struct{}
	featureResults        map[string]map[string]struct{}
	featureParts          map[string]map[string]struct{}
	nodeRequirements      map[string]map[string]struct{}
}

func newQualityIndex(nodes []*Node, edges []*Edge) qualityIndex {
	idx := qualityIndex{
		nodeByID:              map[string]*Node{},
		nodesByType:           map[string][]*Node{},
		outgoing:              map[string][]*Edge{},
		routeParts:            map[string]map[string]struct{}{},
		operationRoutes:       map[string]map[string]struct{}{},
		operationParts:        map[string]map[string]struct{}{},
		operationFeatures:     map[string]map[string]struct{}{},
		operationPlans:        map[string]map[string]struct{}{},
		planFeatures:          map[string]map[string]struct{}{},
		planOperations:        map[string]map[string]struct{}{},
		planParts:             map[string]map[string]struct{}{},
		resultPlans:           map[string]map[string]struct{}{},
		resultFeatures:        map[string]map[string]struct{}{},
		resultOperations:      map[string]map[string]struct{}{},
		resultParts:           map[string]map[string]struct{}{},
		resultNonconformities: map[string]map[string]struct{}{},
		featurePlans:          map[string]map[string]struct{}{},
		featureResults:        map[string]map[string]struct{}{},
		featureParts:          map[string]map[string]struct{}{},
		nodeRequirements:      map[string]map[string]struct{}{},
	}

	for _, node := range nodes {
		if node == nil {
			continue
		}
		idx.nodeByID[node.ID] = node
		idx.nodesByType[node.NodeType] = append(idx.nodesByType[node.NodeType], node)
	}
	for _, node := range nodes {
		if node == nil {
			continue
		}
		idx.addNodePropertyLinks(node)
	}
	for _, edge := range edges {
		if edge == nil {
			continue
		}
		idx.outgoing[edge.SrcNodeID] = append(idx.outgoing[edge.SrcNodeID], edge)
		idx.addEdgeLinks(edge)
		idx.addRequirementLink(edge)
	}
	idx.deriveTransitiveQualityLinks()
	return idx
}

func (idx *qualityIndex) addNodePropertyLinks(node *Node) {
	switch node.NodeType {
	case NodeOperation:
		addKnownNodeID(idx.operationFeatures, node.ID, stringProperty(node.CurrentRevision.Properties, "feature_node_id"), NodeFeature, idx.nodeByID)
	case NodeInspectionPlan:
		addKnownNodeID(idx.planFeatures, node.ID, stringProperty(node.CurrentRevision.Properties, "feature_node_id"), NodeFeature, idx.nodeByID)
		addKnownNodeID(idx.planParts, node.ID, stringProperty(node.CurrentRevision.Properties, "part_node_id"), "", idx.nodeByID)
	case NodeInspectionResult:
		addKnownNodeID(idx.resultPlans, node.ID, stringProperty(node.CurrentRevision.Properties, "inspection_plan_node_id"), NodeInspectionPlan, idx.nodeByID)
		addKnownNodeID(idx.resultFeatures, node.ID, stringProperty(node.CurrentRevision.Properties, "feature_node_id"), NodeFeature, idx.nodeByID)
		addKnownNodeID(idx.resultOperations, node.ID, stringProperty(node.CurrentRevision.Properties, "operation_node_id"), NodeOperation, idx.nodeByID)
	case NodeNonconformity:
		resultID := stringProperty(node.CurrentRevision.Properties, "inspection_result_node_id")
		if resultID != "" {
			addSetValue(idx.resultNonconformities, resultID, node.ID)
		}
	}
}

func (idx *qualityIndex) addEdgeLinks(edge *Edge) {
	src := idx.nodeByID[edge.SrcNodeID]
	dst := idx.nodeByID[edge.DstNodeID]
	if src == nil || dst == nil {
		return
	}
	switch edge.EdgeType {
	case EdgeManufacturedBy:
		if isPartNode(src) && dst.NodeType == NodeManufacturingRoute {
			addSetValue(idx.routeParts, dst.ID, src.ID)
		}
	case EdgeHasOperation:
		if src.NodeType == NodeManufacturingRoute && dst.NodeType == NodeOperation {
			addSetValue(idx.operationRoutes, dst.ID, src.ID)
		}
	case EdgeHasFeature:
		if isPartNode(src) && dst.NodeType == NodeFeature {
			addSetValue(idx.featureParts, dst.ID, src.ID)
		}
	case EdgeInspectedBy:
		switch src.NodeType {
		case NodeFeature:
			addSetValue(idx.planFeatures, dst.ID, src.ID)
			addSetValue(idx.featurePlans, src.ID, dst.ID)
		case NodeOperation:
			addSetValue(idx.planOperations, dst.ID, src.ID)
			addSetValue(idx.operationPlans, src.ID, dst.ID)
		default:
			if isPartNode(src) {
				addSetValue(idx.planParts, dst.ID, src.ID)
			}
		}
	case EdgeResultOf:
		if src.NodeType == NodeInspectionResult && dst.NodeType == NodeInspectionPlan {
			addSetValue(idx.resultPlans, src.ID, dst.ID)
		}
	case EdgeEvidencedBy:
		if dst.NodeType != NodeInspectionResult {
			return
		}
		switch src.NodeType {
		case NodeFeature:
			addSetValue(idx.resultFeatures, dst.ID, src.ID)
		case NodeOperation:
			addSetValue(idx.resultOperations, dst.ID, src.ID)
		default:
			if isPartNode(src) {
				addSetValue(idx.resultParts, dst.ID, src.ID)
			}
		}
	case EdgeReferences:
		relation := stringProperty(edge.CurrentRevision.Properties, "relation")
		if relation == "operation_feature" && src.NodeType == NodeOperation && dst.NodeType == NodeFeature {
			addSetValue(idx.operationFeatures, src.ID, dst.ID)
		}
		if relation == "inspection_result" && src.NodeType == NodeNonconformity && dst.NodeType == NodeInspectionResult {
			addSetValue(idx.resultNonconformities, dst.ID, src.ID)
		}
	}
}

func (idx *qualityIndex) addRequirementLink(edge *Edge) {
	src := idx.nodeByID[edge.SrcNodeID]
	dst := idx.nodeByID[edge.DstNodeID]
	if src == nil || dst == nil {
		return
	}
	switch edge.EdgeType {
	case EdgeAllocatedTo, EdgeSatisfies, EdgeVerifiedBy, EdgeEvidencedBy:
		if src.NodeType == NodeRequirement && dst.NodeType != NodeRequirement {
			addSetValue(idx.nodeRequirements, dst.ID, src.ID)
		}
		if dst.NodeType == NodeRequirement && src.NodeType != NodeRequirement {
			addSetValue(idx.nodeRequirements, src.ID, dst.ID)
		}
	}
}

func (idx *qualityIndex) deriveTransitiveQualityLinks() {
	for operationID, routeIDs := range idx.operationRoutes {
		for routeID := range routeIDs {
			unionSet(idx.operationParts, operationID, idx.routeParts[routeID])
		}
	}
	for operationID, featureIDs := range idx.operationFeatures {
		for featureID := range featureIDs {
			unionSet(idx.featureParts, featureID, idx.operationParts[operationID])
		}
	}
	for planID, operationIDs := range idx.planOperations {
		for operationID := range operationIDs {
			unionSet(idx.planParts, planID, idx.operationParts[operationID])
			unionSet(idx.planFeatures, planID, idx.operationFeatures[operationID])
		}
	}
	for planID, featureIDs := range idx.planFeatures {
		for featureID := range featureIDs {
			addSetValue(idx.featurePlans, featureID, planID)
			unionSet(idx.planParts, planID, idx.featureParts[featureID])
		}
	}
	for resultID, planIDs := range idx.resultPlans {
		for planID := range planIDs {
			unionSet(idx.resultFeatures, resultID, idx.planFeatures[planID])
			unionSet(idx.resultOperations, resultID, idx.planOperations[planID])
			unionSet(idx.resultParts, resultID, idx.planParts[planID])
		}
	}
	for resultID, operationIDs := range idx.resultOperations {
		for operationID := range operationIDs {
			unionSet(idx.resultFeatures, resultID, idx.operationFeatures[operationID])
			unionSet(idx.resultParts, resultID, idx.operationParts[operationID])
		}
	}
	for resultID, featureIDs := range idx.resultFeatures {
		for featureID := range featureIDs {
			addSetValue(idx.featureResults, featureID, resultID)
			unionSet(idx.resultParts, resultID, idx.featureParts[featureID])
		}
	}
}

func (idx *qualityIndex) addFailedInspectionBuckets(partBuckets, featureBuckets, operationBuckets map[string]*QualityFailureBucket, result *Node) {
	partNumber := stringProperty(result.CurrentRevision.Properties, "part_number")
	revision := stringProperty(result.CurrentRevision.Properties, "revision")
	partIDs := idx.resultParts[result.ID]
	if len(partIDs) == 0 {
		incrementSyntheticPartBucket(partBuckets, partNumber, revision)
	} else {
		for partID := range partIDs {
			incrementNodeBucket(partBuckets, idx.nodeByID[partID], partNumber, revision)
		}
	}

	featureIDs := idx.resultFeatures[result.ID]
	if len(featureIDs) == 0 {
		incrementSyntheticFeatureBucket(featureBuckets, stringProperty(result.CurrentRevision.Properties, "feature_id"))
	} else {
		for featureID := range featureIDs {
			incrementNodeBucket(featureBuckets, idx.nodeByID[featureID], "", "")
		}
	}

	for operationID := range idx.resultOperations[result.ID] {
		incrementNodeBucket(operationBuckets, idx.nodeByID[operationID], "", "")
	}
}

func (idx *qualityIndex) addFailedRequirementResults(requirements map[string]*failedRequirementBuilder, result *Node) {
	resultLink := qualityLinkedNode(result)
	for requirementID := range idx.requirementsForResult(result.ID) {
		requirement := idx.nodeByID[requirementID]
		if requirement == nil {
			continue
		}
		builder := requirements[requirementID]
		if builder == nil {
			builder = &failedRequirementBuilder{
				requirement: FailedRequirement{
					RequirementID:       requirement.ID,
					ExternalKey:         requirement.ExternalKey,
					Title:               requirement.CurrentRevision.Title,
					Status:              requirement.CurrentRevision.Status,
					FailedInspections:   []QualityLinkedNode{},
					OpenNonconformities: []QualityLinkedNode{},
				},
				resultSeen:        map[string]struct{}{},
				nonconformitySeen: map[string]struct{}{},
			}
			requirements[requirementID] = builder
		}
		if _, seen := builder.resultSeen[result.ID]; !seen {
			builder.requirement.FailedInspections = append(builder.requirement.FailedInspections, resultLink)
			builder.resultSeen[result.ID] = struct{}{}
		}
		for nonconformityID := range idx.resultNonconformities[result.ID] {
			nonconformity := idx.nodeByID[nonconformityID]
			if nonconformity == nil || !isOpenNonconformity(nonconformity) {
				continue
			}
			if _, seen := builder.nonconformitySeen[nonconformityID]; !seen {
				builder.requirement.OpenNonconformities = append(builder.requirement.OpenNonconformities, qualityLinkedNode(nonconformity))
				builder.nonconformitySeen[nonconformityID] = struct{}{}
			}
		}
	}
}

func (idx *qualityIndex) requirementsForResult(resultID string) map[string]struct{} {
	related := map[string]struct{}{resultID: {}}
	unionInto(related, idx.resultPlans[resultID])
	unionInto(related, idx.resultFeatures[resultID])
	unionInto(related, idx.resultOperations[resultID])
	unionInto(related, idx.resultParts[resultID])
	for operationID := range idx.resultOperations[resultID] {
		unionInto(related, idx.operationFeatures[operationID])
		unionInto(related, idx.operationParts[operationID])
	}
	for featureID := range idx.resultFeatures[resultID] {
		unionInto(related, idx.featureParts[featureID])
	}
	for planID := range idx.resultPlans[resultID] {
		unionInto(related, idx.planFeatures[planID])
		unionInto(related, idx.planOperations[planID])
		unionInto(related, idx.planParts[planID])
	}

	requirements := map[string]struct{}{}
	for nodeID := range related {
		unionInto(requirements, idx.nodeRequirements[nodeID])
	}
	return requirements
}

func (idx *qualityIndex) buildFeatureCoverage(feature *Node) FeatureInspectionCoverage {
	planCount := len(idx.featurePlans[feature.ID])
	resultIDs := idx.featureResults[feature.ID]
	failedCount := 0
	for resultID := range resultIDs {
		if isFailedInspection(idx.nodeByID[resultID]) {
			failedCount++
		}
	}
	coverage := FeatureCoverageUncovered
	switch {
	case failedCount > 0:
		coverage = FeatureCoverageFailing
	case len(resultIDs) > 0:
		coverage = FeatureCoverageInspected
	case planCount > 0:
		coverage = FeatureCoveragePlanned
	}
	return FeatureInspectionCoverage{
		FeatureID:             feature.ID,
		ExternalKey:           feature.ExternalKey,
		Title:                 feature.CurrentRevision.Title,
		Status:                feature.CurrentRevision.Status,
		Coverage:              coverage,
		InspectionPlanCount:   planCount,
		InspectionResultCount: len(resultIDs),
		FailedInspectionCount: failedCount,
	}
}

func (idx *qualityIndex) buildOpenNonconformity(nonconformity *Node) OpenNonconformity {
	record := OpenNonconformity{
		NonconformityID: nonconformity.ID,
		ExternalKey:     nonconformity.ExternalKey,
		Title:           nonconformity.CurrentRevision.Title,
		Status:          nonconformity.CurrentRevision.Status,
		TargetNodes:     []QualityLinkedNode{},
	}
	for _, edge := range idx.outgoing[nonconformity.ID] {
		if edge.EdgeType == EdgeNonconformityAgainst {
			target := idx.nodeByID[edge.DstNodeID]
			if target != nil {
				record.TargetNodes = append(record.TargetNodes, qualityLinkedNode(target))
			}
		}
		if edge.EdgeType == EdgeReferences && stringProperty(edge.CurrentRevision.Properties, "relation") == "inspection_result" {
			result := idx.nodeByID[edge.DstNodeID]
			if result != nil {
				link := qualityLinkedNode(result)
				record.InspectionResult = &link
			}
		}
	}
	if record.InspectionResult == nil {
		resultID := stringProperty(nonconformity.CurrentRevision.Properties, "inspection_result_node_id")
		if result := idx.nodeByID[resultID]; result != nil {
			link := qualityLinkedNode(result)
			record.InspectionResult = &link
		}
	}
	sortQualityLinkedNodes(record.TargetNodes)
	return record
}

type failedRequirementBuilder struct {
	requirement       FailedRequirement
	resultSeen        map[string]struct{}
	nonconformitySeen map[string]struct{}
}

func incrementNodeBucket(buckets map[string]*QualityFailureBucket, node *Node, partNumber string, revision string) {
	if node == nil {
		return
	}
	key := node.NodeType + ":" + node.ID
	bucket := buckets[key]
	if bucket == nil {
		bucket = &QualityFailureBucket{
			Key:         key,
			NodeID:      node.ID,
			NodeType:    node.NodeType,
			ExternalKey: node.ExternalKey,
			Title:       node.CurrentRevision.Title,
			Status:      node.CurrentRevision.Status,
			PartNumber:  partNumber,
			Revision:    revision,
		}
		buckets[key] = bucket
	}
	if bucket.PartNumber == "" {
		bucket.PartNumber = partNumber
	}
	if bucket.Revision == "" {
		bucket.Revision = revision
	}
	bucket.Count++
}

func incrementSyntheticPartBucket(buckets map[string]*QualityFailureBucket, partNumber string, revision string) {
	if partNumber == "" && revision == "" {
		return
	}
	key := "part_revision:" + partNumber + ":" + revision
	bucket := buckets[key]
	if bucket == nil {
		bucket = &QualityFailureBucket{
			Key:        key,
			Title:      partRevisionTitle(partNumber, revision),
			PartNumber: partNumber,
			Revision:   revision,
		}
		buckets[key] = bucket
	}
	bucket.Count++
}

func incrementSyntheticFeatureBucket(buckets map[string]*QualityFailureBucket, featureID string) {
	if featureID == "" {
		return
	}
	key := "feature:" + featureID
	bucket := buckets[key]
	if bucket == nil {
		bucket = &QualityFailureBucket{
			Key:   key,
			Title: featureID,
		}
		buckets[key] = bucket
	}
	bucket.Count++
}

func sortedQualityBuckets(bucketMap map[string]*QualityFailureBucket) []QualityFailureBucket {
	out := make([]QualityFailureBucket, 0, len(bucketMap))
	for _, bucket := range bucketMap {
		out = append(out, *bucket)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		if out[i].Title == out[j].Title {
			return out[i].Key < out[j].Key
		}
		return out[i].Title < out[j].Title
	})
	return out
}

func sortedFailedRequirements(requirements map[string]*failedRequirementBuilder) []FailedRequirement {
	out := make([]FailedRequirement, 0, len(requirements))
	for _, builder := range requirements {
		builder.requirement.FailedInspectionCount = len(builder.requirement.FailedInspections)
		builder.requirement.OpenNonconformityCount = len(builder.requirement.OpenNonconformities)
		sortQualityLinkedNodes(builder.requirement.FailedInspections)
		sortQualityLinkedNodes(builder.requirement.OpenNonconformities)
		out = append(out, builder.requirement)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].FailedInspectionCount != out[j].FailedInspectionCount {
			return out[i].FailedInspectionCount > out[j].FailedInspectionCount
		}
		left := out[i].ExternalKey
		if left == "" {
			left = out[i].Title
		}
		right := out[j].ExternalKey
		if right == "" {
			right = out[j].Title
		}
		if left == right {
			return out[i].RequirementID < out[j].RequirementID
		}
		return left < right
	})
	return out
}

func sortedQualityNodes(nodes []*Node) []*Node {
	out := append([]*Node{}, nodes...)
	sort.SliceStable(out, func(i, j int) bool {
		left := qualityNodeSortKey(out[i])
		right := qualityNodeSortKey(out[j])
		if left == right {
			return out[i].ID < out[j].ID
		}
		return left < right
	})
	return out
}

func qualityNodeSortKey(node *Node) string {
	if node == nil {
		return ""
	}
	if node.ExternalKey != "" {
		return node.ExternalKey
	}
	return node.CurrentRevision.Title
}

func qualityLinkedNode(node *Node) QualityLinkedNode {
	if node == nil {
		return QualityLinkedNode{}
	}
	return QualityLinkedNode{
		NodeID:      node.ID,
		NodeType:    node.NodeType,
		ExternalKey: node.ExternalKey,
		Title:       node.CurrentRevision.Title,
		Status:      node.CurrentRevision.Status,
	}
}

func sortQualityLinkedNodes(nodes []QualityLinkedNode) {
	sort.SliceStable(nodes, func(i, j int) bool {
		if nodes[i].Title == nodes[j].Title {
			return nodes[i].NodeID < nodes[j].NodeID
		}
		return nodes[i].Title < nodes[j].Title
	})
}

func addKnownNodeID(target map[string]map[string]struct{}, key string, nodeID string, nodeType string, nodeByID map[string]*Node) {
	if nodeID == "" {
		return
	}
	node := nodeByID[nodeID]
	if node == nil {
		return
	}
	if nodeType != "" && node.NodeType != nodeType {
		return
	}
	addSetValue(target, key, nodeID)
}

func addSetValue(target map[string]map[string]struct{}, key string, value string) {
	if key == "" || value == "" {
		return
	}
	if target[key] == nil {
		target[key] = map[string]struct{}{}
	}
	target[key][value] = struct{}{}
}

func unionSet(target map[string]map[string]struct{}, key string, values map[string]struct{}) {
	if key == "" {
		return
	}
	for value := range values {
		addSetValue(target, key, value)
	}
}

func unionInto(target map[string]struct{}, values map[string]struct{}) {
	for value := range values {
		target[value] = struct{}{}
	}
}

func stringProperty(properties map[string]any, key string) string {
	if properties == nil {
		return ""
	}
	value, ok := properties[key]
	if !ok || value == nil {
		return ""
	}
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	default:
		return strings.TrimSpace(fmt.Sprint(typed))
	}
}

func normalizedStatus(node *Node) string {
	if node == nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(node.CurrentRevision.Status))
}

func isFailedInspection(node *Node) bool {
	status := normalizedStatus(node)
	return status == "fail" || status == "failed"
}

func isOpenNonconformity(node *Node) bool {
	if node == nil || node.NodeType != NodeNonconformity {
		return false
	}
	switch normalizedStatus(node) {
	case "closed", "resolved", "accepted", "void", "canceled", "cancelled":
		return false
	default:
		return true
	}
}

func isPartNode(node *Node) bool {
	if node == nil {
		return false
	}
	return node.NodeType == NodePart || node.NodeType == NodePartRevision || node.NodeType == NodeAssembly || node.NodeType == NodeBOMItem
}

func partRevisionTitle(partNumber string, revision string) string {
	switch {
	case partNumber != "" && revision != "":
		return partNumber + " rev " + revision
	case partNumber != "":
		return partNumber
	case revision != "":
		return "revision " + revision
	default:
		return "unknown part revision"
	}
}
