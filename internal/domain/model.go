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
	TokenHash          string
	Role               Role
	CSRFToken          string
	ScheduleRevisionID int64
	AccessCodeVersion  int64
	CreatedAt          time.Time
	ExpiresAt          time.Time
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

// AdminAccount is the single configured administrator login.
type AdminAccount struct {
	ID           int64
	Username     string
	PasswordHash string
	UpdatedAt    time.Time
}

// AccessCodeRecord is the credential and usage metadata for one cycle.
type AccessCodeRecord struct {
	RevisionID      int64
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
	RevisionID      int64
	RevisionNo      int64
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
}

// DayAttendance is one day in the current-month preview and workbook.
type DayAttendance struct {
	Day   int
	Label ExportLabel
}

// MonthAttendance is a complete calendar month for one employee phase.
type MonthAttendance struct {
	Year         int
	Month        time.Month
	FirstWeekday time.Weekday
	Days         []DayAttendance
}
