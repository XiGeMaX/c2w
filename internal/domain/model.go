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

// TimelineSegment is one independently calculated immutable cycle in a group.
type TimelineSegment struct {
	RevisionID int64
	Sequence   int
	Title      string
	Schedule   Schedule
}

// ScheduleTimeline is a set of parallel cycles behind one access code. Every
// cycle is calculated from day one through the end of the current month.
type ScheduleTimeline struct {
	GroupID           int64
	Title             string
	Timezone          string
	PrimaryRevisionID int64
	Active            bool
	Segments          []TimelineSegment
}

// TimelineSegmentPlan is one new immutable schedule to append to a group.
type TimelineSegmentPlan struct {
	Schedule Schedule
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
	GroupID           int64
	PrimaryRevisionID int64
	Title             string
	Timezone          string
	PhaseCount        int
	PublishedAt       time.Time
	UpdatedAt         time.Time
	Active            bool
	CodeVersion       int64
	GenerationCount   int64
	UseCount          int64
	LastUsedAt        *time.Time
	MemberCount       int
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

// CycleMonthAttendance is one parallel cycle's full current-month result.
type CycleMonthAttendance struct {
	RevisionID int64
	Title      string
	IsPrimary  bool
	Days       []DayAttendance
}

// MergedMonthAttendance combines parallel cycles. Days always use the primary
// cycle; Conflicts lists dates where any secondary cycle produced another label.
type MergedMonthAttendance struct {
	MonthAttendance
	PrimaryRevisionID int64
	Cycles            []CycleMonthAttendance
	Conflicts         []AttendanceConflict
}

// AttendanceConflict describes one day where parallel cycles disagree.
type AttendanceConflict struct {
	Day    int
	Values []CycleDayValue
}

// CycleDayValue is one cycle's result on a conflicting day.
type CycleDayValue struct {
	RevisionID int64
	Title      string
	Label      ExportLabel
	IsPrimary  bool
}

// AuditEntry is one persisted administrative action.
type AuditEntry struct {
	ID        int64
	Event     string
	Detail    map[string]any
	CreatedAt time.Time
}
