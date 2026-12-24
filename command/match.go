package command

import (
	"fmt"
	"reflect"
	"strings"
)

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
	sel, start, err := m.selector(sc)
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

// selector reads a selector or a name. As on BDS only a source that may run operators' commands,
// with the world's cheats on, may use a selector.
func (m *matcher) selector(sc *Scanner) (Selector, int, *ParseError) {
	sel, start, err := sc.ReadSelector()
	if err != nil || sel.Kind == "" {
		return sel, start, err
	}
	if s, limited := m.src.(CheatSource); limited && (!s.CheatsAllowed() || s.Permission() < GameDirectors) {
		return sel, start, sc.failAt(start, KeySelector)
	}
	return sel, start, nil
}

// try parses rest against one overload.
func (m *matcher) try(o overload, sc *Scanner) ([]reflect.Value, *ParseError) {
	values := make([]reflect.Value, len(o.params))
	// left is why the argument just left out did not read: when the next one does not fit either,
	// it says more.
	var left *ParseError
	for i, p := range o.params {
		if p.optional && !p.skipped && sc.done() {
			break
		}
		at := sc.i
		v, err := m.read(sc, p)
		if err != nil && p.skipped {
			sc.i, left = at, err
			continue
		}
		if err != nil {
			if left != nil && left.Start > err.Start {
				err = left
			}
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
func (m *matcher) checkLine(sc *Scanner, start int) (*Command, *ParseError) {
	line := sc.Line[start:]
	if strings.HasPrefix(line, "/") {
		start++
		line = line[1:]
	}
	name, _, _ := strings.Cut(line, " ")
	c, ok := m.t.byName[strings.ToLower(name)]
	if !ok || m.src.Permission() < c.permission || c.permission == Internal && m.src.Permission() != Internal {
		return nil, sc.syntaxAt(start)
	}
	inner := &matcher{m: m.m, t: m.t, src: m.src, cmd: c, lazy: true}
	at := start + len(name)
	rest := &Scanner{Line: sc.Line, i: at, Base: sc.Base, Full: sc.Full}
	_, _, err := inner.best(rest)
	return c, err
}

// CheckLine reports what is wrong with a line of a function, a command without its slash, as BDS
// words it: a command that is not there, or arguments that do not read. What it names, such as a
// player or a function, is not looked for, nor is whether src may run it.
func (m *Manager) CheckLine(src Source, line string) error {
	name, rest, _ := strings.Cut(line, " ")
	if strings.HasPrefix(name, "/") {
		return fmt.Errorf("unknown or invalid command '%s' (Commands in functions may not begin with '/')", name)
	}
	t := m.state.Load()
	c, ok := t.byName[strings.ToLower(name)]
	if !ok || c.permission == Internal {
		return fmt.Errorf("unknown or invalid command '%s'", name)
	}
	mt := &matcher{m: m, t: t, src: src, cmd: c, lazy: true}
	if _, _, err := mt.best(&Scanner{Line: rest, Base: len(line) - len(rest), Full: line}); err != nil {
		return fmt.Errorf("command failed to parse with error '%w'", err)
	}
	return nil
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
	// BDS leaves the slash out of what it quotes, and the space of a command without arguments.
	full := name
	if rest != "" {
		full += " " + rest
	}
	sc := &Scanner{Line: rest, Base: len(full) - len(rest), Full: full}
	m := *mt
	m.cmd, m.lazy = c, mt.lazy || c.chained()
	o, values, err := m.best(sc)
	if err != nil {
		return nil, err
	}
	return func(src Source, out *Output) { o.run(src, values, out) }, nil
}
