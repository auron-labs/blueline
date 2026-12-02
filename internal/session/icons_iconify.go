package session

// icons_iconify.go loads the Iconify artwork a design uses. Lookup and
// rendering never fetch: this scan runs deliberately, reads the user's cache,
// fetches misses from Iconify's fixed public API, and invalidates the design
// when artwork arrives. Only the validated prefix and name are sent.

import (
	"blueline/internal/appdata"
	"blueline/internal/icons"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/auron-labs/mygo-framework/v2/httpclient"
	"github.com/auron-labs/mygo-framework/v2/logging"
	"github.com/go-resty/resty/v2"
)

// IconifyAPI is the public API root; tests point it at a local server.
var IconifyAPI = "https://api.iconify.design"

const (
	maxIconifySVGBytes      = 512 << 10
	iconifyFetchTimeout     = 10 * time.Second
	iconifyFetchConcurrency = 4
)

// iconifyRetryAfter is how long a transient failure is left alone in this run.
var iconifyRetryAfter = time.Minute

var errIconifyNotServed = errors.New("not available on Iconify")

type iconifyAttempt struct {
	done     chan struct{}
	success  bool
	notFound bool
	problem  string
	at       time.Time
}

var iconifyAttempts = struct {
	sync.Mutex
	byName map[string]*iconifyAttempt
}{byName: map[string]*iconifyAttempt{}}

func iconifyAttemptActive(a *iconifyAttempt) bool {
	select {
	case <-a.done:
		return false
	default:
		return true
	}
}

// claimIconify returns the attempt for name. owner means the caller must run
// it; waiting means it is already in flight and the caller should wait for it.
func claimIconify(name string) (attempt *iconifyAttempt, owner, waiting bool) {
	iconifyAttempts.Lock()
	defer iconifyAttempts.Unlock()
	if prev := iconifyAttempts.byName[name]; prev != nil {
		if iconifyAttemptActive(prev) {
			return prev, false, true
		}
		if prev.notFound || !prev.success && time.Since(prev.at) < iconifyRetryAfter {
			return prev, false, false
		}
	}
	attempt = &iconifyAttempt{done: make(chan struct{})}
	iconifyAttempts.byName[name] = attempt
	icons.StartIconifyLoad(name)
	return attempt, true, false
}

func finishIconifyAttempt(name string, attempt *iconifyAttempt, err error) {
	iconifyAttempts.Lock()
	defer iconifyAttempts.Unlock()
	attempt.at = time.Now()
	attempt.success = err == nil
	attempt.notFound = errors.Is(err, errIconifyNotServed)
	if err != nil {
		attempt.problem = err.Error()
	}
	close(attempt.done)
	// Keep the map entry: it deduplicates 404s and backs off transient failures.
	iconifyAttempts.byName[name] = attempt
}

func iconifyCachePath(name string) (string, error) {
	prefix, icon, ok := strings.Cut(name, ":")
	if !ok {
		return "", errors.New("invalid Iconify icon name")
	}
	base, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("find user cache: %w", err)
	}
	return filepath.Join(base, "blueline", "iconify", prefix, icon+".svg"), nil
}

// loadCachedIconify reads a cached response into memory. Corrupt or unusable
// cache entries are treated as misses and replaced by the fetch.
func loadCachedIconify(name string) bool {
	path, err := iconifyCachePath(name)
	if err != nil {
		return false
	}
	data, err := os.ReadFile(path) //nolint:gosec // G304: the path is built from a validated icon name under the user cache
	if err != nil || len(data) == 0 || len(data) > maxIconifySVGBytes {
		return false
	}
	return icons.StoreIconifySVG(name, data) == nil
}

func writeCachedIconify(name string, data []byte) {
	path, err := iconifyCachePath(name)
	if err != nil {
		logging.ReportUnexpected(context.Background(), slog.Default(), "writeCachedIconify", "session", err)
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil { //nolint:gosec // G301: a cache folder in the user's cache directory gets ordinary permissions
		logging.ReportUnexpected(context.Background(), slog.Default(), "writeCachedIconify", "session", fmt.Errorf("create icon cache: %w", err))
		return
	}
	if err := appdata.WriteFileAtomic(path, data, 0o644); err != nil {
		logging.ReportUnexpected(context.Background(), slog.Default(), "writeCachedIconify", "session", fmt.Errorf("write icon cache: %w", err))
	}
}

func iconifyGet(ctx context.Context, rawURL string) ([]byte, error) {
	resp, err := webClient.Request(ctx, "iconify.icon").
		SetHeader("Accept", "image/svg+xml").
		SetResponseBodyLimit(maxIconifySVGBytes).
		Get(rawURL)
	if errors.Is(err, resty.ErrResponseBodyTooLarge) {
		return nil, fmt.Errorf("%s: %w", rawURL, errTooLarge)
	}
	if err != nil {
		var status *httpclient.ResponseError
		if errors.As(err, &status) && status.StatusCode == http.StatusNotFound {
			return nil, errIconifyNotServed
		}
		return nil, fmt.Errorf("%s: %w", rawURL, err)
	}
	return resp.Body(), nil
}

func downloadIconify(name string) error {
	prefix, icon, _ := strings.Cut(name, ":")
	rawURL := fmt.Sprintf("%s/%s/%s.svg", strings.TrimRight(IconifyAPI, "/"), prefix, icon)
	ctx, cancel := context.WithTimeout(context.Background(), iconifyFetchTimeout)
	defer cancel()
	data, err := iconifyGet(ctx, rawURL)
	if err != nil {
		return err
	}
	if err := icons.StoreIconifySVG(name, data); err != nil {
		return err
	}
	writeCachedIconify(name, data)
	return nil
}

type pendingIconify struct {
	name    string
	attempt *iconifyAttempt
	owner   bool
}

// LoadMissingIconifyIcons loads the design's Iconify artwork, completing
// before it returns. It is suitable for command-line and headless paths.
func (s *Session) LoadMissingIconifyIcons() {
	if fetch, arrived := s.IconifyLoad(); fetch != nil {
		fetch()
		arrived()
	}
}

// IconifyLoad reads the design's cached Iconify artwork and returns the steps
// that fetch and then apply the rest, or nil when nothing needs the network.
// Reading the layout and cache is synchronous; fetch must run off the UI
// thread and arrived back on it.
func (s *Session) IconifyLoad() (fetch, arrived func()) {
	s.Layout()
	return s.IconifyNamesLoad(s.iconifyIcons)
}

// IconifyNamesLoad is IconifyLoad for valid Iconify names the design need not
// use, such as icon search results.
func (s *Session) IconifyNamesLoad(names []string) (fetch, arrived func()) {
	if len(names) == 0 {
		return nil, nil
	}
	var pending []pendingIconify
	cached := false
	for _, name := range names {
		status := icons.IconifyStatusOf(name)
		if status.State == icons.IconifyReady || status.State == icons.IconifyMissing {
			continue
		}
		if loadCachedIconify(name) {
			cached = true
			continue
		}
		attempt, owner, waiting := claimIconify(name)
		if owner || waiting {
			pending = append(pending, pendingIconify{name: name, attempt: attempt, owner: owner})
		}
	}
	if cached {
		s.InvalidateLayout()
		s.Redraw()
	}
	if len(pending) == 0 {
		return nil, nil
	}
	fetch = func() {
		// Finish every owned request before waiting on another session's. Two
		// designs can scan the same icons in opposite orders; waiting first could
		// otherwise deadlock them. Owned requests run together because a headless
		// load of several uncached icons must not cost one network timeout each.
		var owned []pendingIconify
		for _, p := range pending {
			if p.owner {
				owned = append(owned, p)
			}
		}
		if len(owned) > 0 {
			jobs := make(chan pendingIconify, len(owned))
			var wg sync.WaitGroup
			for range min(iconifyFetchConcurrency, len(owned)) {
				wg.Add(1)
				go func() {
					defer wg.Done()
					for p := range jobs {
						err := downloadIconify(p.name)
						if errors.Is(err, errIconifyNotServed) {
							icons.FailIconifyLoad(p.name, similarIconify(p.name), true)
						} else if err != nil {
							icons.FailIconifyLoad(p.name, err.Error(), false)
						}
						finishIconifyAttempt(p.name, p.attempt, err)
					}
				}()
			}
			for _, p := range owned {
				jobs <- p
			}
			close(jobs)
			wg.Wait()
		}
		for _, p := range pending {
			if !p.owner {
				<-p.attempt.done
			}
		}
	}
	arrived = func() {
		var failures []string
		for _, p := range pending {
			<-p.attempt.done
			if !p.attempt.success && !p.attempt.notFound {
				failures = append(failures, fmt.Sprintf("%s: %s", p.name, p.attempt.problem))
			}
		}
		// Ready, missing and failed are all check states; even a failure replaces
		// "still loading" in findings and inspector copy.
		s.InvalidateLayout()
		s.Redraw()
		if len(failures) > 0 {
			s.Status = "Could not load Iconify icons: " + strings.Join(failures, "; ")
			s.Redraw()
		}
	}
	return fetch, arrived
}

// SearchIconify returns up to limit icon names in the prefix set that match
// query, best first, without the prefix.
func SearchIconify(ctx context.Context, prefix, query string, limit int) ([]string, error) {
	// The API refuses limits below 32.
	params := url.Values{"query": {query}, "prefix": {prefix}, "limit": {strconv.Itoa(max(limit, 32))}}
	resp, err := webClient.Request(ctx, "iconify.search").
		SetResponseBodyLimit(maxIconifySVGBytes).
		Get(strings.TrimRight(IconifyAPI, "/") + "/search?" + params.Encode())
	if err != nil {
		return nil, fmt.Errorf("search Iconify: %w", err)
	}
	var result struct {
		Icons []string `json:"icons"`
	}
	if err := json.Unmarshal(resp.Body(), &result); err != nil {
		return nil, fmt.Errorf("search Iconify: %w", err)
	}
	var names []string
	for _, full := range result.Icons {
		name, ok := icons.ParseIconifyName(full)
		set, icon, _ := strings.Cut(name, ":")
		if !ok || set != prefix {
			continue
		}
		names = append(names, icon)
		if len(names) == limit {
			break
		}
	}
	return names, nil
}

// similarIconify suggests names in the set of an icon Iconify does not serve,
// trying the name's first word when the whole name finds none. It returns ""
// when there are no suggestions or the search fails.
func similarIconify(name string) string {
	prefix, icon, _ := strings.Cut(name, ":")
	ctx, cancel := context.WithTimeout(context.Background(), iconifyFetchTimeout)
	defer cancel()
	similar, err := SearchIconify(ctx, prefix, strings.ReplaceAll(icon, "-", " "), 3)
	if err == nil && len(similar) == 0 {
		first, _, _ := strings.Cut(icon, "-")
		similar, err = SearchIconify(ctx, prefix, first, 3)
	}
	if err != nil || len(similar) == 0 {
		return ""
	}
	return "similar: " + strings.Join(similar, ", ")
}
