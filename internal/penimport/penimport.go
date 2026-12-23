// Package penimport converts pen.dev documents into native ones: the format
// version, ids, legacy keys and icon names. Copying a design and its files
// into a project is projects.ImportDesign's.
package penimport

import (
	"blueline/internal/ble"
	"blueline/internal/docpath"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
)

// IsPenFile reports whether path names a pen.dev .pen file, which only
// projects.ImportDesign can bring into a project.
func IsPenFile(path string) bool { return strings.EqualFold(filepath.Ext(path), ".pen") }

// NativeName is the .ble name an imported .pen file is stored under; .lib.pen
// becomes .lib.ble. Other names are returned unchanged.
func NativeName(name string) string {
	if IsPenFile(name) {
		return strings.TrimSuffix(name, filepath.Ext(name)) + docpath.DocumentExt
	}
	return name
}

// ToNative turns a document decoded with UseNumber into a native one. A
// pen.dev 2.22 document gets the native format version and fresh ids for
// repeated ones, which pen.dev tolerates and native documents do not. In both
// kinds data under a `penpoc` key moves to `blueline`, and Material Symbols and
// Phosphor icons become their Iconify sets.
func ToNative(value map[string]any) error {
	switch v := value["version"]; v {
	case ble.PenDevVersion:
		repairDuplicateIDs(value)
	case ble.FormatVersion:
	default:
		return fmt.Errorf("unsupported version %v (supported: pen.dev %s, native %s)", v, ble.PenDevVersion, ble.FormatVersion)
	}
	value["version"] = ble.FormatVersion
	if legacy, ok := value["penpoc"]; ok {
		if _, native := value["blueline"]; !native {
			value["blueline"] = legacy
		}
		delete(value, "penpoc")
	}
	convertPenDevIcons(value)
	return nil
}

// convertPenDevIcons rewrites every node or override, at any depth, that sets
// a pen.dev icon library and name.
func convertPenDevIcons(value any) {
	switch v := value.(type) {
	case map[string]any:
		library, _ := v["library"].(string)
		icon, hasIcon := v["icon"].(string)
		number, _ := v["weight"].(json.Number) // documents are decoded with UseNumber
		weight, _ := number.Float64()
		if lib, name, ok := penDevIcon(library, icon, weight); ok && hasIcon {
			v["library"], v["icon"] = lib, name
			delete(v, "weight")
		}
		for _, child := range v {
			convertPenDevIcons(child)
		}
	case []any:
		for _, child := range v {
			convertPenDevIcons(child)
		}
	}
}

// penDevIcon maps an icon node from a pen.dev file, whose Material Symbols and
// Phosphor libraries select a style by library and weight, to the Iconify set
// and name drawing the same icon. ok is false for any other library.
func penDevIcon(library, icon string, weight float64) (string, string, bool) {
	icon = strings.ReplaceAll(strings.ToLower(strings.TrimSpace(icon)), "_", "-")
	switch strings.ToLower(strings.TrimSpace(library)) {
	case "phosphor":
		switch {
		case weight <= 0 || weight >= 350 && weight <= 500:
		case weight < 200:
			icon += "-thin"
		case weight < 350:
			icon += "-light"
		default:
			icon += "-bold"
		}
		return "ph", icon, true
	case "material symbols outlined", "material symbols rounded", "material symbols sharp":
		// pen.dev's styles are unfilled unless the name has a -fill suffix;
		// Iconify's unsuffixed names are the filled ones.
		suffix := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(library)), "material symbols ")
		filled := strings.HasSuffix(icon, "-fill")
		icon = strings.TrimSuffix(icon, "-fill")
		if !filled {
			icon += "-outline"
		}
		if suffix != "outlined" {
			icon += "-" + suffix
		}
		return "material-symbols", icon, true
	}
	return "", "", false
}
