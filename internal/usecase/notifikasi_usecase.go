package usecase

import (
	"context"
	"errors"
	"log"
	"strings"
	"time"

	"peteng-backend/internal/notifikasi"
	"peteng-backend/internal/repository"
)

// NotifikasiUsecase mengurus token perangkat warga dan pengiriman
// notifikasi status laporan lewat Firebase Cloud Messaging.
type NotifikasiUsecase struct {
	repo   *repository.NotifikasiRepository
	client *notifikasi.Client
}

func NewNotifikasiUsecase(
	repo *repository.NotifikasiRepository,
	client *notifikasi.Client,
) *NotifikasiUsecase {
	return &NotifikasiUsecase{repo: repo, client: client}
}

// Aktif menandakan pengiriman push siap dipakai.
func (u *NotifikasiUsecase) Aktif() bool {
	return u != nil && u.repo != nil && u.client != nil
}

func (u *NotifikasiUsecase) SimpanToken(
	ctx context.Context,
	idWarga int,
	token string,
	platform string,
) error {
	token = strings.TrimSpace(token)
	if token == "" {
		return errors.New("token perangkat wajib diisi")
	}
	if len(token) > 4096 {
		return errors.New("token perangkat terlalu panjang")
	}
	return u.repo.SimpanToken(ctx, idWarga, token, platform)
}

func (u *NotifikasiUsecase) HapusToken(
	ctx context.Context,
	idWarga int,
) error {
	return u.repo.HapusToken(ctx, idWarga)
}

// KirimStatusLaporan mengirim notifikasi di latar belakang supaya tidak
// memperlambat respons API. Aman dipanggil walau push belum dikonfigurasi.
func (u *NotifikasiUsecase) KirimStatusLaporan(
	idLaporan string,
	status string,
) {
	if !u.Aktif() || strings.TrimSpace(idLaporan) == "" {
		return
	}

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()

		token, err := u.repo.AmbilTokenLaporan(ctx, idLaporan)
		if err != nil {
			log.Printf("notifikasi: token laporan %s tidak ditemukan: %v", idLaporan, err)
			return
		}
		if token == "" {
			return
		}

		judul, isi := pesanStatusLaporan(status)
		err = u.client.Kirim(ctx, token, notifikasi.Pesan{
			Title: judul,
			Body:  isi,
			Data: map[string]string{
				"tipe":       "status_laporan",
				"id_laporan": idLaporan,
				"status":     status,
			},
		})
		if err == nil {
			return
		}

		if errors.Is(err, notifikasi.ErrTokenTidakValid) {
			log.Printf("notifikasi: token laporan %s tidak valid, dihapus", idLaporan)
			if hapusErr := u.repo.HapusTokenNilai(ctx, token); hapusErr != nil {
				log.Printf("notifikasi: gagal menghapus token: %v", hapusErr)
			}
			return
		}

		log.Printf("notifikasi: gagal kirim status %s untuk %s: %v", status, idLaporan, err)
	}()
}

func pesanStatusLaporan(status string) (string, string) {
	switch status {
	case "diproses_ai":
		return "Laporan sedang divalidasi",
			"Foto laporanmu sedang diperiksa oleh AI. Tunggu sebentar ya."
	case "diterima":
		return "Laporan berhasil tervalidasi",
			"Foto laporan berhasil divalidasi AI dan akan ditindaklanjuti Dishub."
	case "ditolak":
		return "Laporan ditolak",
			"Foto laporan belum memenuhi kriteria validasi AI. Silakan kirim ulang dengan foto yang lebih jelas."
	case "gagal_validasi":
		return "Validasi gagal",
			"Validasi teknis gagal. Laporanmu tetap tersimpan dan akan dicoba ulang."
	case "diproses":
		return "Laporan Dalam Penanganan",
			"Dishub sudah mulai menangani laporanmu."
	case "selesai":
		return "Laporan Selesai Ditangani",
			"Laporanmu sudah selesai ditangani oleh Dishub. Terima kasih sudah membantu!"
	default:
		return "Status laporan diperbarui",
			"Status laporanmu sekarang: " + status
	}
}

// KirimArtikelBaru menyiarkan informasi jalan baru ke seluruh warga.
func (u *NotifikasiUsecase) KirimArtikelBaru(idArtikel, judul string) {
	if !u.Aktif() {
		return
	}

	judul = strings.TrimSpace(judul)
	if judul == "" {
		judul = "Informasi jalan baru"
	}

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()

		tokens, err := u.repo.AmbilSemuaToken(ctx)
		if err != nil {
			log.Printf("notifikasi: gagal mengambil token warga: %v", err)
			return
		}
		if len(tokens) == 0 {
			return
		}

		u.kirimKeBanyakToken(ctx, tokens, notifikasi.Pesan{
			Title: "Informasi jalan baru",
			Body:  judul,
			Data: map[string]string{
				"tipe":       "artikel",
				"id_artikel": idArtikel,
			},
		})
	}()
}

// KirimPerbaikanSelesai mengabari pemilik laporan bahwa titik penerangan
// yang dilaporkannya sudah selesai ditangani. Warga lain baru diberi tahu
// saat artikel perbaikan dipublikasikan.
func (u *NotifikasiUsecase) KirimPerbaikanSelesai(idLaporan, lokasi string) {
	if !u.Aktif() || strings.TrimSpace(idLaporan) == "" {
		return
	}
	u.KirimStatusLaporan(idLaporan, "selesai")
}

// KirimArtikelPerbaikan menyiarkan artikel perbaikan yang baru diterbitkan
// ke seluruh warga, termasuk pelapor (pelapor juga warga).
func (u *NotifikasiUsecase) KirimArtikelPerbaikan(
	idArtikel string,
	idLaporan string,
	judul string,
	lokasi string,
) {
	if !u.Aktif() {
		return
	}

	judul = strings.TrimSpace(judul)
	if judul == "" {
		judul = "Perbaikan penerangan jalan"
	}

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()

		tokens, err := u.repo.AmbilSemuaToken(ctx)
		if err != nil {
			log.Printf("notifikasi: gagal mengambil token warga: %v", err)
			return
		}
		if len(tokens) == 0 {
			return
		}

		lokasi = strings.TrimSpace(lokasi)
		isi := "Artikel perbaikan penerangan jalan sudah terbit."
		if lokasi != "" {
			isi = "Perbaikan penerangan jalan di " + lokasi + " sudah terbit di aplikasi PETENG."
		}

		u.kirimKeBanyakToken(ctx, tokens, notifikasi.Pesan{
			Title: "Artikel perbaikan terbit",
			Body:  judul + ". " + isi,
			Data: map[string]string{
				"tipe":       "artikel",
				"id_artikel": idArtikel,
				"id_laporan": idLaporan,
			},
		})
	}()
}

// kirimKeBanyakToken mengirim satu pesan ke daftar token dan membersihkan
// token yang sudah tidak berlaku.
func (u *NotifikasiUsecase) kirimKeBanyakToken(
	ctx context.Context,
	tokens []string,
	pesan notifikasi.Pesan,
) {
	for _, token := range tokens {
		err := u.client.Kirim(ctx, token, pesan)
		if err == nil {
			continue
		}
		if errors.Is(err, notifikasi.ErrTokenTidakValid) {
			if hapusErr := u.repo.HapusTokenNilai(ctx, token); hapusErr != nil {
				log.Printf("notifikasi: gagal menghapus token tidak valid: %v", hapusErr)
			}
			continue
		}
		log.Printf("notifikasi: gagal menyiarkan pesan: %v", err)
	}
}
