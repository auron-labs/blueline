package icons

// iconify_fetch.go loads Iconify artwork into memory: from the user's cache,
// else from Iconify's fixed public API. Only the validated prefix and name are
// sent. Lookup and rendering never fetch; callers load deliberately.

import (
	"blueline/internal/appdata"
	"blueline/internal/atomicfile"
	"blueline/internal/webfetch"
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

	"github.com/auron-labs/mygo/framework/logging"
	"golang.org/x/sync/errgroup"
	"golang.org/x/sync/singleflight"
)

// IconifyAPI is the public API root; tests point it at a local server.
var IconifyAPI = "https://api.iconify.design"

const (
	maxIconifySVGBytes      = 512 << 10
	iconifyFetchTimeout     = 10 * time.Second
	iconifyFetchConcurrency = 4
	// iconifyRetryAfter is how long a transient failure is left alone in this run.
	iconifyRetryAfter = time.Minute
)

var errIconifyNotServed = errors.New("not available on Iconify")

// iconifyFetches joins loads of one icon from several designs into one request.
var iconifyFetches singleflight.Group

// LoadIconify loads the artwork of valid Iconify names that is not in memory
// yet: from the user's cache now, and from Iconify when the returned fetch
// runs. fetch is nil when nothing needs the network; it blocks, and returns
// the icons that could not be loaded, leaving out those Iconify has no icon
// for. cached reports whether any artwork came from the cache.
func LoadIconify(names []string) (fetch func() error, cached bool) {
	var pending []string
	for _, name := range names {
		if !iconifyWanted(name) {
			continue
		}
		if loadCachedIconify(name) {
			cached = true
			continue
		}
		startIconifyLoad(name)
		pending = append(pending, name)
	}
	if len(pending) == 0 {
		return nil, cached
	}
	return func() error {
		var mu sync.Mutex
		var failures []string
		// Several uncached icons must not cost one network timeout each.
		var g errgroup.Group
		g.SetLimit(iconifyFetchConcurrency)
		for _, name := range pending {
			g.Go(func() error {
				if err := fetchIconify(name); err != nil {
					mu.Lock()
					failures = append(failures, fmt.Sprintf("%s: %v", name, err))
					mu.Unlock()
				}
				return nil
			})
		}
		_ = g.Wait()
		if len(failures) > 0 {
			return errors.New(strings.Join(failures, "; "))
		}
		return nil
	}, cached
}

// iconifyWanted reports whether a load should try name: it is not in memory,
// Iconify has not said it lacks it, and it did not just fail.
func iconifyWanted(name string) bool {
	entry := iconifyEntryOf(name)
	switch entry.state {
	case IconifyReady, IconifyMissing:
		return false
	case IconifyFailed:
		return time.Since(entry.at) >= iconifyRetryAfter
	case IconifyUnloaded, IconifyLoading:
	}
	return true
}

// fetchIconify downloads one icon, joining a download of it already under way,
// and records the outcome. It returns why a failed icon could not be loaded.
func fetchIconify(name string) error {
	_, err, _ := iconifyFetches.Do(name, func() (any, error) { return nil, settleIconify(name) })
	return err //nolint:wrapcheck // the error already names what failed
}

func settleIconify(name string) error {
	// Another design may have finished loading it since this load began.
	if !iconifyWanted(name) {
		if entry := iconifyEntryOf(name); entry.state == IconifyFailed {
			return errors.New(entry.problem)
		}
		return nil
	}
	err := downloadIconify(name)
	switch {
	case errors.Is(err, errIconifyNotServed):
		failIconifyLoad(name, similarIconify(name), true)
		return nil
	case err != nil:
		failIconifyLoad(name, err.Error(), false)
	}
	return err
}

func iconifyCachePath(name string) (string, error) {
	prefix, icon, ok := strings.Cut(name, ":")
	if !ok {
		return "", errors.New("invalid Iconify icon name")
	}
	base, err := appdata.CacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "iconify", prefix, icon+".svg"), nil
}

// loadCachedIconify reads a cached response into memory. Corrupt or unusable
// cache entries are misses that the fetch replaces.
func loadCachedIconify(name string) bool {
	path, err := iconifyCachePath(name)
	if err != nil {
		slog.Warn("iconify cache", "error", err)
		return false
	}
	data, err := os.ReadFile(path) //nolint:gosec // G304: the path is built from a validated icon name under the user cache
	if errors.Is(err, os.ErrNotExist) {
		return false
	}
	if err == nil && len(data) > maxIconifySVGBytes {
		err = webfetch.ErrTooLarge
	}
	if err == nil {
		err = StoreIconifySVG(name, data)
	}
	if err != nil {
		slog.Warn("iconify cache entry unusable", "icon", name, "error", err)
		return false
	}
	return true
}

func writeCachedIconify(name string, data []byte) {
	report := func(err error) {
		logging.ReportUnexpected(context.Background(), slog.Default(), "writeCachedIconify", "icons", err)
	}
	path, err := iconifyCachePath(name)
	if err != nil {
		report(err)
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil { //nolint:gosec // G301: a cache folder in the user's cache directory gets ordinary permissions
		report(fmt.Errorf("create icon cache: %w", err))
		return
	}
	if err := atomicfile.WriteFile(path, data, 0o644); err != nil {
		report(fmt.Errorf("write icon cache: %w", err))
	}
}

func downloadIconify(name string) error {
	prefix, icon, _ := strings.Cut(name, ":")
	rawURL := fmt.Sprintf("%s/%s/%s.svg", strings.TrimRight(IconifyAPI, "/"), prefix, icon)
	ctx, cancel := context.WithTimeout(context.Background(), iconifyFetchTimeout)
	defer cancel()
	resp, err := webfetch.Get(ctx, "iconify.icon", rawURL, maxIconifySVGBytes, map[string]string{"Accept": "image/svg+xml"})
	if webfetch.Status(err) == http.StatusNotFound {
		return errIconifyNotServed
	}
	if err != nil {
		return err
	}
	if err := StoreIconifySVG(name, resp.Body); err != nil {
		return err
	}
	writeCachedIconify(name, resp.Body)
	return nil
}

// SearchIconify returns up to limit icon names in the prefix set that match
// query, best first, without the prefix.
func SearchIconify(ctx context.Context, prefix, query string, limit int) ([]string, error) {
	// The API refuses limits below 32.
	params := url.Values{"query": {query}, "prefix": {prefix}, "limit": {strconv.Itoa(max(limit, 32))}}
	resp, err := webfetch.Get(ctx, "iconify.search", strings.TrimRight(IconifyAPI, "/")+"/search?"+params.Encode(), maxIconifySVGBytes, nil)
	if err != nil {
		return nil, fmt.Errorf("search Iconify: %w", err)
	}
	var result struct {
		Icons []string `json:"icons"`
	}
	if err := json.Unmarshal(resp.Body, &result); err != nil {
		return nil, fmt.Errorf("search Iconify: %w", err)
	}
	var names []string
	for _, full := range result.Icons {
		name, ok := ParseIconifyName(full)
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
