package auth

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func toJWK(kid string, pub *ecdsa.PublicKey) jwkKey {
	byteLen := (pub.Curve.Params().BitSize + 7) / 8
	xBytes := make([]byte, byteLen)
	yBytes := make([]byte, byteLen)
	pub.X.FillBytes(xBytes)
	pub.Y.FillBytes(yBytes)
	return jwkKey{
		Kid: kid,
		Kty: "EC",
		Crv: "P-256",
		Alg: "ES256",
		Use: "sig",
		X:   base64.RawURLEncoding.EncodeToString(xBytes),
		Y:   base64.RawURLEncoding.EncodeToString(yBytes),
	}
}

func TestSupabaseVerifierES256JWKS(t *testing.T) {
	priv1, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key 1: %v", err)
	}
	priv2, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key 2: %v", err)
	}

	const baseURL = "https://example.supabase.co"
	var rotated atomic.Bool

	verifier := NewSupabaseVerifier(baseURL)
	verifier.httpClient = &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.URL.Path != "/auth/v1/.well-known/jwks.json" {
				return &http.Response{
					StatusCode: http.StatusNotFound,
					Body:       io.NopCloser(bytes.NewReader(nil)),
				}, nil
			}
			keys := []jwkKey{toJWK("kid-1", &priv1.PublicKey)}
			if rotated.Load() {
				keys = append(keys, toJWK("kid-2", &priv2.PublicKey))
			}
			payload, _ := json.Marshal(jwksResponse{Keys: keys})
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(bytes.NewReader(payload)),
			}, nil
		}),
	}

	if !verifier.Enabled() {
		t.Fatal("expected verifier to be enabled")
	}

	now := time.Now()
	signToken := func(kid string, priv *ecdsa.PrivateKey, iss string, exp time.Time) string {
		claims := SupabaseClaims{
			Email: "petugas@dishub.go.id",
			Role:  "authenticated",
			RegisteredClaims: jwt.RegisteredClaims{
				Subject:   "11111111-2222-3333-4444-555555555555",
				Issuer:    iss,
				IssuedAt:  jwt.NewNumericDate(now),
				ExpiresAt: jwt.NewNumericDate(exp),
			},
		}
		tok := jwt.NewWithClaims(jwt.SigningMethodES256, claims)
		tok.Header["kid"] = kid
		s, err := tok.SignedString(priv)
		if err != nil {
			t.Fatalf("sign token: %v", err)
		}
		return s
	}

	// 1. Valid token with kid-1
	validTok := signToken("kid-1", priv1, baseURL+"/auth/v1", now.Add(time.Hour))
	claims, err := verifier.ValidateToken(context.Background(), validTok)
	if err != nil {
		t.Fatalf("expected valid ES256 token, got error: %v", err)
	}
	if claims.Subject != "11111111-2222-3333-4444-555555555555" || claims.Email != "petugas@dishub.go.id" {
		t.Fatalf("unexpected claims: %+v", claims)
	}

	// 2. Wrong issuer must fail
	badIssuerTok := signToken("kid-1", priv1, "https://evil.example/auth/v1", now.Add(time.Hour))
	if _, err := verifier.ValidateToken(context.Background(), badIssuerTok); err == nil {
		t.Fatal("expected wrong issuer to fail")
	}

	// 3. Expired token must fail
	expiredTok := signToken("kid-1", priv1, baseURL+"/auth/v1", now.Add(-time.Minute))
	if _, err := verifier.ValidateToken(context.Background(), expiredTok); err == nil {
		t.Fatal("expected expired token to fail")
	}

	// 4. HS256 token must be rejected (alg confusion protection)
	hsTok := jwt.NewWithClaims(jwt.SigningMethodHS256, SupabaseClaims{
		Email: "petugas@dishub.go.id",
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   "11111111-2222-3333-4444-555555555555",
			Issuer:    baseURL + "/auth/v1",
			ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour)),
		},
	})
	hsStr, _ := hsTok.SignedString([]byte("secret"))
	if _, err := verifier.ValidateToken(context.Background(), hsStr); err == nil {
		t.Fatal("expected HS256 token to be rejected")
	}

	// 5. Key rotation: bypass minJWKSRefreshInterval by resetting lastFetched, then validate kid-2
	rotated.Store(true)
	verifier.mu.Lock()
	verifier.lastFetched = time.Now().Add(-time.Minute)
	verifier.mu.Unlock()

	rotatedTok := signToken("kid-2", priv2, baseURL+"/auth/v1", now.Add(time.Hour))
	if _, err := verifier.ValidateToken(context.Background(), rotatedTok); err != nil {
		t.Fatalf("expected rotated kid-2 token to succeed, got %v", err)
	}
}
