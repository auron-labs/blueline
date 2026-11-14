package main

import (
	"log"
	"maquette/internal/editor"
	"maquette/internal/errreport"
	"maquette/internal/fonts"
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
	// Without its own fonts the interface falls back to the system's, which
	// measure differently on each platform.
	if err := fonts.Register(); err != nil {
		errreport.Capture(err)
		log.Print(err)
	}

	if err := editor.Run(); err != nil {
		log.Print(err)
		return 1
	}
	return 0
}
