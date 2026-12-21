package usecase

import "testing"

func TestPesanStatusLaporanPenanganan(t *testing.T) {
	tests := []struct {
		status   string
		inginTtl string
		inginIsi string
	}{
		{
			status:   "diproses",
			inginTtl: "Laporan Dalam Penanganan",
			inginIsi: "Dishub sudah mulai menangani laporanmu.",
		},
		{
			status:   "selesai",
			inginTtl: "Laporan Selesai Ditangani",
			inginIsi: "Laporanmu sudah selesai ditangani oleh Dishub. Terima kasih sudah membantu!",
		},
	}

	for _, tt := range tests {
		judul, isi := pesanStatusLaporan(tt.status)
		if judul != tt.inginTtl {
			t.Errorf("status %q: judul = %q, ingin %q", tt.status, judul, tt.inginTtl)
		}
		if isi != tt.inginIsi {
			t.Errorf("status %q: isi = %q, ingin %q", tt.status, isi, tt.inginIsi)
		}
	}
}
