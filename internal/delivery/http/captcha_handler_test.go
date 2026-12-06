package http

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"peteng-backend/internal/auth"
)

func TestCaptchaHandlerEndpoints(t *testing.T) {
	mgr := auth.NewCaptchaManagerWithSecret("handler-test-secret")
	h := NewCaptchaHandler(mgr)

	// 1. Challenge endpoint returns image and challenge token
	req1 := httptest.NewRequest(http.MethodGet, "/api/captcha/challenge", nil)
	rec1 := httptest.NewRecorder()
	h.GetChallenge(rec1, req1)

	if rec1.Code != http.StatusOK {
		t.Fatalf("expected 200 from GetChallenge, got %d", rec1.Code)
	}
	var challengeResp struct {
		Status string                `json:"status"`
		Data   auth.CaptchaChallenge `json:"data"`
	}
	if err := json.Unmarshal(rec1.Body.Bytes(), &challengeResp); err != nil {
		t.Fatalf("unmarshal challenge response: %v", err)
	}
	if challengeResp.Data.ChallengeToken == "" || challengeResp.Data.ImageDataURL == "" {
		t.Fatal("expected challenge token and image data url")
	}

	// 2. Status without token returns 401
	reqStatusMissing := httptest.NewRequest(http.MethodGet, "/api/captcha/status", nil)
	recStatusMissing := httptest.NewRecorder()
	h.Status(recStatusMissing, reqStatusMissing)
	if recStatusMissing.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when X-Captcha-Token missing, got %d", recStatusMissing.Code)
	}

	// 3. Verify with invalid answer returns 400
	bodyBytes, _ := json.Marshal(map[string]string{
		"challenge_token": challengeResp.Data.ChallengeToken,
		"answer":          "INVALID",
	})
	reqVerifyBad := httptest.NewRequest(http.MethodPost, "/api/captcha/verify", bytes.NewReader(bodyBytes))
	recVerifyBad := httptest.NewRecorder()
	h.Verify(recVerifyBad, reqVerifyBad)
	if recVerifyBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on wrong captcha answer, got %d", recVerifyBad.Code)
	}
}
