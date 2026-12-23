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
// are macOS-only code and tests.
func childProcesses(m dsl.Matcher) {
	m.Import("os/exec")
	m.Match(`exec.Command($*_)`, `exec.CommandContext($*_)`).
		Where(!m.File().PkgPath.Matches(`internal/hideconsole$`) &&
			!m.File().Name.Matches(`(^|/)[^/]+_(darwin|test)\.go$`)).
		Report(`start child processes with hideconsole.CommandContext so Windows does not open a terminal window`)
}

// Per-user folders (config, cache, runtime, history, locks, conversations)
// come from appdata, so every package agrees where Blueline keeps its state.
// The exceptions show or pass on the person's own folders, not Blueline's.
func perUserFolders(m dsl.Matcher) {
	m.Import("os")
	m.Match(`os.UserCacheDir()`, `os.UserConfigDir()`, `os.UserHomeDir()`).
		Where(!m.File().PkgPath.Matches(`internal/appdata$`) &&
			!m.File().Name.Matches(`(^|/)(webapp|cli_install|dashboard|settings|[^/]+_test)\.go$`)).
		Report(`use appdata for Blueline's per-user folders`)
}

// Design and design system file names, and the design folder, are spelled
// and matched by docpath, which applies one case rule. appdata's ~/.blueline
// is the per-user runtime folder, not a project's design folder.
func documentKinds(m dsl.Matcher) {
	m.Import("path/filepath")
	m.Import("strings")
	m.Match(`$x + $s`, `$s + $x`, `$x == $s`, `$x != $s`, `strings.HasSuffix($_, $s)`, `strings.TrimSuffix($_, $s)`,
		`strings.EqualFold($_, $s)`, `filepath.Join($s)`, `filepath.Join($_, $s)`, `filepath.Join($_, $s, $*_)`, `filepath.Join($_, $_, $s, $*_)`).
		Where(m["s"].Const && m["s"].Text.Matches(`^"\.(ble|lib\.ble|blueline)"$`) &&
			!m.File().PkgPath.Matches(`internal/(docpath|appdata)$`) &&
			!m.File().Name.Matches(`(^|/)(harness[^/]*|[^/]+_test)\.go$`)).
		Report(`use docpath's constants and IsDocument, IsLibrary or Title`)
}

// A relative path that starts with ".." is only one way out of a folder;
// filepath.IsLocal also refuses rooted, absolute and reserved names.
func pathContainment(m dsl.Matcher) {
	m.Import("strings")
	m.Match(`strings.HasPrefix($rel, "..")`).
		Report(`use filepath.IsLocal to test that a path stays inside a folder`)
}

// Waiting on another process goes through poll.Until, and waiting inside the
// process through a channel or context, in tests too. The exceptions are the
// frame-time sampler, the browser relay retry and the end-to-end driver.
func sleeps(m dsl.Matcher) {
	m.Import("time")
	m.Match(`time.Sleep($_)`).
		Where(!m.File().PkgPath.Matches(`internal/(poll|perf)$`) &&
			!m.File().Name.Matches(`(^|/)(web_js|e2e)\.go$`)).
		Report(`wait with poll.Until, a channel or a context instead of sleeping`)
}

// Random tokens are crypto/rand.Text and UUIDs google/uuid. The two
// exceptions keep a stored or documented hex form.
func randomTokens(m dsl.Matcher) {
	m.Import("crypto/rand")
	m.Match(`rand.Read($_)`).
		Where(!m.File().Name.Matches(`(^|/)(store|key|[^/]+_test)\.go$`)).
		Report(`use rand.Text for tokens or uuid.NewString for UUIDs`)
}

// Project locks go through projectlock, which keeps the holder beside the
// lock and offers a waiting acquire; toolbus owns the socket claim.
func projectLocks(m dsl.Matcher) {
	m.Import("github.com/gofrs/flock")
	m.Match(`flock.New($_)`).
		Where(!m.File().PkgPath.Matches(`internal/(projectlock|toolbus)$`) &&
			!m.File().Name.Matches(`(^|/)[^/]+_test\.go$`)).
		Report(`take a project lock with projectlock.Acquire or projectlock.Wait`)
}

// Interrupts end a command through cliexit, which also stops on a second one.
func interruptContexts(m dsl.Matcher) {
	m.Import("os/signal")
	m.Match(`signal.NotifyContext($*_)`).
		Where(!m.File().PkgPath.Matches(`internal/cliexit$`)).
		Report(`use cliexit.InterruptContext`)
}

// Production code does not ask whether it runs under test; tests pass what
// they need. ble checks incremental saves against full ones in every
// package's tests on purpose.
func testingInProduction(m dsl.Matcher) {
	m.Import("testing")
	m.Match(`testing.Testing()`).
		Where(!m.File().Name.Matches(`(^|/)(ops|[^/]+_test)\.go$`)).
		Report(`pass test settings in from the test instead of checking testing.Testing`)
}

// Tool and server names are owned by toolspec.
func toolNames(m dsl.Matcher) {
	m.Import("strings")
	m.Match(`$x + $s`, `$s + $x`, `$x == $s`, `$x != $s`, `strings.HasPrefix($_, $s)`, `strings.TrimPrefix($_, $s)`, `strings.Cut($_, $s)`).
		Where(m["s"].Const && m["s"].Text.Matches(`^"(blueline-cli|mcp__)"$`) &&
			!m.File().PkgPath.Matches(`internal/toolspec$`) &&
			!m.File().Name.Matches(`(^|/)[^/]+_test\.go$`)).
		Report(`use toolspec.CLIName or toolspec.QualifiedName`)
}

// Colours are written as hex by rgba.Color.Hex, in one case and with one
// rule for alpha.
func hexColours(m dsl.Matcher) {
	m.Import("fmt")
	m.Match(`fmt.Sprintf($f, $*_)`).
		Where(m["f"].Text.Matches(`#%02[xX]`) && !m.File().PkgPath.Matches(`internal/rgba$`)).
		Report(`format colours with rgba.Color.Hex`)
}

// Rounding to decimal places is ble.RoundTo.
func decimalRounding(m dsl.Matcher) {
	m.Import("math")
	m.Match(`math.Round($x * $p) / $p`).
		Where(m["p"].Text.Matches(`^(10+|1e[0-9]+)$`) && !m.File().Name.Matches(`(^|/)geom\.go$`)).
		Report(`use ble.RoundTo`)
}

// An error's reason comes from its type, not from trimming its text.
func errorTextParsing(m dsl.Matcher) {
	m.Import("strings")
	m.Match(`strings.TrimPrefix($e.Error(), $_)`, `strings.HasPrefix($e.Error(), $_)`).
		Where(m["e"].Type.Implements(`error`) && !m.File().Name.Matches(`(^|/)[^/]+_test\.go$`)).
		Report(`return a typed error and read it with errors.As`)
}

// Upper-casing the first byte breaks on non-ASCII text.
func capitalising(m dsl.Matcher) {
	m.Import("strings")
	m.Match(`strings.ToUpper($s[:1]) + $s[1:]`).
		Report(`use textfmt.Capitalise`)
}

// The editor's searches all match through matchesQuery, so every list folds
// case and spaces the same way.
func editorSearch(m dsl.Matcher) {
	m.Import("strings")
	m.Match(`strings.Contains(strings.ToLower($a), $b)`).
		Where(m.File().PkgPath.Matches(`internal/editor(/|$)`) &&
			!m.File().Name.Matches(`(^|/)(navigator_tree|[^/]+_test)\.go$`)).
		Report(`match searches with matchesQuery`)
}

// A failed edit or selection tells the person why.
func droppedEditErrors(m dsl.Matcher) {
	m.Match(`_ = $x.Edit($*_)`, `_ = $x.EditSimple($*_)`, `_ = $x.SelectByID($*_)`).
		Where(m.File().PkgPath.Matches(`internal/editor(/|$)`) &&
			!m.File().Name.Matches(`(^|/)(harness[^/]*|[^/]+_test)\.go$`)).
		Report(`show the error with showError instead of dropping it`)
}

// Names in project and library lists sort one way.
func nameOrder(m dsl.Matcher) {
	m.Import("strings")
	m.Match(`strings.Compare(strings.ToLower($a), strings.ToLower($b))`).
		Where(!m.File().PkgPath.Matches(`internal/projects$`)).
		Report(`use projects.CompareNames`)
}

// Blueline's HTTP error replies are JSON, like every other reply. Tests that
// stand in for other services answer as those services do.
func httpErrors(m dsl.Matcher) {
	m.Import("net/http")
	m.Match(`http.Error($*_)`).
		Where(!m.File().PkgPath.Matches(`internal/httpjson$`) && !m.File().Name.Matches(`_test\.go$`)).
		Report(`use httpjson.Error`)
}

// A map literal indexed by a bool hides an if.
func boolMaps(m dsl.Matcher) {
	m.Match(`map[bool]$_{$*_}[$_]`).
		Report(`use an if or switch`)
}

// Fonts are registered with the UI in one place, so the interface and the
// designs measure with the same faces.
func fontRegistration(m dsl.Matcher) {
	m.Import("github.com/auron-labs/mygo/ui")
	m.Match(`ui.RegisterFont($*_)`).
		Where(!m.File().PkgPath.Matches(`internal/fonts$`)).
		Report(`register fonts through the fonts package`)
}

// Editor work off the UI thread goes through inBackground, which reports a
// panic under the work's name and posts its result back to the UI thread.
func editorGoroutines(m dsl.Matcher) {
	m.Match(`go func() { $*_ }()`).
		Where(m.File().PkgPath.Matches(`internal/editor(/|$)`) &&
			!m.File().Name.Matches(`(^|/)(state|[^/]+_test)\.go$`)).
		Report(`run background work with inBackground`)
}

// The editor takes the larger or smaller of two numbers with the builtin max
// and min, and a distance with ble.Point.Dist.
func editorMath(m dsl.Matcher) {
	m.Import("math")
	m.Match(`math.Max($*_)`, `math.Min($*_)`).
		Where(m.File().PkgPath.Matches(`internal/editor(/|$)`)).
		Report(`use the builtin max or min`)
	m.Match(`math.Hypot($*_)`).
		Where(m.File().PkgPath.Matches(`internal/editor(/|$)`)).
		Report(`use ble.Point.Dist`)
}

// The selection accent is defined once, as selectionBlue.
func selectionAccent(m dsl.Matcher) {
	m.Match(`$f($s, $*_)`, `$f($_, $s, $*_)`, `$f($_, $_, $s, $*_)`, `$x = $s`, `$x := $s`, `return $s`, `const $x = $s`, `var $x = $s`).
		Where(m["s"].Const && m["s"].Text.Matches(`^"#087[cC][fF][aA]`) && !m.File().Name.Matches(`(^|/)canvas_view\.go$`)).
		Report(`use selectionBlue`)
}

// Shortcuts are shown through keybindings.go, which names the modifiers for
// the platform and follows the person's own bindings.
func modifierGlyphs(m dsl.Matcher) {
	m.Match(`$f($s, $*_)`, `$f($_, $s, $*_)`, `$f($_, $_, $s, $*_)`, `$x = $s`, `$x := $s`, `return $s`, `const $x = $s`, `var $x = $s`,
		`$x + $s`, `$s + $x`, `$x == $s`).
		Where(m["s"].Const && m["s"].Text.Matches(`[⌘⌥⇧]`) &&
			!m.File().Name.Matches(`(^|/)(keybindings|[^/]+_test)\.go$`)).
		Report(`show shortcuts with shortcut.String or prefs.shortcutText`)
}
