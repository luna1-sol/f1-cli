// Package testapi serves recorded API responses to tests.
package testapi

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"f1-cli/internal/fetch"
)

const (
	openF1  = "https://api.openf1.org/v1/"
	jolpica = "https://api.jolpi.ca/ergast/f1/"
)

var recorded = map[string]string{
	jolpica + "2026/races.json?limit=100":                "calendar-2026",
	jolpica + "2026/23/results.json?limit=100":           "results-2026-23",
	jolpica + "2023/18/results.json?limit=100":           "results-2023-18",
	jolpica + "2024/14/results.json?limit=100":           "results-2024-14",
	jolpica + "2026/driverstandings.json?limit=100":      "drivers-standings-2026",
	jolpica + "2026/constructorstandings.json?limit=100": "constructors-standings-2026",
	openF1 + "sessions?year=2026&session_name=Race":      "sessions-2026",
	openF1 + "drivers?session_key=11436":                 "abudhabi-drivers",
	openF1 + "stints?session_key=11436":                  "abudhabi-stints",
	openF1 + "pit?session_key=11436":                     "abudhabi-pit",
	openF1 + "race_control?session_key=11436":            "abudhabi-race_control",
	openF1 + "session_result?session_key=11436":          "abudhabi-session_result",
	openF1 + "laps?session_key=11436":                    "abudhabi-laps",
}

// API is an http.RoundTripper that answers from testdata. Like the real APIs,
// it answers with an empty list for unknown seasons on Jolpica, and 404 for
// everything else it does not have.
type API struct {
	mu    sync.Mutex
	calls []string
}

func (a *API) RoundTrip(r *http.Request) (*http.Response, error) {
	url := r.URL.String()
	a.mu.Lock()
	a.calls = append(a.calls, url)
	a.mu.Unlock()

	status, body := http.StatusNotFound, `{"detail":"No results found."}`
	if name, ok := recorded[url]; ok {
		data, err := os.ReadFile(filepath.Join("..", "..", "testdata", name+".json"))
		if err != nil {
			return nil, err
		}
		status, body = http.StatusOK, string(data)
	} else if strings.HasPrefix(url, jolpica) {
		switch {
		case strings.Contains(url, "/races.json"):
			status, body = http.StatusOK, `{"MRData":{"RaceTable":{"Races":[]}}}`
		case strings.Contains(url, "standings.json"):
			status, body = http.StatusOK, `{"MRData":{"StandingsTable":{"StandingsLists":[]}}}`
		}
	}
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
}

// Calls returns the number of requests received so far.
func (a *API) Calls() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.calls)
}

// Client returns a client of a with an empty cache.
func (a *API) Client(t *testing.T, now func() time.Time) *fetch.Client {
	return fetch.New(fetch.Config{
		CacheDir:  t.TempDir(),
		Transport: a,
		Now:       now,
		Sleep:     func(context.Context, time.Duration) error { return nil },
	})
}

// Load returns a recorded response.
func Load(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	return data
}
