package f1api

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"f1-cli/internal/clierr"
	"f1-cli/internal/testapi"
)

func at(date string) func() time.Time {
	t, err := time.Parse(time.DateOnly, date)
	if err != nil {
		panic(err)
	}
	return func() time.Time { return t }
}

func TestResolveRace(t *testing.T) {
	tests := []struct {
		name  string
		query string
		year  int
		now   string
		want  int      // round in 2026
		err   []string // parts of the message and hint
	}{
		{name: "latest", now: "2026-12-23", want: 23},
		{name: "latest during the season", now: "2026-08-01", want: 11},
		{name: "circuit", query: "monza", now: "2026-12-23", want: 13},
		{name: "GP suffix", query: "Italian GP", now: "2026-12-23", want: 13},
		{name: "full name", query: "Italian Grand Prix", now: "2026-12-23", want: 13},
		{name: "round", query: "13", now: "2026-12-23", want: 13},
		{name: "round is not a prefix", query: "1", now: "2026-12-23", want: 1},
		{name: "without accents", query: "sao paulo", now: "2026-12-23", want: 20},
		{name: "with accents", query: "São Paulo", now: "2026-12-23", want: 20},
		{name: "moved race", query: "bahrain", now: "2026-12-23", want: 16},
		{name: "part of a word", query: "zandv", now: "2026-12-23", want: 12},
		{name: "exact name before country", query: "spanish", now: "2026-12-23", want: 14},
		{name: "shared country", query: "spain", now: "2026-12-23", err: []string{"Barcelona Grand Prix", "Spanish Grand Prix"}},
		{name: "shared prefix", query: "austr", now: "2026-12-23", err: []string{"Australian Grand Prix", "Austrian Grand Prix"}},
		{name: "cancelled", query: "jeddah", year: 2026, now: "2026-12-23", err: []string{"見つかりません"}},
		{name: "only the suffix", query: "gp", year: 2026, now: "2026-12-23", err: []string{"見つかりません"}},
		{name: "unknown round", query: "99", year: 2026, now: "2026-12-23", err: []string{"見つかりません"}},
		{name: "unknown season", year: 1949, now: "2026-12-23", err: []string{"1949年"}},
		{name: "GP in the new year", query: "monza", now: "2027-01-10", want: 13},
		{name: "latest in the new year", now: "2027-01-10", want: 23},
		{name: "not held yet", query: "monza", year: 2026, now: "2026-08-01", err: []string{"まだ開催されていません"}},
		{name: "not held yet, no earlier season", query: "monza", now: "2026-08-01", err: []string{"まだ開催されていません"}},
		{name: "season not started", year: 2026, now: "2026-02-01", err: []string{"まだ開催されていません"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			now := at(tt.now)
			j := NewJolpica(new(testapi.API).Client(t, now), now)
			got, err := ResolveRace(t.Context(), j.Calendar, tt.query, tt.year, now(), func(string) {})
			if tt.err == nil {
				if err != nil || got.Season != 2026 || got.Round != tt.want {
					t.Fatalf("got %d round %d, %v; want 2026 round %d", got.Season, got.Round, err, tt.want)
				}
				return
			}
			var ce *clierr.Error
			if !errors.As(err, &ce) {
				t.Fatalf("got round %d, error %v; want a clierr.Error", got.Round, err)
			}
			for _, part := range tt.err {
				if !strings.Contains(ce.Message+"\n"+ce.Hint, part) {
					t.Errorf("error %q, hint %q; want %q", ce.Message, ce.Hint, part)
				}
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
	start := time.Date(2026, 12, 6, 13, 0, 0, 0, time.UTC)
	r := Race{Date: "2026-12-06", Start: &start}
	for _, tt := range []struct {
		after    time.Duration
		finished bool
		forever  bool
	}{
		{2*time.Hour + 59*time.Minute, false, false},
		{3 * time.Hour, true, false},
		{27 * time.Hour, true, false},
		{27*time.Hour + time.Second, true, true},
	} {
		now := start.Add(tt.after)
		if got := r.Finished(now); got != tt.finished {
			t.Errorf("Finished after %v = %v", tt.after, got)
		}
		if got := r.DataTTL(now) > 365*24*time.Hour; got != tt.forever {
			t.Errorf("DataTTL after %v = %v", tt.after, r.DataTTL(now))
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

func TestResolveRaceMentionsUpcomingMatches(t *testing.T) {
	for _, tt := range []struct {
		now, query string
		round      int
		note       string // empty for no note
	}{
		{"2026-08-01", "spain", 7, "Spanish Grand Prix"},
		{"2026-04-20", "austr", 1, "Austrian Grand Prix"},
		{"2026-08-01", "barcelona", 7, ""},
		{"2026-08-01", "", 11, ""},
	} {
		now := at(tt.now)
		var notes []string
		j := NewJolpica(new(testapi.API).Client(t, now), now)
		r, err := ResolveRace(t.Context(), j.Calendar, tt.query, 0, now(), func(s string) { notes = append(notes, s) })
		if err != nil || r.Round != tt.round {
			t.Fatalf("%q: round %d, %v", tt.query, r.Round, err)
		}
		if tt.note == "" && len(notes) != 0 || tt.note != "" && (len(notes) != 1 || !strings.Contains(notes[0], tt.note)) {
			t.Errorf("%q: notes = %q, want %q", tt.query, notes, tt.note)
		}
	}
}
