package storage

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/hiuncy/multifinance-service/internal/domain"
)

const (
	sniffBytes       = 512
	defaultMaxBytes  = 5 * 1024 * 1024 // 5 MB
	filePermReadOnly = 0o600
	dirPerm          = 0o750
)

var allowedFolders = map[string]struct{}{
	string(domain.DocumentTypeKTP):    {},
	string(domain.DocumentTypeSelfie): {},
}

var allowedExtensions = map[string]struct{}{
	".jpg":  {},
	".png":  {},
	".webp": {},
}

var allowedImageMIMEs = map[string]string{
	"image/jpeg": ".jpg",
	"image/png":  ".png",
	"image/webp": ".webp",
}

var _ domain.FileStorage = (*LocalStorage)(nil)

// LocalStorage persists uploaded documents to a local filesystem / Docker volume
// with strict folder allowlisting, UUID naming, non-executable permissions, and size caps (OWASP A03/A04).
type LocalStorage struct {
	baseDir  string
	maxBytes int64
}

// NewLocalStorage initializes a LocalStorage rooted at baseDir with a maximum file size cap.
func NewLocalStorage(baseDir string, maxBytes int64) (*LocalStorage, error) {
	if strings.TrimSpace(baseDir) == "" {
		return nil, errors.New("storage base directory must not be empty")
	}
	absBase, err := filepath.Abs(filepath.Clean(baseDir))
	if err != nil {
		return nil, fmt.Errorf("resolve storage base dir: %w", err)
	}
	if maxBytes <= 0 {
		maxBytes = defaultMaxBytes
	}
	return &LocalStorage{
		baseDir:  absBase,
		maxBytes: maxBytes,
	}, nil
}

// SniffImageExtension inspects the first 512 magic bytes of r (ignoring client headers/filenames)
// and returns the canonical extension plus a reconstructed io.Reader containing the full payload.
func SniffImageExtension(r io.Reader) (string, io.Reader, error) {
	if r == nil {
		return "", nil, domain.NewValidationError("file", "file is required")
	}

	buf := make([]byte, sniffBytes)
	n, err := io.ReadFull(r, buf)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return "", nil, fmt.Errorf("read file header: %w", err)
	}
	if n == 0 {
		return "", nil, domain.NewValidationError("file", "file must not be empty")
	}

	header := buf[:n]
	mimeType := http.DetectContentType(header)
	ext, ok := allowedImageMIMEs[mimeType]
	if !ok {
		return "", nil, domain.NewValidationError("file", "unsupported file type: only JPEG, PNG, and WebP images are allowed")
	}

	return ext, io.MultiReader(bytes.NewReader(header), r), nil
}

// Save writes data into <baseDir>/<folder>/<uuid><ext> with permission 0600 and returns its storage path.
func (s *LocalStorage) Save(ctx context.Context, folder string, ext string, data io.Reader) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if data == nil {
		return "", domain.NewValidationError("file", "file is required")
	}

	cleanFolder := strings.ToLower(strings.TrimSpace(folder))
	if _, ok := allowedFolders[cleanFolder]; !ok {
		return "", domain.NewValidationError("type", "invalid document folder")
	}

	cleanExt := strings.ToLower(strings.TrimSpace(ext))
	if _, ok := allowedExtensions[cleanExt]; !ok {
		return "", domain.NewValidationError("file", "invalid file extension")
	}

	uuidName, err := newUUIDv4()
	if err != nil {
		return "", fmt.Errorf("generate secure filename: %w", err)
	}
	filename := uuidName + cleanExt

	targetDir := filepath.Join(s.baseDir, cleanFolder)
	targetPath := filepath.Clean(filepath.Join(targetDir, filename))

	// Defense-in-depth path traversal guard.
	rel, err := filepath.Rel(s.baseDir, targetPath)
	if err != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return "", domain.NewValidationError("file", "invalid storage path")
	}

	if err := os.MkdirAll(targetDir, dirPerm); err != nil {
		return "", fmt.Errorf("create upload directory: %w", err)
	}

	f, err := os.OpenFile(targetPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, filePermReadOnly)
	if err != nil {
		return "", fmt.Errorf("create destination file: %w", err)
	}

	written, copyErr := io.Copy(f, io.LimitReader(data, s.maxBytes+1))
	closeErr := f.Close()

	if copyErr != nil {
		_ = os.Remove(targetPath)
		return "", fmt.Errorf("write upload file: %w", copyErr)
	}
	if closeErr != nil {
		_ = os.Remove(targetPath)
		return "", fmt.Errorf("close upload file: %w", closeErr)
	}
	if written == 0 {
		_ = os.Remove(targetPath)
		return "", domain.NewValidationError("file", "file must not be empty")
	}
	if written > s.maxBytes {
		_ = os.Remove(targetPath)
		return "", domain.NewValidationError("file", fmt.Sprintf("file exceeds maximum allowed size of %d bytes", s.maxBytes))
	}

	return fmt.Sprintf("/storage/uploads/%s/%s", cleanFolder, filename), nil
}

func newUUIDv4() (string, error) {
	var b [16]byte
	if _, err := io.ReadFull(rand.Reader, b[:]); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x40 // Version 4
	b[8] = (b[8] & 0x3f) | 0x80 // Variant RFC 4122
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}
