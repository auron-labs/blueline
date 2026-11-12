package main

import (
	"log"
	"maquette/internal/editor"
	"maquette/internal/errreport"
	"maquette/internal/loginenv"
	"os"
)

func main() {
	os.Exit(run())
}

func run() int {
	loginenv.Apply()
	flush := errreport.Init()
	defer flush()
	defer errreport.Recover()

	if err := editor.Run(); err != nil {
		log.Print(err)
		return 1
	}
	return 0
}
