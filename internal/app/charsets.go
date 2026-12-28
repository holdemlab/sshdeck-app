package app

import (
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
)

const maxCharsetVariants = 16

// likelyPages are tried first when a line is decoded: several code pages write a
// lower-case word in the same bytes, and the wider spread one has to be taken.
var likelyPages = []encoding.Encoding{charmap.Windows1251, charmap.KOI8U, charmap.CodePage866, charmap.ISO8859_5,
	charmap.CodePage855, charmap.Windows1252}

// inPage is s as a single-byte code page that holds ASCII writes it. A single
// byte from 0x80 to 0xBF does not count: it is inside almost any UTF-8 text.
func inPage(page encoding.Encoding, s string) (string, bool) {
	const ascii = "az09"
	if a, err := page.NewEncoder().String(ascii); err != nil || a != ascii {
		return "", false
	}
	v, err := page.NewEncoder().String(s)
	return v, err == nil && (len(v) != 1 || v[0] < 0x80 || v[0] > 0xBF)
}

// charsetVariants is s in UTF-8 and in every code page that can write it, each
// way of writing once.
func charsetVariants(s string) []string {
	out := []string{s}
	for _, page := range charmap.All {
		if v, ok := inPage(page, s); ok && !slices.Contains(out, v) && len(out) < maxCharsetVariants {
			out = append(out, v)
		}
	}
	return out
}

// legible decodes a line that is not UTF-8 with the first code page whose bytes
// of word, the text searched for, it holds.
func legible(line, word string) string {
	if word == "" || utf8.ValidString(line) {
		return line
	}
	for _, page := range slices.Concat(likelyPages, charmap.All) {
		if v, ok := inPage(page, word); ok && strings.Contains(line, v) {
			if s, err := page.NewDecoder().String(line); err == nil {
				return s
			}
		}
	}
	return line
}
