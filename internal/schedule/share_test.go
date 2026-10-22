package schedule

import (
	"bytes"
	"compress/flate"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"github.com/zhenbo/duty-attendance/internal/domain"
)

func TestExtractToken(t *testing.T) {
	t.Parallel()

	token := "z.compact_payload"
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "hash url", input: "https://example.test/#share=" + token, want: token},
		{name: "query url", input: "https://example.test/?share=" + token, want: token},
		{name: "bare token", input: token, want: token},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			got, err := ExtractToken(test.input)
			if err != nil {
				t.Fatalf("ExtractToken() error = %v", err)
			}
			if got != test.want {
				t.Fatalf("ExtractToken() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestDecodeShare(t *testing.T) {
	t.Parallel()

	parsed, err := DecodeShare(makeCompactToken(t))
	if err != nil {
		t.Fatalf("DecodeShare() error = %v", err)
	}

	if parsed.Title != "四班轮转" {
		t.Fatalf("Title = %q", parsed.Title)
	}
	if parsed.Timezone != "Asia/Shanghai" {
		t.Fatalf("Timezone = %q", parsed.Timezone)
	}
	if parsed.TodayIndex != 1 {
		t.Fatalf("TodayIndex = %d, want 1", parsed.TodayIndex)
	}
	if len(parsed.Entries) != 4 {
		t.Fatalf("entry count = %d, want 4", len(parsed.Entries))
	}
	if parsed.Entries[0].ExportLabel != domain.ExportDay {
		t.Fatalf("first export label = %q, want 白班", parsed.Entries[0].ExportLabel)
	}
	if parsed.Entries[0].PostText != "北闸" {
		t.Fatalf("first post text = %q, want 北闸", parsed.Entries[0].PostText)
	}
	if parsed.Entries[2].Kind != domain.ShiftOff {
		t.Fatalf("third kind = %q, want off", parsed.Entries[2].Kind)
	}
}

func TestDecodeShareRejectsOutOfRangeTodayIndex(t *testing.T) {
	t.Parallel()

	wire := compactWire()
	wire[1].(map[string]any)["i"] = 4

	_, err := DecodeShare(makeToken(t, wire))
	if err == nil || !strings.Contains(err.Error(), "todayIndex") {
		t.Fatalf("DecodeShare() error = %v, want todayIndex error", err)
	}
}

func TestDecodeShareRejectsTruncatedToken(t *testing.T) {
	t.Parallel()

	token := makeCompactToken(t)
	_, err := DecodeShare(token[:len(token)-8])
	if err == nil {
		t.Fatal("DecodeShare() accepted a truncated token")
	}
}

func TestClassifyExport(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		kind domain.ShiftKind
		raw  string
		want domain.ExportLabel
	}{
		{name: "24 shift", kind: domain.ShiftWork, raw: "24 小时值班", want: domain.Export24},
		{name: "day shift", kind: domain.ShiftWork, raw: "白班", want: domain.ExportDay},
		{name: "long day shift", kind: domain.ShiftWork, raw: "大白", want: domain.ExportDay},
		{name: "night shift", kind: domain.ShiftWork, raw: "夜班", want: domain.ExportNight},
		{name: "rest", kind: domain.ShiftOff, raw: "休息", want: domain.ExportBlank},
		{name: "unknown", kind: domain.ShiftWork, raw: "机动", want: domain.ExportBlank},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			if got := ClassifyExport(test.kind, test.raw); got != test.want {
				t.Fatalf("ClassifyExport() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestValidateForPublishAllowsDuplicatePosts(t *testing.T) {
	t.Parallel()

	current := domain.Schedule{
		Title:    "班表",
		Timezone: "Asia/Shanghai",
		Entries: []domain.Entry{
			{Phase: 0, Kind: domain.ShiftWork, ExportLabel: domain.ExportDay, PostText: "北闸"},
			{Phase: 1, Kind: domain.ShiftWork, ExportLabel: domain.ExportNight, PostText: "北闸"},
		},
	}

	if err := ValidateForPublish(current); err != nil {
		t.Fatalf("ValidateForPublish() error = %v, want duplicate posts allowed", err)
	}
}

func TestValidateAccessCodeAllowsFourCharacters(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		code    string
		wantErr bool
	}{
		{name: "four characters", code: "B666"},
		{name: "four multibyte characters", code: "值班代码"},
		{name: "three characters", code: "B66", wantErr: true},
		{name: "too long", code: strings.Repeat("A", 65), wantErr: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			err := ValidateAccessCode(test.code)
			if (err != nil) != test.wantErr {
				t.Fatalf("ValidateAccessCode(%q) error = %v, wantErr %v", test.code, err, test.wantErr)
			}
		})
	}
}

func compactWire() []any {
	return []any{
		float64(1),
		map[string]any{
			"t":  "四班轮转",
			"z":  "Asia/Shanghai",
			"r":  float64(1),
			"d":  float64(12),
			"b":  float64(0),
			"bm": float64(3),
			"i":  float64(1),
			"c": []any{
				[]any{"w", "白班", "08:00", "20:00", "sun", "day", float64(0), "北闸"},
				[]any{"w", "夜班", "20:00", "08:00", "clay", "night", float64(1), "南门"},
				[]any{"o", "休息", "00:00", "00:00", "sage", "off", float64(0)},
				[]any{"w", "24 小时", "08:00", "08:00", "fuchsia", "long", float64(1), "调度"},
			},
		},
		[]any{
			[]any{"day", "w", "白班", "08:00", "20:00", float64(0), "sun", true},
			[]any{"night", "w", "夜班", "20:00", "08:00", float64(1), "clay", true},
			[]any{"off", "o", "休息", "00:00", "00:00", float64(0), "sage", true},
			[]any{"long", "w", "24 小时", "08:00", "08:00", float64(1), "fuchsia", true},
		},
	}
}

func makeCompactToken(t *testing.T) string {
	t.Helper()
	return makeToken(t, compactWire())
}

func makeToken(t *testing.T, wire any) string {
	t.Helper()

	raw, err := json.Marshal(wire)
	if err != nil {
		t.Fatalf("marshalling token: %v", err)
	}

	var compressed bytes.Buffer
	writer, err := flate.NewWriter(&compressed, flate.BestCompression)
	if err != nil {
		t.Fatalf("creating compressor: %v", err)
	}
	if _, err := writer.Write(raw); err != nil {
		t.Fatalf("compressing token: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("closing compressor: %v", err)
	}

	return "z." + base64.RawURLEncoding.EncodeToString(compressed.Bytes())
}
