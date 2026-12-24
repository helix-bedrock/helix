package command

import (
	"strings"
)

// The words BDS 1.26.70 takes for a string argument, as measured on the running server: letters,
// digits and _-.()? and anything beyond ASCII, with a : inside, or one *. A number is not a
// word, nor is anything that starts like a selector or a relative coordinate. Everything else
// has to be in quotes.

// standAlone are the characters a syntax error shows alone, whatever touches them.
const standAlone = "!,=[]{}/:<>#*~^"

// wordByte reports whether a character may be in a string argument without quotes. A : may
// not start one.
func wordByte(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80 || strings.IndexByte("_-.()?", c) >= 0
}

// numeric reports whether a word is a number to BDS: digits, a sign before and a point after
// or between them.
func numeric(w string) bool {
	w = strings.TrimLeft(w, "+-")
	whole, part, _ := strings.Cut(w, ".")
	return whole != "" && strings.Trim(whole+part, "0123456789") == ""
}

// syntaxSpan is a syntax error at the characters from start to before end.
func (sc *Scanner) syntaxSpan(start, end int) *ParseError {
	return &ParseError{Full: sc.Full, Start: sc.Base + start, End: sc.Base + end, Syntax: true}
}

// syntaxToken is a syntax error at the token from start: one character that always stands
// alone, else all up to the next space.
func (sc *Scanner) syntaxToken(start int) *ParseError {
	alone := start < len(sc.Line) && strings.IndexByte(standAlone, sc.Line[start]) >= 0
	coordinate := alone && (sc.Line[start] == '~' || sc.Line[start] == '^') && start+1 < len(sc.Line) && numeric(strings.Fields(sc.Line[start+1:] + " x")[0])
	if alone && !coordinate {
		return sc.syntaxSpan(start, start+1)
	}
	return sc.syntaxAt(start)
}

// ReadText reads a string argument: a word or quoted text.
func (sc *Scanner) ReadText() (string, *ParseError) { return sc.readText(":") }

// readText is ReadText with the characters a word may have inside, not at its start.
func (sc *Scanner) readText(inside string) (string, *ParseError) {
	sc.skipSpace()
	start := sc.i
	if start >= len(sc.Line) {
		return "", sc.syntaxAt(start)
	}
	if sc.Line[start] == '"' {
		w, _, ok := sc.word()
		switch {
		case !ok:
			return "", sc.syntaxAt(start)
		case sc.i < len(sc.Line) && sc.Line[sc.i] != ' ':
			return "", sc.syntaxToken(sc.i)
		}
		return w, nil
	}
	star := strings.HasPrefix(sc.Line[start:], wildcard)
	if star {
		sc.i += len(wildcard)
	}
	for sc.i < len(sc.Line) && !star && (wordByte(sc.Line[sc.i]) || sc.i > start && strings.IndexByte(inside, sc.Line[sc.i]) >= 0) {
		sc.i++
	}
	w := sc.Line[start:sc.i]
	switch {
	case w == "":
		return "", sc.syntaxToken(start)
	case w == "-" || numeric(w):
		return "", sc.syntaxSpan(start, sc.i)
	case sc.i < len(sc.Line) && sc.Line[sc.i] != ' ':
		return "", sc.syntaxToken(sc.i)
	}
	return w, nil
}

// dynamicWord reads a soft enum's word: what a string argument takes, after the enum's prefix
// if it has one ([PrefixedEnum]).
func (sc *Scanner) dynamicWord(e Enum) (string, *ParseError) {
	if _, ok := e.(PathEnum); ok {
		return sc.readText(":/")
	}
	p, ok := e.(PrefixedEnum)
	if !ok {
		return sc.ReadText()
	}
	sc.skipSpace()
	if !strings.HasPrefix(sc.Line[sc.i:], p.Prefix()) {
		return "", sc.syntaxAt(sc.i)
	}
	sc.i += len(p.Prefix())
	w, err := sc.ReadText()
	return p.Prefix() + w, err
}
