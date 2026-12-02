# Changelog

All notable changes to **PT XYZ Multifinance Service** are documented in this file.
This project adheres to [Semantic Versioning](https://semver.org/) and follows **Git Flow** (`master`, `develop`, `feature/*`, `release/*`).

## [v1.2.0] - 2026-12-02

### Added
- **Interactive Swagger UI & OpenAPI Specification:**
  - Pinned `github.com/swaggo/swag/cmd/swag` (`v1.16.6`) via Go `tool` directive in `go.mod`, wired `gin-swagger` + `swaggo/files`, and added `make swagger` target generating `docs/swagger/{docs.go,swagger.json,swagger.yaml}` cleanly with zero warnings.
  - Added OpenAPI general API metadata, `BearerAuth` JWT security scheme, concrete typed envelope DTOs (`internal/delivery/http/dto/swagger_dto.go`), `swaggertype:"string"` decimal examples, and full Swagger annotations for all 14 REST endpoints (Health, Auth, Customers & Limits including multipart KTP/Selfie upload, Transactions, and Installments with `Idempotency-Key` headers).
  - Wired `GET /swagger` (`302` redirect) and `GET /swagger/*any` conditionally behind `SWAGGER_ENABLED` (`true` by default outside production; `false` by default when `APP_ENV=production` per OWASP A05).
  - Updated `middleware.SecurityHeaders` to scope a Swagger-compatible CSP strictly to `/swagger` and `/swagger/*` while preserving `default-src 'none'; frame-ancestors 'none'` across all API routes.
  - Added router & config unit tests verifying Swagger enable/disable behavior (`200` vs `404`), 14-operation OpenAPI JSON integrity, and strict API CSP isolation.

### Changed
- Updated `Dockerfile` and `.dockerignore` to include `docs/swagger` in Docker image builds; upgraded GitHub Actions workflow steps to Node.js 24 native major versions (`actions/checkout@v7`, `actions/setup-go@v7`, `docker/setup-buildx-action@v4`, `docker/build-push-action@v7`).
- Updated `README.md`, `docs/api.md`, `docs/architecture.md`, `.env.example`, and `docker-compose.yml` with Swagger UI & `SWAGGER_ENABLED` documentation.

## [v1.1.0] - 2026-12-02

### Added
- **Installment Repayment & Atomic Limit Restoration Engine:**
  - Versioned migration (`migrations/000002_create_installment_payments.{up,down}.sql`) and active `installment_payments` table in `sql/schema_and_seed.sql` with `UNIQUE (transaction_id, installment_number)`, `UNIQUE (idempotency_key)`, strict `DECIMAL(15,2)` / `CHECK` constraints, and actor audit trail (`created_by_user_id`).
  - Domain entities (`InstallmentPayment`, `InstallmentSummary`, `ContractStatus`), sentinel errors (`ErrInstallmentAlreadyPaid`, `ErrContractAlreadyPaidOff`), and `sqlx` repositories (`InstallmentRepository` + `CustomerRepository.RestoreUsedLimit` using `GREATEST(0.00, total_used_limit - ?)`).
  - ACID `InstallmentUsecase` (`PayInstallment` & `GetSummary`): enforces strict sequential repayment (`1 -> 2 -> ... -> tenor_months`), overpayment guards, exact final-installment settlement (`PAID_OFF`), pro-rata restoration of `customers.total_used_limit` by `principal_paid` only (`interest_paid` excluded), and identical single-row `SELECT ... FROM customers WHERE id = ? FOR UPDATE` lock ordering to eliminate deadlocks with concurrent borrowing.
  - REST endpoints `POST /api/v1/transactions/:contract_number/installments` (mandatory `Idempotency-Key` with replay `200 OK` + `Idempotency-Replayed: true`) and `GET /api/v1/transactions/:contract_number/installments` with multi-role RBAC (`CUSTOMER` self anti-IDOR, `PARTNER`, `ADMIN`).
  - Prometheus counter `multifinance_installment_payments_total{status}` exposed on `/metrics`.
- **Concurrency & Live E2E Proof:**
  - Added 3 parallel race-detector concurrency tests in `internal/usecase/installment_concurrency_test.go` (duplicate installment burst, idempotent replay burst, and mixed concurrent borrowing + repayment on the same customer), bringing the total concurrency suite to 7 race-free scenarios verified across 10x `-race` runs and live MySQL 8.0 Docker Compose burst testing.

### Changed
- Promoted `installment_payments` and the *Installment Repayment Engine* from *Future Extension* to active implemented components across `docs/diagrams/erd.{mmd,svg,png}`, `docs/diagrams/architecture.{mmd,svg,png}`, `docs/architecture.md`, `docs/database.md`, `docs/api.md`, and `README.md`.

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
