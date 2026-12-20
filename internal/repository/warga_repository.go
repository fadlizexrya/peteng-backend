package repository

import (
	"context"
	"errors"
	"time"

	"peteng-backend/internal/domain"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrNotFound dipakai usecase untuk membedakan "tidak ada baris" dari error DB.
var ErrNotFound = errors.New("data tidak ditemukan")

type WargaRepository struct {
	db *pgxpool.Pool
}

func NewWargaRepository(db *pgxpool.Pool) *WargaRepository {
	return &WargaRepository{db: db}
}

// EnsureAuthSchema menambahkan kolom yang dibutuhkan fitur verifikasi email dan
// login Google. Aman dijalankan berulang kali (IF NOT EXISTS).
//
// Baris lama diberi email_verified = TRUE supaya akun yang sudah ada tidak
// tiba-tiba terkunci, lalu default kolom diubah menjadi FALSE untuk akun baru.
func (r *WargaRepository) EnsureAuthSchema(ctx context.Context) error {
	statements := []string{
		`ALTER TABLE public.warga ADD COLUMN IF NOT EXISTS email_verified boolean NOT NULL DEFAULT true`,
		`ALTER TABLE public.warga ALTER COLUMN email_verified SET DEFAULT false`,
		`ALTER TABLE public.warga ADD COLUMN IF NOT EXISTS google_id text`,
		`ALTER TABLE public.warga ADD COLUMN IF NOT EXISTS auth_provider text NOT NULL DEFAULT 'local'`,
		`ALTER TABLE public.warga ADD COLUMN IF NOT EXISTS password_set boolean NOT NULL DEFAULT true`,
		`ALTER TABLE public.warga ADD COLUMN IF NOT EXISTS verification_token text`,
		`ALTER TABLE public.warga ADD COLUMN IF NOT EXISTS verification_expires_at timestamptz`,
		`ALTER TABLE public.warga ADD COLUMN IF NOT EXISTS verification_attempts integer NOT NULL DEFAULT 0`,
		`CREATE TABLE IF NOT EXISTS public.warga_pending (
			id_pending bigserial PRIMARY KEY,
			nama text NOT NULL DEFAULT '',
			email text NOT NULL,
			password_email text NOT NULL,
			nomor_telepon text NOT NULL DEFAULT '',
			google_id text,
			auth_provider text NOT NULL DEFAULT 'local',
			password_set boolean NOT NULL DEFAULT true,
			verification_token text,
			verification_expires_at timestamptz,
			verification_attempts integer NOT NULL DEFAULT 0,
			created_at timestamptz NOT NULL DEFAULT now()
		)`,
	}

	for _, statement := range statements {
		if _, err := r.db.Exec(ctx, statement); err != nil {
			return err
		}
	}

	// Index unik untuk google_id. Kalau gagal (mis. ada data dobel), jangan
	// hentikan aplikasi; cukup dilaporkan oleh pemanggil.
	if _, err := r.db.Exec(
		ctx,
		`CREATE UNIQUE INDEX IF NOT EXISTS warga_google_id_unique
		 ON public.warga (google_id) WHERE google_id IS NOT NULL`,
	); err != nil {
		return err
	}

	pendingIndexes := []string{
		`CREATE UNIQUE INDEX IF NOT EXISTS warga_pending_email_unique
		 ON public.warga_pending (lower(email))`,
		`CREATE UNIQUE INDEX IF NOT EXISTS warga_pending_google_id_unique
		 ON public.warga_pending (google_id) WHERE google_id IS NOT NULL`,
	}

	for _, statement := range pendingIndexes {
		if _, err := r.db.Exec(ctx, statement); err != nil {
			return err
		}
	}

	return nil
}

func (r *WargaRepository) CreateWarga(ctx context.Context, warga *domain.Warga) error {
	query := `
		INSERT INTO warga (
			nama,
			email,
			password_email,
			nomor_telepon,
			email_verified,
			google_id,
			auth_provider,
			password_set,
			verification_token,
			verification_expires_at,
			verification_attempts
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, 0)
		RETURNING id_warga, created_at
	`

	return r.db.QueryRow(
		ctx,
		query,
		warga.Nama,
		warga.Email,
		warga.PasswordEmail,
		warga.NomorTelepon,
		warga.EmailVerified,
		warga.GoogleID,
		warga.AuthProvider,
		warga.PasswordSet,
		nullableString(warga.VerificationToken),
		warga.VerificationExpiresAt,
	).Scan(&warga.IDWarga, &warga.CreatedAt)
}

const pendingWargaColumns = `
	id_pending,
	nama,
	email,
	password_email,
	nomor_telepon,
	google_id,
	auth_provider,
	password_set,
	COALESCE(verification_token, ''),
	verification_expires_at,
	COALESCE(verification_attempts, 0),
	created_at
`

func (r *WargaRepository) CreatePendingWarga(ctx context.Context, warga *domain.PendingWarga) error {
	query := `
		INSERT INTO warga_pending (
			nama,
			email,
			password_email,
			nomor_telepon,
			google_id,
			auth_provider,
			password_set,
			verification_token,
			verification_expires_at,
			verification_attempts
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, 0)
		RETURNING id_pending, created_at
	`

	return r.db.QueryRow(
		ctx,
		query,
		warga.Nama,
		warga.Email,
		warga.PasswordEmail,
		warga.NomorTelepon,
		warga.GoogleID,
		warga.AuthProvider,
		warga.PasswordSet,
		nullableString(warga.VerificationToken),
		warga.VerificationExpiresAt,
	).Scan(&warga.IDPending, &warga.CreatedAt)
}

func (r *WargaRepository) UpdatePendingWarga(ctx context.Context, warga *domain.PendingWarga) error {
	_, err := r.db.Exec(
		ctx,
		`UPDATE warga_pending
		 SET nama = $2,
		     password_email = $3,
		     nomor_telepon = $4,
		     google_id = $5,
		     auth_provider = $6,
		     password_set = $7,
		     verification_token = $8,
		     verification_expires_at = $9,
		     verification_attempts = 0
		 WHERE lower(email) = lower($1)`,
		warga.Email,
		warga.Nama,
		warga.PasswordEmail,
		warga.NomorTelepon,
		warga.GoogleID,
		warga.AuthProvider,
		warga.PasswordSet,
		nullableString(warga.VerificationToken),
		warga.VerificationExpiresAt,
	)
	return err
}

func (r *WargaRepository) GetPendingByEmail(ctx context.Context, email string) (*domain.PendingWarga, error) {
	query := `SELECT ` + pendingWargaColumns + `
		FROM warga_pending
		WHERE lower(email) = lower($1)
		LIMIT 1
	`

	return scanPendingWarga(r.db.QueryRow(ctx, query, email))
}

func (r *WargaRepository) SetPendingVerification(
	ctx context.Context,
	email string,
	tokenHash string,
	expiresAt time.Time,
) error {
	_, err := r.db.Exec(
		ctx,
		`UPDATE warga_pending
		 SET verification_token = $2,
		     verification_expires_at = $3,
		     verification_attempts = 0
		 WHERE lower(email) = lower($1)`,
		email,
		tokenHash,
		expiresAt,
	)
	return err
}

func (r *WargaRepository) IncrementPendingVerificationAttempts(
	ctx context.Context,
	email string,
) (int, error) {
	var attempts int

	err := r.db.QueryRow(
		ctx,
		`UPDATE warga_pending
		 SET verification_attempts = COALESCE(verification_attempts, 0) + 1
		 WHERE lower(email) = lower($1)
		 RETURNING verification_attempts`,
		email,
	).Scan(&attempts)

	return attempts, err
}

func (r *WargaRepository) ClearPendingVerification(ctx context.Context, email string) error {
	_, err := r.db.Exec(
		ctx,
		`UPDATE warga_pending
		 SET verification_token = NULL,
		     verification_expires_at = NULL
		 WHERE lower(email) = lower($1)`,
		email,
	)
	return err
}

// ActivatePendingWarga memindahkan data pendaftaran yang sudah terverifikasi
// OTP ke tabel warga dalam satu transaksi, lalu menghapus baris pending.
func (r *WargaRepository) ActivatePendingWarga(ctx context.Context, email string) (*domain.Warga, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	pending, err := scanPendingWarga(
		tx.QueryRow(
			ctx,
			`SELECT `+pendingWargaColumns+`
			 FROM warga_pending
			 WHERE lower(email) = lower($1)
			 FOR UPDATE`,
			email,
		),
	)
	if err != nil {
		return nil, err
	}

	warga := &domain.Warga{
		Nama:          pending.Nama,
		Email:         pending.Email,
		PasswordEmail: pending.PasswordEmail,
		NomorTelepon:  pending.NomorTelepon,
		EmailVerified: true,
		GoogleID:      pending.GoogleID,
		AuthProvider:  pending.AuthProvider,
		PasswordSet:   pending.PasswordSet,
	}

	err = tx.QueryRow(
		ctx,
		`INSERT INTO warga (
			nama,
			email,
			password_email,
			nomor_telepon,
			email_verified,
			google_id,
			auth_provider,
			password_set,
			verification_token,
			verification_expires_at,
			verification_attempts
		)
		VALUES ($1, $2, $3, $4, true, $5, $6, $7, NULL, NULL, 0)
		RETURNING id_warga, created_at`,
		warga.Nama,
		warga.Email,
		warga.PasswordEmail,
		warga.NomorTelepon,
		warga.GoogleID,
		warga.AuthProvider,
		warga.PasswordSet,
	).Scan(&warga.IDWarga, &warga.CreatedAt)
	if err != nil {
		return nil, err
	}

	if _, err := tx.Exec(
		ctx,
		`DELETE FROM warga_pending WHERE lower(email) = lower($1)`,
		email,
	); err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	return warga, nil
}

func (r *WargaRepository) GetPelaporByID(ctx context.Context, idWarga int) (*domain.PelaporProfil, error) {
	query := `
		SELECT
			id_warga,
			COALESCE(nama, ''),
			COALESCE(email, ''),
			COALESCE(nomor_telepon, ''),
			created_at
		FROM warga
		WHERE id_warga = $1
		LIMIT 1
	`

	var pelapor domain.PelaporProfil
	err := r.db.QueryRow(ctx, query, idWarga).Scan(
		&pelapor.IDWarga,
		&pelapor.Nama,
		&pelapor.Email,
		&pelapor.NomorTelepon,
		&pelapor.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &pelapor, nil
}

// GetPelaporRingkasMapByIDs mengambil ringkasan profil warga (tanpa email/telepon)
// untuk daftar laporan Dishub berdasarkan kumpulan id_warga.
func (r *WargaRepository) GetPelaporRingkasMapByIDs(ctx context.Context, ids []int) (map[int]domain.PelaporRingkas, error) {
	result := make(map[int]domain.PelaporRingkas)
	if len(ids) == 0 {
		return result, nil
	}

	rows, err := r.db.Query(ctx, `
		SELECT
			id_warga,
			COALESCE(nama, '')
		FROM warga
		WHERE id_warga = ANY($1)
	`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var item domain.PelaporRingkas
		if err := rows.Scan(&item.IDWarga, &item.Nama); err != nil {
			return nil, err
		}
		result[item.IDWarga] = item
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}

func (r *WargaRepository) GetByEmail(ctx context.Context, email string) (*domain.Warga, error) {
	query := `
		SELECT
			id_warga,
			nama,
			email,
			password_email,
			nomor_telepon,
			email_verified,
			google_id,
			auth_provider,
			password_set,
			COALESCE(verification_token, ''),
			verification_expires_at,
			COALESCE(verification_attempts, 0),
			created_at
		FROM warga
		WHERE lower(email) = lower($1)
		LIMIT 1
	`

	return scanWarga(r.db.QueryRow(ctx, query, email))
}

func (r *WargaRepository) GetByID(ctx context.Context, idWarga int) (*domain.Warga, error) {
	query := `
		SELECT
			id_warga,
			nama,
			email,
			password_email,
			nomor_telepon,
			email_verified,
			google_id,
			auth_provider,
			password_set,
			COALESCE(verification_token, ''),
			verification_expires_at,
			COALESCE(verification_attempts, 0),
			created_at
		FROM warga
		WHERE id_warga = $1
		LIMIT 1
	`

	return scanWarga(r.db.QueryRow(ctx, query, idWarga))
}

func (r *WargaRepository) GetByGoogleID(ctx context.Context, googleID string) (*domain.Warga, error) {
	query := `
		SELECT
			id_warga,
			nama,
			email,
			password_email,
			nomor_telepon,
			email_verified,
			google_id,
			auth_provider,
			password_set,
			COALESCE(verification_token, ''),
			verification_expires_at,
			COALESCE(verification_attempts, 0),
			created_at
		FROM warga
		WHERE google_id = $1
		LIMIT 1
	`

	return scanWarga(r.db.QueryRow(ctx, query, googleID))
}

func (r *WargaRepository) SetVerification(
	ctx context.Context,
	email string,
	tokenHash string,
	expiresAt time.Time,
) error {
	_, err := r.db.Exec(
		ctx,
		`UPDATE warga
		 SET verification_token = $2,
		     verification_expires_at = $3,
		     verification_attempts = 0
		 WHERE lower(email) = lower($1)`,
		email,
		tokenHash,
		expiresAt,
	)

	return err
}

func (r *WargaRepository) IncrementVerificationAttempts(
	ctx context.Context,
	email string,
) (int, error) {
	var attempts int

	err := r.db.QueryRow(
		ctx,
		`UPDATE warga
		 SET verification_attempts = COALESCE(verification_attempts, 0) + 1
		 WHERE lower(email) = lower($1)
		 RETURNING verification_attempts`,
		email,
	).Scan(&attempts)

	return attempts, err
}

func (r *WargaRepository) ClearVerification(ctx context.Context, email string) error {
	_, err := r.db.Exec(
		ctx,
		`UPDATE warga
		 SET verification_token = NULL,
		     verification_expires_at = NULL
		 WHERE lower(email) = lower($1)`,
		email,
	)

	return err
}

func (r *WargaRepository) MarkEmailVerified(ctx context.Context, email string) error {
	_, err := r.db.Exec(
		ctx,
		`UPDATE warga
		 SET email_verified = true,
		     verification_token = NULL,
		     verification_expires_at = NULL,
		     verification_attempts = 0
		 WHERE lower(email) = lower($1)`,
		email,
	)

	return err
}

func (r *WargaRepository) UpdateGoogleID(ctx context.Context, idWarga int, googleID string) error {
	_, err := r.db.Exec(
		ctx,
		`UPDATE warga SET google_id = $2 WHERE id_warga = $1`,
		idWarga,
		googleID,
	)

	return err
}

func (r *WargaRepository) UpdatePassword(ctx context.Context, idWarga int, passwordHash string) error {
	_, err := r.db.Exec(
		ctx,
		`UPDATE warga SET password_email = $2, password_set = true WHERE id_warga = $1`,
		idWarga,
		passwordHash,
	)

	return err
}

func scanWarga(row pgx.Row) (*domain.Warga, error) {
	var warga domain.Warga

	err := row.Scan(
		&warga.IDWarga,
		&warga.Nama,
		&warga.Email,
		&warga.PasswordEmail,
		&warga.NomorTelepon,
		&warga.EmailVerified,
		&warga.GoogleID,
		&warga.AuthProvider,
		&warga.PasswordSet,
		&warga.VerificationToken,
		&warga.VerificationExpiresAt,
		&warga.VerificationAttempts,
		&warga.CreatedAt,
	)

	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}

	if err != nil {
		return nil, err
	}

	return &warga, nil
}

func scanPendingWarga(row pgx.Row) (*domain.PendingWarga, error) {
	var warga domain.PendingWarga

	err := row.Scan(
		&warga.IDPending,
		&warga.Nama,
		&warga.Email,
		&warga.PasswordEmail,
		&warga.NomorTelepon,
		&warga.GoogleID,
		&warga.AuthProvider,
		&warga.PasswordSet,
		&warga.VerificationToken,
		&warga.VerificationExpiresAt,
		&warga.VerificationAttempts,
		&warga.CreatedAt,
	)

	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}

	if err != nil {
		return nil, err
	}

	return &warga, nil
}

func nullableString(value string) interface{} {
	if value == "" {
		return nil
	}

	return value
}
