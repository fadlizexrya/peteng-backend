package http

import (
	"encoding/json"
	"errors"
	"net/http"
	"peteng-backend/internal/auth"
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

// POST /api/dinas/session
// Menukarkan Supabase JWT + X-Captcha-Token pre-login sekali pakai menjadi
// portal_captcha_token yang terikat ke identitas dan sesi Supabase aktif.
func (h *DinasPerhubunganHandler) InitSession(captchaManager *auth.CaptchaManager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")

		idDishub, ok := r.Context().Value(middleware.UserIDKey).(int)
		authUserID, _ := r.Context().Value(middleware.AuthUserIDKey).(string)
		sessionID, _ := r.Context().Value(middleware.SupabaseSessionIDKey).(string)
		if !ok || idDishub <= 0 || strings.TrimSpace(authUserID) == "" {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"status":  "gagal",
				"message": "Sesi autentikasi Supabase Dishub tidak valid",
			})
			return
		}

		preToken := strings.TrimSpace(r.Header.Get("X-Captcha-Token"))
		if preToken == "" {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"status":  "gagal",
				"message": "Token verifikasi CAPTCHA diperlukan untuk memulai sesi portal",
			})
			return
		}

		if captchaManager == nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"status":  "gagal",
				"message": "Layanan CAPTCHA portal tidak tersedia",
			})
			return
		}

		if err := captchaManager.ConsumePreLoginToken(preToken); err != nil {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"status":  "gagal",
				"message": err.Error(),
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

		portalToken, expiresAt, err := captchaManager.IssuePortalSessionToken(authUserID, sessionID)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"status":  "gagal",
				"message": "Gagal menerbitkan token sesi portal Dishub",
			})
			return
		}

		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"status":               "sukses",
			"portal_captcha_token": portalToken,
			"expires_at":           expiresAt,
			"user":                 res,
		})
	}
}

// POST /api/dinas/logout
func (h *DinasPerhubunganHandler) LogoutSession(captchaManager *auth.CaptchaManager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		if captchaManager == nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"status":  "gagal",
				"message": "Layanan pencabutan sesi portal tidak tersedia",
			})
			return
		}

		authUserID, _ := r.Context().Value(middleware.AuthUserIDKey).(string)
		sessionID, _ := r.Context().Value(middleware.SupabaseSessionIDKey).(string)
		if strings.TrimSpace(authUserID) == "" {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"status":  "gagal",
				"message": "Sesi autentikasi portal tidak valid, silakan login kembali",
			})
			return
		}

		token := strings.TrimSpace(r.Header.Get("X-Captcha-Token"))
		if token == "" {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"status":  "gagal",
				"message": "Token sesi portal tidak ditemukan",
			})
			return
		}

		alreadyRevoked, err := captchaManager.RevokeBoundPortalSessionTokenWithContext(r.Context(), token, authUserID, sessionID)
		if err != nil {
			switch {
			case errors.Is(err, auth.ErrRevocationStoreUnavailable):
				w.WriteHeader(http.StatusServiceUnavailable)
				_ = json.NewEncoder(w).Encode(map[string]interface{}{
					"status":  "gagal",
					"message": "Gagal memverifikasi atau menyimpan pencabutan token portal di PostgreSQL",
				})
			case errors.Is(err, auth.ErrPortalTokenMismatch):
				w.WriteHeader(http.StatusForbidden)
				_ = json.NewEncoder(w).Encode(map[string]interface{}{
					"status":  "gagal",
					"message": err.Error(),
				})
			default:
				w.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(w).Encode(map[string]interface{}{
					"status":  "gagal",
					"message": err.Error(),
				})
			}
			return
		}

		message := "Sesi portal berhasil diakhiri"
		if alreadyRevoked {
			message = "Sesi portal sudah diakhiri sebelumnya"
		}

		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"status":          "sukses",
			"already_revoked": alreadyRevoked,
			"message":         message,
		})
	}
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
