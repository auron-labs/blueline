// Package extapi is the local HTTP API the browser extension uses to put the
// current page into a design. Any web page can send requests to 127.0.0.1, so
// every request must carry the pairing key, come from an extension (or no)
// origin, and name the loopback host.
package extapi

import (
	"blueline/internal/projects"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"
)

// DefaultAddr is where the API listens; fixed so the extension needs no discovery.
const DefaultAddr = "127.0.0.1:7421"

const (
	// ClientID names the extension's calls to the tool host.
	ClientID = "browser-extension"
	// maxBody is the capture's own 8 MB cap plus room for the request around it.
	maxBody = 16 << 20
)

// Call runs one tool call, as toolbus.Handler does.
type Call func(clientID, root, name string, payload json.RawMessage) (json.RawMessage, error)

// Config is what the API serves. Retry is the error Call returns when the
// call did not run and the client should ask again; it answers 503.
type Config struct {
	Call   Call
	Status any
	Retry  error
}

// Server is a listening API.
type Server struct {
	cfg   Config
	ln    net.Listener
	hosts []string
	http  *http.Server
}

// Start serves the API on addr until Close.
func Start(addr string, cfg Config) (*Server, error) {
	ln, err := net.Listen("tcp", addr) //nolint:noctx // serves until Close
	if err != nil {
		return nil, fmt.Errorf("extension API: %w", err)
	}
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	s := &Server{cfg: cfg, ln: ln, hosts: []string{"127.0.0.1:" + port, "localhost:" + port}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/status", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, http.StatusOK, cfg.Status) })
	mux.HandleFunc("GET /v1/projects", s.listProjects)
	mux.HandleFunc("GET /v1/designs", s.listDesigns)
	mux.HandleFunc("POST /v1/designs", s.createDesign)
	mux.HandleFunc("POST /v1/import", s.importPage)
	s.http = &http.Server{Handler: s.guard(mux), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = s.http.Serve(ln) }()
	return s, nil
}

// Addr is the address the API listens on.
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
	for _, scheme := range extensionOrigins {
		if strings.HasPrefix(origin, scheme) {
			return true
		}
	}
	return false
}

// guard applies the access rules to every request, preflights included.
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		switch {
		case !hostAllowed(r.Host, s.hosts):
			writeError(w, http.StatusForbidden, "host not allowed")
			return
		case !originAllowed(origin):
			writeError(w, http.StatusForbidden, "origin not allowed")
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
			writeError(w, http.StatusUnauthorized, "missing or wrong pairing key")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		next.ServeHTTP(w, r)
	})
}

func hostAllowed(host string, allowed []string) bool {
	for _, h := range allowed {
		if host == h {
			return true
		}
	}
	return false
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
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	list := make([]map[string]string, 0, len(registered))
	for _, p := range registered {
		list = append(list, map[string]string{"name": p.Name, "path": p.Path})
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) listDesigns(w http.ResponseWriter, r *http.Request) {
	root := r.URL.Query().Get("project")
	if root == "" {
		writeError(w, http.StatusBadRequest, "project required")
		return
	}
	s.respond(w, root, "list_designs", nil)
}

func (s *Server) createDesign(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Project string `json:"project"`
		Name    string `json:"name"`
	}
	if !readBody(w, r, &body) {
		return
	}
	payload, _ := json.Marshal(map[string]string{"name": body.Name})
	s.respond(w, body.Project, "create_design", payload)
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
	if !readBody(w, r, &body) {
		return
	}
	payload, _ := json.Marshal(map[string]string{"filePath": body.FilePath, "url": body.URL, "capture": body.Capture})
	result, err := s.cfg.Call(ClientID, body.Project, "import_page", payload)
	if err != nil {
		s.fail(w, err)
		return
	}
	filePath, _ := json.Marshal(map[string]string{"filePath": body.FilePath})
	for _, tool := range []string{"save", "open_design"} {
		if _, err := s.cfg.Call(ClientID, body.Project, tool, filePath); err != nil {
			s.fail(w, err)
			return
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(result)
}

func (s *Server) respond(w http.ResponseWriter, root, tool string, payload json.RawMessage) {
	result, err := s.cfg.Call(ClientID, root, tool, payload)
	if err != nil {
		s.fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(result)
}

func (s *Server) fail(w http.ResponseWriter, err error) {
	if s.cfg.Retry != nil && errors.Is(err, s.cfg.Retry) {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	writeError(w, http.StatusBadRequest, err.Error())
}

// readBody decodes the JSON request body into v, answering the client itself
// when it cannot.
func readBody(w http.ResponseWriter, r *http.Request, v any) bool {
	err := json.NewDecoder(r.Body).Decode(v)
	if _, tooLarge := errors.AsType[*http.MaxBytesError](err); tooLarge {
		writeError(w, http.StatusRequestEntityTooLarge, "request body too large")
		return false
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return false
	}
	return true
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
