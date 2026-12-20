package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"peteng-backend/config"
	"peteng-backend/internal/auth"
	deliveryHttp "peteng-backend/internal/delivery/http"
	"peteng-backend/internal/mailer"
	petengMiddleware "peteng-backend/internal/middleware"
	"peteng-backend/internal/notifikasi"
	"peteng-backend/internal/repository"
	"peteng-backend/internal/usecase"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"github.com/joho/godotenv"
)

func main() {
	// LOAD ENVIRONMENT VARIABLES
	err := godotenv.Load()

	if err != nil {
		log.Println(
			"Peringatan: Gagal membaca file .env atau file .env tidak ditemukan",
		)
	}

	// DATABASE CONNECTION
	db := config.ConnectDB()
	defer db.Close()

	// JWT MANAGER, SUPABASE VERIFIER & CAPTCHA MANAGER
	jwtManager := auth.NewJWTManager()
	supabaseVerifier := auth.NewSupabaseVerifierFromEnv()
	if supabaseVerifier.Enabled() {
		log.Println("Verifikasi JWT Supabase Auth (JWKS ES256) aktif.")
	} else {
		log.Println("Peringatan: SUPABASE_URL belum dikonfigurasi, verifikasi token Supabase nonaktif.")
	}
	captchaManager := auth.NewCaptchaManager()
	portalRevocationRepo := repository.NewPortalRevocationRepository(db)
	revocationCtx, cancelRevocationCheck := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancelRevocationCheck()
	if err := initPortalRevocation(revocationCtx, portalRevocationRepo, portalRevocationRepo, captchaManager); err != nil {
		log.Fatalf("Startup backend dihentikan: %v", err)
	}
	recaptchaVerifier := auth.NewRecaptchaVerifierFromEnv()
	if recaptchaVerifier.Enabled() {
		log.Println("Verifikasi Google reCAPTCHA v2 aktif.")
	} else {
		log.Println("Peringatan: RECAPTCHA_SECRET_KEY belum dikonfigurasi, verifikasi reCAPTCHA akan ditolak.")
	}
	captchaHandler := deliveryHttp.NewCaptchaHandlerWithRecaptcha(captchaManager, recaptchaVerifier)
	webRecaptchaVerifier := auth.NewWebRecaptchaVerifierFromEnv()
	webCaptchaHandler := deliveryHttp.NewCaptchaHandlerWithRecaptcha(captchaManager, webRecaptchaVerifier)

	// SETUP WARGA
	wargaRepo := repository.NewWargaRepository(db)

	// Tambahkan kolom verifikasi email & Google secara otomatis.
	if err := wargaRepo.EnsureAuthSchema(context.Background()); err != nil {
		log.Printf(
			"Peringatan: gagal menyiapkan kolom auth (jalankan SQL migrasi manual): %v",
			err,
		)
	}

	mailService := mailer.NewFromEnv()

	if mailService.Enabled() {
		log.Println("SMTP email verifikasi aktif.")
	} else {
		log.Println(
			"SMTP belum dikonfigurasi. Email verifikasi tidak akan terkirim " +
				"(mode dev menampilkan kode di log dan response).",
		)
	}

	wargaUsecase := usecase.NewWargaUsecase(
		wargaRepo,
		jwtManager,
		mailService,
	)

	wargaHandler := deliveryHttp.NewWargaHandler(
		wargaUsecase,
	)
	wargaHandler.SetCaptchaManager(captchaManager)

	// SETUP NOTIFIKASI PUSH (FCM)
	notifikasiRepo := repository.NewNotifikasiRepository(db)

	if err := notifikasiRepo.EnsureSchema(context.Background()); err != nil {
		log.Printf(
			"Peringatan: gagal menyiapkan kolom token notifikasi: %v",
			err,
		)
	}

	fcmClient, err := notifikasi.NewFromEnv()
	if err != nil {
		log.Printf("Notifikasi push nonaktif: %v", err)
		fcmClient = nil
	} else {
		log.Println("Notifikasi push FCM aktif.")
	}

	notifikasiUsecase := usecase.NewNotifikasiUsecase(
		notifikasiRepo,
		fcmClient,
	)
	notifikasiHandler := deliveryHttp.NewNotifikasiHandler(
		notifikasiUsecase,
	)

	// SETUP VALIDASI AI
	validasiAIRepo := repository.NewValidasiAIRepository(db)
	if err := validasiAIRepo.EnsureSchema(context.Background()); err != nil {
		log.Printf(
			"Peringatan: gagal menyiapkan indeks validasi AI: %v",
			err,
		)
	}
	aiClient := usecase.NewHTTPAIServiceClient(os.Getenv("AI_SERVICE_URL"))
	validasiAIUsecase := usecase.NewValidasiAIUsecase(validasiAIRepo, aiClient)
	validasiAIUsecase.SetNotifier(notifikasiUsecase)

	// SETUP LAPORAN
	laporanRepo := repository.NewLaporanRepository(db)
	if err := laporanRepo.EnsureSchema(context.Background()); err != nil {
		log.Printf(
			"Peringatan: gagal menyiapkan kolom penanganan laporan: %v",
			err,
		)
	}
	progresRepo := repository.NewProgresLaporanRepository(db)

	laporanUsecase := usecase.NewLaporanUsecase(
		laporanRepo,
		progresRepo,
		validasiAIUsecase,
	)
	laporanUsecase.SetNotifier(notifikasiUsecase)
	laporanUsecase.SetWargaRepo(wargaRepo)
	laporanHandler := deliveryHttp.NewLaporanHandler(
		laporanUsecase,
	)

	// SETUP DINAS PERHUBUNGAN
	dinasRepo := repository.NewDinasPerhubunganRepository(db)
	if err := dinasRepo.EnsureSchema(context.Background()); err != nil {
		log.Printf(
			"Peringatan: gagal menyiapkan kolom profil dinas perhubungan: %v",
			err,
		)
	}

	dinasUsecase := usecase.NewDinasPerhubunganUsecase(
		dinasRepo,
		jwtManager,
	)

	dinasHandler := deliveryHttp.NewDinasPerhubunganHandler(
		dinasUsecase,
	)

	// SETUP ARTIKEL / INFORMASI JALAN
	artikelRepo := repository.NewArtikelRepository(db)
	if err := artikelRepo.EnsureSchema(context.Background()); err != nil {
		log.Printf(
			"Peringatan: gagal menyiapkan tabel artikel: %v",
			err,
		)
	}

	artikelUsecase := usecase.NewArtikelUsecase(artikelRepo)
	artikelUsecase.SetNotifier(notifikasiUsecase)
	artikelHandler := deliveryHttp.NewArtikelHandler(artikelUsecase)

	// Publikasi artikel perbaikan memakai laporan + artikel sekaligus.
	laporanUsecase.SetArtikelRepo(artikelRepo)

	// SETUP LOKASI
	lokasiRepo := repository.NewLokasiRepository(db)
	ruasJalanRepo := repository.NewRuasJalanRepository(db)
	if err := ruasJalanRepo.EnsureSchema(context.Background()); err != nil {
		log.Printf(
			"Peringatan: gagal menyiapkan kolom/index ruas jalan: %v",
			err,
		)
	}

	lokasiUsecase := usecase.NewLokasiUsecase(
		lokasiRepo,
	)

	lokasiHandler := deliveryHttp.NewLokasiHandler(
		lokasiUsecase,
	)

	// SETUP HANDLER VALIDASI AI
	validasiAIHandler := deliveryHttp.NewValidasiAIHandler(
		validasiAIUsecase,
		laporanRepo,
	)

	// SETUP NAVIGASI
	navigasiUsecase := usecase.NewNavigasiUsecase(ruasJalanRepo)
	navigasiHandler := deliveryHttp.NewNavigasiHandler(navigasiUsecase)

	// ROUTER
	r := chi.NewRouter()

	// Middleware bawaan Chi
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)

	// CORS
	r.Use(cors.Handler(cors.Options{

		AllowedOrigins: buildAllowedOrigins(),

		AllowedMethods: []string{
			"GET",
			"POST",
			"PUT",
			"PATCH",
			"DELETE",
			"OPTIONS",
		},

		AllowedHeaders: []string{
			"Accept",
			"Authorization",
			"Content-Type",
			"X-CSRF-Token",
			"X-Captcha-Token",
		},

		AllowCredentials: true,

		MaxAge: 300,
	}))

	// PUBLIC ROUTES
	// CAPTCHA
	r.Get(
		"/api/captcha/challenge",
		captchaHandler.GetChallenge,
	)

	r.Post(
		"/api/captcha/verify",
		captchaHandler.Verify,
	)

	r.Post(
		"/api/captcha/web/verify",
		webCaptchaHandler.Verify,
	)

	r.Get(
		"/api/captcha/status",
		captchaHandler.Status,
	)

	// WARGA
	r.Post(
		"/api/warga/register",
		wargaHandler.Register,
	)

	r.Post(
		"/api/warga/login",
		wargaHandler.Login,
	)

	// Verifikasi email (kode dari aplikasi / link dari email).
	r.Post(
		"/api/warga/verify-email",
		wargaHandler.VerifyEmail,
	)

	r.Get(
		"/api/warga/verify-email",
		wargaHandler.VerifyEmailLink,
	)

	r.Post(
		"/api/warga/resend-verification",
		wargaHandler.ResendVerification,
	)

	// Login dengan akun Google (id token dari aplikasi).
	r.Post(
		"/api/warga/google",
		wargaHandler.LoginWithGoogle,
	)

	// Daftar akun baru dengan akun Google (langsung terverifikasi, tanpa OTP).
	r.Post(
		"/api/warga/google/register",
		wargaHandler.RegisterWithGoogle,
	)

	// DINAS PERHUBUNGAN
	r.Post(
		"/api/dinas/register",
		dinasHandler.Register,
	)

	r.Post(
		"/api/dinas/login",
		dinasHandler.Login,
	)

	// LOKASI
	r.Get(
		"/api/lokasi",
		lokasiHandler.GetAll,
	)

	r.Get(
		"/api/navigasi/rute",
		navigasiHandler.CariRute,
	)

	// INFORMASI JALAN (publik, dibaca aplikasi warga)
	r.Get(
		"/api/artikel",
		artikelHandler.GetAll,
	)

	r.Get(
		"/api/artikel/{id_artikel}/foto",
		artikelHandler.GetFoto,
	)

	// PROTECTED ROUTES WARGA
	r.Route("/api/warga", func(r chi.Router) {

		// Validasi JWT
		r.Use(
			petengMiddleware.JWTMiddleware(
				jwtManager,
				supabaseVerifier,
				dinasRepo,
			),
		)

		// Validasi role
		r.Use(
			petengMiddleware.RequireRole(
				"warga",
			),
		)

		// Endpoint laporan warga
		r.Post(
			"/laporan",
			laporanHandler.Create,
		)

		// Endpoint untuk mengambil laporan warga
		r.Get(
			"/laporan",
			laporanHandler.GetMyReports,
		)

		// Endpoint untuk mengambil detail laporan warga
		r.Get(
			"/laporan/{id_laporan}",
			laporanHandler.GetDetail,
		)

		// Endpoint ubah/set kata sandi PETENG.
		r.Post(
			"/set-password",
			wargaHandler.SetPassword,
		)

		// Endpoint token notifikasi push perangkat
		r.Post(
			"/notifikasi/token",
			notifikasiHandler.SimpanToken,
		)

		r.Delete(
			"/notifikasi/token",
			notifikasiHandler.HapusToken,
		)
	})

	// PROTECTED ROUTES DINAS PERHUBUNGAN
	r.Route("/api/dinas", func(r chi.Router) {

		// Validasi JWT (mendukung token Supabase Auth ES256 & JWT internal)
		r.Use(
			petengMiddleware.JWTMiddleware(
				jwtManager,
				supabaseVerifier,
				dinasRepo,
			),
		)

		// Validasi role
		r.Use(
			petengMiddleware.RequireRole(
				"dishub",
			),
		)

		// Endpoint inisiasi sesi portal: menukarkan Supabase JWT + pre-login X-Captcha-Token
		// menjadi portal_captcha_token yang terikat ke user & session_id Supabase.
		r.Post(
			"/session",
			dinasHandler.InitSession(captchaManager),
		)

		// Endpoint logout memverifikasi JWT Supabase + role Dishub, lalu memvalidasi HMAC
		// serta ikatan token portal sebelum mencatat pencabutan secara idempoten di PostgreSQL.
		r.Post(
			"/logout",
			dinasHandler.LogoutSession(captchaManager),
		)

		// Seluruh endpoint operasional Dishub wajib membawa portal_captcha_token yang valid.
		r.Group(func(r chi.Router) {
			r.Use(petengMiddleware.RequirePortalCaptcha(captchaManager))

			r.Get(
				"/me",
				dinasHandler.GetMe,
			)

			r.Patch(
				"/me",
				dinasHandler.UpdateMe,
			)

			r.Get(
				"/profile",
				func(w http.ResponseWriter, r *http.Request) {

					userID := r.Context().Value(
						petengMiddleware.UserIDKey,
					)

					email := r.Context().Value(
						petengMiddleware.EmailKey,
					)

					role := r.Context().Value(
						petengMiddleware.RoleKey,
					)

					w.Header().Set(
						"Content-Type",
						"application/json",
					)

					json.NewEncoder(w).Encode(
						map[string]interface{}{
							"message": "JWT valid",
							"user_id": userID,
							"email":   email,
							"role":    role,
						},
					)
				},
			)

			r.Get(
				"/laporan",
				laporanHandler.GetAllForDishub,
			)

			r.Get(
				"/laporan/{id_laporan}",
				laporanHandler.GetDetailDishub,
			)

			r.Get(
				"/laporan/{id_laporan}/foto",
				laporanHandler.GetFotoLaporan,
			)

			r.Get(
				"/laporan/{id_laporan}/foto-bukti",
				laporanHandler.GetFotoBuktiLaporan,
			)

			r.Get(
				"/warga/{id_warga}",
				wargaHandler.GetPelaporDishub,
			)

			r.Patch(
				"/laporan/{id_laporan}/status",
				laporanHandler.UpdateStatusDishub,
			)

			// Penanganan perbaikan oleh Dishub.
			r.Post(
				"/laporan/{id_laporan}/penanganan/mulai",
				laporanHandler.MulaiPenanganan,
			)

			r.Post(
				"/laporan/{id_laporan}/penanganan/bukti",
				laporanHandler.SimpanBuktiPenanganan,
			)

			r.Post(
				"/laporan/{id_laporan}/penanganan/verifikasi",
				laporanHandler.VerifikasiBuktiPenanganan,
			)

			// Publikasi artikel perbaikan dari laporan yang sudah selesai.
			r.Post(
				"/laporan/{id_laporan}/publikasi",
				laporanHandler.PublikasikanPerbaikan,
			)

			// Artikel / informasi jalan Dishub.
			r.Get(
				"/artikel-terkait",
				artikelHandler.GetTerkait,
			)

			r.Post(
				"/artikel",
				artikelHandler.Create,
			)

			r.Put(
				"/artikel/{id_artikel}",
				artikelHandler.Update,
			)

			r.Delete(
				"/artikel/{id_artikel}",
				artikelHandler.Delete,
			)

			// Endpoint validasi AI untuk pengembangan
			r.Post(
				"/laporan/{id_laporan}/validasi-ai/mulai",
				validasiAIHandler.Mulai,
			)

			r.Post(
				"/laporan/{id_laporan}/validasi-ai/proses",
				validasiAIHandler.Proses,
			)

			r.Post(
				"/laporan/{id_laporan}/validasi-ai/retry",
				validasiAIHandler.Retry,
			)

			r.Post(
				"/laporan/{id_laporan}/validasi-ai/mock",
				validasiAIHandler.SimpanHasilMock,
			)

			r.Get(
				"/laporan/{id_laporan}/validasi-ai",
				validasiAIHandler.GetTerbaru,
			)
		})

	})

	// SERVER PORT
	port := os.Getenv("PORT")

	if port == "" {
		port = "8080"
	}

	log.Printf(
		"Server PETENG running di port %s...",
		port,
	)

	// START SERVER
	log.Fatal(
		http.ListenAndServe(
			":"+port,
			r,
		),
	)
}

type portalRevocationReadiness interface {
	VerifyReady(ctx context.Context) error
}

func initPortalRevocation(
	ctx context.Context,
	checker portalRevocationReadiness,
	store auth.PortalRevocationStore,
	captchaManager *auth.CaptchaManager,
) error {
	if captchaManager == nil {
		return errors.New("captcha manager belum diinisialisasi")
	}
	if checker == nil || store == nil {
		return errors.New("repository pencabutan token portal belum tersedia")
	}
	if err := checker.VerifyReady(ctx); err != nil {
		return fmt.Errorf("kesiapan tabel pencabutan token gagal: %w", err)
	}
	captchaManager.SetRevocationStore(store)
	captchaManager.SetRequirePersistentRevocation(true)
	return nil
}

// buildAllowedOrigins menggabungkan origin default (lokal + IP server)
// dengan origin tambahan dari env CORS_ALLOWED_ORIGINS (dipisahkan koma).
func buildAllowedOrigins() []string {
	origins := []string{
		"http://localhost:5173",
		"http://127.0.0.1:5173",
		"http://localhost:3000",
		"http://localhost:62168",
		"http://127.0.0.1:62168",
		"http://localhost:26270",
		"http://127.0.0.1:26270",
		"http://20.244.1.78",
		"http://20.244.1.78:8080",
	}

	seen := make(map[string]struct{}, len(origins))
	for _, origin := range origins {
		seen[origin] = struct{}{}
	}

	extra := strings.TrimSpace(os.Getenv("CORS_ALLOWED_ORIGINS"))
	if extra == "" {
		return origins
	}

	for _, part := range strings.Split(extra, ",") {
		origin := strings.TrimRight(strings.TrimSpace(part), "/")
		if origin == "" {
			continue
		}
		if _, exists := seen[origin]; !exists {
			seen[origin] = struct{}{}
			origins = append(origins, origin)
		}
	}

	return origins
}
