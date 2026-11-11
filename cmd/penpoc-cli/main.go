// Command penpoc-cli runs Penpoc's headless commands. It never opens a window.
package main

import (
	"os"
	"penpoc/internal/cli"
	"penpoc/internal/errreport"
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
