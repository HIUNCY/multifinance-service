package storage

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hiuncy/multifinance-service/internal/domain"
)

// Minimal valid magic byte headers for supported image formats.
var (
	sampleJPEG = []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00, 0x01}
	samplePNG  = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n', 0x00, 0x00, 0x00, 0x0D}
	sampleWebP = []byte{'R', 'I', 'F', 'F', 0x24, 0x00, 0x00, 0x00, 'W', 'E', 'B', 'P', 'V', 'P', '8', ' '}
)

func TestSniffImageExtension(t *testing.T) {
	tests := []struct {
		name    string
		payload []byte
		wantExt string
		wantErr bool
	}{
		{name: "valid JPEG", payload: sampleJPEG, wantExt: ".jpg"},
		{name: "valid PNG", payload: samplePNG, wantExt: ".png"},
		{name: "valid WebP", payload: sampleWebP, wantExt: ".webp"},
		{name: "PHP script disguised as jpg rejected", payload: []byte("<?php system($_GET['cmd']); ?>"), wantErr: true},
		{name: "shell script rejected", payload: []byte("#!/bin/sh\nrm -rf /"), wantErr: true},
		{name: "plain text rejected", payload: []byte("hello world"), wantErr: true},
		{name: "empty file rejected", payload: []byte{}, wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ext, reader, err := SniffImageExtension(bytes.NewReader(tc.payload))
			if tc.wantErr {
				if !errors.Is(err, domain.ErrInvalidInput) {
					t.Fatalf("expected ErrInvalidInput, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if ext != tc.wantExt {
				t.Errorf("ext = %q, want %q", ext, tc.wantExt)
			}
			var out bytes.Buffer
			if _, err := out.ReadFrom(reader); err != nil {
				t.Fatalf("read reconstructed stream: %v", err)
			}
			if !bytes.Equal(out.Bytes(), tc.payload) {
				t.Errorf("reconstructed bytes mismatch")
			}
		})
	}
}

func TestLocalStorage_Save_SuccessAndSecurityGuards(t *testing.T) {
	tmpDir := t.TempDir()
	store, err := NewLocalStorage(tmpDir, 64)
	if err != nil {
		t.Fatalf("NewLocalStorage: %v", err)
	}

	// Valid save
	path, err := store.Save(context.Background(), "ktp", ".jpg", bytes.NewReader(sampleJPEG))
	if err != nil {
		t.Fatalf("Save valid JPEG: %v", err)
	}
	if !strings.HasPrefix(path, "/storage/uploads/ktp/") || !strings.HasSuffix(path, ".jpg") {
		t.Fatalf("unexpected storage path: %q", path)
	}

	// Verify file exists with non-executable 0600 permissions
	filename := filepath.Base(path)
	diskPath := filepath.Join(tmpDir, "ktp", filename)
	info, err := os.Stat(diskPath)
	if err != nil {
		t.Fatalf("expected file on disk: %v", err)
	}
	if info.Mode().Perm() != filePermReadOnly {
		t.Errorf("file perm = %o, want %o", info.Mode().Perm(), filePermReadOnly)
	}

	// Path traversal folder attempt rejected
	if _, err := store.Save(context.Background(), "../../etc", ".jpg", bytes.NewReader(sampleJPEG)); !errors.Is(err, domain.ErrInvalidInput) {
		t.Errorf("expected ErrInvalidInput for traversal folder, got %v", err)
	}

	// Disallowed extension rejected
	if _, err := store.Save(context.Background(), "ktp", ".php", bytes.NewReader(sampleJPEG)); !errors.Is(err, domain.ErrInvalidInput) {
		t.Errorf("expected ErrInvalidInput for .php ext, got %v", err)
	}

	// Oversized payload (> 64 bytes) rejected and partial file removed
	oversized := bytes.Repeat([]byte{0xFF}, 65)
	if _, err := store.Save(context.Background(), "selfie", ".png", bytes.NewReader(oversized)); !errors.Is(err, domain.ErrInvalidInput) {
		t.Errorf("expected ErrInvalidInput for oversized payload, got %v", err)
	}
	entries, _ := os.ReadDir(filepath.Join(tmpDir, "selfie"))
	if len(entries) != 0 {
		t.Errorf("expected oversized partial file to be cleaned up, found %d files", len(entries))
	}
}
