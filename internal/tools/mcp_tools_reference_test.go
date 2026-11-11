package tools

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// pinnedPenDevTools reads the tools/list captures in reference/ and returns
// the tools of each file in order.
func pinnedPenDevTools(t *testing.T, file string) []mcp.Tool {
	t.Helper()
	raw, err := os.ReadFile("../../reference/" + file)
	if err != nil {
		t.Fatal(err)
	}
	var tools []mcp.Tool
	for _, line := range strings.Split(string(raw), "\n") {
		var msg struct {
			Result struct {
				Tools []mcp.Tool `json:"tools"`
			} `json:"result"`
		}
		if json.Unmarshal([]byte(line), &msg) == nil {
			tools = append(tools, msg.Result.Tools...)
		}
	}
	return tools
}

// maquetteOnlyTools are the advertised tools pen.dev does not have. Adding a
// tool means deciding here whether it re-exports a pen.dev name (and so must
// match the pinned contract) or is Maquette's own.
var maquetteOnlyTools = []string{
	"create_design", "list_designs", "open_design", "rename_design", "delete_design",
	"create_design_system", "update_design_system", "attach_design_system",
	"import_tokens", "import_css_variables", "export_tokens", "delete_design_system",
	"list_libraries", "create_library", "add_library_to_project", "use_library", "stop_using_library",
	"bind_library_tokens", "get_library_update", "apply_library_update",
	"get_screenshot", "check_design",
	"list_comments", "add_comment", "resolve_comment", "export_for_agents",
}

// maquetteSchemaAdditions are the optional inputs Maquette adds to a pen.dev tool.
// The rest of the tool's schema must still match the pinned contract.
var maquetteSchemaAdditions = map[string][]string{"get_style": {"filePath"}}

func withoutMaquetteAdditions(t *testing.T, name string, schema any) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal([]byte(jsonOf(t, schema)), &out); err != nil {
		t.Fatal(err)
	}
	properties, _ := out["properties"].(map[string]any)
	for _, key := range maquetteSchemaAdditions[name] {
		if properties[key] == nil {
			t.Errorf("%s does not advertise %s", name, key)
		}
		delete(properties, key)
	}
	return out
}

func TestAdvertisedToolsMatchThePinnedPenDevContract(t *testing.T) {
	cs := connectMCP(t, shortSockPath(t))
	listed, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	advertised := map[string]*mcp.Tool{}
	for _, tool := range listed.Tools {
		if advertised[tool.Name] != nil {
			t.Errorf("tool %s is advertised twice", tool.Name)
		}
		advertised[tool.Name] = tool
	}

	// Every pen.dev tool Maquette advertises keeps the pinned input schema, apart
	// from maquetteSchemaAdditions, and annotations; the base captures' tools must all be advertised.
	penDev := map[string]bool{}
	for _, file := range []string{"mcp-tools-list.json", "mcp-tools-list-spawn.json"} {
		pinned := pinnedPenDevTools(t, file)
		if len(pinned) == 0 {
			t.Fatalf("%s lists no tools", file)
		}
		for _, want := range pinned {
			penDev[want.Name] = true
			got := advertised[want.Name]
			if got == nil {
				if file == "mcp-tools-list.json" {
					t.Errorf("pen.dev tool %s is not advertised", want.Name)
				}
				continue
			}
			if g, w := jsonOf(t, withoutMaquetteAdditions(t, want.Name, got.InputSchema)), jsonOf(t, want.InputSchema); g != w {
				t.Errorf("%s input schema differs from %s:\n got %s\nwant %s", want.Name, file, g, w)
			}
			if g, w := jsonOf(t, got.Annotations), jsonOf(t, want.Annotations); g != w {
				t.Errorf("%s annotations differ from %s:\n got %s\nwant %s", want.Name, file, g, w)
			}
		}
	}

	// save and browser are advertised by pen.dev only while connected to an
	// app, so the captures omit them; the reference records their names.
	reference, err := os.ReadFile("../../reference/REFERENCE.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"save", "browser"} {
		if !strings.Contains(string(reference), "`"+name+"`") {
			t.Errorf("reference does not record pen.dev's %s tool", name)
		}
		penDev[name] = true
		if advertised[name] == nil {
			t.Errorf("pen.dev tool %s is not advertised", name)
		}
	}

	// Maquette's own tools never reuse a pen.dev name, and nothing is
	// advertised without being one or the other.
	for _, name := range maquetteOnlyTools {
		if penDev[name] {
			t.Errorf("Maquette-only tool %s collides with a pen.dev name", name)
		}
		if advertised[name] == nil {
			t.Errorf("Maquette tool %s is not advertised", name)
		}
	}
	for name := range advertised {
		if !penDev[name] && !slices.Contains(maquetteOnlyTools, name) {
			t.Errorf("advertised tool %s is neither a pen.dev tool nor listed as Maquette-only", name)
		}
	}
}
