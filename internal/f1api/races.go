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
	// settledTTL is for data that rarely changes. Now and then, a ruling changes
	// a result weeks after the race.
	settledTTL = 30 * 24 * time.Hour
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

// pending says why there is nothing to show of a race that is not finished.
func (r Race) pending(now time.Time) string {
	if r.Start == nil || now.Before(*r.Start) {
		return fmt.Sprintf("%s %d はまだ開催されていません", r.Name, r.Season)
	}
	return fmt.Sprintf("%s %d のデータは、スタートの%d時間後から表示できます", r.Name, r.Season, int(raceDuration.Hours()))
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
	if settled(end, now) {
		return settledTTL
	}
	return shortTTL
}

// settled reports whether all data about a race that ended at end should be
// there.
func settled(end, now time.Time) bool { return now.Sub(end) > settleTime }

// yearTTL returns how long data about a whole season may be cached.
func yearTTL(year int, now time.Time) time.Duration {
	if year < CurrentYear(now) {
		return settledTTL
	}
	return seasonTTL
}

// emptyTTL returns how long to remember that there is no data about a season.
// Once the season has begun, such an answer is not to be trusted.
func emptyTTL(year int, now time.Time) time.Duration {
	if begun(year, now) {
		return 0
	}
	return seasonTTL
}

func begun(year int, now time.Time) bool {
	current := CurrentYear(now)
	return year < current || year == current && !OffSeason(now)
}

// OffSeason reports whether it is a month before the first race of a year.
func OffSeason(now time.Time) bool { return now.In(Tokyo).Month() < time.March }

// CurrentYear returns the year in Japan.
func CurrentYear(now time.Time) int { return now.In(Tokyo).Year() }

// ResolveRace finds the finished race meant by query, which may be a round
// number or part of the name or place of a race. An empty query means the
// latest race. Year 0 means the current season, or the previous one if the
// race is not finished yet. For a round number, it is only the first of them
// that has a calendar, since the same round of another year is another race.
// If the user may have expected another race, note is called with a message.
func ResolveRace(ctx context.Context, calendar func(context.Context, int) ([]Race, error), query string, year int, now time.Time, note func(string)) (Race, error) {
	years := []int{year}
	if year == 0 {
		y := CurrentYear(now)
		years = []int{y, y - 1}
	}
	_, isRound := roundNumber(query)

	var coming *Race // the first match that is not finished
	var known []Race // the latest season that has a calendar
	var y int
	for _, y = range years {
		races, err := calendar(ctx, y)
		if err != nil {
			return Race{}, err
		}
		if len(races) == 0 {
			continue
		}
		if known == nil {
			known = races
		}
		matches := races
		if query != "" {
			matches = matchRaces(races, query)
		}
		finished := filterRaces(matches, func(r Race) bool { return r.Finished(now) })
		later := filterRaces(matches, func(r Race) bool { return !r.Finished(now) })
		switch {
		case len(finished) > 0 && query == "":
			return finished[len(finished)-1], nil
		case len(finished) > 1:
			hint := "次のどれかを指定してください:\n"
			if y != CurrentYear(now) {
				hint = fmt.Sprintf("--year %d を付けて、%s", y, hint)
			}
			return Race{}, clierr.New(fmt.Sprintf("「%s」に当てはまるレースが%d年に複数あります", query, y), hint+listRaces(finished))
		case len(finished) == 1:
			switch {
			case coming != nil:
				note(fmt.Sprintf("%s。%d年のレースを表示します", coming.pending(now), y))
			case y != known[0].Season:
				note(fmt.Sprintf("「%s」に当てはまるレースは%d年にないため、%d年のレースを表示します", query, known[0].Season, y))
			case len(later) > 0:
				note(fmt.Sprintf("「%s」は、まだ表示できない次のレースにも当てはまります:\n%s", query, listRaces(later)))
			}
			return finished[0], nil
		}
		if coming == nil && len(later) > 0 {
			coming = &later[0]
		}
		if isRound {
			break
		}
	}

	earlier := fmt.Sprintf("前の年のレースは --year %d で指定できます", y-1)
	switch {
	case coming != nil && coming.Season == y:
		return Race{}, clierr.New(coming.pending(now), earlier)
	case coming != nil:
		return Race{}, clierr.New(coming.pending(now), "") // nor was it held last year
	case known == nil:
		return Race{}, clierr.New(fmt.Sprintf("%d年の日程が見つかりません", years[0]), "")
	}
	season := known[0].Season
	hint := fmt.Sprintf("%d年のレース:\n%s", season, listRaces(known))
	if isRound {
		hint = earlier + "\n" + hint
	}
	return Race{}, clierr.New(fmt.Sprintf("「%s」に当てはまるレースが%d年に見つかりません", query, season), hint)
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
	if round, ok := roundNumber(query); ok {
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

func roundNumber(query string) (int, bool) {
	n, err := strconv.Atoi(Normalize(query))
	return n, err == nil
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
