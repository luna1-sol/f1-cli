package render

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"f1-cli/internal/analysis"
	"f1-cli/internal/f1api"
)

// Pace compares the lap times of two drivers.
func Pace(r f1api.Race, p analysis.Pace, st Style) string {
	a, b := p.A, p.B
	out := lines(st, title(r, "ペース比較"), "")
	out += Table([][]string{
		{"", a.Code, b.Code},
		{"平均", LapTime(a.Mean), LapTime(b.Mean)},
		{"中央値", LapTime(a.Median), LapTime(b.Median)},
		{"最速", LapTime(a.Best), LapTime(b.Best)},
	}, []bool{false, true, true}, st)
	out += "\n" + commonLaps(p, st)
	if len(p.Deltas) > 0 {
		out += "\n" + deltaChart(p, st)
	}

	stints := [][]string{{"選手", "タイヤ", "周", "平均", "対象"}}
	for _, d := range []analysis.DriverPace{a, b} {
		for _, s := range d.Stints {
			average := "-"
			if s.Mean != nil {
				average = LapTime(*s.Mean)
			}
			stints = append(stints, []string{
				d.Code, tyreOf(s.Compound).name, lapRange(s.StartLap, s.EndLap), average, fmt.Sprintf("%d周", s.CleanLaps),
			})
		}
	}
	if len(stints) > 1 {
		out += "\n" + lines(st, "スティント別") + Table(stints, []bool{false, false, true, true, true}, st)
	}
	out += "\n" + sentence(st,
		fmt.Sprintf("除外した周: %s %d、%s %d", a.Code, excluded(a), b.Code, excluded(b)),
		"(1周目、ピット、SC・VSC・赤旗)")
	if a.Excluded.NoTime+b.Excluded.NoTime > 0 {
		out += lines(st, fmt.Sprintf("OpenF1に記録のない周: %s %d、%s %d", a.Code, a.Excluded.NoTime, b.Code, b.Excluded.NoTime))
	}
	return out
}

func excluded(d analysis.DriverPace) int {
	return d.Excluded.Lap1 + d.Excluded.Pit + d.Excluded.Neutral
}

func commonLaps(p analysis.Pace, st Style) string {
	if p.MeanDelta == nil {
		return lines(st, "同じ周での比較: できません")
	}
	verdict := "平均は同じ"
	if gap := math.Abs(*p.MeanDelta); gap >= 0.0005 {
		faster := p.A.Code
		if *p.MeanDelta > 0 {
			faster = p.B.Code
		}
		verdict = fmt.Sprintf("%s が平均 %.3f 秒/周 速い", faster, gap)
	}
	return sentence(st, fmt.Sprintf("同じ周での比較(%d周): ", p.CommonLaps), verdict)
}

// sentence puts two parts on one line, or on two if they do not fit.
func sentence(st Style, first, second string) string {
	if Width(first+second) <= st.Width {
		return lines(st, first+second)
	}
	return lines(st, strings.TrimRight(first, " "), "  "+second)
}

const maxHalfChart = 30

// deltaChart draws the difference on each lap as a bar that grows from the
// middle towards the faster driver.
func deltaChart(p analysis.Pace, st Style) string {
	// A single slow lap must not flatten the rest, so the longest tenth of the
	// bars may be cut off. The numbers are always exact.
	var sizes []float64
	number := 0 // the width of the longest number
	for _, d := range p.Deltas {
		sizes = append(sizes, math.Abs(d.Delta))
		number = max(number, len(fmt.Sprintf("%+.3f", d.Delta)))
	}
	margin := len("123  |  ") - 1 + number
	half := min(max((st.Width-margin)/2, 1), maxHalfChart)
	slices.Sort(sizes)
	full := sizes[(len(sizes)-1)*9/10]
	if full == 0 {
		full = 1
	}

	left := p.A.Code + "が速い"
	out := []string{
		"周ごとの差(秒)",
		"  周 " + strings.Repeat(" ", max(half-Width(left), 0)) + left + "|" + p.B.Code + "が速い",
	}
	for _, d := range p.Deltas {
		size := min(int(math.Round(math.Abs(d.Delta)/full*float64(half))), half)
		bar, space := strings.Repeat("#", size), strings.Repeat(" ", half-size)
		before, after := strings.Repeat(" ", half), bar+space
		if d.Delta < 0 {
			before, after = space+bar, strings.Repeat(" ", half)
		}
		out = append(out, fmt.Sprintf("%3d  %s|%s %+*.3f",
			d.Lap, Paint(before, p.A.Colour, st), Paint(after, p.B.Colour, st), number, d.Delta))
	}
	return lines(st, out...)
}
