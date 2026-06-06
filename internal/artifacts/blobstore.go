package artifacts

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"github.com/minio/minio-go/v7/pkg/s3utils"
)

const (
	BackendLocal = "local"
	BackendS3    = "s3"
)

type BlobStoreConfig struct {
	Backend        string
	LocalPath      string
	S3Endpoint     string
	S3AccessKey    string
	S3SecretKey    string
	S3Bucket       string
	S3Region       string
	S3UseSSL       bool
	S3BucketLookup string
}

type BlobStore interface {
	Store(ctx context.Context, fileName string, reader io.Reader, maxBytes int64, allowedExtensions []string) (*StoredBlob, error)
	Materialize(ctx context.Context, storageBucket string, storageKey string, fileName string) (string, func(), error)
}

type localBlobStore struct {
	root string
}

type s3ObjectClient interface {
	BucketExists(ctx context.Context, bucketName string) (bool, error)
	MakeBucket(ctx context.Context, bucketName string, opts minio.MakeBucketOptions) error
	PutObject(ctx context.Context, bucketName string, objectName string, reader io.Reader, objectSize int64, opts minio.PutObjectOptions) (minio.UploadInfo, error)
	FGetObject(ctx context.Context, bucketName string, objectName string, filePath string, opts minio.GetObjectOptions) error
}

type s3BlobStore struct {
	client      s3ObjectClient
	bucket      string
	region      string
	bucketMu    sync.Mutex
	bucketReady bool
}

func NewBlobStore(cfg BlobStoreConfig) (BlobStore, error) {
	switch strings.ToLower(strings.TrimSpace(cfg.Backend)) {
	case "", BackendLocal:
		root := strings.TrimSpace(cfg.LocalPath)
		if root == "" {
			root = "data/artifacts"
		}
		return &localBlobStore{root: root}, nil
	case BackendS3:
		endpoint, secure, err := normalizeS3Endpoint(cfg.S3Endpoint, cfg.S3UseSSL)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(cfg.S3AccessKey) == "" {
			return nil, errors.New("S3 access key is required")
		}
		if strings.TrimSpace(cfg.S3SecretKey) == "" {
			return nil, errors.New("S3 secret key is required")
		}
		bucket := strings.TrimSpace(cfg.S3Bucket)
		if bucket == "" {
			return nil, errors.New("S3 bucket is required")
		}
		if err := s3utils.CheckValidBucketNameStrict(bucket); err != nil {
			return nil, fmt.Errorf("invalid S3 bucket %q: %w", bucket, err)
		}
		lookup, err := s3BucketLookup(cfg.S3BucketLookup)
		if err != nil {
			return nil, err
		}
		client, err := minio.New(endpoint, &minio.Options{
			Creds:        credentials.NewStaticV4(strings.TrimSpace(cfg.S3AccessKey), strings.TrimSpace(cfg.S3SecretKey), ""),
			Secure:       secure,
			Region:       strings.TrimSpace(cfg.S3Region),
			BucketLookup: lookup,
		})
		if err != nil {
			return nil, fmt.Errorf("create S3 client: %w", err)
		}
		return newS3BlobStore(client, bucket, cfg.S3Region), nil
	default:
		return nil, fmt.Errorf("unsupported artifact storage backend %q", cfg.Backend)
	}
}

func (s *localBlobStore) Store(_ context.Context, fileName string, reader io.Reader, maxBytes int64, allowedExtensions []string) (*StoredBlob, error) {
	return StoreWithPolicy(s.root, fileName, reader, maxBytes, allowedExtensions)
}

func (s *localBlobStore) Materialize(_ context.Context, storageBucket string, storageKey string, _ string) (string, func(), error) {
	if storageBucket != LocalBucket {
		return "", nil, fmt.Errorf("local artifact store does not contain bucket %q", storageBucket)
	}
	localPath, err := LocalPath(s.root, storageKey)
	if err != nil {
		return "", nil, err
	}
	info, err := os.Stat(localPath)
	if err != nil {
		return "", nil, fmt.Errorf("open local artifact: %w", err)
	}
	if info.IsDir() {
		return "", nil, errors.New("local artifact path is a directory")
	}
	return localPath, func() {}, nil
}

func newS3BlobStore(client s3ObjectClient, bucket string, region string) *s3BlobStore {
	return &s3BlobStore{
		client: client,
		bucket: strings.TrimSpace(bucket),
		region: strings.TrimSpace(region),
	}
}

func (s *s3BlobStore) Store(ctx context.Context, fileName string, reader io.Reader, maxBytes int64, allowedExtensions []string) (*StoredBlob, error) {
	staged, err := stageUpload("", fileName, reader, maxBytes, allowedExtensions)
	if err != nil {
		return nil, err
	}
	defer staged.Close()
	if err := s.ensureBucket(ctx); err != nil {
		return nil, err
	}

	if _, err := staged.file.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	if _, err := s.client.PutObject(ctx, s.bucket, staged.StorageKey, staged.file, staged.ByteSize, minio.PutObjectOptions{
		ContentType: staged.MIMEType,
	}); err != nil {
		return nil, fmt.Errorf("store artifact in S3: %w", err)
	}
	return &StoredBlob{
		SHA256:        staged.SHA256,
		ByteSize:      staged.ByteSize,
		MIMEType:      staged.MIMEType,
		StorageBucket: s.bucket,
		StorageKey:    staged.StorageKey,
	}, nil
}

func (s *s3BlobStore) Materialize(ctx context.Context, storageBucket string, storageKey string, fileName string) (string, func(), error) {
	if storageBucket != s.bucket {
		return "", nil, fmt.Errorf("S3 artifact store does not contain bucket %q", storageBucket)
	}
	cleanKey, err := cleanObjectKey(storageKey)
	if err != nil {
		return "", nil, err
	}
	tempDir, err := os.MkdirTemp("", "openedt-artifact-")
	if err != nil {
		return "", nil, err
	}
	cleanup := func() {
		_ = os.RemoveAll(tempDir)
	}
	targetName := path.Base(strings.ReplaceAll(strings.TrimSpace(fileName), "\\", "/"))
	if targetName == "" || targetName == "." || targetName == "/" {
		targetName = path.Base(cleanKey)
	}
	targetPath := filepath.Join(tempDir, targetName)
	if err := s.client.FGetObject(ctx, s.bucket, cleanKey, targetPath, minio.GetObjectOptions{}); err != nil {
		cleanup()
		return "", nil, fmt.Errorf("download artifact from S3: %w", err)
	}
	if err := verifyContentAddress(targetPath, path.Base(cleanKey)); err != nil {
		cleanup()
		return "", nil, err
	}
	return targetPath, cleanup, nil
}

func (s *s3BlobStore) ensureBucket(ctx context.Context) error {
	s.bucketMu.Lock()
	defer s.bucketMu.Unlock()
	if s.bucketReady {
		return nil
	}
	exists, err := s.client.BucketExists(ctx, s.bucket)
	if err != nil {
		return fmt.Errorf("check S3 bucket %q: %w", s.bucket, err)
	}
	if !exists {
		if err := s.client.MakeBucket(ctx, s.bucket, minio.MakeBucketOptions{Region: s.region}); err != nil {
			existsAfterError, checkErr := s.client.BucketExists(ctx, s.bucket)
			if checkErr != nil || !existsAfterError {
				return fmt.Errorf("create S3 bucket %q: %w", s.bucket, err)
			}
		}
	}
	s.bucketReady = true
	return nil
}

func normalizeS3Endpoint(value string, configuredSecure bool) (string, bool, error) {
	endpoint := strings.TrimSpace(value)
	if endpoint == "" {
		return "", false, errors.New("S3 endpoint is required")
	}
	secure := configuredSecure
	if strings.Contains(endpoint, "://") {
		parsed, err := url.Parse(endpoint)
		if err != nil || parsed.Host == "" {
			return "", false, fmt.Errorf("invalid S3 endpoint %q", value)
		}
		switch parsed.Scheme {
		case "http":
			secure = false
		case "https":
			secure = true
		default:
			return "", false, fmt.Errorf("unsupported S3 endpoint scheme %q", parsed.Scheme)
		}
		if (parsed.Path != "" && parsed.Path != "/") || parsed.RawQuery != "" || parsed.Fragment != "" {
			return "", false, errors.New("S3 endpoint must not include a path")
		}
		endpoint = parsed.Host
	}
	return endpoint, secure, nil
}

func s3BucketLookup(value string) (minio.BucketLookupType, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "auto":
		return minio.BucketLookupAuto, nil
	case "path":
		return minio.BucketLookupPath, nil
	case "dns":
		return minio.BucketLookupDNS, nil
	default:
		return minio.BucketLookupAuto, fmt.Errorf("unsupported S3 bucket lookup mode %q", value)
	}
}

func cleanObjectKey(value string) (string, error) {
	key := strings.TrimSpace(strings.ReplaceAll(value, "\\", "/"))
	if key == "" {
		return "", errors.New("artifact storage key is required")
	}
	if strings.HasPrefix(key, "/") {
		return "", errors.New("artifact storage key must be relative")
	}
	cleaned := path.Clean(key)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", errors.New("artifact storage key escapes storage root")
	}
	return cleaned, nil
}

func verifyContentAddress(filePath string, expectedDigest string) error {
	if len(expectedDigest) != sha256.Size*2 {
		return nil
	}
	if _, err := hex.DecodeString(expectedDigest); err != nil {
		return nil
	}
	file, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer file.Close()
	hasher := sha256.New()
	if _, err := io.Copy(hasher, file); err != nil {
		return err
	}
	actual := hex.EncodeToString(hasher.Sum(nil))
	if actual != strings.ToLower(expectedDigest) {
		return fmt.Errorf("downloaded artifact hash %s does not match storage key digest %s", actual, expectedDigest)
	}
	return nil
}
