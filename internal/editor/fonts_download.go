package editor

// fonts_download.go fetches font families a design uses and the machine
// lacks from Google Fonts, keeps them in the user's cache and registers
// them with the text engine. Only the family name and the weights used are
// sent. A family that cannot be fetched keeps its fallback rendering.

import (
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

	"penpoc/internal/errreport"
	"penpoc/internal/pen"
)

// googleFontsCSS is the Google Fonts CSS2 endpoint; tests point it at a
// local server.
var googleFontsCSS = "https://fonts.googleapis.com/css2"

// errFontNotServed means Google has no such family or weight.
var errFontNotServed = errors.New("font not served")

const (
	maxFontCSSBytes  = 1 << 20
	maxFontFileBytes = 32 << 20
)

var fontClient = &http.Client{Timeout: 30 * time.Second}

// fontsTried holds the families this run has already tried, so a family that
// cannot be fetched is not requested again.
var (
	fontsTriedMu sync.Mutex
	fontsTried   = map[string]bool{}
)

func claimFontFamily(family string) bool {
	fontsTriedMu.Lock()
	defer fontsTriedMu.Unlock()
	key := strings.ToLower(family)
	if fontsTried[key] {
		return false
	}
	fontsTried[key] = true
	return true
}

// fontFace is one weight and slant of a family.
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

// fontRequest is a family to fetch and the faces the design uses of it.
type fontRequest struct {
	family string
	faces  []fontFace
}

// loadMissingFonts registers the design's missing families from the cache and
// fetches the rest from Google Fonts. The fetch runs in the background when
// the session has a window, and the design is laid out again as the fonts
// arrive; otherwise it completes before returning.
func (s *session) loadMissingFonts() {
	missing := missingFontsIn(s.doc.FontUses())
	if len(missing) == 0 {
		return
	}
	faces := fontFacesIn(s.doc)
	var pending []fontRequest
	for _, u := range missing {
		if !claimFontFamily(u.Family) || registerCachedFont(u.Family) {
			continue
		}
		pending = append(pending, fontRequest{u.Family, faces[strings.ToLower(u.Family)]})
	}
	if len(pending) == 0 {
		return
	}
	fetch := func() {
		for _, r := range pending {
			if err := downloadFont(r); err != nil && !errors.Is(err, errFontNotServed) {
				log.Printf("fonts: %s: %v", r.family, err)
			}
		}
	}
	arrived := func() {
		var added bool
		for _, r := range pending {
			added = registerCachedFont(r.family) || added
		}
		if added {
			s.refresh()
			if s.invalidateFn != nil {
				s.invalidateFn()
			}
		}
	}
	if s.runOnMain == nil {
		fetch()
		arrived()
		return
	}
	go func() {
		defer errreport.Recover()
		fetch()
		s.runOnMain(arrived)
	}()
}

// fontFacesIn lists the faces each family is used in, by lowercased family.
func fontFacesIn(d *pen.Document) map[string][]fontFace {
	faces := map[string][]fontFace{}
	for _, root := range d.Children {
		root.Each(func(n *pen.Node) bool {
			if n.Type != "text" && n.Type != "note" {
				return true
			}
			t := d.NodeTheme(n)
			value, _ := d.EvalStr(n, "fontFamily", t)
			stack := fontStack(value)
			if len(stack) == 0 {
				return true
			}
			weight, italic := fontFaceOf(d, n, t)
			key := strings.ToLower(stack[0])
			if f := (fontFace{weight, italic}); !slices.Contains(faces[key], f) {
				faces[key] = append(faces[key], f)
			}
			return true
		})
	}
	return faces
}

// fontCacheDir is where a family's downloaded faces are kept.
func fontCacheDir(family string) (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "penpoc", "fonts", strings.ToLower(url.PathEscape(family))), nil
}

// registerCachedFont registers every cached face of family and reports
// whether there was one.
func registerCachedFont(family string) bool {
	dir, err := fontCacheDir(family)
	if err != nil {
		return false
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.ttf"))
	var registered bool
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err == nil {
			err = registerFont(data, family)
		}
		if err != nil {
			log.Printf("fonts: %s: %v", file, err)
			continue
		}
		registered = true
	}
	return registered
}

// downloadFont fetches the faces of r into the cache.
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
		if err := writeFileAtomic(filepath.Join(dir, face.fileName()), data); err != nil {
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

// parseFontCSS maps each face a stylesheet declares to its file URL.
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
