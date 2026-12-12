// Package fonts carries the fonts Blueline ships with, so that its interface
// and the designs that use them look and measure the same on every system.
package fonts

import (
	"embed"
	"fmt"
	"strings"

	"github.com/auron-labs/mygo/ui"
)

// Inter is the interface font, in the weights the interface uses and their
// italics. The text engine takes no variable fonts, so each face is a font
// of its own.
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

// systemSans are the names the text engine resolves to the operating system's
// own sans-serif font, which differs on every platform.
var systemSans = map[string]bool{
	"system-ui": true, "ui-sans-serif": true, "-apple-system": true,
	"blinkmacsystemfont": true, "sans-serif": true,
}

// variableSuffix is how font packages such as Fontsource name the variable
// build of a family; Google Fonts and the bundled Inter know it by the plain name.
const variableSuffix = " Variable"

// BaseFamily is family without the suffix that marks a variable build.
func BaseFamily(family string) string {
	if n := len(family) - len(variableSuffix); n > 0 && strings.EqualFold(family[n:], variableSuffix) {
		return strings.TrimSpace(family[:n])
	}
	return family
}

// Stack returns a design's font family list with the bundled Inter standing
// in wherever the list would otherwise reach the system's sans-serif font, so
// a design looks the same on every platform. Lists that end in a monospace or
// serif generic keep it. An empty family stays empty and takes the theme font.
// A variable build such as "Geist Variable" is followed by the plain family,
// which is the name its downloaded or bundled faces are registered under.
func Stack(family string) string {
	if strings.TrimSpace(family) == "" {
		return family
	}
	var parts []string
	hasInter, endsGeneric := false, false
	for _, p := range strings.Split(family, ",") {
		p = strings.TrimSpace(p)
		key := strings.ToLower(strings.Trim(p, `"'`))
		if systemSans[key] {
			p, key = "Inter", "inter"
		}
		parts = append(parts, p)
		if base := BaseFamily(strings.Trim(p, `"'`)); !strings.EqualFold(base, strings.Trim(p, `"'`)) {
			parts = append(parts, base)
			key = strings.ToLower(base)
		}
		hasInter = hasInter || key == "inter"
		endsGeneric = key == "monospace" || key == "ui-monospace" || key == "serif" || key == "ui-serif"
	}
	if !hasInter && !endsGeneric {
		parts = append(parts, "Inter")
	}
	return strings.Join(parts, ", ")
}
