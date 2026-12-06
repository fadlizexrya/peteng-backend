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

	if len([]rune(judul)) < 5 {
		return nil, errors.New("judul artikel minimal 5 karakter")
	}
	if len(judul) > 150 {
		return nil, errors.New("judul artikel maksimal 150 karakter")
	}
	if len([]rune(isi)) < 20 {
		return nil, errors.New("isi artikel minimal 20 karakter")
	}
	if len(isi) > 5000 {
		return nil, errors.New("isi artikel maksimal 5000 karakter")
	}
	if len(lokasi) > 150 {
		return nil, errors.New("lokasi artikel maksimal 150 karakter")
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
