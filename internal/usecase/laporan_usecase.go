package usecase

import (
	"context"
	"errors"
	"log"
	"strings"
	"time"

	"peteng-backend/internal/domain"
	"peteng-backend/internal/repository"

	"github.com/jackc/pgx/v5"
)

// WargaPelaporReader membaca profil dasar warga pemilik laporan untuk detail Dishub.
type WargaPelaporReader interface {
	GetPelaporByID(ctx context.Context, idWarga int) (*domain.PelaporProfil, error)
	GetPelaporRingkasMapByIDs(ctx context.Context, ids []int) (map[int]domain.PelaporRingkas, error)
}

type LaporanUsecase struct {
	laporanRepo  *repository.LaporanRepository
	progresRepo  *repository.ProgresLaporanRepository
	validasiRepo *repository.ValidasiAIRepository
	artikelRepo  *repository.ArtikelRepository
	wargaRepo    WargaPelaporReader
	validasiAI   *ValidasiAIUsecase
	aiClient     AIServiceClient
	notifier     *NotifikasiUsecase
}

// SetWargaRepo memasang repositori warga agar detail laporan Dishub dapat
// menampilkan profil pelapor berdasarkan id_warga.
func (u *LaporanUsecase) SetWargaRepo(repo WargaPelaporReader) {
	u.wargaRepo = repo
}

// SetNotifier memasang pengirim notifikasi push untuk perubahan status.
func (u *LaporanUsecase) SetNotifier(n *NotifikasiUsecase) {
	u.notifier = n
}

// SetArtikelRepo memasang repositori artikel agar laporan yang selesai bisa
// dipublikasikan menjadi artikel perbaikan.
func (u *LaporanUsecase) SetArtikelRepo(repo *repository.ArtikelRepository) {
	u.artikelRepo = repo
}

func NewLaporanUsecase(
	laporanRepo *repository.LaporanRepository,
	progresRepo *repository.ProgresLaporanRepository,
	validasiAI ...*ValidasiAIUsecase,
) *LaporanUsecase {
	u := &LaporanUsecase{
		laporanRepo: laporanRepo,
		progresRepo: progresRepo,
	}
	if len(validasiAI) > 0 {
		u.validasiAI = validasiAI[0]
		u.validasiRepo = validasiAI[0].repo
		u.aiClient = validasiAI[0].aiClient
	}
	return u
}

func (u *LaporanUsecase) BuatLaporan(
	ctx context.Context,
	idWarga int,
	req *domain.LaporanReq,
) (*domain.Laporan, error) {
	if req.TingkatKegelapan < 1 || req.TingkatKegelapan > 3 {
		return nil, errors.New(
			"tingkat_kegelapan harus bernilai 1, 2, atau 3",
		)
	}

	switch req.Kategori {
	case "pju_mati_total",
		"pju_redup_kedip",
		"tiang_roboh_rusak",
		"belum_ada_jaringan",
		"lainnya":
	default:
		return nil, errors.New("kategori laporan tidak valid")
	}

	if req.Foto == "" {
		return nil, errors.New("foto wajib diisi")
	}
	if req.KeteranganLokasi == "" {
		return nil, errors.New("keterangan_lokasi wajib diisi")
	}
	if req.Deskripsi == "" {
		return nil, errors.New("deskripsi wajib diisi")
	}
	if req.Latitude < -90 || req.Latitude > 90 {
		return nil, errors.New("latitude tidak valid")
	}
	if req.Longitude < -180 || req.Longitude > 180 {
		return nil, errors.New("longitude tidak valid")
	}

	laporan := &domain.Laporan{
		IDWarga:          idWarga,
		Foto:             req.Foto,
		Latitude:         req.Latitude,
		Longitude:        req.Longitude,
		KeteranganLokasi: req.KeteranganLokasi,
		Kategori:         req.Kategori,
		TingkatKegelapan: req.TingkatKegelapan,
		Deskripsi:        req.Deskripsi,
	}

	if err := u.laporanRepo.CreateWithProgress(ctx, laporan); err != nil {
		return nil, err
	}

	if u.validasiAI != nil {
		// Process after returning the successful report response. If AI is
		// unavailable, keep the report and expose a retryable failed status.
		go func(id string) {
			ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			defer cancel()
			if err := u.validasiAI.ProsesValidasiAI(ctx, id, u.laporanRepo); err != nil {
				log.Printf("validasi AI laporan %s gagal: %v", id, err)
			}
		}(laporan.IDLaporan)
	}

	return laporan, nil
}

func (u *LaporanUsecase) DaftarLaporanWarga(
	ctx context.Context,
	idWarga int,
) ([]domain.Laporan, error) {
	laporans, err := u.laporanRepo.GetByWargaID(ctx, idWarga)
	if err != nil {
		return nil, err
	}
	if err := u.attachAIResults(ctx, laporans); err != nil {
		return nil, err
	}
	return laporans, nil
}

func (u *LaporanUsecase) attachAIResults(ctx context.Context, laporans []domain.Laporan) error {
	if u.validasiRepo == nil || len(laporans) == 0 {
		return nil
	}
	ids := make([]string, 0, len(laporans))
	seen := make(map[string]struct{}, len(laporans))
	for i := range laporans {
		id := laporans[i].IDLaporan
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return nil
	}
	hasilMap, err := u.validasiRepo.GetTerbaruMapByIDs(ctx, ids)
	if err != nil {
		return err
	}
	for i := range laporans {
		if hasil, ok := hasilMap[laporans[i].IDLaporan]; ok {
			laporans[i].HasilValidasiAI = hasil
		}
	}
	return nil
}

func (u *LaporanUsecase) attachAIResultsRingkas(
	ctx context.Context,
	laporans []domain.LaporanRingkas,
) error {
	if u.validasiRepo == nil || len(laporans) == 0 {
		return nil
	}
	ids := make([]string, 0, len(laporans))
	seen := make(map[string]struct{}, len(laporans))
	for i := range laporans {
		id := laporans[i].IDLaporan
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return nil
	}
	hasilMap, err := u.validasiRepo.GetTerbaruRingkasMapByIDs(ctx, ids)
	if err != nil {
		return err
	}
	for i := range laporans {
		if hasil, ok := hasilMap[laporans[i].IDLaporan]; ok {
			laporans[i].HasilValidasiAI = hasil
		}
	}
	return nil
}

func (u *LaporanUsecase) DetailLaporanWarga(
	ctx context.Context,
	idWarga int,
	idLaporan string,
) (*domain.LaporanDetail, error) {
	laporan, err := u.laporanRepo.GetByIDAndWargaID(
		ctx,
		idLaporan,
		idWarga,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, pgx.ErrNoRows
		}
		return nil, err
	}

	progres, err := u.progresRepo.GetByLaporanID(
		ctx,
		laporan.IDLaporan,
	)
	if err != nil {
		return nil, err
	}

	if u.validasiRepo != nil {
		hasil, err := u.validasiRepo.GetTerbaru(ctx, laporan.IDLaporan)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		laporan.HasilValidasiAI = hasil
	}
	detail := &domain.LaporanDetail{
		Laporan:       *laporan,
		HasilValidasi: laporan.HasilValidasiAI,
		Progres:       progres,
	}
	return detail, nil
}

func (u *LaporanUsecase) DetailLaporanDishub(
	ctx context.Context,
	idLaporan string,
) (*domain.LaporanDetail, error) {
	laporan, err := u.laporanRepo.GetByID(ctx, idLaporan)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, pgx.ErrNoRows
		}
		return nil, err
	}

	progres, err := u.progresRepo.GetByLaporanID(ctx, laporan.IDLaporan)
	if err != nil {
		return nil, err
	}
	if u.validasiRepo != nil {
		hasil, err := u.validasiRepo.GetTerbaru(ctx, laporan.IDLaporan)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		laporan.HasilValidasiAI = hasil
	}

	var pelapor *domain.PelaporProfil
	if u.wargaRepo != nil && laporan.IDWarga > 0 {
		p, err := u.wargaRepo.GetPelaporByID(ctx, laporan.IDWarga)
		if err != nil && !errors.Is(err, repository.ErrNotFound) && !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		if err == nil {
			pelapor = p
		}
	}

	return &domain.LaporanDetail{
		Laporan:       *laporan,
		Pelapor:       pelapor,
		HasilValidasi: laporan.HasilValidasiAI,
		Progres:       progres,
	}, nil
}

func (u *LaporanUsecase) DaftarSemuaLaporan(
	ctx context.Context,
) ([]domain.Laporan, error) {
	laporans, err := u.laporanRepo.GetAll(ctx)
	if err != nil {
		return nil, err
	}
	if err := u.attachPelaporRingkas(ctx, laporans); err != nil {
		return nil, err
	}
	if u.validasiRepo == nil {
		return laporans, nil
	}
	if err := u.attachAIResults(ctx, laporans); err != nil {
		return nil, err
	}
	return laporans, nil
}

// DaftarLaporanRingkas mengambil daftar laporan Dishub dalam bentuk ringkas:
// tanpa foto Base64, tanpa duplikasi foto_bukti_url, dan dengan hasil validasi
// AI yang diambil secara batch. Pagination/filter bersifat opsional.
func (u *LaporanUsecase) DaftarLaporanRingkas(
	ctx context.Context,
	params domain.LaporanListParams,
) ([]domain.LaporanRingkas, domain.LaporanListMeta, error) {
	if params.Page < 1 {
		params.Page = 1
	}
	if params.Limit < 0 {
		params.Limit = 0
	}

	laporans, err := u.laporanRepo.ListRingkas(ctx, params)
	if err != nil {
		return nil, domain.LaporanListMeta{}, err
	}
	if err := u.attachAIResultsRingkas(ctx, laporans); err != nil {
		return nil, domain.LaporanListMeta{}, err
	}

	hasFilter := strings.TrimSpace(params.Search) != "" ||
		(strings.TrimSpace(params.Kategori) != "" && !strings.EqualFold(strings.TrimSpace(params.Kategori), "semua")) ||
		(strings.TrimSpace(params.Status) != "" && !strings.EqualFold(strings.TrimSpace(params.Status), "semua"))

	var stats domain.LaporanStats
	total := len(laporans)

	if hasFilter || params.Limit > 0 {
		if hasFilter {
			total, err = u.laporanRepo.CountRingkas(ctx, params)
			if err != nil {
				return nil, domain.LaporanListMeta{}, err
			}
		}
		stats, err = u.laporanRepo.GetLaporanStats(ctx)
		if err != nil {
			return nil, domain.LaporanListMeta{}, err
		}
		if !hasFilter {
			total = stats.Total
		}
	} else {
		stats = hitungStatsLaporanRingkas(laporans)
	}

	meta := domain.LaporanListMeta{
		Total:      total,
		Page:       params.Page,
		Limit:      params.Limit,
		TotalPages: 1,
		HasMore:    false,
		Stats:      stats,
	}
	if params.Limit > 0 {
		meta.TotalPages = (total + params.Limit - 1) / params.Limit
		if meta.TotalPages < 1 {
			meta.TotalPages = 1
		}
		meta.HasMore = params.Page*params.Limit < total
	}

	return laporans, meta, nil
}

func hitungStatsLaporanRingkas(laporans []domain.LaporanRingkas) domain.LaporanStats {
	stats := domain.LaporanStats{Total: len(laporans)}
	for i := range laporans {
		switch laporans[i].Status {
		case "diajukan", "diproses_ai":
			stats.MenungguValidasi++
		case "diproses":
			stats.DalamPenanganan++
		case "selesai":
			stats.SelesaiDitangani++
		case "ditolak":
			stats.TidakValid++
		}
	}
	return stats
}

// AmbilFotoLaporan mengambil foto laporan/bukti sebagai byte gambar.
func (u *LaporanUsecase) AmbilFotoLaporan(
	ctx context.Context,
	idLaporan string,
	jenis string,
) ([]byte, string, error) {
	if strings.TrimSpace(idLaporan) == "" {
		return nil, "", errors.New("id laporan wajib diisi")
	}
	raw, err := u.laporanRepo.GetFotoLaporan(ctx, idLaporan, jenis)
	if err != nil {
		return nil, "", err
	}
	if strings.TrimSpace(raw) == "" {
		return nil, "", pgx.ErrNoRows
	}
	return DecodeStoredPhoto(raw)
}

func (u *LaporanUsecase) attachPelaporRingkas(ctx context.Context, laporans []domain.Laporan) error {
	if u.wargaRepo == nil || len(laporans) == 0 {
		return nil
	}
	seen := make(map[int]struct{})
	ids := make([]int, 0)
	for i := range laporans {
		id := laporans[i].IDWarga
		if id <= 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return nil
	}
	pelaporMap, err := u.wargaRepo.GetPelaporRingkasMapByIDs(ctx, ids)
	if err != nil {
		return err
	}
	for i := range laporans {
		if p, ok := pelaporMap[laporans[i].IDWarga]; ok {
			copyP := p
			laporans[i].Pelapor = &copyP
		}
	}
	return nil
}

func (u *LaporanUsecase) UpdateStatusLaporanDishub(
	ctx context.Context,
	idLaporan string,
	idDishub int,
	req *domain.UpdateStatusLaporanReq,
) error {
	switch req.Status {
	case "diterima", "ditolak", "diproses", "selesai":
	default:
		return errors.New("status laporan tidak valid")
	}

	if req.Judul == "" {
		return errors.New("judul progres wajib diisi")
	}

	if req.Deskripsi == "" {
		return errors.New("deskripsi progres wajib diisi")
	}

	// Jalur lama tetap dipertahankan untuk kompatibilitas, tetapi status
	// selesai tidak boleh ditetapkan manual tanpa bukti perbaikan.
	// Penyelesaian normal memakai SimpanBuktiPenanganan.
	if req.Status == "selesai" {
		laporan, err := u.laporanRepo.GetByID(ctx, idLaporan)
		if err != nil {
			return err
		}
		if strings.TrimSpace(laporan.FotoBukti) == "" ||
			strings.TrimSpace(laporan.StatusPenanganan) != "selesai_ditangani" {
			return errors.New(
				"laporan harus memiliki bukti perbaikan sebelum diselesaikan",
			)
		}
	}

	if err := u.laporanRepo.UpdateStatusWithProgress(
		ctx,
		idLaporan,
		idDishub,
		req.Status,
		req.Judul,
		req.Deskripsi,
	); err != nil {
		return err
	}

	if req.Status == "selesai" {
		lokasi := ""
		if laporan, err := u.laporanRepo.GetByID(ctx, idLaporan); err == nil {
			lokasi = laporan.KeteranganLokasi
		}
		u.notifier.KirimPerbaikanSelesai(idLaporan, lokasi)
		return nil
	}

	u.notifier.KirimStatusLaporan(idLaporan, req.Status)
	return nil
}

// MulaiPenanganan membuka penanganan Dishub untuk laporan yang sudah
// tervalidasi AI.
func (u *LaporanUsecase) MulaiPenanganan(
	ctx context.Context,
	idLaporan string,
	idDishub int,
) error {
	if err := u.laporanRepo.MulaiPenanganan(ctx, idLaporan, idDishub); err != nil {
		return err
	}
	u.notifier.KirimStatusLaporan(idLaporan, "diproses")
	return nil
}

// SimpanBuktiPenanganan menyimpan bukti perbaikan dari petugas Dishub tanpa
// melalui validasi AI. Setelah penyimpanan foto berhasil, status laporan
// otomatis berubah menjadi selesai ditangani dan notifikasi dikirim ke pelapor.
func (u *LaporanUsecase) SimpanBuktiPenanganan(
	ctx context.Context,
	idLaporan string,
	idDishub int,
	req *domain.BuktiPenangananReq,
) (*domain.HasilPenanganan, error) {
	if req == nil {
		return nil, errors.New("data bukti penanganan wajib diisi")
	}

	catatan := strings.TrimSpace(req.CatatanPenanganan)
	if catatan == "" {
		return nil, errors.New("catatan penanganan wajib diisi")
	}

	kondisi := req.KondisiPenerangan
	switch kondisi {
	case "gelap", "redup", "baik", "belum_diketahui":
	default:
		return nil, errors.New("kondisi penerangan tidak valid")
	}

	if req.FotoBukti == "" {
		return nil, errors.New("foto bukti wajib diisi")
	}

	laporan, err := u.laporanRepo.GetByID(ctx, idLaporan)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(laporan.IDArtikel) != "" {
		return nil, errors.New("bukti perbaikan tidak dapat diunggah setelah artikel dipublikasikan")
	}

	if _, _, err := DecodeStoredPhoto(req.FotoBukti); err != nil {
		return nil, err
	}

	if err := u.laporanRepo.SimpanBuktiPenanganan(
		ctx,
		idLaporan,
		idDishub,
		catatan,
		kondisi,
		req.FotoBukti,
	); err != nil {
		return nil, err
	}

	u.notifier.KirimPerbaikanSelesai(idLaporan, laporan.KeteranganLokasi)
	return &domain.HasilPenanganan{
		Selesai:           true,
		Status:            "selesai",
		StatusPenanganan:  "selesai_ditangani",
		Pesan:             "Bukti perbaikan berhasil disimpan. Status laporan diperbarui menjadi Selesai Ditangani.",
		KondisiPenerangan: kondisi,
	}, nil
}

// PublikasikanPerbaikan menerbitkan artikel dari laporan yang sudah selesai
// ditangani dan memiliki foto bukti. Aman dipanggil ulang (idempoten).
func (u *LaporanUsecase) PublikasikanPerbaikan(
	ctx context.Context,
	idLaporan string,
	idDishub int,
	req *domain.PublikasiPerbaikanReq,
) (*domain.Artikel, error) {
	if u.artikelRepo == nil {
		return nil, errors.New("publikasi artikel belum tersedia")
	}
	if req == nil {
		return nil, errors.New("data publikasi wajib diisi")
	}

	laporan, err := u.laporanRepo.GetByID(ctx, idLaporan)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(laporan.KeteranganLokasi) == "" {
		return nil, errors.New("lokasi laporan wajib tersedia sebelum publikasi")
	}

	if err := domain.ValidasiPublikasiPerbaikan(
		laporan.Status,
		laporan.StatusPenanganan,
		laporan.FotoBukti,
	); err != nil {
		return nil, err
	}

	normal, err := normalisasiArtikelReq(&domain.ArtikelReq{
		Judul:    req.Judul,
		Kategori: "PJU",
		Lokasi:   laporan.KeteranganLokasi,
		Isi:      req.Isi,
	})
	if err != nil {
		return nil, err
	}

	item, created, err := u.artikelRepo.CreateRepair(
		ctx,
		idDishub,
		idLaporan,
		normal,
	)
	if err != nil {
		return nil, err
	}

	// Notifikasi hanya dikirim sekali, saat artikel benar-benar baru terbit.
	if created && u.notifier != nil {
		u.notifier.KirimArtikelPerbaikan(
			item.IDArtikel,
			idLaporan,
			item.Judul,
			item.Lokasi,
		)
	}

	return item, nil
}

// VerifikasiBuktiPenanganan menjadi jalur manual bila validasi AI perlu
// diputuskan petugas.
func (u *LaporanUsecase) VerifikasiBuktiPenanganan(
	ctx context.Context,
	idLaporan string,
	idDishub int,
	hasil string,
	catatan string,
) error {
	if hasil != "valid" && hasil != "tidak_valid" {
		return errors.New("hasil verifikasi harus valid atau tidak_valid")
	}

	laporan, err := u.laporanRepo.GetByID(ctx, idLaporan)
	if err != nil {
		return err
	}

	selesai := hasil == "valid"
	if err := u.laporanRepo.SelesaikanPenanganan(
		ctx,
		idLaporan,
		idDishub,
		selesai,
		catatan,
	); err != nil {
		return err
	}

	if selesai {
		u.notifier.KirimPerbaikanSelesai(idLaporan, laporan.KeteranganLokasi)
	}
	return nil
}
