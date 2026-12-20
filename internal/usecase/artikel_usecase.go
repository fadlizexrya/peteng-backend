package usecase

import (
	"context"
	"errors"
	"strings"

	"peteng-backend/internal/domain"
	"peteng-backend/internal/repository"
)

// ArtikelUsecase mengelola informasi jalan Dishub dan menyiarkan
// notifikasi ke semua warga saat artikel baru diterbitkan.
type ArtikelUsecase struct {
	repo     *repository.ArtikelRepository
	notifier *NotifikasiUsecase
}

func NewArtikelUsecase(
	repo *repository.ArtikelRepository,
) *ArtikelUsecase {
	return &ArtikelUsecase{repo: repo}
}

// SetNotifier memasang pengirim notifikasi push.
func (u *ArtikelUsecase) SetNotifier(n *NotifikasiUsecase) {
	u.notifier = n
}

func (u *ArtikelUsecase) DaftarArtikel(
	ctx context.Context,
) ([]domain.Artikel, error) {
	return u.repo.GetAll(ctx)
}

// DaftarArtikelTerkait mengembalikan artikel eksternal (tautan website) yang
// ditambahkan petugas. Dipisahkan dari artikel perbaikan agar halaman
// Publikasi Progres dapat menampilkan keduanya secara terpisah.
func (u *ArtikelUsecase) DaftarArtikelTerkait(
	ctx context.Context,
) ([]domain.Artikel, error) {
	return u.repo.GetTerkait(ctx)
}

func (u *ArtikelUsecase) BuatArtikel(
	ctx context.Context,
	idDishub int,
	req *domain.ArtikelReq,
) (*domain.Artikel, error) {
	normal, err := normalisasiArtikelReq(req)
	if err != nil {
		return nil, err
	}

	item, err := u.repo.Create(ctx, idDishub, normal)
	if err != nil {
		return nil, err
	}

	if u.notifier != nil {
		u.notifier.KirimArtikelBaru(item.IDArtikel, item.Judul)
	}

	return item, nil
}

// normalisasiArtikelReq memvalidasi dan merapikan isian artikel.
func normalisasiArtikelReq(
	req *domain.ArtikelReq,
) (*domain.ArtikelReq, error) {
	if req == nil {
		return nil, errors.New("data artikel wajib diisi")
	}

	judul := strings.TrimSpace(req.Judul)
	isi := strings.TrimSpace(req.Isi)
	lokasi := strings.TrimSpace(req.Lokasi)
	sumberURL := strings.TrimSpace(req.SumberURL)
	kategori := strings.ToUpper(strings.TrimSpace(req.Kategori))

	if judul == "" {
		return nil, errors.New("judul artikel wajib diisi")
	}
	if isi == "" {
		return nil, errors.New("isi artikel wajib diisi")
	}

	switch kategori {
	case "PEKERJAAN", "LALU_LINTAS", "PENGUMUMAN", "KECELAKAAN",
		"KRIMINALITAS", "PJU", "LAINNYA":
	case "":
		kategori = "LAINNYA"
	default:
		return nil, errors.New("kategori artikel tidak valid")
	}

	if sumberURL != "" &&
		!strings.HasPrefix(sumberURL, "http://") &&
		!strings.HasPrefix(sumberURL, "https://") {
		return nil, errors.New("tautan sumber harus diawali http:// atau https://")
	}

	return &domain.ArtikelReq{
		Judul:     judul,
		Kategori:  kategori,
		Lokasi:    lokasi,
		Isi:       isi,
		SumberURL: sumberURL,
	}, nil
}

// PerbaruiArtikel memperbarui artikel yang sudah tersimpan, baik artikel
// perbaikan maupun artikel eksternal, tanpa mengubah relasi laporan maupun
// tanggal terbitnya.
func (u *ArtikelUsecase) PerbaruiArtikel(
	ctx context.Context,
	idArtikel string,
	req *domain.ArtikelReq,
) (*domain.Artikel, error) {
	idArtikel = strings.TrimSpace(idArtikel)
	if idArtikel == "" {
		return nil, errors.New("ID artikel wajib diisi")
	}

	normal, err := normalisasiArtikelReq(req)
	if err != nil {
		return nil, err
	}

	return u.repo.Update(ctx, idArtikel, normal)
}

func (u *ArtikelUsecase) HapusArtikel(
	ctx context.Context,
	idArtikel string,
) error {
	if strings.TrimSpace(idArtikel) == "" {
		return errors.New("ID artikel wajib diisi")
	}
	return u.repo.Delete(ctx, idArtikel)
}

// AmbilFoto mengembalikan byte foto perbaikan untuk disajikan sebagai gambar.
func (u *ArtikelUsecase) AmbilFoto(
	ctx context.Context,
	idArtikel string,
	jenis string,
) ([]byte, string, error) {
	if jenis != "sebelum" && jenis != "sesudah" {
		return nil, "", errors.New("jenis foto harus sebelum atau sesudah")
	}

	foto, err := u.repo.AmbilFoto(ctx, idArtikel, jenis)
	if err != nil {
		return nil, "", err
	}
	if strings.TrimSpace(foto) == "" {
		return nil, "", errors.New("foto artikel tidak tersedia")
	}
	return DecodeStoredPhoto(foto)
}
