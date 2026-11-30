package repository

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

// NotifikasiRepository menyimpan token FCM perangkat warga dan
// menghubungkannya dengan laporan agar notifikasi status bisa dikirim.
type NotifikasiRepository struct {
	db *pgxpool.Pool
}

func NewNotifikasiRepository(db *pgxpool.Pool) *NotifikasiRepository {
	return &NotifikasiRepository{db: db}
}

// EnsureSchema menambahkan kolom token FCM ke tabel warga.
// Aman dijalankan berulang kali (IF NOT EXISTS).
func (r *NotifikasiRepository) EnsureSchema(ctx context.Context) error {
	statements := []string{
		`ALTER TABLE public.warga ADD COLUMN IF NOT EXISTS fcm_token text`,
		`ALTER TABLE public.warga ADD COLUMN IF NOT EXISTS fcm_platform text`,
		`ALTER TABLE public.warga ADD COLUMN IF NOT EXISTS fcm_updated_at timestamptz`,
		`CREATE INDEX IF NOT EXISTS warga_fcm_token_idx ON public.warga (fcm_token)`,
	}

	for _, statement := range statements {
		if _, err := r.db.Exec(ctx, statement); err != nil {
			return err
		}
	}
	return nil
}

// SimpanToken menyimpan (atau mengganti) token perangkat milik satu warga.
func (r *NotifikasiRepository) SimpanToken(
	ctx context.Context,
	idWarga int,
	token string,
	platform string,
) error {
	if strings.TrimSpace(platform) == "" {
		platform = "android"
	}

	_, err := r.db.Exec(ctx, `
		UPDATE warga
		SET fcm_token = $2,
		    fcm_platform = $3,
		    fcm_updated_at = NOW()
		WHERE id_warga = $1
	`, idWarga, token, platform)

	return err
}

// HapusToken menghapus token perangkat milik satu warga (logout / nonaktif).
func (r *NotifikasiRepository) HapusToken(
	ctx context.Context,
	idWarga int,
) error {
	_, err := r.db.Exec(ctx, `
		UPDATE warga
		SET fcm_token = NULL,
		    fcm_platform = NULL,
		    fcm_updated_at = NOW()
		WHERE id_warga = $1
	`, idWarga)

	return err
}

// HapusTokenNilai menghapus token yang sudah tidak berlaku dari semua baris.
func (r *NotifikasiRepository) HapusTokenNilai(
	ctx context.Context,
	token string,
) error {
	if strings.TrimSpace(token) == "" {
		return nil
	}

	_, err := r.db.Exec(ctx, `
		UPDATE warga
		SET fcm_token = NULL,
		    fcm_platform = NULL,
		    fcm_updated_at = NOW()
		WHERE fcm_token = $1
	`, token)

	return err
}

// AmbilTokenLaporan mengambil token perangkat pemilik laporan.
// Mengembalikan string kosong kalau warga belum mendaftarkan token.
func (r *NotifikasiRepository) AmbilTokenLaporan(
	ctx context.Context,
	idLaporan string,
) (string, error) {
	var token *string

	err := r.db.QueryRow(ctx, `
		SELECT w.fcm_token
		FROM laporan l
		JOIN warga w ON w.id_warga = l.id_warga
		WHERE l.id_laporan = $1
	`, idLaporan).Scan(&token)
	if err != nil {
		return "", err
	}
	if token == nil {
		return "", nil
	}
	return *token, nil
}

// AmbilSemuaToken mengembalikan seluruh token perangkat warga yang aktif.
// Dipakai untuk menyiarkan artikel baru ke semua warga.
func (r *NotifikasiRepository) AmbilSemuaToken(
	ctx context.Context,
) ([]string, error) {
	rows, err := r.db.Query(ctx, `
		SELECT DISTINCT fcm_token
		FROM warga
		WHERE fcm_token IS NOT NULL
		  AND btrim(fcm_token) <> ''
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	tokens := make([]string, 0)
	for rows.Next() {
		var token string
		if err := rows.Scan(&token); err != nil {
			return nil, err
		}
		tokens = append(tokens, token)
	}
	return tokens, rows.Err()
}

// AmbilTokenLain mengembalikan token semua warga KECUALI pemilik laporan.
// Dipakai saat perbaikan selesai agar warga lain juga mendapat kabar tanpa
// mengirim notifikasi ganda ke pemilik laporan.
func (r *NotifikasiRepository) AmbilTokenLain(
	ctx context.Context,
	idLaporan string,
) ([]string, error) {
	rows, err := r.db.Query(ctx, `
		SELECT DISTINCT w.fcm_token
		FROM warga w
		WHERE w.fcm_token IS NOT NULL
		  AND btrim(w.fcm_token) <> ''
		  AND w.id_warga <> (
			SELECT l.id_warga FROM laporan l WHERE l.id_laporan = $1
		  )
	`, idLaporan)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	tokens := make([]string, 0)
	for rows.Next() {
		var token string
		if err := rows.Scan(&token); err != nil {
			return nil, err
		}
		tokens = append(tokens, token)
	}
	return tokens, rows.Err()
}
