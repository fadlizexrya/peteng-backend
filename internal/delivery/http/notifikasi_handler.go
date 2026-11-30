package http

import (
	"encoding/json"
	"net/http"

	"peteng-backend/internal/domain"
	"peteng-backend/internal/middleware"
	"peteng-backend/internal/usecase"
)

type NotifikasiHandler struct {
	usecase *usecase.NotifikasiUsecase
}

func NewNotifikasiHandler(
	u *usecase.NotifikasiUsecase,
) *NotifikasiHandler {
	return &NotifikasiHandler{usecase: u}
}

// POST /api/warga/notifikasi/token
func (h *NotifikasiHandler) SimpanToken(
	w http.ResponseWriter,
	r *http.Request,
) {
	idWarga, ok := r.Context().Value(middleware.UserIDKey).(int)
	if !ok {
		writeJSONError(
			w,
			http.StatusUnauthorized,
			"ID warga tidak ditemukan dari token",
		)
		return
	}

	if !h.usecase.Aktif() {
		writeJSONError(
			w,
			http.StatusServiceUnavailable,
			"Notifikasi push belum dikonfigurasi di server",
		)
		return
	}

	var req domain.NotifikasiTokenReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "Format JSON tidak valid")
		return
	}

	if err := h.usecase.SimpanToken(
		r.Context(),
		idWarga,
		req.Token,
		req.Platform,
	); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSONSuccess(w, http.StatusOK, "Token notifikasi berhasil disimpan")
}

// DELETE /api/warga/notifikasi/token
func (h *NotifikasiHandler) HapusToken(
	w http.ResponseWriter,
	r *http.Request,
) {
	idWarga, ok := r.Context().Value(middleware.UserIDKey).(int)
	if !ok {
		writeJSONError(
			w,
			http.StatusUnauthorized,
			"ID warga tidak ditemukan dari token",
		)
		return
	}

	if err := h.usecase.HapusToken(r.Context(), idWarga); err != nil {
		writeJSONError(
			w,
			http.StatusInternalServerError,
			"Gagal menghapus token notifikasi",
		)
		return
	}

	writeJSONSuccess(w, http.StatusOK, "Token notifikasi dihapus")
}
