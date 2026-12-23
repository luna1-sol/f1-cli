package f1api

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"f1-cli/internal/clierr"
	"f1-cli/internal/testapi"
)

// at returns a clock that stands still at a date or an RFC 3339 time.
func at(s string) func() time.Time {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		if t, err = time.Parse(time.RFC3339, s); err != nil {
			panic(err)
		}
	}
	return func() time.Time { return t }
}

// season2025 has some races of 2025. Unlike 2026, it had one race in Spain, two
// in Italy, and 24 rounds.
var season2025 = []Race{
	{Season: 2025, Round: 2, Name: "Chinese Grand Prix", Locality: "Shanghai", Country: "China", Date: "2025-03-23"},
	{Season: 2025, Round: 7, Name: "Emilia Romagna Grand Prix", Locality: "Imola", Country: "Italy", Date: "2025-05-18"},
	{Season: 2025, Round: 9, Name: "Spanish Grand Prix", Locality: "Barcelona", Country: "Spain", Date: "2025-06-01"},
	{Season: 2025, Round: 13, Name: "Belgian Grand Prix", Locality: "Spa", Country: "Belgium", Date: "2025-07-27"},
	{Season: 2025, Round: 16, Name: "Italian Grand Prix", Locality: "Monza", Country: "Italy", Date: "2025-09-07"},
	{Season: 2025, Round: 24, Name: "Abu Dhabi Grand Prix", Locality: "Abu Dhabi", Country: "UAE", Date: "2025-12-07"},
}

func TestResolveRace(t *testing.T) {
	clock := at("2026-12-23")
	season2026, err := NewJolpica(new(testapi.API).Client(t, clock), clock).Calendar(t.Context(), 2026)
	if err != nil {
		t.Fatal(err)
	}
	calendar := func(_ context.Context, year int) ([]Race, error) {
		return map[int][]Race{2025: season2025, 2026: season2026}[year], nil
	}
	tests := []struct {
		name  string
		query string
		year  int
		now   string
		want  string   // season and round
		note  []string // parts of the note, if there should be one
		err   []string // parts of the message and hint
		not   string   // must not be in the message or hint
	}{
		{name: "latest", now: "2026-12-23", want: "2026-23"},
		{name: "latest during the season", now: "2026-08-01", want: "2026-11"},
		{name: "latest before the first race", now: "2026-03-01", want: "2025-24"},
		{name: "latest in the new year", now: "2027-01-10", want: "2026-23"},
		{name: "season not started", year: 2026, now: "2026-02-01", err: []string{"まだ開催されていません"}},
		{name: "unknown season", year: 1949, now: "2026-12-23", err: []string{"1949年"}},

		{name: "circuit", query: "monza", now: "2026-12-23", want: "2026-13"},
		{name: "GP suffix", query: "Italian GP", now: "2026-12-23", want: "2026-13"},
		{name: "full name", query: "Italian Grand Prix", now: "2026-12-23", want: "2026-13"},
		{name: "without accents", query: "sao paulo", now: "2026-12-23", want: "2026-20"},
		{name: "with accents", query: "São Paulo", now: "2026-12-23", want: "2026-20"},
		{name: "moved race", query: "bahrain", now: "2026-12-23", want: "2026-16"},
		{name: "part of a word", query: "zandv", now: "2026-12-23", want: "2026-12"},
		{name: "exact name before country", query: "spanish", now: "2026-12-23", want: "2026-14"},
		{name: "in the new year", query: "monza", now: "2027-01-10", want: "2026-13"},
		{name: "only last year", query: "imola", now: "2026-12-23", want: "2025-7", note: []string{"2026年にない", "2025年"}},
		{name: "cancelled", query: "jeddah", year: 2026, now: "2026-12-23", err: []string{"見つかりません"}},
		{name: "only the suffix", query: "gp", year: 2026, now: "2026-12-23", err: []string{"見つかりません"}},

		{name: "several", query: "spain", now: "2026-12-23", err: []string{"2026年に複数", "Barcelona Grand Prix", "Spanish Grand Prix"}, not: "--year"},
		{name: "shared prefix", query: "austr", now: "2026-12-23", err: []string{"Australian Grand Prix", "Austrian Grand Prix"}},
		{name: "several last year", query: "italy", now: "2026-06-20", err: []string{"2025年に複数", "Emilia Romagna Grand Prix", "Italian Grand Prix", "--year 2025"}},
		{name: "another one to come", query: "spain", now: "2026-08-01", want: "2026-7", note: []string{"Spanish Grand Prix"}},
		{name: "another one to come, by prefix", query: "austr", now: "2026-04-20", want: "2026-1", note: []string{"Austrian Grand Prix"}},
		{name: "best match only", query: "barcelona", now: "2026-08-01", want: "2026-7"},

		{name: "not held yet", query: "monza", now: "2026-08-01", want: "2025-16", note: []string{"Italian Grand Prix 2026 はまだ開催されていません", "2025年"}},
		{name: "not held yet, with year", query: "monza", year: 2026, now: "2026-08-01", err: []string{"Italian Grand Prix 2026 はまだ開催されていません", "--year 2025"}},
		{name: "not held yet, nor last year", query: "madrid", now: "2026-08-01", err: []string{"Spanish Grand Prix 2026 はまだ開催されていません"}, not: "--year"},
		{name: "just held", query: "shanghai", now: "2026-03-15T09:37:00Z", want: "2025-2", note: []string{"Chinese Grand Prix 2026", "3時間後", "2025年"}},
		{name: "just held, with year", query: "shanghai", year: 2026, now: "2026-03-15T09:37:00Z", err: []string{"Chinese Grand Prix 2026", "3時間後", "--year 2025"}},

		// A round number means this year's, even if only last year's was held.
		{name: "round", query: "13", now: "2026-12-23", want: "2026-13"},
		{name: "round is not a prefix", query: "1", now: "2026-12-23", want: "2026-1"},
		{name: "round not held yet", query: "13", now: "2026-08-01", err: []string{"Italian Grand Prix 2026 はまだ開催されていません", "--year 2025"}},
		{name: "round of last year only", query: "24", now: "2026-12-23", err: []string{"2026年に見つかりません", "--year 2025"}},
		{name: "round with year", query: "24", year: 2025, now: "2026-12-23", want: "2025-24"},
		{name: "round before the new calendar", query: "13", now: "2027-01-10", want: "2026-13"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var notes []string
			got, err := ResolveRace(t.Context(), calendar, tt.query, tt.year, at(tt.now)(), func(s string) { notes = append(notes, s) })
			if tt.err == nil {
				if race := fmt.Sprintf("%d-%d", got.Season, got.Round); err != nil || race != tt.want {
					t.Fatalf("got %s, %v; want %s", race, err, tt.want)
				}
				if len(notes) != min(len(tt.note), 1) {
					t.Fatalf("notes = %q, want one with %q", notes, tt.note)
				}
				for _, part := range tt.note {
					if !strings.Contains(notes[0], part) {
						t.Errorf("note %q lacks %q", notes[0], part)
					}
				}
				return
			}
			var ce *clierr.Error
			if !errors.As(err, &ce) {
				t.Fatalf("got %d round %d, error %v; want a clierr.Error", got.Season, got.Round, err)
			}
			text := ce.Message + "\n" + ce.Hint
			for _, part := range tt.err {
				if !strings.Contains(text, part) {
					t.Errorf("error %q lacks %q", text, part)
				}
			}
			if tt.not != "" && strings.Contains(text, tt.not) {
				t.Errorf("error %q has %q", text, tt.not)
			}
		})
	}
}

// The current year is the year in Japan, where every time is shown.
func TestResolveRaceUsesJapaneseYear(t *testing.T) {
	var asked []int
	calendar := func(_ context.Context, year int) ([]Race, error) {
		asked = append(asked, year)
		return nil, nil
	}
	now := time.Date(2026, 12, 31, 16, 0, 0, 0, time.UTC) // 01:00 on 1 January in Japan
	if _, err := ResolveRace(t.Context(), calendar, "", 0, now, func(string) {}); err == nil {
		t.Error("no error for empty calendars")
	}
	if len(asked) != 2 || asked[0] != 2027 || asked[1] != 2026 {
		t.Errorf("asked for %v, want [2027 2026]", asked)
	}
}

func TestFinishedAndDataTTL(t *testing.T) {
	const month = 30 * 24 * time.Hour // rulings can change old results
	start := time.Date(2026, 12, 6, 13, 0, 0, 0, time.UTC)
	r := Race{Date: "2026-12-06", Start: &start}
	for _, tt := range []struct {
		after    time.Duration
		finished bool
		ttl      time.Duration
	}{
		{2*time.Hour + 59*time.Minute, false, 10 * time.Minute},
		{3 * time.Hour, true, 10 * time.Minute},
		{27 * time.Hour, true, 10 * time.Minute},
		{27*time.Hour + time.Second, true, month},
	} {
		now := start.Add(tt.after)
		if got := r.Finished(now); got != tt.finished {
			t.Errorf("Finished after %v = %v", tt.after, got)
		}
		if got := r.DataTTL(now); got != tt.ttl {
			t.Errorf("DataTTL after %v = %v, want %v", tt.after, got, tt.ttl)
		}
	}

	undated := Race{Date: "1950-05-13"}
	if undated.Finished(time.Date(1950, 5, 13, 23, 0, 0, 0, time.UTC)) {
		t.Error("race without a start time finished on race day")
	}
	if !undated.Finished(time.Date(1950, 5, 14, 0, 0, 0, 0, time.UTC)) {
		t.Error("race without a start time not finished the next day")
	}
}
