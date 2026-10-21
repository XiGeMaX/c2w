ALTER TABLE admin_account
ADD COLUMN username TEXT NOT NULL DEFAULT 'admin';

CREATE UNIQUE INDEX IF NOT EXISTS admin_account_username_unique_idx
ON admin_account (username COLLATE NOCASE);

ALTER TABLE sessions
ADD COLUMN schedule_revision_id INTEGER NOT NULL DEFAULT 0;

CREATE TABLE IF NOT EXISTS access_codes (
    revision_id INTEGER PRIMARY KEY REFERENCES schedule_revisions (id) ON DELETE CASCADE,
    code_hash TEXT NOT NULL,
    code_lookup TEXT NOT NULL DEFAULT '',
    version INTEGER NOT NULL,
    generation_count INTEGER NOT NULL,
    use_count INTEGER NOT NULL DEFAULT 0,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    last_used_at INTEGER
);

CREATE UNIQUE INDEX IF NOT EXISTS access_codes_lookup_unique_idx
ON access_codes (code_lookup)
WHERE code_lookup <> '';

INSERT INTO access_codes (
    revision_id,
    code_hash,
    code_lookup,
    version,
    generation_count,
    use_count,
    created_at,
    updated_at,
    last_used_at
)
SELECT
    active_schedule.revision_id,
    access_code.code_hash,
    '',
    access_code.version,
    access_code.version,
    0,
    access_code.updated_at,
    access_code.updated_at,
    NULL
FROM active_schedule
CROSS JOIN access_code
WHERE active_schedule.id = 1
  AND access_code.id = 1
ON CONFLICT (revision_id) DO NOTHING;
