package analysis

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"f1-cli/internal/clierr"
	"f1-cli/internal/f1api"
)

// Pace compares the lap times of two drivers. A delta is the time of A minus
// that of B, so it is negative where A was faster.
type Pace struct {
	A          DriverPace `json:"a"`
	B          DriverPace `json:"b"`
	CommonLaps int        `json:"commonLaps"`
	MeanDelta  *float64   `json:"meanDelta"`
	Deltas     []LapDelta `json:"deltas"`
}

// DriverPace sums up the clean laps of a driver, which are those not slowed by
// the start, a pit stop, a safety car or a red flag.
type DriverPace struct {
	Code      string      `json:"code"`
	Colour    string      `json:"colour"`
	CleanLaps []CleanLap  `json:"cleanLaps"`
	Mean      float64     `json:"mean"`
	Median    float64     `json:"median"`
	Best      float64     `json:"best"`
	Excluded  Excluded    `json:"excluded"`
	Stints    []PaceStint `json:"stints"`
}

// CleanLap is the time of one clean lap.
type CleanLap struct {
	Lap     int     `json:"lap"`
	Seconds float64 `json:"seconds"`
}

// Excluded counts the laps that are not clean, each under one reason.
type Excluded struct {
	Lap1    int `json:"lap1"`
	NoTime  int `json:"noTime"`
	Pit     int `json:"pit"`
	Neutral int `json:"neutral"`
}

// PaceStint is the pace on one set of tyres. Mean is nil without clean laps.
type PaceStint struct {
	Compound  string   `json:"compound"`
	StartLap  int      `json:"startLap"`
	EndLap    int      `json:"endLap"`
	CleanLaps int      `json:"cleanLaps"`
	Mean      *float64 `json:"mean"`
}

// LapDelta is the difference on a lap that was clean for both drivers.
type LapDelta struct {
	Lap   int     `json:"lap"`
	Delta float64 `json:"delta"`
}

// FindDriver finds a driver by code, last name or number.
func FindDriver(drivers []f1api.Driver, query string) (f1api.Driver, error) {
	q := f1api.Normalize(query)
	var known []string
	for _, d := range drivers {
		if q == f1api.Normalize(d.NameAcronym) || q == f1api.Normalize(d.LastName) || q == strconv.Itoa(d.DriverNumber) {
			return d, nil
		}
		known = append(known, d.NameAcronym)
	}
	return f1api.Driver{}, clierr.New(
		fmt.Sprintf("「%s」という選手はこのレースに出走していません", query),
		"出走した選手: "+strings.Join(known, " "))
}

// BuildPace compares the clean laps of a and b.
func BuildPace(a, b f1api.Driver, laps []f1api.Lap, pits []f1api.Pit, stints []f1api.Stint, messages []f1api.RaceControlMessage) (Pace, error) {
	if a.DriverNumber == b.DriverNumber {
		return Pace{}, clierr.Usage("同じ選手同士は比較できません", "別の選手を2人指定してください")
	}
	neutral := untilGreen(NeutralPeriods(messages), laps)
	starts := startProcedures(neutral, messages, laps)
	p := Pace{
		A:      driverPace(a, laps, pits, stints, neutral, starts),
		B:      driverPace(b, laps, pits, stints, neutral, starts),
		Deltas: []LapDelta{},
	}
	for _, d := range []DriverPace{p.A, p.B} {
		if len(d.CleanLaps) == 0 {
			return Pace{}, clierr.New(d.Code+" には比較できる周がありません", "1周目、ピット前後、SC・VSC・赤旗の周は比較に使いません")
		}
	}

	bLaps := map[int]float64{}
	for _, l := range p.B.CleanLaps {
		bLaps[l.Lap] = l.Seconds
	}
	var deltas []float64
	for _, l := range p.A.CleanLaps {
		if seconds, ok := bLaps[l.Lap]; ok {
			deltas = append(deltas, l.Seconds-seconds)
			p.Deltas = append(p.Deltas, LapDelta{Lap: l.Lap, Delta: l.Seconds - seconds})
		}
	}
	p.CommonLaps = len(deltas)
	if len(deltas) > 0 {
		m := mean(deltas)
		p.MeanDelta = &m
	}
	return p, nil
}

func driverPace(d f1api.Driver, laps []f1api.Lap, pits []f1api.Pit, stints []f1api.Stint, neutral []NeutralPeriod, starts []startProcedure) DriverPace {
	p := DriverPace{Code: d.NameAcronym, Colour: colour(d), CleanLaps: []CleanLap{}, Stints: []PaceStint{}}
	pitLaps := map[int]bool{}
	for _, pit := range pits {
		if pit.DriverNumber == d.DriverNumber {
			pitLaps[pit.LapNumber] = true
		}
	}
	var own []f1api.Lap
	lastLap := 0
	for _, l := range laps {
		if l.DriverNumber != d.DriverNumber {
			continue
		}
		own = append(own, l)
		lastLap = max(lastLap, l.LapNumber)
		if l.IsPitOutLap {
			// Pit data is missing for some races, so also infer the lap in.
			pitLaps[l.LapNumber-1] = true
		}
	}
	starting := startLaps(own, starts)
	for _, l := range own {
		switch {
		case l.LapNumber == 1:
			p.Excluded.Lap1++
		case l.LapDuration == nil:
			p.Excluded.NoTime++
		case l.IsPitOutLap || pitLaps[l.LapNumber]:
			p.Excluded.Pit++
		case starting[l.LapNumber] || isNeutral(l, neutral):
			p.Excluded.Neutral++
		default:
			p.CleanLaps = append(p.CleanLaps, CleanLap{Lap: l.LapNumber, Seconds: *l.LapDuration})
		}
	}

	if len(p.CleanLaps) > 0 {
		times := lapTimes(p.CleanLaps, 1, lastLap)
		p.Mean, p.Median, p.Best = mean(times), median(times), slices.Min(times)
	}
	for _, s := range driverStints(stints, d.DriverNumber, lastLap) {
		times := lapTimes(p.CleanLaps, s.StartLap, s.EndLap)
		stint := PaceStint{Compound: s.Compound, StartLap: s.StartLap, EndLap: s.EndLap, CleanLaps: len(times)}
		if len(times) > 0 {
			m := mean(times)
			stint.Mean = &m
		}
		p.Stints = append(p.Stints, stint)
	}
	return p
}

// vscDelay is how long after "VSC ENDING" cars may still have to go slowly. In
// 2026, laps that began up to 15 seconds after it lost 1 to 4 seconds, and
// later ones none.
const vscDelay = 15 * time.Second

// untilGreen extends each period to when cars are racing again. A virtual
// safety car ends shortly after its message. A safety car ends when the leader
// completes the lap of its message, which cars further back may not even have
// started.
func untilGreen(periods []NeutralPeriod, laps []f1api.Lap) []NeutralPeriod {
	periods = slices.Clone(periods)
	for i, p := range periods {
		switch p.Kind {
		case VirtualSafetyCar:
			periods[i].EndDate = p.EndDate.Add(vscDelay)
		case SafetyCar:
			periods[i].EndDate = leaderCompletes(p.EndLap, p.EndDate, laps)
		}
	}
	return periods
}

// leaderCompletes returns when the leader completes a lap, which is when the
// first car starts the next one. It returns after if that is not known, or
// earlier.
func leaderCompletes(lap int, after time.Time, laps []f1api.Lap) time.Time {
	var first *time.Time
	for _, l := range laps {
		if l.LapNumber == lap+1 && l.DateStart != nil && (first == nil || l.DateStart.Before(*first)) {
			first = l.DateStart
		}
	}
	if first == nil || first.Before(after) {
		return after
	}
	return *first
}

// startProcedure is the time in which the cars form up on the grid: from race
// control's message until the leader completes that lap.
type startProcedure struct{ from, to time.Time }

// startProcedures finds the restarts after red flags, and the start of a wet
// race that begins with formation laps that count as race laps.
func startProcedures(periods []NeutralPeriod, messages []f1api.RaceControlMessage, laps []f1api.Lap) []startProcedure {
	var starts []startProcedure
	add := func(lap int, date time.Time) {
		starts = append(starts, startProcedure{date, leaderCompletes(lap, date, laps)})
	}
	for _, p := range periods {
		if p.Kind == RedFlag {
			add(p.EndLap, p.EndDate)
		}
	}
	for _, m := range messages {
		for _, prefix := range []string{"STANDING START", "ROLLING START", "EXTRA FORMATION LAP"} {
			if m.LapNumber != nil && strings.HasPrefix(m.Message, prefix) {
				add(*m.LapNumber, m.Date)
			}
		}
	}
	return starts
}

// startLaps returns the laps during the start procedures, and the one after
// each. That lap includes the start itself, so it is as slow as the first lap
// of the race.
func startLaps(laps []f1api.Lap, starts []startProcedure) map[int]bool {
	starting := map[int]bool{}
	for _, s := range starts {
		next := 0
		for _, l := range laps {
			switch {
			case l.DateStart == nil:
			case !l.DateStart.Before(s.to):
				if next == 0 || l.LapNumber < next {
					next = l.LapNumber
				}
			case l.LapDuration != nil && lapEnd(l).After(s.from):
				starting[l.LapNumber] = true
			}
		}
		starting[next] = true
	}
	return starting
}

// lapEnd returns the end of a lap whose start and duration are known.
func lapEnd(l f1api.Lap) time.Time {
	return l.DateStart.Add(time.Duration(*l.LapDuration * float64(time.Second)))
}

// isNeutral reports whether the lap overlaps a neutral period. It compares
// times, since a lapped driver is on a lower lap than the leader.
func isNeutral(l f1api.Lap, periods []NeutralPeriod) bool {
	return slices.ContainsFunc(periods, func(p NeutralPeriod) bool {
		if l.DateStart == nil {
			return p.StartLap <= l.LapNumber && l.LapNumber <= p.EndLap
		}
		return l.DateStart.Before(p.EndDate) && lapEnd(l).After(p.StartDate)
	})
}

func lapTimes(laps []CleanLap, first, last int) []float64 {
	var times []float64
	for _, l := range laps {
		if first <= l.Lap && l.Lap <= last {
			times = append(times, l.Seconds)
		}
	}
	return times
}

func mean(values []float64) float64 {
	sum := 0.0
	for _, v := range values {
		sum += v
	}
	return sum / float64(len(values))
}

func median(values []float64) float64 {
	sorted := slices.Sorted(slices.Values(values))
	middle := len(sorted) / 2
	if len(sorted)%2 == 1 {
		return sorted[middle]
	}
	return (sorted[middle-1] + sorted[middle]) / 2
}
