package session

// fonts_download.go fetches font families a design uses and the machine
// lacks from Google Fonts, keeps them in the user's cache and registers
// them with the text engine. Only the family name and the weights used are
// sent. A family that cannot be fetched keeps its fallback rendering.

import (
	"blueline/internal/appdata"
	"blueline/internal/ble"
	"errors"
	"fmt"
	"io"
	"log"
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

var fontClient = &http.Client{Timeout: 30 * time.Second}

// fontRetryAfter is how long a family that failed to load is left alone
// before it is tried again, so a moment offline does not cost the font for
// the rest of the run.
var fontRetryAfter = 5 * time.Minute

// fontsTried holds when this run last tried each family. A family Google Fonts
// does not serve is never retried.
var (
	fontsTriedMu sync.Mutex
	fontsTried   = map[string]fontAttempt{}
)

type fontAttempt struct {
	at        time.Time
	notServed bool
}

func claimFontFamily(family string) bool {
	fontsTriedMu.Lock()
	defer fontsTriedMu.Unlock()
	key := strings.ToLower(family)
	if prev, ok := fontsTried[key]; ok && (prev.notServed || time.Since(prev.at) < fontRetryAfter) {
		return false
	}
	fontsTried[key] = fontAttempt{at: time.Now()}
	return true
}

func markFontNotServed(family string) {
	fontsTriedMu.Lock()
	defer fontsTriedMu.Unlock()
	fontsTried[strings.ToLower(family)] = fontAttempt{at: time.Now(), notServed: true}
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

// MissingFontLoad registers the design's missing families that are cached and
// returns the steps that fetch and then lay out the rest, or nil if none remain.
// Fonts registered from the cache change how text measures, so the layout is
// dropped here; failures to fetch or register a font are left in Status.
func (s *Session) MissingFontLoad() (fetch, arrived func()) {
	missing := missingFontsIn(s.Doc.FontUses())
	if len(missing) == 0 {
		return nil, nil
	}
	faces := fontFacesIn(s.Doc)
	var pending []fontRequest
	var failures []string
	var cached bool
	for _, u := range missing {
		if !claimFontFamily(u.Family) {
			continue
		}
		ok, err := registerCachedFont(u.Family)
		if err != nil {
			failures = append(failures, fmt.Sprintf("%s: %v", u.Family, err))
		}
		if ok {
			cached = true
			continue
		}
		pending = append(pending, fontRequest{u.Family, faces[strings.ToLower(u.Family)]})
	}
	if cached {
		s.InvalidateLayout()
		s.Redraw()
	}
	s.reportFontFailures(failures)
	if len(pending) == 0 {
		return nil, nil
	}
	var fetchFailures []string
	fetch = func() {
		for _, r := range pending {
			if err := downloadFont(r); err != nil {
				log.Printf("fonts: %s: %v", r.family, err)
				if errors.Is(err, errFontNotServed) {
					markFontNotServed(r.family)
				}
				fetchFailures = append(fetchFailures, fmt.Sprintf("%s: %v", r.family, err))
			}
		}
	}
	arrived = func() {
		var added bool
		for _, r := range pending {
			ok, err := registerCachedFont(r.family)
			if err != nil {
				fetchFailures = append(fetchFailures, fmt.Sprintf("%s: %v", r.family, err))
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

func fontFacesIn(d *ble.Document) map[string][]fontFace {
	faces := map[string][]fontFace{}
	for _, root := range d.Children {
		root.Each(func(n *ble.Node) bool {
			if n.Type != "text" && n.Type != "note" {
				return true
			}
			t := d.NodeTheme(n)
			value, _ := d.EvalStr(n, "fontFamily", t)
			stack := fontStack(value)
			if len(stack) == 0 {
				return true
			}
			weight, italic := d.FontFace(n, t)
			key := strings.ToLower(stack[0])
			if f := (fontFace{weight, italic}); !slices.Contains(faces[key], f) {
				faces[key] = append(faces[key], f)
			}
			return true
		})
	}
	return faces
}

func fontCacheDir(family string) (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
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
		data, err := os.ReadFile(file)
		if err == nil {
			err = registerFont(data, family)
		}
		if err != nil {
			log.Printf("fonts: %s: %v", file, err)
			if firstErr == nil {
				firstErr = fmt.Errorf("%s: %w", filepath.Base(file), err)
			}
			continue
		}
		registered = true
	}
	return registered, firstErr
}

func downloadFont(r fontRequest) error {
	dir, err := fontCacheDir(r.family)
	if err != nil {
		return err
	}
	css, err := fetchFontCSS(r)
	if errors.Is(err, errFontNotServed) && len(r.faces) > 0 {
		// A weight Google lacks fails the whole request; settle for the default.
		css, err = fetchFontCSS(fontRequest{family: r.family})
	}
	if err != nil {
		return err
	}
	sources := parseFontCSS(css)
	if len(sources) == 0 {
		return fmt.Errorf("no font files in the response for %s", r.family)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for face, src := range sources {
		data, err := httpGet(src, maxFontFileBytes)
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

// fetchFontCSS asks the CSS2 API for r's faces (the default face when none
// are listed). The legacy User-Agent below makes it answer with TrueType
// files, which the text engine loads.
func fetchFontCSS(r fontRequest) (string, error) {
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
		var spec []string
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
	data, err := httpGet(googleFontsCSS+"?"+query, maxFontCSSBytes)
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

// httpGet returns the body of a 200 response of at most limit bytes. 400 and
// 404 mean the server does not have what was asked for.
func httpGet(rawURL string, limit int64) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/4.0")
	resp, err := fontClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusNotFound:
		return nil, errFontNotServed
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("%s: %s", rawURL, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s: response too large", rawURL)
	}
	return data, nil
}
