package command

import "strings"

// maxJSONDepth is how deep objects and lists of a JSON argument may nest, Helix's own limit.
const maxJSONDepth = 256

// json reads a JSON argument, the rest of the line: an object, whose syntax is checked here so
// that a mistake is shown at its place before anything else about the line is, as BDS does. An
// object key that is a bare word or a whole number passes, as it does in BDS; the command reading
// the value refuses it.
func (sc *scanner) json() (JSON, *parseError) {
	sc.skipSpace()
	start := sc.i
	if err := sc.jsonRoot(); err != nil {
		return "", err
	}
	end := sc.i
	if !sc.done() {
		return "", sc.jsonError()
	}
	return JSON(sc.s[start:end]), nil
}

// jsonRoot reads the whole value, an object. A list is wrong at what stands in it, as in BDS.
func (sc *scanner) jsonRoot() *parseError {
	switch sc.jsonNext() {
	case '{':
		return sc.jsonValue(0)
	case '[':
		sc.i++
	}
	return sc.jsonError()
}

// jsonValue reads one value, depth objects and lists deep.
func (sc *scanner) jsonValue(depth int) *parseError {
	c := sc.jsonNext()
	switch {
	case depth > maxJSONDepth:
	case c == '{':
		return sc.jsonItems('}', func() *parseError {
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
		return sc.jsonItems(']', func() *parseError { return sc.jsonValue(depth + 1) })
	case c == '"', c == '-', isDigit(c), isLetter(c) && sc.s[sc.i:sc.i+jsonTokenLen(sc.s[sc.i:])] != "null":
		return sc.jsonToken()
	}
	return sc.jsonError()
}

// jsonKey reads an object's key: a string, a word, a whole number or a range with only an end.
func (sc *scanner) jsonKey() *parseError {
	c := sc.jsonNext()
	if c == 0 {
		return sc.jsonError()
	}
	tok := sc.s[sc.i : sc.i+jsonTokenLen(sc.s[sc.i:])]
	rest := sc.s[sc.i+len(tok):]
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
func (sc *scanner) jsonItems(end byte, item func() *parseError) *parseError {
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
func (sc *scanner) jsonToken() *parseError {
	n := jsonTokenLen(sc.s[sc.i:])
	if sc.s[sc.i] == '"' && (n < 2 || sc.s[sc.i+n-1] != '"') {
		return sc.jsonError()
	}
	sc.i += n
	return nil
}

// jsonNext skips spaces and is the next character, 0 at the end of the line.
func (sc *scanner) jsonNext() byte {
	if sc.done() {
		return 0
	}
	return sc.s[sc.i]
}

// jsonError is a syntax error at the token that comes next.
func (sc *scanner) jsonError() *parseError {
	sc.skipSpace()
	e := sc.syntaxAt(sc.i)
	if c := sc.jsonNext(); c != 0 && (strings.IndexByte(`{}[],:"-!.`, c) >= 0 || isDigit(c)) {
		e.end = e.start + jsonTokenLen(sc.s[sc.i:])
	} else if isLetter(c) {
		// A wrong word is shown with what a colon joins to it.
		if n := strings.IndexAny(sc.s[sc.i:], ` {}[],"`); n > 0 {
			e.end = e.start + n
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
