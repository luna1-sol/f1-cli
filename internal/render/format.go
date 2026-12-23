// Package render turns F1 data into text for a terminal. Drawings use ASCII
// only, because the width of symbols such as ▒ depends on the terminal.
package render

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/width"

	"f1-cli/internal/f1api"
)

// Style describes the terminal.
type Style struct {
	Color bool
	Width int
}

var weekdays = [...]string{"日", "月", "火", "水", "木", "金", "土"}

// JST formats t in Japanese time.
func JST(t time.Time) string {
	t = t.In(f1api.Tokyo)
	return fmt.Sprintf("%s(%s) %s", t.Format("2006/01/02"), weekdays[t.Weekday()], t.Format("15:04"))
}

// day formats a date such as 2026-12-06 like JST does.
func day(date string) string {
	t, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return date
	}
	return fmt.Sprintf("%s(%s)", t.Format("2006/01/02"), weekdays[t.Weekday()])
}

// LapTime formats a duration as minutes, seconds and milliseconds.
func LapTime(seconds float64) string {
	ms := int(math.Round(seconds * 1000))
	return fmt.Sprintf("%d:%02d.%03d", ms/60000, ms/1000%60, ms%1000)
}

var escapes = regexp.MustCompile(`\x1b\[[0-9;]*m`)

const reset = "\x1b[0m"

// Width returns the number of terminal columns that s takes up.
func Width(s string) int {
	n := 0
	for _, r := range escapes.ReplaceAllString(s, "") {
		n += runeWidth(r)
	}
	return n
}

func runeWidth(r rune) int {
	switch width.LookupRune(r).Kind() {
	case width.EastAsianWide, width.EastAsianFullwidth:
		return 2
	}
	return 1
}

// fit shortens s to at most columns. It leaves escape sequences whole and ends
// any colour that is on where it cuts.
func fit(s string, columns int) string {
	if Width(s) <= columns {
		return s
	}
	mark := ".."
	if columns < 4 {
		mark = ""
	}
	var b strings.Builder
	left := columns - len(mark)
	painted := false
	for s != "" {
		if code := escapes.FindStringIndex(s); code != nil && code[0] == 0 {
			b.WriteString(s[:code[1]])
			painted = s[:code[1]] != reset
			s = s[code[1]:]
			continue
		}
		r, size := utf8.DecodeRuneInString(s)
		if left -= runeWidth(r); left < 0 {
			break
		}
		b.WriteString(s[:size])
		s = s[size:]
	}
	if painted {
		b.WriteString(reset)
	}
	return b.String() + mark
}

// lines joins the lines of a page, each shortened to the terminal.
func lines(st Style, text ...string) string {
	var b strings.Builder
	for _, s := range text {
		b.WriteString(fit(s, st.Width) + "\n")
	}
	return b.String()
}

// Paint colours s with a hexadecimal RGB colour. It uses the 256-colour
// palette, since some terminals do not support more.
func Paint(s, hex string, st Style) string {
	c, ok := paletteColour(hex)
	if !st.Color || !ok {
		return s
	}
	return fmt.Sprintf("\x1b[38;5;%dm%s%s", c, s, reset)
}

// paletteColour returns the closest colour in the 6x6x6 cube of the
// 256-colour palette.
func paletteColour(hex string) (int, bool) {
	rgb, err := strconv.ParseUint(hex, 16, 32)
	if err != nil || len(hex) != 6 {
		return 0, false
	}
	index := 16
	for _, c := range []struct{ value, weight int }{
		{int(rgb >> 16), 36}, {int(rgb >> 8 & 0xff), 6}, {int(rgb & 0xff), 1},
	} {
		best := 0
		levels := [...]int{0, 95, 135, 175, 215, 255}
		for i, level := range levels {
			if abs(level-c.value) < abs(levels[best]-c.value) {
				best = i
			}
		}
		index += best * c.weight
	}
	return index, true
}

func abs(n int) int { return max(n, -n) }

const columnGap = "  "

// Table lays out rows in columns. If they do not fit, it shortens the widest.
func Table(rows [][]string, rightAlign []bool, st Style) string {
	widths := make([]int, len(rightAlign))
	total := len(columnGap) * (len(widths) - 1)
	for i := range widths {
		for _, row := range rows {
			widths[i] = max(widths[i], Width(row[i]))
		}
		total += widths[i]
	}
	for ; total > st.Width; total-- {
		widest := 0
		for i, w := range widths {
			if w > widths[widest] {
				widest = i
			}
		}
		if widths[widest] <= 1 {
			break
		}
		widths[widest]--
	}

	out := make([]string, len(rows))
	for i, row := range rows {
		cells := make([]string, len(row))
		for j, cell := range row {
			cell = fit(cell, widths[j])
			pad := strings.Repeat(" ", widths[j]-Width(cell))
			if rightAlign[j] {
				cells[j] = pad + cell
			} else {
				cells[j] = cell + pad
			}
		}
		out[i] = strings.TrimRight(strings.Join(cells, columnGap), " ")
	}
	return lines(st, out...)
}
