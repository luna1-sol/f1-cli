package analysis

import (
	"encoding/json"
	"reflect"
	"testing"

	"f1-cli/internal/f1api"
)

func abuDhabi(t *testing.T) Strategy {
	return BuildStrategy(
		load[f1api.Driver](t, "abudhabi-drivers"),
		load[f1api.Stint](t, "abudhabi-stints"),
		load[f1api.SessionResult](t, "abudhabi-session_result"),
		load[f1api.RaceControlMessage](t, "abudhabi-race_control"))
}

func TestBuildStrategy(t *testing.T) {
	s := abuDhabi(t)
	if s.TotalLaps != 58 || len(s.Rows) != 22 || summary(s.Neutral) != "VSC 2-2, VSC 38-39" {
		t.Errorf("%d laps, %d rows, neutral %s", s.TotalLaps, len(s.Rows), summary(s.Neutral))
	}
	ver := s.Rows[0]
	want := []StrategyStint{{"SOFT", 1, 14, 3}, {"MEDIUM", 15, 34, 0}, {"SOFT", 35, 58, 0}}
	if ver.Code != "VER" || *ver.Position != 1 || ver.Status != "finished" || ver.Colour != "4781D7" || !reflect.DeepEqual(ver.Stints, want) {
		t.Errorf("winner = %+v", ver)
	}
	for _, r := range s.Rows[19:] {
		if r.Status != "DNF" || r.Position != nil {
			t.Errorf("%s = %s", r.Code, r.Status)
		}
	}
	if lin := s.Rows[21]; lin.Code != "LIN" || lin.Laps != 0 || lin.Stints == nil || len(lin.Stints) != 0 {
		t.Errorf("last row = %+v, want LIN without stints", lin)
	}
	for _, r := range s.Rows {
		if n := len(r.Stints); n > 0 && r.Stints[n-1].EndLap > r.Laps {
			t.Errorf("%s: stint ends on lap %d of %d", r.Code, r.Stints[n-1].EndLap, r.Laps)
		}
	}
}

func TestBuildStrategyDropsBrokenStints(t *testing.T) {
	stints := load[f1api.Stint](t, "stints-7787")
	if len(stints) != 85 {
		t.Fatalf("%d stints in the recording, want 85", len(stints))
	}
	seen := map[int]bool{}
	var results []f1api.SessionResult
	for _, s := range stints {
		if !seen[s.DriverNumber] {
			seen[s.DriverNumber] = true
			results = append(results, f1api.SessionResult{DriverNumber: s.DriverNumber, NumberOfLaps: new(58)})
		}
	}
	kept := 0
	for _, r := range BuildStrategy(nil, stints, results, nil).Rows {
		kept += len(r.Stints)
		for _, s := range r.Stints {
			if s.EndLap < s.StartLap {
				t.Errorf("%s: stint %d-%d", r.Code, s.StartLap, s.EndLap)
			}
		}
	}
	if kept != 77 {
		t.Errorf("%d stints, want 77", kept)
	}
}

func TestBuildStrategyIncompleteData(t *testing.T) {
	s := BuildStrategy(nil,
		[]f1api.Stint{{DriverNumber: 7, LapStart: 1, LapEnd: 5}},
		[]f1api.SessionResult{{DriverNumber: 7, NumberOfLaps: new(5), DSQ: true, DNF: true}, {DriverNumber: 8, DNS: true}}, nil)
	if r := s.Rows[0]; r.Code != "7" || r.Status != "DSQ" || r.Stints[0].Compound != "UNKNOWN" {
		t.Errorf("row = %+v", r)
	}
	if r := s.Rows[1]; r.Status != "DNS" {
		t.Errorf("row = %+v", r)
	}
}

// OpenF1 does not mark every disqualified driver, and drivers can finish too
// many laps behind to be classified.
func TestBuildStrategyUnclassified(t *testing.T) {
	s := BuildStrategy(nil, nil, []f1api.SessionResult{
		{DriverNumber: 1, NumberOfLaps: new(56), Position: new(1)}, {DriverNumber: 44, NumberOfLaps: new(56)}}, nil)
	if first, second := s.Rows[0].Status, s.Rows[1].Status; first != "finished" || second != "NC" {
		t.Errorf("status = %q and %q, want finished and NC", first, second)
	}
}

// The API leaves out the number of laps of disqualified drivers.
func TestBuildStrategyDisqualifiedWithoutLaps(t *testing.T) {
	var results []f1api.SessionResult
	if err := json.Unmarshal([]byte(`[
		{"driver_number": 1, "number_of_laps": 56, "position": 1},
		{"driver_number": 16, "number_of_laps": null, "dsq": true},
		{"driver_number": 20, "number_of_laps": null, "dns": true}]`), &results); err != nil {
		t.Fatal(err)
	}
	medium, hard := "MEDIUM", "HARD"
	s := BuildStrategy(nil, []f1api.Stint{
		{DriverNumber: 16, LapStart: 1, LapEnd: 15, Compound: &medium},
		{DriverNumber: 16, LapStart: 16, LapEnd: 56, Compound: &hard},
	}, results, nil)
	want := []StrategyStint{{"MEDIUM", 1, 15, 0}, {"HARD", 16, 56, 0}}
	if r := s.Rows[1]; r.Status != "DSQ" || r.Laps != 56 || !reflect.DeepEqual(r.Stints, want) {
		t.Errorf("disqualified driver = %+v", r)
	}
	if r := s.Rows[2]; r.Laps != 0 || len(r.Stints) != 0 {
		t.Errorf("driver who did not start = %+v", r)
	}
}
