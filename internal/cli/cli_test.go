package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"f1-cli/internal/fetch"
	"f1-cli/internal/render"
	"f1-cli/internal/testapi"
)

type result struct {
	code           int
	stdout, stderr string
}

type setup struct {
	now   string
	style render.Style
	api   *testapi.API
	// client keeps its cache between runs; by default every run starts empty.
	client *fetch.Client
}

func run(t *testing.T, s setup, args ...string) result {
	t.Helper()
	if s.now == "" {
		s.now = "2026-12-23"
	}
	if s.style.Width == 0 {
		s.style.Width = 80
	}
	if s.api == nil {
		s.api = new(testapi.API)
	}
	day, err := time.Parse(time.DateOnly, s.now)
	if err != nil {
		t.Fatal(err)
	}
	now := func() time.Time { return day }
	if s.client == nil {
		s.client = s.api.Client(t, now)
	}
	var stdout, stderr bytes.Buffer
	code := Run(t.Context(), args, Env{
		Client: s.client, Now: now, Stdout: &stdout, Stderr: &stderr, Style: s.style, Version: "1.2.3",
	})
	return result{code, stdout.String(), stderr.String()}
}

func (r result) wantOK(t *testing.T, parts ...string) {
	t.Helper()
	if r.code != 0 || r.stderr != "" {
		t.Fatalf("exit %d, stderr %q", r.code, r.stderr)
	}
	for _, p := range parts {
		if !strings.Contains(r.stdout, p) {
			t.Errorf("stdout lacks %q:\n%s", p, r.stdout)
		}
	}
}

func (r result) wantError(t *testing.T, code int, parts ...string) {
	t.Helper()
	if r.code != code || r.stdout != "" {
		t.Errorf("exit %d, stdout %q; want exit %d and no output", r.code, r.stdout, code)
	}
	for _, p := range parts {
		if !strings.Contains(r.stderr, p) {
			t.Errorf("stderr lacks %q:\n%s", p, r.stderr)
		}
	}
}

func (r result) decode(t *testing.T) map[string]any {
	t.Helper()
	r.wantOK(t)
	var v map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &v); err != nil {
		t.Fatalf("%v in\n%s", err, r.stdout)
	}
	return v
}

func lineWith(t *testing.T, out, part string) string {
	t.Helper()
	for line := range strings.Lines(out) {
		if strings.Contains(line, part) {
			return line
		}
	}
	t.Fatalf("no line with %q in\n%s", part, out)
	return ""
}

func TestNext(t *testing.T) {
	run(t, setup{now: "2026-12-01"}, "next").wantOK(t, "Abu Dhabi Grand Prix", "2026/12/06(日) 22:00")
}

func TestNextWithoutCalendar(t *testing.T) {
	run(t, setup{}, "next").wantOK(t, "2027年の日程はまだ登録されていません")
	run(t, setup{now: "2027-01-10"}, "next").wantOK(t, "2027年の日程はまだ登録されていません")
	if race, ok := run(t, setup{}, "next", "--json").decode(t)["race"]; !ok || race != nil {
		t.Errorf("race = %v, want null", race)
	}
}

func TestStandings(t *testing.T) {
	r := run(t, setup{}, "standings")
	r.wantOK(t, "2026")
	if line := lineWith(t, r.stdout, "ANT"); !strings.Contains(line, "442") {
		t.Errorf("line = %q", line)
	}
	r.wantOK(t, "736")

	v := run(t, setup{}, "standings", "--json").decode(t)
	if v["season"] != 2026.0 || len(v["drivers"].([]any)) != 25 || len(v["constructors"].([]any)) != 11 {
		t.Errorf("season %v", v["season"])
	}
}

func TestStandingsInTheNewYear(t *testing.T) {
	run(t, setup{now: "2027-01-10"}, "standings").wantOK(t, "2026", "ANT")
	run(t, setup{now: "2027-01-10"}, "standings", "--year", "2027").wantError(t, 1, "2027年")
}

func TestResult(t *testing.T) {
	r := run(t, setup{}, "result", "abu", "dhabi")
	r.wantOK(t, "Abu Dhabi Grand Prix 2026")
	if ver, pia := strings.Index(r.stdout, "VER"), strings.Index(r.stdout, "PIA"); ver < 0 || pia < ver {
		t.Errorf("VER at %d, PIA at %d", ver, pia)
	}
	if line := lineWith(t, r.stdout, "LIN"); !strings.Contains(line, "Retired") {
		t.Errorf("line = %q", line)
	}
}

// The API gives lapped drivers a gap that ignores the laps they are behind.
func TestResultShowsLapsBehind(t *testing.T) {
	r := run(t, setup{}, "result")
	r.wantOK(t)
	for code, want := range map[string]string{"SAI": "+1周", "PER": "+2周", "HUL": "+1:26.310"} {
		if line := lineWith(t, r.stdout, code); !strings.Contains(line, want) {
			t.Errorf("line = %q, want %q", line, want)
		}
	}
}

func TestResultJSON(t *testing.T) {
	for _, args := range [][]string{
		{"result", "--json"},
		{"result", "abu", "dhabi", "--json"},
		{"result", "abu", "--json", "dhabi", "--year", "2026"},
	} {
		v := run(t, setup{}, args...).decode(t)
		if round := v["race"].(map[string]any)["round"]; round != 23.0 || len(v["rows"].([]any)) != 22 {
			t.Errorf("%v: round %v", args, round)
		}
	}
}

func TestFitsNarrowTerminal(t *testing.T) {
	for _, args := range [][]string{{"result"}, {"standings"}, {"next"}} {
		r := run(t, setup{now: "2026-12-23", style: render.Style{Width: 40}}, args...)
		r.wantOK(t)
		for line := range strings.Lines(r.stdout) {
			if w := render.Width(strings.TrimSuffix(line, "\n")); w > 40 {
				t.Errorf("%v: %d columns: %q", args, w, line)
			}
		}
	}
	r := run(t, setup{style: render.Style{Width: 40}}, "result")
	r.wantOK(t, "VER", "+1.672", "Retired")
}

func TestWithoutColor(t *testing.T) {
	for _, args := range [][]string{{"result"}, {"standings"}, {"next"}} {
		if r := run(t, setup{}, args...); strings.Contains(r.stdout, "\x1b") {
			t.Errorf("%v: escape sequence in %q", args, r.stdout)
		}
	}
}

func TestUsageErrors(t *testing.T) {
	for _, args := range [][]string{
		{"foo"}, {"result", "--nope"}, {"standings", "--year", "abc"}, {"standings", "monza"},
		{"next", "monza"}, {"result", "--year", "26"}, {"--json"},
	} {
		run(t, setup{}, args...).wantError(t, 2, "f1")
	}
}

func TestHelp(t *testing.T) {
	for _, args := range [][]string{nil, {"--help"}, {"-h"}, {"help"}, {"result", "--help"}} {
		run(t, setup{}, args...).wantOK(t, "f1 next", "f1 standings", "f1 result", "f1 strategy", "f1 pace")
	}
}

func TestVersion(t *testing.T) {
	run(t, setup{}, "--version").wantOK(t, "1.2.3")
}

func TestReportsErrors(t *testing.T) {
	run(t, setup{}, "result", "spain").wantError(t, 1, "Barcelona Grand Prix", "Spanish Grand Prix")
}

func TestStrategy(t *testing.T) {
	run(t, setup{}, "strategy").wantOK(t, "Abu Dhabi Grand Prix 2026", "S14", "VSC: 2周目、38-39周目")

	v := run(t, setup{}, "strategy", "abu", "dhabi", "--json").decode(t)
	if v["race"].(map[string]any)["round"] != 23.0 || v["totalLaps"] != 58.0 || len(v["rows"].([]any)) != 22 || len(v["neutral"].([]any)) != 2 {
		t.Errorf("race %v, totalLaps %v", v["race"], v["totalLaps"])
	}
}

func TestStrategyBeforeOpenF1(t *testing.T) {
	run(t, setup{}, "strategy", "--year", "2022").wantError(t, 1, "2023年以降")
	run(t, setup{}, "pace", "VER", "PER", "--year", "2022").wantError(t, 1, "2023年以降")
}

func TestFinishedRaceIsReadFromCache(t *testing.T) {
	api := new(testapi.API)
	client := api.Client(t, func() time.Time { return time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC) })
	for _, args := range [][]string{{"strategy", "abu", "dhabi"}, {"pace", "VER", "PIA"}, {"result"}} {
		run(t, setup{client: client}, args...).wantOK(t)
		before := api.Calls()
		run(t, setup{client: client}, args...).wantOK(t)
		if n := api.Calls() - before; n != 0 {
			t.Errorf("%v: %d requests on the second run", args, n)
		}
	}
}

func TestPace(t *testing.T) {
	run(t, setup{}, "pace", "VER", "PIA", "abu", "dhabi").wantOK(t, "VER が平均 0.327 秒/周 速い")

	v := run(t, setup{}, "pace", "ver", "pia", "--json").decode(t)
	if v["race"].(map[string]any)["round"] != 23.0 || v["commonLaps"] != 50.0 || v["a"].(map[string]any)["code"] != "VER" {
		t.Errorf("race %v, commonLaps %v", v["race"], v["commonLaps"])
	}
}

func TestPaceErrors(t *testing.T) {
	run(t, setup{}, "pace", "VER").wantError(t, 2, "f1 pace VER NOR")
	run(t, setup{}, "pace").wantError(t, 2, "f1 pace VER NOR")
	run(t, setup{}, "pace", "VER", "ver").wantError(t, 2, "同じ選手")
	run(t, setup{}, "pace", "VER", "XXX").wantError(t, 1, "XXX", "PIA")
	run(t, setup{}, "pace", "VER", "LIN").wantError(t, 1, "LIN", "比較できる周がありません")
}

// offline fails every request.
type offline struct{}

func (offline) RoundTrip(*http.Request) (*http.Response, error) { return nil, errors.New("offline") }

func TestCachedRaceOfflineInTheNewYear(t *testing.T) {
	dir := t.TempDir()
	client := func(now string, transport http.RoundTripper) *fetch.Client {
		day, err := time.Parse(time.DateOnly, now)
		if err != nil {
			t.Fatal(err)
		}
		return fetch.New(fetch.Config{
			CacheDir: dir, Transport: transport, Now: func() time.Time { return day },
			Sleep: func(context.Context, time.Duration) error { return nil },
		})
	}
	run(t, setup{client: client("2026-12-23", new(testapi.API))}, "strategy", "abu", "dhabi").wantOK(t)

	r := run(t, setup{now: "2027-01-10", client: client("2027-01-10", offline{})}, "strategy", "abu", "dhabi")
	if r.code != 0 || !strings.Contains(r.stdout, "Abu Dhabi Grand Prix 2026") || !strings.Contains(r.stderr, "2027年") {
		t.Errorf("exit %d, stdout %.60q, stderr %q", r.code, r.stdout, r.stderr)
	}
	// Without any saved calendar, the connection is the problem to report.
	run(t, setup{client: fetch.New(fetch.Config{CacheDir: t.TempDir(), Transport: offline{}})}, "result").wantError(t, 1, "接続できません")
}
