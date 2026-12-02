# Changelog

All notable changes to **PT XYZ Multifinance Service** are documented in this file.
This project adheres to [Semantic Versioning](https://semver.org/) and follows **Git Flow** (`master`, `develop`, `feature/*`, `release/*`).

## [v1.0.0] - 2026-12-02

### Added
- **Clean Architecture Foundation (Go 1.27 + Gin + sqlx):**
  - Layered structure (`domain`, `usecase`, `repository/mysql`, `delivery/http`, `pkg`, `config`) with fail-fast environment validation, structured JSON logging (`log/slog`) + PII masking (`MaskNIK`, `MaskEmail`), and graceful HTTP shutdown (`SIGINT`/`SIGTERM`).
- **Database Schema & ACID Transaction Management (MySQL 8.0 InnoDB):**
  - Versioned SQL up/down migrations (`migrations/000001_init_schema.*.sql`) and consolidated deliverable `sql/schema_and_seed.sql` seeded with Budi, Annisa, Admin, and Partner accounts.
  - `sqlx` connection pool (`multiStatements=false`, `parseTime=true`, `loc=UTC`) and context-propagated `TxManager.WithTx` (`REPEATABLE READ` with automatic rollback on error and panic).
- **Security & Authentication (5 OWASP Top 10 Controls):**
  - **A01 (Broken Access Control):** HS256 JWT multi-role authentication (`CUSTOMER`, `PARTNER`, `ADMIN`), RBAC middleware, and anti-IDOR customer ownership checks.
  - **A02 (Cryptographic Failures):** `bcrypt` (cost 12) password hashing, `AES-256-GCM` random-nonce NIK encryption, and `HMAC-SHA256` deterministic blind indexing (`nik_hash`).
  - **A03 (Injection):** 100% parameterized `sqlx` queries, strict DTO validation, and magic-byte inspection (`image/jpeg`, `image/png`, `image/webp`) + UUID filename / anti-path-traversal guards for KTP & Selfie uploads.
  - **A05 (Security Misconfiguration):** Security HTTP headers (including HSTS in production), explicit CORS origin whitelist, adaptive request body size limits, per-IP token bucket rate limiter (`429` + `Retry-After`), and sanitized error/panic responses.
  - **A09 (Security Logging & Monitoring):** Anti-log-injection `X-Request-ID` propagation and structured JSON security audit logs escalating `401/403/429` (`WARN`) and `5xx` (`ERROR`) without token or PII leakage.
- **Customer & Shared Cross-Tenor Limit Management:**
  - Customer profile retrieval (masked NIK for `PARTNER`, decrypted NIK for owner/`ADMIN`), profile updates, secure KTP/Selfie upload (`LocalStorage` simulating Object Storage on Docker volume), and shared cross-tenor limit calculation (`available_limit(t) = max(0, limit(t) - total_used_limit)` via `shopspring/decimal`).
- **ACID Concurrent Transaction Engine:**
  - `POST /api/v1/transactions`, `GET /api/v1/transactions`, and `GET /api/v1/transactions/:contract_number` with single-row InnoDB pessimistic locking (`SELECT ... FROM customers WHERE id = ? FOR UPDATE`), OTR-only cross-tenor limit deduction, client-supplied fee/interest/installment recording, and `Idempotency-Key` replay protection.
  - Automated race-detector concurrency suite (`go test -race -count=10`) plus live MySQL 8.0 burst verification proving zero overspending and zero data races.
- **Observability, Containerization, & CI/CD:**
  - Liveness (`/healthz`), MySQL readiness (`/readyz`), and Prometheus `/metrics` endpoints (`http_requests_total`, `http_request_duration_seconds`, `multifinance_transactions_total`).
  - Hardened multi-stage non-root `Dockerfile` (`uid=10001`), one-command `docker-compose.yml` (Go API + MySQL 8.0 auto-seed + uploads volume), and GitHub Actions CI workflow (`.github/workflows/ci.yml`).
- **Deliverables & Documentation:**
  - Application Architecture diagram (`docs/diagrams/architecture.{png,svg,mmd}`) + `docs/architecture.md`.
  - Database ERD (`docs/diagrams/erd.{png,svg,mmd}`) + `docs/database.md`.
  - Comprehensive `README.md` and REST API reference (`docs/api.md`).
