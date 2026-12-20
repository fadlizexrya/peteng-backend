package http

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"peteng-backend/internal/domain"
	"peteng-backend/internal/middleware"
	"peteng-backend/internal/usecase"
)

type LaporanHandler struct {
	usecase *usecase.LaporanUsecase
}

func NewLaporanHandler(
	u *usecase.LaporanUsecase,
) *LaporanHandler {
	return &LaporanHandler{
		usecase: u,
	}
}

// POST /api/warga/laporan
func (h *LaporanHandler) Create(
	w http.ResponseWriter,
	r *http.Request,
) {
	userIDValue := r.Context().Value(middleware.UserIDKey)

	userID, ok := userIDValue.(int)
	if !ok {
		http.Error(
			w,
			"ID warga tidak ditemukan dari token",
			http.StatusUnauthorized,
		)
		return
	}

	var req domain.LaporanReq

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(
			w,
			"Format request salah",
			http.StatusBadRequest,
		)
		return
	}

	laporan, err := h.usecase.BuatLaporan(
		r.Context(),
		userID,
		&req,
	)
	if err != nil {
		http.Error(
			w,
			err.Error(),
			http.StatusBadRequest,
		)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)

	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":  "sukses",
		"message": "Laporan berhasil dikirim",
		"data":    laporan,
	})
}

// GET /api/warga/laporan
func (h *LaporanHandler) GetMyReports(
	w http.ResponseWriter,
	r *http.Request,
) {
	userIDValue := r.Context().Value(middleware.UserIDKey)

	userID, ok := userIDValue.(int)
	if !ok {
		http.Error(
			w,
			"ID warga tidak ditemukan dari token",
			http.StatusUnauthorized,
		)
		return
	}

	laporans, err := h.usecase.DaftarLaporanWarga(
		r.Context(),
		userID,
	)
	if err != nil {
		http.Error(
			w,
			"Gagal mengambil daftar laporan",
			http.StatusInternalServerError,
		)
		return
	}

	w.Header().Set("Content-Type", "application/json")

	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":  "sukses",
		"message": "Daftar laporan berhasil diambil",
		"data":    laporans,
	})
}

// GET /api/warga/laporan/{id_laporan}
func (h *LaporanHandler) GetDetail(
	w http.ResponseWriter,
	r *http.Request,
) {
	userIDValue := r.Context().Value(middleware.UserIDKey)

	userID, ok := userIDValue.(int)
	if !ok {
		http.Error(
			w,
			"ID warga tidak ditemukan dari token",
			http.StatusUnauthorized,
		)
		return
	}

	idLaporan := chi.URLParam(r, "id_laporan")
	if idLaporan == "" {
		http.Error(
			w,
			"ID laporan wajib diisi",
			http.StatusBadRequest,
		)
		return
	}

	detail, err := h.usecase.DetailLaporanWarga(
		r.Context(),
		userID,
		idLaporan,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			http.Error(
				w,
				"Laporan tidak ditemukan",
				http.StatusNotFound,
			)
			return
		}

		http.Error(
			w,
			"Gagal mengambil detail laporan",
			http.StatusInternalServerError,
		)
		return
	}

	w.Header().Set("Content-Type", "application/json")

	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":  "sukses",
		"message": "Detail laporan berhasil diambil",
		"data":    detail,
	})
}

// GET /api/dinas/laporan/{id_laporan}
func (h *LaporanHandler) GetDetailDishub(
	w http.ResponseWriter,
	r *http.Request,
) {
	idLaporan := chi.URLParam(r, "id_laporan")

	detail, err := h.usecase.DetailLaporanDishub(r.Context(), idLaporan)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeJSONError(w, http.StatusNotFound, "Laporan tidak ditemukan")
			return
		}
		log.Printf("gagal mengambil detail laporan %s: %v", idLaporan, err)
		writeJSONError(w, http.StatusInternalServerError, "Gagal mengambil detail laporan")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":  "sukses",
		"message": "Detail laporan berhasil diambil",
		"data":    detail,
	})
}

func parseLaporanListParams(r *http.Request) (domain.LaporanListParams, error) {
	query := r.URL.Query()
	params := domain.LaporanListParams{
		Page:     1,
		Search:   strings.TrimSpace(query.Get("search")),
		Kategori: strings.TrimSpace(query.Get("kategori")),
		Status:   strings.TrimSpace(query.Get("status")),
		Order:    strings.TrimSpace(query.Get("sort")),
	}
	if params.Order == "" {
		params.Order = strings.TrimSpace(query.Get("order"))
	}
	if params.Order != "" && params.Order != "newest" && params.Order != "oldest" {
		return params, errors.New("parameter sort harus newest atau oldest")
	}

	if rawPage := strings.TrimSpace(query.Get("page")); rawPage != "" {
		page, err := strconv.Atoi(rawPage)
		if err != nil || page < 1 {
			return params, errors.New("parameter page harus bilangan bulat positif")
		}
		params.Page = page
	}
	if rawLimit := strings.TrimSpace(query.Get("limit")); rawLimit != "" {
		limit, err := strconv.Atoi(rawLimit)
		if err != nil || limit < 1 || limit > 500 {
			return params, errors.New("parameter limit harus bernilai 1 sampai 500")
		}
		params.Limit = limit
	}
	return params, nil
}

// GET /api/dinas/laporan
func (h *LaporanHandler) GetAllForDishub(
	w http.ResponseWriter,
	r *http.Request,
) {
	params, err := parseLaporanListParams(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	laporans, meta, err := h.usecase.DaftarLaporanRingkas(r.Context(), params)
	if err != nil {
		log.Printf("gagal mengambil daftar laporan untuk dishub: %v", err)

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)

		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"status":  "gagal",
			"message": "Gagal mengambil daftar laporan",
		})
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)

	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":  "sukses",
		"message": "Daftar laporan berhasil diambil",
		"data":    laporans,
		"meta":    meta,
	})
}

// GET /api/dinas/laporan/{id_laporan}/foto
func (h *LaporanHandler) GetFotoLaporan(
	w http.ResponseWriter,
	r *http.Request,
) {
	h.serveFotoLaporan(w, r, "foto")
}

// GET /api/dinas/laporan/{id_laporan}/foto-bukti
func (h *LaporanHandler) GetFotoBuktiLaporan(
	w http.ResponseWriter,
	r *http.Request,
) {
	h.serveFotoLaporan(w, r, "bukti")
}

func (h *LaporanHandler) serveFotoLaporan(
	w http.ResponseWriter,
	r *http.Request,
	jenis string,
) {
	idLaporan := chi.URLParam(r, "id_laporan")
	if strings.TrimSpace(idLaporan) == "" {
		writeJSONError(w, http.StatusBadRequest, "ID laporan wajib diisi")
		return
	}

	data, contentType, err := h.usecase.AmbilFotoLaporan(r.Context(), idLaporan, jenis)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeJSONError(w, http.StatusNotFound, "Foto laporan tidak tersedia")
			return
		}
		log.Printf("gagal mengambil foto laporan %s (%s): %v", idLaporan, jenis, err)
		writeJSONError(w, http.StatusNotFound, "Foto laporan tidak tersedia")
		return
	}

	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "private, max-age=300")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// PATCH /api/dinas/laporan/{id_laporan}/status
func (h *LaporanHandler) UpdateStatusDishub(
	w http.ResponseWriter,
	r *http.Request,
) {
	// Ambil ID akun Dishub dari JWT.
	userIDValue := r.Context().Value(middleware.UserIDKey)

	idDishub, ok := userIDValue.(int)
	if !ok {
		writeJSONError(
			w,
			http.StatusUnauthorized,
			"ID Dishub tidak ditemukan dari token",
		)
		return
	}

	idLaporan := chi.URLParam(r, "id_laporan")
	if idLaporan == "" {
		writeJSONError(
			w,
			http.StatusBadRequest,
			"ID laporan wajib diisi",
		)
		return
	}

	var req domain.UpdateStatusLaporanReq

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONError(
			w,
			http.StatusBadRequest,
			"Format request tidak valid",
		)
		return
	}

	err := h.usecase.UpdateStatusLaporanDishub(
		r.Context(),
		idLaporan,
		idDishub,
		&req,
	)

	if err != nil {
		// Laporan tidak ditemukan.
		if errors.Is(err, pgx.ErrNoRows) {
			writeJSONError(
				w,
				http.StatusNotFound,
				"Laporan tidak ditemukan",
			)
			return
		}

		// Kesalahan validasi request.
		if err.Error() == "status laporan tidak valid" ||
			err.Error() == "judul progres wajib diisi" ||
			err.Error() == "deskripsi progres wajib diisi" {
			writeJSONError(
				w,
				http.StatusBadRequest,
				err.Error(),
			)
			return
		}

		// Transisi status tidak diperbolehkan.
		if strings.HasPrefix(
			err.Error(),
			"transisi status tidak diizinkan:",
		) {
			writeJSONError(
				w,
				http.StatusBadRequest,
				err.Error(),
			)
			return
		}

		// Error database atau server lainnya.
		writeJSONError(
			w,
			http.StatusInternalServerError,
			"Gagal memperbarui status laporan",
		)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)

	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":  "sukses",
		"message": "Status laporan dan progres berhasil diperbarui",
	})
}

// POST /api/dinas/laporan/{id_laporan}/penanganan/mulai
func (h *LaporanHandler) MulaiPenanganan(
	w http.ResponseWriter,
	r *http.Request,
) {
	idDishub, ok := r.Context().Value(middleware.UserIDKey).(int)
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "ID Dishub tidak ditemukan dari token")
		return
	}

	idLaporan := chi.URLParam(r, "id_laporan")
	err := h.usecase.MulaiPenanganan(r.Context(), idLaporan, idDishub)
	if err != nil {
		writePenangananError(w, err, "Gagal memulai penanganan laporan")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":  "sukses",
		"message": "Penanganan laporan dimulai",
	})
}

// POST /api/dinas/laporan/{id_laporan}/penanganan/bukti
func (h *LaporanHandler) SimpanBuktiPenanganan(
	w http.ResponseWriter,
	r *http.Request,
) {
	idDishub, ok := r.Context().Value(middleware.UserIDKey).(int)
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "ID Dishub tidak ditemukan dari token")
		return
	}

	idLaporan := chi.URLParam(r, "id_laporan")

	const maxUpload = 8 << 20
	if err := r.ParseMultipartForm(maxUpload); err != nil {
		writeJSONError(w, http.StatusBadRequest, "Form bukti penanganan tidak valid")
		return
	}

	catatan := strings.TrimSpace(r.FormValue("catatan_penanganan"))
	kondisi := strings.TrimSpace(r.FormValue("kondisi_penerangan"))

	file, header, err := r.FormFile("foto_bukti")
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "Foto bukti wajib diunggah")
		return
	}
	defer file.Close()

	if header.Size > maxUpload {
		writeJSONError(w, http.StatusRequestEntityTooLarge, "Ukuran foto bukti maksimal 8 MB")
		return
	}

	contentType := header.Header.Get("Content-Type")
	switch contentType {
	case "image/jpeg", "image/png", "image/webp":
	default:
		writeJSONError(w, http.StatusBadRequest, "Foto bukti harus JPEG, PNG, atau WebP")
		return
	}

	data, err := io.ReadAll(io.LimitReader(file, maxUpload+1))
	if err != nil || len(data) == 0 {
		writeJSONError(w, http.StatusBadRequest, "Foto bukti tidak dapat dibaca")
		return
	}
	if len(data) > maxUpload {
		writeJSONError(w, http.StatusRequestEntityTooLarge, "Ukuran foto bukti maksimal 8 MB")
		return
	}

	hasil, err := h.usecase.SimpanBuktiPenanganan(
		r.Context(),
		idLaporan,
		idDishub,
		&domain.BuktiPenangananReq{
			CatatanPenanganan: catatan,
			KondisiPenerangan: kondisi,
			FotoBukti:         base64.StdEncoding.EncodeToString(data),
		},
	)
	if err != nil {
		writePenangananError(w, err, "Gagal menyimpan bukti penanganan")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":  "sukses",
		"message": hasil.Pesan,
		"data":    hasil,
	})
}

// POST /api/dinas/laporan/{id_laporan}/penanganan/verifikasi
func (h *LaporanHandler) VerifikasiBuktiPenanganan(
	w http.ResponseWriter,
	r *http.Request,
) {
	idDishub, ok := r.Context().Value(middleware.UserIDKey).(int)
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "ID Dishub tidak ditemukan dari token")
		return
	}

	idLaporan := chi.URLParam(r, "id_laporan")

	var req struct {
		Hasil   string `json:"hasil"`
		Catatan string `json:"catatan"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "Format request tidak valid")
		return
	}

	if err := h.usecase.VerifikasiBuktiPenanganan(
		r.Context(),
		idLaporan,
		idDishub,
		req.Hasil,
		req.Catatan,
	); err != nil {
		writePenangananError(w, err, "Gagal menyimpan verifikasi bukti")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":  "sukses",
		"message": "Verifikasi bukti penanganan tersimpan",
	})
}

// POST /api/dinas/laporan/{id_laporan}/publikasi
func (h *LaporanHandler) PublikasikanPerbaikan(
	w http.ResponseWriter,
	r *http.Request,
) {
	idDishub, ok := r.Context().Value(middleware.UserIDKey).(int)
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "ID Dishub tidak ditemukan dari token")
		return
	}

	idLaporan := chi.URLParam(r, "id_laporan")
	if strings.TrimSpace(idLaporan) == "" {
		writeJSONError(w, http.StatusBadRequest, "ID laporan wajib diisi")
		return
	}

	var req domain.PublikasiPerbaikanReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "Format request tidak valid")
		return
	}

	item, err := h.usecase.PublikasikanPerbaikan(
		r.Context(),
		idLaporan,
		idDishub,
		&req,
	)
	if err != nil {
		writePenangananError(w, err, "Gagal mempublikasikan artikel perbaikan")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":  "sukses",
		"message": "Artikel perbaikan berhasil dipublikasikan",
		"data":    item,
	})
}

func writePenangananError(w http.ResponseWriter, err error, fallback string) {
	if errors.Is(err, pgx.ErrNoRows) {
		writeJSONError(w, http.StatusNotFound, "Laporan tidak ditemukan")
		return
	}

	message := err.Error()
	switch {
	case strings.Contains(message, "wajib"),
		strings.Contains(message, "minimal"),
		strings.Contains(message, "maksimal"),
		strings.Contains(message, "tidak valid"),
		strings.Contains(message, "harus berstatus"),
		strings.Contains(message, "harus selesai"),
		strings.Contains(message, "tidak dapat"),
		strings.Contains(message, "tidak dapat diunggah"):
		writeJSONError(w, http.StatusBadRequest, message)
	default:
		log.Printf("%s: %v", fallback, err)
		writeJSONError(w, http.StatusInternalServerError, fallback)
	}
}

// Helper untuk respons error JSON.
func writeJSONError(
	w http.ResponseWriter,
	statusCode int,
	message string,
) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)

	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":  "gagal",
		"message": message,
	})
}
