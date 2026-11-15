//go:build e2e

// Development build for live testing (`go build -tags e2e`): MyGo's
// automation socket listens when MYGO_AUTOMATION names a path, and Go's
// pprof endpoints serve on BLUELINE_PPROF (a loopback host:port) when set.
package main

import (
	"log"
	"net/http"
	_ "net/http/pprof"
	"os"

	_ "github.com/egoist/mygo/plugins/automation"
)

func init() {
	addr := os.Getenv("BLUELINE_PPROF")
	if addr == "" {
		return
	}
	go func() { log.Printf("pprof: %v", http.ListenAndServe(addr, nil)) }()
}
