package repository

import (
	"context"
	"errors"
	"log"
	"peteng-backend/internal/entity"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

type DinasPerhubunganRepository interface {
	EnsureSchema(ctx context.Context) error
	Create(ctx context.Context, dinas *entity.DinasPerhubungan) error
	FindByEmail(ctx context.Context, email string) (*entity.DinasPerhubungan, error)
	FindByAuthUserID(ctx context.Context, authUserID string) (*entity.DinasPerhubungan, error)
	FindByID(ctx context.Context, idDinas int) (*entity.DinasPerhubungan, error)
	UpdateProfile(ctx context.Context, idDinas int, nama string, nomorTelepon string) (*entity.DinasPerhubungan, error)
}

type dinasRepository struct {
	db *pgxpool.Pool
}

func NewDinasPerhubunganRepository(db *pgxpool.Pool) DinasPerhubunganRepository {
	return &dinasRepository{db: db}
}

func (r *dinasRepository) EnsureSchema(ctx context.Context) error {
	_, err := r.db.Exec(ctx, `
		ALTER TABLE public.dinas_perhubungan
		ADD COLUMN IF NOT EXISTS nomor_telepon text
	`)
	return err
}

func (r *dinasRepository) Create(ctx context.Context, dinas *entity.DinasPerhubungan) error {
	query := `
		INSERT INTO dinas_perhubungan (nama_dinas_perhubungan, email, password_email)
		VALUES ($1, TRIM(LOWER($2)), NULLIF($3, ''))
		RETURNING id_dinas_perhubungan, COALESCE(auth_user_id::text, ''), COALESCE(nomor_telepon, ''), created_at, updated_at
	`
	return r.db.QueryRow(ctx, query, dinas.NamaDinasPerhubungan, dinas.Email, dinas.PasswordEmail).
		Scan(&dinas.IDDinasPerhubungan, &dinas.AuthUserID, &dinas.NomorTelepon, &dinas.CreatedAt, &dinas.UpdatedAt)
}

func (r *dinasRepository) FindByEmail(ctx context.Context, email string) (*entity.DinasPerhubungan, error) {
	query := `
		SELECT
			id_dinas_perhubungan,
			COALESCE(auth_user_id::text, ''),
			nama_dinas_perhubungan,
			email,
			COALESCE(nomor_telepon, ''),
			COALESCE(password_email, ''),
			created_at,
			updated_at
		FROM dinas_perhubungan
		WHERE LOWER(TRIM(email)) = LOWER(TRIM($1))
	`
	dinas := &entity.DinasPerhubungan{}
	cleanEmail := strings.TrimSpace(email)

	err := r.db.QueryRow(ctx, query, cleanEmail).
		Scan(
			&dinas.IDDinasPerhubungan,
			&dinas.AuthUserID,
			&dinas.NamaDinasPerhubungan,
			&dinas.Email,
			&dinas.NomorTelepon,
			&dinas.PasswordEmail,
			&dinas.CreatedAt,
			&dinas.UpdatedAt,
		)

	if err != nil {
		log.Printf("[DATABASE ERROR] FindByEmail gagal untuk '%s': %v", cleanEmail, err)
		return nil, errors.New("petugas/admin dinas perhubungan tidak ditemukan")
	}

	return dinas, nil
}

func (r *dinasRepository) FindByAuthUserID(ctx context.Context, authUserID string) (*entity.DinasPerhubungan, error) {
	cleanUID := strings.TrimSpace(authUserID)
	if cleanUID == "" {
		return nil, errors.New("auth_user_id kosong")
	}

	query := `
		SELECT
			id_dinas_perhubungan,
			COALESCE(auth_user_id::text, ''),
			nama_dinas_perhubungan,
			email,
			COALESCE(nomor_telepon, ''),
			COALESCE(password_email, ''),
			created_at,
			updated_at
		FROM dinas_perhubungan
		WHERE auth_user_id = $1::uuid
	`
	dinas := &entity.DinasPerhubungan{}

	err := r.db.QueryRow(ctx, query, cleanUID).
		Scan(
			&dinas.IDDinasPerhubungan,
			&dinas.AuthUserID,
			&dinas.NamaDinasPerhubungan,
			&dinas.Email,
			&dinas.NomorTelepon,
			&dinas.PasswordEmail,
			&dinas.CreatedAt,
			&dinas.UpdatedAt,
		)

	if err != nil {
		log.Printf("[DATABASE ERROR] FindByAuthUserID gagal untuk '%s': %v", cleanUID, err)
		return nil, errors.New("petugas/admin dinas perhubungan tidak ditemukan")
	}

	return dinas, nil
}

func (r *dinasRepository) FindByID(ctx context.Context, idDinas int) (*entity.DinasPerhubungan, error) {
	query := `
		SELECT
			id_dinas_perhubungan,
			COALESCE(auth_user_id::text, ''),
			nama_dinas_perhubungan,
			email,
			COALESCE(nomor_telepon, ''),
			COALESCE(password_email, ''),
			created_at,
			updated_at
		FROM dinas_perhubungan
		WHERE id_dinas_perhubungan = $1
	`
	dinas := &entity.DinasPerhubungan{}

	err := r.db.QueryRow(ctx, query, idDinas).
		Scan(
			&dinas.IDDinasPerhubungan,
			&dinas.AuthUserID,
			&dinas.NamaDinasPerhubungan,
			&dinas.Email,
			&dinas.NomorTelepon,
			&dinas.PasswordEmail,
			&dinas.CreatedAt,
			&dinas.UpdatedAt,
		)

	if err != nil {
		log.Printf("[DATABASE ERROR] FindByID gagal untuk '%d': %v", idDinas, err)
		return nil, errors.New("petugas/admin dinas perhubungan tidak ditemukan")
	}

	return dinas, nil
}

func (r *dinasRepository) UpdateProfile(ctx context.Context, idDinas int, nama string, nomorTelepon string) (*entity.DinasPerhubungan, error) {
	query := `
		UPDATE dinas_perhubungan
		SET nama_dinas_perhubungan = $2,
		    nomor_telepon = NULLIF($3, ''),
		    updated_at = NOW()
		WHERE id_dinas_perhubungan = $1
		RETURNING
			id_dinas_perhubungan,
			COALESCE(auth_user_id::text, ''),
			nama_dinas_perhubungan,
			email,
			COALESCE(nomor_telepon, ''),
			COALESCE(password_email, ''),
			created_at,
			updated_at
	`
	dinas := &entity.DinasPerhubungan{}

	err := r.db.QueryRow(ctx, query, idDinas, strings.TrimSpace(nama), strings.TrimSpace(nomorTelepon)).
		Scan(
			&dinas.IDDinasPerhubungan,
			&dinas.AuthUserID,
			&dinas.NamaDinasPerhubungan,
			&dinas.Email,
			&dinas.NomorTelepon,
			&dinas.PasswordEmail,
			&dinas.CreatedAt,
			&dinas.UpdatedAt,
		)

	if err != nil {
		log.Printf("[DATABASE ERROR] UpdateProfile gagal untuk '%d': %v", idDinas, err)
		return nil, errors.New("gagal memperbarui profil petugas/admin dinas perhubungan")
	}

	return dinas, nil
}
