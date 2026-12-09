package auth

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestCaptchaChallengeVerifyAndSingleUse(t *testing.T) {
	mgr := NewCaptchaManagerWithSecret("test-secret-key-for-captcha")

	challenge, err := mgr.generateChallengeWithCode("AB34K")
	if err != nil {
		t.Fatalf("GenerateChallenge failed: %v", err)
	}
	if challenge.ChallengeToken == "" || challenge.ImageDataURL == "" {
		t.Fatal("expected non-empty challenge token and image")
	}

	// Correct case-insensitive answer should return a valid session token
	sessionToken, exp, err := mgr.VerifyAnswer(challenge.ChallengeToken, "ab34k")
	if err != nil {
		t.Fatalf("expected valid answer to succeed, got %v", err)
	}
	if sessionToken == "" || !exp.After(time.Now()) {
		t.Fatal("expected valid session token and future expiration")
	}
	if _, err := mgr.ValidateSessionToken(sessionToken); err != nil {
		t.Fatalf("ValidateSessionToken failed: %v", err)
	}

	// Replay of the same challenge must fail (single-use)
	if _, _, err := mgr.VerifyAnswer(challenge.ChallengeToken, "AB34K"); err == nil {
		t.Fatal("expected replayed challenge to be rejected")
	}

	// Wrong answer on a new challenge should fail and consume it
	c2, err := mgr.GenerateChallenge()
	if err != nil {
		t.Fatalf("GenerateChallenge failed: %v", err)
	}
	if _, _, err := mgr.VerifyAnswer(c2.ChallengeToken, "WRONG"); err == nil {
		t.Fatal("expected wrong answer to fail")
	}
	// Tampered token must fail
	if _, _, err := mgr.VerifyAnswer(c2.ChallengeToken+"x", "WRONG"); err == nil {
		t.Fatal("expected tampered token to fail")
	}
}

func TestCaptchaSessionValidation(t *testing.T) {
	mgr := NewCaptchaManagerWithSecret("test-secret-key-for-captcha")
	sid := "abcd"
	exp := time.Now().Add(time.Hour)
	payload := "verified." + sid + "." + formatInt64(exp.Unix())
	token := payload + "." + mgr.signString(payload)

	gotExp, err := mgr.ValidateSessionToken(token)
	if err != nil {
		t.Fatalf("expected valid session token, got %v", err)
	}
	if gotExp.Unix() != exp.Unix() {
		t.Fatalf("expected exp %d, got %d", exp.Unix(), gotExp.Unix())
	}

	if _, err := mgr.ValidateSessionToken(token + "tamper"); err == nil {
		t.Fatal("expected tampered session token to be rejected")
	}
}

func TestCaptchaPreLoginAndBoundPortalTokens(t *testing.T) {
	mgr := NewCaptchaManagerWithSecret("test-secret-key-for-portal")

	preTok, preExp, err := mgr.IssuePreLoginToken()
	if err != nil {
		t.Fatalf("IssuePreLoginToken failed: %v", err)
	}
	if preTok == "" || !preExp.After(time.Now()) {
		t.Fatal("expected valid pre-login token and future expiration")
	}
	if _, err := mgr.ValidateAnyToken(preTok); err != nil {
		t.Fatalf("ValidateAnyToken(pre) failed: %v", err)
	}
	if err := mgr.ConsumePreLoginToken(preTok); err != nil {
		t.Fatalf("first ConsumePreLoginToken failed: %v", err)
	}
	// Single-use pre-login token must reject replay
	if err := mgr.ConsumePreLoginToken(preTok); err == nil {
		t.Fatal("expected replayed pre-login token to be rejected")
	}

	portalTok, _, err := mgr.IssuePortalSessionToken("user-uuid-1", "sess-uuid-1")
	if err != nil {
		t.Fatalf("IssuePortalSessionToken failed: %v", err)
	}
	if _, err := mgr.ValidatePortalSessionToken(portalTok, "user-uuid-1", "sess-uuid-1"); err != nil {
		t.Fatalf("expected matching portal token to succeed, got: %v", err)
	}
	// Wrong user must fail
	if _, err := mgr.ValidatePortalSessionToken(portalTok, "user-uuid-2", "sess-uuid-1"); err == nil {
		t.Fatal("expected different user auth ID to fail")
	}
	// New session ID (e.g. re-login without new CAPTCHA) must fail
	if _, err := mgr.ValidatePortalSessionToken(portalTok, "user-uuid-1", "sess-uuid-2"); err == nil {
		t.Fatal("expected different session ID to fail")
	}
	// Logout revocation must fail
	mgr.RevokePortalSessionToken(portalTok)
	if _, err := mgr.ValidatePortalSessionToken(portalTok, "user-uuid-1", "sess-uuid-1"); err == nil {
		t.Fatal("expected revoked portal token to fail")
	}
}

func formatInt64(v int64) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

type stubPortalRevocationStore struct {
	mu        sync.Mutex
	revoked   map[string]time.Time
	revokeErr error
	checkErr  error
}

func newStubPortalRevocationStore() *stubPortalRevocationStore {
	return &stubPortalRevocationStore{
		revoked: make(map[string]time.Time),
	}
}

func (s *stubPortalRevocationStore) RevokeToken(_ context.Context, sid string, expiresAt time.Time) error {
	if s.revokeErr != nil {
		return s.revokeErr
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.revoked[sid] = expiresAt
	return nil
}

func (s *stubPortalRevocationStore) IsTokenRevoked(_ context.Context, sid string, now time.Time) (bool, error) {
	if s.checkErr != nil {
		return false, s.checkErr
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	exp, ok := s.revoked[sid]
	if !ok {
		return false, nil
	}
	if !exp.After(now) {
		delete(s.revoked, sid)
		return false, nil
	}
	return true, nil
}

func TestPortalSessionTokenRevocationPersistsAcrossManagerRestart(t *testing.T) {
	store := newStubPortalRevocationStore()
	mgr1 := NewCaptchaManagerWithSecret("shared-portal-secret")
	mgr1.SetRevocationStore(store)

	portalTok, _, err := mgr1.IssuePortalSessionToken("user-uuid-restart", "sess-restart")
	if err != nil {
		t.Fatalf("IssuePortalSessionToken failed: %v", err)
	}

	if err := mgr1.RevokePortalSessionTokenWithContext(context.Background(), portalTok); err != nil {
		t.Fatalf("RevokePortalSessionTokenWithContext failed: %v", err)
	}

	// Simulate process/container restart: fresh CaptchaManager with empty in-memory map, same persistent store & secret.
	mgr2 := NewCaptchaManagerWithSecret("shared-portal-secret")
	mgr2.SetRevocationStore(store)

	if _, err := mgr2.ValidatePortalSessionTokenWithContext(context.Background(), portalTok, "user-uuid-restart", "sess-restart"); err == nil {
		t.Fatal("expected revoked portal token to remain rejected after manager restart")
	}
	if _, err := mgr2.ValidateAnyTokenWithContext(context.Background(), portalTok); err == nil {
		t.Fatal("expected ValidateAnyTokenWithContext to reject revoked portal token after restart")
	}
}

func TestPortalSessionTokenRevocationFailsClosedOnStoreError(t *testing.T) {
	store := newStubPortalRevocationStore()
	mgr := NewCaptchaManagerWithSecret("shared-portal-secret")
	mgr.SetRevocationStore(store)

	portalTok, _, err := mgr.IssuePortalSessionToken("user-uuid-err", "sess-err")
	if err != nil {
		t.Fatalf("IssuePortalSessionToken failed: %v", err)
	}

	store.revokeErr = errors.New("db down")
	if err := mgr.RevokePortalSessionTokenWithContext(context.Background(), portalTok); err == nil {
		t.Fatal("expected RevokePortalSessionTokenWithContext to return store error")
	}

	store.revokeErr = nil
	store.checkErr = errors.New("db unreachable")
	if _, err := mgr.ValidatePortalSessionTokenWithContext(context.Background(), portalTok, "user-uuid-err", "sess-err"); !errors.Is(err, ErrRevocationStoreUnavailable) {
		t.Fatalf("expected ErrRevocationStoreUnavailable fail-closed when revocation store fails, got %v", err)
	}
}

func TestRevokeBoundPortalSessionTokenOwnershipAndIdempotency(t *testing.T) {
	store := newStubPortalRevocationStore()
	mgr := NewCaptchaManagerWithSecret("bound-revoke-secret")
	mgr.SetRevocationStore(store)
	mgr.SetRequirePersistentRevocation(true)

	portalTok, _, err := mgr.IssuePortalSessionToken("uuid-owner", "sess-owner")
	if err != nil {
		t.Fatalf("IssuePortalSessionToken failed: %v", err)
	}

	// Cross-user or cross-session revocation must fail BEFORE touching store
	if _, err := mgr.RevokeBoundPortalSessionTokenWithContext(context.Background(), portalTok, "uuid-other", "sess-owner"); !errors.Is(err, ErrPortalTokenMismatch) {
		t.Fatalf("expected ErrPortalTokenMismatch for different user, got %v", err)
	}
	if _, err := mgr.RevokeBoundPortalSessionTokenWithContext(context.Background(), portalTok, "uuid-owner", "sess-other"); !errors.Is(err, ErrPortalTokenMismatch) {
		t.Fatalf("expected ErrPortalTokenMismatch for different session, got %v", err)
	}

	// First bound revocation persists to store
	alreadyRevoked, err := mgr.RevokeBoundPortalSessionTokenWithContext(context.Background(), portalTok, "uuid-owner", "sess-owner")
	if err != nil || alreadyRevoked {
		t.Fatalf("expected first revocation to persist cleanly (alreadyRevoked=false), got alreadyRevoked=%v err=%v", alreadyRevoked, err)
	}

	// Second bound revocation is idempotent while still checking ownership and store health
	alreadyRevoked2, err := mgr.RevokeBoundPortalSessionTokenWithContext(context.Background(), portalTok, "uuid-owner", "sess-owner")
	if err != nil || !alreadyRevoked2 {
		t.Fatalf("expected second revocation to return alreadyRevoked=true without error, got alreadyRevoked=%v err=%v", alreadyRevoked2, err)
	}

	// Store failure must NOT fall back to in-memory cache
	store.checkErr = errors.New("postgres down")
	if _, err := mgr.ValidatePortalSessionTokenWithContext(context.Background(), portalTok, "uuid-owner", "sess-owner"); !errors.Is(err, ErrRevocationStoreUnavailable) {
		t.Fatalf("expected ErrRevocationStoreUnavailable even after caching in memory, got %v", err)
	}
	if _, err := mgr.RevokeBoundPortalSessionTokenWithContext(context.Background(), portalTok, "uuid-owner", "sess-owner"); !errors.Is(err, ErrRevocationStoreUnavailable) {
		t.Fatalf("expected ErrRevocationStoreUnavailable on logout check when DB down, got %v", err)
	}
}
