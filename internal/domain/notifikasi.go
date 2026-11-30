package domain

// NotifikasiTokenReq dipakai aplikasi warga untuk mendaftarkan token
// Firebase Cloud Messaging milik perangkatnya.
type NotifikasiTokenReq struct {
	Token    string `json:"token"`
	Platform string `json:"platform"`
}
