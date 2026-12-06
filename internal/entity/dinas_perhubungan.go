package entity

import "time"

type DinasPerhubungan struct {
	IDDinasPerhubungan   int       `json:"id_dinas_perhubungan"`
	AuthUserID           string    `json:"auth_user_id,omitempty"`
	NamaDinasPerhubungan string    `json:"nama_dinas_perhubungan"`
	Email                string    `json:"email"`
	NomorTelepon         string    `json:"nomor_telepon"`
	PasswordEmail        string    `json:"-"` // Disembunyikan saat return JSON
	Role                 string    `json:"role,omitempty"`
	CreatedAt            time.Time `json:"created_at"`
	UpdatedAt            time.Time `json:"updated_at"`
}

// Request DTO untuk Login & Register (kompatibilitas endpoint lama)
type RegisterDinasRequest struct {
	NamaDinasPerhubungan string `json:"nama_dinas_perhubungan"`
	Email                string `json:"email"`
	PasswordEmail        string `json:"password_email,omitempty"`
}

type LoginDinasRequest struct {
	Email         string `json:"email"`
	PasswordEmail string `json:"password_email"`
}

type UpdateDinasProfileRequest struct {
	NamaDinasPerhubungan string `json:"nama_dinas_perhubungan"`
	NomorTelepon         string `json:"nomor_telepon"`
}
