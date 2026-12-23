package fonts

// google.go fetches families a design uses and the machine lacks from Google
// Fonts, keeps them in the user's cache and registers them with the text
// engine. Only the family name and the faces used are sent. A family that
// cannot be fetched keeps its fallback rendering.

import (
	"blueline/internal/appdata"
	"blueline/internal/atomicfile"
	"blueline/internal/webfetch"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/auron-labs/mygo/framework/logging"
	"github.com/tdewolff/parse/v2"
	"github.com/tdewolff/parse/v2/css"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/sync/singleflight"
)

// GoogleFontsCSS is the Google Fonts CSS2 endpoint; tests point it at a local
// server.
var GoogleFontsCSS = "https://fonts.googleapis.com/css2"

var errNotServed = errors.New("not available on Google Fonts")

const (
	maxFontCSSBytes  = 1 << 20
	maxFontFileBytes = 32 << 20
	// retryAfter is how long a face that failed to load is left alone before
	// it is tried again, so a moment offline does not cost the font for the
	// rest of the run.
	retryAfter = 5 * time.Minute
)

// Face is one weight and slant of a family.
type Face struct {
	Weight int
	Italic bool
}

func (f Face) fileName() string {
	if f.Italic {
		return strconv.Itoa(f.Weight) + "i.ttf"
	}
	return strconv.Itoa(f.Weight) + ".ttf"
}

// attempt is this run's last request for one face. A face that was answered,
// or that Google Fonts does not serve, is never asked for again.
type attempt struct {
	at  time.Time
	err error
}

var (
	attemptsMu sync.Mutex
	attempts   = map[string]attempt{}
	fetches    singleflight.Group
	// cachedFiles are the cache files registered with the text engine.
	cachedFiles sync.Map
	// downloaded are the families registered from the cache, by lowercased name.
	downloaded sync.Map
)

func faceKey(family string, f Face) string { return strings.ToLower(family) + "/" + f.fileName() }

// Downloaded reports whether faces of family were registered from the cache,
// which may still lack faces a later design uses.
func Downloaded(family string) bool {
	_, ok := downloaded.Load(strings.ToLower(family))
	return ok
}

func cacheDir(family string) (string, error) {
	base, err := appdata.CacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "fonts", strings.ToLower(url.PathEscape(family))), nil
}

// RegisterCached registers the cached faces of family not registered yet and
// reports whether there were any. It returns the first face that failed.
func RegisterCached(family string) (registered bool, firstErr error) {
	dir, err := cacheDir(family)
	if err != nil {
		return false, err
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.ttf"))
	if err != nil {
		return false, fmt.Errorf("list cached fonts: %w", err)
	}
	for _, file := range files {
		if _, done := cachedFiles.Load(file); done {
			continue
		}
		data, err := os.ReadFile(file) //nolint:gosec // G304: file comes from the font cache's own glob
		if err == nil {
			err = register(data, family)
		}
		if err != nil {
			logging.ReportUnexpected(context.Background(), slog.Default(), "fonts.RegisterCached", "fonts", fmt.Errorf("%s: %w", file, err))
			if firstErr == nil {
				firstErr = fmt.Errorf("%s: %w", filepath.Base(file), err)
			}
			continue
		}
		cachedFiles.Store(file, true)
		downloaded.Store(strings.ToLower(family), true)
		registered = true
	}
	return registered, firstErr
}

// Fetch returns the step that downloads the faces of family that are neither
// in the cache nor settled by an earlier request in this run, or nil when there
// are none. The step blocks; a family Google Fonts does not serve is an
// answer, reported but not logged as a fault.
func Fetch(family string, faces []Face) (func() error, error) {
	dir, err := cacheDir(family)
	if err != nil {
		return nil, err
	}
	var wanted []Face
	attemptsMu.Lock()
	for _, face := range faces {
		if _, err := os.Stat(filepath.Join(dir, face.fileName())); err == nil {
			continue
		}
		if prev, tried := attempts[faceKey(family, face)]; tried &&
			(prev.err == nil || errors.Is(prev.err, errNotServed) || time.Since(prev.at) < retryAfter) {
			continue
		}
		wanted = append(wanted, face)
	}
	attemptsMu.Unlock()
	if len(wanted) == 0 {
		return nil, nil //nolint:nilnil // nothing to fetch is not a failure
	}
	slices.SortFunc(wanted, func(a, b Face) int {
		if a.Italic != b.Italic {
			if a.Italic {
				return 1
			}
			return -1
		}
		return a.Weight - b.Weight
	})
	return func() error {
		key := strings.ToLower(family) + ":" + facesSpec(wanted)
		_, err, _ := fetches.Do(key, func() (any, error) {
			err := download(dir, family, wanted)
			attemptsMu.Lock()
			for _, face := range wanted {
				attempts[faceKey(family, face)] = attempt{at: time.Now(), err: err}
			}
			attemptsMu.Unlock()
			if errors.Is(err, errNotServed) {
				slog.Warn("font not fetched", "family", family, "error", err)
			} else if err != nil {
				logging.ReportUnexpected(context.Background(), slog.Default(), "fonts.Fetch", "fonts", fmt.Errorf("%s: %w", family, err))
			}
			return nil, err
		})
		if err != nil {
			return fmt.Errorf("%s: %w", family, err)
		}
		return nil
	}, nil
}

func download(dir, family string, faces []Face) error {
	ctx := context.Background()
	css, err := fetchCSS(ctx, family, faces)
	if errors.Is(err, errNotServed) {
		// A weight Google lacks fails the whole request; settle for the default.
		css, err = fetchCSS(ctx, family, nil)
	}
	if err != nil {
		return err
	}
	sources := parseFontFaces(css)
	if len(sources) == 0 {
		return fmt.Errorf("no font files in the response for %s", family)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // G301: the font cache is meant to be readable
		return fmt.Errorf("create font cache dir: %w", err)
	}
	for face, src := range sources {
		data, err := get(ctx, "fonts.file", src, maxFontFileBytes)
		if err != nil {
			return err
		}
		if _, err := sfnt.Parse(data); err != nil {
			return fmt.Errorf("%s: not a usable font: %w", src, err)
		}
		if err := atomicfile.WriteFile(filepath.Join(dir, face.fileName()), data, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// facesSpec is the CSS2 API's axis list for sorted faces, such as
// "ital,wght@0,400;1,700".
func facesSpec(faces []Face) string {
	italics := slices.ContainsFunc(faces, func(f Face) bool { return f.Italic })
	spec := make([]string, 0, len(faces))
	for _, f := range faces {
		axis := strconv.Itoa(f.Weight)
		switch {
		case f.Italic:
			axis = "1," + axis
		case italics:
			axis = "0," + axis
		}
		spec = append(spec, axis)
	}
	if italics {
		return "ital,wght@" + strings.Join(spec, ";")
	}
	return "wght@" + strings.Join(spec, ";")
}

// fetchCSS asks the CSS2 API for sorted faces of family, or for its default
// face when there are none.
func fetchCSS(ctx context.Context, family string, faces []Face) (string, error) {
	query := "family=" + url.QueryEscape(family)
	if len(faces) > 0 {
		query += ":" + facesSpec(faces)
	}
	data, err := get(ctx, "fonts.css", GoogleFontsCSS+"?"+query, maxFontCSSBytes)
	return string(data), err
}

// header's legacy User-Agent makes Google Fonts answer with TrueType files,
// which the text engine loads.
var header = map[string]string{"User-Agent": "Mozilla/4.0", "Accept": "*/*"}

// get fetches from Google Fonts, where 400 and 404 mean it does not have what
// was asked for.
func get(ctx context.Context, operation, rawURL string, limit int) ([]byte, error) {
	resp, err := webfetch.Get(ctx, operation, rawURL, limit, header)
	if status := webfetch.Status(err); status == http.StatusBadRequest || status == http.StatusNotFound {
		return nil, errNotServed
	}
	return resp.Body, err
}

// parseFontFaces reads the source URL of each face from @font-face rules. A
// face listed twice keeps its last source.
func parseFontFaces(stylesheet string) map[Face]string {
	sources := map[Face]string{}
	p := css.NewParser(parse.NewInputString(stylesheet), false)
	inFace := false
	var face Face
	var src string
	for {
		gt, _, data := p.Next()
		switch gt { //nolint:exhaustive // only @font-face rules and their declarations matter
		case css.ErrorGrammar:
			return sources
		case css.BeginAtRuleGrammar:
			inFace = strings.EqualFold(string(data), "@font-face")
			face, src = Face{Weight: 400}, ""
		case css.EndAtRuleGrammar:
			if inFace && src != "" {
				sources[face] = src
			}
			inFace = false
		case css.DeclarationGrammar:
			if !inFace {
				continue
			}
			values := p.Values()
			if len(values) == 0 {
				continue
			}
			switch strings.ToLower(string(data)) {
			case "font-weight":
				if w, err := strconv.Atoi(string(values[0].Data)); err == nil {
					face.Weight = w
				}
			case "font-style":
				style := strings.ToLower(string(values[0].Data))
				face.Italic = style == "italic" || style == "oblique"
			case "src":
				for _, v := range values {
					if v.TokenType == css.URLToken {
						src = cssURL(string(v.Data))
						break
					}
				}
			}
		}
	}
}

// cssURL is the address inside a url() token.
func cssURL(token string) string {
	inner := strings.TrimSuffix(strings.TrimPrefix(token, "url("), ")")
	return unquote(strings.TrimSpace(inner))
}
