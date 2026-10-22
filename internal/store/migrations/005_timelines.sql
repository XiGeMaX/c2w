CREATE TABLE IF NOT EXISTS schedule_timeline_segments (
    owner_revision_id INTEGER NOT NULL
        REFERENCES schedule_revisions (id) ON DELETE CASCADE,
    revision_id INTEGER NOT NULL
        REFERENCES schedule_revisions (id) ON DELETE RESTRICT,
    sequence INTEGER NOT NULL CHECK (sequence >= 0),
    start_date TEXT NOT NULL,
    end_date TEXT NOT NULL,
    PRIMARY KEY (owner_revision_id, sequence),
    UNIQUE (owner_revision_id, revision_id),
    CHECK (start_date <= end_date)
);

CREATE INDEX IF NOT EXISTS schedule_timeline_segments_revision_idx
ON schedule_timeline_segments (revision_id);

INSERT INTO schedule_timeline_segments (
    owner_revision_id,
    revision_id,
    sequence,
    start_date,
    end_date
)
SELECT id, id, 0, '1970-01-01', '9999-12-31'
FROM schedule_revisions
WHERE id NOT IN (
    SELECT owner_revision_id FROM schedule_timeline_segments
);
