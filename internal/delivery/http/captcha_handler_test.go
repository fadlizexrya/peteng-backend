package http

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"peteng-backend/internal/auth"
)

type stubRecaptchaRT func(*http.Request) (*http.Response, error)

func (f stubRecaptchaRT) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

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

func TestCaptchaHandlerWithRecaptchaVerifier(t *testing.T) {
	mgr := auth.NewCaptchaManagerWithSecret("handler-recaptcha-secret")
	verifier := auth.NewRecaptchaVerifier("dummy-secret", []string{"localhost"})
	verifier.SetHTTPClient(&http.Client{
		Transport: stubRecaptchaRT(func(r *http.Request) (*http.Response, error) {
			payload, _ := json.Marshal(map[string]interface{}{
				"success":      true,
				"challenge_ts": time.Now().UTC().Format(time.RFC3339),
				"hostname":     "localhost",
			})
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(bytes.NewReader(payload)),
			}, nil
		}),
	})
	h := NewCaptchaHandlerWithRecaptcha(mgr, verifier)

	// Valid recaptcha token returns single-use pre-login token
	okBody, _ := json.Marshal(map[string]string{"recaptcha_token": "valid-google-token"})
	reqOK := httptest.NewRequest(http.MethodPost, "/api/captcha/verify", bytes.NewReader(okBody))
	recOK := httptest.NewRecorder()
	h.Verify(recOK, reqOK)
	if recOK.Code != http.StatusOK {
		t.Fatalf("expected 200 on valid recaptcha, got %d (%s)", recOK.Code, recOK.Body.String())
	}
	var resp struct {
		CaptchaToken string `json:"captcha_token"`
	}
	_ = json.Unmarshal(recOK.Body.Bytes(), &resp)
	if resp.CaptchaToken == "" {
		t.Fatal("expected pre-login captcha_token in response")
	}

	// Missing recaptcha token returns 400
	emptyBody, _ := json.Marshal(map[string]string{"recaptcha_token": ""})
	reqEmpty := httptest.NewRequest(http.MethodPost, "/api/captcha/verify", bytes.NewReader(emptyBody))
	recEmpty := httptest.NewRecorder()
	h.Verify(recEmpty, reqEmpty)
	if recEmpty.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on empty recaptcha token, got %d", recEmpty.Code)
	}

	// Google unreachable returns 503 and does NOT succeed
	verifier.SetHTTPClient(&http.Client{
		Transport: stubRecaptchaRT(func(r *http.Request) (*http.Response, error) {
			return nil, errors.New("network timeout")
		}),
	})
	downBody, _ := json.Marshal(map[string]string{"recaptcha_token": "another-token"})
	reqDown := httptest.NewRequest(http.MethodPost, "/api/captcha/verify", bytes.NewReader(downBody))
	recDown := httptest.NewRecorder()
	h.Verify(recDown, reqDown)
	if recDown.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when Google unreachable, got %d", recDown.Code)
	}
}
