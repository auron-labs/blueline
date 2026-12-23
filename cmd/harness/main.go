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

type factory = func(fixtures string) (func(), func(), error)

func main() {
	address := flag.String("listen", "127.0.0.1:8080", "explicit loopback IP:port")
	fixtures := flag.String("fixtures", "fixtures", "directory holding the Blueline fixture documents")
	only := flag.String("only", "", "comma-separated names of the fixtures to serve")
	flag.Parse()

	sized := func(name string, width, height int, build factory) mygomcp.Fixture {
		return mygomcp.Fixture{
			Name: name, Width: width, Height: height,
			Factory: func() (func(), func(), error) { return build(*fixtures) },
		}
	}
	fixture := func(name string, build factory) mygomcp.Fixture { return sized(name, 1280, 900, build) }
	agentSidebar := func(name, state string) mygomcp.Fixture {
		return sized(name, 360, 734, editor.HarnessAgentSidebar(state))
	}
	assets := func(name, state string) mygomcp.Fixture { return sized(name, 360, 734, editor.HarnessAssets(state)) }
	all := []mygomcp.Fixture{
		sized("Home", 1440, 900, editor.HarnessHome),
		sized("Home first run", 1440, 900, editor.HarnessHomeFirstRun),
		fixture("Editor", editor.HarnessEditor),
		sized("Editor window", 1600, 900, editor.HarnessEditor),
		sized("Inspector nothing selected", 1600, 900, editor.HarnessInspector("nothing")),
		sized("Inspector no system", 1600, 900, editor.HarnessInspector("unlinked")),
		sized("Inspector system switch", 1600, 900, editor.HarnessInspector("switch")),
		sized("Inspector design", 1600, 900, editor.HarnessInspector("design")),
		sized("Inspector instance", 1600, 900, editor.HarnessInspector("instance")),
		sized("Inspector project", 1600, 900, editor.HarnessInspector("project")),
		sized("Inspector settings", 1600, 900, editor.HarnessInspector("settings")),
		sized("Sidebar", 1440, 900, editor.HarnessSidebar),
		sized("Command palette", 1440, 900, editor.HarnessCommandPalette),
		sized("Find on canvas", 1600, 900, editor.HarnessFind),
		sized("Canvas labels far", 1440, 900, editor.HarnessCanvasLabels(0.09)),
		sized("Canvas labels mid", 1440, 900, editor.HarnessCanvasLabels(0.25)),
		sized("Canvas labels near", 1440, 900, editor.HarnessCanvasLabels(0.5)),
		sized("Design system", 1440, 900, editor.HarnessDesignSystem("")),
		sized("Design system agent", 1440, 900, editor.HarnessDesignSystem("agent")),
		sized("Design system search", 1440, 900, editor.HarnessDesignSystem("search")),
		sized("Design system overview", 1440, 900, editor.HarnessDesignSystem("overview")),
		sized("Design system guidance", 1440, 900, editor.HarnessDesignSystem("guidance")),
		sized("Design system token", 1440, 900, editor.HarnessDesignSystem("token")),
		sized("Design system new colour", 1440, 900, editor.HarnessDesignSystem("new-colour")),
		sized("Design system spacing", 1440, 900, editor.HarnessDesignSystem("spacing")),
		sized("Design system text style", 1440, 900, editor.HarnessDesignSystem("text-style")),
		sized("Design system component", 1440, 900, editor.HarnessDesignSystem("component")),
		sized("Versions", 1440, 900, editor.HarnessVersions("")),
		sized("Versions loading", 1440, 900, editor.HarnessVersions("loading")),
		sized("Versions unreadable", 1440, 900, editor.HarnessVersions("unreadable")),
		sized("Versions empty", 1440, 900, editor.HarnessVersions("empty")),
		sized("Browser open", 1440, 900, editor.HarnessBrowser(true)),
		sized("Browser closed", 1440, 900, editor.HarnessBrowser(false)),
		sized("Browser picking", 1440, 900, editor.HarnessBrowserPicking),
		{Name: "Settings page", Width: 1440, Height: 900, Factory: editor.HarnessSettings},
		{Name: "Project settings", Width: 1440, Height: 900, Factory: editor.HarnessProjectSettings},
		{Name: "Keyboard shortcuts", Width: 520, Height: 740, Factory: editor.HarnessShortcuts},
		sized("Editor layers", 1600, 900, editor.HarnessLayers),
		sized("Editor comments", 1600, 900, editor.HarnessComments(false)),
		sized("Editor comment draft", 1600, 900, editor.HarnessComments(true)),
		assets("Assets components", "components"),
		assets("Assets tokens", "tokens"),
		assets("Assets search", "search"),
		assets("Assets empty", "empty"),
		fixture("Agent panel", editor.HarnessAgent),
		fixture("Agent working", editor.HarnessAgentWorking),
		fixture("Agent permission", editor.HarnessAgentPermission),
		fixture("Agent delete", editor.HarnessAgentDelete),
		sized("Agent changed screens", 1600, 900, editor.HarnessChangedScreens),
		agentSidebar("Agent sidebar new", "new"),
		agentSidebar("Agent sidebar running", "running"),
		agentSidebar("Agent sidebar permission", "permission"),
		agentSidebar("Agent sidebar permissions answered", "permission-done"),
		agentSidebar("Agent sidebar permission with history", "permission-back"),
		agentSidebar("Agent sidebar sub-agents with history", "subagents-back"),
		agentSidebar("Agent sidebar sub-agents", "subagents"),
		agentSidebar("Agent sidebar sub-agent permission", "subagent-permission"),
		agentSidebar("Agent sidebar sub-agents done", "subagents-done"),
		agentSidebar("Agent feed thinking", "feed-thinking"),
		agentSidebar("Agent feed live", "feed-live"),
		agentSidebar("Agent feed code tools", "feed-code"),
		agentSidebar("Agent feed design tools", "feed-design"),
		agentSidebar("Agent feed output", "feed-output"),
		agentSidebar("Agent feed diff", "feed-diff"),
		agentSidebar("Agent feed args", "feed-args"),
		agentSidebar("Agent feed failed", "feed-failed"),
		agentSidebar("Agent feed plan done", "feed-plan-done"),
		agentSidebar("Agent feed plan collapsed", "feed-plan-collapsed"),
		agentSidebar("Agent feed notices", "feed-notices"),
		agentSidebar("Agent feed finished folded", "feed-folded"),
		agentSidebar("Agent feed finished opened", "feed-opened"),
		agentSidebar("Agent feed ended", "feed-ended"),
		agentSidebar("Agent usage popover", "usage"),
		agentSidebar("Agent usage popover tokens only", "usage-tokens"),
		agentSidebar("Agent sidebar history", "history"),
		agentSidebar("Agent slash menu", "skills"),
		agentSidebar("Agent slash menu filtered", "skills-filtered"),
		agentSidebar("Agent slash menu no match", "skills-none"),
		agentSidebar("Agent slash menu added skill", "skills-added"),
		agentSidebar("Agent model menu levels", "levels"),
		agentSidebar("Agent model menu models", "models"),
		fixture("Design check", editor.HarnessChecks),
		fixture("Missing font", editor.HarnessMissingFont),
		// Taller than the rest so more of the inspector shows at once.
		sized("Fills", 1280, 1100, editor.HarnessFills),
		sized("Fills dragged", 1280, 1100, editor.HarnessFillsDragged),
		sized("Image crop", 1280, 1100, editor.HarnessImageCrop),
		sized("Image crop dragged", 1280, 1100, editor.HarnessImageCropDragged),
		sized("Effects", 1280, 1100, editor.HarnessEffects),
		sized("Icons", 1280, 1100, editor.HarnessIcons),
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
		os.Exit(1) //nolint:gocritic // stop() already ran; os.Exit only skips the deferred copy
	}
}
