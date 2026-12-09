package http

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"peteng-backend/internal/auth"
	"peteng-backend/internal/entity"
	"peteng-backend/internal/middleware"
)

type stubDinasUsecase struct {
	profile *entity.DinasPerhubungan
}

func (s *stubDinasUsecase) Register(context.Context, entity.RegisterDinasRequest) (*entity.DinasPerhubungan, error) {
	return nil, nil
}

func (s *stubDinasUsecase) Login(context.Context, entity.LoginDinasRequest) (*entity.DinasPerhubungan, string, error) {
	return nil, "", nil
}

func (s *stubDinasUsecase) GetByID(_ context.Context, idDinas int) (*entity.DinasPerhubungan, error) {
	if s.profile == nil || s.profile.IDDinasPerhubungan != idDinas {
		return nil, errors.New("not found")
	}
	return s.profile, nil
}

func (s *stubDinasUsecase) UpdateProfile(_ context.Context, idDinas int, req entity.UpdateDinasProfileRequest) (*entity.DinasPerhubungan, error) {
	if s.profile == nil || s.profile.IDDinasPerhubungan != idDinas {
		return nil, errors.New("not found")
	}
	if len(req.NamaDinasPerhubungan) < 3 {
		return nil, errors.New("nama petugas minimal 3 karakter")
	}
	s.profile.NamaDinasPerhubungan = req.NamaDinasPerhubungan
	s.profile.NomorTelepon = req.NomorTelepon
	return s.profile, nil
}

func TestDinasHandlerUpdateMe(t *testing.T) {
	uc := &stubDinasUsecase{
		profile: &entity.DinasPerhubungan{
			IDDinasPerhubungan:   5,
			NamaDinasPerhubungan: "Awal",
			Email:                "petugas@dishub.go.id",
			Role:                 "dishub",
		},
	}
	h := NewDinasPerhubunganHandler(uc)

	// Missing UserIDKey -> 401
	reqUnauth := httptest.NewRequest(http.MethodPatch, "/api/dinas/me", bytes.NewBufferString(`{"nama_dinas_perhubungan":"Baru"}`))
	recUnauth := httptest.NewRecorder()
	h.UpdateMe(recUnauth, reqUnauth)
	if recUnauth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without UserIDKey, got %d", recUnauth.Code)
	}

	// Short name -> 400
	reqBad := httptest.NewRequest(http.MethodPatch, "/api/dinas/me", bytes.NewBufferString(`{"nama_dinas_perhubungan":"AB"}`))
	reqBad = reqBad.WithContext(context.WithValue(reqBad.Context(), middleware.UserIDKey, 5))
	recBad := httptest.NewRecorder()
	h.UpdateMe(recBad, reqBad)
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on short name, got %d", recBad.Code)
	}

	// Valid update with phone -> 200 and updated JSON
	reqOK := httptest.NewRequest(http.MethodPatch, "/api/dinas/me", bytes.NewBufferString(`{"nama_dinas_perhubungan":"Agus Baru","nomor_telepon":"081234567890"}`))
	reqOK = reqOK.WithContext(context.WithValue(reqOK.Context(), middleware.UserIDKey, 5))
	recOK := httptest.NewRecorder()
	h.UpdateMe(recOK, reqOK)
	if recOK.Code != http.StatusOK {
		t.Fatalf("expected 200 on valid update, got %d (%s)", recOK.Code, recOK.Body.String())
	}

	var resp struct {
		Status string                  `json:"status"`
		User   entity.DinasPerhubungan `json:"user"`
	}
	if err := json.Unmarshal(recOK.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if resp.Status != "sukses" || resp.User.NamaDinasPerhubungan != "Agus Baru" || resp.User.NomorTelepon != "081234567890" {
		t.Fatalf("unexpected update response: %+v", resp)
	}
}

func TestDinasHandlerInitAndLogoutSession(t *testing.T) {
	uc := &stubDinasUsecase{
		profile: &entity.DinasPerhubungan{
			IDDinasPerhubungan:   5,
			NamaDinasPerhubungan: "Agus Heryanto",
			Email:                "petugas@dishub.go.id",
			Role:                 "dishub",
		},
	}
	h := NewDinasPerhubunganHandler(uc)
	mgr := auth.NewCaptchaManagerWithSecret("session-handler-test-secret")
	initFn := h.InitSession(mgr)
	logoutFn := h.LogoutSession(mgr)

	withDishubCtx := func(r *http.Request) *http.Request {
		ctx := context.WithValue(r.Context(), middleware.UserIDKey, 5)
		ctx = context.WithValue(ctx, middleware.AuthUserIDKey, "uuid-5")
		ctx = context.WithValue(ctx, middleware.SupabaseSessionIDKey, "sess-5")
		return r.WithContext(ctx)
	}

	// Missing X-Captcha-Token -> 401
	reqMissing := withDishubCtx(httptest.NewRequest(http.MethodPost, "/api/dinas/session", nil))
	recMissing := httptest.NewRecorder()
	initFn(recMissing, reqMissing)
	if recMissing.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when pre-login token missing, got %d", recMissing.Code)
	}

	// Valid pre-login token -> 200 and returns bound portal_captcha_token
	preTok, _, err := mgr.IssuePreLoginToken()
	if err != nil {
		t.Fatalf("IssuePreLoginToken: %v", err)
	}
	reqOK := withDishubCtx(httptest.NewRequest(http.MethodPost, "/api/dinas/session", nil))
	reqOK.Header.Set("X-Captcha-Token", preTok)
	recOK := httptest.NewRecorder()
	initFn(recOK, reqOK)
	if recOK.Code != http.StatusOK {
		t.Fatalf("expected 200 on InitSession, got %d (%s)", recOK.Code, recOK.Body.String())
	}
	var sessionResp struct {
		PortalCaptchaToken string `json:"portal_captcha_token"`
	}
	_ = json.Unmarshal(recOK.Body.Bytes(), &sessionResp)
	if sessionResp.PortalCaptchaToken == "" {
		t.Fatal("expected non-empty portal_captcha_token")
	}

	// Reusing same pre-login token -> 401
	reqReplay := withDishubCtx(httptest.NewRequest(http.MethodPost, "/api/dinas/session", nil))
	reqReplay.Header.Set("X-Captcha-Token", preTok)
	recReplay := httptest.NewRecorder()
	initFn(recReplay, reqReplay)
	if recReplay.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on replayed pre-login token, got %d", recReplay.Code)
	}

	// Logout revokes portal token
	reqLogout := withDishubCtx(httptest.NewRequest(http.MethodPost, "/api/dinas/logout", nil))
	reqLogout.Header.Set("X-Captcha-Token", sessionResp.PortalCaptchaToken)
	recLogout := httptest.NewRecorder()
	logoutFn(recLogout, reqLogout)
	if recLogout.Code != http.StatusOK {
		t.Fatalf("expected 200 on logout, got %d", recLogout.Code)
	}
	if _, err := mgr.ValidatePortalSessionToken(sessionResp.PortalCaptchaToken, "uuid-5", "sess-5"); err == nil {
		t.Fatal("expected portal token to be invalid after logout")
	}
}

type stubHandlerRevocationStore struct {
	mu        sync.Mutex
	revoked   map[string]time.Time
	revokeErr error
}

func (s *stubHandlerRevocationStore) RevokeToken(_ context.Context, sid string, expiresAt time.Time) error {
	if s.revokeErr != nil {
		return s.revokeErr
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.revoked == nil {
		s.revoked = make(map[string]time.Time)
	}
	s.revoked[sid] = expiresAt
	return nil
}

func (s *stubHandlerRevocationStore) IsTokenRevoked(_ context.Context, sid string, now time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	exp, ok := s.revoked[sid]
	return ok && exp.After(now), nil
}

func TestLogoutSessionPropagatesRevocationErrorAndMissingToken(t *testing.T) {
	handler := NewDinasPerhubunganHandler(&stubDinasUsecase{})
	store := &stubHandlerRevocationStore{}
	mgr := auth.NewCaptchaManagerWithSecret("handler-revoke-secret")
	mgr.SetRevocationStore(store)
	logoutFn := handler.LogoutSession(mgr)

	withDishubCtx := func(r *http.Request) *http.Request {
		ctx := context.WithValue(r.Context(), middleware.UserIDKey, 5)
		ctx = context.WithValue(ctx, middleware.AuthUserIDKey, "uuid-5")
		ctx = context.WithValue(ctx, middleware.SupabaseSessionIDKey, "sess-5")
		return r.WithContext(ctx)
	}

	// Missing X-Captcha-Token must return 401 instead of silent 200
	reqMissing := withDishubCtx(httptest.NewRequest(http.MethodPost, "/api/dinas/logout", nil))
	recMissing := httptest.NewRecorder()
	logoutFn(recMissing, reqMissing)
	if recMissing.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when X-Captcha-Token is missing, got %d", recMissing.Code)
	}

	portalTok, _, err := mgr.IssuePortalSessionToken("uuid-5", "sess-5")
	if err != nil {
		t.Fatalf("IssuePortalSessionToken: %v", err)
	}

	// Store failure must propagate as HTTP 503 instead of pretending logout succeeded or returning 401
	store.revokeErr = errors.New("postgres unavailable")
	reqErr := withDishubCtx(httptest.NewRequest(http.MethodPost, "/api/dinas/logout", nil))
	reqErr.Header.Set("X-Captcha-Token", portalTok)
	recErr := httptest.NewRecorder()
	logoutFn(recErr, reqErr)
	if recErr.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when revocation store fails, got %d (%s)", recErr.Code, recErr.Body.String())
	}

	// Token belonging to another user/session -> 403 Forbidden
	otherUserTok, _, _ := mgr.IssuePortalSessionToken("uuid-other", "sess-other")
	reqMismatch := withDishubCtx(httptest.NewRequest(http.MethodPost, "/api/dinas/logout", nil))
	reqMismatch.Header.Set("X-Captcha-Token", otherUserTok)
	recMismatch := httptest.NewRecorder()
	logoutFn(recMismatch, reqMismatch)
	if recMismatch.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when revoking token bound to another user/session, got %d (%s)", recMismatch.Code, recMismatch.Body.String())
	}

	// Once store recovers, logout persists revocation and second call is idempotent
	store.revokeErr = nil
	reqOK := withDishubCtx(httptest.NewRequest(http.MethodPost, "/api/dinas/logout", nil))
	reqOK.Header.Set("X-Captcha-Token", portalTok)
	recOK := httptest.NewRecorder()
	logoutFn(recOK, reqOK)
	if recOK.Code != http.StatusOK {
		t.Fatalf("expected 200 once store succeeds, got %d (%s)", recOK.Code, recOK.Body.String())
	}

	reqRepeat := withDishubCtx(httptest.NewRequest(http.MethodPost, "/api/dinas/logout", nil))
	reqRepeat.Header.Set("X-Captcha-Token", portalTok)
	recRepeat := httptest.NewRecorder()
	logoutFn(recRepeat, reqRepeat)
	if recRepeat.Code != http.StatusOK {
		t.Fatalf("expected 200 on idempotent repeat logout, got %d (%s)", recRepeat.Code, recRepeat.Body.String())
	}
	var repeatBody struct {
		AlreadyRevoked bool `json:"already_revoked"`
	}
	_ = json.Unmarshal(recRepeat.Body.Bytes(), &repeatBody)
	if !repeatBody.AlreadyRevoked {
		t.Fatal("expected already_revoked=true on repeat logout")
	}

	restartedMgr := auth.NewCaptchaManagerWithSecret("handler-revoke-secret")
	restartedMgr.SetRevocationStore(store)
	if _, err := restartedMgr.ValidatePortalSessionTokenWithContext(context.Background(), portalTok, "uuid-5", "sess-5"); err == nil {
		t.Fatal("expected revoked token to stay invalid after manager restart")
	}
}
