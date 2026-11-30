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

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":  "sukses",
		"message": "Informasi jalan berhasil diambil",
		"data":    items,
	})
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
