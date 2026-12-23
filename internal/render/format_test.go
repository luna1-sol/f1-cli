package render

import (
	"strings"
	"testing"
	"time"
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
