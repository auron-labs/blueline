// Command blueline-cli runs Blueline's headless commands. It never opens a window.
package main

import (
	"blueline/internal/cli"
	"blueline/internal/errreport"
	"blueline/internal/fonts"
	"log"
	"os"
)

func main() {
	os.Exit(run())
}

func run() int {
	flush := errreport.Init()
	defer flush()
	defer errreport.Recover()
	// Renders and measurements must match the editor's, which ships these.
	if err := fonts.Register(); err != nil {
		errreport.Capture(err)
		log.Print(err)
	}
	return cli.Run(os.Args[1:])
}
