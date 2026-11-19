package main

import (
	"blueline/internal/applog"
	"blueline/internal/editor"
	"blueline/internal/errreport"
	"blueline/internal/fonts"
	"blueline/internal/loginenv"
	"log"
	"os"
)

func main() {
	os.Exit(run())
}

func run() int {
	loginenv.Apply()
	flush := errreport.Init()
	defer flush()
	// Launched from Finder, stderr goes nowhere; the file keeps why it quit.
	// Not restored: a panic prints its trace after the deferred calls run.
	applog.Redirect("blueline.log")
	defer errreport.Recover()
	// Without its own fonts the interface falls back to the system's, which
	// measure differently on each platform.
	var notice string
	if err := fonts.Register(); err != nil {
		errreport.Capture(err)
		log.Print(err)
		notice = "Blueline's fonts did not load, so text may look different. Restart the app; if it persists, reinstall."
	}

	if err := editor.Run(notice); err != nil {
		log.Print(err)
		return 1
	}
	return 0
}
