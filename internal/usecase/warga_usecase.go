package usecase

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"math/big"
	"os"
	"strings"
	"time"

	"peteng-backend/internal/auth"
	"peteng-backend/internal/domain"
	"peteng-backend/internal/mailer"
	"peteng-backend/internal/repository"

	"golang.org/x/crypto/bcrypt"
	"google.golang.org/api/idtoken"
)

const (
	verificationTTL      = 15 * time.Minute
	maxVerificationTries = 5
)

var (
	ErrInvalidInput          = errors.New("data pendaftaran tidak valid")
	ErrEmailRegistered       = errors.New("email sudah terdaftar")
	ErrEmailNotVerified      = errors.New("email belum diverifikasi. Cek kotak masuk email kamu")
	ErrUserNotFound          = errors.New("Akun belum terdaftar. Silakan Sign Up terlebih dahulu.")
	ErrWrongPassword         = errors.New("Password salah")
	ErrInvalidOldPassword    = errors.New("Kata sandi saat ini tidak sesuai.")
	ErrGoogleAccount         = errors.New("Akun ini terdaftar dengan Google. Silakan masuk dengan Google, lalu atur kata sandi PETENG di Profil.")
	ErrInvalidCode           = errors.New("kode verifikasi salah")
	ErrCodeExpired           = errors.New("kode verifikasi sudah kedaluwarsa. Minta kode baru")
	ErrTooManyAttempts       = errors.New("terlalu banyak percobaan. Minta kode verifikasi baru")
	ErrInvalidGoogleToken    = errors.New("token Google tidak valid")
	ErrGoogleNotConfigured   = errors.New("login Google belum dikonfigurasi di server")
	ErrGoogleEmailUnverified = errors.New("email Google belum terverifikasi")
)

type WargaUsecase struct {
	repo   *repository.WargaRepository
	jwt    *auth.JWTManager
	mailer *mailer.Mailer
	secret []byte
}

func NewWargaUsecase(
	repo *repository.WargaRepository,
	jwt *auth.JWTManager,
	mail *mailer.Mailer,
) *WargaUsecase {
	secret := os.Getenv("JWT_SECRET")

	if secret == "" {
		secret = "peteng-dev-secret"
	}

	return &WargaUsecase{
		repo:   repo,
		jwt:    jwt,
		mailer: mail,
		secret: []byte(secret),
	}
}

func (u *WargaUsecase) GetPelaporProfil(ctx context.Context, idWarga int) (*domain.PelaporProfil, error) {
	if idWarga <= 0 {
		return nil, ErrInvalidInput
	}
	pelapor, err := u.repo.GetPelaporByID(ctx, idWarga)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, ErrUserNotFound
		}
		return nil, err
	}
	return pelapor, nil
}

type RegisterResult struct {
	Message   string `json:"message"`
	Email     string `json:"email"`
	EmailSent bool   `json:"email_sent"`
	DebugCode string `json:"debug_code,omitempty"`
}

func (u *WargaUsecase) Register(
	ctx context.Context,
	req *domain.RegisterReq,
) (*RegisterResult, error) {
	nama := strings.TrimSpace(req.Nama)
	email := normalizeEmail(req.Email)
	telepon := strings.TrimSpace(req.NomorTelepon)

	if nama == "" || email == "" || len(req.Password) < 8 {
		return nil, ErrInvalidInput
	}

	existing, err := u.repo.GetByEmail(ctx, email)

	if err == nil {
		if existing.EmailVerified {
			return nil, ErrEmailRegistered
		}

		// Akun sudah ada tapi belum diverifikasi: kirim kode baru.
		return u.issueAndSend(ctx, existing, "Kode verifikasi baru sudah dikirim ke email kamu.")
	}

	if !errors.Is(err, repository.ErrNotFound) {
		return nil, err
	}

	hashedPassword, err := bcrypt.GenerateFromPassword(
		[]byte(req.Password),
		bcrypt.DefaultCost,
	)
	if err != nil {
		return nil, err
	}

	// Data pendaftaran baru disimpan di warga_pending, belum masuk tabel warga.
	pending := &domain.PendingWarga{
		Nama:          nama,
		Email:         email,
		PasswordEmail: string(hashedPassword),
		NomorTelepon:  telepon,
		AuthProvider:  "local",
		PasswordSet:   true,
	}

	existingPending, err := u.repo.GetPendingByEmail(ctx, email)
	if err == nil {
		existingPending.Nama = nama
		existingPending.PasswordEmail = string(hashedPassword)
		existingPending.NomorTelepon = telepon
		existingPending.GoogleID = nil
		existingPending.AuthProvider = "local"
		existingPending.PasswordSet = true
		pending = existingPending

		if err := u.repo.UpdatePendingWarga(ctx, pending); err != nil {
			return nil, err
		}
	} else if errors.Is(err, repository.ErrNotFound) {
		if err := u.repo.CreatePendingWarga(ctx, pending); err != nil {
			return nil, err
		}
	} else {
		return nil, err
	}

	return u.issueAndSendPending(
		ctx,
		pending,
		"Kode verifikasi sudah dikirim ke email kamu. Selesaikan verifikasi OTP untuk mengaktifkan akun.",
	)
}

func (u *WargaUsecase) VerifyEmail(
	ctx context.Context,
	req *domain.VerifyEmailReq,
) (*domain.Warga, error) {
	email := normalizeEmail(req.Email)
	code := strings.TrimSpace(req.Code)

	if email == "" || code == "" {
		return nil, ErrInvalidCode
	}

	// Pendaftaran baru berada di tabel pending sampai OTP berhasil.
	pending, err := u.repo.GetPendingByEmail(ctx, email)
	if err == nil {
		return u.verifyPendingEmail(ctx, pending, code)
	}
	if !errors.Is(err, repository.ErrNotFound) {
		return nil, err
	}

	// Fallback untuk akun lama yang sudah sempat masuk tabel warga sebelum
	// alur warga_pending diterapkan.
	warga, err := u.repo.GetByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, ErrUserNotFound
		}

		return nil, err
	}

	if warga.EmailVerified {
		warga.PasswordEmail = ""
		return warga, nil
	}

	if warga.VerificationToken == "" || warga.VerificationExpiresAt == nil {
		return nil, ErrInvalidCode
	}

	if time.Now().After(*warga.VerificationExpiresAt) {
		return nil, ErrCodeExpired
	}

	if warga.VerificationAttempts >= maxVerificationTries {
		_ = u.repo.ClearVerification(ctx, email)
		return nil, ErrTooManyAttempts
	}

	expected := u.hashCode(email, code)

	if !hmac.Equal([]byte(expected), []byte(warga.VerificationToken)) {
		attempts, err := u.repo.IncrementVerificationAttempts(ctx, email)
		if err == nil && attempts >= maxVerificationTries {
			_ = u.repo.ClearVerification(ctx, email)
			return nil, ErrTooManyAttempts
		}

		return nil, ErrInvalidCode
	}

	if err := u.repo.MarkEmailVerified(ctx, email); err != nil {
		return nil, err
	}

	warga.EmailVerified = true
	warga.VerificationToken = ""
	warga.VerificationExpiresAt = nil
	warga.VerificationAttempts = 0
	warga.PasswordEmail = ""

	return warga, nil
}

func (u *WargaUsecase) verifyPendingEmail(
	ctx context.Context,
	pending *domain.PendingWarga,
	code string,
) (*domain.Warga, error) {
	if pending.VerificationToken == "" || pending.VerificationExpiresAt == nil {
		return nil, ErrInvalidCode
	}

	if time.Now().After(*pending.VerificationExpiresAt) {
		return nil, ErrCodeExpired
	}

	if pending.VerificationAttempts >= maxVerificationTries {
		_ = u.repo.ClearPendingVerification(ctx, pending.Email)
		return nil, ErrTooManyAttempts
	}

	expected := u.hashCode(pending.Email, code)

	if !hmac.Equal([]byte(expected), []byte(pending.VerificationToken)) {
		attempts, err := u.repo.IncrementPendingVerificationAttempts(ctx, pending.Email)
		if err == nil && attempts >= maxVerificationTries {
			_ = u.repo.ClearPendingVerification(ctx, pending.Email)
			return nil, ErrTooManyAttempts
		}

		return nil, ErrInvalidCode
	}

	warga, err := u.repo.ActivatePendingWarga(ctx, pending.Email)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, ErrInvalidCode
		}
		return nil, err
	}

	warga.PasswordEmail = ""

	return warga, nil
}

func (u *WargaUsecase) ResendVerification(
	ctx context.Context,
	req *domain.ResendVerificationReq,
) (*RegisterResult, error) {
	email := normalizeEmail(req.Email)

	if email == "" {
		return nil, ErrInvalidInput
	}

	pending, err := u.repo.GetPendingByEmail(ctx, email)
	if err == nil {
		return u.issueAndSendPending(ctx, pending, "Kode verifikasi baru sudah dikirim ke email kamu.")
	}
	if !errors.Is(err, repository.ErrNotFound) {
		return nil, err
	}

	warga, err := u.repo.GetByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, ErrUserNotFound
		}

		return nil, err
	}

	if warga.EmailVerified {
		return &RegisterResult{
			Message:   "Email kamu sudah terverifikasi. Silakan login.",
			EmailSent: false,
		}, nil
	}

	return u.issueAndSend(ctx, warga, "Kode verifikasi baru sudah dikirim ke email kamu.")
}

type LoginResult struct {
	Token string        `json:"token"`
	User  *domain.Warga `json:"user"`
}

func (u *WargaUsecase) Login(
	ctx context.Context,
	req *domain.LoginReq,
) (*LoginResult, error) {
	warga, err := u.repo.GetByEmail(ctx, normalizeEmail(req.Email))
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			// Kalau masih ada di pending, arahkan pengguna menyelesaikan OTP.
			pending, pendingErr := u.repo.GetPendingByEmail(ctx, normalizeEmail(req.Email))
			if pendingErr == nil && pending != nil {
				return nil, ErrEmailNotVerified
			}
			if pendingErr != nil && !errors.Is(pendingErr, repository.ErrNotFound) {
				return nil, pendingErr
			}

			return nil, ErrUserNotFound
		}

		return nil, err
	}

	if warga.AuthProvider == "google" && !warga.PasswordSet {
		return nil, ErrGoogleAccount
	}

	if err := bcrypt.CompareHashAndPassword(
		[]byte(warga.PasswordEmail),
		[]byte(req.Password),
	); err != nil {
		return nil, ErrWrongPassword
	}

	if !warga.EmailVerified {
		return nil, ErrEmailNotVerified
	}

	token, err := u.jwt.GenerateToken(warga.IDWarga, warga.Email, "warga")
	if err != nil {
		return nil, errors.New("gagal membuat token")
	}

	warga.PasswordEmail = ""

	return &LoginResult{Token: token, User: warga}, nil
}

func (u *WargaUsecase) RegisterWithGoogle(
	ctx context.Context,
	idToken string,
	password string,
) (*RegisterResult, error) {
	// Validasi password PETENG.
	if len(password) < 8 {
		return nil, ErrInvalidInput
	}

	clientIDs := googleClientIDs()
	if len(clientIDs) == 0 {
		return nil, ErrGoogleNotConfigured
	}

	// Validasi ID Token dari Google.
	payload, err := validateGoogleToken(
		ctx,
		strings.TrimSpace(idToken),
		clientIDs,
	)
	if err != nil {
		log.Printf("validasi token Google gagal: %v", err)
		return nil, ErrInvalidGoogleToken
	}

	email := normalizeEmail(
		claimString(payload.Claims, "email"),
	)

	if email == "" || !claimBool(payload.Claims, "email_verified") {
		return nil, ErrGoogleEmailUnverified
	}

	name := strings.TrimSpace(
		claimString(payload.Claims, "name"),
	)

	if name == "" {
		name = strings.Split(email, "@")[0]
	}

	googleID := strings.TrimSpace(payload.Subject)
	if googleID == "" {
		return nil, ErrInvalidGoogleToken
	}

	// Pastikan Google ID belum digunakan akun lain.
	existingGoogle, err := u.repo.GetByGoogleID(ctx, googleID)

	if err == nil && existingGoogle != nil {
		return nil, ErrEmailRegistered
	}

	if err != nil && !errors.Is(err, repository.ErrNotFound) {
		return nil, err
	}

	// Pastikan email belum digunakan akun yang sudah aktif.
	existingEmail, err := u.repo.GetByEmail(ctx, email)

	if err == nil && existingEmail != nil {
		return nil, ErrEmailRegistered
	}

	if err != nil && !errors.Is(err, repository.ErrNotFound) {
		return nil, err
	}

	// Hash password PETENG yang diisi saat Sign Up Google.
	hashedPassword, err := bcrypt.GenerateFromPassword(
		[]byte(password),
		bcrypt.DefaultCost,
	)
	if err != nil {
		return nil, err
	}

	// Simpan pendaftaran di warga_pending; akun baru masuk warga setelah OTP.
	pending := &domain.PendingWarga{
		Nama:          name,
		Email:         email,
		PasswordEmail: string(hashedPassword),
		NomorTelepon:  "",
		GoogleID:      &googleID,
		AuthProvider:  "google",
		PasswordSet:   true,
	}

	existingPending, err := u.repo.GetPendingByEmail(ctx, email)
	if err == nil {
		existingPending.Nama = name
		existingPending.PasswordEmail = string(hashedPassword)
		existingPending.NomorTelepon = ""
		existingPending.GoogleID = &googleID
		existingPending.AuthProvider = "google"
		existingPending.PasswordSet = true
		pending = existingPending

		if err := u.repo.UpdatePendingWarga(ctx, pending); err != nil {
			return nil, err
		}
	} else if errors.Is(err, repository.ErrNotFound) {
		if err := u.repo.CreatePendingWarga(ctx, pending); err != nil {
			return nil, err
		}
	} else {
		return nil, err
	}

	return u.issueAndSendPending(
		ctx,
		pending,
		"Kode verifikasi sudah dikirim ke email Google kamu. Selesaikan verifikasi OTP untuk mengaktifkan akun.",
	)
}

func (u *WargaUsecase) LoginWithGoogle(
	ctx context.Context,
	idToken string,
) (*LoginResult, error) {
	clientIDs := googleClientIDs()

	if len(clientIDs) == 0 {
		return nil, ErrGoogleNotConfigured
	}

	payload, err := validateGoogleToken(ctx, strings.TrimSpace(idToken), clientIDs)
	if err != nil {
		log.Printf("validasi token Google gagal: %v", err)
		return nil, ErrInvalidGoogleToken
	}

	email := strings.ToLower(strings.TrimSpace(claimString(payload.Claims, "email")))

	if email == "" || !claimBool(payload.Claims, "email_verified") {
		return nil, ErrGoogleEmailUnverified
	}

	googleID := strings.TrimSpace(payload.Subject)
	if googleID == "" {
		return nil, ErrInvalidGoogleToken
	}

	warga, err := u.repo.GetByGoogleID(ctx, googleID)

	if err != nil && !errors.Is(err, repository.ErrNotFound) {
		return nil, err
	}

	if warga == nil {
		warga, err = u.repo.GetByEmail(ctx, email)

		if err != nil {
			if errors.Is(err, repository.ErrNotFound) {
				// Kalau masih ada di pending, pengguna harus menyelesaikan OTP.
				pending, pendingErr := u.repo.GetPendingByEmail(ctx, email)
				if pendingErr == nil && pending != nil {
					return nil, ErrEmailNotVerified
				}
				if pendingErr != nil && !errors.Is(pendingErr, repository.ErrNotFound) {
					return nil, pendingErr
				}

				// Login tidak boleh membuat akun baru; pengguna harus Sign Up dulu.
				return nil, ErrUserNotFound
			}

			return nil, err
		}

		// Akun lokal dengan email sama: tautkan ke Google.
		if err := u.repo.UpdateGoogleID(ctx, warga.IDWarga, googleID); err != nil {
			return nil, err
		}

		if !warga.EmailVerified {
			if err := u.repo.MarkEmailVerified(ctx, email); err != nil {
				return nil, err
			}

			warga.EmailVerified = true
		}

		warga.GoogleID = &googleID
	}

	// Akun Google yang baru daftar wajib memverifikasi OTP email terlebih dulu.
	if !warga.EmailVerified {
		return nil, ErrEmailNotVerified
	}

	token, err := u.jwt.GenerateToken(warga.IDWarga, warga.Email, "warga")
	if err != nil {
		return nil, errors.New("gagal membuat token")
	}

	warga.PasswordEmail = ""

	return &LoginResult{Token: token, User: warga}, nil
}

// SetPassword membuat atau mengubah kata sandi PETENG milik warga yang sedang
// login. Akun Google yang belum punya kata sandi (password_set = false) boleh
// langsung mengaturnya tanpa password lama.
func (u *WargaUsecase) SetPassword(
	ctx context.Context,
	idWarga int,
	oldPassword string,
	newPassword string,
) (*domain.Warga, error) {
	if idWarga <= 0 || len(newPassword) < 8 {
		return nil, ErrInvalidInput
	}

	warga, err := u.repo.GetByID(ctx, idWarga)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, ErrUserNotFound
		}

		return nil, err
	}

	if warga.PasswordSet {
		if err := bcrypt.CompareHashAndPassword(
			[]byte(warga.PasswordEmail),
			[]byte(oldPassword),
		); err != nil {
			return nil, ErrInvalidOldPassword
		}
	}

	hashedPassword, err := bcrypt.GenerateFromPassword(
		[]byte(newPassword),
		bcrypt.DefaultCost,
	)
	if err != nil {
		return nil, err
	}

	if err := u.repo.UpdatePassword(ctx, idWarga, string(hashedPassword)); err != nil {
		return nil, err
	}

	warga.PasswordSet = true
	warga.PasswordEmail = ""

	return warga, nil
}

func (u *WargaUsecase) issueAndSendPending(
	ctx context.Context,
	pending *domain.PendingWarga,
	message string,
) (*RegisterResult, error) {
	code, err := generateCode()
	if err != nil {
		return nil, err
	}

	expiresAt := time.Now().Add(verificationTTL)
	tokenHash := u.hashCode(pending.Email, code)

	if err := u.repo.SetPendingVerification(
		ctx,
		pending.Email,
		tokenHash,
		expiresAt,
	); err != nil {
		return nil, err
	}

	pending.VerificationToken = tokenHash
	pending.VerificationExpiresAt = &expiresAt
	pending.VerificationAttempts = 0

	result := &RegisterResult{
		Message:   message,
		Email:     pending.Email,
		EmailSent: false,
	}

	if u.mailer != nil && u.mailer.Enabled() {
		if err := u.mailer.SendVerification(pending.Email, pending.Nama, code); err != nil {
			log.Printf("gagal mengirim email verifikasi ke %s: %v", pending.Email, err)
			result.Message = "Pendaftaran tersimpan, tetapi email verifikasi gagal dikirim. Coba kirim ulang."
		} else {
			result.EmailSent = true
		}
	} else if debugCodeAllowed() {
		// Mode dev: SMTP belum diisi, kode dicetak di log dan response.
		log.Printf("[DEV] Kode verifikasi untuk %s: %s", pending.Email, code)
		result.DebugCode = code
	} else {
		log.Printf(
			"PERINGATAN: SMTP belum dikonfigurasi, email verifikasi untuk %s tidak terkirim",
			pending.Email,
		)
	}

	return result, nil
}

func (u *WargaUsecase) issueAndSend(
	ctx context.Context,
	warga *domain.Warga,
	message string,
) (*RegisterResult, error) {
	code, err := generateCode()
	if err != nil {
		return nil, err
	}

	expiresAt := time.Now().Add(verificationTTL)
	tokenHash := u.hashCode(warga.Email, code)

	if err := u.repo.SetVerification(
		ctx,
		warga.Email,
		tokenHash,
		expiresAt,
	); err != nil {
		return nil, err
	}

	warga.VerificationToken = tokenHash
	warga.VerificationExpiresAt = &expiresAt
	warga.VerificationAttempts = 0

	result := &RegisterResult{
		Message:   message,
		Email:     warga.Email,
		EmailSent: false,
	}

	if u.mailer != nil && u.mailer.Enabled() {
		if err := u.mailer.SendVerification(warga.Email, warga.Nama, code); err != nil {
			log.Printf("gagal mengirim email verifikasi ke %s: %v", warga.Email, err)
			result.Message = "Akun dibuat, tetapi email verifikasi gagal dikirim. Coba kirim ulang."
		} else {
			result.EmailSent = true
		}
	} else if debugCodeAllowed() {
		// Mode dev: SMTP belum diisi, kode dicetak di log dan response.
		log.Printf("[DEV] Kode verifikasi untuk %s: %s", warga.Email, code)
		result.DebugCode = code
	} else {
		log.Printf(
			"PERINGATAN: SMTP belum dikonfigurasi, email verifikasi untuk %s tidak terkirim",
			warga.Email,
		)
	}

	return result, nil
}

// debugCodeAllowed hanya mengizinkan kode verifikasi tampil di response
// ketika APP_ENV bukan production.
func debugCodeAllowed() bool {
	return strings.ToLower(strings.TrimSpace(os.Getenv("APP_ENV"))) != "production"
}

func (u *WargaUsecase) hashCode(email string, code string) string {
	mac := hmac.New(sha256.New, u.secret)
	mac.Write([]byte(normalizeEmail(email)))
	mac.Write([]byte("|"))
	mac.Write([]byte(strings.TrimSpace(code)))

	return hex.EncodeToString(mac.Sum(nil))
}

func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func generateCode() (string, error) {
	number, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return "", err
	}

	return fmt.Sprintf("%06d", number.Int64()), nil
}

func randomHex(length int) (string, error) {
	buffer := make([]byte, length)

	if _, err := rand.Read(buffer); err != nil {
		return "", err
	}

	return hex.EncodeToString(buffer), nil
}

func googleClientIDs() []string {
	raw := os.Getenv("GOOGLE_CLIENT_ID")

	if strings.TrimSpace(raw) == "" {
		raw = os.Getenv("GOOGLE_CLIENT_IDS")
	}

	parts := strings.Split(raw, ",")
	result := make([]string, 0, len(parts))

	for _, part := range parts {
		if value := strings.TrimSpace(part); value != "" {
			result = append(result, value)
		}
	}

	return result
}

func validateGoogleToken(
	ctx context.Context,
	idToken string,
	clientIDs []string,
) (*idtoken.Payload, error) {
	if idToken == "" {
		return nil, errors.New("id token kosong")
	}

	var lastErr error

	for _, clientID := range clientIDs {
		payload, err := idtoken.Validate(ctx, idToken, clientID)
		if err == nil {
			return payload, nil
		}

		lastErr = err
	}

	return nil, lastErr
}

func claimString(claims map[string]interface{}, key string) string {
	value, ok := claims[key]
	if !ok || value == nil {
		return ""
	}

	if text, ok := value.(string); ok {
		return text
	}

	return fmt.Sprint(value)
}

func claimBool(claims map[string]interface{}, key string) bool {
	value, ok := claims[key]
	if !ok || value == nil {
		return false
	}

	switch typed := value.(type) {
	case bool:
		return typed
	case string:
		return strings.EqualFold(typed, "true")
	default:
		return false
	}
}
