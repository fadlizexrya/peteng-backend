package domain

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

type Laporan struct {
	IDLaporan           string      `json:"id_laporan"`
	NomorLaporan        string      `json:"nomor_laporan"`
	IDWarga             int         `json:"id_warga"`
	Foto                string      `json:"foto"`
	Latitude            float64     `json:"latitude"`
	Longitude           float64     `json:"longitude"`
	KeteranganLokasi    string      `json:"keterangan_lokasi"`
	Kategori            string      `json:"kategori"`
	TingkatKegelapan    int16       `json:"tingkat_kegelapan"`
	Deskripsi           string      `json:"deskripsi"`
	Status              string      `json:"status"`
	StatusPenanganan    string      `json:"status_penanganan"`
	KondisiPenerangan   string      `json:"kondisi_penerangan"`
	CatatanPenanganan   string      `json:"catatan_penanganan"`
	FotoBukti           string      `json:"foto_bukti,omitempty"`
	FotoBuktiURL        string      `json:"foto_bukti_url,omitempty"`
	IDArtikel           string      `json:"id_artikel,omitempty"`
	SudahDipublikasikan bool        `json:"sudah_dipublikasikan"`
	TanggalPenanganan   *time.Time      `json:"tanggal_penanganan,omitempty"`
	TanggalLaporan      time.Time       `json:"tanggal_laporan"`
	UpdatedAt           time.Time       `json:"updated_at"`
	Pelapor             *PelaporRingkas `json:"pelapor,omitempty"`
	HasilValidasiAI     *ValidasiAI     `json:"hasil_validasi_ai,omitempty"`
}

// PelaporRingkas memuat identitas visual minimal pemilik laporan untuk daftar utama Dishub.
type PelaporRingkas struct {
	IDWarga    int    `json:"id_warga"`
	Nama       string `json:"nama"`
	FotoProfil string `json:"foto_profil,omitempty"`
}

type LaporanReq struct {
	Foto             string  `json:"foto"`
	Latitude         float64 `json:"latitude"`
	Longitude        float64 `json:"longitude"`
	KeteranganLokasi string  `json:"keterangan_lokasi"`
	Kategori         string  `json:"kategori"`
	TingkatKegelapan int16   `json:"tingkat_kegelapan"`
	Deskripsi        string  `json:"deskripsi"`
}

// PelaporProfil memuat identitas dasar warga pemilik laporan untuk petugas
// Dishub tanpa menyertakan kredensial atau metadata autentikasi internal.
type PelaporProfil struct {
	IDWarga      int       `json:"id_warga"`
	Nama         string    `json:"nama"`
	Email        string    `json:"email"`
	NomorTelepon string    `json:"nomor_telepon"`
	FotoProfil   string    `json:"foto_profil,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

type LaporanDetail struct {
	Laporan       Laporan          `json:"laporan"`
	Pelapor       *PelaporProfil   `json:"pelapor,omitempty"`
	HasilValidasi *ValidasiAI      `json:"hasil_validasi_ai,omitempty"`
	Progres       []ProgresLaporan `json:"progres"`
}

type UpdateStatusLaporanReq struct {
	Status    string `json:"status"`
	Judul     string `json:"judul"`
	Deskripsi string `json:"deskripsi"`
}

// BuktiPenangananReq adalah isi form bukti perbaikan dari dashboard Dishub.
type BuktiPenangananReq struct {
	CatatanPenanganan string
	KondisiPenerangan string
	FotoBukti         string
}

// HasilPenanganan merangkum apakah bukti perbaikan lolos validasi AI.
type HasilPenanganan struct {
	Selesai           bool   `json:"selesai"`
	Status            string `json:"status"`
	StatusPenanganan  string `json:"status_penanganan"`
	Pesan             string `json:"pesan"`
	KondisiPenerangan string `json:"kondisi_penerangan,omitempty"`
}

// ValidasiUnggahBukti memeriksa apakah laporan boleh menerima bukti
// perbaikan baru. Selain alur normal (diproses), laporan yang sudah selesai
// ditangani tetapi belum punya bukti boleh dilengkapi, dan bukti yang gagal
// divalidasi AI boleh diunggah ulang.
func ValidasiUnggahBukti(status, statusPenanganan, fotoBukti string) error {
	status = strings.TrimSpace(status)
	penanganan := strings.TrimSpace(statusPenanganan)
	bukti := strings.TrimSpace(fotoBukti)

	switch status {
	case "diproses":
		if penanganan != "dalam_penanganan" && penanganan != "menunggu_verifikasi" {
			return fmt.Errorf("bukti tidak dapat diunggah pada status penanganan %s", penanganan)
		}
	case "selesai":
		switch {
		case penanganan == "menunggu_verifikasi":
			// Bukti sebelumnya belum lolos validasi AI; izinkan unggah ulang.
		case (penanganan == "selesai_ditangani" || penanganan == "") && bukti == "":
			// Laporan lama selesai tanpa foto bukti; izinkan dilengkapi.
		default:
			return fmt.Errorf("bukti tidak dapat diunggah pada status penanganan %s", penanganan)
		}
	default:
		return fmt.Errorf("laporan harus berstatus diproses atau selesai, status sekarang: %s", status)
	}
	return nil
}

// ValidasiPublikasiPerbaikan memastikan artikel hanya diterbitkan dari
// laporan yang selesai ditangani dan memiliki foto bukti perbaikan.
func ValidasiPublikasiPerbaikan(status, statusPenanganan, fotoBukti string) error {
	if strings.TrimSpace(status) != "selesai" ||
		strings.TrimSpace(statusPenanganan) != "selesai_ditangani" {
		return errors.New("laporan harus selesai ditangani sebelum dipublikasikan")
	}
	if strings.TrimSpace(fotoBukti) == "" {
		return errors.New("foto bukti perbaikan wajib tersedia sebelum publikasi")
	}
	return nil
}
