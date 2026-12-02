package config

import (
	"strings"
	"testing"
	"time"
)

const (
	validJWTSecret = "test-jwt-secret-with-at-least-32-characters"
	validEncKeyHex = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	validHMACKey   = "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
)

func setBaseRequiredEnv(t *testing.T) {
	t.Helper()
	t.Setenv("JWT_SECRET", validJWTSecret)
	t.Setenv("PII_ENCRYPTION_KEY", validEncKeyHex)
	t.Setenv("PII_HMAC_KEY", validHMACKey)
}

func TestLoad_Defaults(t *testing.T) {
	setBaseRequiredEnv(t)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	if cfg.App.Env != "development" {
		t.Errorf("expected default APP_ENV=development, got %q", cfg.App.Env)
	}
	if cfg.App.Port != "8080" {
		t.Errorf("expected default APP_PORT=8080, got %q", cfg.App.Port)
	}
	if !cfg.App.SwaggerEnabled {
		t.Errorf("expected default SwaggerEnabled=true outside production")
	}
	if cfg.App.ReadTimeout != 15*time.Second {
		t.Errorf("expected default ReadTimeout=15s, got %v", cfg.App.ReadTimeout)
	}
	if cfg.Database.Port != 3306 {
		t.Errorf("expected default DB_PORT=3306, got %d", cfg.Database.Port)
	}
	if cfg.Database.MaxOpenConns != 25 {
		t.Errorf("expected default MaxOpenConns=25, got %d", cfg.Database.MaxOpenConns)
	}
	if cfg.Auth.BcryptCost != 12 {
		t.Errorf("expected default BcryptCost=12, got %d", cfg.Auth.BcryptCost)
	}
	if len(cfg.Security.PIIEncryptionKey) != 32 {
		t.Errorf("expected 32-byte PIIEncryptionKey, got %d", len(cfg.Security.PIIEncryptionKey))
	}
	if len(cfg.Security.PIIHMACKey) != 32 {
		t.Errorf("expected 32-byte PIIHMACKey, got %d", len(cfg.Security.PIIHMACKey))
	}
	if cfg.Storage.MaxUploadSizeBytes() != 5*1024*1024 {
		t.Errorf("expected 5MB upload limit, got %d", cfg.Storage.MaxUploadSizeBytes())
	}
}

func TestLoad_CustomValues(t *testing.T) {
	setBaseRequiredEnv(t)
	t.Setenv("APP_ENV", "production")
	t.Setenv("APP_PORT", "9090")
	t.Setenv("DB_PASSWORD", "super-secret-db-pass")
	t.Setenv("DB_MAX_OPEN_CONNS", "50")
	t.Setenv("JWT_EXPIRATION_HOURS", "12")
	t.Setenv("CORS_ALLOWED_ORIGINS", "https://xyz.co.id, https://partner.xyz.co.id")
	t.Setenv("MAX_UPLOAD_SIZE_MB", "10")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	if !cfg.App.IsProduction() {
		t.Errorf("expected IsProduction() == true")
	}
	if cfg.App.SwaggerEnabled {
		t.Errorf("expected default SwaggerEnabled=false in production")
	}
	if cfg.App.Port != "9090" {
		t.Errorf("expected port 9090, got %q", cfg.App.Port)
	}
	if cfg.Database.MaxOpenConns != 50 {
		t.Errorf("expected MaxOpenConns 50, got %d", cfg.Database.MaxOpenConns)
	}
	if len(cfg.Security.CORSAllowedOrigins) != 2 || cfg.Security.CORSAllowedOrigins[1] != "https://partner.xyz.co.id" {
		t.Errorf("unexpected CORS origins: %#v", cfg.Security.CORSAllowedOrigins)
	}
	if cfg.Storage.MaxUploadSizeBytes() != 10*1024*1024 {
		t.Errorf("expected 10MB upload limit, got %d", cfg.Storage.MaxUploadSizeBytes())
	}
}

func TestLoad_SwaggerEnabledOverride(t *testing.T) {
	t.Run("explicit enable in production", func(t *testing.T) {
		setBaseRequiredEnv(t)
		t.Setenv("APP_ENV", "production")
		t.Setenv("DB_PASSWORD", "super-secret-db-pass")
		t.Setenv("SWAGGER_ENABLED", "true")

		cfg, err := Load()
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if !cfg.App.SwaggerEnabled {
			t.Errorf("expected SwaggerEnabled=true when explicitly enabled in production")
		}
	})

	t.Run("explicit disable in development", func(t *testing.T) {
		setBaseRequiredEnv(t)
		t.Setenv("APP_ENV", "development")
		t.Setenv("SWAGGER_ENABLED", "false")

		cfg, err := Load()
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if cfg.App.SwaggerEnabled {
			t.Errorf("expected SwaggerEnabled=false when explicitly disabled in development")
		}
	})
}

func TestLoad_ValidationErrors(t *testing.T) {
	tests := []struct {
		name      string
		env       map[string]string
		wantInErr string
	}{
		{
			name:      "missing JWT_SECRET",
			env:       map[string]string{"JWT_SECRET": ""},
			wantInErr: "JWT_SECRET",
		},
		{
			name:      "short JWT_SECRET",
			env:       map[string]string{"JWT_SECRET": "too-short"},
			wantInErr: "JWT_SECRET",
		},
		{
			name:      "invalid PII_ENCRYPTION_KEY length",
			env:       map[string]string{"PII_ENCRYPTION_KEY": "0123456789abcdef"},
			wantInErr: "PII_ENCRYPTION_KEY",
		},
		{
			name:      "non-hex PII_ENCRYPTION_KEY",
			env:       map[string]string{"PII_ENCRYPTION_KEY": "zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz"},
			wantInErr: "PII_ENCRYPTION_KEY",
		},
		{
			name:      "missing PII_HMAC_KEY",
			env:       map[string]string{"PII_HMAC_KEY": ""},
			wantInErr: "PII_HMAC_KEY",
		},
		{
			name:      "invalid APP_ENV",
			env:       map[string]string{"APP_ENV": "invalid-env"},
			wantInErr: "APP_ENV",
		},
		{
			name:      "missing DB_PASSWORD in production",
			env:       map[string]string{"APP_ENV": "production", "DB_PASSWORD": ""},
			wantInErr: "DB_PASSWORD",
		},
		{
			name:      "invalid BCRYPT_COST",
			env:       map[string]string{"BCRYPT_COST": "2"},
			wantInErr: "BCRYPT_COST",
		},
		{
			name:      "invalid DB_PORT",
			env:       map[string]string{"DB_PORT": "99999"},
			wantInErr: "DB_PORT",
		},
		{
			name:      "invalid SWAGGER_ENABLED",
			env:       map[string]string{"SWAGGER_ENABLED": "not-a-bool"},
			wantInErr: "SWAGGER_ENABLED",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			setBaseRequiredEnv(t)
			for k, v := range tc.env {
				t.Setenv(k, v)
			}

			_, err := Load()
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantInErr)
			}
			if !strings.Contains(err.Error(), tc.wantInErr) {
				t.Errorf("expected error to contain %q, got %q", tc.wantInErr, err.Error())
			}
		})
	}
}
