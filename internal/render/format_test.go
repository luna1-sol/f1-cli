package render

import (
	"strings"
	"testing"
	"time"

	"f1-cli/internal/f1api"
)

func TestJST(t *testing.T) {
	if got := JST(time.Date(2026, 12, 6, 13, 0, 0, 0, time.UTC)); got != "2026/12/06(日) 22:00" {
		t.Errorf("JST = %q", got)
	}
	if got := JST(time.Date(2026, 5, 3, 20, 0, 0, 0, time.UTC)); got != "2026/05/04(月) 05:00" {
		t.Errorf("JST across midnight = %q", got)
	}
}

func TestLapTime(t *testing.T) {
	for seconds, want := range map[float64]string{
		89.088:  "1:29.088",
		59.9996: "1:00.000",
		9.5:     "0:09.500",
		605.25:  "10:05.250",
	} {
		if got := LapTime(seconds); got != want {
			t.Errorf("LapTime(%v) = %q, want %q", seconds, got, want)
		}
	}
}

func TestWidth(t *testing.T) {
	for s, want := range map[string]int{
		"周 VER":              6,
		"\x1b[31mVER\x1b[0m": 3,
		"São Paulo":          9,
		"":                   0,
	} {
		if got := Width(s); got != want {
			t.Errorf("Width(%q) = %d, want %d", s, got, want)
		}
	}
}

func TestPaint(t *testing.T) {
	if got := Paint("VER", "ff0000", Style{}); got != "VER" {
		t.Errorf("without colour = %q", got)
	}
	// 196 is pure red in the 256-colour palette.
	if got := Paint("VER", "ff0000", Style{Color: true}); got != "\x1b[38;5;196mVER\x1b[0m" {
		t.Errorf("with colour = %q", got)
	}
	if got := Paint("VER", "", Style{Color: true}); got != "VER" {
		t.Errorf("unknown colour = %q", got)
	}
}

func TestTable(t *testing.T) {
	rows := [][]string{{"順位", "名前", "点"}, {"1", "Max Verstappen", "25"}, {"2", "Oscar", "8"}}
	right := []bool{true, false, true}
	want := "" +
		"順位  名前            点\n" +
		"   1  Max Verstappen  25\n" +
		"   2  Oscar            8\n"
	if got := Table(rows, right, Style{Width: 80}); got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
	want = "" +
		"順位  名前        点\n" +
		"   1  Max Vers..  25\n" +
		"   2  Oscar        8\n"
	if got := Table(rows, right, Style{Width: 20}); got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
	for _, line := range strings.Split(Table(rows, right, Style{Width: 5}), "\n") {
		if Width(line) > 5 {
			t.Errorf("line %q is wider than 5", line)
		}
	}
}

func TestNextWithoutStartTime(t *testing.T) {
	r := f1api.Race{Season: 2027, Round: 1, Name: "Australian Grand Prix", Date: "2027-03-07"}
	if out := Next(&r, 2027, Style{Width: 80}); !strings.Contains(out, "決勝  2027/03/07(日) 時刻未定") {
		t.Errorf("no date in\n%s", out)
	}
	practice := time.Date(2027, 3, 5, 1, 30, 0, 0, time.UTC)
	r.Sessions = []f1api.RaceSession{{Name: "Practice 1", Start: practice}}
	if out := Next(&r, 2027, Style{Width: 80}); !strings.Contains(out, "フリー走行1") || !strings.Contains(out, "2027/03/07(日) 時刻未定") {
		t.Errorf("incomplete sessions in\n%s", out)
	}
}

func TestResultShowsDisqualification(t *testing.T) {
	gap := "+2.225"
	out := Result(f1api.Race{Date: "2023-10-22"}, []f1api.ResultRow{
		{Position: "1", Code: "VER", Laps: 56, Status: "Finished"},
		{Position: "19", Code: "HAM", Laps: 56, Time: &gap, Status: "Disqualified"},
	}, Style{Width: 80})
	line := ""
	for l := range strings.Lines(out) {
		if strings.Contains(l, "HAM") {
			line = l
		}
	}
	if !strings.Contains(line, "Disqualified") || strings.Contains(line, "+2.225") || strings.Contains(line, "19") {
		t.Errorf("line = %q", line)
	}
}

func TestFitKeepsColourCodesWhole(t *testing.T) {
	painted := "\x1b[38;5;196mabcdefghij\x1b[0m"
	if got := fit(painted, 6); got != "\x1b[38;5;196mabcd\x1b[0m.." {
		t.Errorf("fit = %q", got)
	}
}
