package pluginsandbox

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/openedt/openedt/internal/manifest"
)

const JobTypeParserRun = "parser.run"

type Config struct {
	DockerBinary            string
	Image                   string
	AllowedImages           []string
	RequireImageDigest      bool
	VerifyImageSignature    bool
	SignatureVerifierBinary string
	SignatureKey            string
	SignatureCertIdentity   string
	SignatureCertOIDCIssuer string
	Timeout                 time.Duration
	CPUS                    string
	Memory                  string
	PidsLimit               int
	TmpfsSize               string
	ContainerUser           string
	PluginRoots             []string
}

type ParserJobPayload struct {
	PluginScriptPath string `json:"plugin_script_path"`
	InputPath        string `json:"input_path"`
	ArtifactID       string `json:"artifact_id,omitempty"`
	Interpreter      string `json:"interpreter,omitempty"`
}

type Request struct {
	PluginScriptPath string
	InputPath        string
	OutputPath       string
	ArtifactID       string
	Interpreter      string
	ContainerName    string
}

type Result struct {
	ContainerName string
	Stdout        string
	Stderr        string
	Duration      time.Duration
}

func DefaultConfig() Config {
	return Config{
		DockerBinary:            "docker",
		Image:                   "python:3.12-alpine",
		SignatureVerifierBinary: "cosign",
		Timeout:                 5 * time.Minute,
		CPUS:                    "1",
		Memory:                  "1g",
		PidsLimit:               128,
		TmpfsSize:               "256m",
		ContainerUser:           "65532:65532",
	}
}

func BuildDockerArgs(cfg Config, req Request) ([]string, error) {
	cfg = normalizeConfig(cfg)
	req = normalizeRequest(req)
	if err := validateImagePolicy(cfg.Image, cfg.AllowedImages, cfg.RequireImageDigest); err != nil {
		return nil, err
	}
	if err := validateSignaturePolicy(cfg); err != nil {
		return nil, err
	}
	if err := validateRequest(req); err != nil {
		return nil, err
	}
	pluginScript, err := absExistingFile(req.PluginScriptPath)
	if err != nil {
		return nil, fmt.Errorf("plugin_script_path: %w", err)
	}
	if err := requirePathUnderRoots(pluginScript, cfg.PluginRoots); err != nil {
		return nil, fmt.Errorf("plugin_script_path: %w", err)
	}
	inputPath, err := absExistingFile(req.InputPath)
	if err != nil {
		return nil, fmt.Errorf("input_path: %w", err)
	}
	outputPath, err := filepath.Abs(req.OutputPath)
	if err != nil {
		return nil, fmt.Errorf("output_path: %w", err)
	}
	outputDir := filepath.Dir(outputPath)
	if err := os.MkdirAll(outputDir, 0o700); err != nil {
		return nil, fmt.Errorf("create output dir: %w", err)
	}

	pluginDir := filepath.Dir(pluginScript)
	inputDir := filepath.Dir(inputPath)
	interpreter := strings.TrimSpace(req.Interpreter)
	if interpreter == "" {
		interpreter = "python"
	}
	containerName := strings.TrimSpace(req.ContainerName)
	if containerName == "" {
		containerName = "openedt-parser-" + uuid.NewString()
	}

	args := []string{
		"run",
		"--rm",
		"--pull", "never",
		"--name", containerName,
		"--network", "none",
		"--read-only",
		"--cap-drop", "ALL",
		"--security-opt", "no-new-privileges",
		"--pids-limit", fmt.Sprintf("%d", cfg.PidsLimit),
		"--cpus", cfg.CPUS,
		"--memory", cfg.Memory,
		"--memory-swap", cfg.Memory,
		"--tmpfs", "/tmp:rw,noexec,nosuid,nodev,size=" + cfg.TmpfsSize,
		"--user", cfg.ContainerUser,
		"--workdir", "/tmp",
		"-v", dockerVolume(pluginDir, "/plugin", "ro"),
		"-v", dockerVolume(inputDir, "/input", "ro"),
		"-v", dockerVolume(outputDir, "/output", "rw"),
		cfg.Image,
		interpreter,
		"/plugin/" + filepath.ToSlash(filepath.Base(pluginScript)),
		"--input",
		"/input/" + filepath.ToSlash(filepath.Base(inputPath)),
		"--output",
		"/output/" + filepath.ToSlash(filepath.Base(outputPath)),
	}
	if strings.TrimSpace(req.ArtifactID) != "" {
		args = append(args, "--artifact-id", strings.TrimSpace(req.ArtifactID))
	}
	return args, nil
}

func Run(ctx context.Context, cfg Config, req Request) (Result, error) {
	cfg = normalizeConfig(cfg)
	req = normalizeRequest(req)
	if strings.TrimSpace(req.ContainerName) == "" {
		req.ContainerName = "openedt-parser-" + uuid.NewString()
	}
	args, err := BuildDockerArgs(cfg, req)
	if err != nil {
		return Result{}, err
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 5 * time.Minute
	}
	if outputDir := filepath.Dir(req.OutputPath); outputDir != "." {
		_ = os.Chmod(outputDir, 0o777)
	}
	if err := VerifyImageSignature(ctx, cfg); err != nil {
		return Result{ContainerName: req.ContainerName}, err
	}

	runCtx, cancel := context.WithTimeout(ctx, cfg.Timeout)
	defer cancel()

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	started := time.Now()
	cmd := exec.CommandContext(runCtx, cfg.DockerBinary, args...)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err = cmd.Run()
	duration := time.Since(started)
	result := Result{
		ContainerName: req.ContainerName,
		Stdout:        truncateLog(stdout.String()),
		Stderr:        truncateLog(stderr.String()),
		Duration:      duration,
	}
	if runCtx.Err() == context.DeadlineExceeded {
		_ = exec.CommandContext(context.Background(), cfg.DockerBinary, "rm", "-f", req.ContainerName).Run()
		return result, fmt.Errorf("parser timed out after %s", cfg.Timeout)
	}
	if err != nil {
		return result, fmt.Errorf("parser container failed: %w", err)
	}
	return result, nil
}

func RunManifest(ctx context.Context, cfg Config, req Request) (*manifest.ImportManifest, Result, error) {
	result, err := Run(ctx, cfg, req)
	if err != nil {
		return nil, result, err
	}
	file, err := os.Open(req.OutputPath)
	if err != nil {
		return nil, result, fmt.Errorf("open parser output: %w", err)
	}
	defer file.Close()
	imported, err := manifest.Decode(file)
	if err != nil {
		return nil, result, fmt.Errorf("decode parser output: %w", err)
	}
	return imported, result, nil
}

func normalizeConfig(cfg Config) Config {
	defaults := DefaultConfig()
	if strings.TrimSpace(cfg.DockerBinary) == "" {
		cfg.DockerBinary = defaults.DockerBinary
	}
	if strings.TrimSpace(cfg.Image) == "" {
		cfg.Image = defaults.Image
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = defaults.Timeout
	}
	if strings.TrimSpace(cfg.CPUS) == "" {
		cfg.CPUS = defaults.CPUS
	}
	if strings.TrimSpace(cfg.Memory) == "" {
		cfg.Memory = defaults.Memory
	}
	if cfg.PidsLimit <= 0 {
		cfg.PidsLimit = defaults.PidsLimit
	}
	if strings.TrimSpace(cfg.TmpfsSize) == "" {
		cfg.TmpfsSize = defaults.TmpfsSize
	}
	if strings.TrimSpace(cfg.ContainerUser) == "" {
		cfg.ContainerUser = defaults.ContainerUser
	}
	if strings.TrimSpace(cfg.SignatureVerifierBinary) == "" {
		cfg.SignatureVerifierBinary = defaults.SignatureVerifierBinary
	}
	cfg.SignatureVerifierBinary = strings.TrimSpace(cfg.SignatureVerifierBinary)
	cfg.SignatureKey = strings.TrimSpace(cfg.SignatureKey)
	cfg.SignatureCertIdentity = strings.TrimSpace(cfg.SignatureCertIdentity)
	cfg.SignatureCertOIDCIssuer = strings.TrimSpace(cfg.SignatureCertOIDCIssuer)
	cfg.AllowedImages = normalizeImageList(cfg.AllowedImages)
	return cfg
}

func normalizeRequest(req Request) Request {
	req.PluginScriptPath = strings.TrimSpace(req.PluginScriptPath)
	req.InputPath = strings.TrimSpace(req.InputPath)
	req.OutputPath = strings.TrimSpace(req.OutputPath)
	req.ArtifactID = strings.TrimSpace(req.ArtifactID)
	req.Interpreter = strings.TrimSpace(req.Interpreter)
	req.ContainerName = strings.TrimSpace(req.ContainerName)
	return req
}

func validateRequest(req Request) error {
	if strings.TrimSpace(req.PluginScriptPath) == "" {
		return errors.New("plugin_script_path is required")
	}
	if strings.TrimSpace(req.InputPath) == "" {
		return errors.New("input_path is required")
	}
	if strings.TrimSpace(req.OutputPath) == "" {
		return errors.New("output_path is required")
	}
	return nil
}

func validateImagePolicy(image string, allowedImages []string, requireDigest bool) error {
	image = strings.TrimSpace(image)
	if image == "" {
		return errors.New("parser image is required")
	}
	if requireDigest && !strings.Contains(image, "@sha256:") {
		return fmt.Errorf("parser image %q must be pinned by sha256 digest", image)
	}
	if len(allowedImages) == 0 {
		return nil
	}
	for _, allowed := range allowedImages {
		if image == allowed {
			return nil
		}
	}
	return fmt.Errorf("parser image %q is not in the allowed image list", image)
}

func validateSignaturePolicy(cfg Config) error {
	_, err := BuildCosignVerifyArgs(cfg)
	return err
}

func BuildCosignVerifyArgs(cfg Config) ([]string, error) {
	cfg = normalizeConfig(cfg)
	if !cfg.VerifyImageSignature {
		return nil, nil
	}
	image := strings.TrimSpace(cfg.Image)
	if !strings.Contains(image, "@sha256:") {
		return nil, fmt.Errorf("parser image %q must be pinned by sha256 digest before signature verification", image)
	}
	hasKey := strings.TrimSpace(cfg.SignatureKey) != ""
	hasIdentity := strings.TrimSpace(cfg.SignatureCertIdentity) != "" || strings.TrimSpace(cfg.SignatureCertOIDCIssuer) != ""
	if hasKey && hasIdentity {
		return nil, errors.New("configure either parser signature key verification or keyless certificate identity verification, not both")
	}
	if hasKey {
		return []string{"verify", "--key", cfg.SignatureKey, image}, nil
	}
	if hasIdentity {
		if strings.TrimSpace(cfg.SignatureCertIdentity) == "" {
			return nil, errors.New("parser signature certificate identity is required when certificate issuer is set")
		}
		if strings.TrimSpace(cfg.SignatureCertOIDCIssuer) == "" {
			return nil, errors.New("parser signature certificate OIDC issuer is required when certificate identity is set")
		}
		return []string{
			"verify",
			"--certificate-identity", cfg.SignatureCertIdentity,
			"--certificate-oidc-issuer", cfg.SignatureCertOIDCIssuer,
			image,
		}, nil
	}
	return nil, errors.New("parser image signature verification requires OPENEDT_PARSER_COSIGN_KEY or OPENEDT_PARSER_COSIGN_CERT_IDENTITY with OPENEDT_PARSER_COSIGN_CERT_OIDC_ISSUER")
}

func VerifyImageSignature(ctx context.Context, cfg Config) error {
	cfg = normalizeConfig(cfg)
	args, err := BuildCosignVerifyArgs(cfg)
	if err != nil {
		return err
	}
	if len(args) == 0 {
		return nil
	}
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, cfg.SignatureVerifierBinary, args...)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = strings.TrimSpace(stdout.String())
		}
		if detail != "" {
			return fmt.Errorf("parser image signature verification failed: %w: %s", err, truncateLog(detail))
		}
		return fmt.Errorf("parser image signature verification failed: %w", err)
	}
	return nil
}

func normalizeImageList(values []string) []string {
	out := make([]string, 0, len(values))
	seen := map[string]struct{}{}
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}

func absExistingFile(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		return "", errors.New("path is a directory")
	}
	return abs, nil
}

func dockerVolume(hostPath string, containerPath string, mode string) string {
	return filepath.Clean(hostPath) + ":" + containerPath + ":" + mode
}

func requirePathUnderRoots(path string, roots []string) error {
	if len(roots) == 0 {
		return nil
	}
	for _, root := range roots {
		root = strings.TrimSpace(root)
		if root == "" {
			continue
		}
		absRoot, err := filepath.Abs(root)
		if err != nil {
			continue
		}
		rel, err := filepath.Rel(absRoot, path)
		if err != nil {
			continue
		}
		if rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))) {
			return nil
		}
	}
	return errors.New("path is outside configured plugin roots")
}

func truncateLog(value string) string {
	const limit = 64 * 1024
	if len(value) <= limit {
		return value
	}
	return value[:limit] + "\n[truncated]\n"
}
