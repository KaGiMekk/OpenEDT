package jobs

import (
	"strings"
	"testing"
)

func TestClaimQueryWithoutTypeFilterClaimsAnyQueuedJob(t *testing.T) {
	query, args := claimQuery(nil)
	if strings.Contains(query, "job_type IN") {
		t.Fatalf("query unexpectedly filters job types: %s", query)
	}
	if len(args) != 0 {
		t.Fatalf("args = %#v", args)
	}
}

func TestClaimQueryFiltersAndDeduplicatesJobTypes(t *testing.T) {
	query, args := claimQuery([]string{" parser.run ", "webhook.deliver", "parser.run", ""})
	if !strings.Contains(query, "job_type IN ($1, $2)") {
		t.Fatalf("query missing job type filter: %s", query)
	}
	if len(args) != 2 || args[0] != "parser.run" || args[1] != "webhook.deliver" {
		t.Fatalf("args = %#v", args)
	}
}
