package command

import (
	"slices"
	"strings"
)

// kindNames is what /help calls the arguments that take no word of a list.
var kindNames = map[kind]string{
	kindInt: "int", kindFloat: "float", kindString: "string", kindText: "message", kindJSON: "json",
	kindPosition: "x y z", kindBlockPosition: "x y z", kindRelativeFloat: "value", kindTargets: "target",
	kindScoreHolders: "target", kindCommandLine: "command", kindOperator: "operator",
	kindCompare: "compare operator", kindWildcardInt: "wildcard int", kindBlockStates: "block states",
	kindRange: "integer range", kindTimeMarker: "timemarker name", kindBool: EnumBoolean,
}

// usable reports whether src may run the command now: its level is enough, and it is no cheat
// while the world's cheats are off.
func (c *Command) usable(src Source) bool {
	if s, limited := src.(CheatSource); limited && c.cheat && !s.CheatsAllowed() {
		return false
	}
	return Visible(c, src)
}

// HelpPages are the lines of /help for src: every way to call every command it may run, by all of
// the command's names, in alphabetical order.
func (m *Manager) HelpPages(src Source) []string {
	t := m.state.Load()
	commands := map[string]*Command{}
	var names []string
	for _, c := range t.commands {
		if !c.usable(src) {
			continue
		}
		for _, name := range c.names() {
			names = append(names, name)
			commands[name] = c
		}
	}
	slices.Sort(names)
	lines := make([]string, 0, len(names))
	for _, name := range names {
		lines = append(lines, m.usages(t, commands[name], name, src)...)
	}
	return lines
}

// HelpOf is the command a name belongs to and the ways to call it by that name as it was typed, in
// alphabetical order; false when src may not run it or there is none.
func (m *Manager) HelpOf(src Source, name string) (*Command, []string, bool) {
	t := m.state.Load()
	c, ok := t.byName[strings.ToLower(name)]
	if !ok || !c.usable(src) {
		return nil, nil, false
	}
	return c, m.usages(t, c, name, src), true
}

// usages are the ways to call the command as /help writes them, in alphabetical order.
func (m *Manager) usages(t *table, c *Command, name string, src Source) []string {
	lines := make([]string, 0, len(c.overloads))
	for _, o := range c.overloads {
		var b strings.Builder
		b.WriteString("/" + name)
		for _, p := range o.params {
			b.WriteString(" " + m.usage(t, c, p, src))
		}
		lines = append(lines, b.String())
	}
	slices.Sort(lines)
	return slices.Compact(lines)
}

// usage is an argument as /help writes it: <name: kind>, or [name: kind] for one that may be left
// out; a single fixed word stands for itself.
func (m *Manager) usage(t *table, c *Command, p param, src Source) string {
	open, end := "<", ">"
	if p.optional {
		open, end = "[", "]"
	}
	of := func(kind string) string { return open + p.name + ": " + kind + end }
	switch p.kind {
	case kindLiteral:
		if !p.optional {
			return p.literal
		}
		return of(p.list)
	case kindChain:
		return of(chainName(c.name))
	case kindLevels:
		return of(kindNames[kindInt]) + strings.ToUpper(levelsSuffix)
	case kindEnum:
		if isDynamic(p.enum) {
			if own, ok := listedKinds[p.enum.Type()]; ok {
				return of(own.name)
			}
			return of(kindNames[kindString])
		}
		words := m.optionsOf(t, p.enum, src)
		switch {
		case len(words) == 1 && !p.optional:
			return words[0]
		case t.byWords[p.enum.Type()]:
			return open + strings.Join(words, "|") + end
		}
		return of(p.enum.Type())
	}
	return of(kindNames[p.kind])
}
