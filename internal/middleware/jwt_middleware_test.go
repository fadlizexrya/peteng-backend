package middleware

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"peteng-backend/internal/auth"
	"peteng-backend/internal/entity"

	"github.com/golang-jwt/jwt/v5"
)

type stubRoundTripper func(*http.Request) (*http.Response, error)

func (f stubRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

type stubDinasRepo struct {
	byAuthID map[string]*entity.DinasPerhubungan
}

func (s *stubDinasRepo) EnsureSchema(context.Context) error {
	return nil
}

func (s *stubDinasRepo) Create(context.Context, *entity.DinasPerhubungan) error {
	return nil
}

func (s *stubDinasRepo) FindByEmail(context.Context, string) (*entity.DinasPerhubungan, error) {
	return nil, errors.New("not implemented")
}

func (s *stubDinasRepo) FindByAuthUserID(_ context.Context, authUserID string) (*entity.DinasPerhubungan, error) {
	d, ok := s.byAuthID[authUserID]
	if !ok {
		return nil, errors.New("not found")
	}
	return d, nil
}

func (s *stubDinasRepo) FindByID(context.Context, int) (*entity.DinasPerhubungan, error) {
	return nil, errors.New("not implemented")
}

func (s *stubDinasRepo) UpdateProfile(context.Context, int, string, string) (*entity.DinasPerhubungan, error) {
	return nil, errors.New("not implemented")
}

func TestDualJWTMiddlewareSupportsSupabaseAndWarga(t *testing.T) {
	t.Setenv("JWT_SECRET", "test-jwt-secret-for-dual-middleware")
	jwtMgr := auth.NewJWTManager()

	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate EC key: %v", err)
	}

	byteLen := (priv.PublicKey.Curve.Params().BitSize + 7) / 8
	xBytes := make([]byte, byteLen)
	yBytes := make([]byte, byteLen)
	priv.PublicKey.X.FillBytes(xBytes)
	priv.PublicKey.Y.FillBytes(yBytes)

	const baseURL = "https://example.supabase.co"
	supaVerifier := auth.NewSupabaseVerifier(baseURL)
	supaVerifier.SetHTTPClient(&http.Client{
		Transport: stubRoundTripper(func(r *http.Request) (*http.Response, error) {
			payload, _ := json.Marshal(map[string]interface{}{
				"keys": []map[string]string{
					{
						"kid": "k1",
						"kty": "EC",
						"crv": "P-256",
						"alg": "ES256",
						"use": "sig",
						"x":   base64.RawURLEncoding.EncodeToString(xBytes),
						"y":   base64.RawURLEncoding.EncodeToString(yBytes),
					},
				},
			})
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(bytes.NewReader(payload)),
			}, nil
		}),
	})

	repo := &stubDinasRepo{
		byAuthID: map[string]*entity.DinasPerhubungan{
			"uuid-petugas-1": {
				IDDinasPerhubungan:   42,
				AuthUserID:           "uuid-petugas-1",
				NamaDinasPerhubungan: "Petugas Uji",
				Email:                "petugas@dishub.go.id",
			},
		},
	}

	mw := JWTMiddleware(jwtMgr, supaVerifier, repo)

	// 1. Supabase ES256 token sets Dishub ID, email, and role="dishub"
	supaClaims := auth.SupabaseClaims{
		Email:     "petugas@dishub.go.id",
		Role:      "authenticated",
		SessionID: "sess-1",
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   "uuid-petugas-1",
			Issuer:    baseURL + "/auth/v1",
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		},
	}
	supaTok := jwt.NewWithClaims(jwt.SigningMethodES256, supaClaims)
	supaTok.Header["kid"] = "k1"
	supaTokenStr, err := supaTok.SignedString(priv)
	if err != nil {
		t.Fatalf("sign supabase token: %v", err)
	}

	var gotID int
	var gotEmail, gotRole string
	handler := mw(RequireRole("dishub")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotID, _ = r.Context().Value(UserIDKey).(int)
		gotEmail, _ = r.Context().Value(EmailKey).(string)
		gotRole, _ = r.Context().Value(RoleKey).(string)
		w.WriteHeader(http.StatusOK)
	})))

	req := httptest.NewRequest(http.MethodGet, "/api/dinas/me", nil)
	req.Header.Set("Authorization", "Bearer "+supaTokenStr)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid supabase dishub token, got %d (%s)", rec.Code, rec.Body.String())
	}
	if gotID != 42 || gotEmail != "petugas@dishub.go.id" || gotRole != "dishub" {
		t.Fatalf("unexpected context values: id=%d email=%q role=%q", gotID, gotEmail, gotRole)
	}

	// 2. Legacy warga HS256 token still passes warga route and is rejected from dishub route
	wargaTokenStr, err := jwtMgr.GenerateToken(7, "warga@example.com", "warga")
	if err != nil {
		t.Fatalf("generate warga token: %v", err)
	}

	wargaHandler := mw(RequireRole("warga")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotID, _ = r.Context().Value(UserIDKey).(int)
		gotRole, _ = r.Context().Value(RoleKey).(string)
		w.WriteHeader(http.StatusOK)
	})))

	reqWarga := httptest.NewRequest(http.MethodGet, "/api/warga/laporan", nil)
	reqWarga.Header.Set("Authorization", "Bearer "+wargaTokenStr)
	recWarga := httptest.NewRecorder()
	wargaHandler.ServeHTTP(recWarga, reqWarga)
	if recWarga.Code != http.StatusOK || gotID != 7 || gotRole != "warga" {
		t.Fatalf("expected warga token to succeed with id=7 role=warga, got code=%d id=%d role=%q", recWarga.Code, gotID, gotRole)
	}

	// Warga token on Dishub route -> 403 Forbidden
	reqWargaToDishub := httptest.NewRequest(http.MethodGet, "/api/dinas/me", nil)
	reqWargaToDishub.Header.Set("Authorization", "Bearer "+wargaTokenStr)
	recForbidden := httptest.NewRecorder()
	handler.ServeHTTP(recForbidden, reqWargaToDishub)
	if recForbidden.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for warga token on dishub route, got %d", recForbidden.Code)
	}

	// 3. RequirePortalCaptcha blocks direct Supabase login without X-Captcha-Token or wrong session
	captchaMgr := auth.NewCaptchaManagerWithSecret("portal-mw-secret")
	portalHandler := mw(RequireRole("dishub")(RequirePortalCaptcha(captchaMgr)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))))

	// Direct Supabase token without X-Captcha-Token -> 401
	reqNoCaptcha := httptest.NewRequest(http.MethodGet, "/api/dinas/me", nil)
	reqNoCaptcha.Header.Set("Authorization", "Bearer "+supaTokenStr)
	recNoCaptcha := httptest.NewRecorder()
	portalHandler.ServeHTTP(recNoCaptcha, reqNoCaptcha)
	if recNoCaptcha.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when X-Captcha-Token missing, got %d", recNoCaptcha.Code)
	}

	// Valid bound portal token -> 200
	portalTok, _, err := captchaMgr.IssuePortalSessionToken("uuid-petugas-1", "sess-1")
	if err != nil {
		t.Fatalf("IssuePortalSessionToken: %v", err)
	}
	reqWithCaptcha := httptest.NewRequest(http.MethodGet, "/api/dinas/me", nil)
	reqWithCaptcha.Header.Set("Authorization", "Bearer "+supaTokenStr)
	reqWithCaptcha.Header.Set("X-Captcha-Token", portalTok)
	recWithCaptcha := httptest.NewRecorder()
	portalHandler.ServeHTTP(recWithCaptcha, reqWithCaptcha)
	if recWithCaptcha.Code != http.StatusOK {
		t.Fatalf("expected 200 with valid bound portal token, got %d (%s)", recWithCaptcha.Code, recWithCaptcha.Body.String())
	}

	// Portal token issued for a different session_id -> 401
	otherSessionTok, _, _ := captchaMgr.IssuePortalSessionToken("uuid-petugas-1", "sess-other")
	reqOtherSession := httptest.NewRequest(http.MethodGet, "/api/dinas/me", nil)
	reqOtherSession.Header.Set("Authorization", "Bearer "+supaTokenStr)
	reqOtherSession.Header.Set("X-Captcha-Token", otherSessionTok)
	recOtherSession := httptest.NewRecorder()
	portalHandler.ServeHTTP(recOtherSession, reqOtherSession)
	if recOtherSession.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for portal token bound to different session, got %d", recOtherSession.Code)
	}

	// Revoked portal token after logout -> 401
	captchaMgr.RevokePortalSessionToken(portalTok)
	reqRevoked := httptest.NewRequest(http.MethodGet, "/api/dinas/me", nil)
	reqRevoked.Header.Set("Authorization", "Bearer "+supaTokenStr)
	reqRevoked.Header.Set("X-Captcha-Token", portalTok)
	recRevoked := httptest.NewRecorder()
	portalHandler.ServeHTTP(recRevoked, reqRevoked)
	if recRevoked.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for revoked portal token, got %d", recRevoked.Code)
	}

	// Persistent revocation survives CaptchaManager restart and store error fails closed -> 401
	sharedStore := &stubMiddlewareRevocationStore{}
	mgrBeforeRestart := auth.NewCaptchaManagerWithSecret("restart-mw-secret")
	mgrBeforeRestart.SetRevocationStore(sharedStore)
	persistentTok, _, err := mgrBeforeRestart.IssuePortalSessionToken("uuid-petugas-1", "sess-1")
	if err != nil {
		t.Fatalf("IssuePortalSessionToken persistent: %v", err)
	}
	if err := mgrBeforeRestart.RevokePortalSessionTokenWithContext(context.Background(), persistentTok); err != nil {
		t.Fatalf("RevokePortalSessionTokenWithContext: %v", err)
	}

	mgrAfterRestart := auth.NewCaptchaManagerWithSecret("restart-mw-secret")
	mgrAfterRestart.SetRevocationStore(sharedStore)
	restartedPortalHandler := mw(RequireRole("dishub")(RequirePortalCaptcha(mgrAfterRestart)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))))

	reqAfterRestart := httptest.NewRequest(http.MethodGet, "/api/dinas/me", nil)
	reqAfterRestart.Header.Set("Authorization", "Bearer "+supaTokenStr)
	reqAfterRestart.Header.Set("X-Captcha-Token", persistentTok)
	recAfterRestart := httptest.NewRecorder()
	restartedPortalHandler.ServeHTTP(recAfterRestart, reqAfterRestart)
	if recAfterRestart.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for persistently revoked token after restart, got %d", recAfterRestart.Code)
	}

	// Non-revoked token must fail closed with 503 (not masked as 401) when revocation store errors
	activeTok, _, _ := mgrAfterRestart.IssuePortalSessionToken("uuid-petugas-1", "sess-1")
	sharedStore.checkErr = errors.New("db unavailable")
	reqStoreErr := httptest.NewRequest(http.MethodGet, "/api/dinas/me", nil)
	reqStoreErr.Header.Set("Authorization", "Bearer "+supaTokenStr)
	reqStoreErr.Header.Set("X-Captcha-Token", activeTok)
	recStoreErr := httptest.NewRecorder()
	restartedPortalHandler.ServeHTTP(recStoreErr, reqStoreErr)
	if recStoreErr.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 fail-closed on revocation store error, got %d", recStoreErr.Code)
	}

	// Expired Supabase JWT must be rejected at JWTMiddleware (401) before reaching any Dishub handler
	expiredClaims := supaClaims
	expiredClaims.ExpiresAt = jwt.NewNumericDate(time.Now().Add(-5 * time.Minute))
	expiredTok := jwt.NewWithClaims(jwt.SigningMethodES256, expiredClaims)
	expiredTok.Header["kid"] = "k1"
	expiredTokenStr, err := expiredTok.SignedString(priv)
	if err != nil {
		t.Fatalf("sign expired supabase token: %v", err)
	}
	logoutReached := false
	logoutMiddlewareOnly := mw(RequireRole("dishub")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		logoutReached = true
		w.WriteHeader(http.StatusOK)
	})))
	reqExpiredJWT := httptest.NewRequest(http.MethodPost, "/api/dinas/logout", nil)
	reqExpiredJWT.Header.Set("Authorization", "Bearer "+expiredTokenStr)
	reqExpiredJWT.Header.Set("X-Captcha-Token", activeTok)
	recExpiredJWT := httptest.NewRecorder()
	logoutMiddlewareOnly.ServeHTTP(recExpiredJWT, reqExpiredJWT)
	if recExpiredJWT.Code != http.StatusUnauthorized || logoutReached {
		t.Fatalf("expected expired JWT to return 401 before handler runs, got code=%d reached=%v", recExpiredJWT.Code, logoutReached)
	}
}

type stubMiddlewareRevocationStore struct {
	mu       sync.Mutex
	revoked  map[string]time.Time
	checkErr error
}

func (s *stubMiddlewareRevocationStore) RevokeToken(_ context.Context, sid string, expiresAt time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.revoked == nil {
		s.revoked = make(map[string]time.Time)
	}
	s.revoked[sid] = expiresAt
	return nil
}

func (s *stubMiddlewareRevocationStore) IsTokenRevoked(_ context.Context, sid string, now time.Time) (bool, error) {
	if s.checkErr != nil {
		return false, s.checkErr
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	exp, ok := s.revoked[sid]
	return ok && exp.After(now), nil
}
