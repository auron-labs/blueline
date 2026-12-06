//go:build ruleguard

package gorules

import "github.com/quasilyte/go-ruleguard/dsl"

// Node properties and child lists change only through the operations in
// ble.go (Set, SetProps, AppendChild, AddChild, Insert, Remove, Move),
// parsing and cloning, and the layout copies in resolve.go. Anything else
// would escape change tracking.
func nodeStorageWrites(m dsl.Matcher) {
	m.Import("blueline/internal/ble")
	m.Match(
		`$x.props = $_`,
		`$x.children = $_`,
		`$x.props, $_ = $_, $_`,
		`$_, $x.children = $_, $_`,
		`$x.props[$_] = $_`,
		`$x.children[$_] = $_`,
		`delete($x.props, $_)`,
		`clear($x.props)`,
		`clear($x.children)`,
	).
		Where(m["x"].Type.Is(`*ble.Node`) && !m.File().Name.Matches(`(^|/)(ble|resolve)\.go$`)).
		Report(`write Node properties and children through Set, SetProps, AppendChild, Document.AddChild, Document.Insert, Node.Remove or Document.Move`)
}

// The slice returned by Children is the node's own child list.
func nodeChildrenWrites(m dsl.Matcher) {
	m.Import("blueline/internal/ble")
	m.Match(
		`$x.Children()[$_] = $_`,
		`copy($x.Children(), $_)`,
		`clear($x.Children())`,
		`slices.Reverse($x.Children())`,
		`slices.Sort($x.Children())`,
		`slices.SortFunc($x.Children(), $_)`,
		`slices.SortStableFunc($x.Children(), $_)`,
		`slices.Delete($x.Children(), $_, $_)`,
		`slices.Insert($x.Children(), $_, $*_)`,
	).
		Where(m["x"].Type.Is(`*ble.Node`)).
		Report(`the slice from Children is read-only; use Document.AddChild, Document.Insert, Node.Remove or Document.Move`)
}

// A GUI process on Windows has no console, so every console program it starts
// opens a terminal window unless the child is created without one. Start
// children through hideconsole.CommandContext, which does that. The exceptions
// are macOS-only code, tests, developer tools that run from a terminal and the
// agent kill, which has no context to pass.
func childProcesses(m dsl.Matcher) {
	m.Import("os/exec")
	m.Match(`exec.Command($*_)`, `exec.CommandContext($*_)`).
		Where(!m.File().PkgPath.Matches(`internal/hideconsole$`) &&
			!m.File().Name.Matches(`(^|/)(cmd/genlucide/main|cmd/blueline/e2e|internal/agent/process_windows|[^/]+_darwin|[^/]+_test)\.go$`)).
		Report(`start child processes with hideconsole.CommandContext so Windows does not open a terminal window`)
}
