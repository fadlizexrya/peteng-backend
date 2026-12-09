package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

type recaptchaRoundTripper func(*http.Request) (*http.Response, error)

func (f recaptchaRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestRecaptchaVerifierSuccessAndAntiReplay(t *testing.T) {
	var seenSecret, seenResponse string
	verifier := NewRecaptchaVerifier("dummy-test-secret", []string{"localhost"})
	verifier.SetHTTPClient(&http.Client{
		Transport: recaptchaRoundTripper(func(r *http.Request) (*http.Response, error) {
			raw, _ := io.ReadAll(r.Body)
			vals, _ := url.ParseQuery(string(raw))
			seenSecret = vals.Get("secret")
			seenResponse = vals.Get("response")
			payload, _ := json.Marshal(siteverifyResponse{
				Success:     true,
				ChallengeTS: time.Now().UTC().Format(time.RFC3339),
				Hostname:    "localhost",
			})
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(bytes.NewReader(payload)),
			}, nil
		}),
	})

	if err := verifier.VerifyToken(context.Background(), "token-valid-123"); err != nil {
		t.Fatalf("expected valid recaptcha token to pass, got: %v", err)
	}
	if seenSecret != "dummy-test-secret" || seenResponse != "token-valid-123" {
		t.Fatalf("unexpected siteverify form payload: secret=%q response=%q", seenSecret, seenResponse)
	}

	// Reusing the same token must fail immediately
	if err := verifier.VerifyToken(context.Background(), "token-valid-123"); err == nil {
		t.Fatal("expected replayed recaptcha token to be rejected")
	}
}

func TestRecaptchaVerifierRejectsInvalidExpiredHostAndNetworkFailure(t *testing.T) {
	verifier := NewRecaptchaVerifier("dummy-test-secret", []string{"localhost"})

	// Empty token
	if err := verifier.VerifyToken(context.Background(), "   "); err == nil {
		t.Fatal("expected empty token to fail")
	}

	// Wrong hostname
	verifier.SetHTTPClient(&http.Client{
		Transport: recaptchaRoundTripper(func(r *http.Request) (*http.Response, error) {
			payload, _ := json.Marshal(siteverifyResponse{
				Success:     true,
				ChallengeTS: time.Now().UTC().Format(time.RFC3339),
				Hostname:    "evil.example.com",
			})
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(bytes.NewReader(payload)),
			}, nil
		}),
	})
	if err := verifier.VerifyToken(context.Background(), "token-bad-host"); err == nil {
		t.Fatal("expected disallowed hostname to fail")
	}

	// Expired challenge_ts (> 2 minutes)
	verifier.SetHTTPClient(&http.Client{
		Transport: recaptchaRoundTripper(func(r *http.Request) (*http.Response, error) {
			payload, _ := json.Marshal(siteverifyResponse{
				Success:     true,
				ChallengeTS: time.Now().Add(-3 * time.Minute).UTC().Format(time.RFC3339),
				Hostname:    "localhost",
			})
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(bytes.NewReader(payload)),
			}, nil
		}),
	})
	if err := verifier.VerifyToken(context.Background(), "token-expired"); err == nil || !strings.Contains(err.Error(), "kedaluwarsa") {
		t.Fatalf("expected expired token error, got: %v", err)
	}

	// Google timeout-or-duplicate failure
	verifier.SetHTTPClient(&http.Client{
		Transport: recaptchaRoundTripper(func(r *http.Request) (*http.Response, error) {
			payload, _ := json.Marshal(siteverifyResponse{
				Success:    false,
				ErrorCodes: []string{"timeout-or-duplicate"},
			})
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(bytes.NewReader(payload)),
			}, nil
		}),
	})
	if err := verifier.VerifyToken(context.Background(), "token-google-fail"); err == nil {
		t.Fatal("expected Google success=false to fail")
	}

	// Network failure contacting Google must fail closed
	verifier.SetHTTPClient(&http.Client{
		Transport: recaptchaRoundTripper(func(r *http.Request) (*http.Response, error) {
			return nil, errors.New("connection refused")
		}),
	})
	if err := verifier.VerifyToken(context.Background(), "token-network-down"); err == nil {
		t.Fatal("expected network failure to reject verification")
	}
}
