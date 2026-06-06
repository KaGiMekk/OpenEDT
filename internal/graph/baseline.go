package graph

import "sort"

func CompareBaselines(source *Baseline, target *Baseline) BaselineCompareResponse {
	sourceItems := baselineItemMap(source.Items)
	targetItems := baselineItemMap(target.Items)

	added := []BaselineDiffItem{}
	removed := []BaselineDiffItem{}
	changed := []BaselineDiffItem{}

	for key, targetItem := range targetItems {
		sourceItem, ok := sourceItems[key]
		if !ok {
			added = append(added, BaselineDiffItem{
				ItemType:     targetItem.ItemType,
				ItemID:       targetItem.ItemID,
				ToRevisionID: targetItem.RevisionID,
			})
			continue
		}
		if sourceItem.RevisionID != targetItem.RevisionID {
			changed = append(changed, BaselineDiffItem{
				ItemType:       targetItem.ItemType,
				ItemID:         targetItem.ItemID,
				FromRevisionID: sourceItem.RevisionID,
				ToRevisionID:   targetItem.RevisionID,
			})
		}
	}
	for key, sourceItem := range sourceItems {
		if _, ok := targetItems[key]; !ok {
			removed = append(removed, BaselineDiffItem{
				ItemType:       sourceItem.ItemType,
				ItemID:         sourceItem.ItemID,
				FromRevisionID: sourceItem.RevisionID,
			})
		}
	}

	sortDiffItems(added)
	sortDiffItems(removed)
	sortDiffItems(changed)

	return BaselineCompareResponse{
		SourceBaseline: source,
		TargetBaseline: target,
		Summary: map[string]int{
			"source_items": len(source.Items),
			"target_items": len(target.Items),
			"added":        len(added),
			"removed":      len(removed),
			"changed":      len(changed),
		},
		Added:   added,
		Removed: removed,
		Changed: changed,
	}
}

func baselineItemMap(items []BaselineItem) map[string]BaselineItem {
	out := make(map[string]BaselineItem, len(items))
	for _, item := range items {
		out[item.ItemType+":"+item.ItemID] = item
	}
	return out
}

func sortDiffItems(items []BaselineDiffItem) {
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].ItemType == items[j].ItemType {
			return items[i].ItemID < items[j].ItemID
		}
		return items[i].ItemType < items[j].ItemType
	})
}
