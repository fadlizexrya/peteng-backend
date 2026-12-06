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
		Email: "petugas@dishub.go.id",
		Role:  "authenticated",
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
}
