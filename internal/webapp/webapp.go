// Package webapp serves the Blueline editor to browsers for `blueline-cli
// serve`: the editor compiled to WebAssembly, the files it reads and writes on
// this machine, the projects it locks, and the tool calls agents make on the
// projects a browser has open.
package webapp

import (
	"blueline/internal/agent"
	"blueline/internal/docpath"
	"blueline/internal/httpjson"
	"blueline/internal/projectlock"
	"blueline/internal/toolbus"
	"blueline/internal/toolhost"
	"blueline/internal/webapp/wire"
	"context"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/auron-labs/mygo/framework/errorreport"
	"github.com/auron-labs/mygo/framework/logging"
)

//go:embed client.js
var clientJS []byte

const (
	// sessionExpiry is how long a session lives without a request. The editor
	// keeps a request for tool calls open while it runs, so only a closed or
	// frozen tab goes this long.
	sessionExpiry = 90 * time.Second
	// pollWait is how long a request for tool calls waits for one.
	pollWait = 25 * time.Second
)

var errSessionClosed = errors.New("the Blueline browser tab that had this project open was closed")

// errSessionEnded answers a request for a session that has ended. 410 tells
// the tab to reload: what it holds may now be another session's.
const errSessionEnded = "this Blueline session has ended; reload the page"

// maxBody bounds a JSON request body; a tool result with an image is the
// largest.
const maxBody = 64 << 20

// Yielder hands a project over from the tool host that has it.
type Yielder interface {
	Yield(root string) error
}

// Server is the web server of `blueline-cli serve`.
type Server struct {
	where string     // the address browsers reach it at, http://host:port
	files *fileRoots // what browsers may read and write
	env   map[string]string
	app   *assets
	tools Yielder
	// toolSock is the socket agents of the tabs' turns call tools on.
	toolSock  string
	stopTools func()

	mu        sync.Mutex
	sessions  map[string]*session
	held      map[string]*session // canonical project root -> the session holding it
	providers []agent.Provider    // the agents found last
	permits   map[string]chan agent.Decision
	turnTabs  map[string]*session // agent turn token -> the tab that started the turn
}

// session is one browser tab running the editor.
type session struct {
	id       string
	seen     time.Time
	locks    map[string]*projectlock.Lock
	calls    chan *call      // waiting for the tab to take them
	sent     map[int64]*call // taken, waiting for their result
	closed   chan struct{}
	nextCall int64
}

type call struct {
	ID       int64           `json:"id"`
	ClientID string          `json:"clientId"`
	Root     string          `json:"root"`
	CodeRoot string          `json:"codeRoot"`
	Name     string          `json:"name"`
	Payload  json.RawMessage `json:"payload"`
	reply    chan callResult
}

type callResult struct {
	Result json.RawMessage `json:"result"`
	Error  string          `json:"error"`
}

// New returns the server for browsers reaching it at where. Tool calls for
// projects no browser holds are left to tools, which yields a project before
// a browser takes it. tmp is the browsers' temporary folder.
func New(where, tmp string, tools Yielder) (*Server, error) {
	app, err := loadAssets()
	if err != nil {
		return nil, err
	}
	env, err := browserEnv(tmp)
	if err != nil {
		return nil, err
	}
	roots, err := newFileRoots(tmp)
	if err != nil {
		return nil, err
	}
	s := &Server{where: where, files: roots, env: env, app: app, tools: tools, sessions: map[string]*session{}, held: map[string]*session{}, permits: map[string]chan agent.Decision{}, turnTabs: map[string]*session{}}
	if err := s.serveAgentTools(filepath.Join(tmp, "tools.sock")); err != nil {
		return nil, err
	}
	return s, nil
}

// browserEnv is the editor's environment in the browser: this machine's
// folders, so the paths it builds are the ones the server reads and writes.
func browserEnv(tmp string) (map[string]string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("find the home folder: %w", err)
	}
	config, err := os.UserConfigDir()
	if err != nil {
		return nil, fmt.Errorf("find the configuration folder: %w", err)
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return nil, fmt.Errorf("find the cache folder: %w", err)
	}
	env := map[string]string{"HOME": home, "XDG_CONFIG_HOME": config, "XDG_CACHE_HOME": cache, "TMPDIR": tmp}
	// The editor names blueline-cli in the agent requests it builds; the
	// server's own copy is the one that runs.
	if cli, err := toolhost.CLIPath(); err == nil {
		env[toolhost.CLIEnv] = cli
	}
	for _, k := range []string{"SENTRY_ENVIRONMENT", "SENTRY_RELEASE"} {
		if v := os.Getenv(k); v != "" {
			env[k] = v
		}
	}
	return env, nil
}

// Run ends the sessions of tabs that stop polling. When ctx ends it closes
// every session, the agents' tool socket and the agent sessions; Handler
// serves the requests themselves.
func (s *Server) Run(ctx context.Context) {
	tick := time.NewTicker(sessionExpiry / 3)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			s.mu.Lock()
			for _, sess := range s.sessions {
				s.closeLocked(sess) //nolint:contextcheck // shutdown closing has no request to bound it
			}
			s.mu.Unlock()
			if s.stopTools != nil {
				s.stopTools()
			}
			agent.CloseAllSessions() //nolint:contextcheck // ending agents as serve stops has no request to bound it
			return
		case now := <-tick.C:
			s.mu.Lock()
			for _, sess := range s.sessions {
				if now.Sub(sess.seen) > sessionExpiry {
					slog.Info("serve: session expired", "session", sess.id)
					s.closeLocked(sess) //nolint:contextcheck // the expiry sweep has no request to bound it
				}
			}
			s.mu.Unlock()
		}
	}
}

// Handler serves the editor page, its WebAssembly and loader, and the tabs'
// API under /api, whose responses browsers may not cache.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.page)
	mux.HandleFunc("GET /client.js", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(clientJS)
	})
	mux.HandleFunc("GET /wasm_exec.js", s.app.serveLoader)
	mux.HandleFunc("GET /blueline.wasm", s.app.serveWasm)
	mux.HandleFunc("POST /api/session", s.openSession)
	mux.HandleFunc("POST /api/session/close", s.closeSession)
	mux.HandleFunc("POST /api/lock", s.withSession(s.lock))
	mux.HandleFunc("POST /api/unlock", s.withSession(s.unlock))
	mux.HandleFunc("GET "+wire.CallsPath, s.withSession(s.nextCall))
	mux.HandleFunc("POST "+wire.CallResultPath, s.withSession(s.callResult))
	mux.HandleFunc("POST /api/fs/{op}", s.withSession(s.fs))
	mux.HandleFunc("POST /api/agent/providers", s.withSession(s.agentProviders))
	mux.HandleFunc("POST /api/agent/options", s.withSession(s.agentOptions))
	mux.HandleFunc("POST /api/agent/turn", s.withSession(s.agentTurn))
	mux.HandleFunc("POST /api/agent/permit", s.withSession(s.agentPermit))
	mux.HandleFunc("POST /api/agent/close", s.withSession(s.closeAgentSession))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The browser would otherwise keep a 410 or 204 of /api/calls, which
		// varies by the session header, and replay it to the next tab.
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		mux.ServeHTTP(w, r)
	})
}

// pageTemplate is the page that loads the editor. client.js gets the
// numbering of the filesystem flags fs.go reads and the request headers.
var pageTemplate = template.Must(template.New("page").Parse(`<!doctype html>
<html lang="en">
  <head>
    <meta charset="utf-8" />
    <meta name="viewport" content="width=device-width, initial-scale=1" />
    <title>Blueline</title>
    <style>
      :root { color-scheme: light dark; }
      html, body { margin: 0; height: 100%; overflow: hidden; }
      body { display: flex; align-items: center; justify-content: center; color: #8e8e93;
        font: 13px system-ui, -apple-system, "Segoe UI", Roboto, sans-serif; }
      #blueline-lost { position: fixed; top: 12px; left: 50%; transform: translateX(-50%); z-index: 2147483647;
        padding: 10px 14px; border-radius: 8px; background: #b91c1c; color: #fff; font-weight: 500; }
    </style>
  </head>
  <body>
    <p id="blueline-loading">Loading Blueline…</p>
    <script src="client.js"></script>
    <script src="wasm_exec.js"></script>
    <script>
      blueline.start({{.Wasm}}, {{.FS}}, {{.Headers}}).catch((e) => {
        document.getElementById("blueline-loading").textContent = "Blueline did not load: " + e.message
      })
    </script>
  </body>
</html>
`))

func (s *Server) page(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	data := struct {
		Wasm    string
		FS      map[string]int
		Headers map[string]string
	}{"blueline.wasm?v=" + s.app.version, fsConstants, map[string]string{"session": wire.SessionHeader, "args": wire.ArgsHeader}}
	if err := pageTemplate.Execute(w, data); err != nil {
		logging.ReportUnexpected(r.Context(), slog.Default(), "Server.page", "webapp", err)
	}
}

func (s *Server) openSession(w http.ResponseWriter, _ *http.Request) {
	sess := &session{
		id: rand.Text(), seen: time.Now(), locks: map[string]*projectlock.Lock{},
		calls: make(chan *call, 64), sent: map[int64]*call{}, closed: make(chan struct{}),
	}
	s.mu.Lock()
	s.sessions[sess.id] = sess
	s.mu.Unlock()
	env := maps.Clone(s.env)
	env[wire.SessionEnv] = sess.id
	httpjson.Write(w, http.StatusOK, map[string]any{"id": sess.id, "env": env})
}

// closeSession ends a tab's session as the tab goes away. The tab sends it as
// a beacon, which carries no headers.
func (s *Server) closeSession(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	if sess := s.sessions[r.URL.Query().Get("id")]; sess != nil {
		s.closeLocked(sess) //nolint:contextcheck // the beacon carries no headers to bound it
	}
	s.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

// closeLocked releases the session's projects and fails its calls. s.mu is held.
func (s *Server) closeLocked(sess *session) {
	delete(s.sessions, sess.id)
	for root, l := range sess.locks {
		delete(s.held, root)
		if err := l.Release(); err != nil {
			logging.ReportUnexpected(context.Background(), slog.Default(), "Server.closeLocked", "webapp", err)
		}
	}
	for token, tab := range s.turnTabs {
		if tab == sess {
			delete(s.turnTabs, token)
		}
	}
	close(sess.closed)
}

// withSession runs h for the session the request names, answering
// errSessionEnded when it has ended.
func (s *Server) withSession(h func(http.ResponseWriter, *http.Request, *session)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		sess := s.sessions[r.Header.Get(wire.SessionHeader)]
		if sess != nil {
			sess.seen = time.Now()
		}
		s.mu.Unlock()
		if sess == nil {
			httpjson.Error(w, http.StatusGone, errSessionEnded)
			return
		}
		h(w, r, sess)
		s.mu.Lock()
		sess.seen = time.Now()
		s.mu.Unlock()
	}
}

// args decodes the request's arguments, sent in a header so that the body
// can carry a file's bytes.
func args(r *http.Request, v any) error {
	raw, err := url.QueryUnescape(r.Header.Get(wire.ArgsHeader))
	if err != nil {
		return fmt.Errorf("arguments: %w", err)
	}
	if err := json.Unmarshal([]byte(raw), v); err != nil {
		return fmt.Errorf("arguments: %w", err)
	}
	return nil
}

func (s *Server) lock(w http.ResponseWriter, r *http.Request, sess *session) {
	var in struct {
		Root string `json:"root"`
	}
	if err := args(r, &in); err != nil {
		httpjson.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	result := map[string]any{"error": ""}
	if err := s.take(sess, in.Root); err != nil {
		result["error"] = err.Error()
	}
	writeResult(w, result, nil)
}

// take gives sess the project at root, after the tool host saves and lets go
// of it. The save can take a while, so other requests go on meanwhile.
func (s *Server) take(sess *session, root string) error {
	root = docpath.Canonical(root)
	if !s.files.isProject(root) {
		return fmt.Errorf("%s is not one of your Blueline projects", root)
	}
	s.mu.Lock()
	held := sess.locks[root] != nil
	s.mu.Unlock()
	if held {
		return nil
	}
	if err := s.tools.Yield(root); err != nil {
		return err
	}
	l, err := projectlock.Acquire(root, projectlock.Holder{Kind: projectlock.KindWeb, Where: s.where})
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	select {
	case <-sess.closed:
		if err := l.Release(); err != nil {
			logging.ReportUnexpected(context.Background(), slog.Default(), "Server.take", "webapp", err)
		}
		return errSessionClosed
	default:
	}
	sess.locks[root] = l
	s.held[root] = sess
	return nil
}

func (s *Server) unlock(w http.ResponseWriter, r *http.Request, sess *session) {
	var in struct {
		Root string `json:"root"`
	}
	if err := args(r, &in); err != nil {
		httpjson.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	root := docpath.Canonical(in.Root)
	s.mu.Lock()
	if l := sess.locks[root]; l != nil {
		delete(sess.locks, root)
		delete(s.held, root)
		if err := l.Release(); err != nil {
			logging.ReportUnexpected(context.Background(), slog.Default(), "Server.unlock", "webapp", err)
		}
	}
	s.mu.Unlock()
	writeResult(w, map[string]any{}, nil)
}

// Route is the tool host's route for calls on a project a tab holds: they run
// in that tab's editor, as in the app.
func (s *Server) Route(root string) toolbus.Handler {
	s.mu.Lock()
	sess := s.held[root]
	s.mu.Unlock()
	if sess == nil {
		return nil
	}
	return func(clientID, projectRoot, codeRoot, name string, payload json.RawMessage) (json.RawMessage, error) {
		return s.relay(sess, &call{ClientID: clientID, Root: projectRoot, CodeRoot: codeRoot, Name: name, Payload: payload})
	}
}

func (s *Server) relay(sess *session, c *call) (json.RawMessage, error) {
	c.reply = make(chan callResult, 1)
	s.mu.Lock()
	sess.nextCall++
	c.ID = sess.nextCall
	s.mu.Unlock()
	select {
	case sess.calls <- c:
	case <-sess.closed:
		return nil, errSessionClosed
	}
	select {
	case res := <-c.reply:
		if res.Error != "" {
			return nil, errors.New(res.Error)
		}
		return res.Result, nil
	case <-sess.closed:
		return nil, errSessionClosed
	}
}

// nextCall hands the tab the next tool call to run, waiting for one a while.
func (s *Server) nextCall(w http.ResponseWriter, r *http.Request, sess *session) {
	timer := time.NewTimer(pollWait)
	defer timer.Stop()
	select {
	case c := <-sess.calls:
		s.mu.Lock()
		sess.sent[c.ID] = c
		s.mu.Unlock()
		httpjson.Write(w, http.StatusOK, c)
	case <-timer.C:
		w.WriteHeader(http.StatusNoContent)
	case <-sess.closed:
		httpjson.Error(w, http.StatusGone, errSessionEnded)
	case <-r.Context().Done():
	}
}

func (s *Server) callResult(w http.ResponseWriter, r *http.Request, sess *session) {
	var in struct {
		ID int64 `json:"id"`
	}
	if err := args(r, &in); err != nil {
		httpjson.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	var res callResult
	if !httpjson.Decode(w, r, &res, maxBody) {
		return
	}
	s.mu.Lock()
	c := sess.sent[in.ID]
	delete(sess.sent, in.ID)
	s.mu.Unlock()
	if c != nil {
		c.reply <- res
	}
	w.WriteHeader(http.StatusNoContent)
}

// writeResult answers a synchronous request from client.js: the result's
// length as 4 bytes big-endian, the result as JSON, then data. client.js's
// request reads it back.
func writeResult(w http.ResponseWriter, result any, data []byte) {
	raw, err := json.Marshal(result)
	if err != nil {
		errorreport.Capture(err, "writeResult", "webapp")
		httpjson.Error(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	var n [4]byte
	binary.BigEndian.PutUint32(n[:], uint32(len(raw))) //nolint:gosec // a result is far below 4 GiB
	_, _ = w.Write(n[:])
	_, _ = w.Write(raw)
	_, _ = w.Write(data) //nolint:gosec // a file's bytes for client.js, sent as octet-stream and never sniffed
}

// assets are the editor's WebAssembly, gzipped, and Go's loader for it.
type assets struct {
	wasmGz  []byte
	loader  []byte
	version string
}

func (a *assets) serveLoader(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(a.loader)
}

func (a *assets) serveWasm(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/wasm")
	w.Header().Set("Content-Encoding", "gzip")
	w.Header().Set("Vary", "Accept-Encoding")
	if r.URL.Query().Get("v") == a.version {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	}
	_, _ = w.Write(a.wasmGz)
}

func versionOf(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:8])
}
