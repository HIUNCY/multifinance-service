# Application Architecture — PT XYZ Multifinance Service

Dokumen ini menjelaskan arsitektur target untuk mentransformasi sistem lama PT XYZ Multifinance (monolith web + MySQL pada satu VM on-premise yang menjadi *Single Point of Failure*) menjadi layanan backend Go yang **scalable, reliable (99,9% availability), maintainable, observable, ACID, dan secure (OWASP Top 10)**.

---

## 1. Diagram Arsitektur Target

![Application Architecture Diagram](./diagrams/architecture.png)

*(Sumber diagram vektor: [architecture.svg](./diagrams/architecture.svg) • Sumber Mermaid: [architecture.mmd](./diagrams/architecture.mmd))*

---

## 2. Perbandingan Kondisi Existing vs Arsitektur Target

| Dimensi | Kondisi Existing (On-Premise) | Arsitektur Target (Solusi) |
| :--- | :--- | :--- |
| **Topologi Compute & DB** | Aplikasi monolith dan MySQL berada pada 1 VM yang sama (*Single Point of Failure*). | Decoupled: cluster **stateless Go Gin API** (multi-AZ Docker/K8s) terpisah dari **MySQL 8.0 Primary + Read Replica**. |
| **Skalabilitas** | Terbatas vertical scaling 1 VM; rentan bottleneck saat rekor penjualan bulanan. | Horizontal auto-scaling pod Go API + offload read query ke Read Replica. |
| **Concurrency & ACID** | Risiko *race condition* & *double spending* limit saat transaksi paralel lintas kanal (Web, E-Commerce, Dealer). | Transaksi MySQL InnoDB (`REPEATABLE READ`) + **Single-Row Lock `SELECT ... FOR UPDATE`** pada baris `customers` + header `Idempotency-Key` (`UNIQUE KEY`) + presisi `shopspring/decimal`. |
| **Storage Dokumen KTP/Selfie** | Tersimpan lokal di VM monolith tanpa isolasi. | Abstraksi `domain.FileStorage` (implementasi lokal di Docker volume, siap swap ke S3/GCS/MinIO) dengan validasi *magic bytes*, UUID filename, permission `0600`, dan batas 5MB. |
| **Keamanan (OWASP)** | Tidak terstandardisasi. | 5 kontrol OWASP Top 10 terimplementasi: A01 (JWT RBAC + Anti-IDOR), A02 (bcrypt + AES-256-GCM NIK + HMAC blind index), A03 (100% parameterized `sqlx` + magic-byte validation), A05 (Security Headers + scoped CSP khusus `/swagger/*`, `SWAGGER_ENABLED` off-by-default di production, CORS whitelist, BodyLimit, RateLimit, Sanitized Errors), A09 (Structured JSON Audit Log + Anti-Log-Injection). |
| **Observability & Deployment** | Reaktif, deployment manual rentan error. | Proaktif via `/healthz`, `/readyz`, Prometheus `/metrics`, `slog` JSON + `X-Request-ID`, serta Git Flow + GitHub Actions CI (`go vet`, `go test -race`, Docker multi-stage build). |

---

## 3. Pemetaan terhadap Business Requirements (`study_case.md`)

1. **99,9% Availability Customer-Facing System (maks downtime ~8,76 jam/tahun):**
   - Multi-AZ stateless Go API pods dengan `GET /healthz` (liveness) dan `GET /readyz` (readiness ping MySQL timeout 2 detik).
   - *Graceful shutdown* (`SIGINT`/`SIGTERM`, 15 detik drain) memastikan transaksi aktif selesai bersih saat rolling deployment.
   - MySQL 8.0 Primary + Standby/Read Replica menghilangkan *Single Point of Failure* pada database.
2. **Proactive Action & Keterbukaan terhadap Error, Bug, Performance, dan Penggunaan:**
   - Prometheus `/metrics` mengekspos `http_requests_total`, `http_request_duration_seconds`, `multifinance_transactions_total{channel,status}`, dan `multifinance_installment_payments_total{status}` dengan route template (`c.FullPath()`) tanpa cardinality explosion.
   - Structured JSON log (`log/slog`) dengan `X-Request-ID` otomatis menaikkan `401/403/429` ke `WARN (security_alert)` dan `5xx` ke `ERROR (server_error)`.
3. **Deployment yang Cepat & Akurat:**
   - Git Flow (`master`, `develop`, `feature/*`, `release/*`) dengan GitHub Actions CI menjalankan `go vet`, `go test -race -cover`, `go build`, dan verifikasi build image Docker non-root (`13.2 MB`).
4. **Keamanan Berbasis Standar OWASP:**
   - Melampaui syarat minimum (3 kontrol -> 5 kontrol konkret: A01, A02, A03, A05, A09) yang terverifikasi lewat unit test.
5. **Data yang ACID:**
   - Seluruh mutasi kritikal (registrasi user+customer, upsert limit, transaksi pembiayaan, dan pembayaran cicilan) dibungkus `TxManager.WithTx` dengan rollback otomatis saat error maupun panic, serta single-row `SELECT ... FOR UPDATE` pada `customers` dengan urutan lock konsisten untuk mencegah *overspend* dan *deadlock*.

---

## 4. Installment Repayment Engine (`v1.1.0`)
Siklus kredit penuh telah diimplementasikan melalui modul **Installment Repayment Engine** pada endpoint `POST/GET /api/v1/transactions/:contract_number/installments` dan tabel `installment_payments`:
1. **Urutan Pembayaran Sekuensial & Validasi Pokok:** Cicilan dibayar berurutan (`1 -> 2 -> ... -> tenor_months`), mencegah pembayaran loncat/duplikat (`UNIQUE (transaction_id, installment_number)`), mencegah overpayment melebihi OTR, serta mewajibkan cicilan terakhir melunasi tepat sisa pokok (`remaining_principal == 0` -> status `PAID_OFF`).
2. **Pemulihan Limit Pro-Rata Atomik:** Setiap pencatatan cicilan memulihkan `customers.total_used_limit` sebesar `principal_paid` secara atomik (`GREATEST(0.00, total_used_limit - principal_paid)`), sementara `interest_paid` dicatat tanpa memulihkan limit.
3. **Zero Deadlock dengan Peminjaman Konkuren:** `PayInstallment` mengambil single-row lock `SELECT ... FROM customers WHERE id = ? FOR UPDATE` terlebih dahulu (identik dengan urutan lock `CreateTransaction`), sehingga transaksi peminjaman baru dan pelunasan cicilan konkuren pada konsumen yang sama ter-serialisasi bersih tanpa deadlock.
