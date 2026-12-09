-- Migrasi tabel pencabutan token sesi portal Dishub (logout persisten).
-- Jalankan secara terencana melalui psql/Supabase SQL Editor atau CLI lokal:
--   go -C peteng-backend run ./cmd/migrate_revocation

CREATE TABLE IF NOT EXISTS public.revoked_portal_tokens (
    sid text PRIMARY KEY,
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_revoked_portal_tokens_expires_at
    ON public.revoked_portal_tokens (expires_at);
