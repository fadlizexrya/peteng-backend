package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"peteng-backend/internal/domain"
)

// ArtikelRepository menyimpan artikel perbaikan yang diterbitkan Dishub
// dari laporan warga yang sudah selesai ditangani.
type ArtikelRepository struct {
	db *pgxpool.Pool
}

func NewArtikelRepository(db *pgxpool.Pool) *ArtikelRepository {
	return &ArtikelRepository{db: db}
}

// EnsureSchema membuat tabel artikel kalau belum ada. Aman dijalankan berulang.
func (r *ArtikelRepository) EnsureSchema(ctx context.Context) error {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS artikel (
			id_artikel text PRIMARY KEY,
			id_dinas_perhubungan integer,
			judul text NOT NULL,
			kategori text NOT NULL DEFAULT 'LAINNYA',
			lokasi text NOT NULL DEFAULT '',
			isi text NOT NULL,
			sumber_url text NOT NULL DEFAULT '',
			tanggal_terbit timestamptz NOT NULL DEFAULT NOW(),
			created_at timestamptz NOT NULL DEFAULT NOW()
		)`,
		// Artikel perbaikan selalu terhubung ke satu laporan warga.
		`ALTER TABLE artikel ADD COLUMN IF NOT EXISTS id_laporan text`,
		// Satu laporan hanya boleh dipublikasikan satu kali. Nilai NULL boleh
		// berulang sehingga artikel lama tanpa laporan tetap aman.
		`CREATE UNIQUE INDEX IF NOT EXISTS artikel_id_laporan_key
			ON artikel (id_laporan)`,
		// Bersihkan artikel perbaikan yang laporannya sudah tidak ada. Ini
		// terjadi saat akun warga dihapus dan laporannya ikut terhapus,
		// sementara artikel hasil publikasinya tertinggal.
		`DELETE FROM artikel a
			WHERE a.id_laporan IS NOT NULL
			  AND NOT EXISTS (
				SELECT 1 FROM laporan l
				WHERE l.id_laporan::text = a.id_laporan
			  )`,
	}

	for _, statement := range statements {
		if _, err := r.db.Exec(ctx, statement); err != nil {
			return err
		}
	}
	return nil
}

const artikelSelect = `
	SELECT
		a.id_artikel,
		a.id_dinas_perhubungan,
		COALESCE(a.id_laporan, '') AS id_laporan,
		COALESCE(l.nomor_laporan, '') AS nomor_laporan,
		a.judul,
		a.kategori,
		a.lokasi,
		a.isi,
		a.sumber_url,
		a.tanggal_terbit,
		a.created_at,
		COALESCE(l.foto, '') <> '' AS ada_sebelum,
		COALESCE(l.foto_bukti, '') <> '' AS ada_sesudah
	FROM artikel a
	LEFT JOIN laporan l ON l.id_laporan::text = a.id_laporan
`

// GetAll mengembalikan semua artikel yang tampil di aplikasi warga:
// artikel perbaikan (terhubung laporan) dan artikel eksternal (tautan web).
// Artikel eksternal tidak punya nomor laporan/foto, sehingga kolom laporan
// di-COALESCE menjadi nilai kosong.
func (r *ArtikelRepository) GetAll(ctx context.Context) ([]domain.Artikel, error) {
	// Artikel perbaikan hanya tampil selama laporannya masih ada. Artikel
	// eksternal (id_laporan NULL) tetap tampil tanpa JOIN laporan.
	rows, err := r.db.Query(ctx, artikelSelect+`
		WHERE a.id_laporan IS NULL OR l.id_laporan IS NOT NULL
		ORDER BY a.tanggal_terbit DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]domain.Artikel, 0)
	for rows.Next() {
		item, err := scanArtikel(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

// artikelTerkaitSelect mengambil artikel eksternal (tautan website) yang
// ditambahkan petugas. Artikel ini tidak terhubung ke laporan sehingga tidak
// memakai JOIN laporan dan tidak tampil sebagai artikel perbaikan.
const artikelTerkaitSelect = `
	SELECT
		a.id_artikel,
		a.id_dinas_perhubungan,
		COALESCE(a.id_laporan, '') AS id_laporan,
		'' AS nomor_laporan,
		a.judul,
		a.kategori,
		a.lokasi,
		a.isi,
		a.sumber_url,
		a.tanggal_terbit,
		a.created_at,
		FALSE AS ada_sebelum,
		FALSE AS ada_sesudah
	FROM artikel a
	WHERE a.id_laporan IS NULL
	ORDER BY a.tanggal_terbit DESC
`

// GetTerkait mengembalikan artikel terkait eksternal (tanpa laporan).
func (r *ArtikelRepository) GetTerkait(ctx context.Context) ([]domain.Artikel, error) {
	rows, err := r.db.Query(ctx, artikelTerkaitSelect)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]domain.Artikel, 0)
	for rows.Next() {
		item, err := scanArtikel(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

// Create menyimpan artikel eksternal (tautan website) yang ditambahkan
// petugas. Artikel ini tidak terhubung ke laporan dan tampil di aplikasi
// warga sebagai informasi jalan, tanpa foto sebelum/sesudah.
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

// CreateRepair membuat artikel perbaikan dari laporan. Bila laporan sudah
// pernah dipublikasikan, artikel lama dikembalikan dengan created=false
// sehingga endpoint bersifat idempoten.
func (r *ArtikelRepository) CreateRepair(
	ctx context.Context,
	idDishub int,
	idLaporan string,
	req *domain.ArtikelReq,
) (*domain.Artikel, bool, error) {
	var idBaru string
	err := r.db.QueryRow(ctx, `
		INSERT INTO artikel (
			id_artikel,
			id_dinas_perhubungan,
			id_laporan,
			judul,
			kategori,
			lokasi,
			isi,
			sumber_url
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (id_laporan) DO NOTHING
		RETURNING id_artikel
	`,
		fmt.Sprintf("ART-%d", time.Now().UnixNano()),
		idDishub,
		idLaporan,
		req.Judul,
		req.Kategori,
		req.Lokasi,
		req.Isi,
		req.SumberURL,
	).Scan(&idBaru)

	if errors.Is(err, pgx.ErrNoRows) {
		item, err := r.GetByLaporanID(ctx, idLaporan)
		return item, false, err
	}
	if err != nil {
		return nil, false, err
	}

	item, err := r.GetByID(ctx, idBaru)
	return item, true, err
}

// GetByID mengambil satu artikel perbaikan.
func (r *ArtikelRepository) GetByID(
	ctx context.Context,
	idArtikel string,
) (*domain.Artikel, error) {
	row := r.db.QueryRow(ctx, artikelSelect+`
		WHERE a.id_artikel = $1
	`, idArtikel)
	return scanArtikel(row)
}

// GetByLaporanID mengambil artikel perbaikan milik satu laporan.
func (r *ArtikelRepository) GetByLaporanID(
	ctx context.Context,
	idLaporan string,
) (*domain.Artikel, error) {
	row := r.db.QueryRow(ctx, artikelSelect+`
		WHERE a.id_laporan = $1
	`, idLaporan)
	return scanArtikel(row)
}

// AmbilFoto mengembalikan nilai foto (base64) untuk artikel perbaikan.
// jenis "sebelum" memakai foto laporan, "sesudah" memakai foto bukti.
func (r *ArtikelRepository) AmbilFoto(
	ctx context.Context,
	idArtikel string,
	jenis string,
) (string, error) {
	kolom := "l.foto_bukti"
	if jenis == "sebelum" {
		kolom = "l.foto"
	}

	var foto string
	err := r.db.QueryRow(ctx, `
		SELECT COALESCE(`+kolom+`, '')
		FROM artikel a
		JOIN laporan l ON l.id_laporan::text = a.id_laporan
		WHERE a.id_artikel = $1
	`, idArtikel).Scan(&foto)
	if err != nil {
		return "", err
	}
	return foto, nil
}

// Update memperbarui isi artikel yang sudah tersimpan tanpa mengubah
// keterkaitannya dengan laporan, tanggal terbit, maupun waktu pembuatan.
func (r *ArtikelRepository) Update(
	ctx context.Context,
	idArtikel string,
	req *domain.ArtikelReq,
) (*domain.Artikel, error) {
	var updatedID string
	err := r.db.QueryRow(ctx, `
		UPDATE artikel
		SET judul = $2,
			kategori = $3,
			lokasi = $4,
			isi = $5,
			sumber_url = $6
		WHERE id_artikel = $1
		RETURNING id_artikel
	`,
		idArtikel,
		req.Judul,
		req.Kategori,
		req.Lokasi,
		req.Isi,
		req.SumberURL,
	).Scan(&updatedID)
	if err != nil {
		return nil, err
	}
	return r.GetByID(ctx, updatedID)
}

// Delete menghapus artikel. Setelah dihapus, laporan terkait bisa
// dipublikasikan ulang bila diperlukan.
func (r *ArtikelRepository) Delete(ctx context.Context, idArtikel string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM artikel WHERE id_artikel = $1`, idArtikel)
	return err
}

// rowScanner dipakai agar QueryRow dan Rows bisa memakai pemindaian yang sama.
type rowScanner interface {
	Scan(dest ...interface{}) error
}

func scanArtikel(row rowScanner) (*domain.Artikel, error) {
	var item domain.Artikel
	var idDishub *int
	var adaSebelum bool
	var adaSesudah bool

	if err := row.Scan(
		&item.IDArtikel,
		&idDishub,
		&item.IDLaporan,
		&item.NomorLaporan,
		&item.Judul,
		&item.Kategori,
		&item.Lokasi,
		&item.Isi,
		&item.SumberURL,
		&item.TanggalTerbit,
		&item.CreatedAt,
		&adaSebelum,
		&adaSesudah,
	); err != nil {
		return nil, err
	}

	item.IDDishub = idDishub
	item.Sumber = sumberArtikel(item)
	item.Perbaikan = item.IDLaporan != ""

	// URL relatif; handler akan melengkapinya dengan host permintaan.
	if adaSebelum {
		item.GambarSebelum = fmt.Sprintf(
			"/api/artikel/%s/foto?jenis=sebelum", item.IDArtikel,
		)
	}
	if adaSesudah {
		item.Gambar = fmt.Sprintf(
			"/api/artikel/%s/foto?jenis=sesudah", item.IDArtikel,
		)
	}

	return &item, nil
}

func sumberArtikel(item domain.Artikel) string {
	if item.Lokasi != "" {
		return "Dishub Indramayu · " + item.Lokasi
	}
	return "Dishub Indramayu"
}
