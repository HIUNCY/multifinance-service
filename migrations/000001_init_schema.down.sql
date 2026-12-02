-- Migration: 000001_init_schema (DOWN)
-- Drop tables in reverse foreign-key dependency order.

DROP TABLE IF EXISTS transactions;
DROP TABLE IF EXISTS customer_limits;
DROP TABLE IF EXISTS customers;
DROP TABLE IF EXISTS users;
