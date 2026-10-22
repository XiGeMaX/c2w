CREATE TABLE IF NOT EXISTS schedule_groups (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    title TEXT NOT NULL,
    timezone TEXT NOT NULL,
    primary_revision_id INTEGER NOT NULL
        REFERENCES schedule_revisions (id) ON DELETE RESTRICT,
    is_active INTEGER NOT NULL DEFAULT 1 CHECK (is_active IN (0, 1)),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS schedule_group_members (
    group_id INTEGER NOT NULL
        REFERENCES schedule_groups (id) ON DELETE CASCADE,
    revision_id INTEGER NOT NULL UNIQUE
        REFERENCES schedule_revisions (id) ON DELETE CASCADE,
    sequence INTEGER NOT NULL CHECK (sequence >= 0),
    PRIMARY KEY (group_id, sequence)
);

CREATE INDEX IF NOT EXISTS schedule_group_members_revision_idx
ON schedule_group_members (revision_id);

INSERT INTO schedule_groups (
    id,
    title,
    timezone,
    primary_revision_id,
    is_active,
    created_at,
    updated_at
)
SELECT
    s.owner_revision_id,
    r.title,
    r.timezone,
    s.owner_revision_id,
    r.is_active,
    r.published_at,
    r.updated_at
FROM schedule_timeline_segments s
JOIN schedule_revisions r ON r.id = s.owner_revision_id
WHERE s.sequence = 0
ORDER BY s.owner_revision_id;

INSERT INTO schedule_group_members (group_id, revision_id, sequence)
SELECT owner_revision_id, revision_id, sequence
FROM schedule_timeline_segments
ORDER BY owner_revision_id, sequence;

ALTER TABLE access_codes RENAME TO access_codes_v5;

CREATE TABLE access_codes (
    group_id INTEGER PRIMARY KEY
        REFERENCES schedule_groups (id) ON DELETE CASCADE,
    code_hash TEXT NOT NULL,
    code_lookup TEXT NOT NULL DEFAULT '',
    version INTEGER NOT NULL,
    generation_count INTEGER NOT NULL,
    use_count INTEGER NOT NULL DEFAULT 0,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    last_used_at INTEGER
);

INSERT INTO access_codes (
    group_id,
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
    a.revision_id,
    a.code_hash,
    a.code_lookup,
    a.version,
    a.generation_count,
    a.use_count,
    a.created_at,
    a.updated_at,
    a.last_used_at
FROM access_codes_v5 a
JOIN schedule_groups g ON g.id = a.revision_id;

DROP TABLE access_codes_v5;

CREATE UNIQUE INDEX access_codes_lookup_unique_idx
ON access_codes (code_lookup)
WHERE code_lookup <> '';

DROP TABLE schedule_timeline_segments;
