package command

import (
	"errors"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/helix-bedrock/helix-data/commandword"
)

// Selector is a target as typed: @a, @p, @r, @e, @s or @initiator with its arguments, or
// a player's name.
type Selector struct {
	// Kind is the letter after @ ("a", "p", "r", "e", "s", "initiator"), or "" for a name.
	Kind string
	// Name is the name typed when Kind is "".
	Name string
	// Args are the arguments in brackets, in order.
	Args []SelectorArg
	// Items, Properties and Permissions are what the hasitem, has_property and
	// haspermission in Args ask for. All of them must hold.
	Items       []ItemFilter
	Properties  []PropertyFilter
	Permissions []PermissionFilter
}

// SelectorArg is one key=value in a selector's brackets; Negated is a value starting "!".
type SelectorArg struct {
	Key, Value string
	Negated    bool
}

// Arg is the first argument with a key.
func (s Selector) Arg(key string) (SelectorArg, bool) {
	for _, a := range s.Args {
		if a.Key == key {
			return a, true
		}
	}
	return SelectorArg{}, false
}

// String is the selector as typed.
func (s Selector) String() string {
	if s.Kind == "" {
		return s.Name
	}
	var b strings.Builder
	b.WriteString("@" + s.Kind)
	if len(s.Args) > 0 {
		b.WriteByte('[')
		for i, a := range s.Args {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(a.Key + "=")
			if a.Negated {
				b.WriteByte('!')
			}
			b.WriteString(a.Value)
		}
		b.WriteByte(']')
	}
	return b.String()
}

// The selectors BDS knows, as they are written after the @.
const (
	// SelectAll finds every player.
	SelectAll = "a"
	// SelectNearest finds the nearest player.
	SelectNearest = "p"
	// SelectRandom finds a random player.
	SelectRandom = "r"
	// SelectEntities finds every entity.
	SelectEntities = "e"
	// SelectSelf finds who runs the command.
	SelectSelf = "s"
	// SelectInitiator finds the player who started a dialogue.
	SelectInitiator = "initiator"
)

// selectorKinds are the selectors BDS knows.
var selectorKinds = []string{SelectAll, SelectNearest, SelectRandom, SelectEntities, SelectSelf, SelectInitiator}

// ParseError is why an overload did not fit, at a place in the line.
type ParseError struct {
	// Full is the whole line.
	Full string
	// Start and End are where in Full the part the error is about begins and ends.
	Start, End int
	// Syntax is set for an error that shows where the line went wrong; others show Key and
	// Params.
	Syntax bool
	// Key is the message of an error that is no syntax error.
	Key string
	// Params are the values Key's message shows.
	Params []string
}

// syntaxContext is how many characters of the line a syntax error shows before and after
// the token that failed, as BDS cuts them.
const syntaxContext = 10

// Report writes the error as BDS words it.
func (e *ParseError) Report(out *Output) {
	if e.Syntax {
		end := min(max(e.End, e.Start), len(e.Full))
		start := min(e.Start, end)
		before, after := e.Full[max(start-syntaxContext, 0):start], e.Full[end:min(end+syntaxContext, len(e.Full))]
		out.Fail(KeySyntax, before, e.Full[start:end], after)
		return
	}
	out.Fail(e.Key, e.Params...)
}

// Scanner reads arguments off a line.
type Scanner struct {
	// Line is the text that is read.
	Line string
	// i is where in Line the next argument is read.
	i int
	// Base is where Line starts in Full.
	Base int
	// Full is the whole line Line is a part of, which errors show.
	Full string
	// IsType reports whether a word is an entity type, for a selector's type; nil takes any.
	IsType func(string) bool
	// IsItem and IsProperty do the same for a selector's hasitem and has_property.
	IsItem, IsProperty func(string) bool
}

func (sc *Scanner) skipSpace() {
	for sc.i < len(sc.Line) && sc.Line[sc.i] == ' ' {
		sc.i++
	}
}

func (sc *Scanner) done() bool {
	sc.skipSpace()
	return sc.i >= len(sc.Line)
}

// syntaxAt is a syntax error at the token from start.
func (sc *Scanner) syntaxAt(start int) *ParseError {
	end := start
	for end < len(sc.Line) && sc.Line[end] != ' ' {
		end++
	}
	return &ParseError{Full: sc.Full, Start: sc.Base + start, End: sc.Base + end, Syntax: true}
}

// failAt is a value error at start.
func (sc *Scanner) failAt(start int, key string, params ...string) *ParseError {
	return &ParseError{Full: sc.Full, Start: sc.Base + start, End: sc.Base + start, Key: key, Params: params}
}

// word reads one word, or a quoted string with \" and \\ escapes.
func (sc *Scanner) word() (string, int, bool) {
	sc.skipSpace()
	start := sc.i
	if sc.i >= len(sc.Line) {
		return "", start, false
	}
	if sc.Line[sc.i] != '"' {
		for sc.i < len(sc.Line) && sc.Line[sc.i] != ' ' {
			sc.i++
		}
		return sc.Line[start:sc.i], start, true
	}
	var b strings.Builder
	for sc.i++; sc.i < len(sc.Line); sc.i++ {
		c := sc.Line[sc.i]
		switch {
		case c == '\\' && sc.i+1 < len(sc.Line):
			sc.i++
			b.WriteByte(sc.Line[sc.i])
		case c == '"':
			sc.i++
			return b.String(), start, true
		default:
			b.WriteByte(c)
		}
	}
	sc.i = start
	return "", start, false
}

// token is the next token of a block states argument: a quoted string (with its quotes), a run
// of letters, digits, _, - and ., or one other character. It is empty at the end of the line.
func (sc *Scanner) token() (tok string, start int) {
	sc.skipSpace()
	start = sc.i
	if start >= len(sc.Line) {
		return "", start
	}
	if sc.Line[start] == '"' {
		if end := strings.IndexByte(sc.Line[start+1:], '"'); end >= 0 {
			sc.i = start + end + 2
			return sc.Line[start:sc.i], start
		}
	}
	for sc.i < len(sc.Line) && stateChar(sc.Line[sc.i]) {
		sc.i++
	}
	if sc.i == start {
		sc.i++
	}
	return sc.Line[start:sc.i], start
}

// stateChar reports whether c can be in an unquoted word of a block states argument.
func stateChar(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-' || c == '.'
}

// ReadBlockStates reads a BlockStates argument: [], or ["name"=value,...] with each value a
// quoted string, a whole number, true or false.
func (sc *Scanner) ReadBlockStates() (BlockStates, *ParseError) {
	fail := func(tok string, start int) (BlockStates, *ParseError) {
		e := sc.syntaxAt(start)
		e.End = e.Start + len(tok)
		return nil, e
	}
	if tok, at := sc.token(); tok != "[" {
		return fail(tok, at)
	}
	out := BlockStates{}
	tok, at := sc.token()
	if tok == "]" {
		return out, nil
	}
	for {
		name, ok := quoted(tok)
		if !ok {
			return fail(tok, at)
		}
		if tok, at = sc.token(); tok != "=" {
			return fail(tok, at)
		}
		tok, at = sc.token()
		v, ok := stateValue(tok)
		if !ok {
			return fail(tok, at)
		}
		out = append(out, BlockState{Name: name, Value: v})
		switch tok, at = sc.token(); tok {
		case "]":
			return out, nil
		case ",":
			tok, at = sc.token()
		default:
			return fail(tok, at)
		}
	}
}

// quoted is a quoted token's text.
func quoted(tok string) (string, bool) {
	if len(tok) < 2 || tok[0] != '"' || tok[len(tok)-1] != '"' {
		return "", false
	}
	return tok[1 : len(tok)-1], true
}

// stateValue is a block state's value as typed.
func stateValue(tok string) (any, bool) {
	if s, ok := quoted(tok); ok {
		return s, true
	}
	switch strings.ToLower(tok) {
	case commandword.True:
		return true, true
	case commandword.False:
		return false, true
	}
	v, err := strconv.ParseInt(tok, 10, 32)
	return int32(v), err == nil
}

// ReadCoord reads one coordinate. Coordinates may touch: "~~1~".
func (sc *Scanner) ReadCoord() (Coord, int, bool) {
	if sc.i >= len(sc.Line) || sc.Line[sc.i] != '~' && sc.Line[sc.i] != '^' {
		sc.skipSpace()
	}
	start := sc.i
	if sc.i >= len(sc.Line) {
		return Coord{}, start, false
	}
	var c Coord
	switch sc.Line[sc.i] {
	case '~':
		c.Relative = true
		sc.i++
	case '^':
		c.Local = true
		sc.i++
	}
	numStart := sc.i
	for sc.i < len(sc.Line) && strings.IndexByte("0123456789.-+", sc.Line[sc.i]) >= 0 {
		sc.i++
	}
	if num := sc.Line[numStart:sc.i]; num != "" {
		v, err := strconv.ParseFloat(num, 64)
		// A bare .5 is not a coordinate, though 0.5, -.5 and ~.5 are.
		if err != nil || !finite32(v) || num[0] == '.' && numStart == start {
			sc.i = start
			return Coord{}, start, false
		}
		c.Value = v
	} else if !c.Relative && !c.Local {
		return Coord{}, start, false
	}
	if sc.i < len(sc.Line) && sc.Line[sc.i] != ' ' && sc.Line[sc.i] != '~' && sc.Line[sc.i] != '^' {
		sc.i = start
		return Coord{}, start, false
	}
	return c, start, true
}

// finite32 reports whether v is a number a 32-bit float holds. BDS reads every command
// number as one and has no words for NaN or infinity; Go's parser takes "NaN", "Inf" and
// numbers past the float's range, which would put a player or a structure at a position or
// time that is not a number.
func finite32(v float64) bool {
	return !math.IsNaN(v) && math.Abs(v) <= math.MaxFloat32
}

// centred is a coordinate at the middle of its block, as BDS reads x and z of every
// position: a number typed without a decimal point gets 0.5 added, so 5 is 5.5 and -5 is
// -4.5, while 5.0 stays 5. ~ and ^ offsets are left as typed. The sum is a 32-bit one, as
// BDS's is. typed is the coordinate's text.
func centred(c Coord, typed string) Coord {
	if !c.Relative && !c.Local && !strings.Contains(typed, ".") {
		c.Value = float64(float32(c.Value) + 0.5)
	}
	return c
}

// position reads three coordinates, x and z centred on their block; ^ may not mix with the
// others.
func (sc *Scanner) position() (Position, *ParseError) {
	var p Position
	for i, at := range []*Coord{&p.X, &p.Y, &p.Z} {
		c, start, ok := sc.ReadCoord()
		if !ok {
			return p, sc.syntaxAt(start)
		}
		if i > 0 && c.Local != p.X.Local {
			return p, sc.syntaxAt(start)
		}
		if at != &p.Y {
			c = centred(c, sc.Line[start:sc.i])
		}
		*at = c
	}
	return p, nil
}

// ReadSelector reads @x[...] or a name.
func (sc *Scanner) ReadSelector() (Selector, int, *ParseError) {
	sc.skipSpace()
	start := sc.i
	if sc.i >= len(sc.Line) {
		return Selector{}, start, sc.syntaxAt(start)
	}
	if sc.Line[sc.i] != '@' {
		name, at, err := sc.name()
		return Selector{Name: name}, at, err
	}
	sc.i++
	kindStart := sc.i
	sc.i += wordLen(sc.Line[sc.i:])
	sel := Selector{Kind: sc.Line[kindStart:sc.i]}
	if !slices.Contains(selectorKinds, sel.Kind) {
		return Selector{}, start, sc.tokenError(start)
	}
	// The arguments may stand apart from the selector: @e [type=cow].
	args := *sc
	args.skipSpace()
	if !args.mark('[') {
		return sel, start, nil
	}
	*sc = args
	if err := sc.selectorArgs(&sel, start); err != nil {
		return Selector{}, start, err
	}
	return sel, start, nil
}

// closingBracket is the index of the bracket or brace closing the one s starts with,
// skipping those nested inside it (hasitem=[{...}]) and quoted text; -1 if it is never
// closed.
func closingBracket(s string) int {
	depth, quoted := 0, false
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '"':
			quoted = !quoted
		case quoted:
		case c == '[' || c == '{':
			depth++
		case c == ']' || c == '}':
			depth--
			if depth <= 0 {
				return i
			}
		}
	}
	return -1
}

// splitTopLevel splits a selector's or a score map's body on the commas that are not
// inside nested brackets, braces or quotes.
func splitTopLevel(s string) []string {
	var parts []string
	depth, quoted, from := 0, false, 0
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '"':
			quoted = !quoted
		case quoted:
		case c == '[' || c == '{':
			depth++
		case c == ']' || c == '}':
			depth--
		case c == ',' && depth == 0:
			parts = append(parts, s[from:i])
			from = i + 1
		}
	}
	return append(parts, s[from:])
}

// ParseSelector reads a whole string as a selector (@a[...]) or a name, as rawtext's
// selector and score parts take one. Text not starting with @ is a name, spaces and all; ok is false when it is not one.
func ParseSelector(s string) (Selector, bool) {
	if name := strings.TrimSpace(s); !strings.HasPrefix(name, "@") {
		return Selector{Name: name}, name != ""
	}
	sc := &Scanner{Line: s, Full: s}
	sel, _, err := sc.ReadSelector()
	if err != nil {
		return Selector{}, false
	}
	sc.skipSpace()
	return sel, sc.i == len(sc.Line)
}

// SplitArgs splits the body of a nested selector value, such as scores' {a=1..,b=!2},
// into its key=value parts.
func SplitArgs(body string) []string { return splitTopLevel(body) }

// notNumber is the error for a word that is no number: BDS names a number too big to hold and
// takes anything else as a syntax error.
func (sc *Scanner) notNumber(start int, w string, err error) *ParseError {
	if err == nil || errors.Is(err, strconv.ErrRange) {
		return sc.failAt(start, KeyNum, w)
	}
	return sc.syntaxAt(start)
}

// read reads one argument's value.
func (m *matcher) read(sc *Scanner, p param) (reflect.Value, *ParseError) {
	switch p.kind {
	case kindText:
		if err := sc.ReadMessage(); err != nil {
			return reflect.Value{}, err
		}
		sc.skipSpace()
		text := sc.Line[sc.i:]
		sc.i = len(sc.Line)
		return reflect.ValueOf(Text(text)), nil
	case kindJSON:
		v, err := sc.ReadJSON()
		return reflect.ValueOf(v), err
	case kindPosition, kindBlockPosition:
		pos, err := sc.position()
		if err != nil {
			return reflect.Value{}, err
		}
		if p.kind == kindBlockPosition {
			return reflect.ValueOf(BlockPosition(pos)), nil
		}
		return reflect.ValueOf(pos), nil
	case kindRelativeFloat:
		c, start, ok := sc.ReadCoord()
		if !ok || c.Local {
			return reflect.Value{}, sc.syntaxAt(start)
		}
		return reflect.ValueOf(RelativeFloat{Value: c.Value, Relative: c.Relative}), nil
	case kindChain:
		next, err := m.chain(sc)
		if err != nil {
			return reflect.Value{}, err
		}
		return reflect.ValueOf(Chain{Next: next}), nil
	case kindCommandLine:
		sc.skipSpace()
		start := sc.i
		line := sc.Line[sc.i:]
		if err := m.checkLine(sc, start); err != nil {
			return reflect.Value{}, err
		}
		sc.i = len(sc.Line)
		return reflect.ValueOf(CommandLine{line: line, m: m.m}), nil
	case kindTargets:
		m.names(sc)
		sel, start, err := sc.ReadSelector()
		if err != nil {
			return reflect.Value{}, err
		}
		if m.lazy {
			return reflect.ValueOf(Targets{Selector: sel}), nil
		}
		found := m.src.Targets(sel)
		if len(found) == 0 && !p.none {
			return reflect.Value{}, sc.failAt(start, KeyNoTarget)
		}
		return reflect.ValueOf(Targets{Selector: sel, List: found}), nil
	case kindScoreHolders:
		return m.scoreHolders(sc)
	case kindBlockStates:
		states, err := sc.ReadBlockStates()
		if err != nil {
			return reflect.Value{}, err
		}
		return reflect.ValueOf(states), nil
	case kindString:
		w, err := sc.ReadText()
		if err != nil {
			return reflect.Value{}, err
		}
		return reflect.ValueOf(w), nil
	case kindTimeMarker:
		start := sc.i
		w, err := sc.ReadText()
		if err != nil {
			return reflect.Value{}, err
		}
		if _, err := strconv.ParseFloat(w, 64); err == nil {
			return reflect.Value{}, sc.syntaxAt(start)
		}
		return reflect.ValueOf(TimeMarker(w)), nil
	}
	if p.kind == kindEnum && isDynamic(p.enum) {
		// A soft enum's options are only suggestions: BDS takes any word a string argument
		// takes, as typed, and the command checks it.
		w, err := sc.dynamicWord(p.enum)
		if err != nil {
			return reflect.Value{}, err
		}
		return reflect.ValueOf(w), nil
	}
	w, start, ok := sc.word()
	if !ok {
		return reflect.Value{}, sc.syntaxAt(start)
	}
	switch p.kind {
	case kindLiteral:
		if !strings.EqualFold(w, p.literal) {
			return reflect.Value{}, sc.syntaxAt(start)
		}
		return reflect.ValueOf(Literal{}), nil
	case kindInt:
		v, err := strconv.ParseInt(w, 10, 32)
		if err != nil {
			return reflect.Value{}, sc.notNumber(start, w, err)
		}
		return reflect.ValueOf(v), nil
	case kindRange:
		if strings.Trim(w, "!-.0123456789") != "" {
			return reflect.Value{}, sc.syntaxAt(start)
		}
		return reflect.ValueOf(Range(w)), nil
	case kindLevels:
		n := strings.TrimRight(w, levelsSuffix+strings.ToUpper(levelsSuffix))
		v, err := strconv.ParseInt(n, 10, 32)
		if err != nil || len(n) != len(w)-1 {
			return reflect.Value{}, sc.syntaxAt(start)
		}
		return reflect.ValueOf(v), nil
	case kindFloat:
		v, err := strconv.ParseFloat(w, 64)
		if err != nil || !finite32(v) {
			return reflect.Value{}, sc.notNumber(start, w, err)
		}
		return reflect.ValueOf(v), nil
	case kindBool:
		switch strings.ToLower(w) {
		case commandword.True:
			return reflect.ValueOf(true), nil
		case commandword.False:
			return reflect.ValueOf(false), nil
		}
		return reflect.Value{}, sc.syntaxAt(start)
	case kindWildcardInt:
		if w == wildcard {
			return reflect.ValueOf(WildcardInt{Any: true}), nil
		}
		v, err := strconv.ParseInt(w, 10, 32)
		if err != nil {
			return reflect.Value{}, sc.failAt(start, KeyNum, w)
		}
		return reflect.ValueOf(WildcardInt{Value: int32(v)}), nil
	case kindOperator:
		if !slices.Contains(Operators, w) {
			return reflect.Value{}, sc.failAt(start, keyInvalidOperation, w)
		}
		return reflect.ValueOf(Operator(w)), nil
	case kindCompare:
		if !slices.Contains(CompareOperators, w) {
			return reflect.Value{}, sc.syntaxAt(start)
		}
		return reflect.ValueOf(CompareOperator(w)), nil
	case kindEnum:
		if i := strings.IndexByte(w, '['); i > 0 && p.enum.Type() == EnumBlock && sc.Line[start] != '"' {
			// Block states may touch the block's name: stone["a"=1].
			w, sc.i = w[:i], start+i
		}
		for _, o := range m.m.optionsOf(m.t, p.enum, m.src) {
			if strings.EqualFold(o, w) {
				if _, typed := p.enum.(TypedEnum); typed {
					return reflect.ValueOf(w), nil
				}
				return reflect.ValueOf(o), nil
			}
		}
		return reflect.Value{}, sc.syntaxAt(start)
	}
	return reflect.ValueOf(w), nil
}

// scoreHolders reads "*" (in quotes or not), a selector or a name as BDS's wildcard target does: a selector
// must find someone, a name that is no online player's is a fake player.
func (m *matcher) scoreHolders(sc *Scanner) (reflect.Value, *ParseError) {
	sc.skipSpace()
	m.names(sc)
	if sc.i < len(sc.Line) && sc.Line[sc.i] == '#' {
		// A name starting with # is a fake player the sidebar hides.
		start := sc.i
		sc.i++
		sc.i += wordLen(sc.Line[sc.i:])
		if sc.i == start+1 || sc.i < len(sc.Line) && sc.Line[sc.i] != ' ' {
			return reflect.Value{}, sc.tokenError(sc.i)
		}
		h := ScoreHolders{Selector: Selector{Name: sc.Line[start:sc.i]}}
		if !m.lazy {
			h.List = m.src.Targets(h.Selector)
		}
		return reflect.ValueOf(h), nil
	}
	sel, start, err := sc.ReadSelector()
	if err != nil {
		return reflect.Value{}, err
	}
	if sel.Kind == "" && sel.Name == wildcard {
		return reflect.ValueOf(ScoreHolders{Wildcard: true}), nil
	}
	h := ScoreHolders{Selector: sel}
	if m.lazy {
		return reflect.ValueOf(h), nil
	}
	h.List = m.src.Targets(sel)
	if sel.Kind != "" && len(h.List) == 0 {
		return reflect.Value{}, sc.failAt(start, KeyNoTarget)
	}
	return reflect.ValueOf(h), nil
}

// matcher matches a line against a command's overloads for one source.
type matcher struct {
	m   *Manager
	t   *table
	src Source
	// cmd is the command being matched, whose overloads a Chain reads the rest against.
	cmd *Command
	// lazy leaves Targets unresolved, for chained commands and checked command lines.
	lazy bool
}

// try parses rest against one overload.
func (m *matcher) try(o overload, sc *Scanner) ([]reflect.Value, *ParseError) {
	values := make([]reflect.Value, len(o.params))
	for i, p := range o.params {
		if p.optional && sc.done() {
			break
		}
		v, err := m.read(sc, p)
		if err != nil {
			return nil, err
		}
		values[i] = v
	}
	if !sc.done() {
		return nil, sc.syntaxAt(sc.i)
	}
	return values, nil
}

// best fits the rest of a scanner to one of the command's overloads. Without one, the error
// is the one that got furthest into the line, as BDS reports; of two at one place a wrong
// value, such as a selector nobody matches, says more than words that do not fit.
func (m *matcher) best(sc *Scanner) (overload, []reflect.Value, *ParseError) {
	var bestErr *ParseError
	for _, o := range m.cmd.overloads {
		try := *sc
		values, err := m.try(o, &try)
		if err == nil {
			*sc = try
			return o, values, nil
		}
		if bestErr == nil || err.Start > bestErr.Start || err.Start == bestErr.Start && bestErr.Syntax && !err.Syntax {
			bestErr = err
		}
	}
	return overload{}, nil, bestErr
}

// chain reads the rest of the line as the next subcommand of the same command.
func (m *matcher) chain(sc *Scanner) (Runnable, *ParseError) {
	sc.skipSpace()
	start := sc.i
	o, values, err := m.best(sc)
	if err != nil {
		return nil, err
	}
	if o.build == nil {
		return nil, sc.syntaxAt(start)
	}
	return o.build(values), nil
}

// checkLine checks the syntax of a command typed as an argument, from start to the end of
// the line, as the source would run it: a command it may not run is unknown.
func (m *matcher) checkLine(sc *Scanner, start int) *ParseError {
	line := sc.Line[start:]
	if strings.HasPrefix(line, "/") {
		start++
		line = line[1:]
	}
	name, _, _ := strings.Cut(line, " ")
	c, ok := m.t.byName[strings.ToLower(name)]
	if !ok || m.src.Permission() < c.permission || c.permission == Internal && m.src.Permission() != Internal {
		return sc.syntaxAt(start)
	}
	inner := &matcher{m: m.m, t: m.t, src: m.src, cmd: c, lazy: true}
	at := start + len(name)
	rest := &Scanner{Line: sc.Line, i: at, Base: sc.Base, Full: sc.Full}
	_, _, err := inner.best(rest)
	return err
}

// chained reports whether the command has a Chain argument.
func (c *Command) chained() bool {
	for _, o := range c.overloads {
		for _, p := range o.params {
			if p.kind == kindChain {
				return true
			}
		}
	}
	return false
}

// match finds the overload a line fits and returns how to run it.
func (c *Command) match(mt *matcher, name, rest string) (func(Source, *Output), *ParseError) {
	full := name + " " + rest // BDS leaves the slash out of what it quotes
	sc := &Scanner{Line: rest, Base: len(full) - len(rest), Full: full}
	m := *mt
	m.cmd, m.lazy = c, c.chained()
	o, values, err := m.best(sc)
	if err != nil {
		return nil, err
	}
	return func(src Source, out *Output) { o.run(src, values, out) }, nil
}
