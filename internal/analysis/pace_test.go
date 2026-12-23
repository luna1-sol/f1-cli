package analysis

import (
	"errors"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"f1-cli/internal/clierr"
	"f1-cli/internal/f1api"
)

func comparePace(t *testing.T, a, b string) (Pace, error) {
	t.Helper()
	drivers := load[f1api.Driver](t, "abudhabi-drivers")
	da, err := FindDriver(drivers, a)
	if err != nil {
		t.Fatal(err)
	}
	db, err := FindDriver(drivers, b)
	if err != nil {
		t.Fatal(err)
	}
	return BuildPace(da, db,
		load[f1api.Lap](t, "abudhabi-laps"),
		load[f1api.Stint](t, "abudhabi-stints"),
		load[f1api.RaceControlMessage](t, "abudhabi-race_control"))
}

func near(got, want float64) bool { return math.Abs(got-want) <= 0.001 }

func TestBuildPace(t *testing.T) {
	p, err := comparePace(t, "VER", "PIA")
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		got                DriverPace
		code               string
		laps               int
		mean, median, best float64
		excluded           Excluded
	}{
		{p.A, "VER", 50, 89.088, 89.204, 87.335, Excluded{Lap1: 1, Pit: 4, Neutral: 3}},
		{p.B, "PIA", 52, 89.443, 89.728, 88.070, Excluded{Lap1: 1, Pit: 2, Neutral: 3}},
	} {
		g := tt.got
		if g.Code != tt.code || len(g.CleanLaps) != tt.laps || g.Excluded != tt.excluded {
			t.Errorf("%s: %d clean laps, excluded %+v", g.Code, len(g.CleanLaps), g.Excluded)
		}
		if !near(g.Mean, tt.mean) || !near(g.Median, tt.median) || !near(g.Best, tt.best) {
			t.Errorf("%s: mean %.3f, median %.3f, best %.3f", g.Code, g.Mean, g.Median, g.Best)
		}
	}
	if p.CommonLaps != 50 || len(p.Deltas) != 50 || !near(*p.MeanDelta, -0.327) {
		t.Errorf("%d common laps, mean delta %.3f", p.CommonLaps, *p.MeanDelta)
	}
	if len(p.A.Stints) != 3 || len(p.B.Stints) != 2 {
		t.Fatalf("stints: %d and %d", len(p.A.Stints), len(p.B.Stints))
	}
	clean := 0
	for _, s := range p.A.Stints {
		clean += s.CleanLaps
	}
	if first := p.A.Stints[0]; clean != 50 || first.Compound != "SOFT" || first.StartLap != 1 || first.EndLap != 14 || first.CleanLaps != 11 {
		t.Errorf("%d clean laps in stints, first %+v", clean, p.A.Stints[0])
	}
}

func TestBuildPaceWithoutLaps(t *testing.T) {
	_, err := comparePace(t, "VER", "LIN")
	var ce *clierr.Error
	if !errors.As(err, &ce) || !strings.Contains(ce.Message, "比較できる周がありません") || !strings.Contains(ce.Message, "LIN") {
		t.Errorf("error = %v", err)
	}
}

func TestBuildPaceSameDriver(t *testing.T) {
	_, err := comparePace(t, "VER", "3")
	var ce *clierr.Error
	if !errors.As(err, &ce) || ce.ExitCode != 2 {
		t.Errorf("error = %v", err)
	}
}

// Laps are matched with safety cars by time, because a lapped driver is on a
// lower lap number than the leader, whose laps race control counts.
func TestBuildPaceMatchesSafetyCarByTime(t *testing.T) {
	start := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	seconds := 60.0
	var laps []f1api.Lap
	for driver, offset := range map[int]int{1: 0, 2: 1} { // driver 2 is one lap behind
		for n := 1; n <= 9; n++ {
			at := start.Add(time.Duration(n+offset) * time.Minute)
			laps = append(laps, f1api.Lap{DriverNumber: driver, LapNumber: n, DateStart: &at, LapDuration: &seconds})
		}
	}
	// The safety car is out while the leader is on lap 6 and driver 2 on lap 5.
	deployed, ending := message(6, 6, "SafetyCar", "", "SAFETY CAR DEPLOYED"), message(6, 6, "SafetyCar", "", "SAFETY CAR IN THIS LAP")
	deployed.Date, ending.Date = deployed.Date.Add(10*time.Second), ending.Date.Add(50*time.Second)

	p, err := BuildPace(f1api.Driver{DriverNumber: 1, NameAcronym: "ONE"}, f1api.Driver{DriverNumber: 2, NameAcronym: "TWO"},
		laps, nil, []f1api.RaceControlMessage{deployed, ending})
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		pace    DriverPace
		missing int
	}{{p.A, 6}, {p.B, 5}} {
		if tt.pace.Excluded.Neutral != 1 {
			t.Errorf("%s: %d neutral laps, want 1", tt.pace.Code, tt.pace.Excluded.Neutral)
		}
		for _, l := range tt.pace.CleanLaps {
			if l.Lap == tt.missing {
				t.Errorf("%s: lap %d counted as clean", tt.pace.Code, l.Lap)
			}
		}
	}
}

func TestFindDriver(t *testing.T) {
	drivers := load[f1api.Driver](t, "abudhabi-drivers")
	for query, want := range map[string]int{"VER": 3, "ver": 3, "verstappen": 3, "3": 3, "Pérez": 11, "hulkenberg": 27} {
		if d, err := FindDriver(drivers, query); err != nil || d.DriverNumber != want {
			t.Errorf("FindDriver(%q) = %d, %v; want %d", query, d.DriverNumber, err, want)
		}
	}
	_, err := FindDriver(drivers, "XXX")
	var ce *clierr.Error
	if !errors.As(err, &ce) || !strings.Contains(ce.Hint, "VER") || !strings.Contains(ce.Hint, "LIN") {
		t.Errorf("error = %v", err)
	}
}

// minuteLaps returns laps of one minute each, starting at 12:00.
func minuteLaps(driver, count int) []f1api.Lap {
	seconds := 60.0
	var laps []f1api.Lap
	for n := 1; n <= count; n++ {
		start := time.Date(2026, 1, 1, 12, n-1, 0, 0, time.UTC)
		laps = append(laps, f1api.Lap{DriverNumber: driver, LapNumber: n, DateStart: &start, LapDuration: &seconds})
	}
	return laps
}

func cleanLapNumbers(p DriverPace) (numbers []int) {
	for _, l := range p.CleanLaps {
		numbers = append(numbers, l.Lap)
	}
	return numbers
}

// The lap after the last message about a restart still includes the grid.
func TestBuildPaceExcludesRestartLap(t *testing.T) {
	red := message(3, 4, "Flag", "RED", "RED FLAG")
	restart := message(4, 5, "Other", "", "STANDING START PROCEDURE")
	red.Date, restart.Date = red.Date.Add(30*time.Second), restart.Date.Add(30*time.Second)
	p, err := BuildPace(f1api.Driver{DriverNumber: 1}, f1api.Driver{DriverNumber: 2},
		append(minuteLaps(1, 8), minuteLaps(2, 8)...), nil, []f1api.RaceControlMessage{red, restart})
	if err != nil {
		t.Fatal(err)
	}
	if got := cleanLapNumbers(p.A); !slices.Equal(got, []int{2, 3, 7, 8}) || p.A.Excluded.Neutral != 3 {
		t.Errorf("clean laps %v, %d neutral; want laps 4 to 6 left out", got, p.A.Excluded.Neutral)
	}
}

// The lap out of the pits also shows the lap in, should its sectors be missing.
func TestBuildPaceWithoutSectorData(t *testing.T) {
	laps := append(minuteLaps(1, 8), minuteLaps(2, 8)...)
	laps[4].IsPitOutLap = true // driver 1, lap 5
	p, err := BuildPace(f1api.Driver{DriverNumber: 1}, f1api.Driver{DriverNumber: 2}, laps, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := cleanLapNumbers(p.A); !slices.Equal(got, []int{2, 3, 6, 7, 8}) || p.A.Excluded.Pit != 2 {
		t.Errorf("clean laps %v, %d in the pits; want laps 4 and 5 left out", got, p.A.Excluded.Pit)
	}
	if got := len(p.B.CleanLaps); got != 7 {
		t.Errorf("driver 2 has %d clean laps, want 7", got)
	}
}

// "In this lap" is about the lap of the leader. Cars that start the same lap
// after the message still follow the safety car.
func TestBuildPaceExcludesLastSafetyCarLap(t *testing.T) {
	leader, follower := minuteLaps(1, 8), minuteLaps(2, 8)
	for i := range follower {
		start := follower[i].DateStart.Add(30 * time.Second)
		follower[i].DateStart = &start
	}
	deployed := message(3, 4, "SafetyCar", "", "SAFETY CAR DEPLOYED")
	in := message(5, 6, "SafetyCar", "", "SAFETY CAR IN THIS LAP")
	deployed.Date, in.Date = deployed.Date.Add(10*time.Second), in.Date.Add(20*time.Second)
	p, err := BuildPace(f1api.Driver{DriverNumber: 1}, f1api.Driver{DriverNumber: 2},
		append(leader, follower...), nil, []f1api.RaceControlMessage{deployed, in})
	if err != nil {
		t.Fatal(err)
	}
	if got := cleanLapNumbers(p.A); !slices.Equal(got, []int{2, 3, 7, 8}) {
		t.Errorf("clean laps of the leader = %v", got)
	}
	// Lap 6 of the follower starts 10 seconds after the message.
	if got := cleanLapNumbers(p.B); !slices.Equal(got, []int{2, 7, 8}) {
		t.Errorf("clean laps of the follower = %v", got)
	}
}

// The restart of the Dutch Grand Prix of 2026 took an extra formation lap.
func TestBuildPaceDutchGrandPrix2026(t *testing.T) {
	p, err := BuildPace(f1api.Driver{DriverNumber: 12, NameAcronym: "ANT"}, f1api.Driver{DriverNumber: 10, NameAcronym: "GAS"},
		load[f1api.Lap](t, "laps-11353"), nil, load[f1api.RaceControlMessage](t, "rc-11353"))
	if err != nil {
		t.Fatal(err)
	}
	if first := p.A.CleanLaps[0]; first.Lap != 6 {
		t.Errorf("first clean lap = %+v, want lap 6", first)
	}
	if len(p.A.CleanLaps) != 59 || len(p.B.CleanLaps) != 57 || !near(p.A.Mean, 76.186) || !near(p.B.Mean, 78.172) {
		t.Errorf("ANT %d laps, mean %.3f; GAS %d laps, mean %.3f", len(p.A.CleanLaps), p.A.Mean, len(p.B.CleanLaps), p.B.Mean)
	}
	if p.CommonLaps != 51 || !near(*p.MeanDelta, -2.051) {
		t.Errorf("%d common laps, mean delta %.3f", p.CommonLaps, *p.MeanDelta)
	}
}

// STR drove into the pits to retire at the end of lap 45, ten seconds slower
// than before.
func TestBuildPaceDriverWhoRetired(t *testing.T) {
	p, err := BuildPace(f1api.Driver{DriverNumber: 18, NameAcronym: "STR"}, f1api.Driver{DriverNumber: 10, NameAcronym: "GAS"},
		load[f1api.Lap](t, "laps-11353"), nil, load[f1api.RaceControlMessage](t, "rc-11353"))
	if err != nil {
		t.Fatal(err)
	}
	if last := p.A.CleanLaps[len(p.A.CleanLaps)-1]; last.Lap != 44 {
		t.Errorf("last clean lap = %+v, want lap 44", last)
	}
}

func cleanLapsWith(t *testing.T, messages ...f1api.RaceControlMessage) []int {
	t.Helper()
	p, err := BuildPace(f1api.Driver{DriverNumber: 1}, f1api.Driver{DriverNumber: 2},
		append(minuteLaps(1, 8), minuteLaps(2, 8)...), nil, messages)
	if err != nil {
		t.Fatal(err)
	}
	return cleanLapNumbers(p.A)
}

func seconds(m f1api.RaceControlMessage, s int) f1api.RaceControlMessage {
	m.Date = m.Date.Add(time.Duration(s) * time.Second)
	return m
}

// Racing resumes several seconds after the message.
func TestBuildPaceExcludesLapStartedAsVSCEnds(t *testing.T) {
	deployed := seconds(message(2, 3, "SafetyCar", "", "VSC DEPLOYED"), 10)
	for second, want := range map[int][]int{
		50: {2, 5, 6, 7, 8}, // lap 4 starts 10 seconds after the message
		40: {2, 4, 5, 6, 7, 8},
	} {
		ending := seconds(message(2, 3, "SafetyCar", "", "VSC ENDING"), second)
		if got := cleanLapsWith(t, deployed, ending); !slices.Equal(got, want) {
			t.Errorf("ending %d seconds into lap 3: clean laps %v, want %v", second, got, want)
		}
	}
}

// A wet race can begin behind the safety car, with laps that count as race laps.
func TestBuildPaceExcludesFormationLaps(t *testing.T) {
	start := seconds(message(2, 3, "Other", "", "STANDING START"), 30)
	if got := cleanLapsWith(t, start); !slices.Equal(got, []int{5, 6, 7, 8}) {
		t.Errorf("clean laps = %v, want laps 2 to 4 left out", got)
	}
	noted := seconds(message(5, 6, "Other", "", "INCIDENT INVOLVING CAR 4 (NOR) NOTED - STANDING START PROCEDURE"), 30)
	if got := cleanLapsWith(t, noted); len(got) != 7 {
		t.Errorf("clean laps = %v, want all but the first", got)
	}
}

// An extra formation lap before the race says nothing about its laps.
func TestBuildPaceIgnoresMessagesBeforeTheRace(t *testing.T) {
	extra := seconds(message(0, 1, "Other", "", "EXTRA FORMATION LAP"), -300)
	if got := cleanLapsWith(t, extra); !slices.Equal(got, []int{2, 3, 4, 5, 6, 7, 8}) {
		t.Errorf("clean laps = %v, want all but the first", got)
	}
}

func TestBuildPaceExcludesLapsBehindSafetyCarAfterRedFlag(t *testing.T) {
	got := cleanLapsWith(t,
		seconds(message(2, 3, "Flag", "RED", "RED FLAG"), 30),
		seconds(message(2, 3, "Other", "", "RACE WILL RESUME AT 12:03"), 50),
		seconds(message(4, 5, "Other", "", "CAR 4 (NOR) TIME 1:30.000 DELETED - TRACK LIMITS"), 30),
		seconds(message(5, 6, "Other", "", "ROLLING START"), 30))
	if !slices.Equal(got, []int{2, 8}) {
		t.Errorf("clean laps = %v, want laps 3 to 7 left out", got)
	}
}

// A driver who retires in the pits has no lap out of them.
func TestBuildPaceExcludesLapIntoPitsToRetire(t *testing.T) {
	laps := append(minuteLaps(1, 5), minuteLaps(2, 8)...)
	laps[4].SegmentsSector3 = []int{2048, 2064}
	p, err := BuildPace(f1api.Driver{DriverNumber: 1}, f1api.Driver{DriverNumber: 2}, laps, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := cleanLapNumbers(p.A); !slices.Equal(got, []int{2, 3, 4}) || p.A.Excluded.Pit != 1 {
		t.Errorf("clean laps %v, %d in the pits; want lap 5 left out", got, p.A.Excluded.Pit)
	}
}

// OpenF1 lacks laps of some races, and may have a row for a lap that was never
// completed.
func TestBuildPaceCountsLapsWithoutTime(t *testing.T) {
	laps := append(slices.Delete(minuteLaps(1, 8), 1, 4), minuteLaps(2, 8)...) // no laps 2 to 4
	laps[2].LapDuration = nil                                                  // lap 6
	laps = append(laps, f1api.Lap{DriverNumber: 1, LapNumber: 9})
	p, err := BuildPace(f1api.Driver{DriverNumber: 1}, f1api.Driver{DriverNumber: 2}, laps, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := cleanLapNumbers(p.A); !slices.Equal(got, []int{5, 7, 8}) || p.A.Excluded != (Excluded{Lap1: 1, NoTime: 4}) {
		t.Errorf("clean laps %v, excluded %+v; want laps 2, 3, 4 and 6 without a time", got, p.A.Excluded)
	}
}
