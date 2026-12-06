package domain

import "time"

// Artikel adalah artikel perbaikan yang dipublikasikan petugas Dishub
// dari laporan warga yang sudah selesai ditangani.
// Artikel tampil di aplikasi warga dan memicu notifikasi push ke semua warga.
type Artikel struct {
	IDArtikel     string    `json:"id_artikel"`
	IDDishub      *int      `json:"id_dinas_perhubungan,omitempty"`
	IDLaporan     string    `json:"id_laporan,omitempty"`
	NomorLaporan  string    `json:"nomor_laporan,omitempty"`
	Judul         string    `json:"judul"`
	Kategori      string    `json:"kategori"`
	Lokasi        string    `json:"lokasi"`
	Isi           string    `json:"isi"`
	SumberURL     string    `json:"sumber_url"`
	Sumber        string    `json:"sumber"`
	Perbaikan     bool      `json:"perbaikan"`
	GambarSebelum string    `json:"gambar_sebelum,omitempty"`
	Gambar        string    `json:"gambar,omitempty"`
	TanggalTerbit time.Time `json:"tanggal_terbit"`
	CreatedAt     time.Time `json:"created_at"`
}

type ArtikelReq struct {
	Judul     string `json:"judul"`
	Kategori  string `json:"kategori"`
	Lokasi    string `json:"lokasi"`
	Isi       string `json:"isi"`
	SumberURL string `json:"sumber_url"`
}

// PublikasiPerbaikanReq adalah isi form publikasi artikel perbaikan dari
// laporan warga yang sudah selesai ditangani.
type PublikasiPerbaikanReq struct {
	Judul string `json:"judul"`
	Isi   string `json:"isi"`
}
