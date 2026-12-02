# API Documentation — PT XYZ Multifinance Service

Base URL lokal (default): `http://localhost:8080`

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
| `GET` | `/healthz` | Public | — | Liveness probe |
| `GET` | `/readyz` | Public | — | Readiness probe (MySQL ping timeout 2s) |
| `GET` | `/metrics` | Public / Internal | — | Prometheus metrics exposition format |

---

## 2. Kode Status HTTP & Sanitasi Error

| HTTP Code | Makna |
| :---: | :--- |
| `200 OK` | Permintaan berhasil, atau idempotent replay (`Idempotency-Replayed: true`) |
| `201 Created` | Registrasi atau kontrak transaksi baru berhasil dibuat |
| `400 Bad Request` | Payload tidak valid, header `Idempotency-Key` hilang, tenor tidak valid, atau file upload bukan gambar valid |
| `401 Unauthorized` | Token JWT hilang/invalid/expired atau kredensial login salah |
| `403 Forbidden` | Role tidak diizinkan atau pelanggaran kepemilikan (anti-IDOR) |
| `404 Not Found` | Resource (`customer` / `contract_number`) atau endpoint tidak ditemukan |
| `409 Conflict` | Email/NIK sudah terdaftar atau `Idempotency-Key` dipakai konsumen lain |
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

### 3.9 Observability Probes & Metrics

```bash
curl -s http://localhost:8080/healthz
curl -s http://localhost:8080/readyz
curl -s http://localhost:8080/metrics | grep -E "http_requests_total|multifinance_transactions_total"
```
