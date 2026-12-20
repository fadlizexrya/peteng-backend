package http

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"peteng-backend/internal/domain"
	"peteng-backend/internal/middleware"
	"peteng-backend/internal/usecase"
)

type ArtikelHandler struct {
	usecase *usecase.ArtikelUsecase
}

func NewArtikelHandler(u *usecase.ArtikelUsecase) *ArtikelHandler {
	return &ArtikelHandler{usecase: u}
}

// GET /api/artikel
func (h *ArtikelHandler) GetAll(w http.ResponseWriter, r *http.Request) {
	items, err := h.usecase.DaftarArtikel(r.Context())
	if err != nil {
		log.Printf("gagal mengambil artikel: %v", err)
		writeJSONError(w, http.StatusInternalServerError, "Gagal mengambil informasi jalan")
		return
	}

	// Lengkapi URL foto dengan host permintaan agar bisa langsung dipakai
	// aplikasi mobile maupun dashboard.
	base := requestBaseURL(r)
	for i := range items {
		lengkapiURLFotoArtikel(base, &items[i])
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":  "sukses",
		"message": "Informasi jalan berhasil diambil",
		"data":    items,
	})
}

// GET /api/dinas/artikel-terkait
// Mengembalikan artikel terkait eksternal (tautan website) yang ditambahkan
// petugas. Terpisah dari artikel perbaikan yang dibaca aplikasi warga.
func (h *ArtikelHandler) GetTerkait(w http.ResponseWriter, r *http.Request) {
	items, err := h.usecase.DaftarArtikelTerkait(r.Context())
	if err != nil {
		log.Printf("gagal mengambil artikel terkait: %v", err)
		writeJSONError(w, http.StatusInternalServerError, "Gagal mengambil artikel terkait")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":  "sukses",
		"message": "Artikel terkait berhasil diambil",
		"data":    items,
	})
}

// GET /api/artikel/{id_artikel}/foto?jenis=sebelum|sesudah
func (h *ArtikelHandler) GetFoto(w http.ResponseWriter, r *http.Request) {
	idArtikel := chi.URLParam(r, "id_artikel")
	jenis := strings.TrimSpace(r.URL.Query().Get("jenis"))
	if jenis == "" {
		jenis = "sesudah"
	}

	data, contentType, err := h.usecase.AmbilFoto(r.Context(), idArtikel, jenis)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeJSONError(w, http.StatusNotFound, "Artikel tidak ditemukan")
			return
		}
		writeJSONError(w, http.StatusNotFound, "Foto artikel tidak tersedia")
		return
	}

	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "public, max-age=300")
	_, _ = w.Write(data)
}

// POST /api/dinas/artikel
func (h *ArtikelHandler) Create(w http.ResponseWriter, r *http.Request) {
	idDishub, ok := r.Context().Value(middleware.UserIDKey).(int)
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "ID Dishub tidak ditemukan dari token")
		return
	}

	var req domain.ArtikelReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "Format request tidak valid")
		return
	}

	item, err := h.usecase.BuatArtikel(r.Context(), idDishub, &req)
	if err != nil {
		message := err.Error()
		switch {
		case strings.Contains(message, "minimal"),
			strings.Contains(message, "maksimal"),
			strings.Contains(message, "tidak valid"),
			strings.Contains(message, "harus diawali"):
			writeJSONError(w, http.StatusBadRequest, message)
		default:
			log.Printf("gagal membuat artikel: %v", err)
			writeJSONError(w, http.StatusInternalServerError, "Gagal menyimpan informasi jalan")
		}
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":  "sukses",
		"message": "Informasi jalan berhasil diterbitkan",
		"data":    item,
	})
}

// PUT /api/dinas/artikel/{id_artikel}
func (h *ArtikelHandler) Update(w http.ResponseWriter, r *http.Request) {
	if _, ok := r.Context().Value(middleware.UserIDKey).(int); !ok {
		writeJSONError(w, http.StatusUnauthorized, "ID Dishub tidak ditemukan dari token")
		return
	}

	idArtikel := chi.URLParam(r, "id_artikel")

	var req domain.ArtikelReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "Format request tidak valid")
		return
	}

	item, err := h.usecase.PerbaruiArtikel(r.Context(), idArtikel, &req)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeJSONError(w, http.StatusNotFound, "Informasi jalan tidak ditemukan")
			return
		}
		message := err.Error()
		switch {
		case strings.Contains(message, "wajib diisi"),
			strings.Contains(message, "minimal"),
			strings.Contains(message, "maksimal"),
			strings.Contains(message, "tidak valid"),
			strings.Contains(message, "harus diawali"):
			writeJSONError(w, http.StatusBadRequest, message)
		default:
			log.Printf("gagal memperbarui artikel %s: %v", idArtikel, err)
			writeJSONError(w, http.StatusInternalServerError, "Gagal memperbarui informasi jalan")
		}
		return
	}

	lengkapiURLFotoArtikel(requestBaseURL(r), item)

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":  "sukses",
		"message": "Informasi jalan berhasil diperbarui",
		"data":    item,
	})
}

func requestBaseURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

func lengkapiURLFotoArtikel(base string, item *domain.Artikel) {
	if item.GambarSebelum != "" {
		item.GambarSebelum = base + item.GambarSebelum
	}
	if item.Gambar != "" {
		item.Gambar = base + item.Gambar
	}
}

// DELETE /api/dinas/artikel/{id_artikel}
func (h *ArtikelHandler) Delete(w http.ResponseWriter, r *http.Request) {
	idArtikel := chi.URLParam(r, "id_artikel")
	if err := h.usecase.HapusArtikel(r.Context(), idArtikel); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeJSONError(w, http.StatusNotFound, "Informasi jalan tidak ditemukan")
			return
		}
		log.Printf("gagal menghapus artikel %s: %v", idArtikel, err)
		writeJSONError(w, http.StatusInternalServerError, "Gagal menghapus informasi jalan")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":  "sukses",
		"message": "Informasi jalan berhasil dihapus",
	})
}
