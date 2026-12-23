package command

import (
	"slices"
	"strconv"
	"strings"
)

// valueKind is how the value of a selector argument is written.
type valueKind uint8

// The kinds of selector argument values.
const (
	// valueWord is a word or a quoted string.
	valueWord valueKind = iota
	// valueType is an entity type.
	valueType
	// valueMode is a game mode, a word or its number.
	valueMode
	// valueCoord is a decimal number, or one after ~.
	valueCoord
	// valueNumber is a decimal number.
	valueNumber
	// valueInt is a whole number.
	valueInt
	// valueLevel is a whole number not below 0.
	valueLevel
	// valueScores is a score map, {objective=range,...}.
	valueScores
	// valueNested is a filter in braces, or a list of them in brackets.
	valueNested
)

// selectorArgKind is what a selector argument takes.
type selectorArgKind struct {
	value valueKind
	// not is whether the value may start with "!".
	not bool
	// repeat is whether the argument may be given more than once.
	repeat bool
	// empty is whether the value may be left out: tag= is "has no tag".
	empty bool
}

// selectorArgKinds are the arguments a selector takes.
var selectorArgKinds = map[string]selectorArgKind{
	"name":   {value: valueWord, not: true, repeat: true},
	"family": {value: valueWord, not: true, repeat: true},
	"tag":    {value: valueWord, not: true, repeat: true, empty: true},
	"type":   {value: valueType, not: true, repeat: true},
	"m":      {value: valueMode, not: true},
	"c":      {value: valueInt},
	"l":      {value: valueLevel}, "lm": {value: valueLevel},
	"x": {value: valueCoord}, "y": {value: valueCoord}, "z": {value: valueCoord},
	"dx": {value: valueNumber}, "dy": {value: valueNumber}, "dz": {value: valueNumber},
	"r": {value: valueNumber}, "rm": {value: valueNumber},
	"rx": {value: valueNumber}, "rxm": {value: valueNumber},
	"ry": {value: valueNumber}, "rym": {value: valueNumber},
	"scores":  {value: valueScores},
	"hasitem": {value: valueNested}, "haspermission": {value: valueNested}, "has_property": {value: valueNested},
}

// selectorModes are the game modes a selector's m takes. Another case of one of them, or
// another number, is read but refused as an invalid game mode.
var selectorModes = []string{
	"0", "1", "2", "s", "c", "a", "d", "survival", "creative", "adventure", "default", "spectator",
}

// The furthest a selector's rotation arguments go either way, in degrees.
const (
	maxSelectorPitch = 90
	maxSelectorYaw   = 180
)

// tokenError is a syntax error at the token starting at i.
func (sc *Scanner) tokenError(i int) *ParseError {
	return &ParseError{Full: sc.Full, Start: sc.Base + i, End: sc.Base + tokenEnd(sc.Line, i), Syntax: true}
}

// tokenEnd is where the token starting at i in s ends: a word or number, "@" or "~" with
// what belongs to it, one mark of a selector, or any other text up to a space.
func tokenEnd(s string, i int) int {
	if i >= len(s) {
		return i
	}
	switch c := s[i]; {
	case strings.IndexByte(",=[]{}!/#", c) >= 0:
		return i + 1
	case c == '@':
		return i + 1 + wordLen(s[i+1:])
	case c == '~' || c == '^':
		return i + 1 + numberLen(s[i+1:])
	case wordLen(s[i:]) > 0:
		return i + wordLen(s[i:])
	}
	if end := strings.IndexByte(s[i:], ' '); end >= 0 {
		return i + end
	}
	return len(s)
}

// wordLen is how long the unquoted word s starts with is, numbers included: letters,
// digits and _.:-()?, with a + only in front.
func wordLen(s string) int {
	n := 0
	for n < len(s) {
		c := s[n]
		letter := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c >= 0x80
		if !letter && strings.IndexByte("_.:-()?", c) < 0 && (c != '+' || n > 0) {
			break
		}
		n++
	}
	return n
}

// numberLen is how long the decimal number s starts with is: a sign, digits and a point.
// It starts with a digit after the sign.
func numberLen(s string) int {
	n := 0
	if n < len(s) && (s[n] == '-' || s[n] == '+') {
		n++
	}
	digits := n
	for n < len(s) && s[n] >= '0' && s[n] <= '9' {
		n++
	}
	if n == digits {
		return 0
	}
	if n < len(s) && s[n] == '.' {
		n++
		for n < len(s) && s[n] >= '0' && s[n] <= '9' {
			n++
		}
	}
	return n
}

// isWord reports whether a token is a word: a number or a lone sign is not.
func isWord(w string) bool {
	return w != "" && w != "-" && w != "+" && numberLen(w) != len(w)
}

// name reads a target's name, a word or a quoted string.
func (sc *Scanner) name() (string, int, *ParseError) {
	start := sc.i
	if sc.Line[start] == '"' {
		name, at, ok := sc.word()
		if !ok {
			return "", at, sc.syntaxAt(at)
		}
		return name, at, nil
	}
	n := wordLen(sc.Line[start:])
	if !isWord(sc.Line[start : start+n]) {
		return "", start, sc.tokenError(start)
	}
	sc.i += n
	if sc.i < len(sc.Line) && sc.Line[sc.i] != ' ' {
		return "", start, sc.tokenError(sc.i)
	}
	return sc.Line[start:sc.i], start, nil
}

// selectorArgs reads a selector's arguments up to the closing bracket; the opening one has
// been read. start is where the selector starts, for the errors about its values.
func (sc *Scanner) selectorArgs(sel *Selector, start int) *ParseError {
	fault := ""
	for {
		sc.skipSpace()
		at := sc.i
		sc.i += wordLen(sc.Line[at:])
		key := strings.ToLower(sc.Line[at:sc.i])
		kind, ok := selectorArgKinds[key]
		if !ok {
			return sc.tokenError(at)
		}
		sc.skipSpace()
		if !sc.mark('=') {
			return sc.tokenError(sc.i)
		}
		sc.skipSpace()
		a := SelectorArg{Key: key}
		if kind.not && sc.mark('!') {
			a.Negated = true
			sc.skipSpace()
		}
		if kind.value == valueNested {
			from := sc.i
			if !sc.nested(key, sel, &fault) {
				return sc.nestedTokenError(sc.i)
			}
			a.Value = sc.Line[from:sc.i]
		} else if a.Value, ok = sc.selectorValue(kind); !ok {
			return sc.tokenError(sc.i)
		}
		sel.Args = append(sel.Args, a)
		sc.skipSpace()
		if sc.mark(']') {
			break
		}
		if !sc.mark(',') {
			return sc.tokenError(sc.i)
		}
	}
	if fault != "" {
		return sc.failAt(start, fault)
	}
	if key, params := sel.check(); key != "" {
		return sc.failAt(start, key, params...)
	}
	return nil
}

// mark reads one character if it is c.
func (sc *Scanner) mark(c byte) bool {
	if sc.i >= len(sc.Line) || sc.Line[sc.i] != c {
		return false
	}
	sc.i++
	return true
}

// selectorValue reads one argument's value. When it does not fit, the scanner is left at
// the token that is wrong.
func (sc *Scanner) selectorValue(kind selectorArgKind) (string, bool) {
	rest := sc.Line[sc.i:]
	switch kind.value {
	case valueScores:
		return sc.scoresValue()
	case valueWord:
		if rest != "" && rest[0] == '"' {
			w, _, ok := sc.word()
			return w, ok
		}
		if kind.empty && (rest == "" || rest[0] == ',' || rest[0] == ']') {
			return "", true
		}
	case valueCoord:
		if rest != "" && rest[0] == '~' {
			n := 1 + numberLen(rest[1:])
			sc.i += n
			return rest[:n], true
		}
	}
	w := rest[:wordLen(rest)]
	number := w != "" && numberLen(w) == len(w)
	ok := false
	switch kind.value {
	case valueWord:
		ok = isWord(w)
	case valueType:
		w = strings.ToLower(w)
		ok = isWord(w) && (sc.IsType == nil || sc.IsType(w))
	case valueMode:
		if n, err := strconv.ParseInt(w, 10, 32); err == nil {
			w, ok = strconv.FormatInt(n, 10), n >= 0
			break
		}
		ok = slices.Contains(selectorModes, strings.ToLower(w))
	case valueCoord, valueNumber:
		v, err := strconv.ParseFloat(w, 64)
		ok = number && err == nil && finite32(v)
	case valueInt:
		_, err := strconv.ParseInt(w, 10, 32)
		ok = err == nil
	case valueLevel:
		n, err := strconv.ParseInt(w, 10, 32)
		ok = err == nil && n >= 0
	case valueScores, valueNested:
	}
	if ok {
		sc.i += wordLen(rest)
	}
	return w, ok
}

// scoresValue reads a score map.
func (sc *Scanner) scoresValue() (string, bool) {
	rest := sc.Line[sc.i:]
	if end := closingBracket(rest); end >= 0 {
		rest = rest[:end+1]
	}
	if from, _ := ScoresSyntax(rest); from >= 0 {
		sc.i += from
		return "", false
	}
	sc.i += len(rest)
	return rest, true
}

// check checks the arguments against each other and their ranges, in BDS's order. It
// returns the error's translation key and parameters, or "" when they are fine.
func (s Selector) check() (string, []string) {
	number := func(key string) (float64, bool) {
		a, ok := s.Arg(key)
		v, err := strconv.ParseFloat(a.Value, 64)
		return v, ok && err == nil
	}
	for i, a := range s.Args {
		if !selectorArgKinds[a.Key].repeat && slices.ContainsFunc(s.Args[:i], func(b SelectorArg) bool { return b.Key == a.Key }) {
			return KeyDuplicateArg, []string{a.Key}
		}
	}
	if m, ok := s.Arg("m"); ok && !slices.Contains(selectorModes, m.Value) {
		return KeyInvalidMode, []string{m.Value}
	}
	if c, ok := number("c"); ok && c == 0 {
		return TextCountZero, nil
	}
	r, hasR := number("r")
	rm, hasRM := number("rm")
	if r < 0 || rm < 0 {
		return KeyRadiusNegative, nil
	}
	for key, limit := range map[string]float64{
		"rx": maxSelectorPitch, "rxm": maxSelectorPitch, "ry": maxSelectorYaw, "rym": maxSelectorYaw,
	} {
		if v, _ := number(key); v < -limit || v > limit {
			return KeyRotationError, nil
		}
	}
	l, hasL := number("l")
	lm, hasLM := number("lm")
	if hasL && hasLM && lm > l {
		return KeyLevelError, nil
	}
	if hasR && hasRM && rm > r {
		return KeyRadiusError, nil
	}
	// One name and one type may be asked for; any number may be ruled out.
	names, types := 0, 0
	for _, a := range s.Args {
		if a.Key == "name" && !a.Negated {
			names++
		}
		if a.Key == "type" && !a.Negated {
			types++
		}
	}
	if names > 1 {
		return KeyTooManyNames, nil
	}
	if types > 1 {
		return KeyDuplicateType, nil
	}
	if _, ok := s.Arg("type"); ok && (s.Kind == "a" || s.Kind == "p") {
		return KeyInvalidPlayerType, nil
	}
	return "", nil
}

// names gives the scanner the server's names of entity types, items and entity properties.
func (m *matcher) names(sc *Scanner) {
	sc.IsType, sc.IsItem = m.isEntityType, m.isItemName
	sc.IsProperty = func(name string) bool { return InFold(m.t.options[EnumEntityProperty])(name) }
}

// isItemName reports whether a word is one of the items the server registered, with or
// without its namespace, or air. Every word is one when it registered none.
func (m *matcher) isItemName(name string) bool {
	items := m.m.optionsOf(m.t, Item(""), m.src)
	return len(items) == 0 || name == "air" || name == "minecraft:air" || slices.Contains(items, name)
}

// isEntityType reports whether a word is one of the entity types the server registered,
// with or without its namespace. Every word is one when it registered none. Types no
// command can summon count too, when the server set them (EnumSelectorType).
func (m *matcher) isEntityType(name string) bool {
	types := m.t.options[EnumSelectorType]
	if types == nil {
		types = m.m.optionsOf(m.t, EntityType(""), m.src)
	}
	return len(types) == 0 || slices.Contains(types, name)
}
