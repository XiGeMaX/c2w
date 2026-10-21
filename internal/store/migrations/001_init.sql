CREATE TABLE IF NOT EXISTS admin_account (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    password_hash TEXT NOT NULL,
    updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS access_code (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    version INTEGER NOT NULL,
    code_hash TEXT NOT NULL,
    updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS sessions (
    token_hash TEXT PRIMARY KEY,
    role TEXT NOT NULL CHECK (role IN ('admin', 'employee')),
    csrf_token TEXT NOT NULL,
    access_code_version INTEGER NOT NULL DEFAULT 0,
    created_at INTEGER NOT NULL,
    expires_at INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS sessions_expires_at_idx ON sessions (expires_at);

CREATE TABLE IF NOT EXISTS schedule_revisions (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    revision_no INTEGER NOT NULL UNIQUE,
    title TEXT NOT NULL,
    timezone TEXT NOT NULL,
    source_sha256 TEXT NOT NULL,
    published_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS schedule_entries (
    revision_id INTEGER NOT NULL REFERENCES schedule_revisions (id) ON DELETE CASCADE,
    phase INTEGER NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('work', 'off')),
    raw_name TEXT NOT NULL,
    export_label TEXT NOT NULL CHECK (export_label IN ('', '24班', '白班', '夜班')),
    post_text TEXT NOT NULL,
    start_time TEXT NOT NULL,
    end_time TEXT NOT NULL,
    end_day_offset INTEGER NOT NULL,
    PRIMARY KEY (revision_id, phase)
);

CREATE UNIQUE INDEX IF NOT EXISTS schedule_entries_post_unique_idx
ON schedule_entries (revision_id, post_text)
WHERE kind = 'work';

CREATE TABLE IF NOT EXISTS active_schedule (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    revision_id INTEGER NOT NULL REFERENCES schedule_revisions (id)
);

CREATE TABLE IF NOT EXISTS audit_log (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    event TEXT NOT NULL,
    detail_json TEXT NOT NULL,
    created_at INTEGER NOT NULL
);

