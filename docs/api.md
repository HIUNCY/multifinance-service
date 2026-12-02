# API Documentation — PT XYZ Multifinance Service

Base URL lokal (default): `http://localhost:8080`

> **Interactive Swagger UI:** Akses `http://localhost:8080/swagger/index.html` (atau `/swagger` untuk redirect otomatis) saat menjalankan aplikasi secara lokal maupun lewat Docker Compose. Klik tombol **Authorize** di kanan atas dan masukkan `Bearer <access_token>` dari endpoint login untuk langsung menguji seluruh 14 endpoint. Spesifikasi OpenAPI statis juga tersedia di [docs/swagger/swagger.json](./swagger/swagger.json) dan [docs/swagger/swagger.yaml](./swagger/swagger.yaml). Secara default Swagger UI otomatis nonaktif (`404`) pada `APP_ENV=production` kecuali `SWAGGER_ENABLED=true`.

Seluruh endpoint JSON menggunakan format envelope standar:

```json
{
  "success": true,
  "message": "descriptive message",
  "data": {},
  "meta": {}
}
```

---

## 1. Matriks Endpoint & Otorisasi Role

| Method | Endpoint | Auth | Role Diizinkan | Catatan |
| :---: | :--- | :---: | :--- | :--- |
| `POST` | `/api/v1/auth/register` | Public | — | Registrasi akun `CUSTOMER` baru (atomik `users` + `customers`) |
| `POST` | `/api/v1/auth/login` | Public | — | Mengembalikan HS256 JWT `Bearer` token |
| `GET` | `/api/v1/customers/:id` | Bearer JWT | `CUSTOMER` (self), `PARTNER`, `ADMIN` | Anti-IDOR; `PARTNER` menerima NIK ter-mask (`3171********0001`) |
| `PUT` | `/api/v1/customers/:id` | Bearer JWT | `CUSTOMER` (self), `ADMIN` | Perbarui profil konsumen |
| `POST` | `/api/v1/customers/:id/documents` | Bearer JWT | `CUSTOMER` (self), `ADMIN` | Upload KTP / Selfie (`multipart/form-data`, maks 5MB, JPEG/PNG/WebP) |
| `GET` | `/api/v1/customers/:id/limits` | Bearer JWT | `CUSTOMER` (self), `PARTNER`, `ADMIN` | Cek plafon per tenor, `total_used_limit`, & `available_limit` |
| `PUT` | `/api/v1/customers/:id/limits` | Bearer JWT | `ADMIN` | Upsert plafon limit tenor (`1, 2, 3, 6`) |
| `POST` | `/api/v1/transactions` | Bearer JWT | `CUSTOMER` (self), `PARTNER`, `ADMIN` | **Wajib header `Idempotency-Key`**; ACID row-locked `FOR UPDATE` |
| `GET` | `/api/v1/transactions` | Bearer JWT | `CUSTOMER` (self), `PARTNER`, `ADMIN` | Daftar kontrak berpaginasi (`page`, `page_size`, `customer_id`) |
| `GET` | `/api/v1/transactions/:contract_number` | Bearer JWT | `CUSTOMER` (self), `PARTNER`, `ADMIN` | Detail satu kontrak pembiayaan |
| `POST` | `/api/v1/transactions/:contract_number/installments` | Bearer JWT | `CUSTOMER` (self), `PARTNER`, `ADMIN` | **Wajib header `Idempotency-Key`**; bayar cicilan berurutan & pulihkan limit sebesar `principal_paid` |
| `GET` | `/api/v1/transactions/:contract_number/installments` | Bearer JWT | `CUSTOMER` (self), `PARTNER`, `ADMIN` | Ringkasan pelunasan kontrak (`ACTIVE`/`PAID_OFF`, sisa pokok) & riwayat pembayaran |
| `GET` | `/healthz` | Public | — | Liveness probe |
| `GET` | `/readyz` | Public | — | Readiness probe (MySQL ping timeout 2s) |
| `GET` | `/metrics` | Public / Internal | — | Prometheus metrics exposition format |
| `GET` | `/swagger/index.html` | Public (non-prod) | — | Interactive Swagger UI & `/swagger/doc.json` (dikontrol oleh `SWAGGER_ENABLED`) |

---

## 2. Kode Status HTTP & Sanitasi Error

| HTTP Code | Makna |
| :---: | :--- |
| `200 OK` | Permintaan berhasil, atau idempotent replay (`Idempotency-Replayed: true`) |
| `201 Created` | Registrasi, kontrak transaksi baru, atau pembayaran cicilan baru berhasil dicatat |
| `400 Bad Request` | Payload tidak valid, header `Idempotency-Key` hilang, tenor/urutan cicilan tidak valid, nominal overpayment, atau file upload bukan gambar valid |
| `401 Unauthorized` | Token JWT hilang/invalid/expired atau kredensial login salah |
| `403 Forbidden` | Role tidak diizinkan atau pelanggaran kepemilikan (anti-IDOR) |
| `404 Not Found` | Resource (`customer` / `contract_number`) atau endpoint tidak ditemukan |
| `409 Conflict` | Email/NIK sudah terdaftar, `Idempotency-Key` dipakai kontrak/konsumen lain, cicilan ke-N sudah dibayar, atau kontrak sudah `PAID_OFF` |
| `413 Payload Too Large` | Ukuran body melebihi batas (`1 MB` JSON / `5 MB` upload dokumen) |
| `422 Unprocessable Entity` | `insufficient credit limit` (`OTR > limit_tenor - total_used_limit`) |
| `429 Too Many Requests` | Rate limit per IP terlampaui (disertai header `Retry-After`) |
| `500 Internal Server Error` | Error internal tersanitasi (tidak pernah membocorkan stack trace / SQL) |
| `503 Service Unavailable` | `/readyz` gagal ping MySQL |

---

## 3. Contoh Request & Response (`curl`)

### 3.1 Login (`POST /api/v1/auth/login`)

```bash
curl -s -X POST http://localhost:8080/api/v1/auth/login \
  -H "Content-Type: application/json" \
  -d '{
    "email": "budi@example.com",
    "password": "Budi@123456"
  }'
```

Response (`200 OK`):
```json
{
  "success": true,
  "message": "login successful",
  "data": {
    "access_token": "<JWT_TOKEN>",
    "token_type": "Bearer",
    "expires_in": 86400,
    "user_id": 3,
    "customer_id": 1,
    "role": "CUSTOMER"
  }
}
```

### 3.2 Registrasi Konsumen Baru (`POST /api/v1/auth/register`)

```bash
curl -s -X POST http://localhost:8080/api/v1/auth/register \
  -H "Content-Type: application/json" \
  -d '{
    "email": "siti@example.com",
    "password": "StrongPassword123!",
    "nik": "3171011405950099",
    "full_name": "Siti",
    "legal_name": "SITI AMINAH",
    "birth_place": "Surabaya",
    "birth_date": "1995-08-17",
    "salary": "9500000.00"
  }'
```

### 3.3 Cek Profil Konsumen (`GET /api/v1/customers/:id`)

```bash
curl -s http://localhost:8080/api/v1/customers/1 \
  -H "Authorization: Bearer $TOKEN"
```

### 3.4 Upload Foto KTP / Selfie (`POST /api/v1/customers/:id/documents`)

```bash
curl -s -X POST http://localhost:8080/api/v1/customers/1/documents \
  -H "Authorization: Bearer $TOKEN" \
  -F "type=ktp" \
  -F "file=@/path/to/ktp.jpg"
```

### 3.5 Cek Limit Lintas Tenor (`GET /api/v1/customers/:id/limits`)

```bash
curl -s http://localhost:8080/api/v1/customers/1/limits \
  -H "Authorization: Bearer $TOKEN"
```

Response awal Budi (`200 OK`):
```json
{
  "success": true,
  "message": "customer limits retrieved",
  "data": {
    "customer_id": 1,
    "total_used_limit": "0.00",
    "tenors": [
      { "tenor_months": 1, "limit_amount": "100000.00", "available_limit": "100000.00" },
      { "tenor_months": 2, "limit_amount": "200000.00", "available_limit": "200000.00" },
      { "tenor_months": 3, "limit_amount": "500000.00", "available_limit": "500000.00" },
      { "tenor_months": 6, "limit_amount": "700000.00", "available_limit": "700000.00" }
    ]
  }
}
```

### 3.6 Ubah Limit Konsumen — Admin Only (`PUT /api/v1/customers/:id/limits`)

```bash
curl -s -X PUT http://localhost:8080/api/v1/customers/1/limits \
  -H "Authorization: Bearer $ADMIN_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "limits": [
      { "tenor_months": 1, "limit_amount": "150000.00" },
      { "tenor_months": 2, "limit_amount": "250000.00" }
    ]
  }'
```

### 3.7 Buat Transaksi Pembiayaan — Concurrent-Safe (`POST /api/v1/transactions`)

```bash
curl -s -X POST http://localhost:8080/api/v1/transactions \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -H "Idempotency-Key: order-budi-20261202-001" \
  -d '{
    "tenor_months": 2,
    "channel": "ECOMMERCE",
    "otr": "150000.00",
    "admin_fee": "15000.00",
    "installment_amount": "85000.00",
    "interest_amount": "5000.00",
    "asset_name": "Kulkas 2 Pintu"
  }'
```

> Untuk role `PARTNER` atau `ADMIN`, sertakan `"customer_id": 1` pada JSON payload untuk bertransaksi atas nama konsumen dari kanal `ECOMMERCE` atau `DEALER`.

Response (`201 Created` untuk transaksi baru; `200 OK` + header `Idempotency-Replayed: true` untuk retry dengan `Idempotency-Key` yang sama):
```json
{
  "success": true,
  "message": "transaction created successfully",
  "data": {
    "id": 1,
    "contract_number": "XYZ-20261202-B725A6F9",
    "idempotency_key": "order-budi-20261202-001",
    "customer_id": 1,
    "created_by_user_id": 3,
    "tenor_months": 2,
    "channel": "ECOMMERCE",
    "otr": "150000.00",
    "admin_fee": "15000.00",
    "installment_amount": "85000.00",
    "interest_amount": "5000.00",
    "asset_name": "Kulkas 2 Pintu",
    "created_at": "2026-12-02T11:18:14Z"
  }
}
```

Setelah transaksi OTR `150.000` di atas, `GET /api/v1/customers/1/limits` akan mengembalikan:
- `total_used_limit`: `"150000.00"`
- Tenor 1 `available_limit`: `"0.00"`
- Tenor 2 `available_limit`: `"50000.00"`
- Tenor 3 `available_limit`: `"350000.00"`
- Tenor 6 `available_limit`: `"550000.00"`

### 3.8 Daftar & Detail Transaksi

```bash
# Daftar transaksi konsumen (paginated)
curl -s "http://localhost:8080/api/v1/transactions?page=1&page_size=20" \
  -H "Authorization: Bearer $TOKEN"

# Detail satu kontrak
curl -s http://localhost:8080/api/v1/transactions/XYZ-20261202-B725A6F9 \
  -H "Authorization: Bearer $TOKEN"
```

### 3.9 Pembayaran Cicilan & Pemulihan Limit (`POST/GET /api/v1/transactions/:contract_number/installments`)

Pembayaran cicilan wajib dilakukan secara **berurutan** (`1 -> 2 -> ... -> tenor_months`). Hanya `principal_paid` yang memulihkan `customers.total_used_limit`; `interest_paid` tidak memulihkan limit. Cicilan terakhir wajib melunasi tepat sisa pokok (`remaining_principal`).

```bash
# Bayar cicilan ke-1 dari kontrak Tenor 2 (OTR 150.000)
curl -s -X POST http://localhost:8080/api/v1/transactions/XYZ-20261202-B725A6F9/installments \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -H "Idempotency-Key: pay-budi-20261202-inst-1" \
  -d '{
    "installment_number": 1,
    "principal_paid": "75000.00",
    "interest_paid": "2500.00"
  }'
```

Response (`201 Created` untuk pembayaran baru; `200 OK` + header `Idempotency-Replayed: true` untuk retry dengan `Idempotency-Key` yang sama):
```json
{
  "success": true,
  "message": "installment payment recorded successfully",
  "data": {
    "contract_number": "XYZ-20261202-B725A6F9",
    "contract_status": "ACTIVE",
    "remaining_principal": "75000.00",
    "remaining_installments": 1,
    "payment": {
      "id": 1,
      "transaction_id": 1,
      "created_by_user_id": 3,
      "idempotency_key": "pay-budi-20261202-inst-1",
      "installment_number": 1,
      "principal_paid": "75000.00",
      "interest_paid": "2500.00",
      "paid_at": "2026-12-02T11:25:00Z"
    }
  }
}
```

Setelah cicilan ke-1 dibayar (`principal_paid = 75000.00`), `total_used_limit` Budi berkurang dari `150000.00` menjadi `75000.00` sehingga sisa limit otomatis pulih: Tenor 1 = `25000.00`, Tenor 2 = `125000.00`, Tenor 3 = `425000.00`, Tenor 6 = `625000.00`.

```bash
# Cek ringkasan & riwayat pembayaran cicilan kontrak
curl -s http://localhost:8080/api/v1/transactions/XYZ-20261202-B725A6F9/installments \
  -H "Authorization: Bearer $TOKEN"
```

Response (`200 OK`):
```json
{
  "success": true,
  "message": "installment summary retrieved",
  "data": {
    "contract_number": "XYZ-20261202-B725A6F9",
    "customer_id": 1,
    "tenor_months": 2,
    "otr": "150000.00",
    "paid_installments": 1,
    "remaining_installments": 1,
    "total_principal_paid": "75000.00",
    "remaining_principal": "75000.00",
    "status": "ACTIVE",
    "payments": [
      {
        "id": 1,
        "transaction_id": 1,
        "created_by_user_id": 3,
        "idempotency_key": "pay-budi-20261202-inst-1",
        "installment_number": 1,
        "principal_paid": "75000.00",
        "interest_paid": "2500.00",
        "paid_at": "2026-12-02T11:25:00Z"
      }
    ]
  }
}
```

### 3.10 Observability Probes & Metrics

```bash
curl -s http://localhost:8080/healthz
curl -s http://localhost:8080/readyz
curl -s http://localhost:8080/metrics | grep -E "http_requests_total|multifinance_(transactions|installment_payments)_total"
```
