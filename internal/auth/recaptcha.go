package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	defaultRecaptchaVerifyURL = "https://www.google.com/recaptcha/api/siteverify"
	defaultRecaptchaTimeout   = 8 * time.Second
	defaultRecaptchaMaxAge    = 2 * time.Minute
	maxClockSkewAllowance     = 30 * time.Second
)

type siteverifyResponse struct {
	Success     bool     `json:"success"`
	ChallengeTS string   `json:"challenge_ts"`
	Hostname    string   `json:"hostname"`
	ErrorCodes  []string `json:"error-codes"`
}

// RecaptchaVerifier memvalidasi token Google reCAPTCHA v2 Checkbox melalui
// endpoint resmi siteverify, termasuk validasi hostname, usia token, dan anti-replay.
type RecaptchaVerifier struct {
	secret           string
	verifyURL        string
	allowedHostnames map[string]struct{}
	httpClient       *http.Client
	maxAge           time.Duration

	mu         sync.Mutex
	usedTokens map[string]time.Time
}

func NewRecaptchaVerifierFromEnv() *RecaptchaVerifier {
	secret := strings.TrimSpace(os.Getenv("RECAPTCHA_SECRET_KEY"))
	rawHosts := strings.TrimSpace(os.Getenv("RECAPTCHA_ALLOWED_HOSTNAMES"))
	if rawHosts == "" {
		rawHosts = "localhost,127.0.0.1"
	}
	return NewRecaptchaVerifier(secret, parseHostnameList(rawHosts))
}

func NewRecaptchaVerifier(secret string, allowedHostnames []string) *RecaptchaVerifier {
	hostMap := make(map[string]struct{})
	for _, host := range allowedHostnames {
		normalized := normalizeHostname(host)
		if normalized != "" {
			hostMap[normalized] = struct{}{}
		}
	}

	return &RecaptchaVerifier{
		secret:           strings.TrimSpace(secret),
		verifyURL:        defaultRecaptchaVerifyURL,
		allowedHostnames: hostMap,
		httpClient: &http.Client{
			Timeout: defaultRecaptchaTimeout,
		},
		maxAge:     defaultRecaptchaMaxAge,
		usedTokens: make(map[string]time.Time),
	}
}

func (v *RecaptchaVerifier) Enabled() bool {
	return v != nil && v.secret != ""
}

func (v *RecaptchaVerifier) SetHTTPClient(client *http.Client) {
	if client != nil {
		v.httpClient = client
	}
}

func (v *RecaptchaVerifier) SetVerifyURL(target string) {
	if strings.TrimSpace(target) != "" {
		v.verifyURL = strings.TrimSpace(target)
	}
}

func (v *RecaptchaVerifier) VerifyToken(ctx context.Context, responseToken string) error {
	if !v.Enabled() {
		return errors.New("verifikasi Google reCAPTCHA belum dikonfigurasi pada server")
	}

	token := strings.TrimSpace(responseToken)
	if token == "" {
		return errors.New("verifikasi Google reCAPTCHA wajib diselesaikan")
	}

	tokenHash := hashRecaptchaToken(token)
	now := time.Now()
	if v.isTokenUsed(tokenHash, now) {
		return errors.New("token reCAPTCHA sudah digunakan, silakan verifikasi ulang")
	}

	form := url.Values{}
	form.Set("secret", v.secret)
	form.Set("response", token)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, v.verifyURL, strings.NewReader(form.Encode()))
	if err != nil {
		return errors.New("gagal menyiapkan permintaan verifikasi reCAPTCHA")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := v.httpClient.Do(req)
	if err != nil {
		return errors.New("gagal menghubungi layanan Google reCAPTCHA, silakan coba lagi")
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("layanan verifikasi reCAPTCHA mengembalikan status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return errors.New("gagal membaca respons verifikasi reCAPTCHA")
	}

	var parsed siteverifyResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return errors.New("respons verifikasi reCAPTCHA tidak valid")
	}

	if !parsed.Success {
		return errors.New(mapRecaptchaErrorCodes(parsed.ErrorCodes))
	}

	hostname := normalizeHostname(parsed.Hostname)
	if hostname == "" {
		return errors.New("hostname reCAPTCHA tidak tersedia pada respons verifikasi")
	}
	if len(v.allowedHostnames) > 0 {
		if _, ok := v.allowedHostnames[hostname]; !ok {
			return errors.New("hostname reCAPTCHA tidak sesuai dengan domain yang diizinkan")
		}
	}

	if strings.TrimSpace(parsed.ChallengeTS) == "" {
		return errors.New("timestamp verifikasi reCAPTCHA tidak tersedia")
	}
	challengeTime, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(parsed.ChallengeTS))
	if err != nil {
		return errors.New("format timestamp verifikasi reCAPTCHA tidak valid")
	}

	age := now.Sub(challengeTime)
	if age > v.maxAge {
		return errors.New("token reCAPTCHA sudah kedaluwarsa, silakan verifikasi ulang")
	}
	if age < -maxClockSkewAllowance {
		return errors.New("waktu verifikasi reCAPTCHA tidak valid")
	}

	if !v.markTokenUsed(tokenHash, now) {
		return errors.New("token reCAPTCHA sudah digunakan, silakan verifikasi ulang")
	}

	return nil
}

func (v *RecaptchaVerifier) isTokenUsed(tokenHash string, now time.Time) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.cleanupUsedLocked(now)
	exp, exists := v.usedTokens[tokenHash]
	return exists && now.Before(exp)
}

func (v *RecaptchaVerifier) markTokenUsed(tokenHash string, now time.Time) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.cleanupUsedLocked(now)
	if exp, exists := v.usedTokens[tokenHash]; exists && now.Before(exp) {
		return false
	}
	v.usedTokens[tokenHash] = now.Add(v.maxAge)
	return true
}

func (v *RecaptchaVerifier) cleanupUsedLocked(now time.Time) {
	for k, exp := range v.usedTokens {
		if !now.Before(exp) {
			delete(v.usedTokens, k)
		}
	}
}

func hashRecaptchaToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func parseHostnameList(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if h := normalizeHostname(part); h != "" {
			out = append(out, h)
		}
	}
	return out
}

func normalizeHostname(host string) string {
	trimmed := strings.ToLower(strings.TrimSpace(host))
	if idx := strings.Index(trimmed, ":"); idx != -1 {
		trimmed = trimmed[:idx]
	}
	return strings.TrimSpace(trimmed)
}

func mapRecaptchaErrorCodes(codes []string) string {
	for _, code := range codes {
		switch code {
		case "timeout-or-duplicate":
			return "token reCAPTCHA sudah kedaluwarsa atau telah digunakan, silakan centang ulang"
		case "missing-input-response", "invalid-input-response":
			return "token reCAPTCHA tidak valid, silakan verifikasi ulang"
		case "missing-input-secret", "invalid-input-secret":
			return "konfigurasi kunci reCAPTCHA backend tidak valid"
		case "bad-request":
			return "permintaan verifikasi reCAPTCHA tidak valid"
		}
	}
	return "verifikasi Google reCAPTCHA gagal, silakan coba lagi"
}

func NewWebRecaptchaVerifierFromEnv() *RecaptchaVerifier {
    secret := strings.TrimSpace(os.Getenv("RECAPTCHA_WEB_SECRET_KEY"))
    rawHosts := strings.TrimSpace(os.Getenv("RECAPTCHA_ALLOWED_HOSTNAMES"))

    if rawHosts == "" {
        rawHosts = "localhost,127.0.0.1"
    }

    return NewRecaptchaVerifier(secret, parseHostnameList(rawHosts))
}
