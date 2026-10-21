// Package schedule decodes Sloop payloads and calculates monthly attendance.
package schedule

import (
	"bytes"
	"compress/flate"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/zhenbo/duty-attendance/internal/domain"
)

const (
	maxInputChars   = 24_000
	maxTokenChars   = 20_000
	maxDecodedBytes = 100_000
	maxCycleItems   = 4_096
	maxPresetItems  = 4_096
	defaultTimezone = "Asia/Shanghai"
	minYear         = 1900
	minAccessLength = 6
	maxAccessLength = 64
)

var (
	tokenPattern    = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
	encodedPattern  = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	clockPattern    = regexp.MustCompile(`^(?:[01][0-9]|2[0-3]):[0-5][0-9]$`)
	presetIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,80}$`)
	datePattern     = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}$`)
)

// ParsedShare is the production-safe subset of a Sloop cycle.
type ParsedShare struct {
	Title      string
	Timezone   string
	TodayIndex int
	Entries    []domain.Entry
}

// DecodeShare validates and decompresses a full Sloop URL or z.* token offline.
func DecodeShare(input string) (ParsedShare, error) {
	token, err := ExtractToken(input)
	if err != nil {
		return ParsedShare{}, err
	}

	raw, err := decompressToken(token)
	if err != nil {
		return ParsedShare{}, err
	}

	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()

	var wire any
	if err := decoder.Decode(&wire); err != nil {
		return ParsedShare{}, fmt.Errorf("decoding share json: %w", err)
	}

	root, ok := wire.([]any)
	if !ok || len(root) < 3 {
		return ParsedShare{}, errors.New("share payload must be [version, plan, presets]")
	}

	version, err := integerValue(root[0], "wire version")
	if err != nil || version != 1 {
		return ParsedShare{}, errors.New("unsupported share wire version")
	}

	planValue, ok := root[1].(map[string]any)
	if !ok {
		return ParsedShare{}, errors.New("share plan must be an object")
	}

	presetValues, ok := root[2].([]any)
	if !ok {
		return ParsedShare{}, errors.New("share presets must be an array")
	}
	if len(presetValues) > maxPresetItems {
		return ParsedShare{}, fmt.Errorf("share presets exceed %d items", maxPresetItems)
	}

	presetIDs, err := normalizePresetIDs(presetValues)
	if err != nil {
		return ParsedShare{}, err
	}

	parsed, err := normalizePlan(planValue, presetIDs)
	if err != nil {
		return ParsedShare{}, err
	}

	return parsed, nil
}

// ExtractToken accepts a full Sloop URL, a #share fragment, or a z.* token.
func ExtractToken(value string) (string, error) {
	input := strings.TrimSpace(value)
	if input == "" || len(input) > maxInputChars {
		return "", errors.New("share input is empty or too large")
	}

	if strings.HasPrefix(input, "z.") && tokenPattern.MatchString(input) {
		return input, nil
	}

	parsed, err := url.Parse(input)
	if err != nil {
		return "", fmt.Errorf("parsing share url: %w", err)
	}

	candidates := []string{}
	if parsed.Fragment != "" {
		fragment, err := url.ParseQuery(parsed.Fragment)
		if err == nil {
			candidates = append(candidates, fragment.Get("share"))
		}
	}
	candidates = append(candidates, parsed.Query().Get("share"))

	token := ""
	for _, candidate := range candidates {
		if candidate != "" {
			token = candidate
			break
		}
	}

	if !tokenPattern.MatchString(token) {
		return "", errors.New("share token was not found")
	}

	return token, nil
}

// ClassifyExport maps a Sloop shift to one of the three workbook labels.
func ClassifyExport(kind domain.ShiftKind, name string) domain.ExportLabel {
	if kind != domain.ShiftWork {
		return domain.ExportBlank
	}

	normalized := strings.ToLower(strings.Join(strings.Fields(name), ""))
	switch {
	case strings.Contains(normalized, "24"):
		return domain.Export24
	case normalized == "白班", normalized == "大白":
		return domain.ExportDay
	case normalized == "夜班":
		return domain.ExportNight
	default:
		return domain.ExportBlank
	}
}

// BuildSchedule applies administrator overrides to a parsed share.
func BuildSchedule(
	parsed ParsedShare,
	exportLabels []domain.ExportLabel,
	postTexts []string,
	sourceHash string,
) (domain.Schedule, error) {
	if len(exportLabels) != len(parsed.Entries) || len(postTexts) != len(parsed.Entries) {
		return domain.Schedule{}, errors.New("schedule override count does not match cycle length")
	}

	entries := make([]domain.Entry, len(parsed.Entries))
	for index, source := range parsed.Entries {
		entry := source
		entry.ExportLabel = exportLabels[index]
		entry.PostText = normalizeWhitespace(postTexts[index])

		if entry.Kind == domain.ShiftOff {
			entry.ExportLabel = domain.ExportBlank
			entry.PostText = ""
		}

		entries[index] = entry
	}

	schedule := domain.Schedule{
		Title:        parsed.Title,
		Timezone:     parsed.Timezone,
		SourceSHA256: sourceHash,
		Entries:      entries,
	}
	if err := ValidateForPublish(schedule); err != nil {
		return domain.Schedule{}, err
	}

	return schedule, nil
}

// ValidateForPublish enforces the invariants required by employee anchoring.
func ValidateForPublish(schedule domain.Schedule) error {
	if strings.TrimSpace(schedule.Title) == "" {
		return errors.New("schedule title is required")
	}
	if schedule.Timezone == "" {
		schedule.Timezone = defaultTimezone
	}
	if _, err := time.LoadLocation(schedule.Timezone); err != nil {
		return fmt.Errorf("invalid schedule timezone: %w", err)
	}
	if len(schedule.Entries) == 0 {
		return errors.New("schedule must contain at least one phase")
	}

	posts := map[string]int{}
	for index, entry := range schedule.Entries {
		if entry.Phase != index {
			return fmt.Errorf("phase %d is not sequential", entry.Phase)
		}

		switch entry.Kind {
		case domain.ShiftOff:
			if entry.ExportLabel != domain.ExportBlank || entry.PostText != "" {
				return fmt.Errorf("off phase %d must not have a label or post", entry.Phase)
			}
		case domain.ShiftWork:
			if !isValidExportLabel(entry.ExportLabel) {
				return fmt.Errorf("work phase %d has an unknown export label", entry.Phase)
			}
			if entry.PostText == "" {
				return fmt.Errorf("work phase %d requires a unique post", entry.Phase)
			}
			if previous, exists := posts[entry.PostText]; exists {
				return fmt.Errorf(
					"work phases %d and %d share post %q",
					previous,
					entry.Phase,
					entry.PostText,
				)
			}
			posts[entry.PostText] = entry.Phase
		default:
			return fmt.Errorf("phase %d has invalid kind", entry.Phase)
		}
	}

	return nil
}

// ValidateAccessCode checks the administrator-entered shared code length.
func ValidateAccessCode(code string) error {
	length := utf8.RuneCountInString(strings.TrimSpace(code))
	if length < minAccessLength || length > maxAccessLength {
		return fmt.Errorf(
			"access code must contain between %d and %d characters",
			minAccessLength,
			maxAccessLength,
		)
	}

	return nil
}

func normalizePlan(raw map[string]any, presetIDs map[string]struct{}) (ParsedShare, error) {
	title, err := requiredAlias(raw, "title", "t")
	if err != nil {
		return ParsedShare{}, err
	}

	timezone, err := requiredAlias(raw, "timezone", "z")
	if err != nil {
		return ParsedShare{}, err
	}

	timezoneText, err := textValue(timezone, "plan timezone", 255)
	if err != nil {
		return ParsedShare{}, err
	}
	if _, err := time.LoadLocation(timezoneText); err != nil {
		return ParsedShare{}, fmt.Errorf("invalid plan timezone: %w", err)
	}

	titleText, err := textValue(title, "plan title", 64)
	if err != nil {
		return ParsedShare{}, err
	}

	cycleValue, err := requiredAlias(raw, "cycle", "c")
	if err != nil {
		return ParsedShare{}, err
	}

	cycle, ok := cycleValue.([]any)
	if !ok || len(cycle) == 0 {
		return ParsedShare{}, errors.New("plan cycle must be a non-empty array")
	}
	if len(cycle) > maxCycleItems {
		return ParsedShare{}, fmt.Errorf("plan cycle exceeds %d items", maxCycleItems)
	}

	todayValue, err := requiredAlias(raw, "todayIndex", "i")
	if err != nil {
		return ParsedShare{}, err
	}
	todayIndex, err := integerValue(todayValue, "plan todayIndex")
	if err != nil {
		return ParsedShare{}, err
	}
	if todayIndex < 0 || todayIndex >= len(cycle) {
		return ParsedShare{}, errors.New("plan todayIndex is outside the cycle")
	}

	if _, err := requiredAlias(raw, "durationMonths", "d"); err != nil {
		return ParsedShare{}, err
	}
	if _, err := requiredAlias(raw, "includeRest", "r"); err != nil {
		return ParsedShare{}, err
	}

	entries := make([]domain.Entry, len(cycle))
	for index, value := range cycle {
		entry, err := normalizeEntry(value, index, presetIDs)
		if err != nil {
			return ParsedShare{}, err
		}

		entries[index] = entry
	}

	return ParsedShare{
		Title:      titleText,
		Timezone:   timezoneText,
		TodayIndex: todayIndex,
		Entries:    entries,
	}, nil
}

func normalizeEntry(raw any, phase int, presetIDs map[string]struct{}) (domain.Entry, error) {
	var (
		kindRaw      any
		nameRaw      any
		startRaw     any
		endRaw       any
		endOffsetRaw any
		presetIDRaw  any
		noteRaw      any = ""
	)

	switch value := raw.(type) {
	case []any:
		if len(value) < 7 {
			return domain.Entry{}, fmt.Errorf("phase %d must contain at least seven fields", phase)
		}

		kindRaw = value[0]
		nameRaw = value[1]
		startRaw = value[2]
		endRaw = value[3]
		presetIDRaw = value[5]
		endOffsetRaw = value[6]
		if len(value) > 7 {
			noteRaw = value[7]
		}
	case map[string]any:
		kindRaw = value["kind"]
		nameRaw = value["name"]
		startRaw = value["start"]
		endRaw = value["end"]
		presetIDRaw = value["presetId"]
		endOffsetRaw = value["endDayOffset"]
		if note, exists := value["note"]; exists {
			noteRaw = note
		}
	default:
		return domain.Entry{}, fmt.Errorf("phase %d must be an object or compact array", phase)
	}

	kindText, err := textValue(kindRaw, fmt.Sprintf("phase %d kind", phase), 16)
	if err != nil {
		return domain.Entry{}, err
	}

	kind := domain.ShiftKind(kindText)
	switch kindText {
	case "w":
		kind = domain.ShiftWork
	case "o":
		kind = domain.ShiftOff
	}
	if kind != domain.ShiftWork && kind != domain.ShiftOff {
		return domain.Entry{}, fmt.Errorf("phase %d has invalid kind", phase)
	}

	name, err := textValue(nameRaw, fmt.Sprintf("phase %d name", phase), 28)
	if err != nil {
		return domain.Entry{}, err
	}

	start, err := clockValue(startRaw, fmt.Sprintf("phase %d start", phase))
	if err != nil {
		return domain.Entry{}, err
	}

	end, err := clockValue(endRaw, fmt.Sprintf("phase %d end", phase))
	if err != nil {
		return domain.Entry{}, err
	}

	endOffset, err := integerValue(endOffsetRaw, fmt.Sprintf("phase %d endDayOffset", phase))
	if err != nil {
		return domain.Entry{}, err
	}
	if endOffset < 0 || endOffset > 7 {
		return domain.Entry{}, fmt.Errorf("phase %d endDayOffset must be between 0 and 7", phase)
	}

	if err := validatePresetReference(presetIDRaw, phase, presetIDs); err != nil {
		return domain.Entry{}, err
	}

	note, err := optionalText(noteRaw, fmt.Sprintf("phase %d note", phase), 500)
	if err != nil {
		return domain.Entry{}, err
	}

	if !isFullDayOff(kind, start, end, endOffset) {
		startMinutes := clockMinutes(start)
		endMinutes := clockMinutes(end)
		duration := endOffset*1440 + endMinutes - startMinutes
		if duration <= 0 {
			return domain.Entry{}, fmt.Errorf("phase %d has a non-positive duration", phase)
		}
	}

	return domain.Entry{
		Phase:        phase,
		Kind:         kind,
		RawName:      normalizeWhitespace(name),
		ExportLabel:  ClassifyExport(kind, name),
		PostText:     normalizeWhitespace(note),
		StartTime:    start,
		EndTime:      end,
		EndDayOffset: endOffset,
	}, nil
}

func normalizePresetIDs(values []any) (map[string]struct{}, error) {
	ids := make(map[string]struct{}, len(values))
	for index, value := range values {
		var idValue any

		switch preset := value.(type) {
		case []any:
			if len(preset) < 8 {
				return nil, fmt.Errorf("preset %d must contain at least eight fields", index)
			}
			idValue = preset[0]
		case map[string]any:
			idValue = preset["id"]
		default:
			return nil, fmt.Errorf("preset %d must be an object or compact array", index)
		}

		id, err := textValue(idValue, fmt.Sprintf("preset %d id", index), 80)
		if err != nil {
			return nil, err
		}
		if !presetIDPattern.MatchString(id) {
			return nil, fmt.Errorf("preset %d has invalid id", index)
		}
		if _, exists := ids[id]; exists {
			return nil, errors.New("preset ids must be unique")
		}

		ids[id] = struct{}{}
	}

	return ids, nil
}

func validatePresetReference(raw any, phase int, presetIDs map[string]struct{}) error {
	if raw == nil || raw == "" {
		return nil
	}

	id, err := textValue(raw, fmt.Sprintf("phase %d presetId", phase), 80)
	if err != nil {
		return err
	}
	if !presetIDPattern.MatchString(id) {
		return fmt.Errorf("phase %d has invalid preset id", phase)
	}
	if _, exists := presetIDs[id]; !exists {
		return fmt.Errorf("phase %d references an unknown preset", phase)
	}

	return nil
}

func decompressToken(token string) ([]byte, error) {
	if !strings.HasPrefix(token, "z.") || len(token) > maxTokenChars {
		return nil, errors.New("invalid or oversized share token")
	}

	encoded := strings.TrimPrefix(token, "z.")
	if !encodedPattern.MatchString(encoded) || len(encoded)%4 == 1 {
		return nil, errors.New("invalid base64url payload")
	}

	compressed, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return nil, fmt.Errorf("decoding base64url payload: %w", err)
	}

	reader := flate.NewReader(bytes.NewReader(compressed))
	defer reader.Close()

	raw, err := io.ReadAll(io.LimitReader(reader, maxDecodedBytes+1))
	if err != nil {
		return nil, fmt.Errorf("decompressing share payload: %w", err)
	}
	if len(raw) > maxDecodedBytes {
		return nil, fmt.Errorf("decoded payload exceeds %d bytes", maxDecodedBytes)
	}

	return raw, nil
}

func requiredAlias(values map[string]any, expanded, compact string) (any, error) {
	if value, exists := values[expanded]; exists {
		return value, nil
	}
	if value, exists := values[compact]; exists {
		return value, nil
	}

	return nil, fmt.Errorf("plan.%s is required", expanded)
}

func textValue(value any, field string, limit int) (string, error) {
	text, ok := value.(string)
	if !ok || text == "" {
		return "", fmt.Errorf("%s must be a non-empty string", field)
	}
	if utf8.RuneCountInString(text) > limit {
		return "", fmt.Errorf("%s exceeds %d characters", field, limit)
	}

	return normalizeWhitespace(text), nil
}

func optionalText(value any, field string, limit int) (string, error) {
	if value == nil {
		return "", nil
	}

	text, ok := value.(string)
	if !ok {
		return "", fmt.Errorf("%s must be a string", field)
	}
	if utf8.RuneCountInString(text) > limit {
		return "", fmt.Errorf("%s exceeds %d characters", field, limit)
	}

	return normalizeWhitespace(text), nil
}

func clockValue(value any, field string) (string, error) {
	text, ok := value.(string)
	if !ok || !clockPattern.MatchString(text) {
		return "", fmt.Errorf("%s must use HH:MM", field)
	}

	return text, nil
}

func integerValue(value any, field string) (int, error) {
	switch number := value.(type) {
	case json.Number:
		parsed, err := strconv.ParseInt(string(number), 10, 32)
		if err != nil {
			return 0, fmt.Errorf("%s must be an integer", field)
		}

		return int(parsed), nil
	case int:
		return number, nil
	case float64:
		if number != float64(int(number)) {
			return 0, fmt.Errorf("%s must be an integer", field)
		}

		return int(number), nil
	default:
		return 0, fmt.Errorf("%s must be an integer", field)
	}
}

func normalizeWhitespace(value string) string {
	return strings.Join(strings.Fields(value), " ")
}

func isValidExportLabel(label domain.ExportLabel) bool {
	switch label {
	case domain.Export24, domain.ExportDay, domain.ExportNight:
		return true
	default:
		return false
	}
}

func clockMinutes(value string) int {
	return int(value[0]-'0')*600 +
		int(value[1]-'0')*60 +
		int(value[3]-'0')*10 +
		int(value[4]-'0')
}

func isFullDayOff(kind domain.ShiftKind, start, end string, endOffset int) bool {
	return kind == domain.ShiftOff &&
		start == "00:00" &&
		end == "00:00" &&
		endOffset == 0
}

// ParseAnchorDate parses YYYY-MM-DD in the schedule timezone.
func ParseAnchorDate(value, timezone string) (time.Time, error) {
	if !datePattern.MatchString(value) {
		return time.Time{}, errors.New("anchor date must use YYYY-MM-DD")
	}

	location, err := time.LoadLocation(timezone)
	if err != nil {
		return time.Time{}, fmt.Errorf("loading schedule timezone: %w", err)
	}

	parsed, err := time.ParseInLocation(time.DateOnly, value, location)
	if err != nil {
		return time.Time{}, fmt.Errorf("parsing anchor date: %w", err)
	}
	if parsed.Year() < minYear {
		return time.Time{}, errors.New("anchor date is too old")
	}

	return parsed, nil
}
