package schedule

import (
	"strings"
	"testing"
	"time"

	"github.com/zhenbo/duty-attendance/internal/domain"
)

func testSchedule(revisionID int64, title string, entries ...domain.Entry) domain.Schedule {
	for index := range entries {
		entries[index].Phase = index
	}
	return domain.Schedule{
		RevisionID: revisionID,
		Title:      title,
		Timezone:   "Asia/Shanghai",
		Entries:    entries,
	}
}

func testTimeline(segments ...domain.TimelineSegment) domain.ScheduleTimeline {
	return domain.ScheduleTimeline{
		GroupID:  1,
		Title:    "测试周期组",
		Timezone: "Asia/Shanghai",
		Segments: segments,
	}
}

func TestValidateTimeline(t *testing.T) {
	t.Parallel()

	work := domain.Entry{Kind: domain.ShiftWork, PostText: "北闸", ExportLabel: domain.ExportDay}
	valid := testTimeline(
		domain.TimelineSegment{RevisionID: 1, StartDay: 1, EndDay: 10, Schedule: testSchedule(1, "A", work)},
		domain.TimelineSegment{RevisionID: 2, StartDay: 11, EndDay: 15, Schedule: testSchedule(2, "B", work)},
		domain.TimelineSegment{RevisionID: 3, StartDay: 16, EndDay: 31, Schedule: testSchedule(3, "C", work)},
	)
	if err := ValidateTimeline(valid); err != nil {
		t.Fatalf("ValidateTimeline() error = %v", err)
	}

	tests := []struct {
		name     string
		timeline domain.ScheduleTimeline
		want     string
	}{
		{
			name: "gap between segments",
			timeline: testTimeline(
				domain.TimelineSegment{RevisionID: 1, StartDay: 1, EndDay: 10, Schedule: testSchedule(1, "A", work)},
				domain.TimelineSegment{RevisionID: 2, StartDay: 12, EndDay: 31, Schedule: testSchedule(2, "B", work)},
			),
			want: "starts on day 12",
		},
		{
			name: "overlapping segments",
			timeline: testTimeline(
				domain.TimelineSegment{RevisionID: 1, StartDay: 1, EndDay: 11, Schedule: testSchedule(1, "A", work)},
				domain.TimelineSegment{RevisionID: 2, StartDay: 11, EndDay: 31, Schedule: testSchedule(2, "B", work)},
			),
			want: "starts on day 11",
		},
		{
			name: "does not reach day 31",
			timeline: testTimeline(
				domain.TimelineSegment{RevisionID: 1, StartDay: 1, EndDay: 30, Schedule: testSchedule(1, "A", work)},
			),
			want: "must cover day 1 through day 31",
		},
		{
			name: "segment starts too late for February",
			timeline: testTimeline(
				domain.TimelineSegment{RevisionID: 1, StartDay: 1, EndDay: 28, Schedule: testSchedule(1, "A", work)},
				domain.TimelineSegment{RevisionID: 2, StartDay: 29, EndDay: 31, Schedule: testSchedule(2, "B", work)},
			),
			want: "every month",
		},
		{
			name: "more than five segments",
			timeline: testTimeline(
				domain.TimelineSegment{RevisionID: 1, StartDay: 1, EndDay: 5, Schedule: testSchedule(1, "A", work)},
				domain.TimelineSegment{RevisionID: 2, StartDay: 6, EndDay: 10, Schedule: testSchedule(2, "B", work)},
				domain.TimelineSegment{RevisionID: 3, StartDay: 11, EndDay: 15, Schedule: testSchedule(3, "C", work)},
				domain.TimelineSegment{RevisionID: 4, StartDay: 16, EndDay: 20, Schedule: testSchedule(4, "D", work)},
				domain.TimelineSegment{RevisionID: 5, StartDay: 21, EndDay: 25, Schedule: testSchedule(5, "E", work)},
				domain.TimelineSegment{RevisionID: 6, StartDay: 26, EndDay: 31, Schedule: testSchedule(6, "F", work)},
			),
			want: "at most 5",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := ValidateTimeline(tt.timeline)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("ValidateTimeline() error = %v, want containing %q", err, tt.want)
			}
		})
	}
}

func TestResolveTimelineAnchors(t *testing.T) {
	t.Parallel()

	first := testSchedule(
		11,
		"A",
		domain.Entry{Kind: domain.ShiftWork, PostText: "北闸", ExportLabel: domain.ExportDay},
		domain.Entry{Kind: domain.ShiftWork, PostText: "南门", ExportLabel: domain.ExportNight},
		domain.Entry{Kind: domain.ShiftOff},
	)
	second := testSchedule(
		12,
		"B",
		domain.Entry{Kind: domain.ShiftWork, PostText: "东门", ExportLabel: domain.Export24},
		domain.Entry{Kind: domain.ShiftOff},
	)
	third := testSchedule(
		13,
		"C",
		domain.Entry{Kind: domain.ShiftWork, PostText: "西门", ExportLabel: domain.ExportDay},
	)
	timeline := testTimeline(
		domain.TimelineSegment{RevisionID: 11, StartDay: 1, EndDay: 10, Schedule: first},
		domain.TimelineSegment{RevisionID: 12, StartDay: 11, EndDay: 15, Schedule: second},
		domain.TimelineSegment{RevisionID: 13, StartDay: 16, EndDay: 31, Schedule: third},
	)
	now := time.Date(2026, time.October, 21, 12, 0, 0, 0, time.UTC)
	location, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatalf("time.LoadLocation() error = %v", err)
	}
	inputs := []AnchorInput{
		{RevisionID: 11, AnchorDate: time.Date(2026, time.October, 5, 0, 0, 0, 0, location), Post: "南门"},
		{RevisionID: 12, AnchorDate: time.Date(2026, time.October, 12, 0, 0, 0, 0, location), Post: "东门"},
		{RevisionID: 13, AnchorDate: time.Date(2026, time.October, 20, 0, 0, 0, 0, location), Post: "西门"},
	}

	anchors, err := ResolveTimelineAnchors(timeline, inputs, now)
	if err != nil {
		t.Fatalf("ResolveTimelineAnchors() error = %v", err)
	}
	if len(anchors) != 3 || anchors[0].RevisionID != 11 || anchors[0].Phase != 1 ||
		anchors[1].Phase != 0 || anchors[2].Phase != 0 {
		t.Fatalf("anchors = %#v", anchors)
	}

	outOfRange := []AnchorInput{
		{RevisionID: 11, AnchorDate: time.Date(2026, time.October, 11, 0, 0, 0, 0, location), Post: "北闸"},
		inputs[1],
		inputs[2],
	}
	if _, err := ResolveTimelineAnchors(timeline, outOfRange, now); err == nil ||
		!strings.Contains(err.Error(), "must be between day 1 and day 10") {
		t.Fatalf("out-of-window anchor error = %v", err)
	}

	if _, err := ResolveTimelineAnchors(timeline, inputs[:2], now); err == nil ||
		!strings.Contains(err.Error(), "requires an anchor") {
		t.Fatalf("missing segment anchor error = %v", err)
	}
}

func TestCalculateSegmentGroupMonthMergesRanges(t *testing.T) {
	t.Parallel()

	first := testSchedule(
		21,
		"A",
		domain.Entry{Kind: domain.ShiftWork, ExportLabel: domain.ExportDay, PostText: "北闸"},
		domain.Entry{Kind: domain.ShiftWork, ExportLabel: domain.ExportNight, PostText: "南门"},
	)
	second := testSchedule(
		22,
		"B",
		domain.Entry{Kind: domain.ShiftWork, ExportLabel: domain.Export24, PostText: "东门"},
		domain.Entry{Kind: domain.ShiftOff},
		domain.Entry{Kind: domain.ShiftWork, ExportLabel: domain.ExportNight, PostText: "西门"},
	)
	third := testSchedule(
		23,
		"C",
		domain.Entry{Kind: domain.ShiftWork, ExportLabel: domain.Export24, PostText: "中控"},
	)
	timeline := testTimeline(
		domain.TimelineSegment{RevisionID: 21, StartDay: 1, EndDay: 10, Title: "A", Schedule: first},
		domain.TimelineSegment{RevisionID: 22, StartDay: 11, EndDay: 15, Title: "B", Schedule: second},
		domain.TimelineSegment{RevisionID: 23, StartDay: 16, EndDay: 31, Title: "C", Schedule: third},
	)
	now := time.Date(2026, time.October, 21, 12, 0, 0, 0, time.UTC)
	location, _ := time.LoadLocation("Asia/Shanghai")
	anchors := []domain.TimelineAnchor{
		{RevisionID: 21, AnchorDate: time.Date(2026, time.October, 5, 0, 0, 0, 0, location), Phase: 0},
		{RevisionID: 22, AnchorDate: time.Date(2026, time.October, 12, 0, 0, 0, 0, location), Phase: 0},
		{RevisionID: 23, AnchorDate: time.Date(2026, time.October, 20, 0, 0, 0, 0, location), Phase: 0},
	}

	attendance, err := CalculateSegmentGroupMonth(timeline, anchors, now)
	if err != nil {
		t.Fatalf("CalculateSegmentGroupMonth() error = %v", err)
	}
	if len(attendance.Days) != 31 || len(attendance.Segments) != 3 {
		t.Fatalf("merged month = %#v", attendance)
	}
	if attendance.Days[0].Label != domain.ExportDay {
		t.Fatalf("day 1 label = %q, want 白班 from segment A", attendance.Days[0].Label)
	}
	if attendance.Days[9].Label != domain.ExportNight ||
		attendance.Days[10].Label != domain.ExportNight ||
		attendance.Days[11].Label != domain.Export24 {
		t.Fatalf(
			"segment boundary labels = %q/%q/%q",
			attendance.Days[9].Label,
			attendance.Days[10].Label,
			attendance.Days[11].Label,
		)
	}
	if attendance.Days[14].Label != domain.Export24 ||
		attendance.Days[15].Label != domain.Export24 {
		t.Fatalf("second boundary labels = %q/%q", attendance.Days[14].Label, attendance.Days[15].Label)
	}
	if attendance.Days[30].Label != domain.Export24 {
		t.Fatalf("day 31 label = %q, want 24班 from segment C", attendance.Days[30].Label)
	}
	if attendance.Segments[0].Title != "A" || attendance.Segments[2].AnchorPhase != 0 {
		t.Fatalf("segments = %#v", attendance.Segments)
	}
}

func TestCalculateSegmentGroupMonthClampsLastSegmentInShortMonth(t *testing.T) {
	t.Parallel()

	schedule := testSchedule(
		31,
		"全月",
		domain.Entry{Kind: domain.ShiftWork, ExportLabel: domain.ExportDay, PostText: "北闸"},
		domain.Entry{Kind: domain.ShiftWork, ExportLabel: domain.ExportNight, PostText: "南门"},
	)
	timeline := testTimeline(
		domain.TimelineSegment{RevisionID: 32, StartDay: 1, EndDay: 10, Title: "前段", Schedule: schedule},
		domain.TimelineSegment{RevisionID: 33, StartDay: 11, EndDay: 15, Title: "中段", Schedule: schedule},
		domain.TimelineSegment{RevisionID: 31, StartDay: 16, EndDay: 31, Title: "全月", Schedule: schedule},
	)
	now := time.Date(2027, time.February, 10, 12, 0, 0, 0, time.UTC)
	location, _ := time.LoadLocation("Asia/Shanghai")
	anchors := []domain.TimelineAnchor{
		{RevisionID: 32, AnchorDate: time.Date(2027, time.February, 5, 0, 0, 0, 0, location), Phase: 0},
		{RevisionID: 33, AnchorDate: time.Date(2027, time.February, 12, 0, 0, 0, 0, location), Phase: 0},
		{RevisionID: 31, AnchorDate: time.Date(2027, time.February, 20, 0, 0, 0, 0, location), Phase: 0},
	}
	attendance, err := CalculateSegmentGroupMonth(timeline, anchors, now)
	if err != nil {
		t.Fatalf("CalculateSegmentGroupMonth() error = %v", err)
	}
	if len(attendance.Days) != 28 {
		t.Fatalf("February day count = %d, want 28", len(attendance.Days))
	}
	last := attendance.Segments[2]
	if last.StartDay != 16 || last.EndDay != 31 || len(last.Days) != 13 {
		t.Fatalf("last segment = %#v", last)
	}
}

func TestDistributeDayRanges(t *testing.T) {
	t.Parallel()

	existing := []domain.TimelineSegment{
		{StartDay: 1, EndDay: 10},
		{StartDay: 11, EndDay: 15},
		{StartDay: 16, EndDay: 31},
	}
	ranges, err := DistributeDayRanges(existing, 1)
	if err != nil {
		t.Fatalf("DistributeDayRanges() error = %v", err)
	}
	want := []DayRange{
		{StartDay: 1, EndDay: 10},
		{StartDay: 11, EndDay: 15},
		{StartDay: 16, EndDay: 23},
		{StartDay: 24, EndDay: 31},
	}
	if len(ranges) != len(want) {
		t.Fatalf("ranges = %#v, want %#v", ranges, want)
	}
	for index := range want {
		if ranges[index] != want[index] {
			t.Fatalf("ranges = %#v, want %#v", ranges, want)
		}
	}

	defaults, err := DefaultDayRanges(3)
	if err != nil {
		t.Fatalf("DefaultDayRanges() error = %v", err)
	}
	if defaults[0] != (DayRange{1, 10}) ||
		defaults[1] != (DayRange{11, 20}) ||
		defaults[2] != (DayRange{21, 31}) {
		t.Fatalf("defaults = %#v", defaults)
	}
}
