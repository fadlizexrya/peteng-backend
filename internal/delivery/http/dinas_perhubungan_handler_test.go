package http

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"peteng-backend/internal/entity"
	"peteng-backend/internal/middleware"
)

type stubDinasUsecase struct {
	profile *entity.DinasPerhubungan
}

func (s *stubDinasUsecase) Register(context.Context, entity.RegisterDinasRequest) (*entity.DinasPerhubungan, error) {
	return nil, nil
}

func (s *stubDinasUsecase) Login(context.Context, entity.LoginDinasRequest) (*entity.DinasPerhubungan, string, error) {
	return nil, "", nil
}

func (s *stubDinasUsecase) GetByID(_ context.Context, idDinas int) (*entity.DinasPerhubungan, error) {
	if s.profile == nil || s.profile.IDDinasPerhubungan != idDinas {
		return nil, errors.New("not found")
	}
	return s.profile, nil
}

func (s *stubDinasUsecase) UpdateProfile(_ context.Context, idDinas int, req entity.UpdateDinasProfileRequest) (*entity.DinasPerhubungan, error) {
	if s.profile == nil || s.profile.IDDinasPerhubungan != idDinas {
		return nil, errors.New("not found")
	}
	if len(req.NamaDinasPerhubungan) < 3 {
		return nil, errors.New("nama petugas minimal 3 karakter")
	}
	s.profile.NamaDinasPerhubungan = req.NamaDinasPerhubungan
	s.profile.NomorTelepon = req.NomorTelepon
	return s.profile, nil
}

func TestDinasHandlerUpdateMe(t *testing.T) {
	uc := &stubDinasUsecase{
		profile: &entity.DinasPerhubungan{
			IDDinasPerhubungan:   5,
			NamaDinasPerhubungan: "Awal",
			Email:                "petugas@dishub.go.id",
			Role:                 "dishub",
		},
	}
	h := NewDinasPerhubunganHandler(uc)

	// Missing UserIDKey -> 401
	reqUnauth := httptest.NewRequest(http.MethodPatch, "/api/dinas/me", bytes.NewBufferString(`{"nama_dinas_perhubungan":"Baru"}`))
	recUnauth := httptest.NewRecorder()
	h.UpdateMe(recUnauth, reqUnauth)
	if recUnauth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without UserIDKey, got %d", recUnauth.Code)
	}

	// Short name -> 400
	reqBad := httptest.NewRequest(http.MethodPatch, "/api/dinas/me", bytes.NewBufferString(`{"nama_dinas_perhubungan":"AB"}`))
	reqBad = reqBad.WithContext(context.WithValue(reqBad.Context(), middleware.UserIDKey, 5))
	recBad := httptest.NewRecorder()
	h.UpdateMe(recBad, reqBad)
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on short name, got %d", recBad.Code)
	}

	// Valid update with phone -> 200 and updated JSON
	reqOK := httptest.NewRequest(http.MethodPatch, "/api/dinas/me", bytes.NewBufferString(`{"nama_dinas_perhubungan":"Agus Baru","nomor_telepon":"081234567890"}`))
	reqOK = reqOK.WithContext(context.WithValue(reqOK.Context(), middleware.UserIDKey, 5))
	recOK := httptest.NewRecorder()
	h.UpdateMe(recOK, reqOK)
	if recOK.Code != http.StatusOK {
		t.Fatalf("expected 200 on valid update, got %d (%s)", recOK.Code, recOK.Body.String())
	}

	var resp struct {
		Status string                  `json:"status"`
		User   entity.DinasPerhubungan `json:"user"`
	}
	if err := json.Unmarshal(recOK.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if resp.Status != "sukses" || resp.User.NamaDinasPerhubungan != "Agus Baru" || resp.User.NomorTelepon != "081234567890" {
		t.Fatalf("unexpected update response: %+v", resp)
	}
}
