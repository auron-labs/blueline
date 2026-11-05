package main

import (
	"log"
	"os"

	"penpoc/internal/editor"
)

func main() {
	// CLI-01: headless subcommands run before any GUI startup.
	if handled, code := editor.RunCLI(os.Args[1:]); handled {
		os.Exit(code)
	}
	if err := editor.Run(); err != nil {
		log.Fatal(err)
	}
}
