package http

import (
	"encoding/json"
	"net/http"
	"peteng-backend/internal/entity"
	"peteng-backend/internal/middleware"
	"peteng-backend/internal/usecase"
	"strings"
)

type DinasPerhubunganHandler struct {
	usecase usecase.DinasPerhubunganUsecase
}

func NewDinasPerhubunganHandler(
	u usecase.DinasPerhubunganUsecase,
) *DinasPerhubunganHandler {
	return &DinasPerhubunganHandler{
		usecase: u,
	}
}

func (h *DinasPerhubunganHandler) Register(
	w http.ResponseWriter,
	r *http.Request,
) {
	w.Header().Set("Content-Type", "application/json")

	var req entity.RegisterDinasRequest

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"message": "Payload request tidak valid",
		})
		return
	}

	res, err := h.usecase.Register(r.Context(), req)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"message": err.Error(),
		})
		return
	}

	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"message": "Akun Dinas Perhubungan berhasil dibuat",
		"data":    res,
	})
}

func (h *DinasPerhubunganHandler) Login(
	w http.ResponseWriter,
	r *http.Request,
) {
	w.Header().Set("Content-Type", "application/json")

	var req entity.LoginDinasRequest

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"message": "Payload request tidak valid",
		})
		return
	}

	res, token, err := h.usecase.Login(
		r.Context(),
		req,
	)
	if err != nil {
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"message": err.Error(),
		})
		return
	}

	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"message": "Login Dinas Perhubungan berhasil",
		"token":   token,
		"user":    res,
	})
}

// GET /api/dinas/me
func (h *DinasPerhubunganHandler) GetMe(
	w http.ResponseWriter,
	r *http.Request,
) {
	w.Header().Set("Content-Type", "application/json")

	idDishub, ok := r.Context().Value(middleware.UserIDKey).(int)
	if !ok || idDishub <= 0 {
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"status":  "gagal",
			"message": "ID petugas Dishub tidak ditemukan dari token",
		})
		return
	}

	res, err := h.usecase.GetByID(r.Context(), idDishub)
	if err != nil {
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"status":  "gagal",
			"message": err.Error(),
		})
		return
	}

	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status": "sukses",
		"user":   res,
	})
}

// PATCH /api/dinas/me
func (h *DinasPerhubunganHandler) UpdateMe(
	w http.ResponseWriter,
	r *http.Request,
) {
	w.Header().Set("Content-Type", "application/json")

	idDishub, ok := r.Context().Value(middleware.UserIDKey).(int)
	if !ok || idDishub <= 0 {
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"status":  "gagal",
			"message": "ID petugas Dishub tidak ditemukan dari token",
		})
		return
	}

	var req entity.UpdateDinasProfileRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"status":  "gagal",
			"message": "Format request tidak valid",
		})
		return
	}

	res, err := h.usecase.UpdateProfile(r.Context(), idDishub, req)
	if err != nil {
		statusCode := http.StatusInternalServerError
		msg := err.Error()
		if strings.Contains(msg, "minimal") ||
			strings.Contains(msg, "maksimal") ||
			strings.Contains(msg, "tidak valid") {
			statusCode = http.StatusBadRequest
		}
		w.WriteHeader(statusCode)
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"status":  "gagal",
			"message": msg,
		})
		return
	}

	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":  "sukses",
		"message": "Profil berhasil diperbarui",
		"user":    res,
	})
}
