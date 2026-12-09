package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type revocationDB interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// PortalRevocationRepository menyimpan daftar ID token portal yang sudah
// dicabut (logout) di PostgreSQL agar tetap berlaku setelah server restart.
type PortalRevocationRepository struct {
	db revocationDB
}

func NewPortalRevocationRepository(db *pgxpool.Pool) *PortalRevocationRepository {
	if db == nil {
		return &PortalRevocationRepository{}
	}
	return &PortalRevocationRepository{db: db}
}

func NewPortalRevocationRepositoryWithDB(db revocationDB) *PortalRevocationRepository {
	return &PortalRevocationRepository{db: db}
}

// VerifyReady memastikan tabel public.revoked_portal_tokens sudah tersedia beserta
// kolom yang diperlukan dan dapat diakses (SELECT/INSERT/DELETE) oleh role runtime
// tanpa mewajibkan izin CREATE pada schema public.
func (r *PortalRevocationRepository) VerifyReady(ctx context.Context) error {
	if r == nil || r.db == nil {
		return errors.New("koneksi database pencabutan token belum tersedia")
	}

	var exists bool
	if err := r.db.QueryRow(ctx, `
		SELECT to_regclass('public.revoked_portal_tokens') IS NOT NULL
	`).Scan(&exists); err != nil {
		return fmt.Errorf("gagal memeriksa keberadaan tabel public.revoked_portal_tokens: %w", err)
	}
	if !exists {
		return errors.New("tabel public.revoked_portal_tokens belum tersedia; jalankan migrasi SQL pada peteng-backend/migrations/001_revoked_portal_tokens.sql terlebih dahulu")
	}

	var canSelect, canInsert, canDelete bool
	if err := r.db.QueryRow(ctx, `
		SELECT
			has_table_privilege('public.revoked_portal_tokens', 'SELECT'),
			has_table_privilege('public.revoked_portal_tokens', 'INSERT'),
			has_table_privilege('public.revoked_portal_tokens', 'DELETE')
	`).Scan(&canSelect, &canInsert, &canDelete); err != nil {
		return fmt.Errorf("gagal memeriksa izin akses tabel public.revoked_portal_tokens: %w", err)
	}
	if !canSelect || !canInsert || !canDelete {
		return fmt.Errorf(
			"izin akun database untuk public.revoked_portal_tokens tidak mencukupi (SELECT=%v, INSERT=%v, DELETE=%v)",
			canSelect,
			canInsert,
			canDelete,
		)
	}

	var sid string
	var expiresAt, revokedAt time.Time
	err := r.db.QueryRow(ctx, `
		SELECT sid, expires_at, revoked_at
		FROM public.revoked_portal_tokens
		LIMIT 0
	`).Scan(&sid, &expiresAt, &revokedAt)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("struktur atau pembacaan tabel public.revoked_portal_tokens tidak valid: %w", err)
	}

	return nil
}

// EnsureSchema menjalankan DDL migrasi eksplisit lalu memverifikasi kesiapan tabel
// agar tidak menganggap CREATE TABLE IF NOT EXISTS berhasil sebelum diverifikasi.
func (r *PortalRevocationRepository) EnsureSchema(ctx context.Context) error {
	if r == nil || r.db == nil {
		return errors.New("koneksi database belum tersedia")
	}

	if _, err := r.db.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS public.revoked_portal_tokens (
			sid text PRIMARY KEY,
			expires_at timestamptz NOT NULL,
			revoked_at timestamptz NOT NULL DEFAULT NOW()
		);
		CREATE INDEX IF NOT EXISTS idx_revoked_portal_tokens_expires_at
			ON public.revoked_portal_tokens (expires_at);
	`); err != nil {
		return fmt.Errorf("gagal menjalankan DDL tabel public.revoked_portal_tokens: %w", err)
	}

	return r.VerifyReady(ctx)
}

func (r *PortalRevocationRepository) RevokeToken(ctx context.Context, sid string, expiresAt time.Time) error {
	if r == nil || r.db == nil {
		return errors.New("koneksi database pencabutan token belum tersedia")
	}

	cleanSID := strings.TrimSpace(sid)
	if cleanSID == "" {
		return errors.New("id sesi token portal kosong")
	}

	_, _ = r.db.Exec(ctx, `
		DELETE FROM public.revoked_portal_tokens
		WHERE expires_at <= NOW()
	`)

	_, err := r.db.Exec(ctx, `
		INSERT INTO public.revoked_portal_tokens (sid, expires_at)
		VALUES ($1, $2)
		ON CONFLICT (sid) DO UPDATE
		SET expires_at = GREATEST(public.revoked_portal_tokens.expires_at, EXCLUDED.expires_at),
		    revoked_at = NOW()
	`, cleanSID, expiresAt.UTC())
	return err
}

func (r *PortalRevocationRepository) IsTokenRevoked(ctx context.Context, sid string, now time.Time) (bool, error) {
	if r == nil || r.db == nil {
		return true, errors.New("koneksi database pencabutan token belum tersedia")
	}

	cleanSID := strings.TrimSpace(sid)
	if cleanSID == "" {
		return true, errors.New("id sesi token portal kosong")
	}

	var revoked bool
	err := r.db.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM public.revoked_portal_tokens
			WHERE sid = $1 AND expires_at > $2
		)
	`, cleanSID, now.UTC()).Scan(&revoked)
	if err != nil {
		return true, err
	}
	return revoked, nil
}
