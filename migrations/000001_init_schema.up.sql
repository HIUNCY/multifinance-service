-- Migration: 000001_init_schema (UP)
-- Target Engine: MySQL 8.0+ (InnoDB for ACID transactions & row-level SELECT ... FOR UPDATE locking)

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
