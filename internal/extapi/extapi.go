// Package extapi is the local HTTP API the browser extension uses to put the
// current page into a design. Any web page can send requests to 127.0.0.1, so
// every request must carry the pairing key, come from an extension (or no)
// origin, and name the loopback host.
package extapi

import (
	"blueline/internal/buildinfo"
	"blueline/internal/httpjson"
	"blueline/internal/pagecapture"
	"blueline/internal/projects"
	"blueline/internal/toolbus"
	"blueline/internal/toolspec"
	"crypto/subtle"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"
)

//go:embed extension.json
var extensionJSON []byte

// DefaultAddr is where the API listens; fixed so the extension needs no
// discovery. The extension's build reads the same file.
var DefaultAddr = func() string {
	var c struct {
		Addr string `json:"addr"`
	}
	if err := json.Unmarshal(extensionJSON, &c); err != nil {
		panic("extapi: extension.json: " + err.Error())
	}
	return c.Addr
}()

// ClientID names the extension's calls to the tool host.
const ClientID = "browser-extension"

// maxBody fits a capture holding one image at the capture's own size cap,
// with as much again for the layers around it.
var maxBody = 2 * int64(pagecapture.MaxImageBytes)

// Server is a listening API.
type Server struct {
	call  toolbus.Handler
	ln    net.Listener
	hosts []string
	http  *http.Server
}

// Start serves the API on addr until Close, running its tool calls on call.
// owner is the kind of tool socket owner serving it, which /v1/status
// reports with the build.
func Start(addr, owner string, call toolbus.Handler) (*Server, error) {
	ln, err := net.Listen("tcp", addr) //nolint:noctx // serves until Close
	if err != nil {
		return nil, fmt.Errorf("extension API: %w", err)
	}
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	s := &Server{call: call, ln: ln, hosts: []string{"127.0.0.1:" + port, "localhost:" + port}}
	status := map[string]string{"owner": owner, "build": buildinfo.String()}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/status", func(w http.ResponseWriter, _ *http.Request) { httpjson.Write(w, http.StatusOK, status) })
	mux.HandleFunc("GET /v1/projects", s.listProjects)
	mux.HandleFunc("GET /v1/designs", s.listDesigns)
	mux.HandleFunc("POST /v1/designs", s.createDesign)
	mux.HandleFunc("POST /v1/import", s.importPage)
	s.http = &http.Server{Handler: s.guard(mux), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		if err := s.http.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
			slog.Warn("browser extension API stopped", "error", err)
		}
	}()
	return s, nil
}

// Addr is the host:port the API listens on, with the port the system chose
// when Start was given port 0.
func (s *Server) Addr() string { return s.ln.Addr().String() }

// Close stops the API and frees its port.
func (s *Server) Close() error {
	if err := s.http.Close(); err != nil {
		return fmt.Errorf("close API server: %w", err)
	}
	return nil
}

var extensionOrigins = []string{"chrome-extension://", "moz-extension://", "safari-web-extension://"}

// originAllowed accepts a request with no Origin, as from a command line, or
// one from a browser extension. Firefox gives each install a random ID, so
// only the scheme can be checked; the pairing key does the authenticating.
func originAllowed(origin string) bool {
	if origin == "" {
		return true
	}
	return slices.ContainsFunc(extensionOrigins, func(scheme string) bool { return strings.HasPrefix(origin, scheme) })
}

// guard applies the access rules to every request, preflights included.
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		switch {
		case !slices.Contains(s.hosts, r.Host):
			httpjson.Error(w, http.StatusForbidden, "host not allowed")
			return
		case !originAllowed(origin):
			httpjson.Error(w, http.StatusForbidden, "origin not allowed")
			return
		}
		if origin != "" {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Add("Vary", "Origin")
		}
		if r.Method == http.MethodOptions {
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
			w.Header().Set("Access-Control-Max-Age", "600")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if !authorized(r) {
			httpjson.Error(w, http.StatusUnauthorized, "missing or wrong pairing key")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// authorized compares the bearer token with the stored key in constant time.
// The key is read per request so a new key applies at once.
func authorized(r *http.Request) bool {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	key, err := readKey()
	return ok && err == nil && key != "" && subtle.ConstantTimeCompare([]byte(token), []byte(key)) == 1
}

func (s *Server) listProjects(w http.ResponseWriter, _ *http.Request) {
	registered, err := projects.Load()
	if err != nil {
		httpjson.Error(w, http.StatusInternalServerError, err.Error())
		return
	}
	list := make([]map[string]string, 0, len(registered))
	for _, p := range registered {
		list = append(list, map[string]string{"name": p.Name, "path": p.Path})
	}
	httpjson.Write(w, http.StatusOK, list)
}

func (s *Server) listDesigns(w http.ResponseWriter, r *http.Request) {
	root := r.URL.Query().Get("project")
	if root == "" {
		httpjson.Error(w, http.StatusBadRequest, "project required")
		return
	}
	s.respond(w, root, "list_designs", nil)
}

func (s *Server) createDesign(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Project string `json:"project"`
		Name    string `json:"name"`
	}
	if !httpjson.Decode(w, r, &body, maxBody) {
		return
	}
	s.respond(w, body.Project, "create_design", toolArgs(map[string]string{"name": body.Name}))
}

// importPage imports the capture, saves the design, then opens it so the app
// brings it forward; a headless host only loads it.
func (s *Server) importPage(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Project  string `json:"project"`
		FilePath string `json:"filePath"`
		URL      string `json:"url"`
		Capture  string `json:"capture"`
	}
	if !httpjson.Decode(w, r, &body, maxBody) {
		return
	}
	result, err := s.call(ClientID, body.Project, "", toolspec.ImportPage, toolArgs(map[string]string{"filePath": body.FilePath, "url": body.URL, "capture": body.Capture}))
	if err != nil {
		fail(w, err)
		return
	}
	filePath := toolArgs(map[string]string{"filePath": body.FilePath})
	for _, tool := range []string{"save", "open_design"} {
		if _, err := s.call(ClientID, body.Project, "", tool, filePath); err != nil {
			fail(w, err)
			return
		}
	}
	writeResult(w, result)
}

func (s *Server) respond(w http.ResponseWriter, root, tool string, payload json.RawMessage) {
	result, err := s.call(ClientID, root, "", tool, payload)
	if err != nil {
		fail(w, err)
		return
	}
	writeResult(w, result)
}

// toolArgs is a tool's string arguments as JSON, which cannot fail to encode.
func toolArgs(args map[string]string) json.RawMessage {
	raw, _ := json.Marshal(args)
	return raw
}

// writeResult answers with a tool's result, which is JSON already.
func writeResult(w http.ResponseWriter, result json.RawMessage) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(result)
}

// fail answers a failed tool call: 503 when the tool host was changing owner,
// which the extension retries.
func fail(w http.ResponseWriter, err error) {
	if errors.Is(err, toolbus.ErrRetry) {
		httpjson.Error(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	httpjson.Error(w, http.StatusBadRequest, err.Error())
}
