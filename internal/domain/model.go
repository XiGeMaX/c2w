// Package domain contains the application's persisted and calculated types.
package domain

import "time"

// Role identifies which authenticated surface a session may access.
type Role string

const (
	RoleUnknown  Role = ""
	RoleAdmin    Role = "admin"
	RoleEmployee Role = "employee"
)

// MCPPermissionTier controls which MCP tools a token can discover and call.
type MCPPermissionTier string

const (
	MCPPermissionBasic    MCPPermissionTier = "basic"
	MCPPermissionAdvanced MCPPermissionTier = "advanced"
	MCPPermissionFull     MCPPermissionTier = "full"
)

// ShiftKind mirrors the Sloop work/off distinction.
type ShiftKind string

const (
	ShiftUnknown ShiftKind = ""
	ShiftWork    ShiftKind = "work"
	ShiftOff     ShiftKind = "off"
)

// ExportLabel is the exact value written into the attendance workbook.
type ExportLabel string

const (
	ExportBlank ExportLabel = ""
	Export24    ExportLabel = "24班"
	ExportDay   ExportLabel = "白班"
	ExportNight ExportLabel = "夜班"
)

// Session is an authenticated browser session. TokenHash is a SHA-256 digest
// of the opaque cookie value; the raw token is never stored.
type Session struct {
	TokenHash         string
	Role              Role
	CSRFToken         string
	ScheduleGroupID   int64
	AccessCodeVersion int64
	CreatedAt         time.Time
	ExpiresAt         time.Time
}

// Entry is one phase in the repeating duty cycle.
type Entry struct {
	Phase        int
	Kind         ShiftKind
	RawName      string
	ExportLabel  ExportLabel
	PostText     string
	StartTime    string
	EndTime      string
	EndDayOffset int
}

// Schedule is one published duty cycle.
type Schedule struct {
	RevisionID   int64
	RevisionNo   int64
	Title        string
	Timezone     string
	SourceSHA256 string
	PublishedAt  time.Time
	UpdatedAt    time.Time
	Entries      []Entry
}

// MaxTimelineSegments is the maximum number of date segments in one cycle group.
const MaxTimelineSegments = 5

// TotalMonthDays is the canonical inclusive day range a group must cover.
const TotalMonthDays = 31

// TimelineSegment is one immutable cycle assigned to a contiguous day-of-month
// range inside a cycle group. StartDay and EndDay are inclusive day-of-month
// values; the month's actual length clamps the final segment at calculation time.
type TimelineSegment struct {
	RevisionID int64
	Sequence   int
	Title      string
	StartDay   int
	EndDay     int
	Schedule   Schedule
}

// ScheduleTimeline is a month partition behind one access code. Each segment
// owns a contiguous day range and is located independently by the employee.
type ScheduleTimeline struct {
	GroupID  int64
	Title    string
	Timezone string
	Active   bool
	Segments []TimelineSegment
}

// TimelineSegmentPlan is one immutable schedule assigned to a date range when
// creating or updating a cycle group.
type TimelineSegmentPlan struct {
	Schedule Schedule
	StartDay int
	EndDay   int
}

// TimelineAnchor is one located day and phase inside a group segment.
type TimelineAnchor struct {
	RevisionID int64
	AnchorDate time.Time
	Phase      int
}

// AdminAccount is the single configured administrator login.
type AdminAccount struct {
	ID           int64
	Username     string
	PasswordHash string
	UpdatedAt    time.Time
}

// MCPSettings is the single server-wide MCP access configuration. TokenHash
// is a SHA-256 digest; the raw bearer token is never persisted.
type MCPSettings struct {
	Enabled      bool
	Permission   MCPPermissionTier
	TokenHash    string
	TokenVersion int64
	UpdatedAt    time.Time
	LastUsedAt   *time.Time
}

// AccessCodeRecord is the credential and usage metadata for one cycle.
type AccessCodeRecord struct {
	GroupID         int64
	Active          bool
	CodeHash        string
	CodeLookup      string
	Version         int64
	GenerationCount int64
	UseCount        int64
	UpdatedAt       time.Time
	LastUsedAt      *time.Time
}

// CycleSummary is one published cycle and its access-code statistics.
type CycleSummary struct {
	GroupID         int64
	Title           string
	Timezone        string
	PhaseCount      int
	PublishedAt     time.Time
	UpdatedAt       time.Time
	Active          bool
	CodeVersion     int64
	GenerationCount int64
	UseCount        int64
	LastUsedAt      *time.Time
	MemberCount     int
}

// CycleGroupStatistics is the aggregate view used by the MCP overview tool.
type CycleGroupStatistics struct {
	GroupCount         int
	ActiveGroupCount   int
	TotalAccessUses    int64
	TotalGenerations   int64
	TotalMembers       int
	TotalActiveMembers int
}

// DayAttendance is one day in the current-month preview and workbook.
type DayAttendance struct {
	Day      int
	Label    ExportLabel
	PostText string
}

// MonthAttendance is a complete calendar month for one employee phase.
type MonthAttendance struct {
	Year         int
	Month        time.Month
	FirstWeekday time.Weekday
	Days         []DayAttendance
}

// SegmentMonthAttendance is one date segment's contribution to the month.
type SegmentMonthAttendance struct {
	RevisionID  int64
	Sequence    int
	Title       string
	StartDay    int
	EndDay      int
	AnchorDate  time.Time
	AnchorPhase int
	Days        []DayAttendance
}

// MergedMonthAttendance combines independently located date segments into one
// calendar month.
type MergedMonthAttendance struct {
	MonthAttendance
	Segments []SegmentMonthAttendance
}

// AuditEntry is one persisted administrative action.
type AuditEntry struct {
	ID        int64
	Event     string
	Detail    map[string]any
	CreatedAt time.Time
}
