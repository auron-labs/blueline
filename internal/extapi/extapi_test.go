package extapi

import (
	"blueline/internal/ble"
	"blueline/internal/projects"
	"blueline/internal/toolhost"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var errRetry = errors.New("retry")

func startAPI(t *testing.T, call Call) (*Server, string) {
	t.Helper()
	key, err := NewKey()
	if err != nil {
		t.Fatal(err)
	}
	s, err := Start("127.0.0.1:0", Config{Call: call, Status: map[string]string{"owner": "test"}, Retry: errRetry})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, key
}

func noCall(string, string, string, json.RawMessage) (json.RawMessage, error) {
	return json.RawMessage(`{}`), nil
}

// send makes a request to the API with the given headers; Host defaults to the
// listener's.
func send(t *testing.T, s *Server, method, path string, body io.Reader, headers map[string]string) response {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, "http://"+s.Addr()+path, body)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range headers {
		if k == "Host" {
			req.Host = v
			continue
		}
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response{StatusCode: res.StatusCode, Header: res.Header, body: data}
}

type response struct {
	StatusCode int
	Header     http.Header
	body       []byte
}

func TestAccessControl(t *testing.T) {
	s, key := startAPI(t, noCall)
	auth := "Bearer " + key
	_, port, _ := strings.Cut(s.Addr(), ":")
	tests := map[string]struct {
		headers map[string]string
		want    int
	}{
		"missing key":       {nil, http.StatusUnauthorized},
		"wrong key":         {map[string]string{"Authorization": "Bearer nope"}, http.StatusUnauthorized},
		"foreign origin":    {map[string]string{"Authorization": auth, "Origin": "https://evil.example"}, http.StatusForbidden},
		"rebinding host":    {map[string]string{"Authorization": auth, "Host": "evil.example:" + port}, http.StatusForbidden},
		"extension":         {map[string]string{"Authorization": auth, "Origin": "moz-extension://abc"}, http.StatusOK},
		"localhost":         {map[string]string{"Authorization": auth, "Host": "localhost:" + port}, http.StatusOK},
		"no origin":         {map[string]string{"Authorization": auth}, http.StatusOK},
		"foreign preflight": {map[string]string{"Origin": "https://evil.example"}, http.StatusForbidden},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			res := send(t, s, http.MethodGet, "/v1/status", nil, tt.headers)
			if res.StatusCode != tt.want {
				t.Fatalf("status %d, want %d", res.StatusCode, tt.want)
			}
		})
	}

	res := send(t, s, http.MethodOptions, "/v1/import", nil, map[string]string{"Origin": "chrome-extension://abc"})
	if res.StatusCode != http.StatusNoContent || !strings.Contains(res.Header.Get("Access-Control-Allow-Headers"), "Authorization") {
		t.Fatalf("preflight from an extension: %d, headers %v", res.StatusCode, res.Header)
	}
}

func TestNewKeyStopsTheOldKey(t *testing.T) {
	s, key := startAPI(t, noCall)
	if _, err := NewKey(); err != nil {
		t.Fatal(err)
	}
	res := send(t, s, http.MethodGet, "/v1/status", nil, map[string]string{"Authorization": "Bearer " + key})
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("old key got %d", res.StatusCode)
	}
	path, _ := keyPath()
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("key file mode: %v, %v", info, err)
	}
}

func TestOversizedBodyIsRefused(t *testing.T) {
	s, key := startAPI(t, noCall)
	body := strings.NewReader(`{"capture":"` + strings.Repeat("a", maxBody) + `"}`)
	res := send(t, s, http.MethodPost, "/v1/import", body, map[string]string{"Authorization": "Bearer " + key})
	if res.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("status %d", res.StatusCode)
	}
}

func TestRetryIs503AndToolErrorsPassThrough(t *testing.T) {
	call := func(_, _, name string, _ json.RawMessage) (json.RawMessage, error) {
		if name == "list_designs" {
			return nil, errRetry
		}
		return nil, errors.New("create_design: name required")
	}
	s, key := startAPI(t, call)
	h := map[string]string{"Authorization": "Bearer " + key}
	if res := send(t, s, http.MethodGet, "/v1/designs?project="+url.QueryEscape("/p"), nil, h); res.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("retry: status %d", res.StatusCode)
	}
	res := send(t, s, http.MethodPost, "/v1/designs", strings.NewReader(`{"project":"/p"}`), h)
	var out struct {
		Error string `json:"error"`
	}
	decode(t, res, &out)
	if res.StatusCode != http.StatusBadRequest || out.Error != "create_design: name required" {
		t.Fatalf("tool error: %d %q", res.StatusCode, out.Error)
	}
}

// A capture posted to a headless host lands in the design file as layers.
func TestImportWritesTheCaptureToTheDesignFile(t *testing.T) {
	root := ble.CanonicalDocumentPath(t.TempDir())
	host := toolhost.NewHeadlessHost(&projects.Project{Name: "Example", Path: root}, toolhost.RefuseToAsk)
	s, key := startAPI(t, host.Serve)
	h := map[string]string{"Authorization": "Bearer " + key}

	res := send(t, s, http.MethodPost, "/v1/designs", strings.NewReader(`{"project":`+quote(root)+`,"name":"Landing"}`), h)
	var created struct {
		FilePath string `json:"filePath"`
	}
	decode(t, res, &created)
	if created.FilePath == "" {
		t.Fatalf("create_design returned no filePath (status %d)", res.StatusCode)
	}

	capture, err := os.ReadFile(filepath.Join("..", "session", "testdata", "dom_capture.json"))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]string{"project": root, "filePath": created.FilePath, "url": "https://example.com/page", "capture": string(capture)})
	res = send(t, s, http.MethodPost, "/v1/import", bytes.NewReader(body), h)
	var imported struct {
		Layers int    `json:"layers"`
		NodeID string `json:"nodeId"`
	}
	decode(t, res, &imported)
	if res.StatusCode != http.StatusOK || imported.Layers == 0 || imported.NodeID == "" {
		t.Fatalf("import: status %d, %+v", res.StatusCode, imported)
	}

	saved, err := os.ReadFile(created.FilePath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(saved), imported.NodeID) || !strings.Contains(string(saved), "https://example.com/page") {
		t.Fatalf("saved design lacks the imported root %q or the page address", imported.NodeID)
	}
}

func quote(s string) string { b, _ := json.Marshal(s); return string(b) }

func decode(t *testing.T, res response, v any) {
	t.Helper()
	if err := json.Unmarshal(res.body, v); err != nil {
		t.Fatal(err)
	}
}
