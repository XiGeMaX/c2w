ALTER TABLE schedule_group_members
ADD COLUMN start_day INTEGER NOT NULL DEFAULT 1;

ALTER TABLE schedule_group_members
ADD COLUMN end_day INTEGER NOT NULL DEFAULT 31;

-- A cycle group is now limited to five date segments. Legacy groups above the
-- limit keep only their primary cycle so the group remains valid.
DELETE FROM schedule_group_members
WHERE group_id IN (
    SELECT group_id
    FROM schedule_group_members
    GROUP BY group_id
    HAVING COUNT(*) > 5
)
  AND revision_id <> (
    SELECT primary_revision_id
    FROM schedule_groups g
    WHERE g.id = schedule_group_members.group_id
);

-- Legacy groups were parallel full-month cycles. Distribute the month evenly
-- across their remaining members so the administrator can adjust the split.
WITH ranked AS (
    SELECT
        rowid AS member_rowid,
        ROW_NUMBER() OVER (PARTITION BY group_id ORDER BY sequence) - 1 AS member_index,
        COUNT(*) OVER (PARTITION BY group_id) AS member_count
    FROM schedule_group_members
),
computed AS (
    SELECT
        member_rowid,
        1 + (member_index * 31) / member_count AS start_day,
        ((member_index + 1) * 31) / member_count AS end_day
    FROM ranked
)
UPDATE schedule_group_members
SET start_day = (
        SELECT start_day
        FROM computed
        WHERE computed.member_rowid = schedule_group_members.rowid
    ),
    end_day = (
        SELECT end_day
        FROM computed
        WHERE computed.member_rowid = schedule_group_members.rowid
    )
WHERE rowid IN (SELECT member_rowid FROM computed);
