package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// DefaultAPIURL is GitHub.com's REST API.
const DefaultAPIURL = "https://api.github.com"

// maxResponseBytes caps one API answer. A page of 100 branches or pull
// requests is well under 1 MiB.
const maxResponseBytes = 4 << 20

// maxCached caps the conditional-request cache per client.
const maxCached = 2000

// Client calls GitHub's REST API with one source's token. It keeps each
// answer with its ETag and asks again with If-None-Match, so an unchanged
// answer is a 304 that GitHub doesn't count against the rate limit.
type Client struct {
	base  *url.URL
	token string
	http  *http.Client

	mu    sync.Mutex
	cache map[string]cached

	rateRemaining atomic.Int64 // -1 until GitHub has said
	rateLimit     atomic.Int64 // X-RateLimit-Limit, -1 until GitHub has said
}

type cached struct {
	etag string
	body []byte
	link string
}

// NewClient makes a client for apiURL (DefaultAPIURL when empty).
func NewClient(apiURL, token string, hc *http.Client) (*Client, error) {
	if apiURL == "" {
		apiURL = DefaultAPIURL
	}
	base, err := url.Parse(strings.TrimSuffix(apiURL, "/"))
	if err != nil || (base.Scheme != "https" && base.Scheme != "http") || base.Host == "" {
		return nil, fmt.Errorf("GITHUB_API_URL %q isn't an http(s) URL", apiURL)
	}
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	c := &Client{base: base, token: token, http: hc, cache: map[string]cached{}}
	c.rateRemaining.Store(-1)
	c.rateLimit.Store(-1)
	return c, nil
}

// RateLimit is GitHub's X-RateLimit-Limit (requests an hour) from the last answer, or -1.
func (c *Client) RateLimit() int64 { return c.rateLimit.Load() }

// RateRemaining is GitHub's X-RateLimit-Remaining from the last answer, or -1.
func (c *Client) RateRemaining() int64 { return c.rateRemaining.Load() }

// Counts is one caller's share of a client's calls. A client serves every
// repository of its source, and syncs of different repositories run at the
// same time, so per-sync figures are counted here rather than taken from the
// client's totals.
type Counts struct {
	requests    atomic.Int64
	notModified atomic.Int64
}

// Requests is how many calls were made under these counts.
func (n *Counts) Requests() int64 { return n.requests.Load() }

// NotModified is how many of them GitHub answered 304.
func (n *Counts) NotModified() int64 { return n.notModified.Load() }

type countsKey struct{}

// WithCounts returns a context whose calls are also added to the returned Counts.
func WithCounts(ctx context.Context) (context.Context, *Counts) {
	n := &Counts{}
	return context.WithValue(ctx, countsKey{}, n), n
}

// APIError is an answer GitHub refused. Its message never holds the token.
type APIError struct {
	Status  int
	Path    string
	Message string
}

func (e *APIError) Error() string {
	switch {
	case e.Status == http.StatusUnauthorized:
		return "GitHub refused the token (401): it has expired or been revoked"
	case e.Status == http.StatusForbidden && strings.Contains(strings.ToLower(e.Message), "rate limit"):
		return "GitHub's rate limit is used up (403); the next sync will try again"
	case e.Status == http.StatusNotFound:
		return fmt.Sprintf("GitHub says %s doesn't exist (404), or the token can't see it", e.Path)
	}
	return fmt.Sprintf("GitHub answered %d for %s: %s", e.Status, e.Path, e.Message)
}

// download fetches a file the API redirects to its storage (an artifact's
// zip), at most limit bytes. The token goes to the API host only: a redirect
// to any other host is followed without it, and only over https (http too
// when the API itself is http, for tests and dev mode).
func (c *Client) download(ctx context.Context, path string, limit int64) ([]byte, error) {
	u, err := c.resolve(path)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "kintsugi-portal")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	if counts, _ := ctx.Value(countsKey{}).(*Counts); counts != nil {
		counts.requests.Add(1)
	}
	hc := *c.http
	hc.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if len(via) >= 3 {
			return errors.New("too many redirects")
		}
		if next.URL.Scheme != "https" && next.URL.Scheme != c.base.Scheme {
			return fmt.Errorf("redirected to a %s URL", next.URL.Scheme)
		}
		if next.URL.Host != c.base.Host {
			next.Header.Del("Authorization")
		}
		return nil
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("GitHub %s: %w", u.Path, scrub(err, c.token))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, &APIError{Status: resp.StatusCode, Path: u.Path, Message: "download failed"}
	}
	if resp.ContentLength > limit {
		return nil, fmt.Errorf("GitHub %s: %d bytes, more than %d", u.Path, resp.ContentLength, limit)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("GitHub %s: %w", u.Path, scrub(err, c.token))
	}
	if int64(len(body)) > limit {
		return nil, fmt.Errorf("GitHub %s: more than %d bytes", u.Path, limit)
	}
	return body, nil
}

// IsNotFound reports whether err is GitHub's 404.
func IsNotFound(err error) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.Status == http.StatusNotFound
}

// get fetches one page into v and returns the next page's path ("" when none).
func (c *Client) get(ctx context.Context, path string, v any) (string, error) {
	u, err := c.resolve(path)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "kintsugi-portal")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	key := u.RequestURI()
	c.mu.Lock()
	prev, havePrev := c.cache[key]
	c.mu.Unlock()
	if havePrev {
		req.Header.Set("If-None-Match", prev.etag)
	}

	counts, _ := ctx.Value(countsKey{}).(*Counts)
	if counts != nil {
		counts.requests.Add(1)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("GitHub %s: %w", u.Path, scrub(err, c.token))
	}
	defer resp.Body.Close()
	if n, err := strconv.ParseInt(resp.Header.Get("X-RateLimit-Remaining"), 10, 64); err == nil {
		c.rateRemaining.Store(n)
	}
	if n, err := strconv.ParseInt(resp.Header.Get("X-RateLimit-Limit"), 10, 64); err == nil {
		c.rateLimit.Store(n)
	}
	if resp.StatusCode == http.StatusNotModified && havePrev {
		if counts != nil {
			counts.notModified.Add(1)
		}
		return prev.link, json.Unmarshal(prev.body, v)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return "", fmt.Errorf("GitHub %s: %w", u.Path, err)
	}
	if len(body) > maxResponseBytes {
		return "", fmt.Errorf("GitHub %s: answer larger than %d MiB", u.Path, maxResponseBytes>>20)
	}
	if resp.StatusCode != http.StatusOK {
		var msg struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(body, &msg)
		return "", &APIError{Status: resp.StatusCode, Path: u.Path, Message: truncate(msg.Message, 200)}
	}
	next := nextLink(resp.Header.Get("Link"))
	if err := json.Unmarshal(body, v); err != nil {
		return "", fmt.Errorf("GitHub %s: %w", u.Path, err)
	}
	if etag := resp.Header.Get("ETag"); etag != "" {
		c.mu.Lock()
		if len(c.cache) >= maxCached {
			clear(c.cache) // crude, but bounded; the next sync refills it
		}
		c.cache[key] = cached{etag: etag, body: body, link: next}
		c.mu.Unlock()
	}
	return next, nil
}

// getAll follows the Link header through at most maxPages pages, calling
// each with the page decoded into a fresh T.
func getAll[T any](ctx context.Context, c *Client, path string, maxPages int, each func([]T) (more bool)) error {
	for page := 0; path != "" && page < maxPages; page++ {
		var items []T
		next, err := c.get(ctx, path, &items)
		if err != nil {
			return err
		}
		if !each(items) {
			return nil
		}
		path = next
	}
	return nil
}

// resolve turns a path (or a full next-page URL GitHub gave) into a URL on
// the API's host; anything pointing elsewhere is refused.
func (c *Client) resolve(path string) (*url.URL, error) {
	ref, err := url.Parse(path)
	if err != nil {
		return nil, fmt.Errorf("GitHub path %q: %w", path, err)
	}
	if ref.IsAbs() {
		if ref.Scheme != c.base.Scheme || ref.Host != c.base.Host {
			return nil, fmt.Errorf("GitHub sent a link to another host (%s)", ref.Host)
		}
		return ref, nil
	}
	u := *c.base
	u.Path = strings.TrimSuffix(c.base.Path, "/") + "/" + strings.TrimPrefix(ref.Path, "/")
	u.RawPath = ""
	if ref.RawPath != "" {
		u.RawPath = strings.TrimSuffix(c.base.EscapedPath(), "/") + "/" + strings.TrimPrefix(ref.RawPath, "/")
	}
	u.RawQuery = ref.RawQuery
	return &u, nil
}

var linkNextRe = regexp.MustCompile(`<([^>]+)>;\s*rel="next"`)

func nextLink(h string) string {
	if m := linkNextRe.FindStringSubmatch(h); m != nil {
		return m[1]
	}
	return ""
}

// scrub removes the token from an error's text, in case a transport ever
// echoes a header.
func scrub(err error, token string) error {
	if token == "" || !strings.Contains(err.Error(), token) {
		return err
	}
	return errors.New(strings.ReplaceAll(err.Error(), token, "[token]"))
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && !utf8RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "…"
}

func utf8RuneStart(b byte) bool { return b&0xC0 != 0x80 }

// escapeRef escapes a branch name for a URL path, keeping its slashes
// (GitHub's compare endpoint reads "feature/x" as written).
func escapeRef(ref string) string {
	parts := strings.Split(ref, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/")
}
