package fetch

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"f1-cli/internal/clierr"
)

const (
	openF1  = "https://api.openf1.org/v1/laps"
	jolpica = "https://api.jolpi.ca/ergast/f1/2026.json"
)

const year = 365 * 24 * time.Hour

type value struct{ N int }

// server is a scripted remote API: each request gets the next reply, and the
// last reply repeats.
type server struct {
	mu      sync.Mutex
	replies []func() (*http.Response, error)
	calls   []time.Time
	headers []http.Header
}

func (s *server) RoundTrip(r *http.Request) (*http.Response, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := min(len(s.calls), len(s.replies)-1)
	s.calls = append(s.calls, time.Now())
	s.headers = append(s.headers, r.Header)
	return s.replies[i]()
}

func reply(status int, body string, header ...string) func() (*http.Response, error) {
	return func() (*http.Response, error) {
		h := http.Header{}
		for i := 0; i+1 < len(header); i += 2 {
			h.Set(header[i], header[i+1])
		}
		return &http.Response{StatusCode: status, Header: h, Body: io.NopCloser(strings.NewReader(body))}, nil
	}
}

func offline() (*http.Response, error) { return nil, errors.New("no route to host") }

// silent accepts requests but never answers.
type silent struct{}

func (silent) RoundTrip(r *http.Request) (*http.Response, error) {
	<-r.Context().Done()
	return nil, r.Context().Err()
}

// slow answers at once, but the body arrives ten seconds later.
type slow struct{ body string }

func (s slow) RoundTrip(r *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: &slowBody{r.Context(), strings.NewReader(s.body)}}, nil
}

type slowBody struct {
	ctx  context.Context
	data *strings.Reader
}

func (b *slowBody) Read(p []byte) (int, error) {
	if b.data.Size() == int64(b.data.Len()) {
		if err := sleep(b.ctx, 10*time.Second); err != nil {
			return 0, err
		}
	}
	return b.data.Read(p)
}

func (b *slowBody) Close() error { return nil }

func get(t *testing.T, c *Client, url string, ttl time.Duration) (value, error) {
	t.Helper()
	return GetJSON(t.Context(), c, url, Options[value]{TTL: ttl})
}

func mustGet(t *testing.T, c *Client, url string, ttl time.Duration, want int) {
	t.Helper()
	v, err := get(t, c, url, ttl)
	if err != nil {
		t.Fatalf("GetJSON(%s): %v", url, err)
	}
	if v.N != want {
		t.Fatalf("GetJSON(%s) = %d, want %d", url, v.N, want)
	}
}

func cliError(t *testing.T, err error) *clierr.Error {
	t.Helper()
	var ce *clierr.Error
	if !errors.As(err, &ce) {
		t.Fatalf("error = %v (%T), want *clierr.Error", err, err)
	}
	return ce
}

func TestServesFreshCache(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		s := &server{replies: []func() (*http.Response, error){reply(200, `{"N":1}`), reply(200, `{"N":2}`)}}
		mustGet(t, New(Config{CacheDir: dir, Transport: s}), jolpica, time.Hour, 1)
		// A new client stands for the next run of the command.
		mustGet(t, New(Config{CacheDir: dir, Transport: s}), jolpica, time.Hour, 1)
	})
}

func TestRefetchesAfterTTL(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		s := &server{replies: []func() (*http.Response, error){reply(200, `{"N":1}`), reply(200, `{"N":2}`)}}
		c := New(Config{CacheDir: dir, Transport: s})
		mustGet(t, c, jolpica, time.Second, 1)
		time.Sleep(1001 * time.Millisecond)
		mustGet(t, c, jolpica, time.Second, 2)
	})
}

func TestDoesNotCacheIncomplete(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		s := &server{replies: []func() (*http.Response, error){reply(200, `{"N":0}`), reply(200, `{"N":2}`)}}
		c := New(Config{CacheDir: dir, Transport: s})
		o := Options[value]{TTL: year, Complete: func(v value) bool { return v.N > 0 }}
		for _, want := range []int{0, 2, 2} {
			v, err := GetJSON(t.Context(), c, jolpica, o)
			if err != nil || v.N != want {
				t.Fatalf("got %v, %v; want %d", v, err, want)
			}
		}
		if len(s.calls) != 2 {
			t.Errorf("requests = %d, want 2", len(s.calls))
		}
	})
}

func TestIgnoresCorruptCache(t *testing.T) {
	for _, broken := range []string{`{"savedAt":`, `{"savedAt":"2026-01-01T00:00:00Z","body":"text"}`, ``} {
		dir := t.TempDir()
		s := &server{replies: []func() (*http.Response, error){reply(200, `{"N":1}`), reply(200, `{"N":2}`)}}
		mustGet(t, New(Config{CacheDir: dir, Transport: s}), jolpica, year, 1)
		files, err := filepath.Glob(filepath.Join(dir, "*.json"))
		if err != nil || len(files) != 1 {
			t.Fatalf("cache files = %v, %v; want one", files, err)
		}
		if err := os.WriteFile(files[0], []byte(broken), 0o600); err != nil {
			t.Fatal(err)
		}
		mustGet(t, New(Config{CacheDir: dir, Transport: s}), jolpica, year, 2)
	}
}

func TestUsesStaleCacheOffline(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		var warnings []string
		s := &server{replies: []func() (*http.Response, error){reply(200, `{"N":1}`), offline}}
		c := New(Config{CacheDir: dir, Transport: s, Warn: func(m string) { warnings = append(warnings, m) }})
		mustGet(t, c, jolpica, time.Second, 1)
		time.Sleep(time.Minute)
		mustGet(t, c, jolpica, time.Second, 1)
		if len(warnings) != 1 {
			t.Errorf("warnings = %q, want one", warnings)
		}
	})
}

func TestReportsOfflineWithoutCache(t *testing.T) {
	s := &server{replies: []func() (*http.Response, error){offline}}
	_, err := get(t, New(Config{CacheDir: t.TempDir(), Transport: s}), jolpica, time.Hour)
	if ce := cliError(t, err); !strings.Contains(ce.Message, "接続できません") || ce.ExitCode != 1 {
		t.Errorf("error = %+v", ce)
	}
}

func TestWaitsRetryAfter(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		s := &server{replies: []func() (*http.Response, error){reply(429, ``, "Retry-After", "2"), reply(200, `{"N":7}`)}}
		mustGet(t, New(Config{CacheDir: dir, Transport: s}), jolpica, time.Hour, 7)
		if gap := s.calls[1].Sub(s.calls[0]); gap < 2*time.Second || gap > 3*time.Second {
			t.Errorf("retried after %v, want about 2s", gap)
		}
	})
}

func TestGivesUpWhenLimited(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		s := &server{replies: []func() (*http.Response, error){reply(429, ``)}}
		_, err := get(t, New(Config{CacheDir: dir, Transport: s}), jolpica, time.Hour)
		if ce := cliError(t, err); !strings.Contains(ce.Message, "レート制限") {
			t.Errorf("message = %q", ce.Message)
		}
		if len(s.calls) != 3 {
			t.Errorf("requests = %d, want 3", len(s.calls))
		}
	})
}

func TestDoesNotWaitLongRetryAfter(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		s := &server{replies: []func() (*http.Response, error){reply(429, ``, "Retry-After", "90")}}
		_, err := get(t, New(Config{CacheDir: dir, Transport: s}), jolpica, time.Hour)
		if ce := cliError(t, err); !strings.Contains(ce.Hint, "90秒") {
			t.Errorf("hint = %q", ce.Hint)
		}
		if len(s.calls) != 1 {
			t.Errorf("requests = %d, want 1", len(s.calls))
		}
	})
}

func TestSpacesRequestsPerHost(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		s := &server{replies: []func() (*http.Response, error){reply(200, `{"N":1}`)}}
		c := New(Config{CacheDir: dir, Transport: s})
		var wg sync.WaitGroup
		for _, q := range []string{"?a", "?b", "?c"} {
			wg.Go(func() { mustGet(t, c, openF1+q, time.Hour, 1) })
		}
		wg.Wait()
		for i := 1; i < len(s.calls); i++ {
			if gap := s.calls[i].Sub(s.calls[i-1]); gap < 350*time.Millisecond {
				t.Errorf("request %d started %v after the previous one", i, gap)
			}
		}
		if len(s.calls) != 3 {
			t.Errorf("requests = %d, want 3", len(s.calls))
		}
	})
}

func TestNotFound(t *testing.T) {
	s := &server{replies: []func() (*http.Response, error){reply(404, `{"detail":"No results found."}`), reply(200, `{"N":1}`)}}
	c := New(Config{CacheDir: t.TempDir(), Transport: s})
	if _, err := get(t, c, openF1, year); !errors.Is(err, ErrNotFound) {
		t.Fatalf("error = %v, want ErrNotFound", err)
	}
	mustGet(t, c, openF1, year, 1)
}

func TestExplainsLiveLock(t *testing.T) {
	for _, status := range []int{401, 403} {
		s := &server{replies: []func() (*http.Response, error){reply(status, `{}`)}}
		_, err := get(t, New(Config{CacheDir: t.TempDir(), Transport: s}), openF1, time.Hour)
		if ce := cliError(t, err); !strings.Contains(ce.Hint, "セッション終了の30分後") {
			t.Errorf("status %d: hint = %q", status, ce.Hint)
		}
	}
}

func TestSendsGenericUserAgent(t *testing.T) {
	s := &server{replies: []func() (*http.Response, error){reply(200, `{"N":1}`)}}
	mustGet(t, New(Config{CacheDir: t.TempDir(), Transport: s}), openF1, time.Hour, 1)
	if ua := s.headers[0].Get("User-Agent"); ua != "f1-cli" {
		t.Errorf("User-Agent = %q", ua)
	}
}

func TestStopsWhenCancelled(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
		defer cancel()
		s := &server{replies: []func() (*http.Response, error){reply(429, ``, "Retry-After", "5")}}
		_, err := GetJSON(ctx, New(Config{CacheDir: dir, Transport: s}), openF1, Options[value]{TTL: time.Hour})
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("error = %v, want DeadlineExceeded", err)
		}
	})
}

func TestWorksWithoutWritableCache(t *testing.T) {
	file := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s := &server{replies: []func() (*http.Response, error){reply(200, `{"N":1}`)}}
	mustGet(t, New(Config{CacheDir: file, Transport: s}), openF1, time.Hour, 1)
}

// Data saved while it could still change must not be kept once such data no
// longer changes: the copy may be of an earlier state.
func TestTTLCountsFromWhenDataWasSaved(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		s := &server{replies: []func() (*http.Response, error){reply(200, `{"N":1}`), reply(200, `{"N":2}`), reply(200, `{"N":3}`)}}
		c := New(Config{CacheDir: dir, Transport: s})
		mustGet(t, c, jolpica, time.Minute, 1)
		time.Sleep(time.Hour)
		mustGet(t, c, jolpica, year, 2)
		time.Sleep(time.Hour)
		mustGet(t, c, jolpica, year, 2)
	})
}

func TestKeepsMissingAnswers(t *testing.T) {
	for name, first := range map[string]func() (*http.Response, error){
		"not found":  reply(404, `{}`),
		"incomplete": reply(200, `{"N":0}`),
	} {
		dir := t.TempDir()
		synctest.Test(t, func(t *testing.T) {
			warnings := 0
			s := &server{replies: []func() (*http.Response, error){first, offline}}
			c := New(Config{CacheDir: dir, Transport: s, Warn: func(string) { warnings++ }})
			o := Options[value]{TTL: year, Complete: func(v value) bool { return v.N > 0 }, IncompleteTTL: time.Hour}
			check := func() {
				t.Helper()
				v, err := GetJSON(t.Context(), c, openF1, o)
				if name == "not found" && !errors.Is(err, ErrNotFound) || name == "incomplete" && (err != nil || v.N != 0) {
					t.Errorf("%s: got %v, %v", name, v, err)
				}
			}
			check()
			check()
			if len(s.calls) != 1 {
				t.Errorf("%s: %d requests while fresh, want 1", name, len(s.calls))
			}
			time.Sleep(2 * time.Hour)
			check() // offline, so the old answer still counts
			if len(s.calls) != 2 || warnings != 1 {
				t.Errorf("%s: %d requests, %d warnings after expiry", name, len(s.calls), warnings)
			}
		})
	}
}

func TestWithoutCacheDir(t *testing.T) {
	t.Chdir(t.TempDir())
	s := &server{replies: []func() (*http.Response, error){reply(200, `{"N":1}`), reply(200, `{"N":2}`)}}
	c := New(Config{Transport: s})
	mustGet(t, c, jolpica, year, 1)
	mustGet(t, c, jolpica, year, 2)
	if files, _ := filepath.Glob("*"); len(files) != 0 {
		t.Errorf("wrote %v to the working directory", files)
	}
}

func TestWarnsOncePerProblem(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		var warnings []string
		s := &server{replies: []func() (*http.Response, error){reply(200, `{"N":1}`), reply(200, `{"N":1}`), reply(200, `{"N":1}`), offline}}
		c := New(Config{CacheDir: dir, Transport: s, Warn: func(m string) { warnings = append(warnings, m) }})
		urls := []string{openF1 + "?a", openF1 + "?b", jolpica}
		for range 2 {
			for _, u := range urls {
				mustGet(t, c, u, time.Second, 1)
			}
			time.Sleep(time.Minute)
		}
		if len(warnings) != 2 {
			t.Errorf("warnings = %q, want one for each host", warnings)
		}
	})
}

func TestRefetchesDataSavedInTheFuture(t *testing.T) {
	now := time.Date(2026, 12, 6, 21, 0, 0, 0, time.UTC) // nine hours ahead
	s := &server{replies: []func() (*http.Response, error){reply(200, `{"N":1}`), reply(200, `{"N":2}`)}}
	c := New(Config{CacheDir: t.TempDir(), Transport: s, Now: func() time.Time { return now }, Sleep: func(context.Context, time.Duration) error { return nil }})
	mustGet(t, c, jolpica, 10*time.Minute, 1)
	now = now.Add(-9 * time.Hour)
	mustGet(t, c, jolpica, 10*time.Minute, 2)
}

// Data does not disappear, so an answer without it is a fault of the API. It
// must not replace what was saved.
func TestKeepsSavedDataWhenTheAnswerIsBad(t *testing.T) {
	for name, bad := range map[string]func() (*http.Response, error){
		"not found":  reply(404, `{"detail":"No results found."}`),
		"incomplete": reply(200, `{"N":0}`),
		"not JSON":   reply(200, `<html>`),
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			synctest.Test(t, func(t *testing.T) {
				var warnings []string
				s := &server{replies: []func() (*http.Response, error){reply(200, `{"N":1}`), bad, offline, reply(200, `{"N":2}`)}}
				o := Options[value]{TTL: time.Minute, Complete: func(v value) bool { return v.N > 0 }, IncompleteTTL: time.Hour}
				for i, want := range []int{1, 1, 1, 2} { // one command each
					c := New(Config{CacheDir: dir, Transport: s, Warn: func(m string) { warnings = append(warnings, m) }})
					if v, err := GetJSON(t.Context(), c, jolpica, o); err != nil || v.N != want {
						t.Errorf("request %d: got %v, %v; want %d", i+1, v, err, want)
					}
					time.Sleep(2 * time.Minute)
				}
				if len(warnings) != 2 || !strings.Contains(warnings[0], "api.jolpi.ca") {
					t.Errorf("warnings = %q, want one for the bad answer and one for being offline", warnings)
				}
			})
		})
	}
}

func TestDoesNotWaitLongWithSavedData(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		online := New(Config{CacheDir: dir, Transport: &server{replies: []func() (*http.Response, error){reply(200, `{"N":1}`)}}})
		mustGet(t, online, jolpica+"?a", time.Second, 1)
		mustGet(t, online, jolpica+"?b", time.Second, 1)
		time.Sleep(time.Minute)

		c := New(Config{CacheDir: dir, Transport: silent{}})
		start := time.Now()
		mustGet(t, c, jolpica+"?a", time.Second, 1)
		mustGet(t, c, jolpica+"?b", time.Second, 1)
		if waited := time.Since(start); waited != 5*time.Second {
			t.Errorf("waited %v for a server that does not answer, want 5s in total", waited)
		}
		// Without a saved copy, there is nothing better to do than to wait.
		start = time.Now()
		_, err := get(t, c, jolpica+"?c", time.Second)
		if ce := cliError(t, err); !strings.Contains(ce.Message, "接続できません") || time.Since(start) != 30*time.Second {
			t.Errorf("%v after %v, want a connection error after 30s", err, time.Since(start))
		}
	})
}

func TestWaitsForSlowDownloadWithSavedData(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		s := &server{replies: []func() (*http.Response, error){reply(200, `{"N":1}`)}}
		mustGet(t, New(Config{CacheDir: dir, Transport: s}), jolpica, time.Second, 1)
		time.Sleep(time.Minute)
		mustGet(t, New(Config{CacheDir: dir, Transport: slow{`{"N":2}`}}), jolpica, time.Second, 2)
	})
}

// Once there should be data, a saved answer without it says nothing.
func TestIgnoresSavedAnswerWithoutDataWhenThereShouldBeSome(t *testing.T) {
	for name, first := range map[string]func() (*http.Response, error){
		"not found":  reply(404, "{}"),
		"incomplete": reply(200, `{"N":0}`),
	} {
		dir := t.TempDir()
		var warnings []string
		s := &server{replies: []func() (*http.Response, error){first, offline, reply(200, `{"N":2}`)}}
		c := New(Config{CacheDir: dir, Transport: s, Warn: func(m string) { warnings = append(warnings, m) }})
		o := Options[value]{TTL: year, Complete: func(v value) bool { return v.N > 0 }, IncompleteTTL: time.Hour}
		_, _ = GetJSON(t.Context(), c, openF1, o)

		o.IncompleteTTL = 0
		if v, err := GetJSON(t.Context(), c, openF1, o); err == nil || !strings.Contains(err.Error(), "接続できません") || len(warnings) != 0 {
			t.Errorf("%s: got %v, %v with warnings %q; want a connection error", name, v, err, warnings)
		}
		if v, err := GetJSON(t.Context(), c, openF1, o); err != nil || v.N != 2 {
			t.Errorf("%s: got %v, %v; want 2", name, v, err)
		}
	}
}

func TestInterruptedRequestDoesNotUseSavedData(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		s := &server{replies: []func() (*http.Response, error){reply(200, `{"N":1}`)}}
		mustGet(t, New(Config{CacheDir: dir, Transport: s}), jolpica, time.Second, 1)
		time.Sleep(time.Minute)

		c := New(Config{CacheDir: dir, Transport: silent{}, Warn: func(m string) { t.Errorf("warned: %s", m) }})
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if v, err := GetJSON(ctx, c, jolpica, Options[value]{TTL: time.Second}); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("got %v, %v; want the error of the context", v, err)
		}
	})
}

// An older version saved data for longer than this one would.
func TestShorterTTLAppliesToSavedData(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		s := &server{replies: []func() (*http.Response, error){reply(200, `{"N":1}`), reply(200, `{"N":2}`)}}
		c := New(Config{CacheDir: dir, Transport: s})
		mustGet(t, c, jolpica, year, 1)
		time.Sleep(2 * time.Hour)
		mustGet(t, c, jolpica, time.Hour, 2)
	})
}
