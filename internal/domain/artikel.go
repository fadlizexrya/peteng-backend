package domain

import "time"

// Artikel adalah informasi jalan yang dipublikasikan petugas Dishub.
// Artikel tampil di aplikasi warga dan memicu notifikasi push ke semua warga.
type Artikel struct {
	IDArtikel     string    `json:"id_artikel"`
	IDDishub      *int      `json:"id_dinas_perhubungan,omitempty"`
	Judul         string    `json:"judul"`
	Kategori      string    `json:"kategori"`
	Lokasi        string    `json:"lokasi"`
	Isi           string    `json:"isi"`
	SumberURL     string    `json:"sumber_url"`
	Sumber        string    `json:"sumber"`
	Perbaikan     bool      `json:"perbaikan"`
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
