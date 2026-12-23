package render

import (
	"encoding/json"
	"strings"
	"testing"

	"f1-cli/internal/analysis"
	"f1-cli/internal/f1api"
	"f1-cli/internal/testapi"
)

var abuDhabi = f1api.Race{Season: 2026, Round: 23, Name: "Abu Dhabi Grand Prix"}

func load[T any](t *testing.T, name string) []T {
	t.Helper()
	var rows []T
	if err := json.Unmarshal(testapi.Load(t, name), &rows); err != nil {
		t.Fatal(err)
	}
	return rows
}

func strategy(t *testing.T) analysis.Strategy {
	return analysis.BuildStrategy(
		load[f1api.Driver](t, "abudhabi-drivers"),
		load[f1api.Stint](t, "abudhabi-stints"),
		load[f1api.SessionResult](t, "abudhabi-session_result"),
		load[f1api.RaceControlMessage](t, "abudhabi-race_control"))
}

func pace(t *testing.T) analysis.Pace {
	t.Helper()
	p, err := analysis.BuildPace(
		f1api.Driver{DriverNumber: 3, NameAcronym: "VER"}, f1api.Driver{DriverNumber: 81, NameAcronym: "PIA"},
		load[f1api.Lap](t, "abudhabi-laps"),
		load[f1api.Stint](t, "abudhabi-stints"),
		load[f1api.RaceControlMessage](t, "abudhabi-race_control"))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func row(t *testing.T, out, part string) string {
	t.Helper()
	for line := range strings.Lines(out) {
		if strings.Contains(line, part) {
			return strings.TrimSuffix(line, "\n")
		}
	}
	t.Fatalf("no line with %q in\n%s", part, out)
	return ""
}

func wantParts(t *testing.T, out string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(out, p) {
			t.Errorf("lacks %q:\n%s", p, out)
		}
	}
}

func TestStrategy(t *testing.T) {
	out := Strategy(abuDhabi, strategy(t), Style{Width: 67}) // one column per lap
	want := "  1 VER  S14" + strings.Repeat(".", 11) + "M20" + strings.Repeat("-", 17) + "S24" + strings.Repeat(".", 21)
	if got := row(t, out, "VER"); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if got, want := row(t, out, "SC等"), "SC等      ^"+strings.Repeat(" ", 35)+"^^"; got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	wantParts(t, out, "Abu Dhabi Grand Prix 2026", "58周", "VSC: 2周目、38-39周目", "S=ソフト", "DNF LIN  0周")
	if strings.Contains(out, "W=ウェット") {
		t.Error("explains a tyre that nobody used")
	}
}

func TestStrategyWidths(t *testing.T) {
	for _, color := range []bool{false, true} {
		for _, width := range []int{12, 40, 80, 200} {
			out := Strategy(abuDhabi, strategy(t), Style{Width: width, Color: color})
			for line := range strings.Lines(out) {
				if w := Width(strings.TrimSuffix(line, "\n")); w > width {
					t.Errorf("%d columns in a terminal of %d: %q", w, width, line)
				}
			}
			for _, code := range []string{"VER", "PIA", "ANT"} {
				if w := Width(row(t, out, code)); w != width {
					t.Errorf("width %d: bar of %s ends at %d", width, code, w)
				}
			}
		}
	}
}

func TestStrategyColor(t *testing.T) {
	out := Strategy(abuDhabi, strategy(t), Style{Width: 80, Color: true})
	line := row(t, out, "VER")
	if !strings.Contains(line, "\x1b[48;5;") || strings.Contains(line, "...") {
		t.Errorf("bar is not drawn with background colours: %q", line)
	}
	if plain := Strategy(abuDhabi, strategy(t), Style{Width: 80}); strings.Contains(plain, "\x1b") {
		t.Error("escape sequence without colour")
	}
}

// Every stint stays visible, however short it is.
func TestStrategyShortStints(t *testing.T) {
	first := 1
	s := analysis.Strategy{TotalLaps: 60, Rows: []analysis.StrategyRow{{
		Code: "AAA", Position: &first, Status: analysis.Finished, Laps: 60,
		Stints: []analysis.StrategyStint{
			{Compound: "MEDIUM", StartLap: 1, EndLap: 57},
			{Compound: "WET", StartLap: 58, EndLap: 58},
			{Compound: "INTERMEDIATE", StartLap: 59, EndLap: 59},
			{Compound: "SOFT", StartLap: 60, EndLap: 60},
		},
	}}}
	if got := row(t, Strategy(abuDhabi, s, Style{Width: 29}), "AAA"); !strings.HasSuffix(got, "-WIS") || Width(got) != 29 {
		t.Errorf("line = %q", got)
	}
}

func TestStrategyRetiredAndUnknown(t *testing.T) {
	first := 1
	s := analysis.Strategy{TotalLaps: 50, Rows: []analysis.StrategyRow{
		{Code: "AAA", Position: &first, Status: analysis.Finished, Laps: 50, Stints: []analysis.StrategyStint{{Compound: "UNKNOWN", StartLap: 1, EndLap: 50}}},
		{Code: "BBB", Status: analysis.DidNotFinish, Laps: 25, Stints: []analysis.StrategyStint{{Compound: "HARD", StartLap: 1, EndLap: 25}}},
	}}
	out := Strategy(abuDhabi, s, Style{Width: 59})
	if got, want := row(t, out, "BBB"), "DNF BBB  H25"+strings.Repeat("=", 22)+" 25周"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	wantParts(t, out, "?50", "?=不明")
	if strings.Contains(out, "SC等") {
		t.Error("shows an empty safety car row")
	}
}

func TestPace(t *testing.T) {
	out := Pace(abuDhabi, pace(t), Style{Width: 80})
	wantParts(t, out,
		"Abu Dhabi Grand Prix 2026", "1:29.088", "1:29.443", "1:29.205", "1:28.070",
		"(50周)", "VER が平均 0.327 秒/周 速い", "除外した周: VER 8、PIA 6", "ソフト", "35-58")
	if strings.Contains(out, "\x1b") {
		t.Error("escape sequence without colour")
	}
}

// The bar of each lap grows from the middle towards the faster driver.
func TestPaceChart(t *testing.T) {
	mean := 0.1
	p := analysis.Pace{
		A: analysis.DriverPace{Code: "AAA"}, B: analysis.DriverPace{Code: "BBB"},
		CommonLaps: 2, MeanDelta: &mean,
		Deltas: []analysis.LapDelta{{Lap: 7, Delta: -1}, {Lap: 8, Delta: 1.2}},
	}
	out := Pace(abuDhabi, p, Style{Width: 34})
	if got := row(t, out, "-1.000"); !strings.Contains(got, "#|") || strings.Contains(got, "|#") {
		t.Errorf("got %q", got)
	}
	if got := row(t, out, "+1.200"); !strings.Contains(got, "|#") || strings.Contains(got, "#|") {
		t.Errorf("got %q", got)
	}
	wantParts(t, out, "BBB が平均 0.100 秒/周 速い")
}

// Laps that the API lacks are not the same as laps left out of the comparison.
func TestPaceShowsMissingLaps(t *testing.T) {
	p := analysis.Pace{
		A: analysis.DriverPace{Code: "AAA", Excluded: analysis.Excluded{Lap1: 1, NoTime: 24, Pit: 2, Neutral: 4}},
		B: analysis.DriverPace{Code: "BBB", Excluded: analysis.Excluded{Lap1: 1, Neutral: 4}},
	}
	out := Pace(abuDhabi, p, Style{Width: 80})
	wantParts(t, out, "除外した周: AAA 7、BBB 5(1周目、ピット、SC・VSC・赤旗)\n", "OpenF1に記録のない周: AAA 24、BBB 0\n")
	if out := Pace(abuDhabi, pace(t), Style{Width: 80}); strings.Contains(out, "記録のない周") {
		t.Errorf("mentions missing laps although there are none:\n%s", out)
	}
}

func TestPaceWithoutCommonLaps(t *testing.T) {
	out := Pace(abuDhabi, analysis.Pace{A: analysis.DriverPace{Code: "AAA"}, B: analysis.DriverPace{Code: "BBB"}}, Style{Width: 80})
	wantParts(t, out, "同じ周での比較: できません")
	if strings.Contains(out, "|") || strings.Contains(out, "NaN") {
		t.Errorf("chart without data:\n%s", out)
	}
}

func TestPaceWidths(t *testing.T) {
	for _, width := range []int{12, 40, 80, 200} {
		out := Pace(abuDhabi, pace(t), Style{Width: width, Color: true})
		for line := range strings.Lines(out) {
			if w := Width(strings.TrimSuffix(line, "\n")); w > width {
				t.Errorf("%d columns in a terminal of %d: %q", w, width, line)
			}
		}
		if width >= 40 {
			wantParts(t, out, "VER が平均 0.327 秒/周 速い", "除外した周: VER 8、PIA 6")
		}
	}
}

func TestPaceChartWithLargeGap(t *testing.T) {
	mean := -50.0
	p := analysis.Pace{
		A: analysis.DriverPace{Code: "AAA", Colour: "4781D7"}, B: analysis.DriverPace{Code: "BBB", Colour: "FF8000"},
		CommonLaps: 2, MeanDelta: &mean,
		Deltas: []analysis.LapDelta{{Lap: 7, Delta: -100.123}, {Lap: 8, Delta: 0.5}},
	}
	for _, color := range []bool{false, true} {
		for _, width := range []int{20, 40, 60} {
			line := row(t, Pace(abuDhabi, p, Style{Width: width, Color: color}), "-100.123")
			if Width(line) > width || strings.Count(line, "\x1b[38") != strings.Count(line, "\x1b[0m") {
				t.Errorf("width %d: %q", width, line)
			}
		}
	}
}
