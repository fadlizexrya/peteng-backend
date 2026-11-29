package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"

	"peteng-backend/config"
	"peteng-backend/internal/auth"
	deliveryHttp "peteng-backend/internal/delivery/http"
	"peteng-backend/internal/mailer"
	petengMiddleware "peteng-backend/internal/middleware"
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

	// JWT MANAGER
	jwtManager := auth.NewJWTManager()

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

	// SETUP VALIDASI AI
	validasiAIRepo := repository.NewValidasiAIRepository(db)
	aiClient := usecase.NewHTTPAIServiceClient(os.Getenv("AI_SERVICE_URL"))
	validasiAIUsecase := usecase.NewValidasiAIUsecase(validasiAIRepo, aiClient)

	// SETUP LAPORAN
	laporanRepo := repository.NewLaporanRepository(db)
	progresRepo := repository.NewProgresLaporanRepository(db)

	laporanUsecase := usecase.NewLaporanUsecase(
		laporanRepo,
		progresRepo,
		validasiAIUsecase,
	)
	laporanHandler := deliveryHttp.NewLaporanHandler(
		laporanUsecase,
	)

	// SETUP DINAS PERHUBUNGAN
	dinasRepo := repository.NewDinasPerhubunganRepository(db)

	dinasUsecase := usecase.NewDinasPerhubunganUsecase(
		dinasRepo,
		jwtManager,
	)

	dinasHandler := deliveryHttp.NewDinasPerhubunganHandler(
		dinasUsecase,
	)

	// SETUP LOKASI
	lokasiRepo := repository.NewLokasiRepository(db)
	ruasJalanRepo := repository.NewRuasJalanRepository(db)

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

		AllowedOrigins: []string{
			"http://localhost:5173",
			"http://127.0.0.1:5173",
			"http://localhost:3000",
			"http://localhost:62168",
			"http://127.0.0.1:62168",
			"http://localhost:26270",
			"http://127.0.0.1:26270",
		},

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
		},

		AllowCredentials: true,

		MaxAge: 300,
	}))

	// PUBLIC ROUTES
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

	// PROTECTED ROUTES WARGA
	r.Route("/api/warga", func(r chi.Router) {

		// Validasi JWT
		r.Use(
			petengMiddleware.JWTMiddleware(
				jwtManager,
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
	})

	// PROTECTED ROUTES DINAS PERHUBUNGAN
	r.Route("/api/dinas", func(r chi.Router) {

		// Validasi JWT
		r.Use(
			petengMiddleware.JWTMiddleware(
				jwtManager,
			),
		)

		// Validasi role
		r.Use(
			petengMiddleware.RequireRole(
				"dishub",
			),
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

		r.Patch(
			"/laporan/{id_laporan}/status",
			laporanHandler.UpdateStatusDishub,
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
