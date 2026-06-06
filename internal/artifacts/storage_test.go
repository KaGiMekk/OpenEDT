package artifacts

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalPathRejectsEscapingStorageKeys(t *testing.T) {
	root := t.TempDir()
	if _, err := LocalPath(root, "../outside"); err == nil {
		t.Fatal("expected parent traversal to be rejected")
	}
	if _, err := LocalPath(root, filepath.Join("..", "outside")); err == nil {
		t.Fatal("expected platform parent traversal to be rejected")
	}
}

func TestLocalPathResolvesRelativeStorageKey(t *testing.T) {
	root := t.TempDir()
	path, err := LocalPath(root, "ab/abcdef")
	if err != nil {
		t.Fatalf("resolve local path: %v", err)
	}
	if !strings.HasPrefix(path, filepath.Clean(root)+string(filepath.Separator)) {
		t.Fatalf("resolved path %q is not under root %q", path, root)
	}
	if filepath.Base(path) != "abcdef" {
		t.Fatalf("resolved path = %q", path)
	}
}
