package mysql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	mysqldriver "github.com/go-sql-driver/mysql"
	"github.com/jmoiron/sqlx"

	"github.com/hiuncy/multifinance-service/internal/domain"
)

const mysqlErrDuplicateEntry = 1062

var _ domain.UserRepository = (*UserRepository)(nil)

// UserRepository implements domain.UserRepository using parameterized sqlx queries.
type UserRepository struct {
	db *sqlx.DB
}

// NewUserRepository constructs a MySQL UserRepository.
func NewUserRepository(db *sqlx.DB) *UserRepository {
	return &UserRepository{db: db}
}

// Create inserts a new user account and populates user.ID.
func (r *UserRepository) Create(ctx context.Context, user *domain.User) error {
	const query = `
		INSERT INTO users (email, password_hash, role)
		VALUES (?, ?, ?)
	`
	q := ExtractQuerier(ctx, r.db)
	res, err := q.ExecContext(ctx, query, user.Email, user.PasswordHash, user.Role)
	if err != nil {
		if isDuplicateEntryError(err) {
			return domain.ErrConflict
		}
		return fmt.Errorf("insert user: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return fmt.Errorf("fetch inserted user id: %w", err)
	}
	user.ID = uint64(id)
	return nil
}

// GetByEmail retrieves a user by exact normalized email.
func (r *UserRepository) GetByEmail(ctx context.Context, email string) (*domain.User, error) {
	const query = `
		SELECT id, email, password_hash, role, created_at, updated_at
		FROM users
		WHERE email = ?
		LIMIT 1
	`
	q := ExtractQuerier(ctx, r.db)
	var user domain.User
	if err := q.GetContext(ctx, &user, query, email); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, fmt.Errorf("get user by email: %w", err)
	}
	return &user, nil
}

// GetByID retrieves a user by primary key.
func (r *UserRepository) GetByID(ctx context.Context, id uint64) (*domain.User, error) {
	const query = `
		SELECT id, email, password_hash, role, created_at, updated_at
		FROM users
		WHERE id = ?
		LIMIT 1
	`
	q := ExtractQuerier(ctx, r.db)
	var user domain.User
	if err := q.GetContext(ctx, &user, query, id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, fmt.Errorf("get user by id: %w", err)
	}
	return &user, nil
}

// CreateCustomerProfile inserts the customer profile linked to a newly registered user.
func (r *UserRepository) CreateCustomerProfile(ctx context.Context, profile *domain.CustomerRegistration) (uint64, error) {
	const query = `
		INSERT INTO customers (
			user_id, nik_encrypted, nik_hash,
			full_name, legal_name, birth_place, birth_date,
			salary, ktp_photo_url, selfie_photo_url, total_used_limit
		)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0.00)
	`
	q := ExtractQuerier(ctx, r.db)
	res, err := q.ExecContext(
		ctx,
		query,
		profile.UserID,
		profile.NIKEncrypted,
		profile.NIKHash,
		profile.FullName,
		profile.LegalName,
		profile.BirthPlace,
		profile.BirthDate,
		profile.Salary,
		profile.KTPPhotoURL,
		profile.SelfiePhotoURL,
	)
	if err != nil {
		if isDuplicateEntryError(err) {
			return 0, domain.ErrConflict
		}
		return 0, fmt.Errorf("insert customer profile: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("fetch inserted customer id: %w", err)
	}
	return uint64(id), nil
}

// GetCustomerIDByUserID looks up the customer primary key for a CUSTOMER user.
func (r *UserRepository) GetCustomerIDByUserID(ctx context.Context, userID uint64) (uint64, error) {
	const query = `SELECT id FROM customers WHERE user_id = ? LIMIT 1`
	q := ExtractQuerier(ctx, r.db)
	var customerID uint64
	if err := q.GetContext(ctx, &customerID, query, userID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, domain.ErrNotFound
		}
		return 0, fmt.Errorf("get customer id by user id: %w", err)
	}
	return customerID, nil
}

// ExistsCustomerByNIKHash checks whether a customer with the given HMAC blind index already exists.
func (r *UserRepository) ExistsCustomerByNIKHash(ctx context.Context, nikHash string) (bool, error) {
	const query = `SELECT EXISTS(SELECT 1 FROM customers WHERE nik_hash = ?)`
	q := ExtractQuerier(ctx, r.db)
	var exists bool
	if err := q.GetContext(ctx, &exists, query, nikHash); err != nil {
		return false, fmt.Errorf("check customer nik hash existence: %w", err)
	}
	return exists, nil
}

func isDuplicateEntryError(err error) bool {
	var mysqlErr *mysqldriver.MySQLError
	return errors.As(err, &mysqlErr) && mysqlErr.Number == mysqlErrDuplicateEntry
}
