package command

import "strings"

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
func (sc *scanner) syntaxSpan(start, end int) *parseError {
	return &parseError{full: sc.full, start: sc.base + start, end: sc.base + end, syntax: true}
}

// syntaxToken is a syntax error at the token from start: one character that always stands
// alone, else all up to the next space.
func (sc *scanner) syntaxToken(start int) *parseError {
	alone := start < len(sc.s) && strings.IndexByte(standAlone, sc.s[start]) >= 0
	coordinate := alone && (sc.s[start] == '~' || sc.s[start] == '^') && start+1 < len(sc.s) && numeric(strings.Fields(sc.s[start+1:] + " x")[0])
	if alone && !coordinate {
		return sc.syntaxSpan(start, start+1)
	}
	return sc.syntaxAt(start)
}

// text reads a string argument: a word or quoted text.
func (sc *scanner) text() (string, *parseError) {
	sc.skipSpace()
	start := sc.i
	if start >= len(sc.s) {
		return "", sc.syntaxAt(start)
	}
	if sc.s[start] == '"' {
		w, _, ok := sc.word()
		switch {
		case !ok:
			return "", sc.syntaxAt(start)
		case sc.i < len(sc.s) && sc.s[sc.i] != ' ':
			return "", sc.syntaxToken(sc.i)
		}
		return w, nil
	}
	if sc.s[start] == '*' {
		sc.i++
	}
	for sc.i < len(sc.s) && sc.s[start] != '*' && (wordByte(sc.s[sc.i]) || sc.s[sc.i] == ':' && sc.i > start) {
		sc.i++
	}
	w := sc.s[start:sc.i]
	switch {
	case w == "":
		return "", sc.syntaxToken(start)
	case w == "-" || numeric(w):
		return "", sc.syntaxSpan(start, sc.i)
	case sc.i < len(sc.s) && sc.s[sc.i] != ' ':
		return "", sc.syntaxToken(sc.i)
	}
	return w, nil
}
