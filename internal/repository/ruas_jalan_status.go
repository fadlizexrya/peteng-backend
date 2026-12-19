package repository

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// Status penerangan yang dikenali oleh penilaian navigasi.
const (
	StatusTerang         = "terang"
	StatusRedup          = "redup"
	StatusGelap          = "gelap"
	StatusBelumDiketahui = "belum_diketahui"
)

// Sumber data ruas jalan yang berasal dari laporan/penanganan warga.
const (
	SumberDataLaporanAIValid        = "laporan_ai_valid"
	SumberDataBuktiPenangananDishub = "bukti_penanganan_dishub"
)

// Daftar jenis jalan OSM yang dinilai relevan untuk penerangan jalan.
const highwayRuasJalan = `(
	'residential', 'unclassified', 'service', 'living_street', 'track',
	'tertiary', 'secondary', 'primary', 'trunk', 'motorway',
	'tertiary_link', 'secondary_link', 'primary_link', 'trunk_link',
	'motorway_link'
)`

// Ekspresi SQL untuk mengubah geometri OSM (MultiLineString) menjadi
// LineString 2D sesuai tipe kolom public.ruas_jalan.geom.
const geometriOsmSebagaiLineString = `ST_Force2D(CASE
	WHEN GeometryType(ST_LineMerge(o.geom)) = 'LINESTRING'
		THEN ST_LineMerge(o.geom)
	ELSE ST_GeometryN(o.geom, 1)
END)`

// StatusPeneranganDariLevelAI memetakan tingkat kegelapan hasil AI
// (1 = terang, 2 = redup, 3 = gelap) ke status penerangan ruas jalan.
func StatusPeneranganDariLevelAI(level int16) (string, error) {
	switch level {
	case 1:
		return StatusTerang, nil
	case 2:
		return StatusRedup, nil
	case 3:
		return StatusGelap, nil
	default:
		return "", fmt.Errorf("tingkat kegelapan AI tidak dikenal: %d", level)
	}
}

// StatusPeneranganDariKondisiPerbaikan memetakan kondisi penerangan dari
// bukti penanganan Dishub ke status penerangan ruas jalan.
func StatusPeneranganDariKondisiPerbaikan(kondisi string) (string, bool) {
	switch kondisi {
	case "baik":
		return StatusTerang, true
	case "redup":
		return StatusRedup, true
	case "gelap":
		return StatusGelap, true
	default:
		return "", false
	}
}

// PerbaruiRuasTerdekatDariLaporan memperbarui status penerangan ruas jalan
// terdekat dari titik laporan. Jika belum ada ruas pada tabel ruas_jalan,
// geometri ruas terdekat dari ruas_jalan_osm dipakai untuk membuat baris baru.
func PerbaruiRuasTerdekatDariLaporan(
	ctx context.Context,
	tx pgx.Tx,
	longitude, latitude float64,
	status, sumberData string,
) (bool, error) {
	if status != StatusTerang &&
		status != StatusRedup &&
		status != StatusGelap {
		return false, fmt.Errorf("status penerangan tidak valid: %q", status)
	}

	// Prioritas: perbarui ruas_jalan yang sudah ada dalam radius 15 meter.
	updateTag, err := tx.Exec(ctx, `
		WITH titik AS (
			SELECT ST_Transform(
				ST_SetSRID(ST_MakePoint($1, $2), 4326),
				32749
			) AS geom
		), ruas_terdekat AS (
			SELECT r.id_ruas
			FROM public.ruas_jalan r
			CROSS JOIN titik t
			WHERE ST_DWithin(ST_Transform(r.geom, 32749), t.geom, 15.0)
			ORDER BY ST_Distance(ST_Transform(r.geom, 32749), t.geom)
			LIMIT 1
		)
		UPDATE public.ruas_jalan r
		SET tingkat_penerangan = $3,
		    sumber_data = $4,
		    updated_at = NOW()
		FROM ruas_terdekat t
		WHERE r.id_ruas = t.id_ruas
	`, longitude, latitude, status, sumberData)
	if err != nil {
		return false, fmt.Errorf(
			"gagal memperbarui tingkat penerangan ruas jalan: %w", err,
		)
	}
	if updateTag.RowsAffected() > 0 {
		return true, nil
	}

	// Fallback: buat ruas dari geometri OSM terdekat dalam radius 30 meter.
	insertTag, err := tx.Exec(ctx, `
		WITH titik AS (
			SELECT ST_Transform(
				ST_SetSRID(ST_MakePoint($1, $2), 4326),
				32749
			) AS geom
		), osm_terdekat AS (
			SELECT o.id, o.name, `+geometriOsmSebagaiLineString+` AS geom
			FROM public.ruas_jalan_osm o
			CROSS JOIN titik t
			WHERE o.geom IS NOT NULL
			  AND o.highway IN `+highwayRuasJalan+`
			  AND ST_DWithin(ST_Transform(o.geom, 32749), t.geom, 30.0)
			ORDER BY ST_Distance(ST_Transform(o.geom, 32749), t.geom)
			LIMIT 1
		)
		INSERT INTO public.ruas_jalan (
			osm_id, nama_ruas, geom, tingkat_penerangan, sumber_data, updated_at
		)
		SELECT
			osm_terdekat.id,
			COALESCE(
				NULLIF(BTRIM(osm_terdekat.name), ''),
				'Ruas OSM ' || osm_terdekat.id
			),
			osm_terdekat.geom,
			$3,
			$4,
			NOW()
		FROM osm_terdekat
		ON CONFLICT (osm_id) WHERE osm_id IS NOT NULL
		DO UPDATE SET
			tingkat_penerangan = EXCLUDED.tingkat_penerangan,
			sumber_data = EXCLUDED.sumber_data,
			updated_at = NOW()
	`, longitude, latitude, status, sumberData)
	if err != nil {
		return false, fmt.Errorf(
			"gagal membuat ruas jalan dari OSM terdekat: %w", err,
		)
	}

	return insertTag.RowsAffected() > 0, nil
}

// EnsureSchema menyiapkan kolom dan indeks pendukung pencocokan ruas jalan
// dengan data OSM. Aman dijalankan berulang kali.
func (r *RuasJalanRepository) EnsureSchema(ctx context.Context) error {
	statements := []string{
		`ALTER TABLE public.ruas_jalan ADD COLUMN IF NOT EXISTS osm_id integer`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_ruas_jalan_osm_id
			ON public.ruas_jalan (osm_id) WHERE osm_id IS NOT NULL`,
		`CREATE INDEX IF NOT EXISTS idx_ruas_jalan_geom_32749
			ON public.ruas_jalan USING gist (ST_Transform(geom, 32749))`,
	}
	for _, statement := range statements {
		if _, err := r.db.Exec(ctx, statement); err != nil {
			return fmt.Errorf("gagal menyiapkan skema ruas jalan: %w", err)
		}
	}
	return nil
}
