package auth

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	defaultJWKSCacheTTL    = 10 * time.Minute
	minJWKSRefreshInterval = 10 * time.Second
)

type SupabaseClaims struct {
	Email     string `json:"email"`
	Role      string `json:"role"`
	SessionID string `json:"session_id"`
	jwt.RegisteredClaims
}

type jwkKey struct {
	Kid string `json:"kid"`
	Kty string `json:"kty"`
	Crv string `json:"crv"`
	Alg string `json:"alg"`
	Use string `json:"use"`
	X   string `json:"x"`
	Y   string `json:"y"`
}

type jwksResponse struct {
	Keys []jwkKey `json:"keys"`
}

type SupabaseVerifier struct {
	supabaseURL string
	jwksURL     string
	issuer      string
	httpClient  *http.Client

	mu          sync.RWMutex
	keys        map[string]*ecdsa.PublicKey
	lastFetched time.Time
}

func NewSupabaseVerifierFromEnv() *SupabaseVerifier {
	return NewSupabaseVerifier(os.Getenv("SUPABASE_URL"))
}

func NewSupabaseVerifier(supabaseURL string) *SupabaseVerifier {
	base := strings.TrimRight(strings.TrimSpace(supabaseURL), "/")
	if base == "" {
		return &SupabaseVerifier{}
	}
	return &SupabaseVerifier{
		supabaseURL: base,
		jwksURL:     base + "/auth/v1/.well-known/jwks.json",
		issuer:      base + "/auth/v1",
		httpClient: &http.Client{
			Timeout: 10 * time.Second,
		},
		keys: make(map[string]*ecdsa.PublicKey),
	}
}

func (v *SupabaseVerifier) SetHTTPClient(client *http.Client) {
	if client != nil {
		v.httpClient = client
	}
}

func (v *SupabaseVerifier) Enabled() bool {
	return v != nil && v.supabaseURL != "" && v.jwksURL != ""
}

func (v *SupabaseVerifier) ValidateToken(ctx context.Context, tokenString string) (*SupabaseClaims, error) {
	if !v.Enabled() {
		return nil, errors.New("supabase auth belum dikonfigurasi")
	}

	token, err := jwt.ParseWithClaims(
		tokenString,
		&SupabaseClaims{},
		func(token *jwt.Token) (interface{}, error) {
			if token.Method.Alg() != jwt.SigningMethodES256.Alg() {
				return nil, fmt.Errorf("algoritma JWT tidak didukung: %s", token.Method.Alg())
			}
			kid, _ := token.Header["kid"].(string)
			return v.getPublicKey(ctx, kid)
		},
		jwt.WithValidMethods([]string{jwt.SigningMethodES256.Alg()}),
		jwt.WithIssuer(v.issuer),
		jwt.WithExpirationRequired(),
	)
	if err != nil {
		return nil, err
	}

	claims, ok := token.Claims.(*SupabaseClaims)
	if !ok || !token.Valid {
		return nil, errors.New("token Supabase tidak valid")
	}
	if strings.TrimSpace(claims.Subject) == "" {
		return nil, errors.New("sub pada token Supabase kosong")
	}
	return claims, nil
}

func (v *SupabaseVerifier) getPublicKey(ctx context.Context, kid string) (*ecdsa.PublicKey, error) {
	now := time.Now()

	v.mu.RLock()
	cacheValid := len(v.keys) > 0 && now.Sub(v.lastFetched) < defaultJWKSCacheTTL
	if cacheValid {
		if key, ok := selectKey(v.keys, kid); ok {
			v.mu.RUnlock()
			return key, nil
		}
	}
	v.mu.RUnlock()

	if err := v.refreshJWKS(ctx, kid); err != nil {
		return nil, err
	}

	v.mu.RLock()
	defer v.mu.RUnlock()
	if key, ok := selectKey(v.keys, kid); ok {
		return key, nil
	}
	return nil, errors.New("public key JWKS tidak ditemukan untuk token ini")
}

func (v *SupabaseVerifier) refreshJWKS(ctx context.Context, missingKid string) error {
	v.mu.Lock()
	defer v.mu.Unlock()

	now := time.Now()
	if len(v.keys) > 0 && now.Sub(v.lastFetched) < defaultJWKSCacheTTL {
		if _, ok := selectKey(v.keys, missingKid); ok {
			return nil
		}
		if now.Sub(v.lastFetched) < minJWKSRefreshInterval {
			return errors.New("public key JWKS belum tersedia pada cache terbaru")
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, v.jwksURL, nil)
	if err != nil {
		return err
	}

	resp, err := v.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("gagal mengambil JWKS Supabase: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("endpoint JWKS mengembalikan status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}

	var parsed jwksResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return fmt.Errorf("format JWKS tidak valid: %w", err)
	}

	nextKeys := make(map[string]*ecdsa.PublicKey)
	for _, k := range parsed.Keys {
		if k.Kty != "EC" || k.Crv != "P-256" {
			continue
		}
		if k.Alg != "" && k.Alg != jwt.SigningMethodES256.Alg() {
			continue
		}
		pub, err := parseECP256PublicKey(k.X, k.Y)
		if err != nil {
			continue
		}
		keyID := k.Kid
		if keyID == "" {
			keyID = "_default"
		}
		nextKeys[keyID] = pub
	}

	if len(nextKeys) == 0 {
		return errors.New("tidak ada kunci EC P-256 yang valid di JWKS")
	}

	v.keys = nextKeys
	v.lastFetched = now
	return nil
}

func selectKey(keys map[string]*ecdsa.PublicKey, kid string) (*ecdsa.PublicKey, bool) {
	if kid != "" {
		k, ok := keys[kid]
		return k, ok
	}
	if len(keys) == 1 {
		for _, k := range keys {
			return k, true
		}
	}
	k, ok := keys["_default"]
	return k, ok
}

func parseECP256PublicKey(xB64, yB64 string) (*ecdsa.PublicKey, error) {
	xBytes, err := decodeBase64URL(xB64)
	if err != nil {
		return nil, err
	}
	yBytes, err := decodeBase64URL(yB64)
	if err != nil {
		return nil, err
	}

	x := new(big.Int).SetBytes(xBytes)
	y := new(big.Int).SetBytes(yBytes)

	curve := elliptic.P256()
	if !curve.IsOnCurve(x, y) {
		return nil, errors.New("titik kunci publik tidak berada pada kurva P-256")
	}

	return &ecdsa.PublicKey{
		Curve: curve,
		X:     x,
		Y:     y,
	}, nil
}

func decodeBase64URL(value string) ([]byte, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(value), "=")
	if trimmed == "" {
		return nil, errors.New("komponen JWK kosong")
	}
	return base64.RawURLEncoding.DecodeString(trimmed)
}
