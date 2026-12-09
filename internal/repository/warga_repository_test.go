package repository

import (
	"bufio"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func readEnvValue(envPath, key string) string {
	f, err := os.Open(envPath)
	if err != nil {
		return ""
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	var result string
	found := false

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		k, v, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(k) != key || found {
			continue
		}

		result = strings.Trim(strings.TrimSpace(v), `"'`)
		found = true
	}

	if err := scanner.Err(); err != nil {
		return ""
	}

	return result
}

func TestGetPelaporByIDReadOnlyDB(t *testing.T) {
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		dbURL = readEnvValue(filepath.Join("..", "..", ".env"), "DATABASE_URL")
	}
	if dbURL == "" {
		t.Skip("DATABASE_URL tidak tersedia; melewati uji baca database Supabase")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	cfg, err := pgxpool.ParseConfig(dbURL)
	if err != nil {
		t.Skipf("gagal parse config DB: %v", err)
	}
	cfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Skipf("gagal membuat pool DB: %v", err)
	}
	defer pool.Close()

	var idLaporan string
	var idWarga int
	err = pool.QueryRow(ctx, `
		SELECT id_laporan, id_warga
		FROM laporan
		WHERE id_warga IS NOT NULL AND id_warga > 0
		ORDER BY tanggal_laporan DESC
		LIMIT 1
	`).Scan(&idLaporan, &idWarga)
	if err != nil {
		t.Skipf("belum ada baris laporan untuk diuji: %v", err)
	}

	repo := NewWargaRepository(pool)
	pelapor, err := repo.GetPelaporByID(ctx, idWarga)
	if err != nil {
		t.Fatalf("GetPelaporByID(%d) untuk laporan %s gagal: %v", idWarga, idLaporan, err)
	}
	if pelapor.IDWarga != idWarga {
		t.Fatalf("IDWarga mismatch: got %d, want %d", pelapor.IDWarga, idWarga)
	}
	t.Logf("Verified read-only DB pelapor for laporan=%s: id_warga=%d has_nama=%t has_email=%t has_telp=%t created_at=%s",
		idLaporan, pelapor.IDWarga, pelapor.Nama != "", pelapor.Email != "", pelapor.NomorTelepon != "", pelapor.CreatedAt.Format(time.RFC3339))

	ringkasMap, err := repo.GetPelaporRingkasMapByIDs(ctx, []int{idWarga})
	if err != nil {
		t.Fatalf("GetPelaporRingkasMapByIDs(%v) gagal: %v", []int{idWarga}, err)
	}
	ringkas, ok := ringkasMap[idWarga]
	if !ok || ringkas.IDWarga != idWarga {
		t.Fatalf("GetPelaporRingkasMapByIDs missing id_warga=%d: %+v", idWarga, ringkasMap)
	}
	t.Logf("Verified read-only DB pelapor ringkas: id_warga=%d has_nama=%t has_foto=%t",
		ringkas.IDWarga, ringkas.Nama != "", ringkas.FotoProfil != "")
}
