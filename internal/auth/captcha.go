package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	captchaCharset     = "2346789ABCDEFGHJKLMNPQRTUVWXY"
	captchaCodeLength  = 5
	captchaChallengeTT = 5 * time.Minute
	captchaSessionTTL  = 4 * time.Hour
)

type CaptchaChallenge struct {
	ChallengeToken string `json:"challenge_token"`
	ImageDataURL   string `json:"image_data_url"`
	ExpiresIn      int    `json:"expires_in"`
}

type CaptchaManager struct {
	key        []byte
	mu         sync.Mutex
	challenges map[string]time.Time
}

func NewCaptchaManager() *CaptchaManager {
	secret := os.Getenv("CAPTCHA_SECRET")
	if secret == "" {
		secret = os.Getenv("JWT_SECRET")
	}
	if secret == "" {
		panic("CAPTCHA_SECRET atau JWT_SECRET belum diset di environment")
	}
	return NewCaptchaManagerWithSecret(secret)
}

func NewCaptchaManagerWithSecret(secret string) *CaptchaManager {
	sum := sha256.Sum256([]byte("peteng-captcha-v1:" + secret))
	return &CaptchaManager{
		key:        sum[:],
		challenges: make(map[string]time.Time),
	}
}

func (m *CaptchaManager) GenerateChallenge() (*CaptchaChallenge, error) {
	code, err := randomCode(captchaCodeLength)
	if err != nil {
		return nil, err
	}
	return m.generateChallengeWithCode(code)
}

func (m *CaptchaManager) generateChallengeWithCode(code string) (*CaptchaChallenge, error) {
	id, err := randomHex(16)
	if err != nil {
		return nil, err
	}

	now := time.Now()
	exp := now.Add(captchaChallengeTT)

	m.mu.Lock()
	m.cleanupExpiredLocked(now)
	m.challenges[id] = exp
	m.mu.Unlock()

	answerMac := m.computeAnswerMAC(id, code)
	payload := fmt.Sprintf("%s.%d.%s", id, exp.Unix(), answerMac)
	sig := m.signString(payload)
	token := payload + "." + sig

	svg := buildCaptchaSVG(code)
	dataURL := "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(svg))

	return &CaptchaChallenge{
		ChallengeToken: token,
		ImageDataURL:   dataURL,
		ExpiresIn:      int(captchaChallengeTT.Seconds()),
	}, nil
}

func (m *CaptchaManager) VerifyAnswer(challengeToken, answer string) (string, time.Time, error) {
	parts := strings.Split(strings.TrimSpace(challengeToken), ".")
	if len(parts) != 4 {
		return "", time.Time{}, errors.New("token tantangan CAPTCHA tidak valid")
	}

	id, expStr, answerMac, sig := parts[0], parts[1], parts[2], parts[3]
	payload := id + "." + expStr + "." + answerMac
	if !m.verifySignature(payload, sig) {
		return "", time.Time{}, errors.New("tanda tangan tantangan CAPTCHA tidak valid")
	}

	expUnix, err := strconv.ParseInt(expStr, 10, 64)
	if err != nil {
		return "", time.Time{}, errors.New("masa berlaku CAPTCHA tidak valid")
	}
	exp := time.Unix(expUnix, 0)
	now := time.Now()
	if now.After(exp) {
		m.consumeChallenge(id, now)
		return "", time.Time{}, errors.New("kode CAPTCHA sudah kedaluwarsa, silakan muat ulang")
	}

	if !m.consumeChallenge(id, now) {
		return "", time.Time{}, errors.New("kode CAPTCHA sudah digunakan atau tidak berlaku, silakan muat ulang")
	}

	normalized := strings.ToUpper(strings.TrimSpace(answer))
	if normalized == "" {
		return "", time.Time{}, errors.New("kode CAPTCHA wajib diisi")
	}

	expectedMac := m.computeAnswerMAC(id, normalized)
	if !hmac.Equal([]byte(answerMac), []byte(expectedMac)) {
		return "", time.Time{}, errors.New("kode CAPTCHA tidak sesuai, silakan coba lagi")
	}

	sid, err := randomHex(16)
	if err != nil {
		return "", time.Time{}, err
	}
	sessionExp := now.Add(captchaSessionTTL)
	sessionPayload := fmt.Sprintf("verified.%s.%d", sid, sessionExp.Unix())
	sessionSig := m.signString(sessionPayload)

	return sessionPayload + "." + sessionSig, sessionExp, nil
}

func (m *CaptchaManager) ValidateSessionToken(sessionToken string) (time.Time, error) {
	parts := strings.Split(strings.TrimSpace(sessionToken), ".")
	if len(parts) != 4 || parts[0] != "verified" {
		return time.Time{}, errors.New("sesi CAPTCHA tidak valid")
	}

	payload := parts[0] + "." + parts[1] + "." + parts[2]
	if !m.verifySignature(payload, parts[3]) {
		return time.Time{}, errors.New("sesi CAPTCHA tidak terverifikasi")
	}

	expUnix, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil {
		return time.Time{}, errors.New("masa berlaku sesi CAPTCHA tidak valid")
	}
	exp := time.Unix(expUnix, 0)
	if time.Now().After(exp) {
		return time.Time{}, errors.New("sesi CAPTCHA telah berakhir")
	}
	return exp, nil
}

func (m *CaptchaManager) consumeChallenge(id string, now time.Time) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cleanupExpiredLocked(now)
	exp, exists := m.challenges[id]
	if !exists {
		return false
	}
	delete(m.challenges, id)
	return !now.After(exp)
}

func (m *CaptchaManager) cleanupExpiredLocked(now time.Time) {
	for id, exp := range m.challenges {
		if now.After(exp) {
			delete(m.challenges, id)
		}
	}
}

func (m *CaptchaManager) computeAnswerMAC(id, normalizedCode string) string {
	mac := hmac.New(sha256.New, m.key)
	mac.Write([]byte("ans:" + id + ":" + normalizedCode))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (m *CaptchaManager) signString(payload string) string {
	mac := hmac.New(sha256.New, m.key)
	mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (m *CaptchaManager) verifySignature(payload, signature string) bool {
	expected := m.signString(payload)
	return hmac.Equal([]byte(expected), []byte(signature))
}

func randomHex(numBytes int) (string, error) {
	buf := make([]byte, numBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func randomCode(length int) (string, error) {
	out := make([]byte, length)
	max := big.NewInt(int64(len(captchaCharset)))
	for i := 0; i < length; i++ {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		out[i] = captchaCharset[n.Int64()]
	}
	return string(out), nil
}

func randomIntRange(minVal, maxVal int) int {
	if maxVal <= minVal {
		return minVal
	}
	n, err := rand.Int(rand.Reader, big.NewInt(int64(maxVal-minVal+1)))
	if err != nil {
		return minVal
	}
	return minVal + int(n.Int64())
}

func buildCaptchaSVG(code string) string {
	var b strings.Builder
	b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" width="220" height="72" viewBox="0 0 220 72">`)
	b.WriteString(`<defs><linearGradient id="bg" x1="0" y1="0" x2="1" y2="1">`)
	b.WriteString(`<stop offset="0%" stop-color="#f8fafc"/><stop offset="100%" stop-color="#e2e8f0"/>`)
	b.WriteString(`</linearGradient></defs>`)
	b.WriteString(`<rect width="220" height="72" rx="10" fill="url(#bg)"/>`)

	// Subtle grid & interference curves
	for i := 0; i < 4; i++ {
		y1 := randomIntRange(10, 62)
		y2 := randomIntRange(10, 62)
		cy := randomIntRange(5, 67)
		stroke := "#94a3b8"
		if i%2 == 0 {
			stroke = "#64748b"
		}
		fmt.Fprintf(&b, `<path d="M 6 %d Q 110 %d 214 %d" fill="none" stroke="%s" stroke-width="1.3" stroke-opacity="0.45"/>`, y1, cy, y2, stroke)
	}

	for i := 0; i < 18; i++ {
		cx := randomIntRange(8, 212)
		cy := randomIntRange(8, 64)
		r := randomIntRange(1, 2)
		fmt.Fprintf(&b, `<circle cx="%d" cy="%d" r="%d" fill="#475569" fill-opacity="0.35"/>`, cx, cy, r)
	}

	colors := []string{"#172554", "#1e3a8a", "#0f172a", "#1e40af", "#172554"}
	for i, ch := range code {
		x := 26 + i*38 + randomIntRange(-3, 3)
		y := 46 + randomIntRange(-6, 6)
		rot := randomIntRange(-18, 18)
		col := colors[i%len(colors)]
		fmt.Fprintf(
			&b,
			`<text x="%d" y="%d" fill="%s" font-family="monospace, sans-serif" font-size="30" font-weight="800" transform="rotate(%d %d %d)">%c</text>`,
			x, y, col, rot, x, y, ch,
		)
	}

	b.WriteString(`</svg>`)
	return b.String()
}
