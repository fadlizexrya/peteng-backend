package usecase

import (
	"context"
	"errors"
	"testing"

	"peteng-backend/internal/auth"
	"peteng-backend/internal/entity"
)

type mockDinasRepo struct {
	data map[int]*entity.DinasPerhubungan
}

func (m *mockDinasRepo) EnsureSchema(context.Context) error {
	return nil
}

func (m *mockDinasRepo) Create(context.Context, *entity.DinasPerhubungan) error {
	return nil
}

func (m *mockDinasRepo) FindByEmail(context.Context, string) (*entity.DinasPerhubungan, error) {
	return nil, errors.New("not implemented")
}

func (m *mockDinasRepo) FindByAuthUserID(context.Context, string) (*entity.DinasPerhubungan, error) {
	return nil, errors.New("not implemented")
}

func (m *mockDinasRepo) FindByID(_ context.Context, idDinas int) (*entity.DinasPerhubungan, error) {
	d, ok := m.data[idDinas]
	if !ok {
		return nil, errors.New("petugas/admin dinas perhubungan tidak ditemukan")
	}
	copyVal := *d
	return &copyVal, nil
}

func (m *mockDinasRepo) UpdateProfile(_ context.Context, idDinas int, nama string, nomorTelepon string) (*entity.DinasPerhubungan, error) {
	d, ok := m.data[idDinas]
	if !ok {
		return nil, errors.New("gagal memperbarui profil petugas/admin dinas perhubungan")
	}
	d.NamaDinasPerhubungan = nama
	d.NomorTelepon = nomorTelepon
	copyVal := *d
	return &copyVal, nil
}

func TestUpdateProfileValidationAndPersistence(t *testing.T) {
	t.Setenv("JWT_SECRET", "test-secret-for-dishub-usecase")
	jwtMgr := auth.NewJWTManager()
	repo := &mockDinasRepo{
		data: map[int]*entity.DinasPerhubungan{
			10: {
				IDDinasPerhubungan:   10,
				AuthUserID:           "uuid-10",
				NamaDinasPerhubungan: "Nama Lama",
				Email:                "admin@dishub.go.id",
				NomorTelepon:         "",
				PasswordEmail:        "hashed-secret",
			},
		},
	}

	uc := NewDinasPerhubunganUsecase(repo, jwtMgr)

	// Invalid short name
	if _, err := uc.UpdateProfile(context.Background(), 10, entity.UpdateDinasProfileRequest{
		NamaDinasPerhubungan: "AB",
		NomorTelepon:         "081234567890",
	}); err == nil {
		t.Fatal("expected error for name shorter than 3 characters")
	}

	// Invalid phone format
	if _, err := uc.UpdateProfile(context.Background(), 10, entity.UpdateDinasProfileRequest{
		NamaDinasPerhubungan: "Budi Santoso",
		NomorTelepon:         "123",
	}); err == nil {
		t.Fatal("expected error for invalid phone format")
	}

	// Valid update with formatted phone
	updated, err := uc.UpdateProfile(context.Background(), 10, entity.UpdateDinasProfileRequest{
		NamaDinasPerhubungan: "  Budi Santoso  ",
		NomorTelepon:         "0812-3456-7890",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if updated.NamaDinasPerhubungan != "Budi Santoso" || updated.NomorTelepon != "081234567890" {
		t.Fatalf("unexpected updated values: %+v", updated)
	}
	if updated.Email != "admin@dishub.go.id" || updated.Role != "dishub" || updated.PasswordEmail != "" {
		t.Fatalf("unexpected non-editable/security fields: %+v", updated)
	}

	// Clearing phone number must persist empty string without deleting account
	cleared, err := uc.UpdateProfile(context.Background(), 10, entity.UpdateDinasProfileRequest{
		NamaDinasPerhubungan: "Budi Santoso",
		NomorTelepon:         "",
	})
	if err != nil {
		t.Fatalf("unexpected error when clearing phone: %v", err)
	}
	if cleared.NomorTelepon != "" || cleared.Email != "admin@dishub.go.id" {
		t.Fatalf("expected empty phone and intact account, got %+v", cleared)
	}

	// Verify persisted via GetByID
	fetched, err := uc.GetByID(context.Background(), 10)
	if err != nil {
		t.Fatalf("GetByID failed: %v", err)
	}
	if fetched.NamaDinasPerhubungan != "Budi Santoso" || fetched.NomorTelepon != "" {
		t.Fatalf("expected persisted empty phone, got %+v", fetched)
	}
}
