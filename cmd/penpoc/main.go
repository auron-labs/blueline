package main

import (
	"log"
	"os"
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

	if err := editor.Run(); err != nil {
		log.Print(err)
		return 1
	}
	return 0
}
