-- Migration: 000002_create_installment_payments (UP)
-- Target Engine: MySQL 8.0+ (InnoDB for ACID installment recording & atomic limit restoration)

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
