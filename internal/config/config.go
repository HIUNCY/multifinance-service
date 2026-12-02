package config

import (
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds the complete application configuration loaded from environment variables.
type Config struct {
	App      AppConfig
	Database DatabaseConfig
	Auth     AuthConfig
	Security SecurityConfig
	Storage  StorageConfig
}

type AppConfig struct {
	Env               string
	Port              string
	SwaggerEnabled    bool
	ReadHeaderTimeout time.Duration
	ReadTimeout       time.Duration
	WriteTimeout      time.Duration
	IdleTimeout       time.Duration
}

type DatabaseConfig struct {
	Host            string
	Port            int
	User            string
	Password        string
	Name            string
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration
	ConnMaxIdleTime time.Duration
}

type AuthConfig struct {
	JWTSecret          string
	JWTIssuer          string
	JWTExpirationHours int
	BcryptCost         int
}

type SecurityConfig struct {
	PIIEncryptionKey   []byte
	PIIHMACKey         []byte
	CORSAllowedOrigins []string
	RateLimitRPS       float64
	RateLimitBurst     int
	MaxJSONBodyBytes   int64
}

type StorageConfig struct {
	LocalDir        string
	MaxUploadSizeMB int64
}

// MaxUploadSizeBytes returns the configured upload cap in bytes.
func (s StorageConfig) MaxUploadSizeBytes() int64 {
	return s.MaxUploadSizeMB * 1024 * 1024
}

// IsProduction reports whether the application runs in production mode.
func (a AppConfig) IsProduction() bool {
	return strings.EqualFold(a.Env, "production")
}

// Load reads and validates application configuration from environment variables.
func Load() (*Config, error) {
	var errs []error

	appEnv := getEnvString("APP_ENV", "development")
	switch appEnv {
	case "development", "staging", "production", "test":
	default:
		errs = append(errs, fmt.Errorf("APP_ENV must be one of development, staging, production, test; got %q", appEnv))
	}

	swaggerEnabled, err := getEnvBool("SWAGGER_ENABLED", appEnv != "production")
	if err != nil {
		errs = append(errs, err)
	}

	readHeaderTimeout, err := getEnvDuration("APP_READ_HEADER_TIMEOUT", 5*time.Second)
	if err != nil {
		errs = append(errs, err)
	}
	readTimeout, err := getEnvDuration("APP_READ_TIMEOUT", 15*time.Second)
	if err != nil {
		errs = append(errs, err)
	}
	writeTimeout, err := getEnvDuration("APP_WRITE_TIMEOUT", 15*time.Second)
	if err != nil {
		errs = append(errs, err)
	}
	idleTimeout, err := getEnvDuration("APP_IDLE_TIMEOUT", 60*time.Second)
	if err != nil {
		errs = append(errs, err)
	}

	dbPort, err := getEnvInt("DB_PORT", 3306)
	if err != nil || dbPort <= 0 || dbPort > 65535 {
		errs = append(errs, fmt.Errorf("DB_PORT must be a valid TCP port (1-65535)"))
	}
	dbMaxOpen, err := getEnvInt("DB_MAX_OPEN_CONNS", 25)
	if err != nil || dbMaxOpen <= 0 {
		errs = append(errs, fmt.Errorf("DB_MAX_OPEN_CONNS must be > 0"))
	}
	dbMaxIdle, err := getEnvInt("DB_MAX_IDLE_CONNS", 10)
	if err != nil || dbMaxIdle < 0 {
		errs = append(errs, fmt.Errorf("DB_MAX_IDLE_CONNS must be >= 0"))
	}
	dbConnMaxLife, err := getEnvDuration("DB_CONN_MAX_LIFETIME", 5*time.Minute)
	if err != nil {
		errs = append(errs, err)
	}
	dbConnMaxIdle, err := getEnvDuration("DB_CONN_MAX_IDLE_TIME", 2*time.Minute)
	if err != nil {
		errs = append(errs, err)
	}

	jwtSecret := strings.TrimSpace(os.Getenv("JWT_SECRET"))
	if len(jwtSecret) < 32 {
		errs = append(errs, fmt.Errorf("JWT_SECRET is required and must be at least 32 characters"))
	}
	jwtExpHours, err := getEnvInt("JWT_EXPIRATION_HOURS", 24)
	if err != nil || jwtExpHours <= 0 {
		errs = append(errs, fmt.Errorf("JWT_EXPIRATION_HOURS must be > 0"))
	}
	bcryptCost, err := getEnvInt("BCRYPT_COST", 12)
	if err != nil || bcryptCost < 4 || bcryptCost > 31 {
		errs = append(errs, fmt.Errorf("BCRYPT_COST must be between 4 and 31"))
	}

	piiEncKeyHex := strings.TrimSpace(os.Getenv("PII_ENCRYPTION_KEY"))
	piiEncKey, err := decodeHexKey("PII_ENCRYPTION_KEY", piiEncKeyHex, 32, true)
	if err != nil {
		errs = append(errs, err)
	}

	piiHMACKeyHex := strings.TrimSpace(os.Getenv("PII_HMAC_KEY"))
	piiHMACKey, err := decodeHexKey("PII_HMAC_KEY", piiHMACKeyHex, 32, false)
	if err != nil {
		errs = append(errs, err)
	}

	rateRPS, err := getEnvFloat("RATE_LIMIT_RPS", 20)
	if err != nil || rateRPS <= 0 {
		errs = append(errs, fmt.Errorf("RATE_LIMIT_RPS must be > 0"))
	}
	rateBurst, err := getEnvInt("RATE_LIMIT_BURST", 40)
	if err != nil || rateBurst <= 0 {
		errs = append(errs, fmt.Errorf("RATE_LIMIT_BURST must be > 0"))
	}
	maxJSONBytes, err := getEnvInt64("MAX_JSON_BODY_BYTES", 1048576)
	if err != nil || maxJSONBytes <= 0 {
		errs = append(errs, fmt.Errorf("MAX_JSON_BODY_BYTES must be > 0"))
	}

	maxUploadMB, err := getEnvInt64("MAX_UPLOAD_SIZE_MB", 5)
	if err != nil || maxUploadMB <= 0 {
		errs = append(errs, fmt.Errorf("MAX_UPLOAD_SIZE_MB must be > 0"))
	}

	dbUser := getEnvString("DB_USER", "multifinance")
	dbName := getEnvString("DB_NAME", "multifinance")
	dbPassword := os.Getenv("DB_PASSWORD")
	if appEnv == "production" && strings.TrimSpace(dbPassword) == "" {
		errs = append(errs, fmt.Errorf("DB_PASSWORD is required in production"))
	}

	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}

	return &Config{
		App: AppConfig{
			Env:               appEnv,
			Port:              getEnvString("APP_PORT", "8080"),
			SwaggerEnabled:    swaggerEnabled,
			ReadHeaderTimeout: readHeaderTimeout,
			ReadTimeout:       readTimeout,
			WriteTimeout:      writeTimeout,
			IdleTimeout:       idleTimeout,
		},
		Database: DatabaseConfig{
			Host:            getEnvString("DB_HOST", "127.0.0.1"),
			Port:            dbPort,
			User:            dbUser,
			Password:        dbPassword,
			Name:            dbName,
			MaxOpenConns:    dbMaxOpen,
			MaxIdleConns:    dbMaxIdle,
			ConnMaxLifetime: dbConnMaxLife,
			ConnMaxIdleTime: dbConnMaxIdle,
		},
		Auth: AuthConfig{
			JWTSecret:          jwtSecret,
			JWTIssuer:          getEnvString("JWT_ISSUER", "xyz-multifinance-service"),
			JWTExpirationHours: jwtExpHours,
			BcryptCost:         bcryptCost,
		},
		Security: SecurityConfig{
			PIIEncryptionKey:   piiEncKey,
			PIIHMACKey:         piiHMACKey,
			CORSAllowedOrigins: parseCSV(getEnvString("CORS_ALLOWED_ORIGINS", "http://localhost:3000,http://localhost:8080")),
			RateLimitRPS:       rateRPS,
			RateLimitBurst:     rateBurst,
			MaxJSONBodyBytes:   maxJSONBytes,
		},
		Storage: StorageConfig{
			LocalDir:        getEnvString("STORAGE_LOCAL_DIR", "./storage/uploads"),
			MaxUploadSizeMB: maxUploadMB,
		},
	}, nil
}

func decodeHexKey(envName, raw string, minBytes int, exact bool) ([]byte, error) {
	if raw == "" {
		return nil, fmt.Errorf("%s is required", envName)
	}
	decoded, err := hex.DecodeString(raw)
	if err != nil {
		return nil, fmt.Errorf("%s must be valid hex: %w", envName, err)
	}
	if exact && len(decoded) != minBytes {
		return nil, fmt.Errorf("%s must decode to exactly %d bytes, got %d", envName, minBytes, len(decoded))
	}
	if !exact && len(decoded) < minBytes {
		return nil, fmt.Errorf("%s must decode to at least %d bytes, got %d", envName, minBytes, len(decoded))
	}
	return decoded, nil
}

func getEnvString(key, fallback string) string {
	if val, ok := os.LookupEnv(key); ok && strings.TrimSpace(val) != "" {
		return strings.TrimSpace(val)
	}
	return fallback
}

func getEnvBool(key string, fallback bool) (bool, error) {
	raw, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(raw) == "" {
		return fallback, nil
	}
	val, err := strconv.ParseBool(strings.TrimSpace(raw))
	if err != nil {
		return false, fmt.Errorf("%s must be a boolean: %w", key, err)
	}
	return val, nil
}

func getEnvInt(key string, fallback int) (int, error) {
	raw, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(raw) == "" {
		return fallback, nil
	}
	val, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return 0, fmt.Errorf("%s must be an integer: %w", key, err)
	}
	return val, nil
}

func getEnvInt64(key string, fallback int64) (int64, error) {
	raw, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(raw) == "" {
		return fallback, nil
	}
	val, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%s must be a 64-bit integer: %w", key, err)
	}
	return val, nil
}

func getEnvFloat(key string, fallback float64) (float64, error) {
	raw, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(raw) == "" {
		return fallback, nil
	}
	val, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil {
		return 0, fmt.Errorf("%s must be a float: %w", key, err)
	}
	return val, nil
}

func getEnvDuration(key string, fallback time.Duration) (time.Duration, error) {
	raw, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(raw) == "" {
		return fallback, nil
	}
	val, err := time.ParseDuration(strings.TrimSpace(raw))
	if err != nil {
		return 0, fmt.Errorf("%s must be a valid duration: %w", key, err)
	}
	if val <= 0 {
		return 0, fmt.Errorf("%s must be > 0", key)
	}
	return val, nil
}

func parseCSV(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
