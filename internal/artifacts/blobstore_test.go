package artifacts

import (
	"bufio"
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/minio/minio-go/v7"
)

type fakeS3Client struct {
	bucketExists bool
	madeBucket   string
	putBucket    string
	putKey       string
	putData      []byte
	putType      string
	getData      []byte
}

func (f *fakeS3Client) BucketExists(_ context.Context, _ string) (bool, error) {
	return f.bucketExists, nil
}

func (f *fakeS3Client) MakeBucket(_ context.Context, bucketName string, _ minio.MakeBucketOptions) error {
	f.madeBucket = bucketName
	f.bucketExists = true
	return nil
}

func (f *fakeS3Client) PutObject(_ context.Context, bucketName string, objectName string, reader io.Reader, _ int64, opts minio.PutObjectOptions) (minio.UploadInfo, error) {
	data, err := io.ReadAll(reader)
	if err != nil {
		return minio.UploadInfo{}, err
	}
	f.putBucket = bucketName
	f.putKey = objectName
	f.putData = data
	f.putType = opts.ContentType
	return minio.UploadInfo{Bucket: bucketName, Key: objectName, Size: int64(len(data))}, nil
}

func (f *fakeS3Client) FGetObject(_ context.Context, _ string, _ string, filePath string, _ minio.GetObjectOptions) error {
	return os.WriteFile(filePath, f.getData, 0o600)
}

func TestNewBlobStoreRejectsIncompleteS3Config(t *testing.T) {
	_, err := NewBlobStore(BlobStoreConfig{Backend: BackendS3, S3Endpoint: "minio:9000"})
	if err == nil || !strings.Contains(err.Error(), "access key") {
		t.Fatalf("NewBlobStore error = %v", err)
	}
}

func TestS3BlobStoreStoresAndMaterializesContentAddressedObject(t *testing.T) {
	content := []byte("part_number,name,quantity\nPRT-001,Bracket,2\n")
	client := &fakeS3Client{getData: content}
	blobStore := newS3BlobStore(client, "openedt-artifacts", "us-east-1")

	stored, err := blobStore.Store(context.Background(), "bom.csv", bytes.NewReader(content), 1024, nil)
	if err != nil {
		t.Fatalf("store S3 blob: %v", err)
	}
	if client.madeBucket != "openedt-artifacts" {
		t.Fatalf("made bucket = %q", client.madeBucket)
	}
	if stored.StorageBucket != "openedt-artifacts" || client.putBucket != stored.StorageBucket {
		t.Fatalf("storage bucket = %q, put bucket = %q", stored.StorageBucket, client.putBucket)
	}
	if client.putKey != stored.StorageKey || !strings.HasSuffix(stored.StorageKey, stored.SHA256) {
		t.Fatalf("storage key = %q, sha256 = %q", stored.StorageKey, stored.SHA256)
	}
	if !bytes.Equal(client.putData, content) {
		t.Fatalf("stored data = %q", client.putData)
	}
	if client.putType == "" || client.putType != stored.MIMEType {
		t.Fatalf("content type = %q, stored MIME type = %q", client.putType, stored.MIMEType)
	}

	localPath, cleanup, err := blobStore.Materialize(context.Background(), stored.StorageBucket, stored.StorageKey, "bom.csv")
	if err != nil {
		t.Fatalf("materialize S3 blob: %v", err)
	}
	if filepath.Base(localPath) != "bom.csv" {
		t.Fatalf("materialized filename = %q", filepath.Base(localPath))
	}
	got, err := os.ReadFile(localPath)
	if err != nil {
		t.Fatalf("read materialized blob: %v", err)
	}
	if !bytes.Equal(got, content) {
		t.Fatalf("materialized data = %q", got)
	}
	tempDir := filepath.Dir(localPath)
	cleanup()
	if _, err := os.Stat(tempDir); !os.IsNotExist(err) {
		t.Fatalf("temporary artifact directory still exists: %v", err)
	}
}

func TestS3BlobStoreRejectsDownloadedHashMismatch(t *testing.T) {
	content := []byte("expected")
	client := &fakeS3Client{bucketExists: true, getData: []byte("tampered")}
	blobStore := newS3BlobStore(client, "openedt-artifacts", "")
	stored, err := blobStore.Store(context.Background(), "evidence.txt", bytes.NewReader(content), 1024, nil)
	if err != nil {
		t.Fatalf("store S3 blob: %v", err)
	}
	if _, cleanup, err := blobStore.Materialize(context.Background(), stored.StorageBucket, stored.StorageKey, "evidence.txt"); err == nil {
		cleanup()
		t.Fatal("expected downloaded hash mismatch")
	}
}

func TestS3BlobStoreWithMinioSDKHTTPFlow(t *testing.T) {
	content := []byte("part_number,name,quantity\nPRT-001,Bracket,2\n")
	var objectData []byte
	var objectKey string
	etagBytes := md5.Sum(content)
	etag := hex.EncodeToString(etagBytes[:])
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodHead && r.URL.Path == "/openedt-artifacts":
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/openedt-artifacts/"):
			data, err := io.ReadAll(r.Body)
			if err != nil {
				t.Errorf("read object body: %v", err)
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			if strings.Contains(r.Header.Get("Content-Encoding"), "aws-chunked") || bytes.Contains(data, []byte(";chunk-signature=")) {
				data, err = decodeAWSChunked(data)
				if err != nil {
					t.Errorf("decode signed object body: %v", err)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
			}
			objectData = data
			objectKey = strings.TrimPrefix(r.URL.Path, "/openedt-artifacts/")
			w.Header().Set("ETag", `"`+etag+`"`)
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodHead && strings.HasPrefix(r.URL.Path, "/openedt-artifacts/"):
			w.Header().Set("Content-Length", strconv.Itoa(len(objectData)))
			w.Header().Set("Content-Type", "text/csv")
			w.Header().Set("ETag", `"`+etag+`"`)
			w.Header().Set("Last-Modified", time.Now().UTC().Format(http.TimeFormat))
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/openedt-artifacts/"):
			w.Header().Set("Content-Length", strconv.Itoa(len(objectData)))
			w.Header().Set("Content-Type", "text/csv")
			w.Header().Set("ETag", `"`+etag+`"`)
			w.Header().Set("Last-Modified", time.Now().UTC().Format(http.TimeFormat))
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(objectData)
		default:
			t.Errorf("unexpected S3 request: %s %s", r.Method, r.URL.String())
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	blobStore, err := NewBlobStore(BlobStoreConfig{
		Backend:        BackendS3,
		S3Endpoint:     server.URL,
		S3AccessKey:    "access",
		S3SecretKey:    "secret",
		S3Bucket:       "openedt-artifacts",
		S3Region:       "us-east-1",
		S3BucketLookup: "path",
	})
	if err != nil {
		t.Fatalf("create S3 blob store: %v", err)
	}
	stored, err := blobStore.Store(context.Background(), "bom.csv", bytes.NewReader(content), 1024, nil)
	if err != nil {
		t.Fatalf("store through MinIO SDK: %v", err)
	}
	if objectKey != stored.StorageKey || !bytes.Equal(objectData, content) {
		t.Fatalf("stored object key=%q data=%q", objectKey, objectData)
	}
	localPath, cleanup, err := blobStore.Materialize(context.Background(), stored.StorageBucket, stored.StorageKey, "bom.csv")
	if err != nil {
		t.Fatalf("materialize through MinIO SDK: %v", err)
	}
	defer cleanup()
	got, err := os.ReadFile(localPath)
	if err != nil {
		t.Fatalf("read materialized object: %v", err)
	}
	if !bytes.Equal(got, content) {
		t.Fatalf("materialized object = %q", got)
	}
}

func decodeAWSChunked(data []byte) ([]byte, error) {
	reader := bufio.NewReader(bytes.NewReader(data))
	var decoded bytes.Buffer
	for {
		header, err := reader.ReadString('\n')
		if err != nil {
			return nil, err
		}
		sizeText := strings.SplitN(strings.TrimSpace(header), ";", 2)[0]
		size, err := strconv.ParseInt(sizeText, 16, 64)
		if err != nil {
			return nil, err
		}
		if size == 0 {
			return decoded.Bytes(), nil
		}
		if _, err := io.CopyN(&decoded, reader, size); err != nil {
			return nil, err
		}
		ending := make([]byte, 2)
		if _, err := io.ReadFull(reader, ending); err != nil {
			return nil, err
		}
		if !bytes.Equal(ending, []byte("\r\n")) {
			return nil, io.ErrUnexpectedEOF
		}
	}
}
