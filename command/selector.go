package command

import (
	"slices"
	"strconv"
	"strings"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/commandword"
	"github.com/helix-bedrock/helix-data/identifier"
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

// The arguments a selector takes.
const (
	// SelectorName is a name the target has.
	SelectorName = "name"
	// SelectorFamily is a family of its entity type.
	SelectorFamily = "family"
	// SelectorTag is a tag.
	SelectorTag = "tag"
	// SelectorType is its entity type.
	SelectorType = "type"
	// SelectorMode is a player's game mode.
	SelectorMode = "m"
	// SelectorCount is the most targets, the furthest first when below 0.
	SelectorCount = "c"
	// SelectorLevelMax is the highest experience level.
	SelectorLevelMax = "l"
	// SelectorLevelMin is the lowest experience level.
	SelectorLevelMin = "lm"
	// SelectorX is where the search is from, on x.
	SelectorX = "x"
	// SelectorY is where the search is from, on y.
	SelectorY = "y"
	// SelectorZ is where the search is from, on z.
	SelectorZ = "z"
	// SelectorDX is the size of the box searched, on x.
	SelectorDX = "dx"
	// SelectorDY is the size of the box searched, on y.
	SelectorDY = "dy"
	// SelectorDZ is the size of the box searched, on z.
	SelectorDZ = "dz"
	// SelectorRadiusMax is the furthest a target is.
	SelectorRadiusMax = "r"
	// SelectorRadiusMin is the nearest a target is.
	SelectorRadiusMin = "rm"
	// SelectorPitchMax is the highest pitch, in degrees.
	SelectorPitchMax = "rx"
	// SelectorPitchMin is the lowest pitch, in degrees.
	SelectorPitchMin = "rxm"
	// SelectorYawMax is the highest yaw, in degrees.
	SelectorYawMax = "ry"
	// SelectorYawMin is the lowest yaw, in degrees.
	SelectorYawMin = "rym"
	// SelectorScores is ranges its scores are in.
	SelectorScores = "scores"
	// SelectorHasItem is items it holds.
	SelectorHasItem = "hasitem"
	// SelectorHasPermission is input permissions it has or lacks.
	SelectorHasPermission = "haspermission"
	// SelectorHasProperty is entity properties and their values.
	SelectorHasProperty = "has_property"
)

// selectorArgKinds are the arguments a selector takes.
var selectorArgKinds = map[string]selectorArgKind{
	SelectorName:     {value: valueWord, not: true, repeat: true},
	SelectorFamily:   {value: valueWord, not: true, repeat: true},
	SelectorTag:      {value: valueWord, not: true, repeat: true, empty: true},
	SelectorType:     {value: valueType, not: true, repeat: true},
	SelectorMode:     {value: valueMode, not: true},
	SelectorCount:    {value: valueInt},
	SelectorLevelMax: {value: valueLevel}, SelectorLevelMin: {value: valueLevel},
	SelectorX: {value: valueCoord}, SelectorY: {value: valueCoord}, SelectorZ: {value: valueCoord},
	SelectorDX: {value: valueNumber}, SelectorDY: {value: valueNumber}, SelectorDZ: {value: valueNumber},
	SelectorRadiusMax: {value: valueNumber}, SelectorRadiusMin: {value: valueNumber},
	SelectorPitchMax: {value: valueNumber}, SelectorPitchMin: {value: valueNumber},
	SelectorYawMax: {value: valueNumber}, SelectorYawMin: {value: valueNumber},
	SelectorScores:  {value: valueScores},
	SelectorHasItem: {value: valueNested}, SelectorHasPermission: {value: valueNested}, SelectorHasProperty: {value: valueNested},
}

// selectorModes are the game modes a selector's m takes. Another case of one of them, or
// another number, is read but refused as an invalid game mode.
var selectorModes = []string{
	"0", "1", "2", commandword.S, commandword.C, commandword.A, commandword.D, commandword.Survival, commandword.Creative, commandword.Adventure, commandword.Default, commandword.Spectator,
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
// what belongs to it, one mark of a selector, a quoted text with its quotes (or the rest,
// when none ends it), or any other text up to a space.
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
	case c == '"':
		if end := strings.IndexByte(s[i+1:], c); end >= 0 {
			return i + end + 2
		}
		return len(s)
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
	if strings.HasPrefix(sc.Line[start:], wildcard) {
		n = len(wildcard)
	} else if !isWord(sc.Line[start : start+n]) {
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
		if strings.HasPrefix(rest, wildcard) {
			sc.i += len(wildcard)
			return wildcard, true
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
	if m, ok := s.Arg(SelectorMode); ok && !slices.Contains(selectorModes, m.Value) {
		return KeyInvalidMode, []string{m.Value}
	}
	if c, ok := number(SelectorCount); ok && c == 0 {
		return TextCountZero, nil
	}
	r, hasR := number(SelectorRadiusMax)
	rm, hasRM := number(SelectorRadiusMin)
	if r < 0 || rm < 0 {
		return KeyRadiusNegative, nil
	}
	for key, limit := range map[string]float64{
		SelectorPitchMax: maxSelectorPitch, SelectorPitchMin: maxSelectorPitch, SelectorYawMax: maxSelectorYaw, SelectorYawMin: maxSelectorYaw,
	} {
		if v, _ := number(key); v < -limit || v > limit {
			return KeyRotationError, nil
		}
	}
	l, hasL := number(SelectorLevelMax)
	lm, hasLM := number(SelectorLevelMin)
	if hasL && hasLM && lm > l {
		return KeyLevelError, nil
	}
	if hasR && hasRM && rm > r {
		return KeyRadiusError, nil
	}
	// One name and one type may be asked for; any number may be ruled out.
	names, types := 0, 0
	for _, a := range s.Args {
		if a.Key == SelectorName && !a.Negated {
			names++
		}
		if a.Key == SelectorType && !a.Negated {
			types++
		}
	}
	if names > 1 {
		return KeyTooManyNames, nil
	}
	if types > 1 {
		return KeyDuplicateType, nil
	}
	if _, ok := s.Arg(SelectorType); ok && (s.Kind == SelectAll || s.Kind == SelectNearest) {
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
	return len(items) == 0 || identifier.Full(name) == blockname.Air || slices.Contains(items, name)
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
