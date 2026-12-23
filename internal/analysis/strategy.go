package analysis

import (
	"strconv"

	"f1-cli/internal/f1api"
)

// Values of StrategyRow.Status.
const (
	Finished     = "finished"
	DidNotFinish = "DNF"
	DidNotStart  = "DNS"
	Disqualified = "DSQ"
	Unclassified = "NC" // finished without a position
)

const unknownCompound = "UNKNOWN"

// Strategy is the tyre use of every driver in a race.
type Strategy struct {
	TotalLaps int             `json:"totalLaps"`
	Rows      []StrategyRow   `json:"rows"`
	Neutral   []NeutralPeriod `json:"neutral"`
}

// StrategyRow is the tyre use of one driver.
type StrategyRow struct {
	Code     string          `json:"code"`
	Team     string          `json:"team"`
	Colour   string          `json:"colour"`
	Position *int            `json:"position"`
	Status   string          `json:"status"`
	Laps     int             `json:"laps"`
	Stints   []StrategyStint `json:"stints"`
}

// StrategyStint is a run of laps on one set of tyres.
type StrategyStint struct {
	Compound string `json:"compound"`
	StartLap int    `json:"startLap"`
	EndLap   int    `json:"endLap"`
	TyreAge  int    `json:"tyreAge"`
}

// BuildStrategy lists the stints of every driver, in the order of results.
func BuildStrategy(drivers []f1api.Driver, stints []f1api.Stint, results []f1api.SessionResult, messages []f1api.RaceControlMessage) Strategy {
	byNumber := map[int]f1api.Driver{}
	for _, d := range drivers {
		byNumber[d.DriverNumber] = d
	}
	s := Strategy{Rows: []StrategyRow{}, Neutral: NeutralPeriods(messages)}
	for _, r := range results {
		laps := completedLaps(r, stints)
		s.TotalLaps = max(s.TotalLaps, laps)
		d := byNumber[r.DriverNumber]
		code := d.NameAcronym
		if code == "" {
			code = strconv.Itoa(r.DriverNumber)
		}
		s.Rows = append(s.Rows, StrategyRow{
			Code:     code,
			Team:     d.TeamName,
			Colour:   colour(d),
			Position: r.Position,
			Status:   status(r),
			Laps:     laps,
			Stints:   driverStints(stints, r.DriverNumber, laps),
		})
	}
	return s
}

// completedLaps returns the number of laps of a driver, from their stints if
// the result does not say.
func completedLaps(r f1api.SessionResult, stints []f1api.Stint) int {
	if r.NumberOfLaps != nil {
		return *r.NumberOfLaps
	}
	laps := 0
	for _, s := range stints {
		if s.DriverNumber == r.DriverNumber {
			laps = max(laps, s.LapEnd)
		}
	}
	return laps
}

func status(r f1api.SessionResult) string {
	switch {
	case r.DSQ:
		return Disqualified
	case r.DNS:
		return DidNotStart
	case r.DNF:
		return DidNotFinish
	case r.Position == nil:
		return Unclassified
	default:
		return Finished
	}
}

func colour(d f1api.Driver) string {
	if d.TeamColour == nil {
		return ""
	}
	return *d.TeamColour
}

// driverStints returns the stints of a driver who completed the given number
// of laps. It drops the broken rows, which end before they start, that the API
// has for some races.
func driverStints(stints []f1api.Stint, driver, laps int) []StrategyStint {
	kept := []StrategyStint{}
	for _, s := range stints {
		end := min(s.LapEnd, laps)
		if s.DriverNumber != driver || end < s.LapStart {
			continue
		}
		compound := unknownCompound
		if s.Compound != nil {
			compound = *s.Compound
		}
		kept = append(kept, StrategyStint{Compound: compound, StartLap: s.LapStart, EndLap: end, TyreAge: s.TyreAgeAtStart})
	}
	return kept
}
