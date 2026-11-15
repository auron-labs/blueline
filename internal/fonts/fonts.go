// Package fonts carries the fonts Blueline ships with, so that its interface
// and the designs that use them look and measure the same on every system.
package fonts

import (
	"embed"
	"fmt"

	"github.com/egoist/mygo/ui"
)

// Inter is the interface font, in the weights the interface uses. The text
// engine takes no variable fonts, so each weight is a font of its own.
//
//go:embed Inter-*.ttf
var inter embed.FS

// Register makes the bundled fonts available to text. Call it once at
// startup, before any text is laid out.
func Register() error {
	files, err := inter.ReadDir(".")
	if err != nil {
		return fmt.Errorf("list bundled fonts: %w", err)
	}
	for _, f := range files {
		data, err := inter.ReadFile(f.Name())
		if err != nil {
			return fmt.Errorf("read %s: %w", f.Name(), err)
		}
		if err := ui.RegisterFont(data, "Inter"); err != nil {
			return fmt.Errorf("register %s: %w", f.Name(), err)
		}
	}
	return nil
}
