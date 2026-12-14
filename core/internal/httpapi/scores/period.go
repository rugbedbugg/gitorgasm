package scores

import (
	"errors"
	"time"
)

var errInvalidPeriod = errors.New("invalid score period")

// periodBounds are the resolved half-open UTC bounds of a scored period; nil means all time.
type periodBounds struct {
	Start *time.Time `json:"start"`
	End   *time.Time `json:"end"`
}

// defaultPeriod is the window of the background default snapshot.
func defaultPeriod(asOf *time.Time) periodBounds {
	if asOf == nil {
		return periodBounds{}
	}
	end := asOf.UTC()
	start := end.AddDate(0, 0, -30)
	return periodBounds{Start: &start, End: &end}
}

// resolvePeriod mirrors scoring's Period::bounds for an anchored query.
func resolvePeriod(q scoreQuery) (periodBounds, error) {
	raw, hasPeriod := q["period"]
	if !hasPeriod {
		return periodBounds{}, nil
	}
	period, ok := raw.(map[string]any)
	if !ok {
		return periodBounds{}, errInvalidPeriod
	}
	kind, ok := period["kind"].(string)
	if !ok {
		return periodBounds{}, errInvalidPeriod
	}
	switch kind {
	case "all":
		return periodBounds{}, nil
	case "custom":
		start, _, err := periodInstant(period["start"])
		if err != nil {
			return periodBounds{}, err
		}
		end, _, err := periodInstant(period["end"])
		if err != nil || !start.Before(end) {
			return periodBounds{}, errInvalidPeriod
		}
		return periodBounds{Start: &start, End: &end}, nil
	case "preset":
		end, leap, err := periodInstant(period["as_of"])
		if err != nil {
			return periodBounds{}, err
		}
		preset, _ := period["preset"].(string)
		start, err := presetStart(preset, end, leap)
		if err != nil || !start.Before(end) {
			return periodBounds{}, errInvalidPeriod
		}
		return periodBounds{Start: &start, End: &end}, nil
	default:
		return periodBounds{}, errInvalidPeriod
	}
}

// presetStart resolves a named period ending at the exclusive end. A leap-second end
// keeps its calendar date, matching the scoring engine.
func presetStart(preset string, end time.Time, leap bool) (time.Time, error) {
	date := end
	if leap {
		date = end.Add(-time.Second)
	}
	midnight := time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, time.UTC)
	switch preset {
	case "last7_days":
		return end.AddDate(0, 0, -7), nil
	case "last30_days":
		return end.AddDate(0, 0, -30), nil
	case "last90_days":
		return end.AddDate(0, 0, -90), nil
	case "last365_days":
		return end.AddDate(0, 0, -365), nil
	case "today":
		return midnight, nil
	case "this_week":
		return midnight.AddDate(0, 0, -((int(midnight.Weekday()) + 6) % 7)), nil
	case "this_month":
		return time.Date(date.Year(), date.Month(), 1, 0, 0, 0, 0, time.UTC), nil
	default:
		return time.Time{}, errInvalidPeriod
	}
}

// periodInstant parses an RFC 3339 instant in UTC. An explicit leap second (:60)
// becomes the following second, and leap reports that it was one.
func periodInstant(value any) (time.Time, bool, error) {
	text, ok := value.(string)
	if !ok {
		return time.Time{}, false, errInvalidPeriod
	}
	leap := len(text) > 19 && text[17:19] == "60"
	if leap {
		text = text[:17] + "59" + text[19:]
	}
	parsed, err := time.Parse(time.RFC3339Nano, text)
	if err != nil {
		return time.Time{}, false, errInvalidPeriod
	}
	parsed = parsed.UTC()
	if leap {
		parsed = parsed.Add(time.Second)
	}
	return parsed, leap, nil
}
