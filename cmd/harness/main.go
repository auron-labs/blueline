//go:build harness

// Command harness serves seeded Blueline views as mygo-mcp fixtures. It needs no
// window or display, so it cannot host system webviews or OS dialogs. mygo-mcp
// serves at most 16 fixtures within a total pixel budget, so -only names the
// ones to serve.
package main

import (
	"blueline/internal/cliexit"
	"blueline/internal/editor"
	"blueline/internal/fonts"
	"context"
	"flag"
	"log"
	"os"
	"slices"
	"strings"

	mygomcp "github.com/auron-labs/mygo/mygomcp"
)

func main() {
	address := flag.String("listen", "127.0.0.1:8080", "explicit loopback IP:port")
	fixtures := flag.String("fixtures", "fixtures", "directory holding the Blueline fixture documents")
	only := flag.String("only", "", "comma-separated names of the fixtures to serve")
	flag.Parse()

	harness := editor.HarnessFixtures()
	all := make([]mygomcp.Fixture, 0, len(harness))
	for _, f := range harness {
		all = append(all, mygomcp.Fixture{
			Name: f.Name, Width: f.Width, Height: f.Height,
			Factory: func() (func(), func(), error) { return f.Build(*fixtures) },
		})
	}
	names := make([]string, len(all))
	for i, f := range all {
		names[i] = f.Name
	}
	if *only == "" {
		log.Fatalf("harness: name the fixtures to serve with -only, from: %s", strings.Join(names, ", "))
	}
	requested := strings.Split(*only, ",")
	served := make([]mygomcp.Fixture, 0, len(requested))
	for _, name := range requested {
		i := slices.Index(names, strings.TrimSpace(name))
		if i < 0 {
			log.Fatalf("harness: no fixture named %q", name)
		}
		served = append(served, all[i])
	}

	// Screenshots must use the interface font the app ships, not a system fallback.
	if err := fonts.Register(); err != nil {
		log.Fatal(err)
	}

	// Keep the project list and preferences out of the user's real config.
	config, err := os.MkdirTemp("", "blueline-harness-config-")
	if err != nil {
		log.Fatal(err)
	}
	for _, name := range []string{"XDG_CONFIG_HOME", "HOME"} {
		if err := os.Setenv(name, config); err != nil {
			_ = os.RemoveAll(config)
			log.Fatal(err)
		}
	}
	defer func() { _ = os.RemoveAll(config) }()

	ctx, stop := cliexit.InterruptContext(context.Background())
	defer stop()
	err = mygomcp.Run(ctx, *address, served)
	if err != nil {
		log.Printf("harness: %v", err)
		stop()
		_ = os.RemoveAll(config)
		os.Exit(1) //nolint:gocritic // stop() and the config removal already ran; os.Exit only skips their deferred repeats
	}
}
