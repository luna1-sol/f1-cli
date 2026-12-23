// Command fetchfixtures downloads the API responses used by the tests.
// Run it from the repository root: go run ./tools/fetchfixtures
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

const (
	openF1  = "https://api.openf1.org/v1/"
	jolpica = "https://api.jolpi.ca/ergast/f1/"
)

func main() {
	log.SetFlags(0)
	files := []struct{ name, url string }{
		{"calendar-2026", jolpica + "2026/races.json?limit=100"},
		{"results-2026-23", jolpica + "2026/23/results.json?limit=100"},
		{"drivers-standings-2026", jolpica + "2026/driverstandings.json?limit=100"},
		{"constructors-standings-2026", jolpica + "2026/constructorstandings.json?limit=100"},
		{"sessions-2026", openF1 + "sessions?year=2026&session_name=Race"},
		{"rc-7787", openF1 + "race_control?session_key=7787"},
		{"rc-9149", openF1 + "race_control?session_key=9149"},
		{"rc-9636", openF1 + "race_control?session_key=9636"},
		{"stints-7787", openF1 + "stints?session_key=7787"},
		{"rc-11299", openF1 + "race_control?session_key=11299"},
		{"rc-11353", openF1 + "race_control?session_key=11353"},
		{"rc-11361", openF1 + "race_control?session_key=11361"},
		{"rc-11404", openF1 + "race_control?session_key=11404"},
		{"pit-11353", openF1 + "pit?session_key=11353"},
		{"laps-11353", openF1 + "laps?session_key=11353"},
		{"results-2023-18", jolpica + "2023/18/results.json?limit=100"},
		{"results-2024-14", jolpica + "2024/14/results.json?limit=100"},
	}
	for _, e := range []string{"drivers", "stints", "pit", "race_control", "session_result", "laps"} {
		files = append(files, struct{ name, url string }{"abudhabi-" + e, openF1 + e + "?session_key=11436"})
	}
	for _, f := range files {
		if err := save(f.name, f.url); err != nil {
			log.Fatalf("%s: %v", f.name, err)
		}
		fmt.Println(f.name)
		time.Sleep(2100 * time.Millisecond) // OpenF1 allows 30 requests per minute.
	}
}

func save(name, url string) error {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "f1-cli")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", res.StatusCode)
	}
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return err
	}
	if drivers := lapDrivers[name]; drivers != nil {
		if body, err = keepDrivers(body, drivers); err != nil {
			return err
		}
	}
	var out bytes.Buffer
	if err := json.Compact(&out, body); err != nil {
		return err
	}
	out.WriteByte('\n')
	return os.WriteFile(filepath.Join("testdata", name+".json"), out.Bytes(), 0o644)
}

// lapDrivers limits the largest responses to the drivers used by the tests.
var lapDrivers = map[string][]int{
	"abudhabi-laps": {3, 81, 41},
	"laps-11353":    {12, 10},
}

func keepDrivers(body []byte, numbers []int) ([]byte, error) {
	var rows []json.RawMessage
	if err := json.Unmarshal(body, &rows); err != nil {
		return nil, err
	}
	var kept []json.RawMessage
	for _, row := range rows {
		var r struct {
			DriverNumber int `json:"driver_number"`
		}
		if err := json.Unmarshal(row, &r); err != nil {
			return nil, err
		}
		for _, n := range numbers {
			if r.DriverNumber == n {
				kept = append(kept, row)
			}
		}
	}
	return json.Marshal(kept)
}
