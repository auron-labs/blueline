// Command harness serves seeded Blueline views as mygo-mcp fixtures. It needs no
// window or display, so it cannot host system webviews or OS dialogs. The
// fixtures are 1280 wide to stay inside the harness's total pixel budget.
package main

import (
	"blueline/internal/editor"
	"context"
	"flag"
	"log"
	"os"
	"os/signal"
	"syscall"

	mygomcp "github.com/auron-labs/mygo-mcp"
	"github.com/egoist/mygo/ui"
)

func main() {
	address := flag.String("listen", "127.0.0.1:8080", "explicit loopback IP:port")
	fixtures := flag.String("fixtures", "fixtures", "directory holding the Blueline fixture documents")
	flag.Parse()

	// Keep the project list and preferences out of the user's real config.
	config, err := os.MkdirTemp("", "blueline-harness-config-")
	if err != nil {
		log.Fatal(err)
	}
	defer os.RemoveAll(config)
	os.Setenv("XDG_CONFIG_HOME", config)
	os.Setenv("HOME", config)

	sized := func(name string, height int, build func(string) (func(*ui.Context), func(), error)) mygomcp.Fixture {
		return mygomcp.Fixture{
			Name: name, Width: 1280, Height: height,
			Factory: func() (func(*ui.Context), func(), error) { return build(*fixtures) },
		}
	}
	fixture := func(name string, build func(string) (func(*ui.Context), func(), error)) mygomcp.Fixture {
		return sized(name, 900, build)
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
		// Taller than the rest so more of the inspector shows at once.
		sized("Fills", 1100, editor.HarnessFills),
		sized("Fills dragged", 1100, editor.HarnessFillsDragged),
		sized("Image crop", 1100, editor.HarnessImageCrop),
		sized("Image crop dragged", 1100, editor.HarnessImageCropDragged),
		sized("Effects", 1100, editor.HarnessEffects),
		sized("Icons", 1100, editor.HarnessIcons),
	})
	if err != nil {
		log.Printf("harness: %v", err)
		stop()
		os.RemoveAll(config)
		os.Exit(1)
	}
}
