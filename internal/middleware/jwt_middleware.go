package middleware

import (
	"context"
	"net/http"
	"strings"

	"peteng-backend/internal/auth"
	"peteng-backend/internal/repository"
)

type contextKey string

const (
	UserIDKey contextKey = "user_id"
	EmailKey  contextKey = "email"
	RoleKey   contextKey = "role"
)

// JWTMiddleware memvalidasi dua jenis Bearer token:
// 1. Token JWT internal (HS256) untuk aplikasi mobile warga dan kompatibilitas lama.
// 2. Token JWT Supabase Auth (ES256 / ECC P-256) via JWKS untuk petugas Dishub.
func JWTMiddleware(
	jwtManager *auth.JWTManager,
	supabaseVerifier *auth.SupabaseVerifier,
	dinasRepo repository.DinasPerhubunganRepository,
) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			authHeader := r.Header.Get("Authorization")
			if authHeader == "" {
				http.Error(
					w,
					"Authorization header diperlukan",
					http.StatusUnauthorized,
				)
				return
			}

			parts := strings.SplitN(authHeader, " ", 2)
			if len(parts) != 2 || parts[0] != "Bearer" {
				http.Error(
					w,
					"Format Authorization tidak valid",
					http.StatusUnauthorized,
				)
				return
			}

			tokenString := strings.TrimSpace(parts[1])
			if tokenString == "" {
				http.Error(
					w,
					"Token tidak boleh kosong",
					http.StatusUnauthorized,
				)
				return
			}

			// 1. Jalur fallback/utama token JWT internal (tetap menjaga autentikasi mobile warga).
			if jwtManager != nil {
				if claims, err := jwtManager.ValidateToken(tokenString); err == nil {
					ctx := context.WithValue(r.Context(), UserIDKey, claims.UserID)
					ctx = context.WithValue(ctx, EmailKey, claims.Email)
					ctx = context.WithValue(ctx, RoleKey, claims.Role)
					next.ServeHTTP(w, r.WithContext(ctx))
					return
				}
			}

			// 2. Jalur token JWT Supabase Auth (ES256 via JWKS).
			if supabaseVerifier != nil && supabaseVerifier.Enabled() && dinasRepo != nil {
				supaClaims, err := supabaseVerifier.ValidateToken(r.Context(), tokenString)
				if err != nil {
					http.Error(
						w,
						"Token tidak valid atau sudah expired",
						http.StatusUnauthorized,
					)
					return
				}

				dinas, err := dinasRepo.FindByAuthUserID(r.Context(), supaClaims.Subject)
				if err != nil {
					http.Error(
						w,
						"Akun Dinas Perhubungan tidak ditemukan untuk pengguna ini",
						http.StatusUnauthorized,
					)
					return
				}

				email := strings.TrimSpace(supaClaims.Email)
				if email == "" {
					email = dinas.Email
				}

				ctx := context.WithValue(r.Context(), UserIDKey, dinas.IDDinasPerhubungan)
				ctx = context.WithValue(ctx, EmailKey, email)
				ctx = context.WithValue(ctx, RoleKey, "dishub")
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}

			http.Error(
				w,
				"Token tidak valid atau sudah expired",
				http.StatusUnauthorized,
			)
		})
	}
}
