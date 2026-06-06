package artifacts

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

const LocalBucket = "local-artifacts"

var defaultAllowedExtensions = []string{
	".fcstd", ".step", ".stp", ".iges", ".igs",
	".csv", ".tsv", ".xlsx",
	".zip", ".tar.gz", ".json", ".vtk", ".vtu", ".foam", ".inp", ".frd",
	".pdf", ".png", ".jpg", ".jpeg",
	".md", ".txt",
}

type StoredBlob struct {
	SHA256        string
	ByteSize      int64
	MIMEType      string
	StorageBucket string
	StorageKey    string
}

func DefaultAllowedExtensions() []string {
	return append([]string{}, defaultAllowedExtensions...)
}

func ValidateFileName(fileName string) error {
	return ValidateFileNameWithPolicy(fileName, nil)
}

func ValidateFileNameWithPolicy(fileName string, allowedExtensions []string) error {
	if strings.TrimSpace(fileName) == "" {
		return errors.New("file name is required")
	}
	if filepath.Base(fileName) != fileName {
		return errors.New("file name must not include a path")
	}
	lower := strings.ToLower(fileName)
	for ext := range allowedExtensionSet(allowedExtensions) {
		if strings.HasSuffix(lower, ext) {
			return nil
		}
	}
	ext := strings.ToLower(filepath.Ext(fileName))
	return fmt.Errorf("file extension %q is not allowed", ext)
}

func allowedExtensionSet(extensions []string) map[string]struct{} {
	if len(extensions) == 0 {
		extensions = defaultAllowedExtensions
	}
	allowed := map[string]struct{}{}
	for _, ext := range extensions {
		ext = strings.ToLower(strings.TrimSpace(ext))
		if ext == "" {
			continue
		}
		if !strings.HasPrefix(ext, ".") {
			ext = "." + ext
		}
		allowed[ext] = struct{}{}
	}
	if len(allowed) == 0 {
		for _, ext := range defaultAllowedExtensions {
			allowed[ext] = struct{}{}
		}
	}
	return allowed
}

func Store(root string, fileName string, reader io.Reader, maxBytes int64) (*StoredBlob, error) {
	return StoreWithPolicy(root, fileName, reader, maxBytes, nil)
}

func StoreWithPolicy(root string, fileName string, reader io.Reader, maxBytes int64, allowedExtensions []string) (*StoredBlob, error) {
	if err := EnsureRoot(root); err != nil {
		return nil, err
	}
	staged, err := stageUpload(root, fileName, reader, maxBytes, allowedExtensions)
	if err != nil {
		return nil, err
	}
	defer staged.Close()

	finalPath := filepath.Join(root, filepath.FromSlash(staged.StorageKey))
	if err := os.MkdirAll(filepath.Dir(finalPath), 0o755); err != nil {
		return nil, err
	}
	if _, err := os.Stat(finalPath); errors.Is(err, os.ErrNotExist) {
		if err := copyFile(staged.Path, finalPath); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, err
		}
	}
	return &StoredBlob{
		SHA256:        staged.SHA256,
		ByteSize:      staged.ByteSize,
		MIMEType:      staged.MIMEType,
		StorageBucket: LocalBucket,
		StorageKey:    staged.StorageKey,
	}, nil
}

type stagedUpload struct {
	Path       string
	SHA256     string
	ByteSize   int64
	MIMEType   string
	StorageKey string
	file       *os.File
}

func stageUpload(tempRoot string, fileName string, reader io.Reader, maxBytes int64, allowedExtensions []string) (*stagedUpload, error) {
	if err := ValidateFileNameWithPolicy(fileName, allowedExtensions); err != nil {
		return nil, err
	}
	if maxBytes <= 0 {
		maxBytes = 500 * 1024 * 1024
	}
	temp, err := os.CreateTemp(tempRoot, "openedt-upload-*.tmp")
	if err != nil {
		return nil, err
	}
	staged := &stagedUpload{Path: temp.Name(), file: temp}
	failed := true
	defer func() {
		if failed {
			staged.Close()
		}
	}()

	hasher := sha256.New()
	limited := &limitReader{reader: reader, remaining: maxBytes + 1}
	written, err := io.Copy(io.MultiWriter(temp, hasher), limited)
	if err != nil {
		return nil, err
	}
	if written > maxBytes {
		return nil, fmt.Errorf("file exceeds maximum upload size of %d bytes", maxBytes)
	}
	if _, err := temp.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}

	digest := hex.EncodeToString(hasher.Sum(nil))
	staged.SHA256 = digest
	staged.ByteSize = written
	staged.MIMEType = detectMIME(fileName, temp)
	staged.StorageKey = filepath.ToSlash(filepath.Join(digest[:2], digest))
	failed = false
	return staged, nil
}

func (s *stagedUpload) Close() {
	if s == nil {
		return
	}
	if s.file != nil {
		_ = s.file.Close()
	}
	if s.Path != "" {
		_ = os.Remove(s.Path)
	}
}

func EnsureRoot(root string) error {
	if strings.TrimSpace(root) == "" {
		return errors.New("artifact storage path is required")
	}
	return os.MkdirAll(root, 0o755)
}

func LocalPath(root string, storageKey string) (string, error) {
	if strings.TrimSpace(root) == "" {
		return "", errors.New("artifact storage path is required")
	}
	storageKey = strings.TrimSpace(storageKey)
	if storageKey == "" {
		return "", errors.New("artifact storage key is required")
	}
	localKey := filepath.FromSlash(storageKey)
	if filepath.IsAbs(localKey) {
		return "", errors.New("artifact storage key must be relative")
	}
	cleanKey := filepath.Clean(localKey)
	if cleanKey == "." || cleanKey == ".." || strings.HasPrefix(cleanKey, ".."+string(filepath.Separator)) {
		return "", errors.New("artifact storage key escapes storage root")
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	absPath, err := filepath.Abs(filepath.Join(absRoot, cleanKey))
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(absRoot, absPath)
	if err != nil {
		return "", err
	}
	if rel == "." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || rel == ".." {
		return "", errors.New("artifact storage key escapes storage root")
	}
	return absPath, nil
}

type limitReader struct {
	reader    io.Reader
	remaining int64
}

func (r *limitReader) Read(p []byte) (int, error) {
	if r.remaining <= 0 {
		return 0, io.EOF
	}
	if int64(len(p)) > r.remaining {
		p = p[:r.remaining]
	}
	n, err := r.reader.Read(p)
	r.remaining -= int64(n)
	return n, err
}

func copyFile(source string, target string) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	defer out.Close()
	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Sync()
}

func detectMIME(fileName string, file *os.File) string {
	extType := mime.TypeByExtension(strings.ToLower(filepath.Ext(fileName)))
	if extType != "" {
		return extType
	}
	buffer := make([]byte, 512)
	n, err := file.Read(buffer)
	if err != nil {
		return "application/octet-stream"
	}
	_, _ = file.Seek(0, io.SeekStart)
	return http.DetectContentType(buffer[:n])
}
