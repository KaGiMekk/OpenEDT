package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/openedt/openedt/internal/artifacts"
	"github.com/openedt/openedt/internal/graph"
	"github.com/openedt/openedt/internal/jobs"
	"github.com/openedt/openedt/internal/manifest"
	"github.com/openedt/openedt/internal/pluginsandbox"
	"github.com/openedt/openedt/internal/store"
)

func TestResolveParserInputFromArtifact(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemoryStore()
	org, err := st.CreateOrganization(ctx, graph.CreateOrganizationInput{Slug: "worker-parser", Name: "Worker Parser"})
	if err != nil {
		t.Fatalf("create org: %v", err)
	}
	project, err := st.CreateProject(ctx, graph.CreateProjectInput{OrgID: org.ID, Key: "PARSER", Name: "Parser Project"})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	root := t.TempDir()
	stored, err := artifacts.StoreWithPolicy(root, "bom.csv", strings.NewReader("part_number,name,quantity\nPRT-001,Bracket,2\n"), 1024, nil)
	if err != nil {
		t.Fatalf("store artifact: %v", err)
	}
	artifact, err := st.CreateArtifact(ctx, graph.CreateArtifactInput{
		ProjectID:     project.ID,
		SHA256:        stored.SHA256,
		ByteSize:      stored.ByteSize,
		MIMEType:      stored.MIMEType,
		StorageBucket: artifacts.LocalBucket,
		StorageKey:    stored.StorageKey,
		ArtifactType:  "bom",
		FileName:      "bom.csv",
	})
	if err != nil {
		t.Fatalf("create artifact: %v", err)
	}
	blobStore, err := artifacts.NewBlobStore(artifacts.BlobStoreConfig{Backend: artifacts.BackendLocal, LocalPath: root})
	if err != nil {
		t.Fatalf("create local blob store: %v", err)
	}

	input, err := resolveParserInput(ctx, st, blobStore, project.ID, pluginsandbox.ParserJobPayload{
		ArtifactID: artifact.ID,
	})
	if err != nil {
		t.Fatalf("resolve parser input: %v", err)
	}
	if !strings.HasSuffix(input.Path, filepath.FromSlash(stored.StorageKey)) {
		t.Fatalf("input path %q does not end with storage key %q", input.Path, stored.StorageKey)
	}
	if input.FileName != "bom.csv" {
		t.Fatalf("input filename = %q", input.FileName)
	}
}

func TestValidateWorkerJobTypes(t *testing.T) {
	if err := validateWorkerJobTypes([]string{pluginsandbox.JobTypeParserRun, graph.JobTypeWebhookDeliver}); err != nil {
		t.Fatalf("validate supported job types: %v", err)
	}
	if err := validateWorkerJobTypes(nil); err == nil {
		t.Fatal("expected empty job type configuration to fail")
	}
	if err := validateWorkerJobTypes([]string{"unknown.job"}); err == nil {
		t.Fatal("expected unknown job type to fail")
	}
}

func TestResolveParserInputPrefersExplicitInputPath(t *testing.T) {
	input, err := resolveParserInput(context.Background(), store.NewMemoryStore(), nil, "project-1", pluginsandbox.ParserJobPayload{
		InputPath:  "examples/drone-bracket/bom.csv",
		ArtifactID: "artifact-1",
	})
	if err != nil {
		t.Fatalf("resolve parser input: %v", err)
	}
	if input.Path != "examples/drone-bracket/bom.csv" {
		t.Fatalf("input path = %q", input.Path)
	}
	if input.FileName != "bom.csv" {
		t.Fatalf("input filename = %q", input.FileName)
	}
}

func TestParserJobCompletionPayloadPreservesRequestAndAddsPreview(t *testing.T) {
	raw := []byte(`{"plugin_script_path":"plugins/csv_bom/csv_bom.py","artifact_id":"artifact-1","interpreter":"python"}`)
	preview := &manifest.ImportPreview{
		ID:     "import-1",
		Status: manifest.ImportStatusPreviewReady,
		Parser: manifest.ParserInfo{Name: "csv_bom", Version: "1.0.0"},
		Nodes:  make([]manifest.NodePreview, 2),
		Edges:  make([]manifest.EdgePreview, 1),
		Warnings: []manifest.Warning{
			{Code: "missing_supplier"},
		},
	}
	encoded, err := parserJobCompletionPayload(raw, "bom.csv", preview)
	if err != nil {
		t.Fatalf("build completion payload: %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal(encoded, &payload); err != nil {
		t.Fatalf("decode completion payload: %v", err)
	}
	if payload["artifact_id"] != "artifact-1" || payload["plugin_script_path"] != "plugins/csv_bom/csv_bom.py" {
		t.Fatalf("request payload was not preserved: %#v", payload)
	}
	if payload["import_preview_id"] != preview.ID || payload["source_file_name"] != "bom.csv" {
		t.Fatalf("preview handoff metadata = %#v", payload)
	}
	if payload["preview_nodes"] != float64(2) || payload["preview_edges"] != float64(1) || payload["preview_warnings"] != float64(1) {
		t.Fatalf("preview counts = %#v", payload)
	}
}

func TestHandleWebhookDeliverPostsSignedEvent(t *testing.T) {
	secret := "0123456789abcdef"
	var received struct {
		event     graph.WebhookDeliveryEvent
		headers   http.Header
		signature string
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received.headers = r.Header.Clone()
		if err := json.NewDecoder(r.Body).Decode(&received.event); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		raw, err := json.Marshal(received.event)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		received.signature = webhookSignature(secret, raw)
		w.WriteHeader(http.StatusAccepted)
	}))
	defer server.Close()

	payload := graph.WebhookDeliveryJobPayload{
		SubscriptionID: "00000000-0000-0000-0000-000000000111",
		TargetURL:      server.URL,
		Secret:         secret,
		Event: graph.WebhookDeliveryEvent{
			SchemaVersion: graph.WebhookDeliverySchemaV1,
			EventType:     graph.WebhookEventBaselineCreated,
			ProjectID:     "00000000-0000-0000-0000-000000000222",
			ResourceType:  "baseline",
			ResourceID:    "00000000-0000-0000-0000-000000000333",
			OccurredAt:    time.Date(2026, 6, 4, 12, 0, 0, 0, time.UTC),
			Data:          map[string]any{"item_count": 3},
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	job := &jobs.Job{ID: "00000000-0000-0000-0000-000000000444", ProjectID: payload.Event.ProjectID, JobType: graph.JobTypeWebhookDeliver, Payload: body}

	if err := handleWebhookDeliver(context.Background(), job, slog.Default()); err != nil {
		t.Fatalf("deliver webhook: %v", err)
	}
	if received.event.EventType != graph.WebhookEventBaselineCreated || received.event.ResourceID != payload.Event.ResourceID {
		t.Fatalf("received event = %#v", received.event)
	}
	if received.headers.Get("X-OpenEDT-Event") != graph.WebhookEventBaselineCreated {
		t.Fatalf("event header = %q", received.headers.Get("X-OpenEDT-Event"))
	}
	if received.headers.Get("X-OpenEDT-Delivery-ID") != job.ID {
		t.Fatalf("delivery header = %q", received.headers.Get("X-OpenEDT-Delivery-ID"))
	}
	if received.headers.Get("X-OpenEDT-Signature-SHA256") != "sha256="+received.signature {
		t.Fatalf("signature header = %q, want sha256=%s", received.headers.Get("X-OpenEDT-Signature-SHA256"), received.signature)
	}
}

func TestHandleWebhookDeliverRejectsNon2xx(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer server.Close()

	body, err := json.Marshal(graph.WebhookDeliveryJobPayload{
		SubscriptionID: "00000000-0000-0000-0000-000000000111",
		TargetURL:      server.URL,
		Event: graph.WebhookDeliveryEvent{
			SchemaVersion: graph.WebhookDeliverySchemaV1,
			EventType:     graph.WebhookEventImpactCompleted,
			ProjectID:     "00000000-0000-0000-0000-000000000222",
			ResourceType:  "impact_report",
			OccurredAt:    time.Date(2026, 6, 4, 12, 0, 0, 0, time.UTC),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	job := &jobs.Job{ID: "00000000-0000-0000-0000-000000000444", ProjectID: "00000000-0000-0000-0000-000000000222", JobType: graph.JobTypeWebhookDeliver, Payload: body}
	if err := handleWebhookDeliver(context.Background(), job, slog.Default()); err == nil {
		t.Fatal("expected non-2xx webhook delivery to fail")
	}
}
