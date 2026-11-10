package main

import (
	"log"
	"os"

	"penpoc/internal/cli"
	"penpoc/internal/editor"
	"penpoc/internal/errreport"
)

func main() {
	os.Exit(run())
}

func run() int {
	flush := errreport.Init()
	defer flush()
	defer errreport.Recover()

	// headless subcommands run before any GUI startup.
	if handled, code := cli.Run(os.Args[1:]); handled {
		return code
	}
	if err := editor.Run(); err != nil {
		log.Print(err)
		return 1
	}
	return 0
}
