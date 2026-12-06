package domain

import "testing"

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
