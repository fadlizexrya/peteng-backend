package http

import (
	"encoding/json"
	"net/http"
	"strings"

	"peteng-backend/internal/auth"
)

type CaptchaHandler struct {
	manager *auth.CaptchaManager
}

func NewCaptchaHandler(manager *auth.CaptchaManager) *CaptchaHandler {
	return &CaptchaHandler{manager: manager}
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
		ChallengeToken string `json:"challenge_token"`
		Answer         string `json:"answer"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "Format permintaan CAPTCHA tidak valid")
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

	expiresAt, err := h.manager.ValidateSessionToken(token)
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
