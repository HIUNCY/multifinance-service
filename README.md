# PT XYZ Multifinance Service

Backend REST API untuk sistem pembiayaan konsumen **PT XYZ Multifinance** (White Goods, Motor, Mobil) yang dibangun dengan **Go**, **Gin**, **sqlx**, dan **MySQL 8.0** — dirancang untuk menggantikan arsitektur monolith on-premise (App + DB dalam 1 VM) menjadi layanan yang **scalable, high-availability (99,9%), ACID, concurrency-safe, observable, dan sesuai standar OWASP Top 10**.

---

## Ringkasan Aturan Bisnis & Asumsi

| Aturan | Implementasi |
| :--- | :--- |
| **Pemotongan Limit Lintas Tenor** | Limit antar tenor (`1`, `2`, `3`, `6` bulan) **saling memotong** dengan formula:<br/>`available_limit(tenor) = max(0, limit_tenor - total_used_limit)` |
| **Komponen Pemotong Limit** | **Hanya OTR** yang divalidasi terhadap limit dan menambah `total_used_limit`. |
| **Admin Fee, Bunga, & Cicilan** | Dikirim oleh client/channel pada payload transaksi dan divalidasi ketat (`otr > 0`, `installment_amount > 0`, `admin_fee >= 0`, `interest_amount >= 0`). Seluruh nominal menggunakan `shopspring/decimal` + `DECIMAL(15,2)`. |
| **Aktor & Multi-Channel** | Multi-role JWT: `CUSTOMER` (kanal `WEB`, hanya akses akun sendiri — anti-IDOR), `PARTNER` (kanal `ECOMMERCE` & `DEALER`), dan `ADMIN` (manajemen limit & profil). |
| **Pembayaran Cicilan & Pemulihan Limit (`v1.1.0`)** | Pembayaran cicilan wajib berurutan (`1 -> 2 -> ... -> tenor_months`) melalui `POST /api/v1/transactions/:contract_number/installments`. Setiap cicilan memulihkan `customers.total_used_limit` secara atomik sebesar `principal_paid` (pro-rata); `interest_paid` tidak memulihkan limit. |

> **Contoh Perhitungan Limit Lintas Tenor (Budi):**
> Plafon awal Budi: Tenor 1 = `100.000`, Tenor 2 = `200.000`, Tenor 3 = `500.000`, Tenor 6 = `700.000`.
> Jika Budi bertransaksi OTR **`150.000`** pada Tenor 2 (`total_used_limit = 150.000`), maka sisa limit menjadi:
> **Tenor 1 = `0`**, **Tenor 2 = `50.000`**, **Tenor 3 = `350.000`**, **Tenor 6 = `550.000`**.

---

## Matriks Pemenuhan Persyaratan & Deliverables

| Persyaratan / Deliverable | Lokasi / Bukti Implementasi |
| :--- | :--- |
| **Bahasa Go + Clean Code Architecture** | `cmd/api` -> `internal/{domain,usecase,repository/mysql,delivery/http,pkg,config}` |
| **Git Flow** | Branch `master`, `develop`, `feature/*` (`--no-ff` merge), `hotfix/*`, dan `release/v1.0.0` .. `release/v1.2.0` |
| **Handling Concurrent Transaction & Repayment** | `POST /api/v1/transactions` & `POST /api/v1/transactions/:contract_number/installments`: `SELECT ... FROM customers WHERE id = ? FOR UPDATE` + `Idempotency-Key` + 7 concurrency race tests ([transaction_concurrency_test.go](./internal/usecase/transaction_concurrency_test.go) & [installment_concurrency_test.go](./internal/usecase/installment_concurrency_test.go)) |
| **Keamanan OWASP Top 10 (5 Kontrol)** | **A01** JWT HS256 RBAC & Anti-IDOR • **A02** `bcrypt` + `AES-256-GCM` NIK + `HMAC-SHA256` blind index • **A03** 100% parameterized `sqlx` (`multiStatements=false`) + magic-byte upload guard • **A05** Security Headers, CORS whitelist, BodySizeLimit, IP RateLimiter, Sanitized Errors • **A09** `slog` JSON Audit Log + Anti-Log-Injection `X-Request-ID` |
| **Unit Tests** | `go test -race -cover ./...` (lulus 100%, zero data race, termasuk uji stress peminjaman & pelunasan konkuren) |
| **Dockerize (Nilai Tambah)** | Multi-stage non-root [Dockerfile](./Dockerfile) (`uid=10001`, ~13,2 MB) + [docker-compose.yml](./docker-compose.yml) |
| **CI/CD Readiness** | [.github/workflows/ci.yml](./.github/workflows/ci.yml) (`go vet`, `go test -race`, `go build`, Docker build) |
| **File SQL (Deliverable)** | [sql/schema_and_seed.sql](./sql/schema_and_seed.sql) & [migrations/](./migrations/) (`000001..000002`) |
| **Gambar Arsitektur Aplikasi (Deliverable)** | [docs/diagrams/architecture.png](./docs/diagrams/architecture.png) ([SVG](./docs/diagrams/architecture.svg) • [Mermaid](./docs/diagrams/architecture.mmd) • [Narasi](./docs/architecture.md)) |
| **Gambar Database ERD (Deliverable)** | [docs/diagrams/erd.png](./docs/diagrams/erd.png) ([SVG](./docs/diagrams/erd.svg) • [Mermaid](./docs/diagrams/erd.mmd) • [Narasi](./docs/database.md)) |
| **Dokumentasi API & Swagger UI** | [docs/api.md](./docs/api.md) • Interactive Swagger UI (`GET /swagger/index.html`) • OpenAPI Spec ([swagger.json](./docs/swagger/swagger.json) • [swagger.yaml](./docs/swagger/swagger.yaml)) |

---

## Arsitektur Aplikasi Target

![Application Architecture Diagram](./docs/diagrams/architecture.png)

Detail perbandingan monolith eksisting vs arsitektur target serta pemetaan ke 5 *Business Requirements* (99,9% availability, observability proaktif, fast & accurate deployment, OWASP, ACID) tersedia di [docs/architecture.md](./docs/architecture.md).

---

## Desain Database (ERD)

![Database Entity Relationship Diagram](./docs/diagrams/erd.png)

Kamus data, constraint MySQL 8.0, dan penjelasan alasan desain *single-row lock* `customers.total_used_limit` tersedia di [docs/database.md](./docs/database.md).

---

## Struktur Proyek (Clean Architecture)

```text
multifinance-service/
├── cmd/api/main.go                       # Composition root, DI wiring & graceful shutdown
├── internal/
│   ├── config/                           # Typed env loader & fail-fast secret validation
│   ├── domain/                           # Entities, sentinel errors, repository/tx interfaces
│   ├── usecase/                          # Auth, Customer/Limit, ACID Transaction, Installment Repayment & Concurrency tests
│   ├── repository/mysql/                 # Parameterized sqlx repos (users, customers, limits, tx, installments), TxManager
│   ├── delivery/http/
│   │   ├── dto/                          # Request/Response DTOs & sanitized error mapper
│   │   ├── handler/                      # Gin handlers (auth, customer, transaction, installment, health)
│   │   ├── middleware/                   # RequestID, Recovery, AuditLog, Metrics, Security, CORS, RateLimit, JWT/RBAC/IDOR
│   │   └── router.go                     # Gin engine & route registration
│   └── pkg/
│       ├── crypto/                       # bcrypt + AES-256-GCM + HMAC-SHA256 blind index
│       ├── jwt/                          # HS256 JWT manager (anti algorithm-confusion)
│       ├── logger/                       # Structured slog JSON logger + PII masking
│       ├── metrics/                      # Prometheus collectors (/metrics)
│       └── storage/                      # Local storage (magic-byte check, UUID, 0600, anti-traversal)
├── migrations/                           # Versioned SQL up/down DDL
├── sql/schema_and_seed.sql               # Deliverable SQL: schema + seed Budi, Annisa, Admin, Partner
├── docs/                                 # Architecture, Database, API docs, diagrams & Swagger OpenAPI specs (docs/swagger/)
├── .github/workflows/ci.yml              # GitHub Actions CI pipeline
├── Dockerfile                            # Multi-stage non-root container
├── docker-compose.yml                    # Go API + MySQL 8.0 + auto-seed + upload volume
└── Makefile                              # Developer commands
```

---

## Quick Start

### Opsi 1 — Menjalankan dengan Docker Compose (Rekomendasi)

```bash
# Jalankan MySQL 8.0 (auto-seed sql/schema_and_seed.sql) + Go API
docker compose up --build -d

# Cek status health, readiness, dan buka Swagger UI interaktif
curl -s http://localhost:8080/healthz
curl -s http://localhost:8080/readyz
# Buka di browser: http://localhost:8080/swagger/index.html

# Regenerasi spesifikasi OpenAPI setelah mengubah anotasi handler
make swagger

# Hentikan stack (tambahkan -v untuk menghapus volume DB & upload)
docker compose down
```

> Jika port `8080` atau `3306` sedang dipakai di mesin Anda, jalankan dengan override port:
> `APP_PORT=18080 DB_HOST_PORT=13306 docker compose up --build -d`

### Opsi 2 — Menjalankan Lokal dengan Go

```bash
cp .env.example .env
# Pastikan MySQL 8.0 sudah berjalan dan impor sql/schema_and_seed.sql:
# mysql -u root -p < sql/schema_and_seed.sql

set -a && source .env && set +a
make run
```

---

## Akun Demo Seed (`sql/schema_and_seed.sql`)

| Role | Email | Password | Keterangan |
| :--- | :--- | :--- | :--- |
| `ADMIN` | `admin@xyzmultifinance.co.id` | `Admin@123456` | Akses penuh profil, transaksi, & ubah plafon limit |
| `PARTNER` | `partner.dealer@xyzmultifinance.co.id` | `Partner@123456` | Buat transaksi atas nama `customer_id` (`ECOMMERCE`/`DEALER`); NIK ter-mask |
| `CUSTOMER` | `budi@example.com` | `Budi@123456` | `customer_id=1`, Limit: `100k / 200k / 500k / 700k` |
| `CUSTOMER` | `annisa@example.com` | `Annisa@123456` | `customer_id=2`, Limit: `1M / 1.2M / 1.5M / 2M` |

---

## Pengujian (Unit Test & Concurrency Race Proof)

```bash
# Static analysis
make vet

# Seluruh unit & concurrency tests dengan Go race detector
make test-race

# Laporan coverage
make cover

# Stress-test khusus concurrency (5 putaran berturut-turut dengan -race)
go test -race -count=5 -v -run TestConcurrent ./internal/usecase/...
```

### Mekanisme Handling Concurrent Transaction & Repayment
1. **Single-Row Lock (`SELECT ... FOR UPDATE`):** Baik `POST /api/v1/transactions` maupun `POST /api/v1/transactions/:contract_number/installments` mengunci tepat 1 baris induk pada tabel `customers` terlebih dahulu di dalam transaksi MySQL `REPEATABLE READ` — memserialisasi semua peminjaman dan pelunasan paralel untuk konsumen yang sama **tanpa risiko deadlock**, sementara konsumen berbeda tetap berjalan paralel.
2. **Idempotency Guard (`Idempotency-Key`):** Setiap request peminjaman maupun pembayaran cicilan wajib membawa header `Idempotency-Key` dengan `UNIQUE KEY` di database, sehingga retry jaringan dari Web/E-Commerce/Dealer mengembalikan hasil yang sama (`200 OK`, header `Idempotency-Replayed: true`) tanpa pemotongan/pemulihan limit ganda.
3. **Verifikasi Otomatis:** 7 skenario uji paralel di [transaction_concurrency_test.go](./internal/usecase/transaction_concurrency_test.go) dan [installment_concurrency_test.go](./internal/usecase/installment_concurrency_test.go) (burst Tenor 2 Budi, cross-tenor burst, multi-konsumen paralel, idempotency replay, concurrent duplicate installment race, idempotent installment replay, serta mixed concurrent borrowing + repayment pada Budi) terbukti lulus konsisten dengan `go test -race`.

---

## Referensi API & Swagger UI

- **Interactive Swagger UI (lokal / Docker):** `http://localhost:8080/swagger/index.html` (otomatis nonaktif dengan `404` saat `APP_ENV=production` kecuali `SWAGGER_ENABLED=true` di-set eksplisit — OWASP A05).
- **Spesifikasi OpenAPI siap impor (Postman / Insomnia):** [docs/swagger/swagger.json](./docs/swagger/swagger.json) • [docs/swagger/swagger.yaml](./docs/swagger/swagger.yaml).
- **Panduan lengkap, matriks otorisasi role, dan contoh `curl`:** **[docs/api.md](./docs/api.md)**.
