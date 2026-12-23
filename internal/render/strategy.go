package render

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"f1-cli/internal/analysis"
	"f1-cli/internal/f1api"
)

// tyre is how a compound is drawn.
type tyre struct {
	compound   string
	letter     string
	name       string
	fill       string // used instead of a background without colour
	background string
	white      bool // white text rather than black
}

var unknownTyre = tyre{letter: "?", name: "不明", fill: "?", background: "888888"}

var tyres = []tyre{
	{"SOFT", "S", "ソフト", ".", "ff3333", true},
	{"MEDIUM", "M", "ミディアム", "-", "ffd12e", false},
	{"HARD", "H", "ハード", "=", "ffffff", false},
	{"INTERMEDIATE", "I", "インター", "/", "43b02a", false},
	{"WET", "W", "ウェット", "~", "0067ad", true},
	unknownTyre,
}

func tyreOf(compound string) tyre {
	for _, t := range tyres {
		if t.compound == compound {
			return t
		}
	}
	return unknownTyre
}

// strategyMargin is the width of the position and code before each bar.
const strategyMargin = 9

// minColorWidth is the width below which lines may have to be cut, which would
// break colour codes.
const minColorWidth = 20

// Strategy draws the tyre stints of every driver as bars.
func Strategy(r f1api.Race, s analysis.Strategy, st Style) string {
	if st.Width < minColorWidth {
		st.Color = false
	}
	scale := lapScale{laps: max(s.TotalLaps, 1), columns: max(st.Width-strategyMargin, 1)}
	out := []string{title(r, fmt.Sprintf("タイヤ戦略(%d周)", s.TotalLaps)), ""}
	used := map[string]bool{}
	for _, row := range s.Rows {
		out = append(out, strategyRow(row, scale, st))
		for _, stint := range row.Stints {
			used[tyreOf(stint.Compound).letter] = true
		}
	}
	if len(s.Neutral) > 0 {
		out = append(out, neutralRow(s.Neutral, scale), "")
		out = append(out, neutralText(s.Neutral)...)
	} else {
		out = append(out, "")
	}
	var legend []string
	for _, t := range tyres {
		if used[t.letter] {
			legend = append(legend, t.letter+"="+t.name)
		}
	}
	out = append(out, strings.Join(legend, " "))
	return lines(st, out...)
}

// lapScale places laps on a row of columns.
type lapScale struct{ laps, columns int }

// after returns the number of columns up to the end of a lap.
func (s lapScale) after(lap int) int {
	return min(int(math.Round(float64(lap*s.columns)/float64(s.laps))), s.columns)
}

func strategyRow(row analysis.StrategyRow, scale lapScale, st Style) string {
	position := row.Status
	if row.Status == analysis.Finished {
		position = "-"
		if row.Position != nil {
			position = strconv.Itoa(*row.Position)
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%3s %s  ", position, Paint(fmt.Sprintf("%-3s", row.Code), row.Colour, st))

	column := 0
	for i, stint := range row.Stints {
		t := tyreOf(stint.Compound)
		if column == scale.columns {
			break // more stints than columns
		}
		// Leave a column for each stint that follows, so that none disappears.
		limit := scale.columns - (len(row.Stints) - 1 - i)
		start := max(min(scale.after(stint.StartLap-1), limit-1), column)
		end := max(min(scale.after(stint.EndLap), limit), start+1)
		b.WriteString(strings.Repeat(" ", start-column))
		b.WriteString(t.draw(stint.EndLap-stint.StartLap+1, end-start, st))
		column = end
	}
	if row.Status != analysis.Finished {
		laps := fmt.Sprintf("%d周", row.Laps)
		if column > 0 {
			laps = " " + laps
		}
		if column+Width(laps) <= scale.columns {
			b.WriteString(laps)
		}
	}
	return b.String()
}

// draw draws a stint: its letter and number of laps, then the rest of the bar.
func (t tyre) draw(laps, columns int, st Style) string {
	label := t.letter + strconv.Itoa(laps)
	if len(label) > columns {
		label = t.letter
	}
	rest := columns - len(label)
	background, ok := paletteColour(t.background)
	if !st.Color || !ok {
		return label + strings.Repeat(t.fill, rest)
	}
	text := 16 // black
	if t.white {
		text = 231
	}
	return fmt.Sprintf("\x1b[48;5;%d;38;5;%dm%s%s\x1b[0m", background, text, label, strings.Repeat(" ", rest))
}

// neutralRow marks the laps of safety cars and red flags below the bars.
func neutralRow(periods []analysis.NeutralPeriod, scale lapScale) string {
	marks := []byte(strings.Repeat(" ", scale.columns))
	for _, p := range periods {
		start := min(scale.after(p.StartLap-1), scale.columns-1)
		for i := start; i < max(scale.after(p.EndLap), start+1); i++ {
			marks[i] = '^'
		}
	}
	label := "SC等"
	return label + strings.Repeat(" ", strategyMargin-Width(label)) + strings.TrimRight(string(marks), " ")
}

func neutralText(periods []analysis.NeutralPeriod) []string {
	var out []string
	for _, kind := range []struct{ kind, name string }{
		{analysis.SafetyCar, "SC"}, {analysis.VirtualSafetyCar, "VSC"}, {analysis.RedFlag, "赤旗"},
	} {
		var laps []string
		for _, p := range periods {
			if p.Kind == kind.kind {
				laps = append(laps, lapRange(p.StartLap, p.EndLap)+"周目")
			}
		}
		if len(laps) > 0 {
			out = append(out, kind.name+": "+strings.Join(laps, "、"))
		}
	}
	return out
}

func lapRange(first, last int) string {
	if first == last {
		return strconv.Itoa(first)
	}
	return fmt.Sprintf("%d-%d", first, last)
}
