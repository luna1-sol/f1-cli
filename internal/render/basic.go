package render

import (
	"fmt"
	"strconv"

	"f1-cli/internal/f1api"
)

// narrow is the width below which tables leave out names and teams.
const narrow = 60

var sessionNames = map[string]string{
	"Practice 1":        "フリー走行1",
	"Practice 2":        "フリー走行2",
	"Practice 3":        "フリー走行3",
	"Sprint Qualifying": "スプリント予選",
	"Sprint":            "スプリント",
	"Qualifying":        "予選",
	"Race":              "決勝",
}

func title(r f1api.Race, subject string) string {
	return fmt.Sprintf("%s %d - %s", r.Name, r.Season, subject)
}

func place(r f1api.Race) string {
	return fmt.Sprintf("%s (%s, %s)", r.CircuitName, r.Locality, r.Country)
}

// Next shows the sessions of the next race in Japanese time. A nil race means
// that the calendar of the given season is not known yet.
func Next(r *f1api.Race, season int, st Style) string {
	if r == nil {
		return lines(st, fmt.Sprintf("%d年の日程はまだ登録されていません", season))
	}
	var rows [][]string
	for _, s := range r.Sessions {
		rows = append(rows, []string{sessionNames[s.Name], JST(s.Start)})
	}
	if r.Start == nil {
		// A new calendar may have dates before it has times.
		rows = append(rows, []string{sessionNames["Race"], day(r.Date) + " 時刻未定"})
	}
	return lines(st, title(*r, fmt.Sprintf("第%d戦", r.Round)), place(*r), "") +
		Table(rows, []bool{false, false}, st)
}

// Standings shows both championships of a season.
func Standings(season int, drivers, constructors []f1api.StandingRow, st Style) string {
	out := lines(st, fmt.Sprintf("%d年 ドライバーランキング", season)) + standingsTable(drivers, true, st)
	if len(constructors) > 0 {
		out += "\n" + lines(st, fmt.Sprintf("%d年 チームランキング", season)) + standingsTable(constructors, false, st)
	}
	return out
}

func standingsTable(standings []f1api.StandingRow, drivers bool, st Style) string {
	full := drivers && st.Width >= narrow
	header, right := []string{"順位", "名前"}, []bool{true, false}
	if full {
		header, right = []string{"順位", "", "名前", "チーム"}, []bool{true, false, false, false}
	}
	rows := [][]string{append(header, "点", "勝利")}
	for _, s := range standings {
		row := []string{"-", s.Name}
		if full {
			row = []string{"-", text(s.Code), s.Name, text(s.Team)}
		}
		if s.Position > 0 {
			row[0] = strconv.Itoa(s.Position)
		}
		rows = append(rows, append(row, points(s.Points), strconv.Itoa(s.Wins)))
	}
	return Table(rows, append(right, true, true), st)
}

// Result shows the classification of a race.
func Result(r f1api.Race, results []f1api.ResultRow, st Style) string {
	full := st.Width >= narrow
	header, right := []string{"順位", "選手"}, []bool{true, false}
	if full {
		header, right = []string{"順位", "", "名前", "チーム"}, []bool{true, false, false, false}
	}
	rows := [][]string{append(header, "Grid", "周", "タイム", "点")}
	for _, x := range results {
		row := []string{x.Position, x.Code}
		if full {
			row = []string{x.Position, x.Code, x.Name, x.Team}
		} else if x.Code == "" {
			row[1] = x.Name
		}
		time := x.Status
		switch {
		case x.Disqualified():
			row[0] = "D" // like R for retired
		case x.LapsBehind > 0:
			time = fmt.Sprintf("+%d周", x.LapsBehind)
		case x.Time != nil:
			time = *x.Time
		}
		rows = append(rows, append(row, strconv.Itoa(x.Grid), strconv.Itoa(x.Laps), time, points(x.Points)))
	}
	when := r.Date
	if r.Start != nil {
		when = JST(*r.Start)
	}
	return lines(st, title(r, "レース結果"), when+"  "+place(r), "") +
		Table(rows, append(right, true, true, true, true), st)
}

func points(p float64) string { return strconv.FormatFloat(p, 'f', -1, 64) }

func text(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
