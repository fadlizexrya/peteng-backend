package usecase

import (
	"context"
	"errors"
	"peteng-backend/internal/auth"
	"peteng-backend/internal/entity"
	"peteng-backend/internal/repository"
	"regexp"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

var phoneRegex = regexp.MustCompile(`^\+?[0-9]{9,15}$`)

type DinasPerhubunganUsecase interface {
	Register(ctx context.Context, req entity.RegisterDinasRequest) (*entity.DinasPerhubungan, error)
	Login(ctx context.Context, req entity.LoginDinasRequest) (*entity.DinasPerhubungan, string, error)
	GetByID(ctx context.Context, idDinas int) (*entity.DinasPerhubungan, error)
	UpdateProfile(ctx context.Context, idDinas int, req entity.UpdateDinasProfileRequest) (*entity.DinasPerhubungan, error)
}

type dinasUsecase struct {
	repo repository.DinasPerhubunganRepository
	jwt  *auth.JWTManager
}

func NewDinasPerhubunganUsecase(
	repo repository.DinasPerhubunganRepository,
	jwt *auth.JWTManager,
) DinasPerhubunganUsecase {
	return &dinasUsecase{
		repo: repo,
		jwt:  jwt,
	}
}

func (u *dinasUsecase) Register(
	ctx context.Context,
	req entity.RegisterDinasRequest,
) (*entity.DinasPerhubungan, error) {
	if strings.TrimSpace(req.NamaDinasPerhubungan) == "" {
		return nil, errors.New("nama_dinas_perhubungan wajib diisi")
	}
	if strings.TrimSpace(req.Email) == "" {
		return nil, errors.New("email wajib diisi")
	}

	hashedPassword := ""
	if strings.TrimSpace(req.PasswordEmail) != "" {
		hashBytes, err := bcrypt.GenerateFromPassword(
			[]byte(req.PasswordEmail),
			bcrypt.DefaultCost,
		)
		if err != nil {
			return nil, err
		}
		hashedPassword = string(hashBytes)
	}

	dinas := &entity.DinasPerhubungan{
		NamaDinasPerhubungan: strings.TrimSpace(req.NamaDinasPerhubungan),
		Email:                strings.TrimSpace(req.Email),
		PasswordEmail:        hashedPassword,
	}

	err := u.repo.Create(ctx, dinas)
	if err != nil {
		return nil, err
	}

	dinas.PasswordEmail = ""
	dinas.Role = "dishub"

	return dinas, nil
}

func (u *dinasUsecase) Login(
	ctx context.Context,
	req entity.LoginDinasRequest,
) (*entity.DinasPerhubungan, string, error) {
	dinas, err := u.repo.FindByEmail(ctx, req.Email)
	if err != nil {
		return nil, "", err
	}

	if strings.TrimSpace(dinas.PasswordEmail) == "" {
		return nil, "", errors.New("akun ini menggunakan Supabase Auth, silakan login melalui portal")
	}

	err = bcrypt.CompareHashAndPassword(
		[]byte(dinas.PasswordEmail),
		[]byte(req.PasswordEmail),
	)
	if err != nil {
		return nil, "", errors.New("password salah")
	}

	token, err := u.jwt.GenerateToken(
		dinas.IDDinasPerhubungan,
		dinas.Email,
		"dishub",
	)
	if err != nil {
		return nil, "", err
	}

	dinas.PasswordEmail = ""
	dinas.Role = "dishub"

	return dinas, token, nil
}

func (u *dinasUsecase) GetByID(
	ctx context.Context,
	idDinas int,
) (*entity.DinasPerhubungan, error) {
	if idDinas <= 0 {
		return nil, errors.New("id_dinas_perhubungan tidak valid")
	}

	dinas, err := u.repo.FindByID(ctx, idDinas)
	if err != nil {
		return nil, err
	}

	dinas.PasswordEmail = ""
	dinas.Role = "dishub"
	return dinas, nil
}

func (u *dinasUsecase) UpdateProfile(
	ctx context.Context,
	idDinas int,
	req entity.UpdateDinasProfileRequest,
) (*entity.DinasPerhubungan, error) {
	if idDinas <= 0 {
		return nil, errors.New("id_dinas_perhubungan tidak valid")
	}

	nama := strings.TrimSpace(req.NamaDinasPerhubungan)
	runeCount := len([]rune(nama))
	if runeCount < 3 {
		return nil, errors.New("nama petugas minimal 3 karakter")
	}
	if runeCount > 100 {
		return nil, errors.New("nama petugas maksimal 100 karakter")
	}

	phoneClean := strings.NewReplacer(" ", "", "-", "").Replace(strings.TrimSpace(req.NomorTelepon))
	if phoneClean != "" && !phoneRegex.MatchString(phoneClean) {
		return nil, errors.New("nomor telepon tidak valid. Gunakan 9 sampai 15 angka")
	}

	dinas, err := u.repo.UpdateProfile(ctx, idDinas, nama, phoneClean)
	if err != nil {
		return nil, err
	}

	dinas.PasswordEmail = ""
	dinas.Role = "dishub"
	return dinas, nil
}
