package auth

import (
	"context"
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
	preLoginTokenTTL   = 3 * time.Minute
	defaultPortalTTL   = 24 * time.Hour
)

var (
	ErrInvalidPortalToken         = errors.New("token sesi CAPTCHA portal tidak valid")
	ErrPortalTokenMismatch        = errors.New("token sesi CAPTCHA tidak cocok dengan akun atau sesi aktif")
	ErrPortalTokenRevoked         = errors.New("sesi portal telah diakhiri, silakan login kembali")
	ErrRevocationStoreUnavailable = errors.New("penyimpanan pencabutan token portal tidak tersedia")
)

type CaptchaChallenge struct {
	ChallengeToken string `json:"challenge_token"`
	ImageDataURL   string `json:"image_data_url"`
	ExpiresIn      int    `json:"expires_in"`
}

type PortalRevocationStore interface {
	RevokeToken(ctx context.Context, sid string, expiresAt time.Time) error
	IsTokenRevoked(ctx context.Context, sid string, now time.Time) (bool, error)
}

type CaptchaManager struct {
	key                         []byte
	portalTTL                   time.Duration
	revocationStore             PortalRevocationStore
	requirePersistentRevocation bool
	mu                          sync.Mutex
	challenges                  map[string]time.Time
	preTokens                   map[string]time.Time
	revokedPortals              map[string]time.Time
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
	portalTTL := defaultPortalTTL
	if raw := strings.TrimSpace(os.Getenv("JWT_EXPIRE_HOURS")); raw != "" {
		if hours, err := strconv.Atoi(raw); err == nil && hours > 0 {
			portalTTL = time.Duration(hours) * time.Hour
		}
	}
	return &CaptchaManager{
		key:            sum[:],
		portalTTL:      portalTTL,
		challenges:     make(map[string]time.Time),
		preTokens:      make(map[string]time.Time),
		revokedPortals: make(map[string]time.Time),
	}
}

func (m *CaptchaManager) SetRevocationStore(store PortalRevocationStore) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.revocationStore = store
}

func (m *CaptchaManager) SetRequirePersistentRevocation(required bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.requirePersistentRevocation = required
}

func (m *CaptchaManager) getRevocationConfig() (PortalRevocationStore, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.revocationStore, m.requirePersistentRevocation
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

// IssuePreLoginToken menerbitkan token CAPTCHA sementara sekali pakai setelah
// verifikasi Google reCAPTCHA berhasil, untuk ditukar saat inisiasi sesi portal.
func (m *CaptchaManager) IssuePreLoginToken() (string, time.Time, error) {
	id, err := randomHex(16)
	if err != nil {
		return "", time.Time{}, err
	}
	now := time.Now()
	exp := now.Add(preLoginTokenTTL)

	m.mu.Lock()
	m.cleanupMapsLocked(now)
	m.preTokens[id] = exp
	m.mu.Unlock()

	payload := fmt.Sprintf("pre.%s.%d", id, exp.Unix())
	sig := m.signString(payload)
	return payload + "." + sig, exp, nil
}

// ConsumePreLoginToken memvalidasi dan langsung menghanguskan token pre-login
// agar hanya dapat digunakan satu kali untuk memulai sesi portal Dishub.
func (m *CaptchaManager) ConsumePreLoginToken(token string) error {
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) != 4 || parts[0] != "pre" {
		return errors.New("token verifikasi CAPTCHA tidak valid atau sudah digunakan")
	}
	id, expStr, sig := parts[1], parts[2], parts[3]
	payload := parts[0] + "." + id + "." + expStr
	if !m.verifySignature(payload, sig) {
		return errors.New("tanda tangan token CAPTCHA tidak valid")
	}

	expUnix, err := strconv.ParseInt(expStr, 10, 64)
	if err != nil {
		return errors.New("masa berlaku token CAPTCHA tidak valid")
	}
	exp := time.Unix(expUnix, 0)
	now := time.Now()
	if now.After(exp) {
		m.consumePreID(id, now)
		return errors.New("token CAPTCHA sementara telah kedaluwarsa, silakan centang ulang CAPTCHA")
	}

	if !m.consumePreID(id, now) {
		return errors.New("token CAPTCHA sudah digunakan, silakan verifikasi ulang")
	}
	return nil
}

// IssuePortalSessionToken menerbitkan token portal yang terikat ke identitas
// dan sesi Supabase (auth_user_id + session_id) petugas Dishub.
func (m *CaptchaManager) IssuePortalSessionToken(authUserID, sessionID string) (string, time.Time, error) {
	uid := strings.TrimSpace(authUserID)
	if uid == "" {
		return "", time.Time{}, errors.New("identitas pengguna Supabase tidak valid")
	}
	sid, err := randomHex(16)
	if err != nil {
		return "", time.Time{}, err
	}
	now := time.Now()
	exp := now.Add(m.portalTTL)
	bindDigest := portalBindDigest(uid, sessionID)

	payload := fmt.Sprintf("portal.%s.%s.%d", sid, bindDigest, exp.Unix())
	sig := m.signString(payload)
	return payload + "." + sig, exp, nil
}

func (m *CaptchaManager) parseVerifiedPortalToken(token string) (sid, bindDigest string, exp time.Time, err error) {
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) != 5 || parts[0] != "portal" {
		return "", "", time.Time{}, ErrInvalidPortalToken
	}
	sid, bindDigest, expStr, sig := parts[1], parts[2], parts[3], parts[4]
	payload := parts[0] + "." + sid + "." + bindDigest + "." + expStr
	if !m.verifySignature(payload, sig) {
		return "", "", time.Time{}, fmt.Errorf("%w: tanda tangan tidak valid", ErrInvalidPortalToken)
	}
	expUnix, parseErr := strconv.ParseInt(expStr, 10, 64)
	if parseErr != nil {
		return "", "", time.Time{}, fmt.Errorf("%w: masa berlaku tidak valid", ErrInvalidPortalToken)
	}
	return sid, bindDigest, time.Unix(expUnix, 0), nil
}

func (m *CaptchaManager) checkPortalRevocation(ctx context.Context, sid string, now time.Time) (bool, error) {
	store, requirePersistent := m.getRevocationConfig()
	if store == nil {
		if requirePersistent {
			return true, fmt.Errorf("%w: store pencabutan persisten belum aktif", ErrRevocationStoreUnavailable)
		}
		return m.isPortalRevoked(sid, now), nil
	}

	revoked, err := store.IsTokenRevoked(ctx, sid, now)
	if err != nil {
		return true, fmt.Errorf("%w: gagal memeriksa status pencabutan sesi portal", ErrRevocationStoreUnavailable)
	}
	if revoked {
		return true, nil
	}
	return m.isPortalRevoked(sid, now), nil
}

// ValidatePortalSessionToken memeriksa keaslian, masa berlaku, status pencabutan,
// serta kecocokan ikatan identitas & sesi Supabase terhadap token portal.
func (m *CaptchaManager) ValidatePortalSessionToken(token, authUserID, sessionID string) (time.Time, error) {
	return m.ValidatePortalSessionTokenWithContext(context.Background(), token, authUserID, sessionID)
}

// ValidatePortalSessionTokenWithContext memvalidasi token portal dengan memeriksa
// daftar pencabutan persisten PostgreSQL secara fail-closed.
func (m *CaptchaManager) ValidatePortalSessionTokenWithContext(ctx context.Context, token, authUserID, sessionID string) (time.Time, error) {
	sid, bindDigest, exp, err := m.parseVerifiedPortalToken(token)
	if err != nil {
		return time.Time{}, err
	}

	now := time.Now()
	if now.After(exp) {
		return time.Time{}, fmt.Errorf("%w: sesi verifikasi CAPTCHA portal telah kedaluwarsa, silakan login kembali", ErrInvalidPortalToken)
	}

	revoked, err := m.checkPortalRevocation(ctx, sid, now)
	if err != nil {
		return time.Time{}, err
	}
	if revoked {
		m.mu.Lock()
		m.cleanupMapsLocked(now)
		m.revokedPortals[sid] = exp
		m.mu.Unlock()
		return time.Time{}, ErrPortalTokenRevoked
	}

	expectedBind := portalBindDigest(strings.TrimSpace(authUserID), sessionID)
	if !hmac.Equal([]byte(bindDigest), []byte(expectedBind)) {
		return time.Time{}, ErrPortalTokenMismatch
	}

	return exp, nil
}

// RevokeBoundPortalSessionTokenWithContext memvalidasi tanda tangan HMAC dan ikatan
// identitas + sesi Supabase sebelum mencabut token secara idempoten ke PostgreSQL.
func (m *CaptchaManager) RevokeBoundPortalSessionTokenWithContext(ctx context.Context, token, authUserID, sessionID string) (bool, error) {
	uid := strings.TrimSpace(authUserID)
	if uid == "" {
		return false, ErrPortalTokenMismatch
	}

	sid, bindDigest, exp, err := m.parseVerifiedPortalToken(token)
	if err != nil {
		return false, err
	}

	expectedBind := portalBindDigest(uid, sessionID)
	if !hmac.Equal([]byte(bindDigest), []byte(expectedBind)) {
		return false, ErrPortalTokenMismatch
	}

	store, requirePersistent := m.getRevocationConfig()
	if store == nil && requirePersistent {
		return false, fmt.Errorf("%w: store pencabutan persisten belum aktif", ErrRevocationStoreUnavailable)
	}

	now := time.Now()
	if now.After(exp) {
		return true, nil
	}

	revoked, err := m.checkPortalRevocation(ctx, sid, now)
	if err != nil {
		return false, err
	}
	if revoked {
		m.mu.Lock()
		m.cleanupMapsLocked(now)
		m.revokedPortals[sid] = exp
		m.mu.Unlock()
		return true, nil
	}

	if store != nil {
		if err := store.RevokeToken(ctx, sid, exp); err != nil {
			return false, fmt.Errorf("%w: gagal menyimpan status pencabutan token portal", ErrRevocationStoreUnavailable)
		}
	}

	m.mu.Lock()
	m.cleanupMapsLocked(now)
	m.revokedPortals[sid] = exp
	m.mu.Unlock()
	return false, nil
}

// RevokePortalSessionToken mencabut token portal secara persisten saat pengguna logout.
func (m *CaptchaManager) RevokePortalSessionToken(token string) error {
	return m.RevokePortalSessionTokenWithContext(context.Background(), token)
}

// RevokePortalSessionTokenWithContext memvalidasi token portal dan menyimpan
// status pencabutannya ke penyimpanan persisten (PostgreSQL) serta memori.
func (m *CaptchaManager) RevokePortalSessionTokenWithContext(ctx context.Context, token string) error {
	sid, _, exp, err := m.parseVerifiedPortalToken(token)
	if err != nil {
		return err
	}

	store, requirePersistent := m.getRevocationConfig()
	if store == nil && requirePersistent {
		return fmt.Errorf("%w: store pencabutan persisten belum aktif", ErrRevocationStoreUnavailable)
	}

	now := time.Now()
	if now.After(exp) {
		return nil
	}

	if store != nil {
		if err := store.RevokeToken(ctx, sid, exp); err != nil {
			return fmt.Errorf("%w: gagal menyimpan status pencabutan token portal", ErrRevocationStoreUnavailable)
		}
	}

	m.mu.Lock()
	m.cleanupMapsLocked(now)
	m.revokedPortals[sid] = exp
	m.mu.Unlock()
	return nil
}

// ValidateAnyToken memeriksa keabsahan token sesi CAPTCHA (pre-login, portal, atau verified lama)
// tanpa menghanguskannya, digunakan oleh endpoint GET /api/captcha/status.
func (m *CaptchaManager) ValidateAnyToken(token string) (time.Time, error) {
	return m.ValidateAnyTokenWithContext(context.Background(), token)
}

func (m *CaptchaManager) ValidateAnyTokenWithContext(ctx context.Context, token string) (time.Time, error) {
	trimmed := strings.TrimSpace(token)
	switch {
	case strings.HasPrefix(trimmed, "pre."):
		parts := strings.Split(trimmed, ".")
		if len(parts) != 4 {
			return time.Time{}, errors.New("token CAPTCHA tidak valid")
		}
		id, expStr, sig := parts[1], parts[2], parts[3]
		if !m.verifySignature("pre."+id+"."+expStr, sig) {
			return time.Time{}, errors.New("token CAPTCHA tidak terverifikasi")
		}
		expUnix, err := strconv.ParseInt(expStr, 10, 64)
		if err != nil {
			return time.Time{}, errors.New("masa berlaku token CAPTCHA tidak valid")
		}
		exp := time.Unix(expUnix, 0)
		now := time.Now()
		if now.After(exp) {
			return time.Time{}, errors.New("token CAPTCHA telah kedaluwarsa")
		}
		m.mu.Lock()
		_, exists := m.preTokens[id]
		m.mu.Unlock()
		if !exists {
			return time.Time{}, errors.New("token CAPTCHA sudah digunakan")
		}
		return exp, nil
	case strings.HasPrefix(trimmed, "portal."):
		sid, _, exp, err := m.parseVerifiedPortalToken(trimmed)
		if err != nil {
			return time.Time{}, err
		}
		now := time.Now()
		if now.After(exp) {
			return time.Time{}, fmt.Errorf("%w: sesi portal telah kedaluwarsa", ErrInvalidPortalToken)
		}
		revoked, err := m.checkPortalRevocation(ctx, sid, now)
		if err != nil {
			return time.Time{}, err
		}
		if revoked {
			return time.Time{}, ErrPortalTokenRevoked
		}
		return exp, nil
	default:
		return m.ValidateSessionToken(trimmed)
	}
}

func (m *CaptchaManager) consumePreID(id string, now time.Time) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cleanupMapsLocked(now)
	exp, exists := m.preTokens[id]
	if !exists {
		return false
	}
	delete(m.preTokens, id)
	return !now.After(exp)
}

func (m *CaptchaManager) isPortalRevoked(sid string, now time.Time) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cleanupMapsLocked(now)
	exp, revoked := m.revokedPortals[sid]
	return revoked && !now.After(exp)
}

func (m *CaptchaManager) cleanupMapsLocked(now time.Time) {
	m.cleanupExpiredLocked(now)
	for id, exp := range m.preTokens {
		if now.After(exp) {
			delete(m.preTokens, id)
		}
	}
	for sid, exp := range m.revokedPortals {
		if now.After(exp) {
			delete(m.revokedPortals, sid)
		}
	}
}

func portalBindDigest(authUserID, sessionID string) string {
	sum := sha256.Sum256([]byte("portal-bind:" + strings.TrimSpace(authUserID) + ":" + strings.TrimSpace(sessionID)))
	return hex.EncodeToString(sum[:16])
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
