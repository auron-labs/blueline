package toolhost

// image_search.go: find_image, which fills a layer with a freely licensed
// photograph from Openverse.

import (
	"blueline/internal/appdata"
	"blueline/internal/ble"
	"blueline/internal/session"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	appsettings "github.com/auron-labs/mygo/framework/settings"
	"github.com/auron-labs/mygo/framework/settings/jsonfile"
)

// PrefImageSearch is the setting that lets agents search for pictures. The
// editor shows it in Settings; find_image reads it from prefs.json on each
// call, so it holds for headless runs too.
var PrefImageSearch = appsettings.NewKey("imageSearch", true, nil)

var (
	openverseURL          = "https://api.openverse.org/v1/images/"
	maxPictureBytes int64 = 10 << 20
	pictureClient         = &http.Client{Timeout: 20 * time.Second}
)

// pictureTypes are the content types a found picture may have.
var pictureTypes = map[string]bool{"image/jpeg": true, "image/png": true, "image/webp": true, "image/gif": true}

// pictureCandidates is how many search results are tried before giving up,
// since a result's file is sometimes gone from the site that hosted it.
const pictureCandidates = 3

type openverseResult struct {
	Title          string `json:"title"`
	URL            string `json:"url"`
	Creator        string `json:"creator"`
	License        string `json:"license"`
	LicenseVersion string `json:"license_version"`
	LicenseURL     string `json:"license_url"`
	LandingURL     string `json:"foreign_landing_url"`
}

func imageSearchEnabled() (bool, error) {
	dir, err := appdata.Dir()
	if err != nil {
		return false, err
	}
	store, err := jsonfile.New(filepath.Join(dir, "prefs.json"))
	if err != nil {
		return false, fmt.Errorf("open prefs.json: %w", err)
	}
	values, err := appsettings.New(store, PrefImageSearch)
	if err != nil {
		return false, fmt.Errorf("define prefs: %w", err)
	}
	on, err := appsettings.Get(context.Background(), values, PrefImageSearch)
	if err != nil {
		return false, fmt.Errorf("read %s: %w", PrefImageSearch.Name(), err)
	}
	return on, nil
}

func (c *toolCall) findImage() (any, error) {
	p, err := decode[struct {
		FilePath    string `json:"filePath"`
		NodeID      string `json:"nodeId"`
		Query       string `json:"query"`
		Orientation string `json:"orientation"`
	}](c, invalidPayload("find_image"))
	if err != nil {
		return nil, err
	}
	query := strings.TrimSpace(p.Query)
	if p.FilePath == "" || p.NodeID == "" || query == "" {
		return nil, errors.New("find_image: filePath, nodeId and query required")
	}
	aspect := map[string]string{"landscape": "wide", "portrait": "tall", "square": "square", "": ""}
	if _, ok := aspect[p.Orientation]; !ok {
		return nil, errors.New("find_image: orientation is landscape, portrait or square")
	}
	if on, err := imageSearchEnabled(); err != nil {
		return nil, fmt.Errorf("find_image: read settings: %w", err)
	} else if !on {
		return nil, errors.New("find_image: picture search is turned off in Settings; leave a picture slot instead")
	}

	var s *session.Session
	orientation := p.Orientation
	c.env.OnMain(func() {
		if s, err = c.pickOrOpen(c.turn, p.FilePath); err != nil {
			return
		}
		e := s.Layout().Find(p.NodeID)
		if e == nil || (e.Node.Type != "rectangle" && e.Node.Type != "frame") {
			err = fmt.Errorf("find_image: %q is not a rectangle or frame in this design; for one inside an instance use \"instanceId/path\"", p.NodeID)
			return
		}
		if b, ok := s.Layout().Boxes[e]; ok && orientation == "" {
			orientation = map[bool]string{true: "landscape", false: "portrait"}[b.W >= b.H]
			if b.W > 0 && b.H > 0 && max(b.W/b.H, b.H/b.W) < 1.2 {
				orientation = "square"
			}
		}
	})
	if err != nil {
		return nil, err
	}

	results, err := searchOpenverse(query, aspect[orientation])
	if err != nil {
		return nil, fmt.Errorf("find_image: %w", err)
	}
	var data []byte
	var chosen openverseResult
	var failures []error
	for _, r := range results[:min(len(results), pictureCandidates)] {
		if data, err = downloadPicture(r.URL); err == nil {
			chosen = r
			break
		}
		failures = append(failures, err)
	}
	if data == nil {
		if len(results) == 0 {
			return nil, fmt.Errorf("find_image: no freely licensed picture matches %q; try a plainer subject, or leave a picture slot", query)
		}
		return nil, fmt.Errorf("find_image: no result could be downloaded: %w", errors.Join(failures...))
	}

	credit := ble.PictureCredit{
		Title: chosen.Title, Author: chosen.Creator, Source: chosen.LandingURL,
		Licence: strings.TrimSpace(strings.ToUpper(chosen.License) + " " + chosen.LicenseVersion), LicenceURL: chosen.LicenseURL,
	}
	if credit.Source == "" {
		credit.Source = chosen.URL
	}
	var res any
	c.env.OnMain(func() {
		res, err = c.edit(p.FilePath, s, func() (any, error) {
			src, _, err := s.StoreImage(data)
			if err != nil {
				return nil, fmt.Errorf("find_image: %w", err)
			}
			err = s.WS.Edit("Find picture", func(d *ble.Document) error {
				e := s.Layout().Find(p.NodeID)
				if e == nil {
					return fmt.Errorf("no layer %q", p.NodeID)
				}
				data, _ := e.Node.Value("blueline").(map[string]any)
				next := make(map[string]any, len(data)+1)
				for k, v := range data {
					next[k] = v
				}
				credit.Image = src
				next["credit"] = map[string]any{"image": src, "title": credit.Title, "author": credit.Author, "source": credit.Source, "licence": credit.Licence, "licenceUrl": credit.LicenceURL}
				props := map[string]any{"blueline": next, "fill": []any{map[string]any{"type": "image", "url": src, "mode": "cover"}}}
				// A layer inside an instance takes the picture as an override.
				ref, path := s.RefOwner(e)
				if ref != nil && path != "" {
					return d.SetOverride(ref, path, props)
				}
				target := e.Node
				if ref != nil {
					target = ref
				}
				for k, v := range props {
					target.Set(k, v)
				}
				return nil
			})
			if err != nil {
				return nil, fmt.Errorf("find_image: %w", err)
			}
			return map[string]any{"ok": true, "filePath": p.FilePath, "nodeId": p.NodeID, "url": src, "credit": credit}, nil
		})
	})
	return res, err
}

// searchOpenverse returns pictures for query that may be used commercially
// and modified. aspect is Openverse's wide, tall or square, or empty.
func searchOpenverse(query, aspect string) ([]openverseResult, error) {
	q := url.Values{"q": {query}, "license_type": {"commercial,modification"}, "mature": {"false"}, "page_size": {"10"}}
	if aspect != "" {
		q.Set("aspect_ratio", aspect)
	}
	body, err := getPicture(openverseURL+"?"+q.Encode(), 1<<20, func(string) error { return nil })
	if err != nil {
		return nil, fmt.Errorf("search pictures: %w", err)
	}
	var page struct {
		Results []openverseResult `json:"results"`
	}
	if err := json.Unmarshal(body, &page); err != nil {
		return nil, fmt.Errorf("read picture search results: %w", err)
	}
	return page.Results, nil
}

// downloadPicture fetches a search result's file, refusing anything that is
// not a bitmap or is larger than maxPictureBytes.
func downloadPicture(raw string) ([]byte, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, fmt.Errorf("unusable picture address %q", raw)
	}
	return getPicture(raw, maxPictureBytes, func(contentType string) error {
		media, _, _ := mime.ParseMediaType(contentType)
		if !pictureTypes[media] {
			return fmt.Errorf("%s is %q, not a picture", raw, contentType)
		}
		return nil
	})
}

func getPicture(raw string, limit int64, checkType func(string) error) ([]byte, error) {
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, raw, nil)
	if err != nil {
		return nil, fmt.Errorf("request %s: %w", raw, err)
	}
	req.Header.Set("User-Agent", "Blueline")
	resp, err := pictureClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", raw, resp.Status)
	}
	if err := checkType(resp.Header.Get("Content-Type")); err != nil {
		return nil, err
	}
	if resp.ContentLength > limit {
		return nil, fmt.Errorf("%s is larger than %d MB", raw, limit>>20)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", raw, err)
	}
	if int64(len(body)) > limit {
		return nil, fmt.Errorf("%s is larger than %d MB", raw, limit>>20)
	}
	return body, nil
}
