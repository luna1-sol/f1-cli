// Package fetch reads JSON over HTTP. It keeps responses on disk and stays
// within the rate limits of the free F1 APIs.
package fetch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"f1-cli/internal/clierr"
)

// ErrNotFound is returned when the API has nothing at the requested URL.
var ErrNotFound = errors.New("not found")

const (
	requestTimeout = 30 * time.Second
	// savedTimeout is how long to wait for an answer when there is a saved copy
	// to use instead.
	savedTimeout      = 5 * time.Second
	maxAttempts       = 3
	defaultRetryAfter = 2 * time.Second
	maxRetryAfter     = 10 * time.Second
	openF1Host        = "api.openf1.org"
)

// minInterval is the time between request starts that keeps each host's
// per-second limit (3 for OpenF1, 4 for Jolpica).
var minInterval = map[string]time.Duration{
	openF1Host:     350 * time.Millisecond,
	"api.jolpi.ca": 250 * time.Millisecond,
}

// Config configures a Client. Nil fields use the real network and clock.
type Config struct {
	CacheDir  string // empty to keep nothing
	Transport http.RoundTripper
	Now       func() time.Time
	Sleep     func(context.Context, time.Duration) error
	Warn      func(string)
}

// Client fetches and caches responses. It is safe for concurrent use.
type Client struct {
	cfg  Config
	http *http.Client

	mu          sync.Mutex
	next        map[string]time.Time // earliest start of the next request, by host
	unreachable map[string]bool      // hosts that gave no answer
	warned      map[string]bool      // messages already passed to Warn
}

// New returns a Client for cfg.
func New(cfg Config) *Client {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Sleep == nil {
		cfg.Sleep = sleep
	}
	if cfg.Warn == nil {
		cfg.Warn = func(string) {}
	}
	return &Client{
		cfg:         cfg,
		http:        &http.Client{Transport: cfg.Transport},
		next:        map[string]time.Time{},
		unreachable: map[string]bool{},
		warned:      map[string]bool{},
	}
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Options controls how a response is cached.
type Options[T any] struct {
	// TTL is how long a response received now stays fresh. It is stored with
	// the response, and the shorter one counts when the copy is used: one that
	// was saved while the data could still change does not become final later.
	TTL time.Duration
	// Complete reports whether a body has the expected data. Nil means always.
	Complete func(T) bool
	// IncompleteTTL is the TTL of incomplete bodies and of ErrNotFound. If it
	// is zero, there should be data, so they are neither kept nor used if they
	// were kept before.
	IncompleteTTL time.Duration
}

func (o Options[T]) complete(v T) bool { return o.Complete == nil || o.Complete(v) }

type entry struct {
	SavedAt time.Time       `json:"savedAt"`
	TTL     time.Duration   `json:"ttl"`
	URL     string          `json:"url"`
	Missing bool            `json:"missing"` // the API answered ErrNotFound
	Body    json.RawMessage `json:"body"`
}

// fresh reports whether e can be used without asking the API. An entry from
// the future was saved while the clock was wrong, so its age is unknown.
func (e entry) fresh(now time.Time, ttl time.Duration) bool {
	age := now.Sub(e.SavedAt)
	return age >= 0 && age < min(e.TTL, ttl)
}

// GetJSON returns the decoded body of rawURL, from the cache while it is fresh.
// If the API fails, or no longer has data that it had before, an expired copy
// is used with a warning.
func GetJSON[T any](ctx context.Context, c *Client, rawURL string, o Options[T]) (T, error) {
	var zero T
	path := c.cachePath(rawURL)
	cached, saved, hit := readCache[T](path)
	if o.IncompleteTTL == 0 && (saved.Missing || !o.complete(cached)) {
		hit = false
	}
	fromCache := func() (T, error) {
		if saved.Missing {
			return zero, notFound(rawURL)
		}
		return cached, nil
	}
	if hit && saved.fresh(c.cfg.Now(), o.TTL) {
		return fromCache()
	}

	u, err := url.Parse(rawURL)
	if err != nil {
		return zero, err
	}
	var v T
	body, err := c.download(ctx, u, hit)
	if err == nil {
		if e := json.Unmarshal(body, &v); e != nil {
			err = clierr.New(u.Host+" の応答を読み取れませんでした", "APIの仕様が変わった可能性があります。詳細: "+e.Error())
		}
	}
	missing := errors.Is(err, ErrNotFound)
	if err == nil && o.complete(v) {
		c.save(path, entry{TTL: o.TTL, URL: rawURL, Body: body})
		return v, nil
	}
	if err == nil || missing {
		if !hit || saved.Missing || !o.complete(cached) {
			if missing {
				body = []byte("null")
			}
			c.save(path, entry{TTL: o.IncompleteTTL, URL: rawURL, Missing: missing, Body: body})
			return v, err
		}
		err = errors.New(u.Host + " からデータが返りませんでした")
	}
	if !hit || ctx.Err() != nil {
		return zero, err
	}
	c.warn(fmt.Sprintf("%s。保存済みの古いデータを表示します", err))
	return fromCache()
}

// warn passes on each message once, since a command makes several requests that
// fail for the same reason.
func (c *Client) warn(message string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.warned[message] {
		c.warned[message] = true
		c.cfg.Warn(message)
	}
}

func notFound(rawURL string) error { return fmt.Errorf("%s: %w", rawURL, ErrNotFound) }

// save keeps e, unless it has no TTL or there is no cache. The cache only saves
// time, so a failure to write it is not an error.
func (c *Client) save(path string, e entry) {
	if path == "" || e.TTL == 0 {
		return
	}
	e.SavedAt = c.cfg.Now()
	_ = writeCache(path, e)
}

// cachePath returns the file for the response of rawURL, or "" without a cache.
func (c *Client) cachePath(rawURL string) string {
	if c.cfg.CacheDir == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(rawURL))
	return filepath.Join(c.cfg.CacheDir, hex.EncodeToString(sum[:])+".json")
}

func readCache[T any](path string) (v T, e entry, ok bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return v, e, false
	}
	if json.Unmarshal(data, &e) != nil || json.Unmarshal(e.Body, &v) != nil {
		var zero T
		return zero, entry{}, false
	}
	return v, e, true
}

// writeCache replaces path in one step, so that an interrupted run cannot
// leave half a file behind.
func writeCache(path string, e entry) error {
	data, err := json.Marshal(e)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "*.tmp")
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	// Windows cannot rename an open file.
	err = errors.Join(err, tmp.Close())
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

// download returns the body of u. With a saved copy at hand, it does not wait
// long for an answer, nor ask a host that already gave none.
func (c *Client) download(ctx context.Context, u *url.URL, saved bool) ([]byte, error) {
	unreachable := clierr.New(u.Host+" に接続できませんでした", "ネットワーク接続を確認してください")
	answerTimeout := requestTimeout
	if saved {
		if c.isUnreachable(u.Host) {
			return nil, unreachable
		}
		answerTimeout = savedTimeout
	}
	for attempt := 1; ; attempt++ {
		if err := c.waitTurn(ctx, u.Host); err != nil {
			return nil, err
		}
		status, header, body, err := c.request(ctx, u, answerTimeout)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			c.markUnreachable(u.Host)
			return nil, unreachable
		}
		switch {
		case status == http.StatusOK:
			return body, nil
		case status == http.StatusNotFound:
			return nil, notFound(u.String())
		case status == http.StatusTooManyRequests:
			wait := c.retryAfter(header)
			if attempt == maxAttempts || wait > maxRetryAfter {
				return nil, clierr.New(
					u.Host+" のレート制限に達しました",
					fmt.Sprintf("%d秒ほど待ってから、もう一度実行してください", int(math.Ceil(max(wait, maxRetryAfter).Seconds()))))
			}
			if err := c.cfg.Sleep(ctx, wait); err != nil {
				return nil, err
			}
		case u.Host == openF1Host && (status == http.StatusUnauthorized || status == http.StatusForbidden):
			return nil, clierr.New(
				"OpenF1 のデータを無料枠で取得できませんでした",
				"セッション中は有料です。セッション終了の30分後以降に、もう一度実行してください")
		default:
			return nil, clierr.New(fmt.Sprintf("%s がエラーを返しました(HTTP %d)", u.Host, status), "時間をおいて、もう一度実行してください")
		}
	}
}

func (c *Client) isUnreachable(host string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.unreachable[host]
}

func (c *Client) markUnreachable(host string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.unreachable[host] = true
}

// request sends one request. It gives up if the answer does not begin within
// answerTimeout. Large answers may take longer to arrive.
func (c *Client) request(ctx context.Context, u *url.URL, answerTimeout time.Duration) (int, http.Header, []byte, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	noAnswer := time.AfterFunc(answerTimeout, cancel)
	defer noAnswer.Stop()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return 0, nil, nil, err
	}
	req.Header.Set("User-Agent", "f1-cli")
	res, err := c.http.Do(req)
	if err != nil {
		return 0, nil, nil, err
	}
	noAnswer.Stop()
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	return res.StatusCode, res.Header, body, err
}

// waitTurn books the next free start time for host and sleeps until then.
func (c *Client) waitTurn(ctx context.Context, host string) error {
	c.mu.Lock()
	now := c.cfg.Now()
	start := c.next[host]
	if start.Before(now) {
		start = now
	}
	c.next[host] = start.Add(minInterval[host])
	c.mu.Unlock()

	if wait := start.Sub(now); wait > 0 {
		return c.cfg.Sleep(ctx, wait)
	}
	return ctx.Err()
}

func (c *Client) retryAfter(h http.Header) time.Duration {
	value := h.Get("Retry-After")
	if s, err := strconv.Atoi(value); err == nil && s >= 0 {
		return time.Duration(s) * time.Second
	}
	if t, err := http.ParseTime(value); err == nil {
		return max(t.Sub(c.cfg.Now()), 0)
	}
	return defaultRetryAfter
}
