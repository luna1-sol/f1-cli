package analysis

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"f1-cli/internal/f1api"
	"f1-cli/internal/testapi"
)

func load[T any](t *testing.T, name string) []T {
	t.Helper()
	var rows []T
	if err := json.Unmarshal(testapi.Load(t, name), &rows); err != nil {
		t.Fatal(err)
	}
	return rows
}

func summary(periods []NeutralPeriod) string {
	var parts []string
	for _, p := range periods {
		parts = append(parts, fmt.Sprintf("%s %d-%d", p.Kind, p.StartLap, p.EndLap))
	}
	return strings.Join(parts, ", ")
}

func TestNeutralPeriods(t *testing.T) {
	for file, want := range map[string]string{
		"abudhabi-race_control": "VSC 2-2, VSC 38-39",
		"rc-7787":               "SC 1-3, SC 7-8, RED 8-9, VSC 18-19, SC 54-55, RED 55-56, RED 57-58",
		"rc-9149":               "SC 16-21, VSC 64-64, RED 64-66",
		"rc-9636":               "VSC 28-28, SC 30-32, RED 32-33, SC 39-42",
		// Since 2026, red flags are plain messages without a flag.
		"rc-11299": "SC 60-65, SC 66-68, RED 68-70",
		"rc-11353": "RED 2-4, VSC 55-57, VSC 70-70",
		"rc-11361": "SC 3-3, RED 3-5, VSC 28-29",
		"rc-11404": "VSC 7-8, SC 44-45, RED 45-46, SC 59-62",
	} {
		if got := summary(NeutralPeriods(load[f1api.RaceControlMessage](t, file))); got != want {
			t.Errorf("%s:\n got %s\nwant %s", file, got, want)
		}
	}
}

func message(minute, lap int, category, flag, text string) f1api.RaceControlMessage {
	return f1api.RaceControlMessage{
		Date: time.Date(2026, 1, 1, 12, minute, 0, 0, time.UTC), LapNumber: &lap, Category: category, Flag: &flag, Message: text,
	}
}

func TestNeutralPeriodsEdges(t *testing.T) {
	red := message(0, 10, "Flag", "RED", "RED FLAG")
	deployed := message(30, 20, "SafetyCar", "", "SAFETY CAR DEPLOYED")
	flag := message(40, 22, "Flag", "CHEQUERED", "CHEQUERED FLAG")
	noLap := message(35, 0, "SafetyCar", "", "SAFETY CAR IN THIS LAP")
	noLap.LapNumber = nil
	early := message(0, 0, "Flag", "RED", "RED FLAG")
	early.LapNumber = nil
	lapZero := message(0, 0, "SafetyCar", "", "SAFETY CAR DEPLOYED")

	for name, tt := range map[string]struct {
		messages []f1api.RaceControlMessage
		want     string
	}{
		"a later safety car does not stretch a red flag": {[]f1api.RaceControlMessage{red, deployed, flag}, "RED 10-10, SC 20-22"},
		"out of order":          {[]f1api.RaceControlMessage{flag, deployed}, "SC 20-22"},
		"message without lap":   {[]f1api.RaceControlMessage{deployed, noLap, flag}, "SC 20-20"},
		"no chequered flag":     {[]f1api.RaceControlMessage{deployed}, "SC 20-20"},
		"nothing after finish":  {[]f1api.RaceControlMessage{flag, message(50, 22, "Flag", "RED", "RED FLAG")}, ""},
		"no messages":           {nil, ""},
		"red flag infringement": {[]f1api.RaceControlMessage{message(0, 5, "Other", "", "INCIDENT INVOLVING CAR 6 (HAD) NOTED - RED FLAG INFRINGEMENT"), flag}, ""},
		"restart after laps behind the safety car": {[]f1api.RaceControlMessage{
			red,
			message(10, 10, "Other", "", "RACE WILL RESUME AT 12:12"),
			message(15, 12, "Other", "", "CAR 4 (NOR) TIME 1:30.000 DELETED - TRACK LIMITS"),
			message(17, 13, "Other", "", "ROLLING START"),
			flag}, "RED 10-13"},
		"incident at the restart": {[]f1api.RaceControlMessage{
			red,
			message(10, 10, "Other", "", "STANDING START"),
			message(13, 11, "Other", "", "INCIDENT INVOLVING CAR 4 (NOR) NOTED - STANDING START PROCEDURE"),
			flag}, "RED 10-10"},
		"before the first lap number": {[]f1api.RaceControlMessage{early, flag}, "RED 1-1"},
		"lap zero":                    {[]f1api.RaceControlMessage{lapZero, flag}, "SC 1-22"},
	} {
		if got := summary(NeutralPeriods(tt.messages)); got != tt.want {
			t.Errorf("%s: got %q, want %q", name, got, tt.want)
		}
	}
	if NeutralPeriods(nil) == nil {
		t.Error("no periods must be an empty list, since it is printed as JSON")
	}
}
