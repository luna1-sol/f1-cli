// Package f1api reads F1 data from Jolpica (calendar, results, standings) and
// OpenF1 (laps, tyres, race control).
package f1api

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"f1-cli/internal/clierr"
	"f1-cli/internal/fetch"
)

// Tokyo is the time zone of everything shown to the user. It is fixed because
// Windows may have no time zone database, and Japan has no daylight saving.
var Tokyo = time.FixedZone("JST", 9*60*60)

const (
	raceDuration = 3 * time.Hour
	// settleTime is how long after a race its data may still be corrected.
	settleTime = 24 * time.Hour
	shortTTL   = 10 * time.Minute
	seasonTTL  = time.Hour
)

// Race is a Grand Prix weekend.
type Race struct {
	Season      int    `json:"season"`
	Round       int    `json:"round"`
	Name        string `json:"name"`
	CircuitID   string `json:"circuitId"`
	CircuitName string `json:"circuitName"`
	Locality    string `json:"locality"`
	Country     string `json:"country"`
	Date        string `json:"date"`
	// Start is nil for old races, whose start time is not recorded.
	Start    *time.Time    `json:"start"`
	Sessions []RaceSession `json:"sessions"`
}

// RaceSession is one session of a race weekend, including the race itself.
type RaceSession struct {
	Name  string    `json:"name"`
	Start time.Time `json:"start"`
}

// Finished reports whether the race should be over.
func (r Race) Finished(now time.Time) bool {
	return !now.Before(r.end())
}

func (r Race) end() time.Time {
	if r.Start != nil {
		return r.Start.Add(raceDuration)
	}
	day, err := time.Parse(time.DateOnly, r.Date)
	if err != nil {
		return time.Time{}
	}
	return day.AddDate(0, 0, 1)
}

// DataTTL returns how long data about the race may be cached.
func (r Race) DataTTL(now time.Time) time.Duration {
	return dataTTL(r.end(), now)
}

func dataTTL(end, now time.Time) time.Duration {
	if now.Sub(end) > settleTime {
		return fetch.Forever
	}
	return shortTTL
}

// yearTTL returns how long data about a whole season may be cached.
func yearTTL(year int, now time.Time) time.Duration {
	if year < CurrentYear(now) {
		return fetch.Forever
	}
	return seasonTTL
}

// CurrentYear returns the year in Japan.
func CurrentYear(now time.Time) int { return now.In(Tokyo).Year() }

// ResolveRace finds the finished race meant by query, which may be a round
// number or part of the name or place of a race. An empty query means the
// latest race. Year 0 means the current season, or the previous one if the
// race has not been held yet. If query also matches races that are still to
// come, note is called with a message about them.
func ResolveRace(ctx context.Context, calendar func(context.Context, int) ([]Race, error), query string, year int, now time.Time, note func(string)) (Race, error) {
	years := []int{year}
	if year == 0 {
		y := CurrentYear(now)
		years = []int{y, y - 1}
	}

	var upcoming *Race // the first match that has not been held yet
	var known []Race   // the latest season that has a calendar
	for _, y := range years {
		races, err := calendar(ctx, y)
		if err != nil {
			return Race{}, err
		}
		if known == nil && len(races) > 0 {
			known = races
		}
		matches := races
		if query != "" {
			matches = matchRaces(races, query)
		}
		var finished, later []Race
		for _, r := range matches {
			if r.Finished(now) {
				finished = append(finished, r)
				continue
			}
			later = append(later, r)
			if upcoming == nil {
				upcoming = &r
			}
		}
		switch {
		case len(finished) == 0:
			continue
		case query == "":
			return finished[len(finished)-1], nil
		case len(finished) > 1:
			return Race{}, clierr.New(
				fmt.Sprintf("「%s」に当てはまるレースが複数あります", query),
				"次のどれかを指定してください:\n"+listRaces(finished))
		default:
			if len(later) > 0 {
				note(fmt.Sprintf("「%s」は、まだ開催されていない次のレースにも当てはまります:\n%s", query, listRaces(later)))
			}
			return finished[0], nil
		}
	}

	switch {
	case upcoming != nil:
		return Race{}, clierr.New(
			fmt.Sprintf("%s %d はまだ開催されていません", upcoming.Name, upcoming.Season),
			"前の年のレースは --year で指定できます")
	case known == nil:
		return Race{}, clierr.New(fmt.Sprintf("%d年の日程が見つかりません", years[0]), "")
	default:
		return Race{}, clierr.New(
			fmt.Sprintf("「%s」に当てはまるレースが%d年に見つかりません", query, known[0].Season),
			fmt.Sprintf("%d年のレース:\n%s", known[0].Season, listRaces(known)))
	}
}

func listRaces(races []Race) string {
	lines := make([]string, len(races))
	for i, r := range races {
		lines[i] = fmt.Sprintf("  %2d  %s (%s)", r.Round, r.Name, r.Locality)
	}
	return strings.Join(lines, "\n")
}

// matchRaces returns the races that match query best: whole fields first, then
// the start of a word, then any part.
func matchRaces(races []Race, query string) []Race {
	q := Normalize(query)
	if q == "" {
		return nil
	}
	if round, err := strconv.Atoi(q); err == nil {
		return filterRaces(races, func(r Race) bool { return r.Round == round })
	}
	for _, match := range []func(field string) bool{
		func(f string) bool { return f == q },
		func(f string) bool { return strings.Contains(" "+f, " "+q) },
		func(f string) bool { return strings.Contains(f, q) },
	} {
		found := filterRaces(races, func(r Race) bool {
			return slices.ContainsFunc([]string{r.Name, r.CircuitID, r.CircuitName, r.Locality, r.Country},
				func(f string) bool { return match(Normalize(f)) })
		})
		if len(found) > 0 {
			return found
		}
	}
	return nil
}

func filterRaces(races []Race, keep func(Race) bool) []Race {
	var kept []Race
	for _, r := range races {
		if keep(r) {
			kept = append(kept, r)
		}
	}
	return kept
}

// Normalize reduces s to lower-case words without accents, punctuation or
// "Grand Prix".
func Normalize(s string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(strings.ToLower(s)) {
		switch {
		case unicode.Is(unicode.Mn, r):
		case unicode.IsLetter(r), unicode.IsDigit(r):
			b.WriteRune(r)
		default:
			b.WriteByte(' ')
		}
	}
	words := strings.Fields(b.String())
	var kept []string
	for i := 0; i < len(words); i++ {
		if words[i] == "gp" {
			continue
		}
		if words[i] == "grand" && i+1 < len(words) && words[i+1] == "prix" {
			i++
			continue
		}
		kept = append(kept, words[i])
	}
	return strings.Join(kept, " ")
}

func sortSessions(s []RaceSession) {
	slices.SortStableFunc(s, func(a, b RaceSession) int { return cmp.Compare(a.Start.Unix(), b.Start.Unix()) })
}
