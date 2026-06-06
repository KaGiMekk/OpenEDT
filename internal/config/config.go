package config

import (
	"os"
	"strings"
	"time"
)

type API struct {
	HTTPAddr               string
	DatabaseURL            string
	AuthMode               string
	OIDCIssuer             string
	OIDCAudience           string
	OIDCJWKSURL            string
	OIDCDiscoveryURL       string
	OIDCJWKSCacheTTL       time.Duration
	OIDCClockSkew          time.Duration
	MigrationTimeout       time.Duration
	CORSAllowedOrigins     []string
	ReadHeaderTimeout      time.Duration
	ArtifactStorageBackend string
	ArtifactStoragePath    string
	ArtifactS3Endpoint     string
	ArtifactS3AccessKey    string
	ArtifactS3SecretKey    string
	ArtifactS3Bucket       string
	ArtifactS3Region       string
	ArtifactS3UseSSL       bool
	ArtifactS3BucketLookup string
	MaxUploadBytes         int64
	AllowedUploadExts      []string
	RateLimitRequests      int
	RateLimitWindow        time.Duration
	TrustProxyHeaders      bool
	MalwareScanURL         string
	MalwareScanToken       string
	MalwareScanTimeout     time.Duration
}

type Worker struct {
	DatabaseURL                string
	WorkerID                   string
	JobTypes                   []string
	PollInterval               time.Duration
	ArtifactStorageBackend     string
	ArtifactStoragePath        string
	ArtifactS3Endpoint         string
	ArtifactS3AccessKey        string
	ArtifactS3SecretKey        string
	ArtifactS3Bucket           string
	ArtifactS3Region           string
	ArtifactS3UseSSL           bool
	ArtifactS3BucketLookup     string
	ParserDockerBinary         string
	ParserImage                string
	ParserAllowedImages        []string
	ParserRequireImageDigest   bool
	ParserVerifyImageSignature bool
	ParserCosignBinary         string
	ParserCosignKey            string
	ParserCosignCertIdentity   string
	ParserCosignCertOIDCIssuer string
	ParserTimeout              time.Duration
	ParserCPUS                 string
	ParserMemory               string
	ParserPidsLimit            int
	ParserTmpfsSize            string
	ParserContainerUser        string
	ParserPluginRoots          []string
	MigrationTimeout           time.Duration
}

func LoadAPI() API {
	return API{
		HTTPAddr:               getenv("OPENEDT_HTTP_ADDR", ":8080"),
		DatabaseURL:            os.Getenv("DATABASE_URL"),
		AuthMode:               getenv("OPENEDT_AUTH_MODE", "dev"),
		OIDCIssuer:             strings.TrimSpace(os.Getenv("OPENEDT_OIDC_ISSUER")),
		OIDCAudience:           strings.TrimSpace(os.Getenv("OPENEDT_OIDC_AUDIENCE")),
		OIDCJWKSURL:            strings.TrimSpace(os.Getenv("OPENEDT_OIDC_JWKS_URL")),
		OIDCDiscoveryURL:       strings.TrimSpace(os.Getenv("OPENEDT_OIDC_DISCOVERY_URL")),
		OIDCJWKSCacheTTL:       duration("OPENEDT_OIDC_JWKS_CACHE_TTL", 5*time.Minute),
		OIDCClockSkew:          duration("OPENEDT_OIDC_CLOCK_SKEW", 2*time.Minute),
		MigrationTimeout:       duration("OPENEDT_MIGRATION_TIMEOUT", 2*time.Minute),
		CORSAllowedOrigins:     splitCSV(getenv("OPENEDT_CORS_ALLOWED_ORIGINS", "http://localhost:5173")),
		ReadHeaderTimeout:      5 * time.Second,
		ArtifactStorageBackend: getenv("OPENEDT_ARTIFACT_STORAGE_BACKEND", "local"),
		ArtifactStoragePath:    getenv("OPENEDT_ARTIFACT_STORAGE_PATH", "data/artifacts"),
		ArtifactS3Endpoint:     strings.TrimSpace(os.Getenv("OPENEDT_S3_ENDPOINT")),
		ArtifactS3AccessKey:    strings.TrimSpace(os.Getenv("OPENEDT_S3_ACCESS_KEY")),
		ArtifactS3SecretKey:    strings.TrimSpace(os.Getenv("OPENEDT_S3_SECRET_KEY")),
		ArtifactS3Bucket:       getenv("OPENEDT_S3_BUCKET", "openedt-artifacts"),
		ArtifactS3Region:       getenv("OPENEDT_S3_REGION", "us-east-1"),
		ArtifactS3UseSSL:       boolValue("OPENEDT_S3_USE_SSL", false),
		ArtifactS3BucketLookup: getenv("OPENEDT_S3_BUCKET_LOOKUP", "auto"),
		MaxUploadBytes:         int64Value("OPENEDT_MAX_UPLOAD_BYTES", 500*1024*1024),
		AllowedUploadExts:      splitCSV(os.Getenv("OPENEDT_ALLOWED_UPLOAD_EXTENSIONS")),
		RateLimitRequests:      intValue("OPENEDT_RATE_LIMIT_REQUESTS", 600),
		RateLimitWindow:        duration("OPENEDT_RATE_LIMIT_WINDOW", time.Minute),
		TrustProxyHeaders:      boolValue("OPENEDT_TRUST_PROXY_HEADERS", false),
		MalwareScanURL:         strings.TrimSpace(os.Getenv("OPENEDT_MALWARE_SCAN_URL")),
		MalwareScanToken:       strings.TrimSpace(os.Getenv("OPENEDT_MALWARE_SCAN_TOKEN")),
		MalwareScanTimeout:     duration("OPENEDT_MALWARE_SCAN_TIMEOUT", 2*time.Minute),
	}
}

func LoadWorker() Worker {
	parserImage := getenv("OPENEDT_PARSER_IMAGE", "python:3.12-alpine")
	return Worker{
		DatabaseURL:                os.Getenv("DATABASE_URL"),
		WorkerID:                   getenv("OPENEDT_WORKER_ID", hostname()),
		JobTypes:                   splitCSV(getenv("OPENEDT_WORKER_JOB_TYPES", "parser.run,webhook.deliver")),
		PollInterval:               duration("OPENEDT_WORKER_POLL_INTERVAL", 2*time.Second),
		ArtifactStorageBackend:     getenv("OPENEDT_ARTIFACT_STORAGE_BACKEND", "local"),
		ArtifactStoragePath:        getenv("OPENEDT_ARTIFACT_STORAGE_PATH", "data/artifacts"),
		ArtifactS3Endpoint:         strings.TrimSpace(os.Getenv("OPENEDT_S3_ENDPOINT")),
		ArtifactS3AccessKey:        strings.TrimSpace(os.Getenv("OPENEDT_S3_ACCESS_KEY")),
		ArtifactS3SecretKey:        strings.TrimSpace(os.Getenv("OPENEDT_S3_SECRET_KEY")),
		ArtifactS3Bucket:           getenv("OPENEDT_S3_BUCKET", "openedt-artifacts"),
		ArtifactS3Region:           getenv("OPENEDT_S3_REGION", "us-east-1"),
		ArtifactS3UseSSL:           boolValue("OPENEDT_S3_USE_SSL", false),
		ArtifactS3BucketLookup:     getenv("OPENEDT_S3_BUCKET_LOOKUP", "auto"),
		ParserDockerBinary:         getenv("OPENEDT_PARSER_DOCKER_BINARY", "docker"),
		ParserImage:                parserImage,
		ParserAllowedImages:        splitCSV(os.Getenv("OPENEDT_PARSER_ALLOWED_IMAGES")),
		ParserRequireImageDigest:   boolValue("OPENEDT_PARSER_REQUIRE_IMAGE_DIGEST", false),
		ParserVerifyImageSignature: boolValue("OPENEDT_PARSER_VERIFY_IMAGE_SIGNATURE", false),
		ParserCosignBinary:         getenv("OPENEDT_PARSER_COSIGN_BINARY", "cosign"),
		ParserCosignKey:            strings.TrimSpace(os.Getenv("OPENEDT_PARSER_COSIGN_KEY")),
		ParserCosignCertIdentity:   strings.TrimSpace(os.Getenv("OPENEDT_PARSER_COSIGN_CERT_IDENTITY")),
		ParserCosignCertOIDCIssuer: strings.TrimSpace(os.Getenv("OPENEDT_PARSER_COSIGN_CERT_OIDC_ISSUER")),
		ParserTimeout:              duration("OPENEDT_PARSER_TIMEOUT", 5*time.Minute),
		ParserCPUS:                 getenv("OPENEDT_PARSER_CPUS", "1"),
		ParserMemory:               getenv("OPENEDT_PARSER_MEMORY", "1g"),
		ParserPidsLimit:            intValue("OPENEDT_PARSER_PIDS_LIMIT", 128),
		ParserTmpfsSize:            getenv("OPENEDT_PARSER_TMPFS_SIZE", "256m"),
		ParserContainerUser:        getenv("OPENEDT_PARSER_CONTAINER_USER", "65532:65532"),
		ParserPluginRoots:          splitCSV(getenv("OPENEDT_PARSER_PLUGIN_ROOTS", "plugins")),
		MigrationTimeout:           duration("OPENEDT_MIGRATION_TIMEOUT", 2*time.Minute),
	}
}

func getenv(key string, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func splitCSV(value string) []string {
	parts := strings.Split(value, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func duration(key string, fallback time.Duration) time.Duration {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	parsed, err := time.ParseDuration(value)
	if err != nil {
		return fallback
	}
	return parsed
}

func int64Value(key string, fallback int64) int64 {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	var parsed int64
	for _, ch := range value {
		if ch < '0' || ch > '9' {
			return fallback
		}
		parsed = parsed*10 + int64(ch-'0')
	}
	if parsed <= 0 {
		return fallback
	}
	return parsed
}

func intValue(key string, fallback int) int {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	var parsed int
	for _, ch := range value {
		if ch < '0' || ch > '9' {
			return fallback
		}
		parsed = parsed*10 + int(ch-'0')
	}
	if parsed <= 0 {
		return fallback
	}
	return parsed
}

func boolValue(key string, fallback bool) bool {
	value := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	switch value {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	case "":
		return fallback
	default:
		return fallback
	}
}

func hostname() string {
	name, err := os.Hostname()
	if err != nil || strings.TrimSpace(name) == "" {
		return "openedt-worker"
	}
	return name
}
