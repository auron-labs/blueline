// Package wire names what blueline-cli serve and the editor it serves agree on
// over HTTP. It is a package of its own so the editor built for browsers can
// use the names without linking the server.
package wire

const (
	// SessionHeader carries the tab's session id on every request; "new"
	// asks for a session.
	SessionHeader = "X-Blueline-Session"
	// ArgsHeader carries a synchronous request's arguments, URL-escaped JSON.
	ArgsHeader = "X-Blueline-Args"
	// SessionEnv is the editor's environment variable holding its session id.
	SessionEnv = "BLUELINE_WEB_SESSION"
	// CallsPath is where the editor waits for the next tool call to run.
	CallsPath = "/api/calls"
	// CallResultPath is where the editor posts a tool call's result.
	CallResultPath = "/api/calls/result"
)
