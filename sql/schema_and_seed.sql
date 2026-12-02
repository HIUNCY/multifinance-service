-- =============================================================================
-- PT XYZ Multifinance Service — Consolidated Database Schema & Seed Data
-- Target Engine : MySQL 8.0+ (InnoDB for ACID & SELECT ... FOR UPDATE locking)
-- Deliverable   : File SQL (DDL + Initial Seed for Budi, Annisa, Admin, Partner)
--
-- Demo Credentials (local/development only — bcrypt cost 12):
--   ADMIN    : admin@xyzmultifinance.co.id          / Admin@123456
--   PARTNER  : partner.dealer@xyzmultifinance.co.id / Partner@123456
--   CUSTOMER : budi@example.com                     / Budi@123456    (NIK: 3171011405920001)
--   CUSTOMER : annisa@example.com                   / Annisa@123456  (NIK: 3273026211940002)
--
-- Note: nik_encrypted (AES-256-GCM) and nik_hash (HMAC-SHA256) below are
-- generated using the default development keys in .env.example.
-- =============================================================================

CREATE DATABASE IF NOT EXISTS multifinance
    CHARACTER SET utf8mb4
    COLLATE utf8mb4_unicode_ci;

USE multifinance;

-- -----------------------------------------------------------------------------
-- 1. Table: users
-- -----------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS users (
    id            BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    email         VARCHAR(255)    NOT NULL,
    password_hash VARCHAR(255)    NOT NULL,
    role          ENUM('CUSTOMER', 'PARTNER', 'ADMIN') NOT NULL DEFAULT 'CUSTOMER',
    created_at    TIMESTAMP       NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at    TIMESTAMP       NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    PRIMARY KEY (id),
    UNIQUE KEY uq_users_email (email)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- -----------------------------------------------------------------------------
-- 2. Table: customers
-- -----------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS customers (
    id               BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    user_id          BIGINT UNSIGNED NOT NULL,
    nik_encrypted    VARCHAR(255)    NOT NULL COMMENT 'AES-256-GCM ciphertext (base64)',
    nik_hash         CHAR(64)        NOT NULL COMMENT 'HMAC-SHA256 deterministic blind index for uniqueness check',
    full_name        VARCHAR(255)    NOT NULL,
    legal_name       VARCHAR(255)    NOT NULL,
    birth_place      VARCHAR(150)    NOT NULL,
    birth_date       DATE            NOT NULL,
    salary           DECIMAL(15,2)   NOT NULL,
    ktp_photo_url    VARCHAR(512)    NULL,
    selfie_photo_url VARCHAR(512)    NULL,
    total_used_limit DECIMAL(15,2)   NOT NULL DEFAULT 0.00 COMMENT 'Cumulative OTR used across all tenors (single-row lock target)',
    created_at       TIMESTAMP       NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at       TIMESTAMP       NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    PRIMARY KEY (id),
    UNIQUE KEY uq_customers_user_id (user_id),
    UNIQUE KEY uq_customers_nik_hash (nik_hash),
    CONSTRAINT fk_customers_user_id
        FOREIGN KEY (user_id) REFERENCES users (id)
        ON DELETE RESTRICT ON UPDATE CASCADE,
    CONSTRAINT chk_customers_salary_non_negative CHECK (salary >= 0.00),
    CONSTRAINT chk_customers_used_limit_non_negative CHECK (total_used_limit >= 0.00)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- -----------------------------------------------------------------------------
-- 3. Table: customer_limits
--    Business Rule:
--      available_limit(tenor) = MAX(0, limit_amount(tenor) - customers.total_used_limit)
-- -----------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS customer_limits (
    id           BIGINT UNSIGNED  NOT NULL AUTO_INCREMENT,
    customer_id  BIGINT UNSIGNED  NOT NULL,
    tenor_months TINYINT UNSIGNED NOT NULL COMMENT 'Allowed tenors: 1, 2, 3, 6 months',
    limit_amount DECIMAL(15,2)    NOT NULL COMMENT 'Base credit ceiling for this tenor',
    created_at   TIMESTAMP        NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at   TIMESTAMP        NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    PRIMARY KEY (id),
    UNIQUE KEY uq_customer_tenor (customer_id, tenor_months),
    CONSTRAINT fk_customer_limits_customer_id
        FOREIGN KEY (customer_id) REFERENCES customers (id)
        ON DELETE CASCADE ON UPDATE CASCADE,
    CONSTRAINT chk_customer_limits_tenor CHECK (tenor_months IN (1, 2, 3, 6)),
    CONSTRAINT chk_customer_limits_amount_non_negative CHECK (limit_amount >= 0.00)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- -----------------------------------------------------------------------------
-- 4. Table: transactions
--    Business Rule:
--      Only OTR is validated against available limit and added to total_used_limit.
--      admin_fee, interest_amount, and installment_amount are recorded verbatim.
-- -----------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS transactions (
    id                 BIGINT UNSIGNED  NOT NULL AUTO_INCREMENT,
    contract_number    VARCHAR(64)      NOT NULL,
    idempotency_key    VARCHAR(128)     NOT NULL,
    customer_id        BIGINT UNSIGNED  NOT NULL,
    created_by_user_id BIGINT UNSIGNED  NOT NULL COMMENT 'Audit trail of CUSTOMER, PARTNER, or ADMIN actor',
    tenor_months       TINYINT UNSIGNED NOT NULL,
    channel            ENUM('WEB', 'ECOMMERCE', 'DEALER') NOT NULL,
    otr                DECIMAL(15,2)    NOT NULL COMMENT 'On The Road price (only component deducted from credit limit)',
    admin_fee          DECIMAL(15,2)    NOT NULL,
    installment_amount DECIMAL(15,2)    NOT NULL,
    interest_amount    DECIMAL(15,2)    NOT NULL,
    asset_name         VARCHAR(255)     NOT NULL,
    created_at         TIMESTAMP        NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (id),
    UNIQUE KEY uq_transactions_contract_number (contract_number),
    UNIQUE KEY uq_transactions_idempotency_key (idempotency_key),
    KEY idx_transactions_customer_created (customer_id, created_at DESC),
    KEY idx_transactions_created_by_user_id (created_by_user_id),
    CONSTRAINT fk_transactions_customer_id
        FOREIGN KEY (customer_id) REFERENCES customers (id)
        ON DELETE RESTRICT ON UPDATE CASCADE,
    CONSTRAINT fk_transactions_created_by_user_id
        FOREIGN KEY (created_by_user_id) REFERENCES users (id)
        ON DELETE RESTRICT ON UPDATE CASCADE,
    CONSTRAINT chk_transactions_tenor CHECK (tenor_months IN (1, 2, 3, 6)),
    CONSTRAINT chk_transactions_otr_positive CHECK (otr > 0.00),
    CONSTRAINT chk_transactions_admin_fee_non_negative CHECK (admin_fee >= 0.00),
    CONSTRAINT chk_transactions_installment_positive CHECK (installment_amount > 0.00),
    CONSTRAINT chk_transactions_interest_non_negative CHECK (interest_amount >= 0.00)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- -----------------------------------------------------------------------------
-- 5. Table: installment_payments
--    Business Rules:
--      - Installments must be paid sequentially (1 .. transactions.tenor_months).
--      - Each payment atomically restores customers.total_used_limit by principal_paid.
--      - Cumulative principal_paid across a contract must equal transactions.otr on settlement.
-- -----------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS installment_payments (
    id                 BIGINT UNSIGNED  NOT NULL AUTO_INCREMENT,
    transaction_id     BIGINT UNSIGNED  NOT NULL,
    created_by_user_id BIGINT UNSIGNED  NOT NULL COMMENT 'Audit trail of CUSTOMER, PARTNER, or ADMIN actor',
    idempotency_key    VARCHAR(128)     NOT NULL,
    installment_number TINYINT UNSIGNED NOT NULL COMMENT 'Sequential installment index (1..tenor_months)',
    principal_paid     DECIMAL(15,2)    NOT NULL COMMENT 'Principal portion restored atomically to customers.total_used_limit',
    interest_paid      DECIMAL(15,2)    NOT NULL,
    paid_at            TIMESTAMP        NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (id),
    UNIQUE KEY uq_installment_idempotency_key (idempotency_key),
    UNIQUE KEY uq_installment_tx_number (transaction_id, installment_number),
    KEY idx_installment_created_by_user_id (created_by_user_id),
    CONSTRAINT fk_installment_transaction_id
        FOREIGN KEY (transaction_id) REFERENCES transactions (id)
        ON DELETE RESTRICT ON UPDATE CASCADE,
    CONSTRAINT fk_installment_created_by_user_id
        FOREIGN KEY (created_by_user_id) REFERENCES users (id)
        ON DELETE RESTRICT ON UPDATE CASCADE,
    CONSTRAINT chk_installment_number_range CHECK (installment_number BETWEEN 1 AND 6),
    CONSTRAINT chk_installment_principal_positive CHECK (principal_paid > 0.00),
    CONSTRAINT chk_installment_interest_non_negative CHECK (interest_paid >= 0.00)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- -----------------------------------------------------------------------------
-- 6. Seed Data (Idempotent)
-- -----------------------------------------------------------------------------
INSERT IGNORE INTO users (id, email, password_hash, role) VALUES
    (1, 'admin@xyzmultifinance.co.id',          '$2a$12$kwjHDV1C5P3lxbcl0ncOp.TzXa9YsI4BWRmRIKv0VeEKZqq.fe7Jq', 'ADMIN'),
    (2, 'partner.dealer@xyzmultifinance.co.id', '$2a$12$5m0SZBT2/0FkqB3wtXnyNOa9BPNTXckDjhN2PW0Kriw0JNruYuAc.', 'PARTNER'),
    (3, 'budi@example.com',                     '$2a$12$UpaNpP2uKv/mf4ZYhCrHPOjG2bDFc3uFKicQRyywX0Se9tj6eYLkO', 'CUSTOMER'),
    (4, 'annisa@example.com',                   '$2a$12$5hSt0SQ0mQ4MDPv8g1pAAe9541XafsKvyTAjJVkQZZ2gDUaGqJxR.', 'CUSTOMER');

INSERT IGNORE INTO customers (
    id, user_id, nik_encrypted, nik_hash,
    full_name, legal_name, birth_place, birth_date,
    salary, ktp_photo_url, selfie_photo_url, total_used_limit
) VALUES
    (
        1, 3,
        'GIJUsiBV7rrw+Xb0YJX8rMaJkG0X9jkOJXsqLiF+O6P4m5Zx6FW6HVKV6r0=',
        'afe918c393b3b7b8623cdb516253305060eef808e82f9556fd8f5df215933308',
        'Budi', 'BUDI SANTOSO', 'Jakarta', '1992-05-14',
        8000000.00, '/storage/uploads/ktp/budi-ktp.jpg', '/storage/uploads/selfie/budi-selfie.jpg', 0.00
    ),
    (
        2, 4,
        'QUZqm4+JDUXRQBQocwPdmeeqviYrogNzNLa5sn7poUmm6Lrhdy2K7dTzqH4=',
        'b8acd4d684fa546a255f9e6513c5c389d4815cc8f066f787a84d51b20b274aeb',
        'Annisa', 'ANNISA PUTRI', 'Bandung', '1994-11-22',
        15000000.00, '/storage/uploads/ktp/annisa-ktp.jpg', '/storage/uploads/selfie/annisa-selfie.jpg', 0.00
    );

-- Study Case Limit Table:
--   Budi   : Tenor 1 = 100.000,   Tenor 2 = 200.000,   Tenor 3 = 500.000,   Tenor 6 = 700.000
--   Annisa : Tenor 1 = 1.000.000, Tenor 2 = 1.200.000, Tenor 3 = 1.500.000, Tenor 6 = 2.000.000
INSERT IGNORE INTO customer_limits (customer_id, tenor_months, limit_amount) VALUES
    (1, 1,  100000.00),
    (1, 2,  200000.00),
    (1, 3,  500000.00),
    (1, 6,  700000.00),
    (2, 1, 1000000.00),
    (2, 2, 1200000.00),
    (2, 3, 1500000.00),
    (2, 6, 2000000.00);
