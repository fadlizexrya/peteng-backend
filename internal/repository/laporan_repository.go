package repository

import (
	"context"
	"fmt"
	"log"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	"peteng-backend/internal/domain"
)

type LaporanRepository struct {
	db *pgxpool.Pool
}

func NewLaporanRepository(db *pgxpool.Pool) *LaporanRepository {
	return &LaporanRepository{
		db: db,
	}
}

// EnsureSchema menambahkan kolom penanganan Dishub pada tabel laporan.
// Aman dijalankan berulang kali (IF NOT EXISTS).
func (r *LaporanRepository) EnsureSchema(ctx context.Context) error {
	statements := []string{
		`ALTER TABLE laporan ADD COLUMN IF NOT EXISTS status_penanganan text`,
		`ALTER TABLE laporan ADD COLUMN IF NOT EXISTS kondisi_penerangan text`,
		`ALTER TABLE laporan ADD COLUMN IF NOT EXISTS catatan_penanganan text`,
		`ALTER TABLE laporan ADD COLUMN IF NOT EXISTS foto_bukti text`,
		`ALTER TABLE laporan ADD COLUMN IF NOT EXISTS tanggal_penanganan timestamptz`,
		`ALTER TABLE laporan ADD COLUMN IF NOT EXISTS nomor_laporan text`,
		// Sequence global untuk nomor laporan baru (LP-YYYY-NNNN).
		`CREATE SEQUENCE IF NOT EXISTS laporan_nomor_seq`,
		// Isi status penanganan untuk laporan lama agar dashboard Dishub konsisten.
		`UPDATE laporan
		 SET status_penanganan = CASE
		     WHEN status = 'diterima' THEN 'perlu_penanganan'
		     WHEN status = 'diproses' THEN 'dalam_penanganan'
		     WHEN status = 'selesai' THEN 'selesai_ditangani'
		     ELSE NULL
		 END
		 WHERE status_penanganan IS NULL`,
		// Mengisi nomor laporan yang belum memiliki nomor. Nomor dibuat per tahun
		// dan diberi offset dari nomor terbesar yang sudah ada agar tidak bentrok.
		`WITH existing AS (
		     SELECT to_char(COALESCE(tanggal_laporan, CURRENT_TIMESTAMP), 'YYYY') AS thn,
		            COALESCE(MAX(CAST(SUBSTRING(nomor_laporan FROM '([0-9]+)$') AS bigint)), 0) AS max_num
		     FROM laporan
		     WHERE nomor_laporan ~ '^LP-[0-9]{4}-[0-9]+$'
		     GROUP BY 1
		 ),
		 numbered AS (
		     SELECT l.id_laporan,
		            'LP-' || to_char(COALESCE(l.tanggal_laporan, CURRENT_TIMESTAMP), 'YYYY') || '-' ||
		            lpad((COALESCE(e.max_num, 0) + row_number() OVER (
		                PARTITION BY to_char(COALESCE(l.tanggal_laporan, CURRENT_TIMESTAMP), 'YYYY')
		                ORDER BY l.tanggal_laporan ASC, l.id_laporan ASC
		            ))::text, 4, '0') AS generated_nomor
		     FROM laporan l
		     LEFT JOIN existing e
		       ON e.thn = to_char(COALESCE(l.tanggal_laporan, CURRENT_TIMESTAMP), 'YYYY')
		     WHERE l.nomor_laporan IS NULL OR l.nomor_laporan = ''
		 )
		 UPDATE laporan
		 SET nomor_laporan = numbered.generated_nomor
		 FROM numbered
		 WHERE laporan.id_laporan = numbered.id_laporan`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_laporan_nomor_laporan_unique ON laporan(nomor_laporan) WHERE nomor_laporan IS NOT NULL AND nomor_laporan <> ''`,
		// Indeks untuk urutan daftar Dishub, daftar warga, filter, dan progres.
		`CREATE INDEX IF NOT EXISTS idx_laporan_tanggal_id ON laporan(tanggal_laporan DESC, id_laporan DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_laporan_warga_tanggal ON laporan(id_warga, tanggal_laporan DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_laporan_status_tanggal ON laporan(status, tanggal_laporan DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_laporan_kategori_tanggal ON laporan(kategori, tanggal_laporan DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_progres_laporan_laporan_tanggal ON progres_laporan(id_laporan, tanggal_progres ASC)`,
		// Selaraskan sequence dengan nomor terbesar yang sudah dipakai agar
		// laporan baru tidak bertabrakan dengan data hasil migrasi.
		`DO $$
		 DECLARE max_num bigint;
		 BEGIN
		   SELECT COALESCE(MAX(CAST(SUBSTRING(nomor_laporan FROM '([0-9]+)$') AS bigint)), 0)
		   INTO max_num
		   FROM laporan
		   WHERE nomor_laporan ~ '^LP-[0-9]{4}-[0-9]+$';
		   IF max_num > 0 THEN
		     PERFORM setval('laporan_nomor_seq', max_num, true);
		   END IF;
		 END $$`,
	}

	for _, statement := range statements {
		if _, err := r.db.Exec(ctx, statement); err != nil {
			return err
		}
	}
	return nil
}

// Membuat laporan dan progres awal dalam satu transaksi.
func (r *LaporanRepository) CreateWithProgress(
	ctx context.Context,
	laporan *domain.Laporan,
) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}

	defer func() {
		_ = tx.Rollback(ctx)
	}()

	queryLaporan := `
		INSERT INTO laporan (
			id_warga,
			foto,
			latitude,
			longitude,
			keterangan_lokasi,
			kategori,
			tingkat_kegelapan,
			deskripsi,
			status,
			nomor_laporan
		)
		VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8, 'diajukan',
			'LP-' || to_char(CURRENT_TIMESTAMP, 'YYYY') || '-' || lpad(nextval('laporan_nomor_seq')::text, 4, '0')
		)
		RETURNING id_laporan, status, tanggal_laporan, updated_at, nomor_laporan
	`

	err = tx.QueryRow(
		ctx,
		queryLaporan,
		laporan.IDWarga,
		laporan.Foto,
		laporan.Latitude,
		laporan.Longitude,
		laporan.KeteranganLokasi,
		laporan.Kategori,
		laporan.TingkatKegelapan,
		laporan.Deskripsi,
	).Scan(
		&laporan.IDLaporan,
		&laporan.Status,
		&laporan.TanggalLaporan,
		&laporan.UpdatedAt,
		&laporan.NomorLaporan,
	)
	if err != nil {
		return err
	}

	queryProgres := `
		INSERT INTO progres_laporan (
			id_laporan,
			judul,
			deskripsi
		)
		VALUES ($1, $2, $3)
	`

	_, err = tx.Exec(
		ctx,
		queryProgres,
		laporan.IDLaporan,
		"Validasi AI menunggu",
		"Laporan tersimpan dan akan divalidasi otomatis oleh AI.",
	)
	if err != nil {
		return err
	}

	if err = tx.Commit(ctx); err != nil {
		return err
	}

	return nil
}

// Mengambil seluruh laporan milik seorang warga.
func (r *LaporanRepository) GetByWargaID(
	ctx context.Context,
	idWarga int,
) ([]domain.Laporan, error) {
	query := `
		SELECT
			id_laporan,
			COALESCE(nomor_laporan, '') AS nomor_laporan,
			id_warga,
			foto,
			latitude,
			longitude,
			keterangan_lokasi,
			kategori,
			tingkat_kegelapan,
			deskripsi,
			status,
			COALESCE(status_penanganan, '') AS status_penanganan,
			COALESCE(kondisi_penerangan, '') AS kondisi_penerangan,
			COALESCE(catatan_penanganan, '') AS catatan_penanganan,
			COALESCE(foto_bukti, '') AS foto_bukti,
			tanggal_penanganan,
			tanggal_laporan,
			updated_at,
			COALESCE((
				SELECT a.id_artikel FROM artikel a
				WHERE a.id_laporan = laporan.id_laporan::text
			), '') AS id_artikel
		FROM laporan
		WHERE id_warga = $1
		ORDER BY tanggal_laporan DESC
	`

	rows, err := r.db.Query(ctx, query, idWarga)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	laporans := make([]domain.Laporan, 0)

	for rows.Next() {
		var laporan domain.Laporan

		err := rows.Scan(
			&laporan.IDLaporan,
			&laporan.NomorLaporan,
			&laporan.IDWarga,
			&laporan.Foto,
			&laporan.Latitude,
			&laporan.Longitude,
			&laporan.KeteranganLokasi,
			&laporan.Kategori,
			&laporan.TingkatKegelapan,
			&laporan.Deskripsi,
			&laporan.Status,
			&laporan.StatusPenanganan,
			&laporan.KondisiPenerangan,
			&laporan.CatatanPenanganan,
			&laporan.FotoBukti,
			&laporan.TanggalPenanganan,
			&laporan.TanggalLaporan,
			&laporan.UpdatedAt,
			&laporan.IDArtikel,
		)
		if err != nil {
			return nil, err
		}

		laporan.SudahDipublikasikan = laporan.IDArtikel != ""
		laporans = append(laporans, laporan)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return laporans, nil
}

// GetDetailDishubByID mengambil data laporan untuk detail Dishub tanpa menarik
// isi Base64 foto dan foto bukti. Keberadaan foto dikembalikan sebagai URL
// endpoint foto yang sudah tersedia.
func (r *LaporanRepository) GetDetailDishubByID(
	ctx context.Context,
	idLaporan string,
) (*domain.Laporan, error) {
	query := `
		SELECT id_laporan, COALESCE(nomor_laporan, ''), id_warga,
		       latitude, longitude, keterangan_lokasi, kategori,
		       tingkat_kegelapan, deskripsi, status,
		       COALESCE(status_penanganan, ''),
		       COALESCE(kondisi_penerangan, ''),
		       COALESCE(catatan_penanganan, ''),
		       (foto IS NOT NULL AND foto <> '') AS ada_foto,
		       (foto_bukti IS NOT NULL AND foto_bukti <> '') AS ada_foto_bukti,
		       tanggal_penanganan, tanggal_laporan, updated_at,
		       COALESCE((
		           SELECT a.id_artikel FROM artikel a
		           WHERE a.id_laporan = laporan.id_laporan::text
		       ), '') AS id_artikel
		FROM laporan
		WHERE id_laporan = $1
	`

	var laporan domain.Laporan
	var adaFoto, adaFotoBukti bool
	err := r.db.QueryRow(ctx, query, idLaporan).Scan(
		&laporan.IDLaporan, &laporan.NomorLaporan, &laporan.IDWarga,
		&laporan.Latitude, &laporan.Longitude, &laporan.KeteranganLokasi,
		&laporan.Kategori, &laporan.TingkatKegelapan, &laporan.Deskripsi,
		&laporan.Status,
		&laporan.StatusPenanganan,
		&laporan.KondisiPenerangan,
		&laporan.CatatanPenanganan,
		&adaFoto, &adaFotoBukti,
		&laporan.TanggalPenanganan,
		&laporan.TanggalLaporan, &laporan.UpdatedAt,
		&laporan.IDArtikel,
	)
	if err != nil {
		return nil, err
	}
	laporan.SudahDipublikasikan = laporan.IDArtikel != ""
	if adaFoto {
		laporan.FotoURL = "/api/dinas/laporan/" + laporan.IDLaporan + "/foto"
	}
	if adaFotoBukti {
		laporan.FotoBuktiURL = "/api/dinas/laporan/" + laporan.IDLaporan + "/foto-bukti"
	}
	return &laporan, nil
}

func (r *LaporanRepository) GetByID(
	ctx context.Context,
	idLaporan string,
) (*domain.Laporan, error) {
	query := `
		SELECT id_laporan, COALESCE(nomor_laporan, ''), id_warga, foto, latitude, longitude,
		       keterangan_lokasi, kategori, tingkat_kegelapan, deskripsi,
		       status,
		       COALESCE(status_penanganan, ''),
		       COALESCE(kondisi_penerangan, ''),
		       COALESCE(catatan_penanganan, ''),
		       COALESCE(foto_bukti, ''),
		       tanggal_penanganan,
		       tanggal_laporan, updated_at,
		       COALESCE((
		           SELECT a.id_artikel FROM artikel a
		           WHERE a.id_laporan = laporan.id_laporan::text
		       ), '') AS id_artikel
		FROM laporan
		WHERE id_laporan = $1
	`

	var laporan domain.Laporan
	err := r.db.QueryRow(ctx, query, idLaporan).Scan(
		&laporan.IDLaporan, &laporan.NomorLaporan, &laporan.IDWarga, &laporan.Foto,
		&laporan.Latitude, &laporan.Longitude, &laporan.KeteranganLokasi,
		&laporan.Kategori, &laporan.TingkatKegelapan, &laporan.Deskripsi,
		&laporan.Status,
		&laporan.StatusPenanganan,
		&laporan.KondisiPenerangan,
		&laporan.CatatanPenanganan,
		&laporan.FotoBukti,
		&laporan.TanggalPenanganan,
		&laporan.TanggalLaporan, &laporan.UpdatedAt,
		&laporan.IDArtikel,
	)
	if err != nil {
		return nil, err
	}
	laporan.SudahDipublikasikan = laporan.IDArtikel != ""
	return &laporan, nil
}

func (r *LaporanRepository) GetByIDAndWargaID(
	ctx context.Context,
	idLaporan string,
	idWarga int,
) (*domain.Laporan, error) {
	query := `
		SELECT
			id_laporan,
			COALESCE(nomor_laporan, '') AS nomor_laporan,
			id_warga,
			foto,
			latitude,
			longitude,
			keterangan_lokasi,
			kategori,
			tingkat_kegelapan,
			deskripsi,
			status,
			COALESCE(status_penanganan, '') AS status_penanganan,
			COALESCE(kondisi_penerangan, '') AS kondisi_penerangan,
			COALESCE(catatan_penanganan, '') AS catatan_penanganan,
			COALESCE(foto_bukti, '') AS foto_bukti,
			tanggal_penanganan,
			tanggal_laporan,
			updated_at,
			COALESCE((
				SELECT a.id_artikel FROM artikel a
				WHERE a.id_laporan = laporan.id_laporan::text
			), '') AS id_artikel
		FROM laporan
		WHERE id_laporan = $1
		  AND id_warga = $2
	`

	var laporan domain.Laporan

	err := r.db.QueryRow(
		ctx,
		query,
		idLaporan,
		idWarga,
	).Scan(
		&laporan.IDLaporan,
		&laporan.NomorLaporan,
		&laporan.IDWarga,
		&laporan.Foto,
		&laporan.Latitude,
		&laporan.Longitude,
		&laporan.KeteranganLokasi,
		&laporan.Kategori,
		&laporan.TingkatKegelapan,
		&laporan.Deskripsi,
		&laporan.Status,
		&laporan.StatusPenanganan,
		&laporan.KondisiPenerangan,
		&laporan.CatatanPenanganan,
		&laporan.FotoBukti,
		&laporan.TanggalPenanganan,
		&laporan.TanggalLaporan,
		&laporan.UpdatedAt,
		&laporan.IDArtikel,
	)
	if err != nil {
		return nil, err
	}

	laporan.SudahDipublikasikan = laporan.IDArtikel != ""
	return &laporan, nil
}

func (r *LaporanRepository) GetAll(ctx context.Context) ([]domain.Laporan, error) {
	query := `
		SELECT
			id_laporan,
			COALESCE(nomor_laporan, '') AS nomor_laporan,
			id_warga,
			foto,
			latitude,
			longitude,
			keterangan_lokasi,
			kategori,
			tingkat_kegelapan,
			deskripsi,
			status,
			COALESCE(status_penanganan, '') AS status_penanganan,
			COALESCE(kondisi_penerangan, '') AS kondisi_penerangan,
			COALESCE(catatan_penanganan, '') AS catatan_penanganan,
			COALESCE(foto_bukti, '') AS foto_bukti,
			tanggal_penanganan,
			tanggal_laporan,
			updated_at,
			COALESCE((
				SELECT a.id_artikel FROM artikel a
				WHERE a.id_laporan = laporan.id_laporan::text
			), '') AS id_artikel
		FROM laporan
		ORDER BY tanggal_laporan DESC
	`

	rows, err := r.db.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	laporans := make([]domain.Laporan, 0)

	for rows.Next() {
		var laporan domain.Laporan

		err := rows.Scan(
			&laporan.IDLaporan,
			&laporan.NomorLaporan,
			&laporan.IDWarga,
			&laporan.Foto,
			&laporan.Latitude,
			&laporan.Longitude,
			&laporan.KeteranganLokasi,
			&laporan.Kategori,
			&laporan.TingkatKegelapan,
			&laporan.Deskripsi,
			&laporan.Status,
			&laporan.StatusPenanganan,
			&laporan.KondisiPenerangan,
			&laporan.CatatanPenanganan,
			&laporan.FotoBukti,
			&laporan.TanggalPenanganan,
			&laporan.TanggalLaporan,
			&laporan.UpdatedAt,
			&laporan.IDArtikel,
		)
		if err != nil {
			return nil, err
		}

		laporan.SudahDipublikasikan = laporan.IDArtikel != ""
		laporans = append(laporans, laporan)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return laporans, nil
}

const laporanRingkasSelect = `
	SELECT
		l.id_laporan::text,
		COALESCE(l.nomor_laporan, ''),
		l.id_warga,
		l.latitude,
		l.longitude,
		l.keterangan_lokasi,
		l.kategori,
		l.tingkat_kegelapan,
		l.deskripsi,
		l.status,
		COALESCE(l.status_penanganan, ''),
		COALESCE(l.kondisi_penerangan, ''),
		COALESCE(l.catatan_penanganan, ''),
		l.tanggal_penanganan,
		l.tanggal_laporan,
		l.updated_at,
		COALESCE(a.id_artikel, ''),
		(l.foto IS NOT NULL AND l.foto <> ''),
		(l.foto_bukti IS NOT NULL AND l.foto_bukti <> ''),
		COALESCE(w.id_warga, 0),
		COALESCE(w.nama, '')
	FROM laporan l
	LEFT JOIN artikel a ON a.id_laporan = l.id_laporan::text
	LEFT JOIN warga w ON w.id_warga = l.id_warga
`

// buildLaporanRingkasWhere menyusun klausa WHERE untuk filter daftar laporan.
// Nilai pengguna selalu dikirim sebagai parameter, bukan interpolasi string.
func buildLaporanRingkasWhere(params domain.LaporanListParams) (string, []any) {
	clauses := make([]string, 0, 3)
	args := make([]any, 0, 4)

	kategori := strings.TrimSpace(params.Kategori)
	if kategori != "" && !strings.EqualFold(kategori, "semua") {
		args = append(args, kategori)
		clauses = append(clauses, fmt.Sprintf("l.kategori = $%d", len(args)))
	}

	status := strings.TrimSpace(params.Status)
	if status != "" && !strings.EqualFold(status, "semua") {
		if strings.EqualFold(status, "ai") || strings.EqualFold(status, "menunggu_ai") {
			clauses = append(clauses, "l.status IN ('diajukan', 'diproses_ai')")
		} else {
			args = append(args, status)
			clauses = append(clauses, fmt.Sprintf("l.status = $%d", len(args)))
		}
	}

	search := strings.TrimSpace(params.Search)
	if search != "" {
		escaped := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(search)
		args = append(args, "%"+escaped+"%")
		placeholder := fmt.Sprintf("$%d", len(args))
		clauses = append(clauses, fmt.Sprintf(
			"(COALESCE(l.nomor_laporan, '') ILIKE %[1]s ESCAPE '\\' OR l.id_laporan::text ILIKE %[1]s ESCAPE '\\' OR COALESCE(l.keterangan_lokasi, '') ILIKE %[1]s ESCAPE '\\' OR COALESCE(l.deskripsi, '') ILIKE %[1]s ESCAPE '\\')",
			placeholder,
		))
	}

	if len(clauses) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(clauses, " AND "), args
}

func scanLaporanRingkas(rows interface {
	Next() bool
	Scan(dest ...any) error
}) ([]domain.LaporanRingkas, error) {
	items := make([]domain.LaporanRingkas, 0)
	for rows.Next() {
		var item domain.LaporanRingkas
		var adaFoto, adaFotoBukti bool
		var pelaporID int
		var pelaporNama string
		if err := rows.Scan(
			&item.IDLaporan,
			&item.NomorLaporan,
			&item.IDWarga,
			&item.Latitude,
			&item.Longitude,
			&item.KeteranganLokasi,
			&item.Kategori,
			&item.TingkatKegelapan,
			&item.Deskripsi,
			&item.Status,
			&item.StatusPenanganan,
			&item.KondisiPenerangan,
			&item.CatatanPenanganan,
			&item.TanggalPenanganan,
			&item.TanggalLaporan,
			&item.UpdatedAt,
			&item.IDArtikel,
			&adaFoto,
			&adaFotoBukti,
			&pelaporID,
			&pelaporNama,
		); err != nil {
			return nil, err
		}
		item.SudahDipublikasikan = item.IDArtikel != ""
		item.AdaFoto = adaFoto
		item.AdaFotoBukti = adaFotoBukti
		if adaFoto {
			item.FotoURL = "/api/dinas/laporan/" + item.IDLaporan + "/foto"
		}
		if adaFotoBukti {
			item.FotoBuktiURL = "/api/dinas/laporan/" + item.IDLaporan + "/foto-bukti"
		}
		if pelaporID > 0 {
			item.Pelapor = &domain.PelaporRingkas{
				IDWarga: pelaporID,
				Nama:    pelaporNama,
			}
		}
		items = append(items, item)
	}
	return items, nil
}

// ListRingkas mengambil daftar laporan tanpa kolom foto Base64, sekaligus
// memuat pelapor dan artikel. Filter/pagination bersifat opsional.
func (r *LaporanRepository) ListRingkas(
	ctx context.Context,
	params domain.LaporanListParams,
) ([]domain.LaporanRingkas, error) {
	where, args := buildLaporanRingkasWhere(params)

	order := "DESC"
	if strings.EqualFold(strings.TrimSpace(params.Order), "oldest") {
		order = "ASC"
	}

	query := laporanRingkasSelect + where + " ORDER BY l.tanggal_laporan " + order + ", l.id_laporan " + order

	if params.Limit > 0 {
		page := params.Page
		if page < 1 {
			page = 1
		}
		offset := (page - 1) * params.Limit
		args = append(args, params.Limit)
		limitPlaceholder := fmt.Sprintf("$%d", len(args))
		args = append(args, offset)
		offsetPlaceholder := fmt.Sprintf("$%d", len(args))
		query += " LIMIT " + limitPlaceholder + " OFFSET " + offsetPlaceholder
	}

	rows, err := r.db.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items, err := scanLaporanRingkas(rows)
	if err != nil {
		return nil, err
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

// CountRingkas menghitung total laporan yang cocok dengan filter (tanpa pagination).
func (r *LaporanRepository) CountRingkas(
	ctx context.Context,
	params domain.LaporanListParams,
) (int, error) {
	where, args := buildLaporanRingkasWhere(params)
	var total int
	err := r.db.QueryRow(
		ctx,
		"SELECT count(*) FROM laporan l"+where,
		args...,
	).Scan(&total)
	return total, err
}

// GetLaporanStats menghitung statistik seluruh laporan secara agregat.
func (r *LaporanRepository) GetLaporanStats(ctx context.Context) (domain.LaporanStats, error) {
	var stats domain.LaporanStats
	err := r.db.QueryRow(ctx, `
		SELECT
			count(*),
			count(*) FILTER (WHERE status IN ('diajukan', 'diproses_ai')),
			count(*) FILTER (WHERE status = 'diproses'),
			count(*) FILTER (WHERE status = 'selesai'),
			count(*) FILTER (WHERE status = 'ditolak')
		FROM laporan
	`).Scan(
		&stats.Total,
		&stats.MenungguValidasi,
		&stats.DalamPenanganan,
		&stats.SelesaiDitangani,
		&stats.TidakValid,
	)
	return stats, err
}

// GetFotoLaporan mengambil satu kolom foto laporan berdasarkan jenisnya.
func (r *LaporanRepository) GetFotoLaporan(
	ctx context.Context,
	idLaporan string,
	jenis string,
) (string, error) {
	column := "foto"
	if jenis == "bukti" {
		column = "foto_bukti"
	}
	var value string
	err := r.db.QueryRow(
		ctx,
		"SELECT COALESCE("+column+", '') FROM laporan WHERE id_laporan = $1",
		idLaporan,
	).Scan(&value)
	return value, err
}

func (r *LaporanRepository) UpdateStatusWithProgress(
	ctx context.Context,
	idLaporan string,
	idDishub int,
	status string,
	judul string,
	deskripsi string,
) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	// Ambil dan kunci status laporan saat ini.
	var statusLama string
	err = tx.QueryRow(ctx, `
        SELECT status
        FROM laporan
        WHERE id_laporan = $1
        FOR UPDATE
    `, idLaporan).Scan(&statusLama)

	if err != nil {
		return err
	}

	// Aturan transisi status oleh Dishub.
	transisiDiizinkan := false

	switch statusLama {
	case "diterima":
		transisiDiizinkan = status == "diproses"
	case "diproses":
		transisiDiizinkan = status == "selesai"
	}

	if !transisiDiizinkan {
		return fmt.Errorf(
			"transisi status tidak diizinkan: %s -> %s",
			statusLama,
			status,
		)
	}

	// Perbarui status laporan.
	_, err = tx.Exec(ctx, `
        UPDATE laporan
        SET status = $1,
            status_penanganan = CASE
                WHEN $1 = 'diproses' THEN 'dalam_penanganan'
                WHEN $1 = 'selesai' THEN 'selesai_ditangani'
                ELSE status_penanganan
            END,
            tanggal_penanganan = CASE
                WHEN $1 IN ('diproses', 'selesai') THEN COALESCE(tanggal_penanganan, NOW())
                ELSE tanggal_penanganan
            END,
            updated_at = NOW()
        WHERE id_laporan = $2
    `, status, idLaporan)
	if err != nil {
		return err
	}

	// Simpan riwayat progres dari Dishub.
	_, err = tx.Exec(ctx, `
        INSERT INTO progres_laporan (
            id_laporan,
            id_dinas_perhubungan,
            judul,
            deskripsi
        )
        VALUES ($1, $2, $3, $4)
    `, idLaporan, idDishub, judul, deskripsi)
	if err != nil {
		return err
	}

	return tx.Commit(ctx)
}

// MulaiPenanganan mengubah laporan yang sudah diterima menjadi dalam penanganan.
func (r *LaporanRepository) MulaiPenanganan(
	ctx context.Context,
	idLaporan string,
	idDishub int,
) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var status string
	var statusPenanganan *string
	err = tx.QueryRow(ctx, `
		SELECT status, status_penanganan
		FROM laporan
		WHERE id_laporan = $1
		FOR UPDATE
	`, idLaporan).Scan(&status, &statusPenanganan)
	if err != nil {
		return err
	}

	penanganan := ""
	if statusPenanganan != nil {
		penanganan = *statusPenanganan
	}

	if status != "diterima" {
		return fmt.Errorf("laporan harus berstatus diterima, status sekarang: %s", status)
	}
	if penanganan != "" && penanganan != "perlu_penanganan" && penanganan != "dalam_penanganan" {
		return fmt.Errorf("penanganan tidak dapat dimulai dari status %s", penanganan)
	}

	_, err = tx.Exec(ctx, `
		UPDATE laporan
		SET status = 'diproses',
		    status_penanganan = 'dalam_penanganan',
		    tanggal_penanganan = COALESCE(tanggal_penanganan, NOW()),
		    updated_at = NOW()
		WHERE id_laporan = $1
	`, idLaporan)
	if err != nil {
		return err
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO progres_laporan (
			id_laporan,
			id_dinas_perhubungan,
			judul,
			deskripsi
		)
		VALUES ($1, $2, $3, $4)
	`, idLaporan, idDishub,
		"Penanganan dimulai",
		"Petugas Dishub mulai menangani laporan ini.",
	)
	if err != nil {
		return err
	}

	return tx.Commit(ctx)
}

// SimpanBuktiPenanganan menyimpan catatan dan foto bukti perbaikan serta
// otomatis menandai laporan sebagai selesai ditangani dalam satu transaksi
// atomik. Perubahan status hanya terjadi bila penyimpanan foto berhasil.
func (r *LaporanRepository) SimpanBuktiPenanganan(
	ctx context.Context,
	idLaporan string,
	idDishub int,
	catatan string,
	kondisi string,
	foto string,
) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var status string
	var statusPenanganan *string
	var fotoBukti string
	var latitude, longitude float64
	err = tx.QueryRow(ctx, `
		SELECT status, status_penanganan, COALESCE(foto_bukti, ''),
		       latitude, longitude
		FROM laporan
		WHERE id_laporan = $1
		FOR UPDATE
	`, idLaporan).Scan(
		&status,
		&statusPenanganan,
		&fotoBukti,
		&latitude,
		&longitude,
	)
	if err != nil {
		return err
	}

	penanganan := ""
	if statusPenanganan != nil {
		penanganan = *statusPenanganan
	}

	if err := domain.ValidasiUnggahBukti(status, penanganan, fotoBukti); err != nil {
		return err
	}

	_, err = tx.Exec(ctx, `
		UPDATE laporan
		SET status = 'selesai',
		    status_penanganan = 'selesai_ditangani',
		    kondisi_penerangan = $2,
		    catatan_penanganan = $3,
		    foto_bukti = $4,
		    tanggal_penanganan = COALESCE(tanggal_penanganan, NOW()),
		    updated_at = NOW()
		WHERE id_laporan = $1
	`, idLaporan, kondisi, catatan, foto)
	if err != nil {
		return err
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO progres_laporan (
			id_laporan,
			id_dinas_perhubungan,
			judul,
			deskripsi,
			foto_url
		)
		VALUES ($1, $2, $3, $4, $5)
	`, idLaporan, idDishub,
		"Selesai ditangani",
		catatan,
		foto,
	)
	if err != nil {
		return err
	}

	if statusRuas, ok := StatusPeneranganDariKondisiPerbaikan(kondisi); ok {
		diperbarui, err := PerbaruiRuasTerdekatDariLaporan(
			ctx,
			tx,
			longitude,
			latitude,
			statusRuas,
			SumberDataBuktiPenangananDishub,
		)
		if err != nil {
			return err
		}
		if !diperbarui {
			log.Printf(
				"peringatan: bukti penanganan laporan %s tersimpan tetapi tidak ditemukan ruas jalan/OSM di sekitar lokasi",
				idLaporan,
			)
		}
	}

	return tx.Commit(ctx)
}

// SelesaikanPenanganan menyimpan hasil validasi bukti perbaikan.
// selesai=true menutup laporan menjadi selesai ditangani.
func (r *LaporanRepository) SelesaikanPenanganan(
	ctx context.Context,
	idLaporan string,
	idDishub int,
	selesai bool,
	catatan string,
) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var status string
	err = tx.QueryRow(ctx, `
		SELECT status
		FROM laporan
		WHERE id_laporan = $1
		FOR UPDATE
	`, idLaporan).Scan(&status)
	if err != nil {
		return err
	}
	if status != "diproses" && status != "selesai" {
		return fmt.Errorf("laporan harus berstatus diproses, status sekarang: %s", status)
	}

	if selesai {
		_, err = tx.Exec(ctx, `
			UPDATE laporan
			SET status = 'selesai',
			    status_penanganan = 'selesai_ditangani',
			    tanggal_penanganan = COALESCE(tanggal_penanganan, NOW()),
			    updated_at = NOW()
			WHERE id_laporan = $1
		`, idLaporan)
	} else {
		_, err = tx.Exec(ctx, `
			UPDATE laporan
			SET status_penanganan = 'menunggu_verifikasi',
			    updated_at = NOW()
			WHERE id_laporan = $1
		`, idLaporan)
	}
	if err != nil {
		return err
	}

	judul := "Bukti perbaikan belum tervalidasi"
	if selesai {
		judul = "Selesai ditangani"
	}
	if catatan == "" {
		if selesai {
			catatan = "Bukti perbaikan lolos validasi AI. Penerangan jalan sudah ditangani."
		} else {
			catatan = "Bukti perbaikan belum lolos validasi AI. Silakan unggah bukti baru."
		}
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO progres_laporan (
			id_laporan,
			id_dinas_perhubungan,
			judul,
			deskripsi
		)
		VALUES ($1, $2, $3, $4)
	`, idLaporan, idDishub, judul, catatan)
	if err != nil {
		return err
	}

	return tx.Commit(ctx)
}
