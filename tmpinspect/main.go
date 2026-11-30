package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

func loadEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		line := strings.TrimSpace(s.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		if os.Getenv(k) == "" {
			os.Setenv(k, v)
		}
	}
}

func main() {
	loadEnv(".env")
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		fmt.Println("DATABASE_URL kosong")
		return
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		fmt.Println("connect error:", err)
		return
	}
	defer pool.Close()

	rows, err := pool.Query(ctx, `SELECT id_laporan, length(foto), left(foto, 40), status, tanggal_laporan FROM laporan ORDER BY tanggal_laporan DESC LIMIT 8`)
	if err != nil {
		fmt.Println("query error:", err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var id, prefix, status string
		var n int
		var t any
		if err := rows.Scan(&id, &n, &prefix, &status, &t); err != nil {
			fmt.Println("scan error:", err)
			continue
		}
		fmt.Printf("%s len=%d status=%s t=%v\n  prefix=%q\n", id, n, status, t, prefix)
	}
}
