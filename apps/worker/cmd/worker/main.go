package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/openedt/openedt/internal/artifacts"
	"github.com/openedt/openedt/internal/config"
	"github.com/openedt/openedt/internal/dbmigrate"
	"github.com/openedt/openedt/internal/graph"
	"github.com/openedt/openedt/internal/jobs"
	"github.com/openedt/openedt/internal/manifest"
	"github.com/openedt/openedt/internal/pluginsandbox"
	"github.com/openedt/openedt/internal/store"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	cfg := config.LoadWorker()
	if cfg.DatabaseURL == "" {
		logger.Error("DATABASE_URL is required for the worker")
		os.Exit(1)
	}
	if err := validateWorkerJobTypes(cfg.JobTypes); err != nil {
		logger.Error("invalid worker job type configuration", "error", err)
		os.Exit(1)
	}
	startupCtx, cancel := context.WithTimeout(context.Background(), cfg.MigrationTimeout)
	defer cancel()

	result, err := dbmigrate.ApplyURL(startupCtx, cfg.DatabaseURL)
	if err != nil {
		logger.Error("apply database migrations", "error", err)
		os.Exit(1)
	}
	if len(result.Applied) > 0 {
		logger.Info("database_migrations_applied", "count", len(result.Applied), "current_version", result.CurrentVersion)
	}

	db, err := jobs.Open(cfg.DatabaseURL)
	if err != nil {
		logger.Error("open database", "error", err)
		os.Exit(1)
	}
	defer db.Close()
	graphStore, err := store.OpenSQL(startupCtx, cfg.DatabaseURL)
	if err != nil {
		logger.Error("open graph store", "error", err)
		os.Exit(1)
	}
	defer graphStore.Close()
	blobStore, err := artifacts.NewBlobStore(artifacts.BlobStoreConfig{
		Backend:        cfg.ArtifactStorageBackend,
		LocalPath:      cfg.ArtifactStoragePath,
		S3Endpoint:     cfg.ArtifactS3Endpoint,
		S3AccessKey:    cfg.ArtifactS3AccessKey,
		S3SecretKey:    cfg.ArtifactS3SecretKey,
		S3Bucket:       cfg.ArtifactS3Bucket,
		S3Region:       cfg.ArtifactS3Region,
		S3UseSSL:       cfg.ArtifactS3UseSSL,
		S3BucketLookup: cfg.ArtifactS3BucketLookup,
	})
	if err != nil {
		logger.Error("configure artifact storage", "error", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	ticker := time.NewTicker(cfg.PollInterval)
	defer ticker.Stop()
	logger.Info("openedt_worker_starting", "worker_id", cfg.WorkerID, "job_types", cfg.JobTypes)

	for {
		if err := poll(ctx, db, graphStore, blobStore, cfg, logger); err != nil {
			logger.Error("poll jobs", "error", err)
		}
		select {
		case <-ctx.Done():
			logger.Info("openedt_worker_stopping")
			return
		case <-ticker.C:
		}
	}
}

func poll(ctx context.Context, db *sql.DB, graphStore store.GraphStore, blobStore artifacts.BlobStore, cfg config.Worker, logger *slog.Logger) error {
	job, err := jobs.ClaimTypes(ctx, db, cfg.WorkerID, cfg.JobTypes)
	if err != nil || job == nil {
		return err
	}
	logger.Info("job_claimed", "job_id", job.ID, "job_type", job.JobType, "project_id", job.ProjectID)

	var completionPayload []byte
	var handlerErr error
	switch job.JobType {
	case pluginsandbox.JobTypeParserRun:
		completionPayload, handlerErr = handleParserRun(ctx, graphStore, blobStore, cfg, job, logger)
	case graph.JobTypeWebhookDeliver:
		handlerErr = handleWebhookDeliver(ctx, job, logger)
	default:
		handlerErr = fmt.Errorf("no worker handler registered for job type %s", job.JobType)
	}
	if handlerErr != nil {
		if err := jobs.Fail(ctx, db, job.ID, handlerErr.Error()); err != nil {
			return err
		}
		return nil
	}
	if len(completionPayload) > 0 {
		return jobs.CompleteWithPayload(ctx, db, job.ID, completionPayload)
	}
	if err := jobs.Complete(ctx, db, job.ID); err != nil {
		return err
	}
	return nil
}

func validateWorkerJobTypes(jobTypes []string) error {
	if len(jobTypes) == 0 {
		return errors.New("OPENEDT_WORKER_JOB_TYPES must include at least one supported job type")
	}
	for _, jobType := range jobTypes {
		switch jobType {
		case pluginsandbox.JobTypeParserRun, graph.JobTypeWebhookDeliver:
		default:
			return fmt.Errorf("unsupported job type %q", jobType)
		}
	}
	return nil
}

func handleParserRun(ctx context.Context, graphStore store.GraphStore, blobStore artifacts.BlobStore, cfg config.Worker, job *jobs.Job, logger *slog.Logger) ([]byte, error) {
	if job.ProjectID == "" {
		return nil, fmt.Errorf("%s job requires project_id", pluginsandbox.JobTypeParserRun)
	}
	var payload pluginsandbox.ParserJobPayload
	if err := json.Unmarshal(job.Payload, &payload); err != nil {
		return nil, fmt.Errorf("decode parser job payload: %w", err)
	}
	input, err := resolveParserInput(ctx, graphStore, blobStore, job.ProjectID, payload)
	if err != nil {
		return nil, err
	}
	if input.Cleanup != nil {
		defer input.Cleanup()
	}
	outputDir, err := os.MkdirTemp("", "openedt-parser-output-")
	if err != nil {
		return nil, fmt.Errorf("create parser output directory: %w", err)
	}
	defer os.RemoveAll(outputDir)

	outputPath := filepath.Join(outputDir, "manifest.json")
	imported, result, err := pluginsandbox.RunManifest(ctx, sandboxConfigFromWorker(cfg), pluginsandbox.Request{
		PluginScriptPath: payload.PluginScriptPath,
		InputPath:        input.Path,
		OutputPath:       outputPath,
		ArtifactID:       payload.ArtifactID,
		Interpreter:      payload.Interpreter,
		ContainerName:    "openedt-parser-" + job.ID,
	})
	logger.Info(
		"parser_run_finished",
		"job_id", job.ID,
		"container", result.ContainerName,
		"duration_ms", result.Duration.Milliseconds(),
		"stdout_bytes", len(result.Stdout),
		"stderr_bytes", len(result.Stderr),
	)
	if err != nil {
		return nil, err
	}
	preview, err := graphStore.CreateImportPreview(ctx, job.ProjectID, *imported)
	if err != nil {
		return nil, fmt.Errorf("create import preview: %w", err)
	}
	completionPayload, err := parserJobCompletionPayload(job.Payload, input.FileName, preview)
	if err != nil {
		return nil, err
	}
	logger.Info("import_preview_created", "job_id", job.ID, "project_id", job.ProjectID, "import_id", preview.ID, "parser", preview.Parser.Name)
	return completionPayload, nil
}

type parserInput struct {
	Path     string
	FileName string
	Cleanup  func()
}

func resolveParserInput(ctx context.Context, graphStore store.GraphStore, blobStore artifacts.BlobStore, projectID string, payload pluginsandbox.ParserJobPayload) (parserInput, error) {
	if payload.InputPath != "" {
		return parserInput{Path: payload.InputPath, FileName: filepath.Base(payload.InputPath)}, nil
	}
	if payload.ArtifactID == "" {
		return parserInput{}, fmt.Errorf("%s job requires input_path or artifact_id", pluginsandbox.JobTypeParserRun)
	}
	if blobStore == nil {
		return parserInput{}, errors.New("artifact storage is not configured")
	}
	artifact, err := graphStore.GetArtifact(ctx, projectID, payload.ArtifactID)
	if err != nil {
		return parserInput{}, fmt.Errorf("get parser source artifact: %w", err)
	}
	if artifact.Blob == nil {
		return parserInput{}, fmt.Errorf("artifact %s is missing blob metadata", artifact.ID)
	}
	inputPath, cleanup, err := blobStore.Materialize(ctx, artifact.Blob.StorageBucket, artifact.Blob.StorageKey, artifact.FileName)
	if err != nil {
		return parserInput{}, fmt.Errorf("materialize parser source artifact: %w", err)
	}
	fileName := artifact.FileName
	if fileName == "" {
		fileName = filepath.Base(inputPath)
	}
	return parserInput{Path: inputPath, FileName: fileName, Cleanup: cleanup}, nil
}

func parserJobCompletionPayload(rawPayload []byte, sourceFileName string, preview *manifest.ImportPreview) ([]byte, error) {
	payload := map[string]any{}
	if len(rawPayload) > 0 {
		if err := json.Unmarshal(rawPayload, &payload); err != nil {
			return nil, fmt.Errorf("decode parser job completion payload: %w", err)
		}
	}
	if payload == nil {
		payload = map[string]any{}
	}
	if preview == nil {
		return nil, fmt.Errorf("parser job completion requires import preview")
	}
	payload["import_preview_id"] = preview.ID
	payload["import_preview_status"] = preview.Status
	payload["parser_name"] = preview.Parser.Name
	payload["parser_version"] = preview.Parser.Version
	payload["preview_nodes"] = len(preview.Nodes)
	payload["preview_edges"] = len(preview.Edges)
	payload["preview_warnings"] = len(preview.Warnings)
	if sourceFileName != "" {
		payload["source_file_name"] = sourceFileName
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encode parser job completion payload: %w", err)
	}
	return encoded, nil
}

func handleWebhookDeliver(ctx context.Context, job *jobs.Job, logger *slog.Logger) error {
	var payload graph.WebhookDeliveryJobPayload
	if err := json.Unmarshal(job.Payload, &payload); err != nil {
		return fmt.Errorf("decode webhook delivery payload: %w", err)
	}
	if payload.TargetURL == "" {
		return fmt.Errorf("%s job requires target_url", graph.JobTypeWebhookDeliver)
	}
	body, err := json.Marshal(payload.Event)
	if err != nil {
		return fmt.Errorf("encode webhook event: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, payload.TargetURL, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create webhook request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-OpenEDT-Event", payload.Event.EventType)
	req.Header.Set("X-OpenEDT-Delivery-ID", job.ID)
	req.Header.Set("X-OpenEDT-Subscription-ID", payload.SubscriptionID)
	if payload.Secret != "" {
		req.Header.Set("X-OpenEDT-Signature-SHA256", "sha256="+webhookSignature(payload.Secret, body))
	}
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("deliver webhook: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("deliver webhook: %s", resp.Status)
	}
	logger.Info("webhook_delivered", "job_id", job.ID, "subscription_id", payload.SubscriptionID, "event_type", payload.Event.EventType)
	return nil
}

func webhookSignature(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

func sandboxConfigFromWorker(cfg config.Worker) pluginsandbox.Config {
	return pluginsandbox.Config{
		DockerBinary:            cfg.ParserDockerBinary,
		Image:                   cfg.ParserImage,
		AllowedImages:           cfg.ParserAllowedImages,
		RequireImageDigest:      cfg.ParserRequireImageDigest,
		VerifyImageSignature:    cfg.ParserVerifyImageSignature,
		SignatureVerifierBinary: cfg.ParserCosignBinary,
		SignatureKey:            cfg.ParserCosignKey,
		SignatureCertIdentity:   cfg.ParserCosignCertIdentity,
		SignatureCertOIDCIssuer: cfg.ParserCosignCertOIDCIssuer,
		Timeout:                 cfg.ParserTimeout,
		CPUS:                    cfg.ParserCPUS,
		Memory:                  cfg.ParserMemory,
		PidsLimit:               cfg.ParserPidsLimit,
		TmpfsSize:               cfg.ParserTmpfsSize,
		ContainerUser:           cfg.ParserContainerUser,
		PluginRoots:             cfg.ParserPluginRoots,
	}
}
