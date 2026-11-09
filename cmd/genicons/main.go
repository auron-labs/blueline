// Command genicons writes the Material Symbols and Phosphor icon data that
// the editor embeds, and copies their licences into the repository. The
// sources are the npm packages pinned below; each tarball is checked against
// its recorded integrity hash and read only as data. Run it with
// `go generate ./internal/editor`.
package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha512"
	"encoding/base64"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

type pkg struct {
	name, version, integrity string
}

var (
	materialSymbols = pkg{"@material-symbols/svg-400", "0.48.3", "sha512-Zzt/m3ITfPnQWjdVl5JwHgeWaJLETMYBRvZqs8qXn0tNO+uAuZK/SaDzWEOIxkxZPIEVJpCXpKnVfQAjHshsAQ=="}
	phosphor        = pkg{"@phosphor-icons/core", "2.1.1", "sha512-v4ARvrip4qBCImOE5rmPUylOEK4iiED9ZyKjcvzuezqMaiRASCHKcRIuvvxL/twvLpkfnEODCOJp5dM4eZilxQ=="}
)

// set is one output file: the SVGs in a package folder, reduced to a name and
// path data, since every icon in the pinned packages is a single filled path
// in a fixed view box.
type set struct {
	pkg     pkg
	dir     string // folder inside the package
	suffix  string // trailing "-<weight>" on file names, removed from the icon name
	viewBox string
	out     string
}

var sets = []set{
	{materialSymbols, "outlined", "", "0 -960 960 960", "material-outlined.tsv.gz"},
	{materialSymbols, "rounded", "", "0 -960 960 960", "material-rounded.tsv.gz"},
	{materialSymbols, "sharp", "", "0 -960 960 960", "material-sharp.tsv.gz"},
	{phosphor, "assets/thin", "-thin", "0 0 256 256", "phosphor-thin.tsv.gz"},
	{phosphor, "assets/light", "-light", "0 0 256 256", "phosphor-light.tsv.gz"},
	{phosphor, "assets/regular", "", "0 0 256 256", "phosphor-regular.tsv.gz"},
	{phosphor, "assets/bold", "-bold", "0 0 256 256", "phosphor-bold.tsv.gz"},
}

var licences = map[string]pkg{
	"material-symbols-LICENSE": materialSymbols,
	"phosphor-LICENSE":         phosphor,
}

var svgPath = regexp.MustCompile(`^<svg [^>]*viewBox="([^"]+)"[^>]*><path d="([^"]+)"/></svg>$`)

func main() {
	outDir := flagValue("-out", "icondata")
	licenceDir := flagValue("-licences", "../../docs/third-party")

	archives := map[pkg]map[string][]byte{}
	for _, p := range []pkg{materialSymbols, phosphor} {
		files, err := fetch(p)
		if err != nil {
			log.Fatalf("%s@%s: %v", p.name, p.version, err)
		}
		archives[p] = files
	}
	for _, s := range sets {
		data, err := build(s, archives[s.pkg])
		if err != nil {
			log.Fatalf("%s %s: %v", s.pkg.name, s.dir, err)
		}
		if err := os.WriteFile(filepath.Join(outDir, s.out), data, 0o644); err != nil {
			log.Fatal(err)
		}
	}
	for file, p := range licences {
		text, ok := archives[p]["package/LICENSE"]
		if !ok {
			log.Fatalf("%s has no LICENSE", p.name)
		}
		if err := os.WriteFile(filepath.Join(licenceDir, file), text, 0o644); err != nil {
			log.Fatal(err)
		}
	}
}

func flagValue(name, def string) string {
	for i, a := range os.Args[1:] {
		if a == name && i+2 < len(os.Args) {
			return os.Args[i+2]
		}
	}
	return def
}

// fetch downloads a pinned package and returns its files by archive path.
func fetch(p pkg) (map[string][]byte, error) {
	base := path.Base(p.name)
	url := fmt.Sprintf("https://registry.npmjs.org/%s/-/%s-%s.tgz", p.name, base, p.version)
	resp, err := http.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	sum := sha512.Sum512(body)
	if got := "sha512-" + base64.StdEncoding.EncodeToString(sum[:]); got != p.integrity {
		return nil, fmt.Errorf("integrity mismatch: got %s, pinned %s", got, p.integrity)
	}
	zr, err := gzip.NewReader(bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{}
	tr := tar.NewReader(zr)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return files, nil
		}
		if err != nil {
			return nil, err
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		if files[hdr.Name], err = io.ReadAll(tr); err != nil {
			return nil, err
		}
	}
}

// build returns the gzipped "name<TAB>path data" lines of one set, sorted.
func build(s set, files map[string][]byte) ([]byte, error) {
	prefix := "package/" + s.dir + "/"
	var lines []string
	for name, data := range files {
		file, ok := strings.CutPrefix(name, prefix)
		if !ok || strings.Contains(file, "/") || !strings.HasSuffix(file, ".svg") {
			continue
		}
		icon := strings.TrimSuffix(strings.TrimSuffix(file, ".svg"), s.suffix)
		m := svgPath.FindSubmatch(bytes.TrimSpace(data))
		if m == nil || string(m[1]) != s.viewBox {
			return nil, fmt.Errorf("%s is not a single path in view box %q", name, s.viewBox)
		}
		lines = append(lines, icon+"\t"+string(m[2]))
	}
	if len(lines) == 0 {
		return nil, fmt.Errorf("no icons under %s", prefix)
	}
	slices.Sort(lines)
	var buf bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if _, err := zw.Write([]byte(strings.Join(lines, "\n") + "\n")); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
