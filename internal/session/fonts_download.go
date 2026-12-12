package session

// fonts_download.go fetches font families a design uses and the machine
// lacks from Google Fonts, keeps them in the user's cache and registers
// them with the text engine. Only the family name and the weights used are
// sent. A family that cannot be fetched keeps its fallback rendering.

import (
	"blueline/internal/appdata"
	"blueline/internal/ble"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/auron-labs/mygo/framework/httpclient"
	"github.com/auron-labs/mygo/framework/logging"
	"github.com/go-resty/resty/v2"
	"golang.org/x/image/font/sfnt"
)

// googleFontsCSS is the Google Fonts CSS2 endpoint; tests point it at a
// local server.
var googleFontsCSS = "https://fonts.googleapis.com/css2"

var errFontNotServed = errors.New("not available on Google Fonts")

const (
	maxFontCSSBytes  = 1 << 20
	maxFontFileBytes = 32 << 20
)

// fontRetryAfter is how long a face that failed to load is left alone
// before it is tried again, so a moment offline does not cost the font for
// the rest of the run.
var fontRetryAfter = 5 * time.Minute

// fontsTried holds this run's last attempt at each face. A face that was
// answered, or that Google Fonts does not serve, is never asked for again.
var (
	fontsTriedMu sync.Mutex
	fontsTried   = map[string]*fontAttempt{}
)

// downloadedFonts are the families registered from the download cache, which
// may still lack faces that a later design uses.
var downloadedFonts sync.Map

type fontAttempt struct {
	at   time.Time
	done chan struct{}
	err  error // read only once done is closed
}

// claimFontFace returns the attempt to wait for, or nil when there is nothing
// to wait for. The owner has to make the request and close done.
func claimFontFace(family string, face fontFace) (attempt *fontAttempt, owner bool) {
	fontsTriedMu.Lock()
	defer fontsTriedMu.Unlock()
	key := strings.ToLower(family) + "/" + face.fileName()
	if prev, ok := fontsTried[key]; ok {
		select {
		case <-prev.done:
		default:
			return prev, false
		}
		if prev.err == nil || errors.Is(prev.err, errFontNotServed) || time.Since(prev.at) < fontRetryAfter {
			return nil, false
		}
	}
	attempt = &fontAttempt{at: time.Now(), done: make(chan struct{})}
	fontsTried[key] = attempt
	return attempt, true
}

type fontFace struct {
	weight int
	italic bool
}

func (f fontFace) fileName() string {
	if f.italic {
		return strconv.Itoa(f.weight) + "i.ttf"
	}
	return strconv.Itoa(f.weight) + ".ttf"
}

type fontRequest struct {
	family string
	faces  []fontFace
}

// LoadMissingFonts registers the design's missing families from the cache and
// fetches the rest from Google Fonts, completing before it returns.
func (s *Session) LoadMissingFonts() {
	if fetch, arrived := s.MissingFontLoad(); fetch != nil {
		fetch()
		arrived()
	}
}

// MissingFontLoad registers the fonts kept with the design and its libraries
// and the cached faces of its missing families, and returns the steps that
// fetch and then lay out the rest, or nil if none remain. Fonts registered here
// change how text measures, so the layout is dropped; failures to fetch or
// register a font are left in Status. fetch may run off the UI thread; arrived
// must run back on it.
func (s *Session) MissingFontLoad() (fetch, arrived func()) {
	s.LoadDocumentFonts()
	s.Layout()
	var faces map[string][]fontFace
	var owned []fontRequest
	var attempts [][]*fontAttempt // of each owned request
	var waiting []*fontAttempt
	var families, failures []string
	var cached bool
	for _, use := range s.fontUses {
		stack := fontStack(use.Family)
		if len(stack) == 0 {
			continue
		}
		family := resolveFamily(stack[0])
		_, missing := MissingFont(use.Family)
		if _, downloaded := downloadedFonts.Load(strings.ToLower(family)); !missing && !downloaded {
			continue
		}
		if missing {
			ok, err := registerCachedFont(family)
			if err != nil {
				failures = append(failures, fmt.Sprintf("%s: %v", family, err))
			}
			cached = cached || ok
		}
		dir, err := fontCacheDir(family)
		if err != nil {
			failures = append(failures, fmt.Sprintf("%s: %v", family, err))
			continue
		}
		if faces == nil {
			faces = s.fontFaces()
		}
		request := fontRequest{family: family}
		var claimed []*fontAttempt
		var awaited bool
		for _, face := range faces[strings.ToLower(family)] {
			if _, err := os.Stat(filepath.Join(dir, face.fileName())); err == nil {
				continue
			}
			attempt, owner := claimFontFace(family, face)
			switch {
			case owner:
				request.faces = append(request.faces, face)
				claimed = append(claimed, attempt)
			case attempt != nil:
				waiting = append(waiting, attempt)
				awaited = true
			}
		}
		if len(claimed) > 0 {
			owned = append(owned, request)
			attempts = append(attempts, claimed)
		}
		if len(claimed) > 0 || awaited {
			families = append(families, family)
		}
	}
	if cached {
		s.InvalidateLayout()
		s.Redraw()
	}
	s.reportFontFailures(failures)
	if len(families) == 0 {
		return nil, nil
	}
	var fetchFailures []string
	fetch = func() {
		for i, r := range owned {
			err := downloadFont(r)
			if err != nil {
				// A family Google does not serve is an answer, not a fault.
				if errors.Is(err, errFontNotServed) {
					slog.Warn("font not fetched", "family", r.family, "error", err)
				} else {
					logging.ReportUnexpected(context.Background(), slog.Default(), "Session.MissingFontLoad", "session", fmt.Errorf("fonts: %s: %w", r.family, err))
				}
				fetchFailures = append(fetchFailures, fmt.Sprintf("%s: %v", r.family, err))
			}
			for _, attempt := range attempts[i] {
				attempt.err = err
				close(attempt.done)
			}
		}
		// Waiting only after the owned requests keeps two sessions from waiting
		// on each other.
		for _, attempt := range waiting {
			<-attempt.done
		}
	}
	arrived = func() {
		var added bool
		for _, family := range families {
			ok, err := registerCachedFont(family)
			if err != nil {
				fetchFailures = append(fetchFailures, fmt.Sprintf("%s: %v", family, err))
			}
			added = ok || added
		}
		if added {
			s.InvalidateLayout()
			s.Redraw()
		}
		s.reportFontFailures(fetchFailures)
	}
	return fetch, arrived
}

// reportFontFailures leaves the fonts that could not be loaded in the status
// line, so the missing-fonts note is not the only hint.
func (s *Session) reportFontFailures(failures []string) {
	if len(failures) > 0 {
		s.Status = "Could not load fonts: " + strings.Join(failures, "; ")
		s.Redraw()
	}
}

// fontFaces are the faces the laid out design asks of each family, by
// lowercased name.
func (s *Session) fontFaces() map[string][]fontFace {
	faces := map[string][]fontFace{}
	var walk func(e *ble.Expanded)
	walk = func(e *ble.Expanded) {
		if n := e.Node; n.Type == "text" || n.Type == "note" {
			t := s.Doc.ThemeAt(e)
			value, _ := s.Doc.EvalStr(n, "fontFamily", t)
			if stack := fontStack(value); len(stack) > 0 {
				weight, italic := s.Doc.FontFace(n, t)
				key := strings.ToLower(resolveFamily(stack[0]))
				if f := (fontFace{weight, italic}); !slices.Contains(faces[key], f) {
					faces[key] = append(faces[key], f)
				}
			}
		}
		for _, child := range e.Children {
			walk(child)
		}
	}
	for _, root := range s.Layout().Roots {
		walk(root)
	}
	return faces
}

func fontCacheDir(family string) (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("locate user cache dir: %w", err)
	}
	return filepath.Join(base, "blueline", "fonts", strings.ToLower(url.PathEscape(family))), nil
}

// registerCachedFont registers every cached face of family and reports
// whether there was one. It returns the first face that failed to register.
func registerCachedFont(family string) (registered bool, firstErr error) {
	dir, err := fontCacheDir(family)
	if err != nil {
		return false, err
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.ttf"))
	for _, file := range files {
		data, err := os.ReadFile(file) //nolint:gosec // G304: file comes from the font cache's own glob
		if err == nil {
			err = registerFont(data, family)
		}
		if err != nil {
			logging.ReportUnexpected(context.Background(), slog.Default(), "registerCachedFont", "session", fmt.Errorf("fonts: %s: %w", file, err))
			if firstErr == nil {
				firstErr = fmt.Errorf("%s: %w", filepath.Base(file), err)
			}
			continue
		}
		registered = true
		downloadedFonts.Store(strings.ToLower(family), true)
	}
	return registered, firstErr
}

func downloadFont(r fontRequest) error {
	ctx := context.Background()
	dir, err := fontCacheDir(r.family)
	if err != nil {
		return err
	}
	css, err := fetchFontCSS(ctx, r)
	if errors.Is(err, errFontNotServed) && len(r.faces) > 0 {
		// A weight Google lacks fails the whole request; settle for the default.
		css, err = fetchFontCSS(ctx, fontRequest{family: r.family})
	}
	if err != nil {
		return err
	}
	sources := parseFontCSS(css)
	if len(sources) == 0 {
		return fmt.Errorf("no font files in the response for %s", r.family)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // G301: the font cache is meant to be readable
		return fmt.Errorf("create font cache dir: %w", err)
	}
	for face, src := range sources {
		data, err := fontGet(ctx, "fonts.file", src, maxFontFileBytes)
		if err != nil {
			return err
		}
		if _, err := sfnt.Parse(data); err != nil {
			return fmt.Errorf("%s: not a usable font: %w", src, err)
		}
		if err := appdata.WriteFileAtomic(filepath.Join(dir, face.fileName()), data, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// fontHeader's legacy User-Agent makes Google Fonts answer with TrueType
// files, which the text engine loads.
var fontHeader = map[string]string{"User-Agent": "Mozilla/4.0", "Accept": "*/*"}

// fetchFontCSS asks the CSS2 API for r's faces (the default face when none
// are listed).
func fetchFontCSS(ctx context.Context, r fontRequest) (string, error) {
	query := "family=" + url.QueryEscape(r.family)
	if len(r.faces) > 0 {
		faces := slices.Clone(r.faces)
		slices.SortFunc(faces, func(a, b fontFace) int {
			if a.italic != b.italic {
				if a.italic {
					return 1
				}
				return -1
			}
			return a.weight - b.weight
		})
		italics := slices.ContainsFunc(faces, func(f fontFace) bool { return f.italic })
		spec := make([]string, 0, len(faces))
		for _, f := range faces {
			axis := strconv.Itoa(f.weight)
			if italics {
				axis = map[bool]string{false: "0,", true: "1,"}[f.italic] + axis
			}
			spec = append(spec, axis)
		}
		axes := "wght"
		if italics {
			axes = "ital,wght"
		}
		query += ":" + axes + "@" + strings.Join(spec, ";")
	}
	data, err := fontGet(ctx, "fonts.css", googleFontsCSS+"?"+query, maxFontCSSBytes)
	return string(data), err
}

var (
	fontFaceBlock  = regexp.MustCompile(`(?s)@font-face\s*\{(.*?)\}`)
	fontFaceStyle  = regexp.MustCompile(`font-style:\s*(\w+)`)
	fontFaceWeight = regexp.MustCompile(`font-weight:\s*(\d+)`)
	fontFaceURL    = regexp.MustCompile(`url\(\s*['"]?([^)'"\s]+)['"]?\s*\)`)
)

func parseFontCSS(css string) map[fontFace]string {
	sources := map[fontFace]string{}
	for _, block := range fontFaceBlock.FindAllStringSubmatch(css, -1) {
		src := fontFaceURL.FindStringSubmatch(block[1])
		if src == nil {
			continue
		}
		face := fontFace{weight: 400}
		if m := fontFaceWeight.FindStringSubmatch(block[1]); m != nil {
			face.weight, _ = strconv.Atoi(m[1])
		}
		if m := fontFaceStyle.FindStringSubmatch(block[1]); m != nil {
			face.italic = m[1] == "italic" || m[1] == "oblique"
		}
		sources[face] = src[1]
	}
	return sources
}

// errTooLarge is a response body over its limit.
var errTooLarge = errors.New("response too large")

// httpGet returns the body of a successful response of at most limit bytes.
// An unsuccessful status is an *httpclient.ResponseError.
func httpGet(ctx context.Context, operation, rawURL string, limit int, header map[string]string) ([]byte, error) {
	resp, err := webClient.Request(ctx, operation).SetHeaders(header).SetResponseBodyLimit(limit).Get(rawURL)
	if errors.Is(err, resty.ErrResponseBodyTooLarge) {
		return nil, fmt.Errorf("%s: %w", rawURL, errTooLarge)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", rawURL, err)
	}
	return resp.Body(), nil
}

// fontGet is httpGet for Google Fonts, where 400 and 404 mean it does not
// have what was asked for.
func fontGet(ctx context.Context, operation, rawURL string, limit int) ([]byte, error) {
	data, err := httpGet(ctx, operation, rawURL, limit, fontHeader)
	if status := new(httpclient.ResponseError); errors.As(err, &status) && (status.StatusCode == http.StatusBadRequest || status.StatusCode == http.StatusNotFound) {
		return nil, errFontNotServed
	}
	return data, err
}

// webClient fetches fonts and imported images.
var webClient = func() *httpclient.Client {
	client, err := httpclient.New(httpclient.Options{})
	if err != nil {
		panic(err) // only invalid options fail
	}
	return client
}()
