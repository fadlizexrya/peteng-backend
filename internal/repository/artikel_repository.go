package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"peteng-backend/internal/domain"
)

// ArtikelRepository menyimpan informasi jalan yang diterbitkan Dishub.
type ArtikelRepository struct {
	db *pgxpool.Pool
}

func NewArtikelRepository(db *pgxpool.Pool) *ArtikelRepository {
	return &ArtikelRepository{db: db}
}

// EnsureSchema membuat tabel artikel kalau belum ada. Aman dijalankan berulang.
func (r *ArtikelRepository) EnsureSchema(ctx context.Context) error {
	_, err := r.db.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS artikel (
			id_artikel text PRIMARY KEY,
			id_dinas_perhubungan integer,
			judul text NOT NULL,
			kategori text NOT NULL DEFAULT 'LAINNYA',
			lokasi text NOT NULL DEFAULT '',
			isi text NOT NULL,
			sumber_url text NOT NULL DEFAULT '',
			tanggal_terbit timestamptz NOT NULL DEFAULT NOW(),
			created_at timestamptz NOT NULL DEFAULT NOW()
		)
	`)
	return err
}

func (r *ArtikelRepository) GetAll(ctx context.Context) ([]domain.Artikel, error) {
	rows, err := r.db.Query(ctx, `
		SELECT
			id_artikel,
			id_dinas_perhubungan,
			judul,
			kategori,
			lokasi,
			isi,
			sumber_url,
			tanggal_terbit,
			created_at
		FROM artikel
		ORDER BY tanggal_terbit DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]domain.Artikel, 0)
	for rows.Next() {
		var item domain.Artikel
		var idDishub *int
		if err := rows.Scan(
			&item.IDArtikel,
			&idDishub,
			&item.Judul,
			&item.Kategori,
			&item.Lokasi,
			&item.Isi,
			&item.SumberURL,
			&item.TanggalTerbit,
			&item.CreatedAt,
		); err != nil {
			return nil, err
		}
		item.IDDishub = idDishub
		item.Sumber = sumberArtikel(item)
		item.Perbaikan = false
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *ArtikelRepository) Create(
	ctx context.Context,
	idDishub int,
	req *domain.ArtikelReq,
) (*domain.Artikel, error) {
	item := &domain.Artikel{
		IDArtikel: fmt.Sprintf("ART-%d", time.Now().UnixNano()),
		IDDishub:  &idDishub,
		Judul:     req.Judul,
		Kategori:  req.Kategori,
		Lokasi:    req.Lokasi,
		Isi:       req.Isi,
		SumberURL: req.SumberURL,
	}

	err := r.db.QueryRow(ctx, `
		INSERT INTO artikel (
			id_artikel,
			id_dinas_perhubungan,
			judul,
			kategori,
			lokasi,
			isi,
			sumber_url
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING tanggal_terbit, created_at
	`,
		item.IDArtikel,
		idDishub,
		item.Judul,
		item.Kategori,
		item.Lokasi,
		item.Isi,
		item.SumberURL,
	).Scan(&item.TanggalTerbit, &item.CreatedAt)
	if err != nil {
		return nil, err
	}

	item.Sumber = sumberArtikel(*item)
	return item, nil
}

func (r *ArtikelRepository) Delete(ctx context.Context, idArtikel string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM artikel WHERE id_artikel = $1`, idArtikel)
	return err
}

func sumberArtikel(item domain.Artikel) string {
	if item.Lokasi != "" {
		return "Dishub Indramayu · " + item.Lokasi
	}
	return "Dishub Indramayu"
}
