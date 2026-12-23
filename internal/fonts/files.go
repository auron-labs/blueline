package fonts

import (
	"bytes"
	"errors"
	"fmt"

	"github.com/tdewolff/font"
	"golang.org/x/image/font/sfnt"
)

// FileExtensions are the font files a design can import. The text engine
// loads TrueType and OpenType; WOFF and WOFF2 are unpacked to those first.
var FileExtensions = []string{"ttf", "otf", "woff", "woff2"}

// AddFile registers the font file data under the family it names, unpacking
// WOFF and WOFF2 web fonts, and returns the family.
func AddFile(data []byte) (string, error) {
	var err error
	switch {
	case bytes.HasPrefix(data, []byte("wOFF")):
		data, err = font.ParseWOFF(data)
	case bytes.HasPrefix(data, []byte("wOF2")):
		data, err = font.ParseWOFF2(data)
	}
	if err != nil {
		return "", fmt.Errorf("unpack web font: %w", err)
	}
	parsed, err := sfnt.Parse(data)
	if err != nil {
		return "", fmt.Errorf("parse font: %w", err)
	}
	family, err := parsed.Name(&sfnt.Buffer{}, sfnt.NameIDFamily)
	if err != nil || family == "" {
		return "", errors.New("the font has no family name")
	}
	return family, register(data, family)
}
