package domain

import "time"

type Laporan struct {
	IDLaporan           string      `json:"id_laporan"`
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
	TanggalPenanganan   *time.Time  `json:"tanggal_penanganan,omitempty"`
	TanggalLaporan      time.Time   `json:"tanggal_laporan"`
	UpdatedAt           time.Time   `json:"updated_at"`
	HasilValidasiAI     *ValidasiAI `json:"hasil_validasi_ai,omitempty"`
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

type LaporanDetail struct {
	Laporan       Laporan          `json:"laporan"`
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
