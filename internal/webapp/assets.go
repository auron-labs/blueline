package webapp

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
)

// dist holds the editor built for browsers by `mise run build:web`. A build
// without it still compiles; serve then says how to get it.
//
//go:embed all:dist
var dist embed.FS

var errNoWebBuild = errors.New("this blueline-cli was built without the web editor; build it with `mise run build`")

func loadAssets() (*assets, error) {
	wasm, err := dist.ReadFile("dist/blueline.wasm.gz")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, errNoWebBuild
	}
	if err != nil {
		return nil, fmt.Errorf("web editor: %w", err)
	}
	loader, err := dist.ReadFile("dist/wasm_exec.js")
	if err != nil {
		return nil, fmt.Errorf("web editor: %w", err)
	}
	return &assets{wasmGz: wasm, loader: loader, version: versionOf(wasm)}, nil
}
