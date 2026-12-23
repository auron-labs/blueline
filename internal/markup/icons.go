package markup

// icons.go rewrites the fragment identifiers inside inline icon artwork.
// SVG ids are document-global in HTML and SVG, so emitting the same icon twice
// would otherwise make every url(#id) reference the first instance.

import (
	"blueline/internal/icons"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"regexp"
	"strings"
)

type xmlPartKind int

const (
	xmlElementPart xmlPartKind = iota
	xmlTextPart
	xmlCommentPart
	xmlProcInstPart
	xmlDirectivePart
)

type xmlPart struct {
	kind     xmlPartKind
	name     xml.Name
	attrs    []xml.Attr
	text     string
	target   string
	children []*xmlPart
}

func parseXMLFragment(fragment string) ([]*xmlPart, error) {
	decoder := xml.NewDecoder(strings.NewReader(fragment))
	root := &xmlPart{kind: xmlElementPart}
	stack := []*xmlPart{root}
	for {
		tok, err := decoder.RawToken()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("parse XML fragment: %w", err)
		}
		parent := stack[len(stack)-1]
		switch t := tok.(type) {
		case xml.StartElement:
			part := &xmlPart{kind: xmlElementPart, name: t.Name, attrs: append([]xml.Attr(nil), t.Attr...)}
			parent.children = append(parent.children, part)
			stack = append(stack, part)
		case xml.EndElement:
			if len(stack) == 1 || stack[len(stack)-1].name != t.Name {
				return nil, errors.New("unbalanced XML fragment")
			}
			stack = stack[:len(stack)-1]
		case xml.CharData:
			parent.children = append(parent.children, &xmlPart{kind: xmlTextPart, text: string(t)})
		case xml.Comment:
			parent.children = append(parent.children, &xmlPart{kind: xmlCommentPart, text: string(t)})
		case xml.ProcInst:
			parent.children = append(parent.children, &xmlPart{kind: xmlProcInstPart, target: t.Target, text: string(t.Inst)})
		case xml.Directive:
			parent.children = append(parent.children, &xmlPart{kind: xmlDirectivePart, text: string(t)})
		}
	}
	if len(stack) != 1 {
		return nil, errors.New("unclosed XML fragment")
	}
	return root.children, nil
}

func writeXMLFragment(parts []*xmlPart) string {
	var out strings.Builder
	for _, part := range parts {
		writeXMLPart(&out, part)
	}
	return out.String()
}

func writeXMLPart(out *strings.Builder, part *xmlPart) {
	switch part.kind {
	case xmlElementPart:
		out.WriteByte('<')
		icons.WriteXMLName(out, part.name)
		for _, attr := range part.attrs {
			out.WriteByte(' ')
			icons.WriteXMLName(out, attr.Name)
			out.WriteString(`="`)
			out.WriteString(icons.EscapeXML(attr.Value))
			out.WriteByte('"')
		}
		out.WriteByte('>')
		for _, child := range part.children {
			writeXMLPart(out, child)
		}
		out.WriteString("</")
		icons.WriteXMLName(out, part.name)
		out.WriteByte('>')
	case xmlTextPart:
		out.WriteString(icons.EscapeXML(part.text))
	case xmlCommentPart:
		out.WriteString("<!--" + part.text + "-->")
	case xmlProcInstPart:
		out.WriteString("<?" + part.target + " " + part.text + "?>")
	case xmlDirectivePart:
		out.WriteString("<!" + part.text + ">")
	}
}

var xmlURLReference = regexp.MustCompile(`(url\(\s*["']?#)([^"'\s)]+)(["']?\s*\))`)

// rewriteXMLIDs suffixes the ids in artwork and the references to them. The
// artwork comes from icons, which wrote it, so it always parses; if it did
// not, it is kept as it is.
func rewriteXMLIDs(inner, suffix string) string {
	parts, err := parseXMLFragment(inner)
	if err != nil {
		slog.Error("icon artwork does not parse", "err", err)
		return inner
	}
	ids := map[string]bool{}
	var collect func([]*xmlPart)
	collect = func(parts []*xmlPart) {
		for _, part := range parts {
			for _, attr := range part.attrs {
				if attr.Name.Space == "" && attr.Name.Local == "id" {
					ids[attr.Value] = true
				}
			}
			collect(part.children)
		}
	}
	collect(parts)
	if len(ids) == 0 {
		return inner
	}
	renamed := make(map[string]string, len(ids))
	for id := range ids {
		renamed[id] = id + "-" + suffix
	}
	var rewrite func([]*xmlPart)
	rewrite = func(parts []*xmlPart) {
		for _, part := range parts {
			for i, attr := range part.attrs {
				if attr.Name.Space == "" && attr.Name.Local == "id" {
					if replacement, ok := renamed[attr.Value]; ok {
						part.attrs[i].Value = replacement
					}
					continue
				}
				part.attrs[i].Value = rewriteXMLReferences(attr.Value, renamed)
			}
			rewrite(part.children)
		}
	}
	rewrite(parts)
	return writeXMLFragment(parts)
}

func rewriteXMLReferences(value string, renamed map[string]string) string {
	if after, ok := strings.CutPrefix(value, "#"); ok {
		if replacement, ok := renamed[after]; ok {
			return "#" + replacement
		}
	}
	return xmlURLReference.ReplaceAllStringFunc(value, func(match string) string {
		parts := xmlURLReference.FindStringSubmatch(match)
		if len(parts) != 4 {
			return match
		}
		if replacement, ok := renamed[parts[2]]; ok {
			return parts[1] + replacement + parts[3]
		}
		return match
	})
}
