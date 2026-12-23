package f1api

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"f1-cli/internal/clierr"
	"f1-cli/internal/fetch"
)

const jolpicaURL = "https://api.jolpi.ca/ergast/f1"

// ResultRow is one classified driver of a race.
type ResultRow struct {
	// Position is a number, or a letter such as R for a retired driver.
	Position string `json:"position"`
	Code     string `json:"code"`
	Name     string `json:"name"`
	Team     string `json:"team"`
	Grid     int    `json:"grid"`
	Laps     int    `json:"laps"`
	// LapsBehind is the number of laps behind the winner at the finish.
	LapsBehind int `json:"lapsBehind"`
	// Time is the winner's time or the gap to it. It is nil for drivers who
	// were lapped or did not finish.
	Time   *string `json:"time"`
	Status string  `json:"status"`
	Points float64 `json:"points"`
}

// Disqualified reports whether the driver was disqualified. The API may still
// give such drivers a position and a time.
func (r ResultRow) Disqualified() bool { return r.Status == "Disqualified" }

// StandingRow is a driver or a team in a championship.
type StandingRow struct {
	Position int     `json:"position"` // 0 if unclassified
	Name     string  `json:"name"`
	Code     *string `json:"code"`
	Team     *string `json:"team"`
	Points   float64 `json:"points"`
	Wins     int     `json:"wins"`
}

// Jolpica is a client of the Jolpica (formerly Ergast) API.
type Jolpica struct {
	client *fetch.Client
	now    func() time.Time
}

// NewJolpica returns a Jolpica that sends its requests through c.
func NewJolpica(c *fetch.Client, now func() time.Time) *Jolpica {
	return &Jolpica{client: c, now: now}
}

type jolpicaResponse struct {
	MRData struct {
		Total     string `json:"total"`
		RaceTable struct {
			Races []jolpicaRace
		}
		StandingsTable struct {
			StandingsLists []struct {
				DriverStandings      []jolpicaStanding
				ConstructorStandings []jolpicaStanding
			}
		}
	}
}

type jolpicaTime struct {
	Date string `json:"date"`
	Time string `json:"time"`
}

func (t *jolpicaTime) parse() *time.Time {
	if t == nil {
		return nil
	}
	parsed, err := time.Parse(time.RFC3339, t.Date+"T"+t.Time)
	if err != nil {
		return nil
	}
	return &parsed
}

type jolpicaRace struct {
	Season   string `json:"season"`
	Round    string `json:"round"`
	RaceName string `json:"raceName"`
	Circuit  struct {
		CircuitID   string `json:"circuitId"`
		CircuitName string `json:"circuitName"`
		Location    struct {
			Locality string `json:"locality"`
			Country  string `json:"country"`
		}
	}
	jolpicaTime
	FirstPractice    *jolpicaTime
	SecondPractice   *jolpicaTime
	ThirdPractice    *jolpicaTime
	SprintShootout   *jolpicaTime // the name of sprint qualifying in 2023
	SprintQualifying *jolpicaTime
	Sprint           *jolpicaTime
	Qualifying       *jolpicaTime
	Results          []struct {
		PositionText string `json:"positionText"`
		Points       string `json:"points"`
		Driver       jolpicaDriver
		Constructor  jolpicaConstructor
		Grid         string `json:"grid"`
		Laps         string `json:"laps"`
		Status       string `json:"status"`
		Time         *struct {
			Time string `json:"time"`
		}
	}
}

type jolpicaDriver struct {
	Code       string `json:"code"`
	GivenName  string `json:"givenName"`
	FamilyName string `json:"familyName"`
}

func (d jolpicaDriver) name() string { return d.GivenName + " " + d.FamilyName }

type jolpicaConstructor struct {
	Name string `json:"name"`
}

type jolpicaStanding struct {
	Position     string `json:"position"`
	Points       string `json:"points"`
	Wins         string `json:"wins"`
	Driver       jolpicaDriver
	Constructors []jolpicaConstructor
	Constructor  jolpicaConstructor
}

const pageSize = 100 // the most that the API returns at once

func (j *Jolpica) get(ctx context.Context, path string, offset int, o fetch.Options[jolpicaResponse]) (jolpicaResponse, error) {
	url := fmt.Sprintf("%s%s.json?limit=%d", jolpicaURL, path, pageSize)
	if offset > 0 {
		url += fmt.Sprintf("&offset=%d", offset)
	}
	return fetch.GetJSON(ctx, j.client, url, o)
}

// Calendar returns the races of a season, or none if it has no calendar yet.
func (j *Jolpica) Calendar(ctx context.Context, year int) ([]Race, error) {
	res, err := j.get(ctx, fmt.Sprintf("/%d/races", year), 0, fetch.Options[jolpicaResponse]{
		TTL:           yearTTL(year, j.now()),
		Complete:      func(r jolpicaResponse) bool { return len(r.MRData.RaceTable.Races) > 0 },
		IncompleteTTL: seasonTTL,
	})
	if err != nil && !errors.Is(err, fetch.ErrNotFound) {
		return nil, err
	}
	races := []Race{}
	for _, r := range res.MRData.RaceTable.Races {
		races = append(races, r.race())
	}
	return races, nil
}

func (r jolpicaRace) race() Race {
	race := Race{
		Season:      atoi(r.Season),
		Round:       atoi(r.Round),
		Name:        r.RaceName,
		CircuitID:   r.Circuit.CircuitID,
		CircuitName: r.Circuit.CircuitName,
		Locality:    r.Circuit.Location.Locality,
		Country:     r.Circuit.Location.Country,
		Date:        r.Date,
		Start:       r.parse(),
		Sessions:    []RaceSession{},
	}
	for _, s := range []struct {
		name string
		at   *jolpicaTime
	}{
		{"Practice 1", r.FirstPractice},
		{"Practice 2", r.SecondPractice},
		{"Practice 3", r.ThirdPractice},
		{"Sprint Qualifying", r.SprintShootout},
		{"Sprint Qualifying", r.SprintQualifying},
		{"Sprint", r.Sprint},
		{"Qualifying", r.Qualifying},
		{"Race", &r.jolpicaTime},
	} {
		if start := s.at.parse(); start != nil {
			race.Sessions = append(race.Sessions, RaceSession{Name: s.name, Start: *start})
		}
	}
	sortSessions(race.Sessions)
	return race
}

// Results returns the classification of a race.
func (j *Jolpica) Results(ctx context.Context, race Race) ([]ResultRow, error) {
	res, err := j.get(ctx, fmt.Sprintf("/%d/%d/results", race.Season, race.Round), 0, fetch.Options[jolpicaResponse]{
		TTL: race.DataTTL(j.now()),
		Complete: func(r jolpicaResponse) bool {
			return len(r.MRData.RaceTable.Races) > 0 && len(r.MRData.RaceTable.Races[0].Results) > 0
		},
	})
	if err != nil && !errors.Is(err, fetch.ErrNotFound) {
		return nil, err
	}
	rows := []ResultRow{}
	for _, r := range res.MRData.RaceTable.Races {
		for _, x := range r.Results {
			row := ResultRow{
				Position: x.PositionText,
				Code:     x.Driver.Code,
				Name:     x.Driver.name(),
				Team:     x.Constructor.Name,
				Grid:     atoi(x.Grid),
				Laps:     atoi(x.Laps),
				Status:   x.Status,
				Points:   atof(x.Points),
			}
			if x.Time != nil && x.Time.Time != "" {
				row.Time = &x.Time.Time
			}
			// Old races have a status such as "+1 Lap" instead of a time.
			finished := row.Time != nil || row.Status == "Lapped" || strings.HasPrefix(row.Status, "+")
			if behind := atoi(r.Results[0].Laps) - row.Laps; finished && behind > 0 && !row.Disqualified() {
				// The API's gap ignores the laps the driver is behind.
				row.LapsBehind, row.Time = behind, nil
			}
			rows = append(rows, row)
		}
	}
	if len(rows) == 0 {
		return nil, notPublished()
	}
	return rows, nil
}

// DriverStandings returns the drivers' championship of a season, or no rows
// before its first race.
func (j *Jolpica) DriverStandings(ctx context.Context, year int) ([]StandingRow, error) {
	standings, err := j.standings(ctx, year, "driverstandings")
	if err != nil {
		return nil, err
	}
	rows := []StandingRow{}
	for _, s := range standings {
		row := s.row()
		row.Name = s.Driver.name()
		if s.Driver.Code != "" {
			row.Code = &s.Driver.Code
		}
		if n := len(s.Constructors); n > 0 {
			row.Team = &s.Constructors[n-1].Name // the driver's latest team
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// ConstructorStandings returns the teams' championship of a season, or no rows
// before its first race and before the championship began in 1958.
func (j *Jolpica) ConstructorStandings(ctx context.Context, year int) ([]StandingRow, error) {
	standings, err := j.standings(ctx, year, "constructorstandings")
	if err != nil {
		return nil, err
	}
	rows := []StandingRow{}
	for _, s := range standings {
		row := s.row()
		row.Name = s.Constructor.Name
		rows = append(rows, row)
	}
	return rows, nil
}

// standings returns every row of a championship. Some seasons in the 1950s had
// more drivers than fit on one page.
func (j *Jolpica) standings(ctx context.Context, year int, kind string) ([]jolpicaStanding, error) {
	var rows []jolpicaStanding
	for {
		res, err := j.get(ctx, fmt.Sprintf("/%d/%s", year, kind), len(rows), fetch.Options[jolpicaResponse]{
			TTL:           yearTTL(year, j.now()),
			Complete:      func(r jolpicaResponse) bool { return len(r.MRData.StandingsTable.StandingsLists) > 0 },
			IncompleteTTL: seasonTTL,
		})
		if err != nil && !errors.Is(err, fetch.ErrNotFound) {
			return nil, err
		}
		before := len(rows)
		for _, list := range res.MRData.StandingsTable.StandingsLists {
			rows = append(rows, list.DriverStandings...)
			rows = append(rows, list.ConstructorStandings...)
		}
		if len(rows) == before || len(rows) >= atoi(res.MRData.Total) {
			return rows, nil
		}
	}
}

func (s jolpicaStanding) row() StandingRow {
	return StandingRow{Position: atoi(s.Position), Points: atof(s.Points), Wins: atoi(s.Wins)}
}

func notPublished() error {
	return clierr.New("このレースのデータはまだ公開されていません", "レース直後は時間をおいて、もう一度実行してください")
}

// The API sends numbers as strings, and leaves out those it does not know.

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

func atof(s string) float64 {
	f, _ := strconv.ParseFloat(s, 64)
	return f
}
