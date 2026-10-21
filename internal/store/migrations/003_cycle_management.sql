DROP TABLE IF EXISTS active_schedule;
DROP TABLE IF EXISTS access_code;

ALTER TABLE schedule_revisions
ADD COLUMN is_active INTEGER NOT NULL DEFAULT 1
CHECK (is_active IN (0, 1));

ALTER TABLE schedule_revisions
ADD COLUMN updated_at INTEGER NOT NULL DEFAULT 0;

UPDATE schedule_revisions
SET updated_at = published_at
WHERE updated_at = 0;

CREATE INDEX IF NOT EXISTS schedule_revisions_active_idx
ON schedule_revisions (is_active, published_at DESC);
