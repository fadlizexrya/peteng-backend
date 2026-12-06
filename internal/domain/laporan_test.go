package domain

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestValidasiUnggahBukti(t *testing.T) {
	tests := []struct {
		name             string
		status           string
		statusPenanganan string
		fotoBukti        string
		wantErr          bool
	}{
		{
			name:             "diproses dalam penanganan tanpa bukti",
			status:           "diproses",
			statusPenanganan: "dalam_penanganan",
			wantErr:          false,
		},
		{
			name:             "diproses menunggu verifikasi untuk unggah ulang",
			status:           "diproses",
			statusPenanganan: "menunggu_verifikasi",
			fotoBukti:        "base64",
			wantErr:          false,
		},
		{
			name:             "diproses tanpa status penanganan ditolak",
			status:           "diproses",
			statusPenanganan: "",
			wantErr:          true,
		},
		{
			name:             "selesai tanpa bukti boleh dilengkapi",
			status:           "selesai",
			statusPenanganan: "selesai_ditangani",
			wantErr:          false,
		},
		{
			name:             "selesai tanpa status penanganan dan tanpa bukti boleh dilengkapi",
			status:           "selesai",
			statusPenanganan: "",
			wantErr:          false,
		},
		{
			name:             "selesai bukti gagal validasi boleh diunggah ulang",
			status:           "selesai",
			statusPenanganan: "menunggu_verifikasi",
			fotoBukti:        "base64-lama",
			wantErr:          false,
		},
		{
			name:             "selesai dengan bukti valid tidak bisa diubah",
			status:           "selesai",
			statusPenanganan: "selesai_ditangani",
			fotoBukti:        "base64-valid",
			wantErr:          true,
		},
		{
			name:             "selesai dengan status penanganan lain ditolak",
			status:           "selesai",
			statusPenanganan: "dalam_penanganan",
			wantErr:          true,
		},
		{
			name:             "status diterima tidak boleh unggah bukti",
			status:           "diterima",
			statusPenanganan: "perlu_penanganan",
			wantErr:          true,
		},
		{
			name:    "status ditolak tidak boleh unggah bukti",
			status:  "ditolak",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidasiUnggahBukti(tt.status, tt.statusPenanganan, tt.fotoBukti)
			if (err != nil) != tt.wantErr {
				t.Fatalf("ValidasiUnggahBukti(%q, %q, %q) error = %v, wantErr %v",
					tt.status, tt.statusPenanganan, tt.fotoBukti, err, tt.wantErr)
			}
		})
	}
}

func TestValidasiPublikasiPerbaikan(t *testing.T) {
	tests := []struct {
		name             string
		status           string
		statusPenanganan string
		fotoBukti        string
		wantErr          bool
	}{
		{
			name:             "selesai ditangani dengan bukti boleh terbit",
			status:           "selesai",
			statusPenanganan: "selesai_ditangani",
			fotoBukti:        "base64-valid",
			wantErr:          false,
		},
		{
			name:             "selesai ditangani tanpa bukti ditolak",
			status:           "selesai",
			statusPenanganan: "selesai_ditangani",
			fotoBukti:        "",
			wantErr:          true,
		},
		{
			name:             "selesai menunggu verifikasi ditolak",
			status:           "selesai",
			statusPenanganan: "menunggu_verifikasi",
			fotoBukti:        "base64-lama",
			wantErr:          true,
		},
		{
			name:             "diproses dengan bukti ditolak",
			status:           "diproses",
			statusPenanganan: "dalam_penanganan",
			fotoBukti:        "base64",
			wantErr:          true,
		},
		{
			name:             "diterima ditolak",
			status:           "diterima",
			statusPenanganan: "perlu_penanganan",
			fotoBukti:        "base64",
			wantErr:          true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidasiPublikasiPerbaikan(tt.status, tt.statusPenanganan, tt.fotoBukti)
			if (err != nil) != tt.wantErr {
				t.Fatalf("ValidasiPublikasiPerbaikan(%q, %q, %q) error = %v, wantErr %v",
					tt.status, tt.statusPenanganan, tt.fotoBukti, err, tt.wantErr)
			}
		})
	}
}

func TestPelaporProfilJSONNoSensitiveFields(t *testing.T) {
	detail := LaporanDetail{
		Laporan: Laporan{IDLaporan: "lap-1", IDWarga: 7},
		Pelapor: &PelaporProfil{
			IDWarga:      7,
			Nama:         "Warga Uji",
			Email:        "warga@example.com",
			NomorTelepon: "08123456789",
			CreatedAt:    time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
		},
	}

	raw, err := json.Marshal(detail)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}

	body := string(raw)
	for _, forbidden := range []string{"password", "password_email", "verification_token", "google_id"} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("serialized LaporanDetail must not contain %q: %s", forbidden, body)
		}
	}
	for _, expected := range []string{`"pelapor"`, `"id_warga":7`, `"nama":"Warga Uji"`, `"email":"warga@example.com"`, `"nomor_telepon":"08123456789"`} {
		if !strings.Contains(body, expected) {
			t.Fatalf("serialized LaporanDetail missing %s: %s", expected, body)
		}
	}
}
