// Command harness serves seeded Penpoc views as mygo-mcp fixtures. It needs no
// window or display, so it cannot host system webviews or OS dialogs.
package main

import (
	"context"
	"flag"
	"log"
	"os"
	"os/signal"
	"syscall"

	mygomcp "github.com/auron-labs/mygo-mcp"
	"github.com/egoist/mygo/ui"

	"penpoc/internal/editor"
)

func main() {
	address := flag.String("listen", "127.0.0.1:8080", "explicit loopback IP:port")
	fixtures := flag.String("fixtures", "fixtures", "directory holding the Penpoc fixture documents")
	flag.Parse()

	// Keep the project list and preferences out of the user's real config.
	config, err := os.MkdirTemp("", "penpoc-harness-config-")
	if err != nil {
		log.Fatal(err)
	}
	defer os.RemoveAll(config)
	os.Setenv("XDG_CONFIG_HOME", config)
	os.Setenv("HOME", config)

	fixture := func(name string, build func(string) (func(*ui.Context), func(), error)) mygomcp.Fixture {
		return mygomcp.Fixture{
			Name: name, Width: 1440, Height: 900,
			Factory: func() (func(*ui.Context), func(), error) { return build(*fixtures) },
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	err = mygomcp.Run(ctx, *address, []mygomcp.Fixture{
		fixture("Dashboard", editor.HarnessDashboard),
		fixture("Editor", editor.HarnessEditor),
		fixture("Agent panel", editor.HarnessAgent),
		fixture("Agent working", editor.HarnessAgentWorking),
		fixture("Agent permission", editor.HarnessAgentPermission),
		fixture("Agent delete", editor.HarnessAgentDelete),
		fixture("Design check", editor.HarnessChecks),
		fixture("Missing font", editor.HarnessMissingFont),
	})
	if err != nil {
		log.Printf("harness: %v", err)
		stop()
		os.RemoveAll(config)
		os.Exit(1)
	}
}
