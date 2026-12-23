package f1api

import (
	"context"
	"errors"
	"fmt"
	"time"

	"f1-cli/internal/clierr"
	"f1-cli/internal/fetch"
)

const (
	openF1URL         = "https://api.openf1.org/v1"
	firstOpenF1Season = 2023
	// maxStartGap is how far the two APIs may disagree about a race's start.
	maxStartGap = 36 * time.Hour
	// missingTTL is how long to believe that an old race lacks some data.
	missingTTL = 30 * 24 * time.Hour
)

// Session identifies a race on OpenF1.
type Session struct {
	SessionKey  int       `json:"session_key"`
	DateStart   time.Time `json:"date_start"`
	IsCancelled bool      `json:"is_cancelled"`
}

// Driver is a driver as entered in a session.
type Driver struct {
	DriverNumber int     `json:"driver_number"`
	NameAcronym  string  `json:"name_acronym"`
	FullName     string  `json:"full_name"`
	LastName     string  `json:"last_name"`
	TeamName     string  `json:"team_name"`
	TeamColour   *string `json:"team_colour"`
}

// Stint is a run of laps on one set of tyres.
type Stint struct {
	DriverNumber   int     `json:"driver_number"`
	StintNumber    int     `json:"stint_number"`
	LapStart       int     `json:"lap_start"`
	LapEnd         int     `json:"lap_end"`
	Compound       *string `json:"compound"`
	TyreAgeAtStart int     `json:"tyre_age_at_start"`
}

// Lap is one lap of one driver.
type Lap struct {
	DriverNumber int        `json:"driver_number"`
	LapNumber    int        `json:"lap_number"`
	DateStart    *time.Time `json:"date_start"`
	LapDuration  *float64   `json:"lap_duration"`
	IsPitOutLap  bool       `json:"is_pit_out_lap"`
}

// Pit is a visit to the pit lane.
type Pit struct {
	DriverNumber int `json:"driver_number"`
	LapNumber    int `json:"lap_number"`
}

// RaceControlMessage is a message from race control.
type RaceControlMessage struct {
	Date      time.Time `json:"date"`
	LapNumber *int      `json:"lap_number"`
	Category  string    `json:"category"`
	Flag      *string   `json:"flag"`
	Message   string    `json:"message"`
}

// SessionResult is the final result of one driver.
type SessionResult struct {
	Position     *int `json:"position"`
	DriverNumber int  `json:"driver_number"`
	NumberOfLaps *int `json:"number_of_laps"` // nil for disqualified drivers
	DNF          bool `json:"dnf"`
	DNS          bool `json:"dns"`
	DSQ          bool `json:"dsq"`
}

// OpenF1 is a client of the OpenF1 API.
type OpenF1 struct {
	client *fetch.Client
	now    func() time.Time
}

// NewOpenF1 returns an OpenF1 that sends its requests through c.
func NewOpenF1(c *fetch.Client, now func() time.Time) *OpenF1 {
	return &OpenF1{client: c, now: now}
}

// CheckSeason returns an error if OpenF1 has no data for a season.
func CheckSeason(season int) error {
	if season < firstOpenF1Season {
		return clierr.New(
			fmt.Sprintf("戦略とペースを表示できるのは%d年以降のレースだけです", firstOpenF1Season),
			"それより前のレースは f1 result で結果を確認できます")
	}
	return nil
}

// RaceSession finds the session of a race. The APIs share no identifier and
// can disagree about the start time, so it takes the nearest race.
func (o *OpenF1) RaceSession(ctx context.Context, race Race) (Session, error) {
	if err := CheckSeason(race.Season); err != nil {
		return Session{}, err
	}
	if race.Start == nil {
		return Session{}, notPublished()
	}
	url := fmt.Sprintf("%s/sessions?year=%d&session_name=Race", openF1URL, race.Season)
	sessions, err := fetch.GetJSON(ctx, o.client, url, fetch.Options[[]Session]{TTL: yearTTL(race.Season, o.now())})
	if err != nil && !errors.Is(err, fetch.ErrNotFound) {
		return Session{}, err
	}
	var nearest *Session
	smallest := maxStartGap
	for _, s := range sessions {
		if gap := s.DateStart.Sub(*race.Start).Abs(); !s.IsCancelled && gap <= smallest {
			nearest, smallest = &s, gap
		}
	}
	if nearest == nil {
		return Session{}, notPublished()
	}
	return *nearest, nil
}

// Drivers returns the drivers of a session.
func (o *OpenF1) Drivers(ctx context.Context, s Session) ([]Driver, error) {
	return sessionData[Driver](ctx, o, s, "drivers")
}

// Stints returns the tyre stints of every driver.
func (o *OpenF1) Stints(ctx context.Context, s Session) ([]Stint, error) {
	return sessionData[Stint](ctx, o, s, "stints")
}

// Laps returns the laps of every driver.
func (o *OpenF1) Laps(ctx context.Context, s Session) ([]Lap, error) {
	return sessionData[Lap](ctx, o, s, "laps")
}

// Pits returns the pit lane visits of every driver. It returns none for races
// where the API lacks them, such as Australia 2023.
func (o *OpenF1) Pits(ctx context.Context, s Session) ([]Pit, error) {
	pits, err := getSession[Pit](ctx, o, s, "pit", min(o.ttl(s), missingTTL))
	if errors.Is(err, fetch.ErrNotFound) {
		return nil, nil
	}
	return pits, err
}

// RaceControl returns the messages from race control.
func (o *OpenF1) RaceControl(ctx context.Context, s Session) ([]RaceControlMessage, error) {
	return sessionData[RaceControlMessage](ctx, o, s, "race_control")
}

// Results returns the final result of every driver.
func (o *OpenF1) Results(ctx context.Context, s Session) ([]SessionResult, error) {
	return sessionData[SessionResult](ctx, o, s, "session_result")
}

// sessionData returns the rows of an endpoint that every race should have.
func sessionData[T any](ctx context.Context, o *OpenF1, s Session, endpoint string) ([]T, error) {
	rows, err := getSession[T](ctx, o, s, endpoint, 0)
	if !errors.Is(err, fetch.ErrNotFound) {
		return rows, err
	}
	if o.ttl(s) == fetch.Forever {
		return nil, clierr.New("OpenF1 にはこのレースのデータがありません", "結果は f1 result で確認できます")
	}
	return nil, notPublished()
}

func getSession[T any](ctx context.Context, o *OpenF1, s Session, endpoint string, incompleteTTL time.Duration) ([]T, error) {
	url := fmt.Sprintf("%s/%s?session_key=%d", openF1URL, endpoint, s.SessionKey)
	return fetch.GetJSON(ctx, o.client, url, fetch.Options[[]T]{
		TTL:           o.ttl(s),
		Complete:      func(rows []T) bool { return len(rows) > 0 },
		IncompleteTTL: incompleteTTL,
	})
}

func (o *OpenF1) ttl(s Session) time.Duration {
	return dataTTL(s.DateStart.Add(raceDuration), o.now())
}
