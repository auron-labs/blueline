// Command maquette-cli runs Maquette's headless commands. It never opens a window.
package main

import (
	"maquette/internal/cli"
	"maquette/internal/errreport"
	"os"
)

func main() {
	os.Exit(run())
}

func run() int {
	flush := errreport.Init()
	defer flush()
	defer errreport.Recover()
	return cli.Run(os.Args[1:])
}
