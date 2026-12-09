package repository

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type fakeRow struct {
	scanFn func(dest ...any) error
}

func (r fakeRow) Scan(dest ...any) error {
	return r.scanFn(dest...)
}

type fakeRevocationDB struct {
	execCalls    int
	execErr      error
	tableExists  bool
	existsErr    error
	canSelect    bool
	canInsert    bool
	canDelete    bool
	privErr      error
	schemaErr    error
	isRevokedErr error
	revokedVal   bool
}

func (f *fakeRevocationDB) Exec(_ context.Context, sql string, _ ...any) (pgconn.CommandTag, error) {
	f.execCalls++
	if f.execErr != nil {
		return pgconn.CommandTag{}, f.execErr
	}
	if strings.Contains(sql, "CREATE TABLE") {
		f.tableExists = true
		f.canSelect = true
		f.canInsert = true
		f.canDelete = true
	}
	return pgconn.CommandTag{}, nil
}

func (f *fakeRevocationDB) QueryRow(_ context.Context, sql string, _ ...any) pgx.Row {
	switch {
	case strings.Contains(sql, "to_regclass"):
		return fakeRow{scanFn: func(dest ...any) error {
			if f.existsErr != nil {
				return f.existsErr
			}
			*(dest[0].(*bool)) = f.tableExists
			return nil
		}}
	case strings.Contains(sql, "has_table_privilege"):
		return fakeRow{scanFn: func(dest ...any) error {
			if f.privErr != nil {
				return f.privErr
			}
			*(dest[0].(*bool)) = f.canSelect
			*(dest[1].(*bool)) = f.canInsert
			*(dest[2].(*bool)) = f.canDelete
			return nil
		}}
	case strings.Contains(sql, "SELECT sid, expires_at, revoked_at"):
		return fakeRow{scanFn: func(dest ...any) error {
			if f.schemaErr != nil {
				return f.schemaErr
			}
			return pgx.ErrNoRows
		}}
	case strings.Contains(sql, "SELECT EXISTS"):
		return fakeRow{scanFn: func(dest ...any) error {
			if f.isRevokedErr != nil {
				return f.isRevokedErr
			}
			*(dest[0].(*bool)) = f.revokedVal
			return nil
		}}
	default:
		return fakeRow{scanFn: func(dest ...any) error {
			return errors.New("unexpected query")
		}}
	}
}

func TestVerifyReadyWithoutCreatePrivilegeWhenTableExists(t *testing.T) {
	db := &fakeRevocationDB{
		execErr:     errors.New("permission denied for schema public"),
		tableExists: true,
		canSelect:   true,
		canInsert:   true,
		canDelete:   true,
	}
	repo := NewPortalRevocationRepositoryWithDB(db)

	if err := repo.VerifyReady(context.Background()); err != nil {
		t.Fatalf("expected VerifyReady to succeed without CREATE privilege when table exists, got %v", err)
	}
	if db.execCalls != 0 {
		t.Fatalf("expected VerifyReady not to execute DDL, got %d exec calls", db.execCalls)
	}
}

func TestVerifyReadyFailsWhenTableMissing(t *testing.T) {
	db := &fakeRevocationDB{
		tableExists: false,
	}
	repo := NewPortalRevocationRepositoryWithDB(db)

	err := repo.VerifyReady(context.Background())
	if err == nil || !strings.Contains(err.Error(), "belum tersedia") {
		t.Fatalf("expected clear missing-table error, got %v", err)
	}
}

func TestVerifyReadyFailsWhenRuntimePrivilegesMissing(t *testing.T) {
	db := &fakeRevocationDB{
		tableExists: true,
		canSelect:   true,
		canInsert:   false,
		canDelete:   true,
	}
	repo := NewPortalRevocationRepositoryWithDB(db)

	err := repo.VerifyReady(context.Background())
	if err == nil || !strings.Contains(err.Error(), "INSERT=false") {
		t.Fatalf("expected missing INSERT privilege error, got %v", err)
	}
}

func TestEnsureSchemaVerifiesAfterDDL(t *testing.T) {
	db := &fakeRevocationDB{
		schemaErr: errors.New("column revoked_at does not exist"),
	}
	repo := NewPortalRevocationRepositoryWithDB(db)

	if err := repo.EnsureSchema(context.Background()); err == nil {
		t.Fatal("expected EnsureSchema to fail when post-DDL verification fails")
	}
}

func TestIsTokenRevokedFailsClosedOnDBError(t *testing.T) {
	db := &fakeRevocationDB{
		isRevokedErr: errors.New("connection refused"),
	}
	repo := NewPortalRevocationRepositoryWithDB(db)

	revoked, err := repo.IsTokenRevoked(context.Background(), "sid-123", time.Now())
	if err == nil || !revoked {
		t.Fatalf("expected fail-closed (revoked=true, err!=nil) on DB error, got revoked=%v err=%v", revoked, err)
	}
}
