package f1api

import (
	"errors"
	"strings"
	"testing"
	"time"

	"f1-cli/internal/clierr"
	"f1-cli/internal/testapi"
)

func TestCalendar(t *testing.T) {
	now := at("2026-12-23")
	races, err := NewJolpica(new(testapi.API).Client(t, now), now).Calendar(t.Context(), 2026)
	if err != nil || len(races) != 23 {
		t.Fatalf("got %d races, %v; want 23", len(races), err)
	}
	var sprint []string
	for _, s := range races[1].Sessions { // China has a sprint
		sprint = append(sprint, s.Name)
	}
	if got, want := strings.Join(sprint, ","), "Practice 1,Sprint Qualifying,Sprint,Qualifying,Race"; got != want {
		t.Errorf("sessions = %s, want %s", got, want)
	}
}

func TestRaceSession(t *testing.T) {
	now := at("2026-12-23")
	c := new(testapi.API).Client(t, now)
	races, err := NewJolpica(c, now).Calendar(t.Context(), 2026)
	if err != nil {
		t.Fatal(err)
	}
	o := NewOpenF1(c, now)
	keys := map[int]int{}
	for _, r := range races {
		s, err := o.RaceSession(t.Context(), r)
		if err != nil {
			t.Fatalf("round %d: %v", r.Round, err)
		}
		if s.IsCancelled {
			t.Errorf("round %d matched a cancelled session", r.Round)
		}
		keys[s.SessionKey] = r.Round
	}
	if len(keys) != 23 {
		t.Errorf("%d different sessions, want 23", len(keys))
	}
	// The two APIs disagree by three hours about the start in Miami.
	if keys[11280] != 4 || keys[11436] != 23 {
		t.Errorf("sessions by round = %v", keys)
	}
}

func TestRaceSessionBefore2023(t *testing.T) {
	now := at("2026-12-23")
	api := new(testapi.API)
	start := time.Date(2022, 9, 11, 13, 0, 0, 0, time.UTC)
	_, err := NewOpenF1(api.Client(t, now), now).RaceSession(t.Context(), Race{Season: 2022, Start: &start})
	if err == nil || !strings.Contains(err.Error(), "2023年以降") {
		t.Errorf("error = %v", err)
	}
	if api.Calls() != 0 {
		t.Errorf("%d requests, want none", api.Calls())
	}
}

func TestUnpublishedData(t *testing.T) {
	now := at("2026-12-23")
	o := NewOpenF1(new(testapi.API).Client(t, now), now)
	_, err := o.Stints(t.Context(), Session{SessionKey: 1, DateStart: now().Add(-4 * time.Hour)})
	var ce *clierr.Error
	if !errors.As(err, &ce) || !strings.Contains(ce.Message, "まだ公開されていません") {
		t.Errorf("error = %v", err)
	}
	// Data that is still missing long after the race will not appear.
	_, err = o.Stints(t.Context(), Session{SessionKey: 1, DateStart: now().AddDate(-1, 0, 0)})
	if !errors.As(err, &ce) || !strings.Contains(ce.Message, "データがありません") {
		t.Errorf("error = %v", err)
	}
	// OpenF1 lacks the pit stops of some races, which are not essential.
	if pits, err := o.Pits(t.Context(), Session{SessionKey: 1}); err != nil || len(pits) != 0 {
		t.Errorf("pits = %v, %v; want none", pits, err)
	}
	j := NewJolpica(new(testapi.API).Client(t, now), now)
	if _, err = j.Results(t.Context(), Race{Season: 2026, Round: 24}); !errors.As(err, &ce) || !strings.Contains(ce.Message, "まだ公開されていません") {
		t.Errorf("error = %v", err)
	}
}

func TestStandingsAndResults(t *testing.T) {
	now := at("2026-12-23")
	j := NewJolpica(new(testapi.API).Client(t, now), now)

	drivers, err := j.DriverStandings(t.Context(), 2026)
	if err != nil || len(drivers) != 25 {
		t.Fatalf("got %d drivers, %v; want 25", len(drivers), err)
	}
	if d := drivers[0]; d.Position != 1 || *d.Code != "ANT" || d.Points != 442 || d.Wins != 10 || *d.Team != "Mercedes" {
		t.Errorf("first driver = %+v", d)
	}
	teams, err := j.ConstructorStandings(t.Context(), 2026)
	if err != nil || len(teams) != 11 {
		t.Fatalf("got %d teams, %v; want 11", len(teams), err)
	}
	if c := teams[0]; c.Name != "Mercedes" || c.Points != 736 || c.Code != nil {
		t.Errorf("first team = %+v", c)
	}
	rows, err := j.Results(t.Context(), Race{Season: 2026, Round: 23})
	if err != nil || len(rows) != 22 {
		t.Fatalf("got %d results, %v; want 22", len(rows), err)
	}
	if r := rows[1]; r.Position != "2" || r.Code != "PIA" || r.Grid != 5 || r.Laps != 58 || *r.Time != "+1.672" || r.Points != 18 {
		t.Errorf("second place = %+v", r)
	}
	if r := rows[21]; r.Position != "R" || r.Code != "LIN" || r.Time != nil || r.Status != "Retired" {
		t.Errorf("last place = %+v", r)
	}

	empty, err := j.DriverStandings(t.Context(), 2027)
	if err != nil || empty == nil || len(empty) != 0 {
		t.Errorf("standings of an unstarted season = %v, %v; want an empty list", empty, err)
	}
}

func TestOpenF1Data(t *testing.T) {
	now := at("2026-12-23")
	o := NewOpenF1(new(testapi.API).Client(t, now), now)
	s := Session{SessionKey: 11436}
	drivers, err := o.Drivers(t.Context(), s)
	if err != nil || len(drivers) != 22 {
		t.Errorf("drivers: %d, %v", len(drivers), err)
	}
	laps, err := o.Laps(t.Context(), s)
	if err != nil || len(laps) != 117 {
		t.Errorf("laps: %d, %v", len(laps), err)
	}
	pits, err := o.Pits(t.Context(), s)
	if err != nil || len(pits) != 36 {
		t.Errorf("pits: %d, %v", len(pits), err)
	}
	results, err := o.Results(t.Context(), s)
	if err != nil || len(results) != 22 || *results[0].Position != 1 || results[21].Position != nil || !results[21].DNF {
		t.Errorf("results: %d, %v", len(results), err)
	}
	messages, err := o.RaceControl(t.Context(), s)
	if err != nil || len(messages) == 0 || messages[0].Date.IsZero() {
		t.Errorf("race control: %d, %v", len(messages), err)
	}
}

func TestRefreshesDataSavedTooEarly(t *testing.T) {
	now := time.Date(2026, 12, 6, 17, 0, 0, 0, time.UTC) // four hours after the start
	clock := func() time.Time { return now }
	api := new(testapi.API)
	c := api.Client(t, clock)
	j, o := NewJolpica(c, clock), NewOpenF1(c, clock)
	start := time.Date(2026, 12, 6, 13, 0, 0, 0, time.UTC)
	read := func() int {
		t.Helper()
		before := api.Calls()
		if _, err := j.Results(t.Context(), Race{Season: 2026, Round: 23, Start: &start}); err != nil {
			t.Fatal(err)
		}
		if _, err := j.DriverStandings(t.Context(), 2026); err != nil {
			t.Fatal(err)
		}
		if _, err := o.Stints(t.Context(), Session{SessionKey: 11436, DateStart: start}); err != nil {
			t.Fatal(err)
		}
		return api.Calls() - before
	}
	read()
	now = now.AddDate(0, 2, 0)
	if n := read(); n != 3 {
		t.Errorf("%d requests in the next year, want 3 for final data", n)
	}
	now = now.AddDate(0, 2, 0)
	if n := read(); n != 0 {
		t.Errorf("%d requests for final data that was saved, want none", n)
	}
}
