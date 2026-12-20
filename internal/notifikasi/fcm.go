package notifikasi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
)

const scopeFCM = "https://www.googleapis.com/auth/firebase.messaging"

var (
	// ErrTidakDikonfigurasi berarti FIREBASE_CREDENTIALS belum diisi.
	ErrTidakDikonfigurasi = errors.New(
		"firebase belum dikonfigurasi (FIREBASE_CREDENTIALS kosong)",
	)

	// ErrTokenTidakValid menandakan token perangkat sudah tidak dipakai
	// (app di-uninstall, token dihapus, dsb) sehingga bisa dibuang dari DB.
	ErrTokenTidakValid = errors.New("token perangkat tidak valid")
)

// Client mengirim notifikasi lewat Firebase Cloud Messaging HTTP v1
// memakai service account yang sama dengan project Firebase aplikasi.
type Client struct {
	projectID string
	http      *http.Client
}

// NewFromEnv membuat client dari file service account yang ditunjuk
// env FIREBASE_CREDENTIALS.
func NewFromEnv() (*Client, error) {
	path := strings.TrimSpace(os.Getenv("FIREBASE_CREDENTIALS"))
	if path == "" {
		return nil, ErrTidakDikonfigurasi
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("baca kredensial firebase: %w", err)
	}

	var meta struct {
		ProjectID string `json:"project_id"`
	}
	if err := json.Unmarshal(data, &meta); err != nil {
		return nil, fmt.Errorf("format kredensial firebase tidak valid: %w", err)
	}
	if strings.TrimSpace(meta.ProjectID) == "" {
		return nil, errors.New("project_id tidak ada di kredensial firebase")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	creds, err := google.CredentialsFromJSON(ctx, data, scopeFCM)
	if err != nil {
		return nil, fmt.Errorf("inisialisasi kredensial firebase: %w", err)
	}

	return &Client{
		projectID: meta.ProjectID,
		http:      oauth2.NewClient(context.Background(), creds.TokenSource),
	}, nil
}

// Pesan adalah isi notifikasi yang dikirim ke perangkat.
type Pesan struct {
	Title string
	Body  string
	Data  map[string]string
}

// Kirim mengirim satu notifikasi ke satu token perangkat.
func (c *Client) Kirim(
	ctx context.Context,
	token string,
	pesan Pesan,
) error {
	if c == nil {
		return ErrTidakDikonfigurasi
	}
	if strings.TrimSpace(token) == "" {
		return ErrTokenTidakValid
	}

	payload := map[string]any{
		"message": map[string]any{
			"token": token,
			"notification": map[string]string{
				"title": pesan.Title,
				"body":  pesan.Body,
			},
			"data": pesan.Data,
			"android": map[string]any{
				"priority": "high",
				"notification": map[string]any{
					"channel_id":    "status_laporan",
					"icon":          "ic_stat_peteng",
					"color":         "#172554",
					"default_sound": true,
				},
			},
		},
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	url := fmt.Sprintf(
		"https://fcm.googleapis.com/v1/projects/%s/messages:send",
		c.projectID,
	)
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		url,
		bytes.NewReader(body),
	)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()

	if res.StatusCode >= 200 && res.StatusCode < 300 {
		return nil
	}

	responseBody, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
	if tokenTidakValid(res.StatusCode, responseBody) {
		return ErrTokenTidakValid
	}

	return fmt.Errorf(
		"fcm status %d: %s",
		res.StatusCode,
		strings.TrimSpace(string(responseBody)),
	)
}

// tokenTidakValid mendeteksi respons FCM yang menandakan token perangkat
// sudah mati sehingga aman dihapus dari database.
func tokenTidakValid(statusCode int, body []byte) bool {
	if statusCode != http.StatusNotFound && statusCode != http.StatusBadRequest {
		return false
	}

	teks := strings.ToUpper(string(body))
	return strings.Contains(teks, "UNREGISTERED") ||
		strings.Contains(teks, "REGISTRATION TOKEN IS NOT A VALID") ||
		strings.Contains(teks, "REQUESTED ENTITY WAS NOT FOUND")
}
