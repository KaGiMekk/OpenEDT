package httpapi

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"math/big"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/openedt/openedt/internal/artifacts"
	"github.com/openedt/openedt/internal/config"
	"github.com/openedt/openedt/internal/graph"
	"github.com/openedt/openedt/internal/manifest"
	"github.com/openedt/openedt/internal/store"
)

const (
	testActorID    = "00000000-0000-0000-0000-000000000001"
	testActorEmail = "owner@openedt.local"
	testActorName  = "OpenEDT Owner"
	testViewerID   = "00000000-0000-0000-0000-000000000002"
	testEngineerID = "00000000-0000-0000-0000-000000000003"
)

func TestAPIRateLimitReturnsRetryMetadataAndExemptsHealth(t *testing.T) {
	st := store.NewMemoryStore()
	handler := New(config.API{
		ArtifactStoragePath: t.TempDir(),
		RateLimitRequests:   2,
		RateLimitWindow:     time.Minute,
	}, st, slog.Default())

	for requestNumber := 1; requestNumber <= 3; requestNumber++ {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/projects/missing", nil)
		req.RemoteAddr = "198.51.100.20:44000"
		req.Header.Set("X-Forwarded-For", fmt.Sprintf("203.0.113.%d", requestNumber))
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if requestNumber < 3 && rec.Code == http.StatusTooManyRequests {
			t.Fatalf("request %d was rate limited early", requestNumber)
		}
		if requestNumber == 3 {
			if rec.Code != http.StatusTooManyRequests {
				t.Fatalf("status = %d, want %d", rec.Code, http.StatusTooManyRequests)
			}
			if rec.Header().Get("Retry-After") == "" || rec.Header().Get("X-RateLimit-Reset") == "" {
				t.Fatalf("rate limit headers = %#v", rec.Header())
			}
			if rec.Header().Get("X-RateLimit-Remaining") != "0" {
				t.Fatalf("remaining = %q", rec.Header().Get("X-RateLimit-Remaining"))
			}
		}
	}

	healthReq := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	healthReq.RemoteAddr = "198.51.100.20:44000"
	healthRec := httptest.NewRecorder()
	handler.ServeHTTP(healthRec, healthReq)
	if healthRec.Code != http.StatusOK {
		t.Fatalf("health status = %d", healthRec.Code)
	}
}

func TestCreateGraphAndRunImpact(t *testing.T) {
	st := store.NewMemoryStore()
	handler := New(config.API{}, st, slog.Default())

	org := postJSON[graph.Organization](t, handler, "/api/v1/orgs", graph.CreateOrganizationInput{
		Slug: "open-lab",
		Name: "Open Lab",
	})
	project := postJSON[graph.Project](t, handler, "/api/v1/projects", graph.CreateProjectInput{
		OrgID: org.ID,
		Key:   "DRONE",
		Name:  "Drone Mount",
	})
	req := postJSON[graph.Node](t, handler, "/api/v1/projects/"+project.ID+"/nodes", graph.CreateNodeInput{
		NodeType:    graph.NodeRequirement,
		ExternalKey: "REQ-LOAD-001",
		Title:       "Axial load",
		Status:      "approved",
	})
	sim := postJSON[graph.Node](t, handler, "/api/v1/projects/"+project.ID+"/nodes", graph.CreateNodeInput{
		NodeType:    graph.NodeSimulationRun,
		ExternalKey: "SIM-0017",
		Title:       "Static load simulation",
		Status:      "accepted",
	})
	_ = postJSON[graph.Edge](t, handler, "/api/v1/projects/"+project.ID+"/edges", graph.CreateEdgeInput{
		EdgeType:   graph.EdgeVerifiedBy,
		SrcNodeID:  req.ID,
		DstNodeID:  sim.ID,
		Confidence: 0.95,
	})
	impact := postJSON[graph.ImpactResponse](t, handler, "/api/v1/projects/"+project.ID+"/impact", graph.ImpactRequest{
		StartNodeID:  req.ID,
		MaxDepth:     2,
		Direction:    "both",
		IncludePaths: true,
	})
	if impact.Summary["total_impacted"] != 1 {
		t.Fatalf("total_impacted = %d", impact.Summary["total_impacted"])
	}
	if impact.Impacts[0].NodeID != sim.ID {
		t.Fatalf("impact node = %s, want %s", impact.Impacts[0].NodeID, sim.ID)
	}

	first := postJSON[graph.Baseline](t, handler, "/api/v1/projects/"+project.ID+"/baselines", graph.CreateBaselineInput{
		Name:         "Prototype Review",
		BaselineType: "prototype_review",
	})
	_ = postJSON[graph.Node](t, handler, "/api/v1/projects/"+project.ID+"/nodes", graph.CreateNodeInput{
		NodeType:    graph.NodeInspectionPlan,
		ExternalKey: "INSP-004",
		Title:       "CMM bracket inspection",
		Status:      "review",
	})
	second := postJSON[graph.Baseline](t, handler, "/api/v1/projects/"+project.ID+"/baselines", graph.CreateBaselineInput{
		Name:         "Design Review",
		BaselineType: "design_review",
	})
	comparison := getJSON[graph.BaselineCompareResponse](t, handler, "/api/v1/projects/"+project.ID+"/baselines/"+first.ID+"/compare?target_baseline_id="+second.ID)
	if comparison.Summary["added"] != 1 {
		t.Fatalf("baseline added = %d, want 1", comparison.Summary["added"])
	}
}

func TestMetricsEndpoint(t *testing.T) {
	st := store.NewMemoryStore()
	handler := New(config.API{}, st, slog.Default())

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("health returned %d: %s", rec.Code, rec.Body.String())
	}

	org := postJSON[graph.Organization](t, handler, "/api/v1/orgs", graph.CreateOrganizationInput{
		Slug: "open-lab",
		Name: "Open Lab",
	})
	project := postJSON[graph.Project](t, handler, "/api/v1/projects", graph.CreateProjectInput{
		OrgID: org.ID,
		Key:   "DRONE",
		Name:  "Drone Mount",
	})
	req := postJSON[graph.Node](t, handler, "/api/v1/projects/"+project.ID+"/nodes", graph.CreateNodeInput{
		NodeType:    graph.NodeRequirement,
		ExternalKey: "REQ-LOAD-001",
		Title:       "Axial load",
		Status:      "approved",
	})
	_ = postJSON[graph.Baseline](t, handler, "/api/v1/projects/"+project.ID+"/baselines", graph.CreateBaselineInput{
		Name:         "Prototype Review",
		BaselineType: "prototype_review",
	})
	_ = postJSON[graph.ImpactResponse](t, handler, "/api/v1/projects/"+project.ID+"/impact", graph.ImpactRequest{
		StartNodeID:  req.ID,
		MaxDepth:     1,
		Direction:    "both",
		IncludePaths: true,
	})

	metricsRec := httptest.NewRecorder()
	handler.ServeHTTP(metricsRec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if metricsRec.Code != http.StatusOK {
		t.Fatalf("metrics returned %d: %s", metricsRec.Code, metricsRec.Body.String())
	}
	metrics := metricsRec.Body.String()
	for _, needle := range []string{
		"openedt_build_info",
		"openedt_http_requests_total",
		"route=\"GET /healthz\"",
		"openedt_impact_analysis_duration_seconds_count 1",
		"openedt_baseline_creation_duration_seconds_count 1",
	} {
		if !strings.Contains(metrics, needle) {
			t.Fatalf("metrics missing %q:\n%s", needle, metrics)
		}
	}
}

func TestCORSExposesExportHeaders(t *testing.T) {
	st := store.NewMemoryStore()
	handler := New(config.API{CORSAllowedOrigins: []string{"http://localhost:5173"}}, st, slog.Default())

	req := httptest.NewRequest(http.MethodOptions, "/api/v1/projects/project-1/exports/graph", nil)
	req.Header.Set("Origin", "http://localhost:5173")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("OPTIONS returned %d: %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Access-Control-Expose-Headers"); !strings.Contains(got, "Content-Disposition") {
		t.Fatalf("Access-Control-Expose-Headers = %q, want Content-Disposition", got)
	}
	if got := rec.Header().Get("Access-Control-Expose-Headers"); !strings.Contains(got, "ETag") {
		t.Fatalf("Access-Control-Expose-Headers = %q, want ETag", got)
	}
}

func TestCreateArtifactUpload(t *testing.T) {
	st := store.NewMemoryStore()
	handler := New(config.API{ArtifactStoragePath: t.TempDir(), MaxUploadBytes: 1 << 20}, st, slog.Default())

	org := postJSON[graph.Organization](t, handler, "/api/v1/orgs", graph.CreateOrganizationInput{
		Slug: "open-lab",
		Name: "Open Lab",
	})
	project := postJSON[graph.Project](t, handler, "/api/v1/projects", graph.CreateProjectInput{
		OrgID: org.ID,
		Key:   "DRONE",
		Name:  "Drone Mount",
	})

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if err := writer.WriteField("artifact_type", "bom"); err != nil {
		t.Fatal(err)
	}
	part, err := writer.CreateFormFile("file", "bom.csv")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write([]byte("part_number,name,quantity\nPRT-001,Bracket,2\n")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/v1/projects/"+project.ID+"/artifacts", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	addDevAuth(req, testActorID, testActorEmail, testActorName)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("artifact upload returned %d: %s", rec.Code, rec.Body.String())
	}
	var artifact graph.Artifact
	if err := json.NewDecoder(rec.Body).Decode(&artifact); err != nil {
		t.Fatalf("decode artifact: %v", err)
	}
	if artifact.ArtifactType != "bom" {
		t.Fatalf("artifact type = %q", artifact.ArtifactType)
	}
	if artifact.Blob == nil || artifact.Blob.SHA256 == "" {
		t.Fatalf("missing blob hash: %#v", artifact.Blob)
	}
	if artifact.Blob.StorageBucket != artifacts.LocalBucket {
		t.Fatalf("storage bucket = %q", artifact.Blob.StorageBucket)
	}

	fetched := getJSON[graph.Artifact](t, handler, "/api/v1/projects/"+project.ID+"/artifacts/"+artifact.ID)
	if fetched.BlobID != artifact.BlobID {
		t.Fatalf("fetched blob = %s, want %s", fetched.BlobID, artifact.BlobID)
	}
}

func TestArtifactUploadRejectsMalwareBeforeMetadataCreation(t *testing.T) {
	scanner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"clean":false,"threat":"EICAR-Test-File"}`))
	}))
	defer scanner.Close()

	st := store.NewMemoryStore()
	handler := New(config.API{
		ArtifactStoragePath: t.TempDir(),
		MaxUploadBytes:      1 << 20,
		MalwareScanURL:      scanner.URL,
		MalwareScanTimeout:  time.Second,
	}, st, slog.Default())
	project := createTestProject(t, handler)

	rec := uploadArtifact(t, handler, project.ID, "eicar.txt", []byte("synthetic malware fixture"), "generic_document")
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload["error"] != "malware_detected" {
		t.Fatalf("payload = %#v", payload)
	}

	doc, err := st.ExportArtifactManifest(context.Background(), project.ID, "json")
	if err != nil {
		t.Fatal(err)
	}
	var exported graph.ArtifactManifestExport
	if err := json.Unmarshal(doc.Body, &exported); err != nil {
		t.Fatal(err)
	}
	if len(exported.Artifacts) != 0 {
		t.Fatalf("artifacts = %#v", exported.Artifacts)
	}
}

func TestArtifactContentDownload(t *testing.T) {
	st := store.NewMemoryStore()
	handler := New(config.API{ArtifactStoragePath: t.TempDir(), MaxUploadBytes: 1 << 20}, st, slog.Default())
	project := createTestProject(t, handler)
	content := []byte("%PDF-1.7\nsynthetic evidence\n")

	rec := uploadArtifact(t, handler, project.ID, `reports\fea "final".pdf`, content, "simulation_report")
	if rec.Code != http.StatusCreated {
		t.Fatalf("artifact upload returned %d: %s", rec.Code, rec.Body.String())
	}
	var artifact graph.Artifact
	if err := json.NewDecoder(rec.Body).Decode(&artifact); err != nil {
		t.Fatalf("decode artifact: %v", err)
	}
	expectedDigest := sha256.Sum256(content)
	expectedETag := `"` + fmt.Sprintf("%x", expectedDigest) + `"`
	contentPath := "/api/v1/projects/" + project.ID + "/artifacts/" + artifact.ID + "/content"

	req := httptest.NewRequest(http.MethodGet, contentPath, nil)
	addDevAuth(req, testActorID, testActorEmail, testActorName)
	download := httptest.NewRecorder()
	handler.ServeHTTP(download, req)
	if download.Code != http.StatusOK {
		t.Fatalf("artifact content returned %d: %s", download.Code, download.Body.String())
	}
	if !bytes.Equal(download.Body.Bytes(), content) {
		t.Fatalf("artifact content = %q, want %q", download.Body.Bytes(), content)
	}
	if got := download.Header().Get("Content-Type"); got != "application/pdf" {
		t.Fatalf("Content-Type = %q, want application/pdf", got)
	}
	if got := download.Header().Get("Content-Disposition"); !strings.Contains(got, `filename="fea \"final\".pdf"`) {
		t.Fatalf("Content-Disposition = %q", got)
	}
	if got := download.Header().Get("ETag"); got != expectedETag {
		t.Fatalf("ETag = %q, want %q", got, expectedETag)
	}
	if got := download.Header().Get("Cache-Control"); got != "private, max-age=0, must-revalidate" {
		t.Fatalf("Cache-Control = %q", got)
	}
	if got := download.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q", got)
	}

	notModifiedReq := httptest.NewRequest(http.MethodGet, contentPath, nil)
	notModifiedReq.Header.Set("If-None-Match", "W/"+expectedETag)
	addDevAuth(notModifiedReq, testActorID, testActorEmail, testActorName)
	notModified := httptest.NewRecorder()
	handler.ServeHTTP(notModified, notModifiedReq)
	if notModified.Code != http.StatusNotModified || notModified.Body.Len() != 0 {
		t.Fatalf("conditional download returned %d with %d bytes", notModified.Code, notModified.Body.Len())
	}

	rangeReq := httptest.NewRequest(http.MethodGet, contentPath, nil)
	rangeReq.Header.Set("Range", "bytes=0-7")
	addDevAuth(rangeReq, testActorID, testActorEmail, testActorName)
	rangeRec := httptest.NewRecorder()
	handler.ServeHTTP(rangeRec, rangeReq)
	if rangeRec.Code != http.StatusPartialContent || rangeRec.Body.String() != string(content[:8]) {
		t.Fatalf("range download returned %d with %q", rangeRec.Code, rangeRec.Body.String())
	}
}

func TestNewCheckedRejectsIncompleteS3ArtifactConfiguration(t *testing.T) {
	_, err := NewChecked(config.API{
		ArtifactStorageBackend: artifacts.BackendS3,
		ArtifactS3Endpoint:     "minio:9000",
		ArtifactS3Bucket:       "openedt-artifacts",
	}, store.NewMemoryStore(), slog.Default())
	if err == nil || !strings.Contains(err.Error(), "access key") {
		t.Fatalf("NewChecked error = %v", err)
	}
}

func TestArtifactUploadRejectsUnsupportedExtension(t *testing.T) {
	st := store.NewMemoryStore()
	handler := New(config.API{ArtifactStoragePath: t.TempDir(), MaxUploadBytes: 1 << 20}, st, slog.Default())
	project := createTestProject(t, handler)

	rec := uploadArtifact(t, handler, project.ID, "payload.exe", []byte("MZ"), "generic_document")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unsupported upload returned %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "not allowed") {
		t.Fatalf("unsupported upload body = %s", rec.Body.String())
	}
}

func TestArtifactArchiveHidesMetadataAndExport(t *testing.T) {
	st := store.NewMemoryStore()
	handler := New(config.API{ArtifactStoragePath: t.TempDir(), MaxUploadBytes: 1 << 20}, st, slog.Default())
	project := createTestProject(t, handler)

	_ = postJSON[graph.ProjectMember](t, handler, "/api/v1/projects/"+project.ID+"/members", graph.AddProjectMemberRequest{
		UserID:      testEngineerID,
		Email:       "engineer@openedt.local",
		DisplayName: "OpenEDT Engineer",
		Role:        "engineer",
	})

	rec := uploadArtifact(t, handler, project.ID, "bom.csv", []byte("part_number,name,quantity\nPRT-001,Bracket,2\n"), "bom")
	if rec.Code != http.StatusCreated {
		t.Fatalf("artifact upload returned %d: %s", rec.Code, rec.Body.String())
	}
	var artifact graph.Artifact
	if err := json.NewDecoder(rec.Body).Decode(&artifact); err != nil {
		t.Fatalf("decode artifact: %v", err)
	}

	forbiddenReq := httptest.NewRequest(http.MethodDelete, "/api/v1/projects/"+project.ID+"/artifacts/"+artifact.ID, nil)
	addDevAuth(forbiddenReq, testEngineerID, "engineer@openedt.local", "OpenEDT Engineer")
	forbiddenRec := httptest.NewRecorder()
	handler.ServeHTTP(forbiddenRec, forbiddenReq)
	if forbiddenRec.Code != http.StatusForbidden {
		t.Fatalf("engineer archive returned %d: %s", forbiddenRec.Code, forbiddenRec.Body.String())
	}

	archived := deleteJSON[graph.Artifact](t, handler, "/api/v1/projects/"+project.ID+"/artifacts/"+artifact.ID)
	if archived.ID != artifact.ID || archived.ArchivedAt == nil {
		t.Fatalf("archived artifact = %#v", archived)
	}

	getReq := httptest.NewRequest(http.MethodGet, "/api/v1/projects/"+project.ID+"/artifacts/"+artifact.ID, nil)
	addDevAuth(getReq, testActorID, testActorEmail, testActorName)
	getRec := httptest.NewRecorder()
	handler.ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusNotFound {
		t.Fatalf("archived artifact get returned %d: %s", getRec.Code, getRec.Body.String())
	}
	contentReq := httptest.NewRequest(http.MethodGet, "/api/v1/projects/"+project.ID+"/artifacts/"+artifact.ID+"/content", nil)
	addDevAuth(contentReq, testActorID, testActorEmail, testActorName)
	contentRec := httptest.NewRecorder()
	handler.ServeHTTP(contentRec, contentReq)
	if contentRec.Code != http.StatusNotFound {
		t.Fatalf("archived artifact content returned %d: %s", contentRec.Code, contentRec.Body.String())
	}

	artifactExport, _ := getRaw(t, handler, "/api/v1/projects/"+project.ID+"/exports/artifacts")
	for _, unexpected := range []string{artifact.ID, artifact.BlobID, "bom.csv"} {
		if strings.Contains(artifactExport, unexpected) {
			t.Fatalf("artifact export included archived value %q: %s", unexpected, artifactExport)
		}
	}

	audit := getJSON[struct {
		Events []graph.AuditEvent `json:"events"`
	}](t, handler, "/api/v1/projects/"+project.ID+"/audit-events")
	foundArchive := false
	for _, event := range audit.Events {
		if event.Action == "artifact.archive" && event.ResourceID == artifact.ID {
			foundArchive = true
		}
	}
	if !foundArchive {
		t.Fatalf("missing artifact.archive audit event in %#v", audit.Events)
	}

	secondReq := httptest.NewRequest(http.MethodDelete, "/api/v1/projects/"+project.ID+"/artifacts/"+artifact.ID, nil)
	addDevAuth(secondReq, testActorID, testActorEmail, testActorName)
	secondRec := httptest.NewRecorder()
	handler.ServeHTTP(secondRec, secondReq)
	if secondRec.Code != http.StatusNotFound {
		t.Fatalf("second archive returned %d: %s", secondRec.Code, secondRec.Body.String())
	}
}

func TestArtifactLinksAttachUploadsToGraphNodes(t *testing.T) {
	st := store.NewMemoryStore()
	handler := New(config.API{ArtifactStoragePath: t.TempDir(), MaxUploadBytes: 1 << 20}, st, slog.Default())
	project := createTestProject(t, handler)
	requirement := postJSON[graph.Node](t, handler, "/api/v1/projects/"+project.ID+"/nodes", graph.CreateNodeInput{
		NodeType:    graph.NodeRequirement,
		ExternalKey: "REQ-LOAD-001",
		Title:       "Axial load",
		Status:      "approved",
	})
	rec := uploadArtifact(t, handler, project.ID, "fea-report.pdf", []byte("%PDF-1.7\nsynthetic\n"), "simulation_report")
	if rec.Code != http.StatusCreated {
		t.Fatalf("artifact upload returned %d: %s", rec.Code, rec.Body.String())
	}
	var artifact graph.Artifact
	if err := json.NewDecoder(rec.Body).Decode(&artifact); err != nil {
		t.Fatalf("decode artifact: %v", err)
	}

	link := postJSON[graph.ArtifactLink](t, handler, "/api/v1/projects/"+project.ID+"/artifacts/"+artifact.ID+"/links", graph.CreateArtifactLinkInput{
		NodeID:    requirement.ID,
		Rationale: "FEA report supports load requirement review.",
	})
	if link.ArtifactID != artifact.ID || link.NodeID != requirement.ID || link.LinkType != "evidence" {
		t.Fatalf("artifact link = %#v", link)
	}
	if link.CreatedBy != testActorID {
		t.Fatalf("link creator = %s, want %s", link.CreatedBy, testActorID)
	}

	type artifactLinkList struct {
		ArtifactLinks []*graph.ArtifactLink `json:"artifact_links"`
	}
	artifactLinks := getJSON[artifactLinkList](t, handler, "/api/v1/projects/"+project.ID+"/artifacts/"+artifact.ID+"/links")
	if len(artifactLinks.ArtifactLinks) != 1 || artifactLinks.ArtifactLinks[0].ID != link.ID {
		t.Fatalf("artifact links = %#v", artifactLinks.ArtifactLinks)
	}
	nodeLinks := getJSON[artifactLinkList](t, handler, "/api/v1/projects/"+project.ID+"/nodes/"+requirement.ID+"/artifacts")
	if len(nodeLinks.ArtifactLinks) != 1 || nodeLinks.ArtifactLinks[0].ID != link.ID {
		t.Fatalf("node artifact links = %#v", nodeLinks.ArtifactLinks)
	}

	duplicateReq := httptest.NewRequest(http.MethodPost, "/api/v1/projects/"+project.ID+"/artifacts/"+artifact.ID+"/links", strings.NewReader(`{"node_id":"`+requirement.ID+`"}`))
	duplicateReq.Header.Set("Content-Type", "application/json")
	addDevAuth(duplicateReq, testActorID, testActorEmail, testActorName)
	duplicateRec := httptest.NewRecorder()
	handler.ServeHTTP(duplicateRec, duplicateReq)
	if duplicateRec.Code != http.StatusConflict {
		t.Fatalf("duplicate artifact link returned %d: %s", duplicateRec.Code, duplicateRec.Body.String())
	}

	artifactExport, _ := getRaw(t, handler, "/api/v1/projects/"+project.ID+"/exports/artifacts")
	for _, needle := range []string{`"artifact_links"`, link.ID, requirement.ID, "FEA report supports load requirement review."} {
		if !strings.Contains(artifactExport, needle) {
			t.Fatalf("artifact export missing %q: %s", needle, artifactExport)
		}
	}
	baseline := postJSON[graph.Baseline](t, handler, "/api/v1/projects/"+project.ID+"/baselines", graph.CreateBaselineInput{
		Name:         "Evidence Review",
		BaselineType: "design_review",
	})
	foundArtifactItem := false
	for _, item := range baseline.Items {
		if item.ItemType == "artifact" && item.ItemID == artifact.ID && item.RevisionID == artifact.ID {
			foundArtifactItem = true
		}
	}
	if !foundArtifactItem {
		t.Fatalf("baseline did not snapshot artifact item: %#v", baseline.Items)
	}

	audit := getJSON[struct {
		Events []graph.AuditEvent `json:"events"`
	}](t, handler, "/api/v1/projects/"+project.ID+"/audit-events")
	foundAudit := false
	for _, event := range audit.Events {
		if event.Action == "artifact.link" && event.ResourceID == link.ID {
			foundAudit = true
		}
	}
	if !foundAudit {
		t.Fatalf("missing artifact.link audit event in %#v", audit.Events)
	}

	_ = deleteJSON[graph.Artifact](t, handler, "/api/v1/projects/"+project.ID+"/artifacts/"+artifact.ID)
	nodeLinksAfterArchive := getJSON[artifactLinkList](t, handler, "/api/v1/projects/"+project.ID+"/nodes/"+requirement.ID+"/artifacts")
	if len(nodeLinksAfterArchive.ArtifactLinks) != 0 {
		t.Fatalf("archived artifact links remained visible: %#v", nodeLinksAfterArchive.ArtifactLinks)
	}
}

func TestArtifactUploadUsesConfiguredExtensionPolicy(t *testing.T) {
	st := store.NewMemoryStore()
	handler := New(config.API{
		ArtifactStoragePath: t.TempDir(),
		MaxUploadBytes:      1 << 20,
		AllowedUploadExts:   []string{".dat"},
	}, st, slog.Default())
	project := createTestProject(t, handler)

	accepted := uploadArtifact(t, handler, project.ID, "fixture.dat", []byte("custom fixture"), "generic_document")
	if accepted.Code != http.StatusCreated {
		t.Fatalf("custom extension upload returned %d: %s", accepted.Code, accepted.Body.String())
	}
	rejected := uploadArtifact(t, handler, project.ID, "bom.csv", []byte("part_number,name,quantity\n"), "bom")
	if rejected.Code != http.StatusBadRequest {
		t.Fatalf("default extension under custom policy returned %d: %s", rejected.Code, rejected.Body.String())
	}
}

func TestNodeRevisionAPIUpdatesCurrentRevisionAndBaselineCompare(t *testing.T) {
	st := store.NewMemoryStore()
	handler := New(config.API{}, st, slog.Default())
	project := createTestProject(t, handler)

	req := postJSON[graph.Node](t, handler, "/api/v1/projects/"+project.ID+"/nodes", graph.CreateNodeInput{
		NodeType:    graph.NodeRequirement,
		ExternalKey: "REQ-LOAD-001",
		Title:       "Axial load",
		Status:      "draft",
		Properties:  map[string]any{"priority": "must"},
	})
	first := postJSON[graph.Baseline](t, handler, "/api/v1/projects/"+project.ID+"/baselines", graph.CreateBaselineInput{
		Name:         "Draft Review",
		BaselineType: "concept_review",
	})

	updated := patchJSON[graph.Node](t, handler, "/api/v1/projects/"+project.ID+"/nodes/"+req.ID, graph.CreateNodeRevisionInput{
		Title:        "Axial load capacity",
		Status:       "approved",
		Properties:   map[string]any{"priority": "must", "load_n": 500},
		ChangeReason: "Approved for design review.",
	})
	if updated.ID != req.ID || updated.CurrentRevision.RevisionNumber != 2 {
		t.Fatalf("updated node = %#v", updated)
	}
	if updated.CurrentRevision.ID == req.CurrentRevision.ID {
		t.Fatalf("revision id did not change: %#v", updated.CurrentRevision)
	}
	if updated.CurrentRevision.CreatedBy != testActorID {
		t.Fatalf("revision creator = %s, want %s", updated.CurrentRevision.CreatedBy, testActorID)
	}
	if updated.CurrentRevision.Title != "Axial load capacity" || updated.CurrentRevision.Status != "approved" {
		t.Fatalf("updated revision = %#v", updated.CurrentRevision)
	}
	if updated.CurrentRevision.Properties["load_n"] != float64(500) {
		t.Fatalf("updated properties = %#v", updated.CurrentRevision.Properties)
	}

	fetched := getJSON[graph.Node](t, handler, "/api/v1/projects/"+project.ID+"/nodes/"+req.ID)
	if fetched.CurrentRevision.ID != updated.CurrentRevision.ID {
		t.Fatalf("fetched revision = %s, want %s", fetched.CurrentRevision.ID, updated.CurrentRevision.ID)
	}
	second := postJSON[graph.Baseline](t, handler, "/api/v1/projects/"+project.ID+"/baselines", graph.CreateBaselineInput{
		Name:         "Design Review",
		BaselineType: "design_review",
	})
	comparison := getJSON[graph.BaselineCompareResponse](t, handler, "/api/v1/projects/"+project.ID+"/baselines/"+first.ID+"/compare?target_baseline_id="+second.ID)
	if comparison.Summary["changed"] != 1 || len(comparison.Changed) != 1 {
		t.Fatalf("comparison changed = %#v", comparison)
	}
	changed := comparison.Changed[0]
	if changed.ItemType != "node" || changed.ItemID != req.ID || changed.FromRevisionID != req.CurrentRevision.ID || changed.ToRevisionID != updated.CurrentRevision.ID {
		t.Fatalf("changed item = %#v", changed)
	}

	audit := getJSON[struct {
		Events []graph.AuditEvent `json:"events"`
	}](t, handler, "/api/v1/projects/"+project.ID+"/audit-events")
	foundAudit := false
	for _, event := range audit.Events {
		if event.Action == "graph.node.revise" && event.ResourceID == req.ID {
			foundAudit = true
		}
	}
	if !foundAudit {
		t.Fatalf("missing graph.node.revise audit event in %#v", audit.Events)
	}
}

func TestEdgeRevisionAPIUpdatesCurrentRevisionAndBaselineCompare(t *testing.T) {
	st := store.NewMemoryStore()
	handler := New(config.API{}, st, slog.Default())
	project := createTestProject(t, handler)

	req := postJSON[graph.Node](t, handler, "/api/v1/projects/"+project.ID+"/nodes", graph.CreateNodeInput{
		NodeType:    graph.NodeRequirement,
		ExternalKey: "REQ-LOAD-001",
		Title:       "Axial load",
		Status:      "approved",
	})
	sim := postJSON[graph.Node](t, handler, "/api/v1/projects/"+project.ID+"/nodes", graph.CreateNodeInput{
		NodeType:    graph.NodeSimulationRun,
		ExternalKey: "SIM-0017",
		Title:       "Static load simulation",
		Status:      "accepted",
	})
	edge := postJSON[graph.Edge](t, handler, "/api/v1/projects/"+project.ID+"/edges", graph.CreateEdgeInput{
		EdgeType:   graph.EdgeVerifiedBy,
		SrcNodeID:  req.ID,
		DstNodeID:  sim.ID,
		Rationale:  "Initial FEA verifies the load case.",
		Confidence: 0.75,
	})
	first := postJSON[graph.Baseline](t, handler, "/api/v1/projects/"+project.ID+"/baselines", graph.CreateBaselineInput{
		Name:         "Draft Review",
		BaselineType: "concept_review",
	})

	updated := patchJSON[graph.Edge](t, handler, "/api/v1/projects/"+project.ID+"/edges/"+edge.ID, graph.CreateEdgeRevisionInput{
		Rationale:  "Reviewer accepted FEA evidence for the load case.",
		Confidence: 0.95,
		Properties: map[string]any{"source": "review"},
	})
	if updated.ID != edge.ID || updated.CurrentRevision.RevisionNumber != 2 {
		t.Fatalf("updated edge = %#v", updated)
	}
	if updated.CurrentRevision.ID == edge.CurrentRevision.ID {
		t.Fatalf("revision id did not change: %#v", updated.CurrentRevision)
	}
	if updated.CurrentRevision.CreatedBy != testActorID {
		t.Fatalf("revision creator = %s, want %s", updated.CurrentRevision.CreatedBy, testActorID)
	}
	if updated.CurrentRevision.Rationale != "Reviewer accepted FEA evidence for the load case." || updated.CurrentRevision.Confidence != 0.95 {
		t.Fatalf("updated revision = %#v", updated.CurrentRevision)
	}

	second := postJSON[graph.Baseline](t, handler, "/api/v1/projects/"+project.ID+"/baselines", graph.CreateBaselineInput{
		Name:         "Design Review",
		BaselineType: "design_review",
	})
	comparison := getJSON[graph.BaselineCompareResponse](t, handler, "/api/v1/projects/"+project.ID+"/baselines/"+first.ID+"/compare?target_baseline_id="+second.ID)
	if comparison.Summary["changed"] != 1 || len(comparison.Changed) != 1 {
		t.Fatalf("comparison changed = %#v", comparison)
	}
	changed := comparison.Changed[0]
	if changed.ItemType != "edge" || changed.ItemID != edge.ID || changed.FromRevisionID != edge.CurrentRevision.ID || changed.ToRevisionID != updated.CurrentRevision.ID {
		t.Fatalf("changed item = %#v", changed)
	}

	audit := getJSON[struct {
		Events []graph.AuditEvent `json:"events"`
	}](t, handler, "/api/v1/projects/"+project.ID+"/audit-events")
	foundAudit := false
	for _, event := range audit.Events {
		if event.Action == "graph.edge.revise" && event.ResourceID == edge.ID {
			foundAudit = true
		}
	}
	if !foundAudit {
		t.Fatalf("missing graph.edge.revise audit event in %#v", audit.Events)
	}
}

func TestEdgeArchiveAPIHidesEdgeAndBaselineCompareReportsRemoval(t *testing.T) {
	st := store.NewMemoryStore()
	handler := New(config.API{}, st, slog.Default())
	project := createTestProject(t, handler)

	req := postJSON[graph.Node](t, handler, "/api/v1/projects/"+project.ID+"/nodes", graph.CreateNodeInput{
		NodeType:    graph.NodeRequirement,
		ExternalKey: "REQ-LOAD-001",
		Title:       "Axial load",
		Status:      "approved",
	})
	sim := postJSON[graph.Node](t, handler, "/api/v1/projects/"+project.ID+"/nodes", graph.CreateNodeInput{
		NodeType:    graph.NodeSimulationRun,
		ExternalKey: "SIM-0017",
		Title:       "Static load simulation",
		Status:      "accepted",
	})
	edge := postJSON[graph.Edge](t, handler, "/api/v1/projects/"+project.ID+"/edges", graph.CreateEdgeInput{
		EdgeType:   graph.EdgeVerifiedBy,
		SrcNodeID:  req.ID,
		DstNodeID:  sim.ID,
		Confidence: 0.95,
	})
	first := postJSON[graph.Baseline](t, handler, "/api/v1/projects/"+project.ID+"/baselines", graph.CreateBaselineInput{
		Name:         "Design Review",
		BaselineType: "design_review",
	})
	archived := deleteJSON[graph.Edge](t, handler, "/api/v1/projects/"+project.ID+"/edges/"+edge.ID)
	if archived.ID != edge.ID || archived.ArchivedAt == nil {
		t.Fatalf("archived edge = %#v", archived)
	}

	neighborhood := getJSON[graph.GraphNeighborhood](t, handler, "/api/v1/projects/"+project.ID+"/graph/neighborhood?start_node_id="+req.ID+"&max_depth=2&direction=both")
	if len(neighborhood.Edges) != 0 {
		t.Fatalf("archived edge remained in neighborhood: %#v", neighborhood.Edges)
	}
	second := postJSON[graph.Baseline](t, handler, "/api/v1/projects/"+project.ID+"/baselines", graph.CreateBaselineInput{
		Name:         "Manufacturing Release",
		BaselineType: "manufacturing_release",
	})
	comparison := getJSON[graph.BaselineCompareResponse](t, handler, "/api/v1/projects/"+project.ID+"/baselines/"+first.ID+"/compare?target_baseline_id="+second.ID)
	if comparison.Summary["removed"] != 1 || len(comparison.Removed) != 1 {
		t.Fatalf("comparison removed = %#v", comparison)
	}
	removed := comparison.Removed[0]
	if removed.ItemType != "edge" || removed.ItemID != edge.ID || removed.FromRevisionID != edge.CurrentRevision.ID {
		t.Fatalf("removed item = %#v", removed)
	}

	audit := getJSON[struct {
		Events []graph.AuditEvent `json:"events"`
	}](t, handler, "/api/v1/projects/"+project.ID+"/audit-events")
	foundAudit := false
	for _, event := range audit.Events {
		if event.Action == "graph.edge.archive" && event.ResourceID == edge.ID {
			foundAudit = true
		}
	}
	if !foundAudit {
		t.Fatalf("missing graph.edge.archive audit event in %#v", audit.Events)
	}

	secondReq := httptest.NewRequest(http.MethodDelete, "/api/v1/projects/"+project.ID+"/edges/"+edge.ID, nil)
	addDevAuth(secondReq, testActorID, testActorEmail, testActorName)
	secondRec := httptest.NewRecorder()
	handler.ServeHTTP(secondRec, secondReq)
	if secondRec.Code != http.StatusNotFound {
		t.Fatalf("second edge archive returned %d: %s", secondRec.Code, secondRec.Body.String())
	}
}

func TestNodeArchiveAPIHidesNodeAndCascadesActiveLinks(t *testing.T) {
	st := store.NewMemoryStore()
	handler := New(config.API{ArtifactStoragePath: t.TempDir(), MaxUploadBytes: 1 << 20}, st, slog.Default())
	project := createTestProject(t, handler)

	req := postJSON[graph.Node](t, handler, "/api/v1/projects/"+project.ID+"/nodes", graph.CreateNodeInput{
		NodeType:    graph.NodeRequirement,
		ExternalKey: "REQ-LOAD-001",
		Title:       "Axial load",
		Status:      "approved",
	})
	sim := postJSON[graph.Node](t, handler, "/api/v1/projects/"+project.ID+"/nodes", graph.CreateNodeInput{
		NodeType:    graph.NodeSimulationRun,
		ExternalKey: "SIM-0017",
		Title:       "Static load simulation",
		Status:      "accepted",
	})
	edge := postJSON[graph.Edge](t, handler, "/api/v1/projects/"+project.ID+"/edges", graph.CreateEdgeInput{
		EdgeType:   graph.EdgeVerifiedBy,
		SrcNodeID:  req.ID,
		DstNodeID:  sim.ID,
		Confidence: 0.95,
	})
	rec := uploadArtifact(t, handler, project.ID, "fea-report.pdf", []byte("%PDF-1.7\nsynthetic\n"), "simulation_report")
	if rec.Code != http.StatusCreated {
		t.Fatalf("artifact upload returned %d: %s", rec.Code, rec.Body.String())
	}
	var artifact graph.Artifact
	if err := json.NewDecoder(rec.Body).Decode(&artifact); err != nil {
		t.Fatalf("decode artifact: %v", err)
	}
	_ = postJSON[graph.ArtifactLink](t, handler, "/api/v1/projects/"+project.ID+"/artifacts/"+artifact.ID+"/links", graph.CreateArtifactLinkInput{
		NodeID:   req.ID,
		LinkType: "evidence",
	})
	first := postJSON[graph.Baseline](t, handler, "/api/v1/projects/"+project.ID+"/baselines", graph.CreateBaselineInput{
		Name:         "Design Review",
		BaselineType: "design_review",
	})

	archived := deleteJSON[graph.Node](t, handler, "/api/v1/projects/"+project.ID+"/nodes/"+req.ID)
	if archived.ID != req.ID || archived.ArchivedAt == nil {
		t.Fatalf("archived node = %#v", archived)
	}
	getReq := httptest.NewRequest(http.MethodGet, "/api/v1/projects/"+project.ID+"/nodes/"+req.ID, nil)
	addDevAuth(getReq, testActorID, testActorEmail, testActorName)
	getRec := httptest.NewRecorder()
	handler.ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusNotFound {
		t.Fatalf("archived node get returned %d: %s", getRec.Code, getRec.Body.String())
	}

	neighborhood := getJSON[graph.GraphNeighborhood](t, handler, "/api/v1/projects/"+project.ID+"/graph/neighborhood?start_node_id="+sim.ID+"&max_depth=2&direction=both")
	if len(neighborhood.Edges) != 0 {
		t.Fatalf("incident edge remained in neighborhood: %#v", neighborhood.Edges)
	}
	type artifactLinkList struct {
		ArtifactLinks []*graph.ArtifactLink `json:"artifact_links"`
	}
	artifactLinks := getJSON[artifactLinkList](t, handler, "/api/v1/projects/"+project.ID+"/artifacts/"+artifact.ID+"/links")
	if len(artifactLinks.ArtifactLinks) != 0 {
		t.Fatalf("artifact link to archived node remained active: %#v", artifactLinks.ArtifactLinks)
	}
	type searchList struct {
		Results []graph.SearchResult `json:"results"`
	}
	search := getJSON[searchList](t, handler, "/api/v1/projects/"+project.ID+"/search?q=Axial")
	if len(search.Results) != 0 {
		t.Fatalf("archived node remained searchable: %#v", search.Results)
	}

	second := postJSON[graph.Baseline](t, handler, "/api/v1/projects/"+project.ID+"/baselines", graph.CreateBaselineInput{
		Name:         "Manufacturing Release",
		BaselineType: "manufacturing_release",
	})
	comparison := getJSON[graph.BaselineCompareResponse](t, handler, "/api/v1/projects/"+project.ID+"/baselines/"+first.ID+"/compare?target_baseline_id="+second.ID)
	removed := map[string]graph.BaselineDiffItem{}
	for _, item := range comparison.Removed {
		removed[item.ItemType+":"+item.ItemID] = item
	}
	if comparison.Summary["removed"] != 2 || removed["node:"+req.ID].FromRevisionID != req.CurrentRevision.ID || removed["edge:"+edge.ID].FromRevisionID != edge.CurrentRevision.ID {
		t.Fatalf("removed items = %#v, summary = %#v", comparison.Removed, comparison.Summary)
	}

	audit := getJSON[struct {
		Events []graph.AuditEvent `json:"events"`
	}](t, handler, "/api/v1/projects/"+project.ID+"/audit-events")
	foundAudit := false
	for _, event := range audit.Events {
		if event.Action == "graph.node.archive" && event.ResourceID == req.ID {
			foundAudit = true
		}
	}
	if !foundAudit {
		t.Fatalf("missing graph.node.archive audit event in %#v", audit.Events)
	}

	secondReq := httptest.NewRequest(http.MethodDelete, "/api/v1/projects/"+project.ID+"/nodes/"+req.ID, nil)
	addDevAuth(secondReq, testActorID, testActorEmail, testActorName)
	secondRec := httptest.NewRecorder()
	handler.ServeHTTP(secondRec, secondReq)
	if secondRec.Code != http.StatusNotFound {
		t.Fatalf("second node archive returned %d: %s", secondRec.Code, secondRec.Body.String())
	}
}

func TestReviewApprovalAPIsRequireReviewPermissionAndUpdateCoverage(t *testing.T) {
	st := store.NewMemoryStore()
	handler := New(config.API{}, st, slog.Default())
	project := createTestProject(t, handler)
	_ = postJSON[graph.ProjectMember](t, handler, "/api/v1/projects/"+project.ID+"/members", graph.AddProjectMemberRequest{
		UserID:      testEngineerID,
		Email:       "engineer@openedt.local",
		DisplayName: "OpenEDT Engineer",
		Role:        "engineer",
	})
	_ = postJSON[graph.ProjectMember](t, handler, "/api/v1/projects/"+project.ID+"/members", graph.AddProjectMemberRequest{
		UserID:      testViewerID,
		Email:       "reviewer@openedt.local",
		DisplayName: "OpenEDT Reviewer",
		Role:        "reviewer",
	})

	requirement := postJSON[graph.Node](t, handler, "/api/v1/projects/"+project.ID+"/nodes", graph.CreateNodeInput{
		NodeType:    graph.NodeRequirement,
		ExternalKey: "REQ-LOAD-001",
		Title:       "Axial load",
		Status:      "draft",
	})
	part := postJSON[graph.Node](t, handler, "/api/v1/projects/"+project.ID+"/nodes", graph.CreateNodeInput{
		NodeType:    graph.NodePartRevision,
		ExternalKey: "PRT-0008-B",
		Title:       "Sensor bracket revision B",
		Status:      "released",
	})
	simulation := postJSON[graph.Node](t, handler, "/api/v1/projects/"+project.ID+"/nodes", graph.CreateNodeInput{
		NodeType:    graph.NodeSimulationRun,
		ExternalKey: "SIM-0017",
		Title:       "Static load simulation",
		Status:      "complete",
	})
	result := postJSON[graph.Node](t, handler, "/api/v1/projects/"+project.ID+"/nodes", graph.CreateNodeInput{
		NodeType:    graph.NodeTestResult,
		ExternalKey: "TR-0017",
		Title:       "Static load result",
		Status:      "pending",
	})
	_ = postJSON[graph.Edge](t, handler, "/api/v1/projects/"+project.ID+"/edges", graph.CreateEdgeInput{
		EdgeType:   graph.EdgeSatisfies,
		SrcNodeID:  part.ID,
		DstNodeID:  requirement.ID,
		Confidence: 1,
	})
	_ = postJSON[graph.Edge](t, handler, "/api/v1/projects/"+project.ID+"/edges", graph.CreateEdgeInput{
		EdgeType:   graph.EdgeVerifiedBy,
		SrcNodeID:  requirement.ID,
		DstNodeID:  simulation.ID,
		Confidence: 1,
	})
	_ = postJSON[graph.Edge](t, handler, "/api/v1/projects/"+project.ID+"/edges", graph.CreateEdgeInput{
		EdgeType:   graph.EdgeEvidencedBy,
		SrcNodeID:  simulation.ID,
		DstNodeID:  result.ID,
		Confidence: 1,
	})

	initialCoverage := getJSON[graph.RequirementCoverageReport](t, handler, "/api/v1/projects/"+project.ID+"/requirements/coverage")
	if initialCoverage.Summary[graph.CoverageEvidenceMissing] != 1 {
		t.Fatalf("initial coverage = %#v", initialCoverage.Summary)
	}

	body, err := json.Marshal(graph.ApproveRequirementInput{Comment: "Ready for design review."})
	if err != nil {
		t.Fatal(err)
	}
	forbiddenReq := httptest.NewRequest(http.MethodPost, "/api/v1/projects/"+project.ID+"/requirements/"+requirement.ID+"/approve", bytes.NewReader(body))
	forbiddenReq.Header.Set("Content-Type", "application/json")
	addDevAuth(forbiddenReq, testEngineerID, "engineer@openedt.local", "OpenEDT Engineer")
	forbiddenRec := httptest.NewRecorder()
	handler.ServeHTTP(forbiddenRec, forbiddenReq)
	if forbiddenRec.Code != http.StatusForbidden {
		t.Fatalf("engineer requirement approval returned %d: %s", forbiddenRec.Code, forbiddenRec.Body.String())
	}

	approvedRequirement := postJSONAs[graph.Node](t, handler, "/api/v1/projects/"+project.ID+"/requirements/"+requirement.ID+"/approve", graph.ApproveRequirementInput{
		Comment: "Ready for design review.",
	}, testViewerID, "reviewer@openedt.local", "OpenEDT Reviewer")
	if approvedRequirement.CurrentRevision.Status != "approved" || approvedRequirement.CurrentRevision.RevisionNumber != 2 || approvedRequirement.CurrentRevision.CreatedBy != testViewerID {
		t.Fatalf("approved requirement = %#v", approvedRequirement.CurrentRevision)
	}

	rejectedEvidence := postJSONAs[graph.Node](t, handler, "/api/v1/projects/"+project.ID+"/evidence/"+result.ID+"/review", graph.ReviewEvidenceInput{
		Decision: "rejected",
		Comment:  "Report did not include fixture boundary conditions.",
	}, testViewerID, "reviewer@openedt.local", "OpenEDT Reviewer")
	if rejectedEvidence.CurrentRevision.Status != "rejected" || rejectedEvidence.CurrentRevision.RevisionNumber != 2 {
		t.Fatalf("rejected evidence = %#v", rejectedEvidence.CurrentRevision)
	}
	rejectedCoverage := getJSON[graph.RequirementCoverageReport](t, handler, "/api/v1/projects/"+project.ID+"/requirements/coverage")
	if rejectedCoverage.Summary[graph.CoverageEvidenceMissing] != 1 {
		t.Fatalf("coverage after rejection = %#v", rejectedCoverage.Summary)
	}

	acceptedEvidence := postJSONAs[graph.Node](t, handler, "/api/v1/projects/"+project.ID+"/evidence/"+result.ID+"/review", graph.ReviewEvidenceInput{
		Decision: "accepted",
		Comment:  "Updated report reviewed and accepted.",
	}, testViewerID, "reviewer@openedt.local", "OpenEDT Reviewer")
	if acceptedEvidence.CurrentRevision.Status != "accepted" || acceptedEvidence.CurrentRevision.RevisionNumber != 3 {
		t.Fatalf("accepted evidence = %#v", acceptedEvidence.CurrentRevision)
	}
	keyResponse := postJSON[graph.CreateProjectAPIKeyResponse](t, handler, "/api/v1/projects/"+project.ID+"/api-keys", graph.CreateProjectAPIKeyInput{
		Name:   "Review bot",
		Scopes: []string{"review.approve"},
	})
	keyReviewedEvidence := postJSONBearer[graph.Node](t, handler, "/api/v1/projects/"+project.ID+"/evidence/"+result.ID+"/review", graph.ReviewEvidenceInput{
		Decision: "accepted",
		Comment:  "Automation confirmed accepted review state.",
	}, keyResponse.Token)
	if keyReviewedEvidence.CurrentRevision.Status != "accepted" || keyReviewedEvidence.CurrentRevision.RevisionNumber != 4 {
		t.Fatalf("api-key reviewed evidence = %#v", keyReviewedEvidence.CurrentRevision)
	}
	acceptedCoverage := getJSON[graph.RequirementCoverageReport](t, handler, "/api/v1/projects/"+project.ID+"/requirements/coverage")
	if acceptedCoverage.Summary[graph.CoverageComplete] != 1 || len(acceptedCoverage.Requirements) != 1 || len(acceptedCoverage.Requirements[0].Evidence) != 1 || !acceptedCoverage.Requirements[0].Evidence[0].Accepted {
		t.Fatalf("coverage after acceptance = %#v", acceptedCoverage)
	}

	audit := getJSON[struct {
		Events []graph.AuditEvent `json:"events"`
	}](t, handler, "/api/v1/projects/"+project.ID+"/audit-events")
	actions := map[string]bool{}
	for _, event := range audit.Events {
		actions[event.Action] = true
	}
	for _, action := range []string{"requirement.approve", "evidence.reject", "evidence.accept"} {
		if !actions[action] {
			t.Fatalf("missing review audit action %q in %#v", action, actions)
		}
	}
}

func TestBaselineSignAPIRequiresReviewPermissionAndExportsSignatures(t *testing.T) {
	st := store.NewMemoryStore()
	handler := New(config.API{}, st, slog.Default())
	project := createTestProject(t, handler)
	_ = postJSON[graph.ProjectMember](t, handler, "/api/v1/projects/"+project.ID+"/members", graph.AddProjectMemberRequest{
		UserID:      testEngineerID,
		Email:       "engineer@openedt.local",
		DisplayName: "OpenEDT Engineer",
		Role:        "engineer",
	})
	_ = postJSON[graph.ProjectMember](t, handler, "/api/v1/projects/"+project.ID+"/members", graph.AddProjectMemberRequest{
		UserID:      testViewerID,
		Email:       "reviewer@openedt.local",
		DisplayName: "OpenEDT Reviewer",
		Role:        "reviewer",
	})
	_ = postJSON[graph.Node](t, handler, "/api/v1/projects/"+project.ID+"/nodes", graph.CreateNodeInput{
		NodeType:    graph.NodeRequirement,
		ExternalKey: "REQ-LOAD-001",
		Title:       "Axial load",
		Status:      "approved",
	})
	baseline := postJSON[graph.Baseline](t, handler, "/api/v1/projects/"+project.ID+"/baselines", graph.CreateBaselineInput{
		Name:         "Design Review",
		BaselineType: "design_review",
	})

	body, err := json.Marshal(graph.CreateBaselineSignatureInput{Decision: "approved", Comment: "Ready."})
	if err != nil {
		t.Fatal(err)
	}
	forbiddenReq := httptest.NewRequest(http.MethodPost, "/api/v1/projects/"+project.ID+"/baselines/"+baseline.ID+"/sign", bytes.NewReader(body))
	forbiddenReq.Header.Set("Content-Type", "application/json")
	addDevAuth(forbiddenReq, testEngineerID, "engineer@openedt.local", "OpenEDT Engineer")
	forbiddenRec := httptest.NewRecorder()
	handler.ServeHTTP(forbiddenRec, forbiddenReq)
	if forbiddenRec.Code != http.StatusForbidden {
		t.Fatalf("engineer baseline sign returned %d: %s", forbiddenRec.Code, forbiddenRec.Body.String())
	}

	approved := postJSONAs[graph.BaselineSignature](t, handler, "/api/v1/projects/"+project.ID+"/baselines/"+baseline.ID+"/sign", graph.CreateBaselineSignatureInput{
		Decision: "APPROVED",
		Comment:  "  design review accepted  ",
	}, testViewerID, "reviewer@openedt.local", "OpenEDT Reviewer")
	if approved.Decision != "approved" || approved.Comment != "design review accepted" || approved.SignerID != testViewerID || approved.BaselineID != baseline.ID {
		t.Fatalf("approved signature = %#v", approved)
	}

	keyResponse := postJSON[graph.CreateProjectAPIKeyResponse](t, handler, "/api/v1/projects/"+project.ID+"/api-keys", graph.CreateProjectAPIKeyInput{
		Name:   "Review bot",
		Scopes: []string{"review.approve"},
	})
	rejected := postJSONBearer[graph.BaselineSignature](t, handler, "/api/v1/projects/"+project.ID+"/baselines/"+baseline.ID+"/sign", graph.CreateBaselineSignatureInput{
		Decision: "rejected",
		Comment:  "Release checklist missing restore evidence.",
	}, keyResponse.Token)
	if rejected.Decision != "rejected" || rejected.SignerID == "" || rejected.BaselineID != baseline.ID {
		t.Fatalf("rejected signature = %#v", rejected)
	}

	fetched := getJSON[graph.Baseline](t, handler, "/api/v1/projects/"+project.ID+"/baselines/"+baseline.ID)
	if len(fetched.Signatures) != 2 {
		t.Fatalf("baseline signatures = %#v", fetched.Signatures)
	}
	exported, _ := getRaw(t, handler, "/api/v1/projects/"+project.ID+"/exports/baselines")
	for _, needle := range []string{`"baseline_signatures"`, approved.ID, rejected.ID, "Release checklist missing restore evidence."} {
		if !strings.Contains(exported, needle) {
			t.Fatalf("baseline export missing %q: %s", needle, exported)
		}
	}

	audit := getJSON[struct {
		Events []graph.AuditEvent `json:"events"`
	}](t, handler, "/api/v1/projects/"+project.ID+"/audit-events")
	actions := map[string]bool{}
	for _, event := range audit.Events {
		actions[event.Action] = true
	}
	for _, action := range []string{"baseline.approve", "baseline.reject"} {
		if !actions[action] {
			t.Fatalf("missing baseline signature audit action %q in %#v", action, actions)
		}
	}
}

func TestImportPreviewAndCommitAPI(t *testing.T) {
	st := store.NewMemoryStore()
	handler := New(config.API{}, st, slog.Default())

	org := postJSON[graph.Organization](t, handler, "/api/v1/orgs", graph.CreateOrganizationInput{
		Slug: "open-lab",
		Name: "Open Lab",
	})
	project := postJSON[graph.Project](t, handler, "/api/v1/projects", graph.CreateProjectInput{
		OrgID: org.ID,
		Key:   "DRONE",
		Name:  "Drone Mount",
	})
	imported := manifest.ImportManifest{
		SchemaVersion: manifest.SchemaVersion,
		Parser:        manifest.ParserInfo{Name: "inspection_csv", Version: "0.1.0"},
		SourceArtifacts: []manifest.SourceArtifact{
			{FileName: "inspection.csv"},
		},
		Nodes: []manifest.Node{
			{ExternalKey: "FEAT-WIDTH-03", NodeType: graph.NodeFeature, Title: "Width feature", Status: "released"},
			{ExternalKey: "INS-0031", NodeType: graph.NodeInspectionResult, Title: "Width CMM result", Status: "fail"},
		},
		Edges: []manifest.Edge{
			{EdgeType: graph.EdgeEvidencedBy, SrcExternalKey: "FEAT-WIDTH-03", DstExternalKey: "INS-0031"},
		},
	}
	preview := postJSON[manifest.ImportPreview](t, handler, "/api/v1/projects/"+project.ID+"/imports", imported)
	if preview.Summary["nodes_to_create"] != 2 {
		t.Fatalf("nodes_to_create = %d", preview.Summary["nodes_to_create"])
	}
	fetched := getJSON[manifest.ImportPreview](t, handler, "/api/v1/projects/"+project.ID+"/imports/"+preview.ID)
	if fetched.ID != preview.ID {
		t.Fatalf("fetched import = %s, want %s", fetched.ID, preview.ID)
	}
	commit := postJSON[manifest.ImportCommitResponse](t, handler, "/api/v1/projects/"+project.ID+"/imports/"+preview.ID+"/commit", map[string]any{})
	if commit.CreatedNodes != 2 || commit.CreatedEdges != 1 {
		t.Fatalf("commit response = %#v", commit)
	}
	nodes := getJSON[struct {
		Nodes []graph.Node `json:"nodes"`
	}](t, handler, "/api/v1/projects/"+project.ID+"/nodes")
	if len(nodes.Nodes) != 2 {
		t.Fatalf("node count = %d, want 2", len(nodes.Nodes))
	}
}

func TestInvalidImportPreviewRejectedBeforeStaging(t *testing.T) {
	st := store.NewMemoryStore()
	handler := New(config.API{}, st, slog.Default())

	org := postJSON[graph.Organization](t, handler, "/api/v1/orgs", graph.CreateOrganizationInput{
		Slug: "open-lab",
		Name: "Open Lab",
	})
	project := postJSON[graph.Project](t, handler, "/api/v1/projects", graph.CreateProjectInput{
		OrgID: org.ID,
		Key:   "DRONE",
		Name:  "Drone Mount",
	})
	imported := manifest.ImportManifest{
		SchemaVersion:   manifest.SchemaVersion,
		Parser:          manifest.ParserInfo{Name: "csv_bom", Version: "0.1.0"},
		SourceArtifacts: []manifest.SourceArtifact{{FileName: "bom.csv"}},
		Nodes: []manifest.Node{
			{ExternalKey: "BAD-001", NodeType: "unsupported_type", Title: "Bad node", Status: "draft"},
		},
		Edges: []manifest.Edge{},
	}
	body, err := json.Marshal(imported)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/projects/"+project.ID+"/imports", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	addDevAuth(req, testActorID, testActorEmail, testActorName)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid import preview returned %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "unsupported node_type") {
		t.Fatalf("response did not explain graph validation failure: %s", rec.Body.String())
	}
}

func TestAuditEventsAreWrittenForProjectMutations(t *testing.T) {
	st := store.NewMemoryStore()
	handler := New(config.API{ArtifactStoragePath: t.TempDir(), MaxUploadBytes: 1 << 20}, st, slog.Default())

	org := postJSON[graph.Organization](t, handler, "/api/v1/orgs", graph.CreateOrganizationInput{
		Slug: "open-lab",
		Name: "Open Lab",
	})
	project := postJSON[graph.Project](t, handler, "/api/v1/projects", graph.CreateProjectInput{
		OrgID: org.ID,
		Key:   "DRONE",
		Name:  "Drone Mount",
	})

	_ = postJSON[graph.ProjectMember](t, handler, "/api/v1/projects/"+project.ID+"/members", graph.AddProjectMemberRequest{
		UserID:      testViewerID,
		Email:       "viewer@openedt.local",
		DisplayName: "OpenEDT Viewer",
		Role:        "engineer",
	})
	keyResponse := postJSON[graph.CreateProjectAPIKeyResponse](t, handler, "/api/v1/projects/"+project.ID+"/api-keys", graph.CreateProjectAPIKeyInput{
		Name:   "Import bot",
		Scopes: []string{"project.read", "graph.write"},
	})
	if keyResponse.Token == "" {
		t.Fatal("api key token was empty")
	}
	_ = deleteJSON[graph.APIKey](t, handler, "/api/v1/projects/"+project.ID+"/api-keys/"+keyResponse.APIKey.ID)
	webhook := postJSON[graph.WebhookSubscription](t, handler, "/api/v1/projects/"+project.ID+"/webhooks", graph.CreateWebhookSubscriptionInput{
		EventType: graph.WebhookEventBaselineCreated,
		TargetURL: "https://hooks.example.test/audit",
	})
	_ = deleteJSON[graph.WebhookSubscription](t, handler, "/api/v1/projects/"+project.ID+"/webhooks/"+webhook.ID)

	requirement := postJSON[graph.Node](t, handler, "/api/v1/projects/"+project.ID+"/nodes", graph.CreateNodeInput{
		NodeType:    graph.NodeRequirement,
		ExternalKey: "REQ-LOAD-001",
		Title:       "Axial load",
		Status:      "approved",
	})
	part := postJSON[graph.Node](t, handler, "/api/v1/projects/"+project.ID+"/nodes", graph.CreateNodeInput{
		NodeType:    graph.NodePartRevision,
		ExternalKey: "PRT-0008-B",
		Title:       "Sensor bracket revision B",
		Status:      "released",
	})
	feature := postJSON[graph.Node](t, handler, "/api/v1/projects/"+project.ID+"/nodes", graph.CreateNodeInput{
		NodeType:    graph.NodeFeature,
		ExternalKey: "PRT-0008-B-WIDTH-03",
		Title:       "Width feature",
		Status:      "released",
	})
	allocation := postJSON[graph.Edge](t, handler, "/api/v1/projects/"+project.ID+"/edges", graph.CreateEdgeInput{
		EdgeType:   graph.EdgeAllocatedTo,
		SrcNodeID:  requirement.ID,
		DstNodeID:  feature.ID,
		Confidence: 1,
	})
	_ = patchJSON[graph.Edge](t, handler, "/api/v1/projects/"+project.ID+"/edges/"+allocation.ID, graph.CreateEdgeRevisionInput{
		Rationale:  "Allocation reviewed for design release.",
		Confidence: 0.98,
		Properties: map[string]any{"review": "DR-1"},
	})
	_ = patchJSON[graph.Node](t, handler, "/api/v1/projects/"+project.ID+"/nodes/"+requirement.ID, graph.CreateNodeRevisionInput{
		Title:        "Axial load, released",
		Status:       "released",
		Properties:   map[string]any{"release": "DR-1"},
		ChangeReason: "Released after allocation review.",
	})
	route := postJSON[graph.ManufacturingRouteResponse](t, handler, "/api/v1/projects/"+project.ID+"/manufacturing-routes", graph.CreateManufacturingRouteInput{
		PartNodeID: part.ID,
		RouteKey:   "ROUTE-PRT-0008-B",
		Title:      "Bracket CNC route",
		Operations: []graph.CreateRouteOperationInput{
			{
				Sequence:         20,
				OperationType:    "cnc_milling",
				TargetTolerance:  "+/-0.05 mm",
				InspectionMethod: "CMM",
				FeatureNodeID:    feature.ID,
			},
		},
	})
	if len(route.Operations) != 1 || route.Operations[0].InspectionPlan == nil {
		t.Fatalf("route operation = %#v", route.Operations)
	}
	nominal := 25.0
	lower := -0.05
	upper := 0.05
	measured := 25.09
	inspection := postJSON[graph.InspectionResultResponse](t, handler, "/api/v1/projects/"+project.ID+"/inspection-results", graph.CreateInspectionResultInput{
		InspectionPlanNodeID: route.Operations[0].InspectionPlan.ID,
		FeatureNodeID:        feature.ID,
		OperationNodeID:      route.Operations[0].Operation.ID,
		ResultKey:            "INS-0031-WIDTH-03",
		PartNumber:           "PRT-0008",
		Revision:             "B",
		FeatureID:            "WIDTH-03",
		Nominal:              &nominal,
		LowerTolerance:       &lower,
		UpperTolerance:       &upper,
		Measured:             &measured,
		Unit:                 "mm",
	})
	if inspection.Result == nil {
		t.Fatalf("inspection result missing result node: %#v", inspection)
	}
	_ = postJSON[graph.Node](t, handler, "/api/v1/projects/"+project.ID+"/requirements/"+requirement.ID+"/approve", graph.ApproveRequirementInput{
		Comment: "Requirement approved for audit coverage.",
	})
	_ = postJSON[graph.Node](t, handler, "/api/v1/projects/"+project.ID+"/evidence/"+inspection.Result.ID+"/review", graph.ReviewEvidenceInput{
		Decision: "rejected",
		Comment:  "Initial evidence review rejected.",
	})
	_ = postJSON[graph.Node](t, handler, "/api/v1/projects/"+project.ID+"/evidence/"+inspection.Result.ID+"/review", graph.ReviewEvidenceInput{
		Decision: "accepted",
		Comment:  "Updated evidence accepted.",
	})

	artifactRec := uploadArtifact(t, handler, project.ID, "bom.csv", []byte("part_number,name,quantity\nPRT-0009,Spacer,1\n"), "bom")
	if artifactRec.Code != http.StatusCreated {
		t.Fatalf("artifact upload returned %d: %s", artifactRec.Code, artifactRec.Body.String())
	}
	var artifact graph.Artifact
	if err := json.NewDecoder(artifactRec.Body).Decode(&artifact); err != nil {
		t.Fatalf("decode artifact: %v", err)
	}
	_ = postJSON[graph.ArtifactLink](t, handler, "/api/v1/projects/"+project.ID+"/artifacts/"+artifact.ID+"/links", graph.CreateArtifactLinkInput{
		NodeID:    requirement.ID,
		Rationale: "BOM source evidence for the requirement review.",
	})
	imported := manifest.ImportManifest{
		SchemaVersion: manifest.SchemaVersion,
		Parser: manifest.ParserInfo{
			Name:    "csv_bom",
			Version: "0.1.0",
		},
		SourceArtifacts: []manifest.SourceArtifact{{ArtifactID: artifact.ID, SHA256: artifact.Blob.SHA256}},
		Nodes: []manifest.Node{
			{
				ExternalKey: "PRT-0009-A",
				NodeType:    graph.NodePartRevision,
				Title:       "Spacer revision A",
				Status:      "prototype",
			},
		},
		Edges: []manifest.Edge{},
	}
	preview := postJSON[manifest.ImportPreview](t, handler, "/api/v1/projects/"+project.ID+"/imports", imported)
	commit := postJSON[manifest.ImportCommitResponse](t, handler, "/api/v1/projects/"+project.ID+"/imports/"+preview.ID+"/commit", map[string]any{})
	if commit.CreatedNodes != 1 || commit.Preview == nil {
		t.Fatalf("commit response = %#v", commit)
	}
	baseline := postJSON[graph.Baseline](t, handler, "/api/v1/projects/"+project.ID+"/baselines", graph.CreateBaselineInput{
		Name:         "Design Review",
		BaselineType: "design_review",
	})
	_ = postJSON[graph.BaselineSignature](t, handler, "/api/v1/projects/"+project.ID+"/baselines/"+baseline.ID+"/sign", graph.CreateBaselineSignatureInput{
		Decision: "approved",
		Comment:  "Baseline approved for audit coverage.",
	})
	_ = postJSON[graph.BaselineSignature](t, handler, "/api/v1/projects/"+project.ID+"/baselines/"+baseline.ID+"/sign", graph.CreateBaselineSignatureInput{
		Decision: "rejected",
		Comment:  "Baseline rejection audit coverage.",
	})
	archivedArtifact := deleteJSON[graph.Artifact](t, handler, "/api/v1/projects/"+project.ID+"/artifacts/"+artifact.ID)
	if archivedArtifact.ArchivedAt == nil {
		t.Fatalf("archived artifact missing archived_at: %#v", archivedArtifact)
	}
	archivedEdge := deleteJSON[graph.Edge](t, handler, "/api/v1/projects/"+project.ID+"/edges/"+allocation.ID)
	if archivedEdge.ArchivedAt == nil {
		t.Fatalf("archived edge missing archived_at: %#v", archivedEdge)
	}
	archivedFeature := deleteJSON[graph.Node](t, handler, "/api/v1/projects/"+project.ID+"/nodes/"+feature.ID)
	if archivedFeature.ArchivedAt == nil {
		t.Fatalf("archived feature missing archived_at: %#v", archivedFeature)
	}

	response := getJSON[struct {
		Events []graph.AuditEvent `json:"events"`
	}](t, handler, "/api/v1/projects/"+project.ID+"/audit-events")
	actions := map[string]bool{}
	for _, event := range response.Events {
		actions[event.Action] = true
		if event.OrgID != org.ID {
			t.Fatalf("event org id = %s, want %s", event.OrgID, org.ID)
		}
		if event.ProjectID != project.ID {
			t.Fatalf("event project id = %s, want %s", event.ProjectID, project.ID)
		}
		if event.ActorID != testActorID {
			t.Fatalf("event actor id = %s, want %s", event.ActorID, testActorID)
		}
		if event.ResourceType == "" {
			t.Fatalf("event resource type was empty: %#v", event)
		}
		if event.CreatedAt.IsZero() {
			t.Fatalf("event created_at was zero: %#v", event)
		}
		rawAfter, err := json.Marshal(event.After)
		if err != nil {
			t.Fatalf("marshal event payload: %v", err)
		}
		if strings.Contains(string(rawAfter), keyResponse.Token) {
			t.Fatalf("audit payload leaked the plaintext API key token: %s", string(rawAfter))
		}
	}
	for _, action := range []string{
		"project.create",
		"project.member.add",
		"api_key.create",
		"api_key.revoke",
		"webhook.create",
		"webhook.archive",
		"graph.node.create",
		"graph.node.revise",
		"graph.edge.create",
		"graph.edge.revise",
		"graph.edge.archive",
		"graph.node.archive",
		"requirement.approve",
		"evidence.reject",
		"evidence.accept",
		"manufacturing_route.create",
		"inspection_result.create",
		"artifact.upload",
		"artifact.link",
		"artifact.archive",
		"import.preview.create",
		"import.commit",
		"baseline.create",
		"baseline.approve",
		"baseline.reject",
	} {
		if !actions[action] {
			t.Fatalf("missing audit action %q in %#v", action, actions)
		}
	}
}

func TestRequirementCoverageAPI(t *testing.T) {
	st := store.NewMemoryStore()
	handler := New(config.API{}, st, slog.Default())

	org := postJSON[graph.Organization](t, handler, "/api/v1/orgs", graph.CreateOrganizationInput{
		Slug: "open-lab",
		Name: "Open Lab",
	})
	project := postJSON[graph.Project](t, handler, "/api/v1/projects", graph.CreateProjectInput{
		OrgID: org.ID,
		Key:   "DRONE",
		Name:  "Drone Mount",
	})
	requirement := postJSON[graph.Node](t, handler, "/api/v1/projects/"+project.ID+"/nodes", graph.CreateNodeInput{
		NodeType:    graph.NodeRequirement,
		ExternalKey: "REQ-LOAD-001",
		Title:       "Axial load",
		Status:      "approved",
	})
	part := postJSON[graph.Node](t, handler, "/api/v1/projects/"+project.ID+"/nodes", graph.CreateNodeInput{
		NodeType:    graph.NodePartRevision,
		ExternalKey: "PRT-0008-B",
		Title:       "Sensor bracket revision B",
		Status:      "released",
	})
	simulation := postJSON[graph.Node](t, handler, "/api/v1/projects/"+project.ID+"/nodes", graph.CreateNodeInput{
		NodeType:    graph.NodeSimulationRun,
		ExternalKey: "SIM-0017",
		Title:       "Static load simulation",
		Status:      "accepted",
	})
	result := postJSON[graph.Node](t, handler, "/api/v1/projects/"+project.ID+"/nodes", graph.CreateNodeInput{
		NodeType:    graph.NodeTestResult,
		ExternalKey: "TR-0017",
		Title:       "Static load result",
		Status:      "pass",
	})
	_ = postJSON[graph.Edge](t, handler, "/api/v1/projects/"+project.ID+"/edges", graph.CreateEdgeInput{
		EdgeType:   graph.EdgeSatisfies,
		SrcNodeID:  part.ID,
		DstNodeID:  requirement.ID,
		Confidence: 1,
	})
	_ = postJSON[graph.Edge](t, handler, "/api/v1/projects/"+project.ID+"/edges", graph.CreateEdgeInput{
		EdgeType:   graph.EdgeVerifiedBy,
		SrcNodeID:  requirement.ID,
		DstNodeID:  simulation.ID,
		Confidence: 1,
	})
	_ = postJSON[graph.Edge](t, handler, "/api/v1/projects/"+project.ID+"/edges", graph.CreateEdgeInput{
		EdgeType:   graph.EdgeEvidencedBy,
		SrcNodeID:  simulation.ID,
		DstNodeID:  result.ID,
		Confidence: 1,
	})

	report := getJSON[graph.RequirementCoverageReport](t, handler, "/api/v1/projects/"+project.ID+"/requirements/coverage")
	if report.Summary[graph.CoverageComplete] != 1 {
		t.Fatalf("complete coverage = %d, want 1; report=%#v", report.Summary[graph.CoverageComplete], report)
	}
	if len(report.Requirements) != 1 {
		t.Fatalf("requirement count = %d, want 1", len(report.Requirements))
	}
	if report.Requirements[0].Coverage != graph.CoverageComplete {
		t.Fatalf("coverage = %q, want complete", report.Requirements[0].Coverage)
	}
	if len(report.Requirements[0].Evidence) != 1 || !report.Requirements[0].Evidence[0].Accepted {
		t.Fatalf("evidence = %#v", report.Requirements[0].Evidence)
	}
}

func TestCreateManufacturingRouteAPI(t *testing.T) {
	st := store.NewMemoryStore()
	handler := New(config.API{}, st, slog.Default())

	org := postJSON[graph.Organization](t, handler, "/api/v1/orgs", graph.CreateOrganizationInput{
		Slug: "open-lab",
		Name: "Open Lab",
	})
	project := postJSON[graph.Project](t, handler, "/api/v1/projects", graph.CreateProjectInput{
		OrgID: org.ID,
		Key:   "DRONE",
		Name:  "Drone Mount",
	})
	part := postJSON[graph.Node](t, handler, "/api/v1/projects/"+project.ID+"/nodes", graph.CreateNodeInput{
		NodeType:    graph.NodePartRevision,
		ExternalKey: "PRT-0008-B",
		Title:       "Sensor bracket revision B",
		Status:      "released",
	})
	feature := postJSON[graph.Node](t, handler, "/api/v1/projects/"+project.ID+"/nodes", graph.CreateNodeInput{
		NodeType:    graph.NodeFeature,
		ExternalKey: "PRT-0008-B-HOLE-01",
		Title:       "Mounting hole",
		Status:      "released",
	})

	route := postJSON[graph.ManufacturingRouteResponse](t, handler, "/api/v1/projects/"+project.ID+"/manufacturing-routes", graph.CreateManufacturingRouteInput{
		PartNodeID:  part.ID,
		RouteKey:    "ROUTE-PRT-0008-B",
		Title:       "Bracket CNC route",
		Description: "Prototype CNC route",
		Operations: []graph.CreateRouteOperationInput{
			{
				Sequence:         10,
				OperationType:    "cnc_milling",
				Machine:          "Haas VF-2",
				Tool:             "6 mm carbide end mill",
				Setup:            "Soft jaws, datum A against fixed jaw",
				Material:         "Al 6061-T6",
				TargetTolerance:  "+/-0.05 mm",
				CycleTimeMin:     18,
				InspectionMethod: "CMM",
				FeatureNodeID:    feature.ID,
			},
			{
				Sequence:      20,
				OperationType: "packaging",
				Title:         "Package for prototype shipment",
			},
		},
	})

	if route.Route == nil || route.Route.NodeType != graph.NodeManufacturingRoute {
		t.Fatalf("route node = %#v", route.Route)
	}
	if len(route.Operations) != 2 {
		t.Fatalf("operation count = %d, want 2", len(route.Operations))
	}
	if route.Operations[0].Operation.NodeType != graph.NodeOperation {
		t.Fatalf("first operation = %#v", route.Operations[0].Operation)
	}
	if route.Operations[0].InspectionPlan == nil || route.Operations[0].InspectionPlan.NodeType != graph.NodeInspectionPlan {
		t.Fatalf("inspection plan = %#v", route.Operations[0].InspectionPlan)
	}
	edgeCounts := map[string]int{}
	for _, edge := range route.Edges {
		edgeCounts[edge.EdgeType]++
	}
	if edgeCounts[graph.EdgeManufacturedBy] != 1 || edgeCounts[graph.EdgeHasOperation] != 2 || edgeCounts[graph.EdgeInspectedBy] != 2 || edgeCounts[graph.EdgeReferences] != 1 {
		t.Fatalf("edge counts = %#v", edgeCounts)
	}
	neighborhood := getJSON[graph.GraphNeighborhood](t, handler, "/api/v1/projects/"+project.ID+"/graph/neighborhood?start_node_id="+part.ID+"&max_depth=3&direction=out")
	nodeTypes := map[string]int{}
	for _, node := range neighborhood.Nodes {
		nodeTypes[node.NodeType]++
	}
	if nodeTypes[graph.NodeManufacturingRoute] != 1 || nodeTypes[graph.NodeOperation] != 2 || nodeTypes[graph.NodeInspectionPlan] != 1 {
		t.Fatalf("neighborhood node types = %#v", nodeTypes)
	}
}

func TestCreateInspectionResultAPI(t *testing.T) {
	st := store.NewMemoryStore()
	handler := New(config.API{}, st, slog.Default())

	org := postJSON[graph.Organization](t, handler, "/api/v1/orgs", graph.CreateOrganizationInput{
		Slug: "open-lab",
		Name: "Open Lab",
	})
	project := postJSON[graph.Project](t, handler, "/api/v1/projects", graph.CreateProjectInput{
		OrgID: org.ID,
		Key:   "DRONE",
		Name:  "Drone Mount",
	})
	part := postJSON[graph.Node](t, handler, "/api/v1/projects/"+project.ID+"/nodes", graph.CreateNodeInput{
		NodeType:    graph.NodePartRevision,
		ExternalKey: "PRT-0008-B",
		Title:       "Sensor bracket revision B",
		Status:      "released",
	})
	feature := postJSON[graph.Node](t, handler, "/api/v1/projects/"+project.ID+"/nodes", graph.CreateNodeInput{
		NodeType:    graph.NodeFeature,
		ExternalKey: "PRT-0008-B-WIDTH-03",
		Title:       "Width feature",
		Status:      "released",
	})
	route := postJSON[graph.ManufacturingRouteResponse](t, handler, "/api/v1/projects/"+project.ID+"/manufacturing-routes", graph.CreateManufacturingRouteInput{
		PartNodeID: part.ID,
		RouteKey:   "ROUTE-PRT-0008-B",
		Title:      "Bracket CNC route",
		Operations: []graph.CreateRouteOperationInput{
			{
				Sequence:         20,
				OperationType:    "cnc_milling",
				TargetTolerance:  "+/-0.05 mm",
				InspectionMethod: "CMM",
				FeatureNodeID:    feature.ID,
			},
		},
	})
	if len(route.Operations) != 1 || route.Operations[0].InspectionPlan == nil {
		t.Fatalf("route operation = %#v", route.Operations)
	}

	nominal := 25.0
	lower := -0.05
	upper := 0.05
	measured := 25.09
	result := postJSON[graph.InspectionResultResponse](t, handler, "/api/v1/projects/"+project.ID+"/inspection-results", graph.CreateInspectionResultInput{
		InspectionPlanNodeID: route.Operations[0].InspectionPlan.ID,
		FeatureNodeID:        feature.ID,
		OperationNodeID:      route.Operations[0].Operation.ID,
		ResultKey:            "INS-0031-WIDTH-03",
		PartNumber:           "PRT-0008",
		Revision:             "B",
		FeatureID:            "WIDTH-03",
		Nominal:              &nominal,
		LowerTolerance:       &lower,
		UpperTolerance:       &upper,
		Measured:             &measured,
		Unit:                 "mm",
		Machine:              "CMM-01",
		Operator:             "A.Narin",
		MeasuredAt:           "2026-05-11T10:28:00+07:00",
	})

	if result.Result == nil || result.Result.NodeType != graph.NodeInspectionResult {
		t.Fatalf("result node = %#v", result.Result)
	}
	if result.Result.CurrentRevision.Status != "fail" {
		t.Fatalf("result status = %q, want fail", result.Result.CurrentRevision.Status)
	}
	if result.Nonconformity == nil || result.Nonconformity.NodeType != graph.NodeNonconformity {
		t.Fatalf("nonconformity = %#v", result.Nonconformity)
	}
	edgeCounts := map[string]int{}
	for _, edge := range result.Edges {
		edgeCounts[edge.EdgeType]++
	}
	if edgeCounts[graph.EdgeResultOf] != 1 || edgeCounts[graph.EdgeEvidencedBy] != 2 || edgeCounts[graph.EdgeNonconformityAgainst] != 2 || edgeCounts[graph.EdgeReferences] != 1 {
		t.Fatalf("edge counts = %#v", edgeCounts)
	}
}

func TestQualitySummaryAPI(t *testing.T) {
	st := store.NewMemoryStore()
	handler := New(config.API{}, st, slog.Default())

	org := postJSON[graph.Organization](t, handler, "/api/v1/orgs", graph.CreateOrganizationInput{
		Slug: "open-lab",
		Name: "Open Lab",
	})
	project := postJSON[graph.Project](t, handler, "/api/v1/projects", graph.CreateProjectInput{
		OrgID: org.ID,
		Key:   "DRONE",
		Name:  "Drone Mount",
	})
	requirement := postJSON[graph.Node](t, handler, "/api/v1/projects/"+project.ID+"/nodes", graph.CreateNodeInput{
		NodeType:    graph.NodeRequirement,
		ExternalKey: "REQ-WIDTH-001",
		Title:       "Bracket width tolerance",
		Status:      "approved",
	})
	part := postJSON[graph.Node](t, handler, "/api/v1/projects/"+project.ID+"/nodes", graph.CreateNodeInput{
		NodeType:    graph.NodePartRevision,
		ExternalKey: "PRT-0008-B",
		Title:       "Sensor bracket revision B",
		Status:      "released",
	})
	feature := postJSON[graph.Node](t, handler, "/api/v1/projects/"+project.ID+"/nodes", graph.CreateNodeInput{
		NodeType:    graph.NodeFeature,
		ExternalKey: "PRT-0008-B-WIDTH-03",
		Title:       "Width feature",
		Status:      "released",
	})
	_ = postJSON[graph.Edge](t, handler, "/api/v1/projects/"+project.ID+"/edges", graph.CreateEdgeInput{
		EdgeType:   graph.EdgeAllocatedTo,
		SrcNodeID:  feature.ID,
		DstNodeID:  requirement.ID,
		Confidence: 1,
	})
	route := postJSON[graph.ManufacturingRouteResponse](t, handler, "/api/v1/projects/"+project.ID+"/manufacturing-routes", graph.CreateManufacturingRouteInput{
		PartNodeID: part.ID,
		RouteKey:   "ROUTE-PRT-0008-B",
		Title:      "Bracket CNC route",
		Operations: []graph.CreateRouteOperationInput{
			{
				Sequence:         20,
				OperationType:    "cnc_milling",
				TargetTolerance:  "+/-0.05 mm",
				InspectionMethod: "CMM",
				FeatureNodeID:    feature.ID,
			},
		},
	})
	if len(route.Operations) != 1 || route.Operations[0].InspectionPlan == nil {
		t.Fatalf("route operation = %#v", route.Operations)
	}

	nominal := 25.0
	lower := -0.05
	upper := 0.05
	measured := 25.09
	_ = postJSON[graph.InspectionResultResponse](t, handler, "/api/v1/projects/"+project.ID+"/inspection-results", graph.CreateInspectionResultInput{
		InspectionPlanNodeID: route.Operations[0].InspectionPlan.ID,
		FeatureNodeID:        feature.ID,
		OperationNodeID:      route.Operations[0].Operation.ID,
		ResultKey:            "INS-0031-WIDTH-03",
		PartNumber:           "PRT-0008",
		Revision:             "B",
		FeatureID:            "WIDTH-03",
		Nominal:              &nominal,
		LowerTolerance:       &lower,
		UpperTolerance:       &upper,
		Measured:             &measured,
		Unit:                 "mm",
	})

	report := getJSON[graph.QualitySummaryReport](t, handler, "/api/v1/projects/"+project.ID+"/quality/summary")
	if report.Summary["failed_inspection_results"] != 1 {
		t.Fatalf("failed inspection count = %d, want 1; report=%#v", report.Summary["failed_inspection_results"], report)
	}
	if len(report.FailuresByPartRevision) != 1 || report.FailuresByPartRevision[0].NodeID != part.ID {
		t.Fatalf("part failures = %#v", report.FailuresByPartRevision)
	}
	if len(report.FailuresByFeature) != 1 || report.FailuresByFeature[0].NodeID != feature.ID {
		t.Fatalf("feature failures = %#v", report.FailuresByFeature)
	}
	if len(report.FailuresByOperation) != 1 || report.FailuresByOperation[0].NodeID != route.Operations[0].Operation.ID {
		t.Fatalf("operation failures = %#v", report.FailuresByOperation)
	}
	if len(report.FeatureInspectionCoverage) != 1 || report.FeatureInspectionCoverage[0].Coverage != graph.FeatureCoverageFailing {
		t.Fatalf("feature coverage = %#v", report.FeatureInspectionCoverage)
	}
	if len(report.RequirementsWithFailedInspections) != 1 || report.RequirementsWithFailedInspections[0].RequirementID != requirement.ID {
		t.Fatalf("failed requirements = %#v", report.RequirementsWithFailedInspections)
	}
	if report.RequirementsWithFailedInspections[0].OpenNonconformityCount != 1 {
		t.Fatalf("requirement nonconformity count = %d", report.RequirementsWithFailedInspections[0].OpenNonconformityCount)
	}
	if len(report.OpenNonconformities) != 1 || len(report.OpenNonconformities[0].TargetNodes) != 2 {
		t.Fatalf("open nonconformities = %#v", report.OpenNonconformities)
	}
}

func TestExportEndpointsAPI(t *testing.T) {
	st := store.NewMemoryStore()
	handler := New(config.API{}, st, slog.Default())

	org := postJSON[graph.Organization](t, handler, "/api/v1/orgs", graph.CreateOrganizationInput{
		Slug: "open-lab",
		Name: "Open Lab",
	})
	project := postJSON[graph.Project](t, handler, "/api/v1/projects", graph.CreateProjectInput{
		OrgID: org.ID,
		Key:   "DRONE",
		Name:  "Drone Mount",
	})
	requirement := postJSON[graph.Node](t, handler, "/api/v1/projects/"+project.ID+"/nodes", graph.CreateNodeInput{
		NodeType:    graph.NodeRequirement,
		ExternalKey: "REQ-LOAD-001",
		Title:       "Axial load",
		Status:      "approved",
	})
	part := postJSON[graph.Node](t, handler, "/api/v1/projects/"+project.ID+"/nodes", graph.CreateNodeInput{
		NodeType:    graph.NodePartRevision,
		ExternalKey: "PRT-0008-B",
		Title:       "Sensor bracket revision B",
		Status:      "released",
	})
	simulation := postJSON[graph.Node](t, handler, "/api/v1/projects/"+project.ID+"/nodes", graph.CreateNodeInput{
		NodeType:    graph.NodeSimulationRun,
		ExternalKey: "SIM-0017",
		Title:       "Static load simulation",
		Status:      "accepted",
	})
	result := postJSON[graph.Node](t, handler, "/api/v1/projects/"+project.ID+"/nodes", graph.CreateNodeInput{
		NodeType:    graph.NodeTestResult,
		ExternalKey: "TR-0017",
		Title:       "Static load result",
		Status:      "pass",
	})
	_ = postJSON[graph.Edge](t, handler, "/api/v1/projects/"+project.ID+"/edges", graph.CreateEdgeInput{
		EdgeType:   graph.EdgeSatisfies,
		SrcNodeID:  part.ID,
		DstNodeID:  requirement.ID,
		Confidence: 1,
	})
	_ = postJSON[graph.Edge](t, handler, "/api/v1/projects/"+project.ID+"/edges", graph.CreateEdgeInput{
		EdgeType:   graph.EdgeVerifiedBy,
		SrcNodeID:  requirement.ID,
		DstNodeID:  simulation.ID,
		Confidence: 1,
	})
	_ = postJSON[graph.Edge](t, handler, "/api/v1/projects/"+project.ID+"/edges", graph.CreateEdgeInput{
		EdgeType:   graph.EdgeEvidencedBy,
		SrcNodeID:  simulation.ID,
		DstNodeID:  result.ID,
		Confidence: 1,
	})
	baseline := postJSON[graph.Baseline](t, handler, "/api/v1/projects/"+project.ID+"/baselines", graph.CreateBaselineInput{
		Name:         "Design Review",
		BaselineType: "design_review",
	})
	artifact, err := st.CreateArtifact(context.Background(), graph.CreateArtifactInput{
		ProjectID:     project.ID,
		SHA256:        strings.Repeat("a", 64),
		ByteSize:      42,
		StorageBucket: "local",
		StorageKey:    "sha256/aa/bom.csv",
		ArtifactType:  "bom",
		FileName:      "bom.csv",
		ParserStatus:  "parsed",
		Metadata:      map[string]any{"source": "test"},
	})
	if err != nil {
		t.Fatalf("create artifact: %v", err)
	}

	traceability, traceabilityHeaders := getRaw(t, handler, "/api/v1/projects/"+project.ID+"/exports/traceability?format=csv")
	if !strings.Contains(traceabilityHeaders.Get("Content-Type"), "text/csv") {
		t.Fatalf("traceability content type = %s", traceabilityHeaders.Get("Content-Type"))
	}
	for _, needle := range []string{"requirement_id", "REQ-LOAD-001", "complete", "Static load result"} {
		if !strings.Contains(traceability, needle) {
			t.Fatalf("traceability export missing %q: %s", needle, traceability)
		}
	}

	graphExport, graphHeaders := getRaw(t, handler, "/api/v1/projects/"+project.ID+"/exports/graph?format=jsonl")
	if !strings.Contains(graphHeaders.Get("Content-Type"), "application/x-ndjson") {
		t.Fatalf("graph content type = %s", graphHeaders.Get("Content-Type"))
	}
	for _, needle := range []string{`"schema_version":"openedt.graph_export.v1"`, `"record_type":"node"`, `"record_type":"edge"`, "REQ-LOAD-001"} {
		if !strings.Contains(graphExport, needle) {
			t.Fatalf("graph export missing %q: %s", needle, graphExport)
		}
	}

	impactExport, impactHeaders := getRaw(t, handler, "/api/v1/projects/"+project.ID+"/exports/impact?start_node_id="+requirement.ID+"&format=markdown")
	if !strings.Contains(impactHeaders.Get("Content-Type"), "text/markdown") {
		t.Fatalf("impact content type = %s", impactHeaders.Get("Content-Type"))
	}
	for _, needle := range []string{"# Change Impact Report", "Axial load", "Static load simulation"} {
		if !strings.Contains(impactExport, needle) {
			t.Fatalf("impact export missing %q: %s", needle, impactExport)
		}
	}

	artifactExport, artifactHeaders := getRaw(t, handler, "/api/v1/projects/"+project.ID+"/exports/artifacts")
	if !strings.Contains(artifactHeaders.Get("Content-Type"), "application/json") {
		t.Fatalf("artifact content type = %s", artifactHeaders.Get("Content-Type"))
	}
	for _, needle := range []string{"openedt.artifact_manifest.v1", artifact.ID, artifact.BlobID, "bom.csv"} {
		if !strings.Contains(artifactExport, needle) {
			t.Fatalf("artifact export missing %q: %s", needle, artifactExport)
		}
	}

	baselineExport, baselineHeaders := getRaw(t, handler, "/api/v1/projects/"+project.ID+"/exports/baselines")
	if !strings.Contains(baselineHeaders.Get("Content-Type"), "application/json") {
		t.Fatalf("baseline content type = %s", baselineHeaders.Get("Content-Type"))
	}
	for _, needle := range []string{"openedt.baseline_manifest.v1", baseline.ID, "Design Review", "baseline_items"} {
		if !strings.Contains(baselineExport, needle) {
			t.Fatalf("baseline export missing %q: %s", needle, baselineExport)
		}
	}
}

func TestProjectAPIKeyLifecycleAndBearerAuth(t *testing.T) {
	st := store.NewMemoryStore()
	handler := New(config.API{}, st, slog.Default())

	org := postJSON[graph.Organization](t, handler, "/api/v1/orgs", graph.CreateOrganizationInput{
		Slug: "open-lab",
		Name: "Open Lab",
	})
	project := postJSON[graph.Project](t, handler, "/api/v1/projects", graph.CreateProjectInput{
		OrgID: org.ID,
		Key:   "DRONE",
		Name:  "Drone Mount",
	})
	response := postJSON[graph.CreateProjectAPIKeyResponse](t, handler, "/api/v1/projects/"+project.ID+"/api-keys", graph.CreateProjectAPIKeyInput{
		Name:   "Read-only integration",
		Scopes: []string{"project.read"},
	})
	if response.APIKey == nil || response.APIKey.ID == "" {
		t.Fatalf("api key response = %#v", response)
	}
	if !strings.HasPrefix(response.Token, "oedt_") {
		t.Fatalf("token prefix = %q", response.Token)
	}

	projectWithKey := getJSONBearer[graph.Project](t, handler, "/api/v1/projects/"+project.ID, response.Token)
	if projectWithKey.ID != project.ID {
		t.Fatalf("bearer project id = %s, want %s", projectWithKey.ID, project.ID)
	}

	body, err := json.Marshal(graph.CreateNodeInput{
		NodeType: graph.NodeRequirement,
		Title:    "API key cannot write",
		Status:   "draft",
	})
	if err != nil {
		t.Fatal(err)
	}
	writeReq := httptest.NewRequest(http.MethodPost, "/api/v1/projects/"+project.ID+"/nodes", bytes.NewReader(body))
	writeReq.Header.Set("Content-Type", "application/json")
	writeReq.Header.Set("Authorization", "Bearer "+response.Token)
	writeRec := httptest.NewRecorder()
	handler.ServeHTTP(writeRec, writeReq)
	if writeRec.Code != http.StatusForbidden {
		t.Fatalf("bearer write returned %d: %s", writeRec.Code, writeRec.Body.String())
	}

	type apiKeyList struct {
		APIKeys []*graph.APIKey `json:"api_keys"`
	}
	keys := getJSON[apiKeyList](t, handler, "/api/v1/projects/"+project.ID+"/api-keys")
	if len(keys.APIKeys) != 1 || keys.APIKeys[0].ID != response.APIKey.ID {
		t.Fatalf("api keys = %#v", keys.APIKeys)
	}
	if keys.APIKeys[0].RevokedAt != nil {
		t.Fatalf("new key was revoked: %#v", keys.APIKeys[0])
	}

	revoked := deleteJSON[graph.APIKey](t, handler, "/api/v1/projects/"+project.ID+"/api-keys/"+response.APIKey.ID)
	if revoked.RevokedAt == nil {
		t.Fatalf("revoked key missing revoked_at: %#v", revoked)
	}
	revokedReq := httptest.NewRequest(http.MethodGet, "/api/v1/projects/"+project.ID, nil)
	revokedReq.Header.Set("Authorization", "Bearer "+response.Token)
	revokedRec := httptest.NewRecorder()
	handler.ServeHTTP(revokedRec, revokedReq)
	if revokedRec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked bearer returned %d: %s", revokedRec.Code, revokedRec.Body.String())
	}
}

func TestParserJobAPIRequiresParserEnqueuePermission(t *testing.T) {
	st := store.NewMemoryStore()
	handler := New(config.API{ArtifactStoragePath: t.TempDir(), MaxUploadBytes: 1 << 20}, st, slog.Default())
	project := createTestProject(t, handler)
	_ = postJSON[graph.ProjectMember](t, handler, "/api/v1/projects/"+project.ID+"/members", graph.AddProjectMemberRequest{
		UserID:      testEngineerID,
		Email:       "engineer@openedt.local",
		DisplayName: "OpenEDT Engineer",
		Role:        "engineer",
	})

	input := graph.CreateParserJobInput{
		PluginScriptPath: "plugins/csv_bom/csv_bom.py",
		InputPath:        "examples/design-to-inspection-demo/artifacts/bom.csv",
		Interpreter:      "python",
	}
	forbiddenBody, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	forbiddenReq := httptest.NewRequest(http.MethodPost, "/api/v1/projects/"+project.ID+"/parser-jobs", bytes.NewReader(forbiddenBody))
	forbiddenReq.Header.Set("Content-Type", "application/json")
	addDevAuth(forbiddenReq, testEngineerID, "engineer@openedt.local", "OpenEDT Engineer")
	forbiddenRec := httptest.NewRecorder()
	handler.ServeHTTP(forbiddenRec, forbiddenReq)
	if forbiddenRec.Code != http.StatusForbidden {
		t.Fatalf("engineer enqueue returned %d: %s", forbiddenRec.Code, forbiddenRec.Body.String())
	}

	job := postJSON[graph.Job](t, handler, "/api/v1/projects/"+project.ID+"/parser-jobs", input)
	if job.JobType != "parser.run" || job.Status != "queued" {
		t.Fatalf("parser job = %#v", job)
	}
	if job.Payload["plugin_script_path"] != input.PluginScriptPath || job.Payload["input_path"] != input.InputPath {
		t.Fatalf("parser job payload = %#v", job.Payload)
	}

	artifactRec := uploadArtifact(t, handler, project.ID, "bom.csv", []byte("part_number,name,quantity\nPRT-0009,Spacer,1\n"), "bom")
	if artifactRec.Code != http.StatusCreated {
		t.Fatalf("artifact upload returned %d: %s", artifactRec.Code, artifactRec.Body.String())
	}
	var artifact graph.Artifact
	if err := json.NewDecoder(artifactRec.Body).Decode(&artifact); err != nil {
		t.Fatalf("decode artifact: %v", err)
	}
	artifactJob := postJSON[graph.Job](t, handler, "/api/v1/projects/"+project.ID+"/parser-jobs", graph.CreateParserJobInput{
		PluginScriptPath: "plugins/csv_bom/csv_bom.py",
		ArtifactID:       artifact.ID,
		Interpreter:      "python",
	})
	if artifactJob.JobType != "parser.run" || artifactJob.Payload["artifact_id"] != artifact.ID {
		t.Fatalf("artifact parser job = %#v", artifactJob)
	}
	if _, ok := artifactJob.Payload["input_path"]; ok {
		t.Fatalf("artifact parser job should defer input_path resolution to worker: %#v", artifactJob.Payload)
	}

	type jobList struct {
		Jobs []*graph.Job `json:"jobs"`
	}
	list := getJSON[jobList](t, handler, "/api/v1/projects/"+project.ID+"/parser-jobs")
	if len(list.Jobs) != 2 {
		t.Fatalf("jobs = %#v", list.Jobs)
	}

	keyResponse := postJSON[graph.CreateProjectAPIKeyResponse](t, handler, "/api/v1/projects/"+project.ID+"/api-keys", graph.CreateProjectAPIKeyInput{
		Name:   "Parser bot",
		Scopes: []string{"parser.enqueue"},
	})
	keyJob := postJSONBearer[graph.Job](t, handler, "/api/v1/projects/"+project.ID+"/parser-jobs", input, keyResponse.Token)
	if keyJob.ID == "" || keyJob.JobType != "parser.run" {
		t.Fatalf("parser API key job = %#v", keyJob)
	}

	audit := getJSON[struct {
		Events []graph.AuditEvent `json:"events"`
	}](t, handler, "/api/v1/projects/"+project.ID+"/audit-events")
	found := false
	for _, event := range audit.Events {
		if event.Action == "parser.job.enqueue" && (event.ResourceID == job.ID || event.ResourceID == keyJob.ID) {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing parser.job.enqueue audit event in %#v", audit.Events)
	}
}

func TestWebhookAPIRequiresManagePermissionAndEnqueuesTriggerJobs(t *testing.T) {
	st := store.NewMemoryStore()
	handler := New(config.API{}, st, slog.Default())
	project := createTestProject(t, handler)
	_ = postJSON[graph.ProjectMember](t, handler, "/api/v1/projects/"+project.ID+"/members", graph.AddProjectMemberRequest{
		UserID:      testEngineerID,
		Email:       "engineer@openedt.local",
		DisplayName: "OpenEDT Engineer",
		Role:        "engineer",
	})

	forbiddenBody, err := json.Marshal(graph.CreateWebhookSubscriptionInput{
		EventType: graph.WebhookEventBaselineCreated,
		TargetURL: "https://hooks.example.test/openedt",
		Secret:    "0123456789abcdef",
	})
	if err != nil {
		t.Fatal(err)
	}
	forbiddenReq := httptest.NewRequest(http.MethodPost, "/api/v1/projects/"+project.ID+"/webhooks", bytes.NewReader(forbiddenBody))
	forbiddenReq.Header.Set("Content-Type", "application/json")
	addDevAuth(forbiddenReq, testEngineerID, "engineer@openedt.local", "OpenEDT Engineer")
	forbiddenRec := httptest.NewRecorder()
	handler.ServeHTTP(forbiddenRec, forbiddenReq)
	if forbiddenRec.Code != http.StatusForbidden {
		t.Fatalf("engineer webhook create returned %d: %s", forbiddenRec.Code, forbiddenRec.Body.String())
	}

	baselineHook := postJSON[graph.WebhookSubscription](t, handler, "/api/v1/projects/"+project.ID+"/webhooks", graph.CreateWebhookSubscriptionInput{
		EventType: graph.WebhookEventBaselineCreated,
		TargetURL: "https://hooks.example.test/baseline",
		Secret:    "0123456789abcdef",
	})
	if !baselineHook.HasSecret {
		t.Fatalf("baseline hook = %#v", baselineHook)
	}
	impactHook := postJSON[graph.WebhookSubscription](t, handler, "/api/v1/projects/"+project.ID+"/webhooks", graph.CreateWebhookSubscriptionInput{
		EventType: graph.WebhookEventImpactCompleted,
		TargetURL: "https://hooks.example.test/impact",
	})
	if impactHook.HasSecret {
		t.Fatalf("impact hook unexpectedly has secret: %#v", impactHook)
	}
	keyResponse := postJSON[graph.CreateProjectAPIKeyResponse](t, handler, "/api/v1/projects/"+project.ID+"/api-keys", graph.CreateProjectAPIKeyInput{
		Name:   "Webhook bot",
		Scopes: []string{"webhook.manage"},
	})
	importHook := postJSONBearer[graph.WebhookSubscription](t, handler, "/api/v1/projects/"+project.ID+"/webhooks", graph.CreateWebhookSubscriptionInput{
		EventType: graph.WebhookEventImportCommitted,
		TargetURL: "https://hooks.example.test/import",
	}, keyResponse.Token)
	if importHook.ID == "" || importHook.EventType != graph.WebhookEventImportCommitted {
		t.Fatalf("import hook = %#v", importHook)
	}

	list := getJSON[struct {
		Webhooks []*graph.WebhookSubscription `json:"webhooks"`
	}](t, handler, "/api/v1/projects/"+project.ID+"/webhooks")
	if len(list.Webhooks) != 3 {
		t.Fatalf("webhooks = %#v", list.Webhooks)
	}

	requirement := postJSON[graph.Node](t, handler, "/api/v1/projects/"+project.ID+"/nodes", graph.CreateNodeInput{
		NodeType:    graph.NodeRequirement,
		ExternalKey: "REQ-LOAD-001",
		Title:       "Axial load",
		Status:      "approved",
	})
	_ = postJSON[graph.Baseline](t, handler, "/api/v1/projects/"+project.ID+"/baselines", graph.CreateBaselineInput{
		Name:         "Design Review",
		BaselineType: "design_review",
	})
	_ = postJSON[graph.ImpactResponse](t, handler, "/api/v1/projects/"+project.ID+"/impact", graph.ImpactRequest{
		StartNodeID: requirement.ID,
		MaxDepth:    1,
	})
	imported := manifest.ImportManifest{
		SchemaVersion:   manifest.SchemaVersion,
		Parser:          manifest.ParserInfo{Name: "csv_bom", Version: "0.1.0"},
		SourceArtifacts: []manifest.SourceArtifact{},
		Nodes: []manifest.Node{{
			ExternalKey: "PRT-0009-A",
			NodeType:    graph.NodePartRevision,
			Title:       "Spacer revision A",
			Status:      "prototype",
		}},
		Edges: []manifest.Edge{},
	}
	preview := postJSON[manifest.ImportPreview](t, handler, "/api/v1/projects/"+project.ID+"/imports", imported)
	_ = postJSON[manifest.ImportCommitResponse](t, handler, "/api/v1/projects/"+project.ID+"/imports/"+preview.ID+"/commit", map[string]any{})

	jobs, err := st.ListProjectJobs(context.Background(), project.ID, graph.JobTypeWebhookDeliver, 10)
	if err != nil {
		t.Fatalf("list webhook jobs: %v", err)
	}
	if len(jobs) != 3 {
		t.Fatalf("webhook jobs = %#v", jobs)
	}
	eventTypes := map[string]bool{}
	for _, job := range jobs {
		event, ok := job.Payload["event"].(map[string]any)
		if !ok {
			t.Fatalf("webhook job payload missing event: %#v", job.Payload)
		}
		eventType, ok := event["event_type"].(string)
		if !ok {
			t.Fatalf("webhook job event_type missing: %#v", event)
		}
		eventTypes[eventType] = true
	}
	for _, eventType := range []string{graph.WebhookEventBaselineCreated, graph.WebhookEventImpactCompleted, graph.WebhookEventImportCommitted} {
		if !eventTypes[eventType] {
			t.Fatalf("missing webhook event job %q in %#v", eventType, eventTypes)
		}
	}

	archived := deleteJSON[graph.WebhookSubscription](t, handler, "/api/v1/projects/"+project.ID+"/webhooks/"+baselineHook.ID)
	if archived.ArchivedAt == nil {
		t.Fatalf("archived webhook missing archived_at: %#v", archived)
	}
	_ = postJSON[graph.Baseline](t, handler, "/api/v1/projects/"+project.ID+"/baselines", graph.CreateBaselineInput{
		Name:         "Second Design Review",
		BaselineType: "design_review",
	})
	jobsAfterArchive, err := st.ListProjectJobs(context.Background(), project.ID, graph.JobTypeWebhookDeliver, 10)
	if err != nil {
		t.Fatalf("list webhook jobs after archive: %v", err)
	}
	if len(jobsAfterArchive) != len(jobs) {
		t.Fatalf("archived baseline hook still enqueued deliveries: before=%d after=%d", len(jobs), len(jobsAfterArchive))
	}

	audit := getJSON[struct {
		Events []graph.AuditEvent `json:"events"`
	}](t, handler, "/api/v1/projects/"+project.ID+"/audit-events")
	actions := map[string]bool{}
	for _, event := range audit.Events {
		actions[event.Action] = true
	}
	for _, action := range []string{"webhook.create", "webhook.archive"} {
		if !actions[action] {
			t.Fatalf("missing webhook audit action %q in %#v", action, actions)
		}
	}
}

func TestOrganizationMemberAdminAPI(t *testing.T) {
	st := store.NewMemoryStore()
	handler := New(config.API{}, st, slog.Default())

	org := postJSON[graph.Organization](t, handler, "/api/v1/orgs", graph.CreateOrganizationInput{
		Slug: "open-lab",
		Name: "Open Lab",
	})
	type orgMemberList struct {
		Members []*graph.OrganizationMember `json:"members"`
	}
	initial := getJSON[orgMemberList](t, handler, "/api/v1/orgs/"+org.ID+"/members")
	if len(initial.Members) != 1 || initial.Members[0].UserID != testActorID || initial.Members[0].Role != "owner" {
		t.Fatalf("initial org members = %#v", initial.Members)
	}

	admin := postJSON[graph.OrganizationMember](t, handler, "/api/v1/orgs/"+org.ID+"/members", graph.AddOrganizationMemberRequest{
		UserID:      testViewerID,
		Email:       "admin@openedt.local",
		DisplayName: "OpenEDT Admin",
		Role:        "admin",
	})
	if admin.OrgID != org.ID || admin.UserID != testViewerID || admin.Role != "admin" {
		t.Fatalf("admin member = %#v", admin)
	}
	_ = postJSON[graph.OrganizationMember](t, handler, "/api/v1/orgs/"+org.ID+"/members", graph.AddOrganizationMemberRequest{
		UserID:      testEngineerID,
		Email:       "engineer@openedt.local",
		DisplayName: "OpenEDT Engineer",
		Role:        "engineer",
	})
	members := getJSON[orgMemberList](t, handler, "/api/v1/orgs/"+org.ID+"/members")
	rolesByUser := map[string]string{}
	for _, member := range members.Members {
		rolesByUser[member.UserID] = member.Role
	}
	if rolesByUser[testActorID] != "owner" || rolesByUser[testViewerID] != "admin" || rolesByUser[testEngineerID] != "engineer" {
		t.Fatalf("org member roles = %#v", rolesByUser)
	}

	project := postJSONAs[graph.Project](t, handler, "/api/v1/projects", graph.CreateProjectInput{
		OrgID: org.ID,
		Key:   "DRONE",
		Name:  "Drone Mount",
	}, testViewerID, "admin@openedt.local", "OpenEDT Admin")
	if project.OrgID != org.ID {
		t.Fatalf("admin-created project org = %s, want %s", project.OrgID, org.ID)
	}

	forbiddenReq := httptest.NewRequest(http.MethodGet, "/api/v1/orgs/"+org.ID+"/members", nil)
	addDevAuth(forbiddenReq, testEngineerID, "engineer@openedt.local", "OpenEDT Engineer")
	forbiddenRec := httptest.NewRecorder()
	handler.ServeHTTP(forbiddenRec, forbiddenReq)
	if forbiddenRec.Code != http.StatusForbidden {
		t.Fatalf("engineer list org members returned %d: %s", forbiddenRec.Code, forbiddenRec.Body.String())
	}

	audit := getJSONAs[struct {
		Events []graph.AuditEvent `json:"events"`
	}](t, handler, "/api/v1/orgs/"+org.ID+"/audit-events", testViewerID, "admin@openedt.local", "OpenEDT Admin")
	actions := map[string]bool{}
	for _, event := range audit.Events {
		actions[event.Action] = true
		if event.OrgID != org.ID {
			t.Fatalf("org audit event org = %s, want %s", event.OrgID, org.ID)
		}
	}
	for _, action := range []string{"organization.create", "organization.member.add", "project.create"} {
		if !actions[action] {
			t.Fatalf("missing org audit action %q in %#v", action, actions)
		}
	}

	forbiddenAuditReq := httptest.NewRequest(http.MethodGet, "/api/v1/orgs/"+org.ID+"/audit-events", nil)
	addDevAuth(forbiddenAuditReq, testEngineerID, "engineer@openedt.local", "OpenEDT Engineer")
	forbiddenAuditRec := httptest.NewRecorder()
	handler.ServeHTTP(forbiddenAuditRec, forbiddenAuditReq)
	if forbiddenAuditRec.Code != http.StatusForbidden {
		t.Fatalf("engineer list org audit returned %d: %s", forbiddenAuditRec.Code, forbiddenAuditRec.Body.String())
	}
}

func TestOIDCBearerAuthCreatesActorAndKeepsAPIKeysWorking(t *testing.T) {
	st := store.NewMemoryStore()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate oidc key: %v", err)
	}
	const kid = "test-key-1"
	jwksServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(testJWKS(key, kid)); err != nil {
			t.Fatalf("encode jwks: %v", err)
		}
	}))
	defer jwksServer.Close()

	const issuer = "https://issuer.openedt.test"
	const audience = "openedt-api"
	handler := New(config.API{
		AuthMode:         "oidc",
		OIDCIssuer:       issuer,
		OIDCAudience:     audience,
		OIDCJWKSURL:      jwksServer.URL,
		OIDCJWKSCacheTTL: time.Minute,
		OIDCClockSkew:    time.Minute,
	}, st, slog.Default())

	missingBearerReq := httptest.NewRequest(http.MethodPost, "/api/v1/orgs", strings.NewReader(`{"slug":"open-lab","name":"Open Lab"}`))
	missingBearerReq.Header.Set("Content-Type", "application/json")
	addDevAuth(missingBearerReq, testActorID, testActorEmail, testActorName)
	missingBearerRec := httptest.NewRecorder()
	handler.ServeHTTP(missingBearerRec, missingBearerReq)
	if missingBearerRec.Code != http.StatusUnauthorized {
		t.Fatalf("missing oidc bearer returned %d: %s", missingBearerRec.Code, missingBearerRec.Body.String())
	}

	token := signTestOIDCToken(t, key, kid, map[string]any{
		"iss":                issuer,
		"sub":                "auth0|owner-1",
		"aud":                []string{audience},
		"exp":                time.Now().Add(time.Hour).Unix(),
		"iat":                time.Now().Add(-time.Minute).Unix(),
		"email":              "owner@example.com",
		"name":               "OIDC Owner",
		"preferred_username": "owner",
	})
	org := postJSONBearer[graph.Organization](t, handler, "/api/v1/orgs", graph.CreateOrganizationInput{
		Slug: "open-lab",
		Name: "Open Lab",
	}, token)
	project := postJSONBearer[graph.Project](t, handler, "/api/v1/projects", graph.CreateProjectInput{
		OrgID: org.ID,
		Key:   "DRONE",
		Name:  "Drone Mount",
	}, token)
	fetched := getJSONBearer[graph.Project](t, handler, "/api/v1/projects/"+project.ID, token)
	if fetched.ID != project.ID {
		t.Fatalf("oidc project id = %s, want %s", fetched.ID, project.ID)
	}

	apiKeyResponse := postJSONBearer[graph.CreateProjectAPIKeyResponse](t, handler, "/api/v1/projects/"+project.ID+"/api-keys", graph.CreateProjectAPIKeyInput{
		Name:   "Read-only integration",
		Scopes: []string{"project.read"},
	}, token)
	if apiKeyResponse.Token == "" {
		t.Fatalf("api key token was empty")
	}
	projectWithAPIKey := getJSONBearer[graph.Project](t, handler, "/api/v1/projects/"+project.ID, apiKeyResponse.Token)
	if projectWithAPIKey.ID != project.ID {
		t.Fatalf("api key project id = %s, want %s", projectWithAPIKey.ID, project.ID)
	}

	badAudienceToken := signTestOIDCToken(t, key, kid, map[string]any{
		"iss": issuer,
		"sub": "auth0|owner-1",
		"aud": []string{"wrong-audience"},
		"exp": time.Now().Add(time.Hour).Unix(),
	})
	badReq := httptest.NewRequest(http.MethodGet, "/api/v1/projects/"+project.ID, nil)
	badReq.Header.Set("Authorization", "Bearer "+badAudienceToken)
	badRec := httptest.NewRecorder()
	handler.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusUnauthorized {
		t.Fatalf("bad audience returned %d: %s", badRec.Code, badRec.Body.String())
	}
}

func TestRBACRequiresActorAndProjectRole(t *testing.T) {
	st := store.NewMemoryStore()
	handler := New(config.API{}, st, slog.Default())

	missingActorReq := httptest.NewRequest(http.MethodPost, "/api/v1/orgs", bytes.NewReader([]byte(`{"slug":"open-lab","name":"Open Lab"}`)))
	missingActorReq.Header.Set("Content-Type", "application/json")
	missingActorRec := httptest.NewRecorder()
	handler.ServeHTTP(missingActorRec, missingActorReq)
	if missingActorRec.Code != http.StatusUnauthorized {
		t.Fatalf("missing actor returned %d: %s", missingActorRec.Code, missingActorRec.Body.String())
	}

	org := postJSON[graph.Organization](t, handler, "/api/v1/orgs", graph.CreateOrganizationInput{
		Slug: "open-lab",
		Name: "Open Lab",
	})
	project := postJSON[graph.Project](t, handler, "/api/v1/projects", graph.CreateProjectInput{
		OrgID: org.ID,
		Key:   "DRONE",
		Name:  "Drone Mount",
	})
	_ = postJSON[graph.ProjectMember](t, handler, "/api/v1/projects/"+project.ID+"/members", graph.AddProjectMemberRequest{
		UserID:      testViewerID,
		Email:       "viewer@openedt.local",
		DisplayName: "OpenEDT Viewer",
		Role:        "viewer",
	})

	viewerProject := getJSONAs[graph.Project](t, handler, "/api/v1/projects/"+project.ID, testViewerID, "viewer@openedt.local", "OpenEDT Viewer")
	if viewerProject.ID != project.ID {
		t.Fatalf("viewer project id = %s, want %s", viewerProject.ID, project.ID)
	}

	body, err := json.Marshal(graph.CreateNodeInput{
		NodeType: graph.NodeRequirement,
		Title:    "Read-only users cannot create",
		Status:   "draft",
	})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/projects/"+project.ID+"/nodes", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	addDevAuth(req, testViewerID, "viewer@openedt.local", "OpenEDT Viewer")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("viewer create returned %d: %s", rec.Code, rec.Body.String())
	}
}

func postJSON[T any](t *testing.T, handler http.Handler, path string, payload any) T {
	t.Helper()
	return postJSONAs[T](t, handler, path, payload, testActorID, testActorEmail, testActorName)
}

func postJSONAs[T any](t *testing.T, handler http.Handler, path string, payload any, actorID string, actorEmail string, actorName string) T {
	t.Helper()
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	addDevAuth(req, actorID, actorEmail, actorName)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code < 200 || rec.Code >= 300 {
		t.Fatalf("POST %s returned %d: %s", path, rec.Code, rec.Body.String())
	}
	var out T
	if err := json.NewDecoder(rec.Body).Decode(&out); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return out
}

func postJSONBearer[T any](t *testing.T, handler http.Handler, path string, payload any, token string) T {
	t.Helper()
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code < 200 || rec.Code >= 300 {
		t.Fatalf("POST %s returned %d: %s", path, rec.Code, rec.Body.String())
	}
	var out T
	if err := json.NewDecoder(rec.Body).Decode(&out); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return out
}

func patchJSON[T any](t *testing.T, handler http.Handler, path string, payload any) T {
	t.Helper()
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPatch, path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	addDevAuth(req, testActorID, testActorEmail, testActorName)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code < 200 || rec.Code >= 300 {
		t.Fatalf("PATCH %s returned %d: %s", path, rec.Code, rec.Body.String())
	}
	var out T
	if err := json.NewDecoder(rec.Body).Decode(&out); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return out
}

func getJSON[T any](t *testing.T, handler http.Handler, path string) T {
	t.Helper()
	return getJSONAs[T](t, handler, path, testActorID, testActorEmail, testActorName)
}

func getJSONAs[T any](t *testing.T, handler http.Handler, path string, actorID string, actorEmail string, actorName string) T {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	addDevAuth(req, actorID, actorEmail, actorName)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code < 200 || rec.Code >= 300 {
		t.Fatalf("GET %s returned %d: %s", path, rec.Code, rec.Body.String())
	}
	var out T
	if err := json.NewDecoder(rec.Body).Decode(&out); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return out
}

func getJSONBearer[T any](t *testing.T, handler http.Handler, path string, token string) T {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code < 200 || rec.Code >= 300 {
		t.Fatalf("GET %s returned %d: %s", path, rec.Code, rec.Body.String())
	}
	var out T
	if err := json.NewDecoder(rec.Body).Decode(&out); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return out
}

func deleteJSON[T any](t *testing.T, handler http.Handler, path string) T {
	t.Helper()
	req := httptest.NewRequest(http.MethodDelete, path, nil)
	addDevAuth(req, testActorID, testActorEmail, testActorName)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code < 200 || rec.Code >= 300 {
		t.Fatalf("DELETE %s returned %d: %s", path, rec.Code, rec.Body.String())
	}
	var out T
	if err := json.NewDecoder(rec.Body).Decode(&out); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return out
}

func createTestProject(t *testing.T, handler http.Handler) graph.Project {
	t.Helper()
	org := postJSON[graph.Organization](t, handler, "/api/v1/orgs", graph.CreateOrganizationInput{
		Slug: "open-lab",
		Name: "Open Lab",
	})
	return postJSON[graph.Project](t, handler, "/api/v1/projects", graph.CreateProjectInput{
		OrgID: org.ID,
		Key:   "DRONE",
		Name:  "Drone Mount",
	})
}

func uploadArtifact(t *testing.T, handler http.Handler, projectID string, fileName string, content []byte, artifactType string) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if artifactType != "" {
		if err := writer.WriteField("artifact_type", artifactType); err != nil {
			t.Fatal(err)
		}
	}
	part, err := writer.CreateFormFile("file", fileName)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/projects/"+projectID+"/artifacts", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	addDevAuth(req, testActorID, testActorEmail, testActorName)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func getRaw(t *testing.T, handler http.Handler, path string) (string, http.Header) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	addDevAuth(req, testActorID, testActorEmail, testActorName)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code < 200 || rec.Code >= 300 {
		t.Fatalf("GET %s returned %d: %s", path, rec.Code, rec.Body.String())
	}
	return rec.Body.String(), rec.Header()
}

func addDevAuth(req *http.Request, actorID string, actorEmail string, actorName string) {
	req.Header.Set(headerActorID, actorID)
	req.Header.Set(headerActorEmail, actorEmail)
	req.Header.Set(headerActorName, actorName)
}

func signTestOIDCToken(t *testing.T, key *rsa.PrivateKey, kid string, claims map[string]any) string {
	t.Helper()
	header := map[string]any{"alg": "RS256", "kid": kid, "typ": "JWT"}
	headerPart := encodeJWTPart(t, header)
	claimsPart := encodeJWTPart(t, claims)
	signed := []byte(headerPart + "." + claimsPart)
	digest := sha256.Sum256(signed)
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatalf("sign jwt: %v", err)
	}
	return headerPart + "." + claimsPart + "." + base64.RawURLEncoding.EncodeToString(signature)
}

func encodeJWTPart(t *testing.T, value any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal jwt part: %v", err)
	}
	return base64.RawURLEncoding.EncodeToString(raw)
}

func testJWKS(key *rsa.PrivateKey, kid string) jwksDocument {
	exponent := big.NewInt(int64(key.PublicKey.E)).Bytes()
	return jwksDocument{Keys: []jwkKey{{
		KeyType:   "RSA",
		KeyID:     kid,
		Use:       "sig",
		Algorithm: "RS256",
		Modulus:   base64.RawURLEncoding.EncodeToString(key.PublicKey.N.Bytes()),
		Exponent:  base64.RawURLEncoding.EncodeToString(exponent),
	}}}
}
