package mysql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"github.com/hiuncy/multifinance-service/internal/domain"
)

var _ domain.CustomerRepository = (*CustomerRepository)(nil)

const customerSelectCols = `
	id, user_id, nik_encrypted, nik_hash,
	full_name, legal_name, birth_place, birth_date,
	salary, ktp_photo_url, selfie_photo_url, total_used_limit,
	created_at, updated_at
`

// CustomerRepository implements domain.CustomerRepository using parameterized sqlx queries.
type CustomerRepository struct {
	db *sqlx.DB
}

// NewCustomerRepository constructs a MySQL CustomerRepository.
func NewCustomerRepository(db *sqlx.DB) *CustomerRepository {
	return &CustomerRepository{db: db}
}

// Create inserts a new customer row and populates customer.ID.
func (r *CustomerRepository) Create(ctx context.Context, customer *domain.Customer) error {
	const query = `
		INSERT INTO customers (
			user_id, nik_encrypted, nik_hash,
			full_name, legal_name, birth_place, birth_date,
			salary, ktp_photo_url, selfie_photo_url, total_used_limit
		)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`
	q := ExtractQuerier(ctx, r.db)
	res, err := q.ExecContext(
		ctx,
		query,
		customer.UserID,
		customer.NIKEncrypted,
		customer.NIKHash,
		customer.FullName,
		customer.LegalName,
		customer.BirthPlace,
		customer.BirthDate,
		customer.Salary,
		customer.KTPPhotoURL,
		customer.SelfiePhotoURL,
		customer.TotalUsedLimit,
	)
	if err != nil {
		if isDuplicateEntryError(err) {
			return domain.ErrConflict
		}
		return fmt.Errorf("insert customer: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return fmt.Errorf("fetch inserted customer id: %w", err)
	}
	customer.ID = uint64(id)
	return nil
}

// GetByID retrieves a customer by primary key.
func (r *CustomerRepository) GetByID(ctx context.Context, id uint64) (*domain.Customer, error) {
	const query = `SELECT ` + customerSelectCols + ` FROM customers WHERE id = ? LIMIT 1`
	return r.getOne(ctx, query, id)
}

// GetByUserID retrieves a customer by linked user_id.
func (r *CustomerRepository) GetByUserID(ctx context.Context, userID uint64) (*domain.Customer, error) {
	const query = `SELECT ` + customerSelectCols + ` FROM customers WHERE user_id = ? LIMIT 1`
	return r.getOne(ctx, query, userID)
}

// GetByNIKHash retrieves a customer by deterministic HMAC-SHA256 NIK blind index.
func (r *CustomerRepository) GetByNIKHash(ctx context.Context, nikHash string) (*domain.Customer, error) {
	const query = `SELECT ` + customerSelectCols + ` FROM customers WHERE nik_hash = ? LIMIT 1`
	return r.getOne(ctx, query, nikHash)
}

// GetByIDForUpdate acquires an exclusive row-level InnoDB lock on the customer row
// inside an active database transaction to serialize concurrent credit transactions without deadlocks.
func (r *CustomerRepository) GetByIDForUpdate(ctx context.Context, id uint64) (*domain.Customer, error) {
	const query = `SELECT ` + customerSelectCols + ` FROM customers WHERE id = ? LIMIT 1 FOR UPDATE`
	return r.getOne(ctx, query, id)
}

// UpdateProfile updates editable profile fields of an existing customer.
func (r *CustomerRepository) UpdateProfile(ctx context.Context, customer *domain.Customer) error {
	const query = `
		UPDATE customers
		SET full_name = ?,
		    legal_name = ?,
		    birth_place = ?,
		    birth_date = ?,
		    salary = ?,
		    ktp_photo_url = ?,
		    selfie_photo_url = ?
		WHERE id = ?
	`
	q := ExtractQuerier(ctx, r.db)
	res, err := q.ExecContext(
		ctx,
		query,
		customer.FullName,
		customer.LegalName,
		customer.BirthPlace,
		customer.BirthDate,
		customer.Salary,
		customer.KTPPhotoURL,
		customer.SelfiePhotoURL,
		customer.ID,
	)
	if err != nil {
		return fmt.Errorf("update customer profile: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("check updated customer rows: %w", err)
	}
	if affected == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// UpdateDocumentURL updates either ktp_photo_url or selfie_photo_url using static SQL queries (OWASP A03).
func (r *CustomerRepository) UpdateDocumentURL(ctx context.Context, customerID uint64, docType domain.DocumentType, url string) error {
	var query string
	switch docType {
	case domain.DocumentTypeKTP:
		query = `UPDATE customers SET ktp_photo_url = ? WHERE id = ?`
	case domain.DocumentTypeSelfie:
		query = `UPDATE customers SET selfie_photo_url = ? WHERE id = ?`
	default:
		return domain.NewValidationError("type", "must be ktp or selfie")
	}

	q := ExtractQuerier(ctx, r.db)
	res, err := q.ExecContext(ctx, query, url, customerID)
	if err != nil {
		return fmt.Errorf("update customer document url: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("check updated document rows: %w", err)
	}
	if affected == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// AddUsedLimit atomically increments total_used_limit by OTR delta inside the caller's transaction.
func (r *CustomerRepository) AddUsedLimit(ctx context.Context, customerID uint64, delta decimal.Decimal) error {
	const query = `
		UPDATE customers
		SET total_used_limit = total_used_limit + ?
		WHERE id = ?
	`
	q := ExtractQuerier(ctx, r.db)
	res, err := q.ExecContext(ctx, query, delta, customerID)
	if err != nil {
		return fmt.Errorf("add customer used limit: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("check updated used limit rows: %w", err)
	}
	if affected == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// RestoreUsedLimit atomically reduces total_used_limit by principal_paid (clamped at 0.00)
// inside the caller's transaction while holding the customer row lock.
func (r *CustomerRepository) RestoreUsedLimit(ctx context.Context, customerID uint64, amount decimal.Decimal) error {
	const query = `
		UPDATE customers
		SET total_used_limit = GREATEST(0.00, total_used_limit - ?)
		WHERE id = ?
	`
	q := ExtractQuerier(ctx, r.db)
	res, err := q.ExecContext(ctx, query, amount, customerID)
	if err != nil {
		return fmt.Errorf("restore customer used limit: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("check restored used limit rows: %w", err)
	}
	if affected == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *CustomerRepository) getOne(ctx context.Context, query string, arg any) (*domain.Customer, error) {
	q := ExtractQuerier(ctx, r.db)
	var customer domain.Customer
	if err := q.GetContext(ctx, &customer, query, arg); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, fmt.Errorf("query customer: %w", err)
	}
	return &customer, nil
}
