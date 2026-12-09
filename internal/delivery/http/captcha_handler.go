package http

import (
	"encoding/json"
	"net/http"
	"strings"

	"peteng-backend/internal/auth"
)

type CaptchaHandler struct {
	manager   *auth.CaptchaManager
	recaptcha *auth.RecaptchaVerifier
}

func NewCaptchaHandler(manager *auth.CaptchaManager) *CaptchaHandler {
	return &CaptchaHandler{manager: manager}
}

func NewCaptchaHandlerWithRecaptcha(manager *auth.CaptchaManager, recaptcha *auth.RecaptchaVerifier) *CaptchaHandler {
	return &CaptchaHandler{
		manager:   manager,
		recaptcha: recaptcha,
	}
}

// GET /api/captcha/challenge
func (h *CaptchaHandler) GetChallenge(w http.ResponseWriter, r *http.Request) {
	challenge, err := h.manager.GenerateChallenge()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Gagal membuat tantangan CAPTCHA")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status": "sukses",
		"data":   challenge,
	})
}

// POST /api/captcha/verify
func (h *CaptchaHandler) Verify(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RecaptchaToken string `json:"recaptcha_token"`
		Response       string `json:"response"`
		ChallengeToken string `json:"challenge_token"`
		Answer         string `json:"answer"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "Format permintaan CAPTCHA tidak valid")
		return
	}

	if h.recaptcha != nil {
		token := strings.TrimSpace(req.RecaptchaToken)
		if token == "" {
			token = strings.TrimSpace(req.Response)
		}
		if err := h.recaptcha.VerifyToken(r.Context(), token); err != nil {
			statusCode := http.StatusBadRequest
			if strings.Contains(err.Error(), "menghubungi layanan Google") || strings.Contains(err.Error(), "status ") {
				statusCode = http.StatusServiceUnavailable
			}
			writeJSONError(w, statusCode, err.Error())
			return
		}

		preToken, expiresAt, err := h.manager.IssuePreLoginToken()
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, "Gagal membuat token verifikasi CAPTCHA")
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"status":        "sukses",
			"message":       "Google reCAPTCHA berhasil diverifikasi",
			"captcha_token": preToken,
			"expires_at":    expiresAt,
		})
		return
	}

	sessionToken, expiresAt, err := h.manager.VerifyAnswer(req.ChallengeToken, req.Answer)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":        "sukses",
		"message":       "CAPTCHA berhasil diverifikasi",
		"captcha_token": sessionToken,
		"expires_at":    expiresAt,
	})
}

// GET /api/captcha/status
func (h *CaptchaHandler) Status(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(r.Header.Get("X-Captcha-Token"))
	if token == "" {
		writeJSONError(w, http.StatusUnauthorized, "Token sesi CAPTCHA belum tersedia")
		return
	}

	expiresAt, err := h.manager.ValidateAnyTokenWithContext(r.Context(), token)
	if err != nil {
		writeJSONError(w, http.StatusUnauthorized, err.Error())
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":     "sukses",
		"verified":   true,
		"expires_at": expiresAt,
	})
}
