package command

import (
	"strings"
)

// maxJSONDepth is how deep objects and lists of a JSON argument may nest, Helix's own limit.
const maxJSONDepth = 256

// jsonNull is JSON's word for no value.
const jsonNull = "null"

// ReadJSON reads a JSON argument, the rest of the line: an object, whose syntax is checked here so
// that a mistake is shown at its place before anything else about the line is, as BDS does. An
// object key that is a bare word or a whole number passes, as it does in BDS; the command reading
// the value refuses it.
func (sc *Scanner) ReadJSON() (JSON, *ParseError) {
	sc.skipSpace()
	start := sc.i
	if err := sc.jsonRoot(); err != nil {
		return "", err
	}
	end := sc.i
	if !sc.done() {
		return "", sc.jsonError()
	}
	return JSON(sc.Line[start:end]), nil
}

// jsonRoot reads the whole value, an object. A list is wrong at what stands in it, as in BDS.
func (sc *Scanner) jsonRoot() *ParseError {
	switch sc.jsonNext() {
	case '{':
		return sc.jsonValue(0)
	case '[':
		sc.i++
	}
	return sc.jsonError()
}

// jsonValue reads one value, depth objects and lists deep.
func (sc *Scanner) jsonValue(depth int) *ParseError {
	c := sc.jsonNext()
	switch {
	case depth > maxJSONDepth:
	case c == '{':
		return sc.jsonItems('}', func() *ParseError {
			if err := sc.jsonKey(); err != nil {
				return err
			}
			if sc.jsonNext() != ':' {
				return sc.jsonError()
			}
			sc.i++
			return sc.jsonValue(depth + 1)
		})
	case c == '[':
		return sc.jsonItems(']', func() *ParseError { return sc.jsonValue(depth + 1) })
	case c == '"', c == '-', isDigit(c), isLetter(c) && sc.Line[sc.i:sc.i+jsonTokenLen(sc.Line[sc.i:])] != jsonNull:
		return sc.jsonToken()
	}
	return sc.jsonError()
}

// jsonKey reads an object's key: a string, a word, a whole number or a range with only an end.
func (sc *Scanner) jsonKey() *ParseError {
	c := sc.jsonNext()
	if c == 0 {
		return sc.jsonError()
	}
	tok := sc.Line[sc.i : sc.i+jsonTokenLen(sc.Line[sc.i:])]
	rest := sc.Line[sc.i+len(tok):]
	switch {
	case c == '"', isLetter(c):
		return sc.jsonToken()
	case tok == jsonRange && rest != "" && isDigit(rest[0]):
		sc.i += len(tok)
		return sc.jsonToken()
	case (c == '-' || isDigit(c)) && !strings.Contains(tok, ".") && !strings.HasPrefix(rest, jsonRange):
		return sc.jsonToken()
	}
	return sc.jsonError()
}

// jsonItems reads the opening bracket, what item reads any number of times with commas
// between, and the closing bracket end.
func (sc *Scanner) jsonItems(end byte, item func() *ParseError) *ParseError {
	sc.i++
	if sc.jsonNext() == end {
		sc.i++
		return nil
	}
	for {
		if err := item(); err != nil {
			return err
		}
		switch sc.jsonNext() {
		case end:
			sc.i++
			return nil
		case ',':
			sc.i++
		default:
			return sc.jsonError()
		}
	}
}

// jsonToken reads a string, number or word; a string has to end.
func (sc *Scanner) jsonToken() *ParseError {
	n := jsonTokenLen(sc.Line[sc.i:])
	if sc.Line[sc.i] == '"' && (n < 2 || sc.Line[sc.i+n-1] != '"') {
		return sc.jsonError()
	}
	sc.i += n
	return nil
}

// jsonNext skips spaces and is the next character, 0 at the end of the line.
func (sc *Scanner) jsonNext() byte {
	if sc.done() {
		return 0
	}
	return sc.Line[sc.i]
}

// jsonError is a syntax error at the token that comes next.
func (sc *Scanner) jsonError() *ParseError {
	sc.skipSpace()
	e := sc.syntaxAt(sc.i)
	if c := sc.jsonNext(); c != 0 && (strings.IndexByte(`{}[],:"-!.`, c) >= 0 || isDigit(c)) {
		e.End = e.Start + jsonTokenLen(sc.Line[sc.i:])
	} else if isLetter(c) {
		// A wrong word is shown with what a colon joins to it.
		if n := strings.IndexAny(sc.Line[sc.i:], ` {}[],"`); n > 0 {
			e.End = e.Start + n
		}
	}
	return e
}

// jsonRange stands between the ends of a range, which no JSON value takes.
const jsonRange = ".."

// jsonTokenLen is the length of the token s starts with: a bracket, comma, colon or !, the dots
// of a range, a string with its quotes (to the end of s when it has none to close it), or a
// number or word.
func jsonTokenLen(s string) int {
	switch s[0] {
	case '{', '}', '[', ']', ',', ':', '!':
		return 1
	case '"':
		for i := 1; i < len(s); i++ {
			switch s[i] {
			case 0x5c: // a backslash
				i++
			case '"':
				return i + 1
			}
		}
		return len(s)
	}
	if strings.HasPrefix(s, jsonRange) {
		return len(jsonRange)
	}
	n := strings.IndexAny(s, ` {}[],:"`)
	if n < 1 {
		n = len(s)
	}
	if i := strings.Index(s[:n], jsonRange); i > 0 {
		n = i
	}
	return n
}

// isLetter reports whether c starts a word.
func isLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_' }

// isDigit reports whether c is a digit.
func isDigit(c byte) bool { return c >= '0' && c <= '9' }
