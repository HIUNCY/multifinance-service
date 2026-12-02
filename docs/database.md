# Database Design & ERD — PT XYZ Multifinance Service

Dokumen ini memaparkan desain database relasional MySQL 8.0 (`InnoDB`, `utf8mb4_unicode_ci`) yang 100% sinkron dengan [sql/schema_and_seed.sql](../sql/schema_and_seed.sql), [migrations/000001_init_schema.up.sql](../migrations/000001_init_schema.up.sql), dan [migrations/000002_create_installment_payments.up.sql](../migrations/000002_create_installment_payments.up.sql).

---

## 1. Entity Relationship Diagram (ERD)

![Database Entity Relationship Diagram](./diagrams/erd.png)

*(Sumber diagram vektor: [erd.svg](./diagrams/erd.svg) • Sumber Mermaid: [erd.mmd](./diagrams/erd.mmd))*

---

## 2. Kamus Data & Constraint

### a. Tabel `users`
Menyimpan akun autentikasi multi-role untuk akses API (OWASP A01 & A02).
- **PK:** `id` (`BIGINT UNSIGNED AUTO_INCREMENT`)
- **UK:** `uq_users_email (email)`
- **Kolom kunci:** `password_hash` (`bcrypt` cost 12), `role` (`ENUM('CUSTOMER', 'PARTNER', 'ADMIN')`).

### b. Tabel `customers`
Menyimpan data personal konsumen (termasuk data sensitif PII) serta akumulasi pemakaian limit lintas tenor.
- **PK:** `id` (`BIGINT UNSIGNED AUTO_INCREMENT`) — **target single-row lock `SELECT ... FOR UPDATE`**
- **FK & UK:** `uq_customers_user_id (user_id -> users.id)`
- **UK PII:** `uq_customers_nik_hash (nik_hash CHAR(64))` — *HMAC-SHA256 blind index* untuk validasi unik NIK tanpa menyimpan NIK plaintext.
- **Enkripsi PII:** `nik_encrypted` menyimpan ciphertext `AES-256-GCM` (base64 dengan 12-byte random nonce).
- **CHECK Constraints:** `salary >= 0.00`, `total_used_limit >= 0.00`.
- **Dokumen:** `ktp_photo_url`, `selfie_photo_url` menyimpan path/URL aman (bukan BLOB biner di database).

### c. Tabel `customer_limits`
Menyimpan plafon kredit awal (*ceiling*) konsumen untuk setiap tenor.
- **PK:** `id`
- **Composite UK:** `uq_customer_tenor (customer_id, tenor_months)`
- **FK:** `customer_id -> customers.id` (`ON DELETE CASCADE`)
- **CHECK Constraints:** `tenor_months IN (1, 2, 3, 6)`, `limit_amount >= 0.00`.

### d. Tabel `transactions`
Mencatat kontrak transaksi pembiayaan dari seluruh kanal (`WEB`, `ECOMMERCE`, `DEALER`).
- **PK:** `id`
- **UK:** `uq_transactions_contract_number (contract_number)`, `uq_transactions_idempotency_key (idempotency_key)`
- **FK:** `customer_id -> customers.id`, `created_by_user_id -> users.id` (jejak audit aktor `CUSTOMER`/`PARTNER`/`ADMIN`).
- **Secondary Index:** `idx_transactions_customer_created (customer_id, created_at DESC)` untuk paginasi riwayat transaksi cepat.
- **CHECK Constraints:** `tenor_months IN (1, 2, 3, 6)`, `otr > 0.00`, `admin_fee >= 0.00`, `installment_amount > 0.00`, `interest_amount >= 0.00`.

### e. Tabel `installment_payments`
Mencatat pembayaran cicilan berurutan (*sequential repayments*) untuk setiap kontrak pembiayaan sekaligus menjadi dasar pemulihan `customers.total_used_limit` secara pro-rata sebesar `principal_paid`.
- **PK:** `id` (`BIGINT UNSIGNED AUTO_INCREMENT`)
- **Composite UK:** `uq_installment_tx_number (transaction_id, installment_number)` — mencegah pembayaran cicilan ke-N tercatat dua kali.
- **UK:** `uq_installment_idempotency_key (idempotency_key)` — idempotency guard untuk retry jaringan.
- **FK:** `transaction_id -> transactions.id` (`ON DELETE RESTRICT`), `created_by_user_id -> users.id` (`ON DELETE RESTRICT`, audit aktor `CUSTOMER`/`PARTNER`/`ADMIN`).
- **Secondary Index:** `idx_installment_created_by_user_id (created_by_user_id)`.
- **CHECK Constraints:** `installment_number BETWEEN 1 AND 6`, `principal_paid > 0.00`, `interest_paid >= 0.00`.

---

## 3. Alasan Desain `total_used_limit` & Strategi Locking ACID

Aturan bisnis menyatakan bahwa **limit antar tenor saling memotong** dan **hanya OTR yang mengurangi limit**:

$$\text{available\_limit}(\text{tenor}) = \max(0,\ \text{limit\_amount}(\text{tenor}) - \text{total\_used\_limit})$$

Menyimpan `total_used_limit` pada baris induk `customers` (bukan menduplikasi saldo terpotong pada 4 baris `customer_limits`) memberikan 2 keunggulan rekayasa krusial:
1. **Single-Row Pessimistic Lock tanpa Deadlock:** Di dalam transaksi `REPEATABLE READ`, service cukup mengunci **1 baris** (`SELECT ... FROM customers WHERE id = ? FOR UPDATE`). Semua request konkuren untuk konsumen yang sama akan antre secara deterministik, mustahil terjadi *deadlock* urutan kunci lintas baris tenor, sementara konsumen berbeda tetap berjalan paralel penuh.
2. **Single Source of Truth:** Satu operasi atomik `UPDATE customers SET total_used_limit = total_used_limit + ? WHERE id = ?` langsung merefleksikan pemotongan limit secara konsisten di semua tenor (1, 2, 3, dan 6 bulan).

---

## 4. Data Seed Awal (`sql/schema_and_seed.sql`)

| Konsumen | Tenor 1 | Tenor 2 | Tenor 3 | Tenor 6 |
| :--- | ---: | ---: | ---: | ---: |
| **Budi** (`budi@example.com`) | 100.000 | 200.000 | 500.000 | 700.000 |
| **Annisa** (`annisa@example.com`) | 1.000.000 | 1.200.000 | 1.500.000 | 2.000.000 |

Ditambah 2 akun default untuk pengujian role: `admin@xyzmultifinance.co.id` (`ADMIN`) dan `partner.dealer@xyzmultifinance.co.id` (`PARTNER`).

---

## 5. Siklus Pemulihan Limit (`installment_payments`)
Tabel `installment_payments` aktif diterapkan sejak `v1.1.0` (didefinisikan di [migrations/000002_create_installment_payments.up.sql](../migrations/000002_create_installment_payments.up.sql) dan [sql/schema_and_seed.sql](../sql/schema_and_seed.sql)). Di dalam satu transaksi MySQL `REPEATABLE READ`:
1. Service mengunci baris induk `SELECT ... FROM customers WHERE id = ? FOR UPDATE` terlebih dahulu (urutan lock identik dengan `CreateTransaction` sehingga anti-deadlock saat peminjaman dan pelunasan berlangsung bersamaan).
2. Service memvalidasi urutan cicilan (`1 -> 2 -> ... -> tenor_months`) dan akumulasi `principal_paid` agar tidak melampaui `transactions.otr`.
3. Service menyimpan baris `installment_payments` lalu memulihkan limit secara atomik: `UPDATE customers SET total_used_limit = GREATEST(0.00, total_used_limit - ?) WHERE id = ?`.
4. Ketika seluruh tenor terbayar dan `remaining_principal == 0.00`, status kontrak otomatis menjadi `PAID_OFF` dan seluruh plafon OTR kembali tersedia lintas tenor.
