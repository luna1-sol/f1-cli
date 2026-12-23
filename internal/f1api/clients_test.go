package f1api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"f1-cli/internal/clierr"
	"f1-cli/internal/fetch"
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
	if d := drivers[0]; d.Position != 1 || *d.Code != "ANT" || d.Points != 442 || d.Wins != 10 || !slices.Equal(d.Teams, []string{"Mercedes"}) {
		t.Errorf("first driver = %+v", d)
	}
	// The API does not tell in which order a driver joined the teams.
	i := slices.IndexFunc(drivers, func(d StandingRow) bool { return *d.Code == "LAW" })
	if got := drivers[i].Teams; !slices.Equal(got, []string{"RB F1 Team", "Red Bull"}) {
		t.Errorf("teams of LAW = %q", got)
	}
	teams, err := j.ConstructorStandings(t.Context(), 2026)
	if err != nil || len(teams) != 11 {
		t.Fatalf("got %d teams, %v; want 11", len(teams), err)
	}
	if c := teams[0]; c.Name != "Mercedes" || c.Points != 736 || c.Code != nil || c.Teams != nil {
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
	results, err := o.Results(t.Context(), s)
	if err != nil || len(results) != 22 || *results[0].Position != 1 || results[21].Position != nil || !results[21].DNF {
		t.Errorf("results: %d, %v", len(results), err)
	}
	messages, err := o.RaceControl(t.Context(), s)
	if err != nil || len(messages) == 0 || messages[0].Date.IsZero() {
		t.Errorf("race control: %d, %v", len(messages), err)
	}
}

// For Mexico 2026, the API also has eight messages from the day before.
func TestRaceControlLeavesOutOtherSessions(t *testing.T) {
	now := at("2026-12-23")
	start := time.Date(2026, 11, 1, 20, 0, 0, 0, time.UTC)
	messages, err := NewOpenF1(new(testapi.API).Client(t, now), now).RaceControl(t.Context(), Session{SessionKey: 11404, DateStart: start})
	if err != nil || len(messages) != 161 || messages[0].Date.Before(start.Add(-time.Hour)) {
		t.Errorf("%d messages, %v; want the 161 of the race", len(messages), err)
	}
}

func TestRefreshesSavedData(t *testing.T) {
	now := time.Date(2026, 12, 6, 17, 0, 0, 0, time.UTC) // four hours after the start
	clock := func() time.Time { return now }
	api := new(testapi.API)
	c := api.Client(t, clock)
	j, o := NewJolpica(c, clock), NewOpenF1(c, clock)
	start := time.Date(2026, 12, 6, 13, 0, 0, 0, time.UTC)
	for _, tt := range []struct {
		days, requests int
	}{
		{0, 3},
		{60, 3}, // the first copy was saved too early to be final
		{29, 0},
		{2, 3}, // a ruling can change a result much later
	} {
		now = now.AddDate(0, 0, tt.days)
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
		if n := api.Calls() - before; n != tt.requests {
			t.Errorf("%d requests after %d more days, want %d", n, tt.days, tt.requests)
		}
	}
}

// flaky answers the first request for each URL with an empty list.
type flaky struct {
	testapi.API
	asked map[string]bool
}

func (f *flaky) RoundTrip(r *http.Request) (*http.Response, error) {
	url := r.URL.String()
	if f.asked[url] {
		return f.API.RoundTrip(r)
	}
	f.asked[url] = true
	body := `{"MRData":{"RaceTable":{"Races":[]},"StandingsTable":{"StandingsLists":[]}}}`
	if strings.HasPrefix(url, openF1URL) {
		body = "[]"
	}
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func TestEmptyAnswersAreNotKept(t *testing.T) {
	now := at("2026-12-23")
	c := fetch.New(fetch.Config{CacheDir: t.TempDir(), Transport: &flaky{asked: map[string]bool{}}, Now: now, Sleep: func(context.Context, time.Duration) error { return nil }})
	j, o := NewJolpica(c, now), NewOpenF1(c, now)

	_, err := j.Calendar(t.Context(), 2026)
	var ce *clierr.Error
	if !errors.As(err, &ce) || !strings.Contains(ce.Message, "2026年の日程") {
		t.Errorf("error = %v, want one for a season without a calendar", err)
	}
	races, err := j.Calendar(t.Context(), 2026)
	if err != nil || len(races) != 23 {
		t.Fatalf("%d races, %v; want 23", len(races), err)
	}
	if rows, err := j.DriverStandings(t.Context(), 2026); !errors.As(err, &ce) || !strings.Contains(ce.Message, "2026年のランキング") {
		t.Errorf("%d drivers, %v; want an error after the first race", len(rows), err)
	}
	if rows, err := j.DriverStandings(t.Context(), 2026); err != nil || len(rows) != 25 {
		t.Errorf("%d drivers, %v; want 25", len(rows), err)
	}
	if rows, err := j.ConstructorStandings(t.Context(), 2026); err == nil {
		t.Errorf("%d teams without an error", len(rows))
	}
	if s, err := o.RaceSession(t.Context(), races[22]); err == nil {
		t.Errorf("session = %v from an empty list", s)
	}
	s, err := o.RaceSession(t.Context(), races[22])
	if err != nil || s.SessionKey != 11436 {
		t.Errorf("session = %v, %v; want 11436", s, err)
	}
	if rows, err := o.RaceControl(t.Context(), s); err == nil {
		t.Errorf("%d messages without an error", len(rows))
	}
	if rows, err := o.RaceControl(t.Context(), s); err != nil || len(rows) == 0 {
		t.Errorf("%d messages, %v", len(rows), err)
	}
}

// Between March and the first race, there is a calendar but no standings.
func TestStandingsBeforeTheFirstRace(t *testing.T) {
	for now, ok := range map[string]bool{"2026-03-08T06:59:00Z": true, "2026-03-08T07:00:00Z": false} {
		clock := at(now)
		c := fetch.New(fetch.Config{Transport: &flaky{asked: map[string]bool{}}, Now: clock, Sleep: func(context.Context, time.Duration) error { return nil }})
		j := NewJolpica(c, clock)
		_, _ = j.Calendar(t.Context(), 2026) // the empty answer
		if rows, err := j.DriverStandings(t.Context(), 2026); (err == nil) != ok || len(rows) != 0 {
			t.Errorf("%s: %d drivers, %v", now, len(rows), err)
		}
	}
}

func TestTeamStandingsBeganIn1958(t *testing.T) {
	now := at("2026-12-23")
	api := new(testapi.API)
	j := NewJolpica(api.Client(t, now), now)
	if rows, err := j.ConstructorStandings(t.Context(), 1957); err != nil || rows == nil || len(rows) != 0 {
		t.Errorf("rows = %v, %v; want an empty list", rows, err)
	}
	if n := api.Calls(); n != 0 {
		t.Errorf("%d requests for what does not exist", n)
	}
	_, _ = j.ConstructorStandings(t.Context(), 1958)
	if api.Calls() == 0 {
		t.Error("no request for the first season with team standings")
	}
}

// Before a season begins, it is normal that the API has nothing about it.
func TestSeasonWithoutCalendar(t *testing.T) {
	for _, tt := range []struct {
		now      string
		ok       bool
		requests int // for two calls
	}{
		{"2026-12-23", true, 1},
		{"2027-02-28", true, 1},
		{"2027-02-28T15:00:00Z", false, 2}, // 1 March in Japan
	} {
		now := at(tt.now)
		api := new(testapi.API)
		j := NewJolpica(api.Client(t, now), now)
		for range 2 {
			if races, err := j.Calendar(t.Context(), 2027); (err == nil) != tt.ok || len(races) != 0 {
				t.Errorf("%s: %d races, %v", tt.now, len(races), err)
			}
		}
		if n := api.Calls(); n != tt.requests {
			t.Errorf("%s: %d requests, want %d", tt.now, n, tt.requests)
		}
	}
}

func resultOf(t *testing.T, season, round int, code string) ResultRow {
	t.Helper()
	now := at("2026-12-23")
	rows, err := NewJolpica(new(testapi.API).Client(t, now), now).Results(t.Context(), Race{Season: season, Round: round})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.Code == code {
			return r
		}
	}
	t.Fatalf("no result for %s", code)
	return ResultRow{}
}

// The API gives disqualified drivers a last place, and may keep their time.
func TestResultsOfDisqualifiedDrivers(t *testing.T) {
	for _, r := range []ResultRow{resultOf(t, 2023, 18, "HAM"), resultOf(t, 2024, 14, "RUS")} {
		if r.Position != "D" || r.Time != nil || r.LapsBehind != 0 || r.Status != "Disqualified" {
			t.Errorf("result = %+v, want position D without a time", r)
		}
	}
}

// The API's gap of a lapped driver ignores the laps they are behind, so it
// would place them ahead of drivers who finished in front.
func TestResultsOfLappedDrivers(t *testing.T) {
	for code, behind := range map[string]int{"SAI": 1, "PER": 2} {
		if r := resultOf(t, 2026, 23, code); r.LapsBehind != behind || r.Time != nil {
			t.Errorf("%s = %+v, want %d laps behind and no time", code, r, behind)
		}
	}
	for _, code := range []string{"VER", "PIA", "LIN"} { // LIN retired on lap 1
		if r := resultOf(t, 2026, 23, code); r.LapsBehind != 0 {
			t.Errorf("%s = %+v", code, r)
		}
	}
}

// pagedStandings serves standings of 108 drivers in pages of at most 100.
type pagedStandings struct{}

func (pagedStandings) RoundTrip(r *http.Request) (*http.Response, error) {
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	var rows []string
	for i := offset + 1; i <= min(offset+100, 108); i++ {
		rows = append(rows, fmt.Sprintf(`{"position":"%d","points":"0","wins":"0","Driver":{"givenName":"Driver","familyName":"%d"}}`, i, i))
	}
	body := fmt.Sprintf(`{"MRData":{"total":"108","StandingsTable":{"StandingsLists":[{"DriverStandings":[%s]}]}}}`, strings.Join(rows, ","))
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func TestStandingsWithSeveralPages(t *testing.T) {
	now := at("2026-12-23")
	c := fetch.New(fetch.Config{CacheDir: t.TempDir(), Transport: pagedStandings{}, Now: now, Sleep: func(context.Context, time.Duration) error { return nil }})
	rows, err := NewJolpica(c, now).DriverStandings(t.Context(), 1953)
	if err != nil || len(rows) != 108 {
		t.Fatalf("%d drivers, %v; want 108", len(rows), err)
	}
	for i, r := range rows {
		if r.Position != i+1 {
			t.Fatalf("row %d has position %d", i, r.Position)
		}
	}
}
