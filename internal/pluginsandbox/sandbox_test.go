package pluginsandbox

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBuildDockerArgsIncludesSandboxControls(t *testing.T) {
	root := t.TempDir()
	plugin := filepath.Join(root, "csv_bom.py")
	input := filepath.Join(root, "bom.csv")
	output := filepath.Join(root, "out", "manifest.json")
	if err := os.WriteFile(plugin, []byte("print('ok')\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(input, []byte("part_number,name,quantity\nP1,Part,1\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	args, err := BuildDockerArgs(Config{
		Image:         "python:3.12-alpine",
		Timeout:       time.Minute,
		CPUS:          "0.5",
		Memory:        "512m",
		PidsLimit:     64,
		TmpfsSize:     "32m",
		ContainerUser: "65532:65532",
		PluginRoots:   []string{root},
	}, Request{
		PluginScriptPath: plugin,
		InputPath:        input,
		OutputPath:       output,
		ArtifactID:       "artifact-1",
		ContainerName:    "openedt-parser-test",
	})
	if err != nil {
		t.Fatalf("BuildDockerArgs: %v", err)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{
		"run",
		"--rm",
		"--pull never",
		"--name openedt-parser-test",
		"--network none",
		"--read-only",
		"--cap-drop ALL",
		"--security-opt no-new-privileges",
		"--pids-limit 64",
		"--cpus 0.5",
		"--memory 512m",
		"--memory-swap 512m",
		"--tmpfs /tmp:rw,noexec,nosuid,nodev,size=32m",
		"--user 65532:65532",
		"python:3.12-alpine python /plugin/csv_bom.py",
		"--input /input/bom.csv",
		"--output /output/manifest.json",
		"--artifact-id artifact-1",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("docker args missing %q: %s", want, joined)
		}
	}
	if !containsVolume(args, ":/plugin:ro") || !containsVolume(args, ":/input:ro") || !containsVolume(args, ":/output:rw") {
		t.Fatalf("docker args missing expected volume modes: %#v", args)
	}
}

func TestBuildDockerArgsRejectsPluginOutsideConfiguredRoots(t *testing.T) {
	root := t.TempDir()
	pluginRoot := filepath.Join(root, "plugins")
	otherRoot := filepath.Join(root, "other")
	if err := os.MkdirAll(pluginRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(otherRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	plugin := filepath.Join(otherRoot, "unsafe.py")
	input := filepath.Join(root, "bom.csv")
	if err := os.WriteFile(plugin, []byte("print('ok')\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(input, []byte("part_number,name,quantity\nP1,Part,1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := BuildDockerArgs(Config{PluginRoots: []string{pluginRoot}}, Request{
		PluginScriptPath: plugin,
		InputPath:        input,
		OutputPath:       filepath.Join(root, "manifest.json"),
	})
	if err == nil || !strings.Contains(err.Error(), "outside configured plugin roots") {
		t.Fatalf("expected plugin root error, got %v", err)
	}
}

func TestBuildDockerArgsRejectsImageOutsideAllowlist(t *testing.T) {
	root := t.TempDir()
	plugin := filepath.Join(root, "csv_bom.py")
	input := filepath.Join(root, "bom.csv")
	if err := os.WriteFile(plugin, []byte("print('ok')\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(input, []byte("part_number,name,quantity\nP1,Part,1\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := BuildDockerArgs(Config{
		Image:         "python:3.12-alpine",
		AllowedImages: []string{"registry.example.com/openedt/parser@sha256:abcdef"},
		PluginRoots:   []string{root},
	}, Request{
		PluginScriptPath: plugin,
		InputPath:        input,
		OutputPath:       filepath.Join(root, "manifest.json"),
	})
	if err == nil || !strings.Contains(err.Error(), "not in the allowed image list") {
		t.Fatalf("expected allowed image error, got %v", err)
	}
}

func TestBuildDockerArgsRequiresDigestWhenConfigured(t *testing.T) {
	root := t.TempDir()
	plugin := filepath.Join(root, "csv_bom.py")
	input := filepath.Join(root, "bom.csv")
	output := filepath.Join(root, "manifest.json")
	if err := os.WriteFile(plugin, []byte("print('ok')\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(input, []byte("part_number,name,quantity\nP1,Part,1\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := BuildDockerArgs(Config{
		Image:              "python:3.12-alpine",
		RequireImageDigest: true,
		PluginRoots:        []string{root},
	}, Request{
		PluginScriptPath: plugin,
		InputPath:        input,
		OutputPath:       output,
	})
	if err == nil || !strings.Contains(err.Error(), "must be pinned by sha256 digest") {
		t.Fatalf("expected digest error, got %v", err)
	}

	pinned := "registry.example.com/openedt/parser@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	args, err := BuildDockerArgs(Config{
		Image:              pinned,
		AllowedImages:      []string{pinned},
		RequireImageDigest: true,
		PluginRoots:        []string{root},
	}, Request{
		PluginScriptPath: plugin,
		InputPath:        input,
		OutputPath:       output,
	})
	if err != nil {
		t.Fatalf("BuildDockerArgs with pinned image: %v", err)
	}
	if !strings.Contains(strings.Join(args, " "), pinned) {
		t.Fatalf("docker args missing pinned image: %#v", args)
	}
}

func TestBuildCosignVerifyArgsWithKey(t *testing.T) {
	image := "registry.example.com/openedt/parser@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	args, err := BuildCosignVerifyArgs(Config{
		Image:                image,
		VerifyImageSignature: true,
		SignatureKey:         "cosign.pub",
	})
	if err != nil {
		t.Fatalf("BuildCosignVerifyArgs: %v", err)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{"verify", "--key cosign.pub", image} {
		if !strings.Contains(joined, want) {
			t.Fatalf("cosign args missing %q: %#v", want, args)
		}
	}
}

func TestBuildCosignVerifyArgsWithKeylessIdentity(t *testing.T) {
	image := "registry.example.com/openedt/parser@sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	args, err := BuildCosignVerifyArgs(Config{
		Image:                   image,
		VerifyImageSignature:    true,
		SignatureCertIdentity:   "https://github.com/openedt/parser/.github/workflows/release.yml@refs/tags/v0.1.0",
		SignatureCertOIDCIssuer: "https://token.actions.githubusercontent.com",
	})
	if err != nil {
		t.Fatalf("BuildCosignVerifyArgs: %v", err)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{
		"verify",
		"--certificate-identity https://github.com/openedt/parser/.github/workflows/release.yml@refs/tags/v0.1.0",
		"--certificate-oidc-issuer https://token.actions.githubusercontent.com",
		image,
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("cosign args missing %q: %#v", want, args)
		}
	}
}

func TestBuildCosignVerifyArgsRejectsUnsafePolicy(t *testing.T) {
	image := "registry.example.com/openedt/parser@sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	for name, cfg := range map[string]Config{
		"unpinned": {
			Image:                "python:3.12-alpine",
			VerifyImageSignature: true,
			SignatureKey:         "cosign.pub",
		},
		"missing verifier policy": {
			Image:                image,
			VerifyImageSignature: true,
		},
		"partial keyless policy": {
			Image:                 image,
			VerifyImageSignature:  true,
			SignatureCertIdentity: "https://github.com/openedt/parser/.github/workflows/release.yml@refs/tags/v0.1.0",
		},
		"ambiguous policy": {
			Image:                   image,
			VerifyImageSignature:    true,
			SignatureKey:            "cosign.pub",
			SignatureCertIdentity:   "https://github.com/openedt/parser/.github/workflows/release.yml@refs/tags/v0.1.0",
			SignatureCertOIDCIssuer: "https://token.actions.githubusercontent.com",
		},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := BuildCosignVerifyArgs(cfg); err == nil {
				t.Fatal("expected signature policy error")
			}
		})
	}
}

func TestBuildDockerArgsRejectsInvalidSignaturePolicy(t *testing.T) {
	root := t.TempDir()
	plugin := filepath.Join(root, "csv_bom.py")
	input := filepath.Join(root, "bom.csv")
	if err := os.WriteFile(plugin, []byte("print('ok')\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(input, []byte("part_number,name,quantity\nP1,Part,1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := BuildDockerArgs(Config{
		Image:                "python:3.12-alpine",
		VerifyImageSignature: true,
		SignatureKey:         "cosign.pub",
		PluginRoots:          []string{root},
	}, Request{
		PluginScriptPath: plugin,
		InputPath:        input,
		OutputPath:       filepath.Join(root, "manifest.json"),
	})
	if err == nil || !strings.Contains(err.Error(), "signature verification") {
		t.Fatalf("expected signature verification error, got %v", err)
	}
}

func TestBuildDockerArgsRejectsMissingInputs(t *testing.T) {
	if _, err := BuildDockerArgs(Config{}, Request{}); err == nil {
		t.Fatal("expected missing request error")
	}
	root := t.TempDir()
	input := filepath.Join(root, "input.csv")
	if err := os.WriteFile(input, []byte("x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := BuildDockerArgs(Config{}, Request{
		PluginScriptPath: filepath.Join(root, "missing.py"),
		InputPath:        input,
		OutputPath:       filepath.Join(root, "manifest.json"),
	})
	if err == nil || !strings.Contains(err.Error(), "plugin_script_path") {
		t.Fatalf("expected plugin path error, got %v", err)
	}
}

func containsVolume(args []string, suffix string) bool {
	for _, arg := range args {
		if strings.HasSuffix(arg, suffix) {
			return true
		}
	}
	return false
}
