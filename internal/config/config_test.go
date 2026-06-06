package config

import "testing"

func TestLoadAPIRateLimitConfiguration(t *testing.T) {
	t.Setenv("OPENEDT_RATE_LIMIT_REQUESTS", "120")
	t.Setenv("OPENEDT_RATE_LIMIT_WINDOW", "30s")
	t.Setenv("OPENEDT_TRUST_PROXY_HEADERS", "true")

	cfg := LoadAPI()
	if cfg.RateLimitRequests != 120 {
		t.Fatalf("RateLimitRequests = %d", cfg.RateLimitRequests)
	}
	if cfg.RateLimitWindow.String() != "30s" {
		t.Fatalf("RateLimitWindow = %s", cfg.RateLimitWindow)
	}
	if !cfg.TrustProxyHeaders {
		t.Fatal("TrustProxyHeaders was not enabled")
	}
}

func TestLoadWorkerParserImagePolicy(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://example")
	t.Setenv("OPENEDT_WORKER_JOB_TYPES", "parser.run")
	t.Setenv("OPENEDT_ARTIFACT_STORAGE_PATH", "/var/lib/openedt/artifacts")
	t.Setenv("OPENEDT_PARSER_IMAGE", "registry.example.com/openedt/parser@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	t.Setenv("OPENEDT_PARSER_ALLOWED_IMAGES", "registry.example.com/openedt/parser@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa, registry.example.com/openedt/other@sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb")
	t.Setenv("OPENEDT_PARSER_REQUIRE_IMAGE_DIGEST", "true")

	cfg := LoadWorker()
	if cfg.ParserImage != "registry.example.com/openedt/parser@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" {
		t.Fatalf("parser image = %q", cfg.ParserImage)
	}
	if len(cfg.ParserAllowedImages) != 2 {
		t.Fatalf("allowed images = %#v", cfg.ParserAllowedImages)
	}
	if !cfg.ParserRequireImageDigest {
		t.Fatal("parser digest requirement was not enabled")
	}
	if cfg.ArtifactStoragePath != "/var/lib/openedt/artifacts" {
		t.Fatalf("ArtifactStoragePath = %q", cfg.ArtifactStoragePath)
	}
	if len(cfg.JobTypes) != 1 || cfg.JobTypes[0] != "parser.run" {
		t.Fatalf("JobTypes = %#v", cfg.JobTypes)
	}
}

func TestLoadWorkerDefaultJobTypes(t *testing.T) {
	cfg := LoadWorker()
	if len(cfg.JobTypes) != 2 || cfg.JobTypes[0] != "parser.run" || cfg.JobTypes[1] != "webhook.deliver" {
		t.Fatalf("JobTypes = %#v", cfg.JobTypes)
	}
}

func TestLoadWorkerParserSignaturePolicy(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://example")
	t.Setenv("OPENEDT_PARSER_VERIFY_IMAGE_SIGNATURE", "true")
	t.Setenv("OPENEDT_PARSER_COSIGN_BINARY", "cosign-custom")
	t.Setenv("OPENEDT_PARSER_COSIGN_KEY", "cosign.pub")
	t.Setenv("OPENEDT_PARSER_COSIGN_CERT_IDENTITY", " ")
	t.Setenv("OPENEDT_PARSER_COSIGN_CERT_OIDC_ISSUER", " ")

	cfg := LoadWorker()
	if !cfg.ParserVerifyImageSignature {
		t.Fatal("parser image signature verification was not enabled")
	}
	if cfg.ParserCosignBinary != "cosign-custom" {
		t.Fatalf("ParserCosignBinary = %q", cfg.ParserCosignBinary)
	}
	if cfg.ParserCosignKey != "cosign.pub" {
		t.Fatalf("ParserCosignKey = %q", cfg.ParserCosignKey)
	}
	if cfg.ParserCosignCertIdentity != "" {
		t.Fatalf("ParserCosignCertIdentity = %q", cfg.ParserCosignCertIdentity)
	}
	if cfg.ParserCosignCertOIDCIssuer != "" {
		t.Fatalf("ParserCosignCertOIDCIssuer = %q", cfg.ParserCosignCertOIDCIssuer)
	}
}

func TestLoadArtifactS3Configuration(t *testing.T) {
	t.Setenv("OPENEDT_ARTIFACT_STORAGE_BACKEND", "s3")
	t.Setenv("OPENEDT_S3_ENDPOINT", "https://objects.example.com")
	t.Setenv("OPENEDT_S3_ACCESS_KEY", "access")
	t.Setenv("OPENEDT_S3_SECRET_KEY", "secret")
	t.Setenv("OPENEDT_S3_BUCKET", "engineering-evidence")
	t.Setenv("OPENEDT_S3_REGION", "ap-southeast-1")
	t.Setenv("OPENEDT_S3_USE_SSL", "true")
	t.Setenv("OPENEDT_S3_BUCKET_LOOKUP", "dns")

	api := LoadAPI()
	worker := LoadWorker()
	for label, backend := range map[string]string{"api": api.ArtifactStorageBackend, "worker": worker.ArtifactStorageBackend} {
		if backend != "s3" {
			t.Fatalf("%s artifact backend = %q", label, backend)
		}
	}
	if api.ArtifactS3Endpoint != "https://objects.example.com" || worker.ArtifactS3Endpoint != api.ArtifactS3Endpoint {
		t.Fatalf("S3 endpoint api=%q worker=%q", api.ArtifactS3Endpoint, worker.ArtifactS3Endpoint)
	}
	if api.ArtifactS3Bucket != "engineering-evidence" || worker.ArtifactS3Bucket != api.ArtifactS3Bucket {
		t.Fatalf("S3 bucket api=%q worker=%q", api.ArtifactS3Bucket, worker.ArtifactS3Bucket)
	}
	if !api.ArtifactS3UseSSL || !worker.ArtifactS3UseSSL {
		t.Fatal("S3 TLS was not enabled")
	}
	if api.ArtifactS3BucketLookup != "dns" || worker.ArtifactS3BucketLookup != "dns" {
		t.Fatalf("S3 bucket lookup api=%q worker=%q", api.ArtifactS3BucketLookup, worker.ArtifactS3BucketLookup)
	}
}
