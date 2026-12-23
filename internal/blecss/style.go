// Package blecss is where a design's values meet CSS: reading inline style
// declarations and their value lists, and the tables between the design's
// layout and image fit values and their CSS forms, kept side by side so the
// importer and the exporters read them the same way.
package blecss

import (
	"errors"
	"io"
	"strings"

	"github.com/tdewolff/parse/v2"
	"github.com/tdewolff/parse/v2/css"
)

// Declaration is one property of an inline style.
type Declaration struct {
	// Property is in lower case, except a custom property's, which is
	// case-sensitive.
	Property string
	Value    string
}

// Declarations reads an inline style attribute, skipping what does not parse
// and dropping !important.
func Declarations(style string) []Declaration {
	var out []Declaration
	p := css.NewParser(parse.NewInputString(style), true)
	for {
		gt, _, data := p.Next()
		switch gt { //nolint:exhaustive // an inline style holds only declarations
		case css.ErrorGrammar:
			if errors.Is(p.Err(), io.EOF) {
				return out
			}
		case css.DeclarationGrammar, css.CustomPropertyGrammar:
			values := p.Values()
			if n := len(values); n >= 2 && values[n-2].TokenType == css.DelimToken && values[n-2].Data[0] == '!' &&
				strings.EqualFold(string(values[n-1].Data), "important") {
				values = values[:n-2]
			}
			var value strings.Builder
			for _, v := range values {
				value.Write(v.Data)
			}
			if v := strings.TrimSpace(value.String()); v != "" {
				out = append(out, Declaration{Property: string(data), Value: v})
			}
		}
	}
}

// Style is Declarations by property, a later declaration replacing an
// earlier one.
func Style(style string) map[string]string {
	out := map[string]string{}
	for _, d := range Declarations(style) {
		out[d.Property] = d.Value
	}
	return out
}

// List splits a property value into its comma-separated items, each split
// into its space-separated components. Functions and strings stay whole.
func List(value string) [][]string {
	var (
		items [][]string
		item  []string
		part  strings.Builder
		depth int
	)
	endPart := func() {
		if part.Len() > 0 {
			item = append(item, part.String())
			part.Reset()
		}
	}
	endItem := func() {
		endPart()
		if len(item) > 0 {
			items = append(items, item)
		}
		item = nil
	}
	lexer := css.NewLexer(parse.NewInputString(value))
	for {
		tt, data := lexer.Next()
		switch {
		case tt == css.ErrorToken:
			endItem()
			return items
		case depth > 0:
			part.Write(data)
			switch tt { //nolint:exhaustive // only brackets change the depth
			case css.RightParenthesisToken:
				depth--
			case css.FunctionToken, css.LeftParenthesisToken:
				depth++
			}
		case tt == css.FunctionToken || tt == css.LeftParenthesisToken:
			depth++
			part.Write(data)
		case tt == css.CommaToken:
			endItem()
		case tt == css.WhitespaceToken || tt == css.CommentToken:
			endPart()
		default:
			part.Write(data)
		}
	}
}
