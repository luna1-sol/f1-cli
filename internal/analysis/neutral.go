// Package analysis works out tyre strategies and race pace from raw data.
package analysis

import (
	"slices"
	"strings"
	"time"

	"f1-cli/internal/f1api"
)

// Kinds of NeutralPeriod.
const (
	SafetyCar        = "SC"
	VirtualSafetyCar = "VSC"
	RedFlag          = "RED"
)

// NeutralPeriod is a part of the race that was slowed down or stopped. The
// laps are those of the leader.
type NeutralPeriod struct {
	Kind      string    `json:"kind"`
	StartLap  int       `json:"startLap"`
	EndLap    int       `json:"endLap"`
	StartDate time.Time `json:"startDate"`
	EndDate   time.Time `json:"endDate"`
}

// NeutralPeriods finds the safety cars and red flags up to the chequered flag.
func NeutralPeriods(messages []f1api.RaceControlMessage) []NeutralPeriod {
	messages = slices.Clone(messages)
	slices.SortStableFunc(messages, func(a, b f1api.RaceControlMessage) int { return a.Date.Compare(b.Date) })

	periods := []NeutralPeriod{}
	var current *NeutralPeriod
	lap := 0
	extend := func(date time.Time) {
		current.EndLap = max(current.EndLap, lap)
		current.EndDate = date
	}
	finish := func() {
		periods = append(periods, *current)
		current = nil
	}
	for _, m := range messages {
		if m.LapNumber != nil {
			lap = *m.LapNumber
		}
		if current != nil && current.Kind == RedFlag {
			if containsAny(m.Message, "RESUME", "STANDING START", "ROLLING START", "SAFETY CAR WILL", "EXTRA FORMATION LAP") {
				extend(m.Date)
				continue
			}
			// Nothing announces that racing is back to normal, so the period
			// ends when the race has moved on without another message about the
			// restart. That may take a lap, for an extra formation lap.
			if lap > current.EndLap+1 {
				finish()
			}
		}

		kind := opens(m)
		if finished := isFlag(m, "CHEQUERED"); finished || kind != "" {
			if current != nil {
				if current.Kind != RedFlag { // which ended with its last message
					extend(m.Date)
				}
				finish()
			}
			if finished {
				return periods
			}
			current = &NeutralPeriod{Kind: kind, StartLap: lap, EndLap: lap, StartDate: m.Date, EndDate: m.Date}
			continue
		}
		if current != nil && current.Kind != RedFlag && m.Category == "SafetyCar" && containsAny(m.Message, "ENDING", "IN THIS LAP") {
			extend(m.Date)
			finish()
		}
	}
	if current != nil {
		finish()
	}
	return periods
}

// opens returns the kind of period that m starts, or "".
func opens(m f1api.RaceControlMessage) string {
	switch {
	case isFlag(m, "RED"), strings.HasPrefix(m.Message, "RED FLAG - RACE SUSPENDED"): // the latter since 2026
		return RedFlag
	case m.Category != "SafetyCar" || !strings.Contains(m.Message, "DEPLOYED"):
		return ""
	case containsAny(m.Message, "VSC", "VIRTUAL"):
		return VirtualSafetyCar
	default:
		return SafetyCar
	}
}

func isFlag(m f1api.RaceControlMessage, flag string) bool { return m.Flag != nil && *m.Flag == flag }

func containsAny(s string, parts ...string) bool {
	return slices.ContainsFunc(parts, func(p string) bool { return strings.Contains(s, p) })
}
