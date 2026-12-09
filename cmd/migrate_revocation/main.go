package main

import (
	"context"
	"log"
	"time"

	"peteng-backend/config"
	"peteng-backend/internal/repository"

	"github.com/joho/godotenv"
)

func main() {
	if err := godotenv.Load(); err != nil {
		log.Println("Peringatan: file .env tidak ditemukan, menggunakan environment proses aktif")
	}

	db := config.ConnectDB()
	defer db.Close()

	repo := repository.NewPortalRevocationRepository(db)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := repo.EnsureSchema(ctx); err != nil {
		log.Fatalf("Migrasi tabel public.revoked_portal_tokens gagal: %v", err)
	}

	log.Println("Migrasi dan verifikasi kesiapan tabel public.revoked_portal_tokens berhasil.")
}
