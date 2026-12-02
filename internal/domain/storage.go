package domain

import (
	"context"
	"io"
)

// FileStorage abstracts binary object storage for identity documents (KTP & Selfie).
// Local Docker volume storage implements this interface and can be swapped with S3/MinIO/GCS without changing usecases.
type FileStorage interface {
	Save(ctx context.Context, folder string, ext string, data io.Reader) (string, error)
}
