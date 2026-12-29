// Package command is Helix's command system: commands are declared once, as Go structs or
// with a Builder, and the package turns them into what the client shows (the names,
// overloads, argument types and suggestions of BDS's AvailableCommands packet), parses
// what a player types against them with BDS's error messages, checks permissions and
// runs them. Vanilla commands and plugin commands use it the same way, with no namespace
// prefix: a plugin's "home" is /home.
//
// The engine gives each command a Source (who runs it) and sends the Output back. The
// package knows nothing about players or the world, so it can be used and tested alone.
package command

import (
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/messagekey"
)

// Permission is the command permission level a source needs, BDS's levels.
type Permission uint8

// BDS's command permission levels, lowest first.
const (
	// Any lets everyone run the command.
	Any Permission = iota
	// GameDirectors are operators in game.
	GameDirectors
	// Admin is for commands such as kick and op.
	Admin
	// Host is the world's host.
	Host
	// Owner is the server owner: the console.
	Owner
	// Internal commands are never shown or run from a player.
	Internal
)

// Source is who runs a command: a player, the console, a command block or a plugin. The
// engine implements it.
type Source interface {
	// Name is the source's name in messages.
	Name() string
	// Permission is the source's command permission level.
	Permission() Permission
	// Position is where the source is, for relative coordinates and selectors.
	Position() mgl32.Vec3
	// Rotation is which way the source looks, yaw and pitch in degrees, for ^ coordinates.
	Rotation() (yaw, pitch float32)
	// Targets resolves a selector, or a name, as seen from the source.
	Targets(s Selector) []Target
}

// Target is something a selector found. The engine's players and entities implement it;
// commands type-assert to the kind they want.
type Target interface {
	// Name is the target's name in messages.
	Name() string
}

// Runnable is one way to call a command, an overload: a struct whose exported fields are
// its arguments, in order. Run is called on a copy filled with what was typed.
//
// Field types: int kinds, float32, float64, bool, string (one word or quoted), Text (the
// rest of the line), JSON (a JSON value, the rest of the line), Position, BlockPosition, Targets, Literal (a fixed word, given in the
// field's cmd tag), Item, Block, any string type implementing Enum, and Optional of any
// of these. The tag `cmd:"name"` names the argument; without it the field's name is used,
// starting lower case.
type Runnable interface {
	Run(src Source, out *Output)
}

// Spec declares a command made of struct overloads.
type Spec struct {
	// Name is what players type after the slash.
	Name string
	// Description is shown in the command list and /help.
	Description string
	// Aliases are other names for the command.
	Aliases []string
	// Permission is the level a source needs to see and run the command.
	Permission Permission
	// Hidden commands run but are never sent in the command list.
	Hidden bool
	// Cheat is a command that players may not run while the world's cheats are off.
	Cheat bool
	// Flags are what clients are told of the command besides Cheat, as BDS's command list has them.
	Flags uint16
	// OfClient is a command clients know by themselves (/help): it runs and is in /help, but is not
	// in the list they are sent.
	OfClient bool
	// Words is what clients are sent for the Literals of the overloads, by the word. One that is
	// not in it goes by the word itself, as argument and as list.
	Words map[string]Word
	// Overloads are the ways to call it, tried in order.
	Overloads []Runnable
}

// Word is what clients are sent for a Literal: which argument it is, and the name of the list it is
// the only word of. It changes nothing about what is typed.
type Word struct{ Argument, List string }

// Command is a command ready to register, from a Spec (Define) or a Builder (Build).
type Command struct {
	name, description string
	aliases           []string
	permission        Permission
	hidden            bool
	cheat             bool
	// flags and client are the Spec's Flags and OfClient.
	flags     uint16
	client    bool
	overloads []overload
	owner     string
}

// Name is the command's name.
func (c *Command) Name() string { return c.name }

// Description is the command's description.
func (c *Command) Description() string { return c.description }

// Aliases are the command's other names.
func (c *Command) Aliases() []string { return slices.Clone(c.aliases) }

// Cheat is whether players may not run the command while the world's cheats are off.
func (c *Command) Cheat() bool { return c.cheat }

// Permission is the level the command needs.
func (c *Command) Permission() Permission { return c.permission }

// Owner is the plugin that registered the command, "minecraft" for vanilla.
func (c *Command) Owner() string { return c.owner }

// Define checks a Spec and makes it a Command.
func Define(spec Spec) (*Command, error) {
	c, err := newCommand(spec.Name, spec.Description, spec.Aliases, spec.Permission, spec.Hidden)
	if err != nil {
		return nil, err
	}
	if len(spec.Overloads) == 0 {
		return nil, fmt.Errorf("command: %s: no overloads", spec.Name)
	}
	c.cheat, c.flags, c.client = spec.Cheat, spec.Flags, spec.OfClient
	for i, r := range spec.Overloads {
		o, err := structOverload(r)
		if err != nil {
			return nil, fmt.Errorf("command: %s: overload %d: %w", spec.Name, i, err)
		}
		for i := range o.params {
			if w, ok := spec.Words[o.params[i].literal]; ok && o.params[i].kind == kindLiteral {
				o.params[i].name, o.params[i].list = w.Argument, w.List
			}
		}
		c.overloads = append(c.overloads, o)
	}
	return c, nil
}

// newCommand checks the parts every command has.
func newCommand(name, description string, aliases []string, perm Permission, hidden bool) (*Command, error) {
	if !validName(name) {
		return nil, fmt.Errorf("command: %q is not a valid name", name)
	}
	for _, a := range aliases {
		if !validName(a) {
			return nil, fmt.Errorf("command: %s: alias %q is not a valid name", name, a)
		}
	}
	if perm > Internal {
		return nil, fmt.Errorf("command: %s: no permission level %d", name, perm)
	}
	return &Command{name: strings.ToLower(name), description: description, aliases: lowerAll(aliases), permission: perm, hidden: hidden}, nil
}

// validName reports whether a name can be typed: one word, no namespace.
func validName(name string) bool {
	return name != "" && !strings.ContainsAny(name, " \t\n:/\"")
}

// lowerAll is the strings in lower case.
func lowerAll(in []string) []string {
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = strings.ToLower(s)
	}
	return out
}

// Call is a command being run, as middleware sees it.
type Call struct {
	// Command is what runs.
	Command *Command
	// Source is who runs it.
	Source Source
	// Line is what was typed, without the slash.
	Line string
	// Output is what the source is told.
	Output *Output
}

// CheatSource is a source that cheat commands may be closed to: a player. A source that is not
// one, such as the console or a command block, runs them always.
type CheatSource interface {
	Source
	// CheatsAllowed is whether the world's cheats are on.
	CheatsAllowed() bool
}

// Middleware runs around every command: next runs the command (or the next middleware).
// Not calling next stops the command.
type Middleware func(c *Call, next func())

// ErrNotFound is returned for a name no command has.
var ErrNotFound = errors.New("command: not found")

// Manager holds the commands. Reads are lock free; Register, Remove, Wrap and the enum
// setters may be called from anywhere, at boot or while running, and tell the engine
// through OnChange so online players get the new list.
type Manager struct {
	log   *slog.Logger
	mu    sync.Mutex
	state atomic.Pointer[table]
	// changed is told when commands change, enum when an enum's options do.
	changed atomic.Pointer[func()]
	// onPanic is told when a command or middleware panics.
	onPanic atomic.Pointer[func(owner string, v any)]
	// enabled says whether an owner is on; nil means all are.
	enabled atomic.Pointer[func(owner string) bool]
	enum    atomic.Pointer[func(enumType string)]
}

// table is one version of the commands, never changed once published.
type table struct {
	// all is every command registered, also those of owners that are off and those another
	// owner's replaced: they come back when that owner is off. wraps is all the middleware.
	all   []*Command
	wraps []ownedMiddleware

	// The rest is what all and wraps come to with the owners that are on.
	byName     map[string]*Command
	commands   []*Command
	middleware []ownedMiddleware
	options    map[string][]string
	// limits say which words of a list clients keep back, by the list's name.
	limits map[string]func(word string) []Limit
	// byWords are the lists whose arguments clients show by their words, such as <eyes|feet>.
	byWords map[string]bool
}

// ownedMiddleware is middleware and who added it.
type ownedMiddleware struct {
	owner string
	fn    Middleware
}

// NewManager returns an empty Manager. log may be nil.
func NewManager(log *slog.Logger) *Manager {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	m := &Manager{log: log}
	words, err := vanillaWords()
	if err != nil {
		log.Error("no lists of words for the commands", "err", err)
	}
	options := make(map[string][]string, len(words))
	maps.Copy(options, words)
	byWords, err := shownByWords()
	if err != nil {
		log.Error("no lists of words shown for the commands", "err", err)
	}
	m.state.Store(&table{byName: map[string]*Command{}, options: options, limits: map[string]func(string) []Limit{}, byWords: byWords})
	return m
}

// OnChange sets what is told when commands change. The engine resends the command list.
func (m *Manager) OnChange(fn func()) { m.changed.Store(&fn) }

// OnEnumChange sets what is told when a dynamic enum's options change. The engine sends
// the new options to online players.
func (m *Manager) OnEnumChange(fn func(enumType string)) { m.enum.Store(&fn) }

// OnPanic sets what is told when a command's or middleware's code panics, with its owner.
func (m *Manager) OnPanic(fn func(owner string, v any)) { m.onPanic.Store(&fn) }

// SetEnabled sets what says whether an owner is on: the commands and middleware of one that
// is off are neither shown nor run. Call Refresh when its answers change.
func (m *Manager) SetEnabled(fn func(owner string) bool) {
	m.enabled.Store(&fn)
	m.Refresh()
}

// Refresh asks again which owners are on, and tells online players the commands they have now.
func (m *Manager) Refresh() {
	m.edit(func(*table) {})
	m.notify()
}

// edit publishes a changed copy of the table: fn changes all, wraps or options, and the rest
// follows from them.
func (m *Manager) edit(fn func(t *table)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	old := m.state.Load()
	t := &table{all: slices.Clone(old.all), wraps: slices.Clone(old.wraps), byName: make(map[string]*Command, len(old.byName)), options: maps.Clone(old.options), limits: maps.Clone(old.limits), byWords: old.byWords}
	fn(t)
	on := func(string) bool { return true }
	if fn := m.enabled.Load(); fn != nil {
		on = *fn
	}
	for _, c := range t.all {
		if on(c.owner) {
			t.put(c)
		}
	}
	for _, w := range t.wraps {
		if on(w.owner) {
			t.middleware = append(t.middleware, w)
		}
	}
	t.listNames()
	m.state.Store(t)
}

// put makes c usable, instead of any command with one of its names.
func (t *table) put(c *Command) {
	for _, name := range c.names() {
		if old, ok := t.byName[name]; ok {
			removeFrom(t, old)
		}
	}
	t.commands = append(t.commands, c)
	for _, name := range c.names() {
		t.byName[name] = c
	}
}

// names are the command's name and aliases.
func (c *Command) names() []string { return append([]string{c.name}, c.aliases...) }

// sharesName reports whether two commands have a name or alias in common.
func sharesName(a, b *Command) bool {
	return slices.ContainsFunc(a.names(), func(n string) bool { return slices.Contains(b.names(), n) })
}

// notify tells the engine the commands changed.
func (m *Manager) notify() {
	if fn := m.changed.Load(); fn != nil {
		(*fn)()
	}
}

// Register adds a command for owner. A command of the same name, or one of its aliases,
// is replaced, and the log says which owner replaced which. Another owner's comes back if this
// one is turned off.
func (m *Manager) Register(owner string, c *Command) {
	if c == nil {
		return
	}
	cp := *c
	cp.owner = owner
	m.edit(func(t *table) {
		for _, old := range t.all {
			if sharesName(old, &cp) {
				m.log.Info("command replaced", "command", old.name, "by", owner, "was", old.owner)
			}
		}
		t.all = slices.DeleteFunc(t.all, func(old *Command) bool { return old.owner == owner && sharesName(old, &cp) })
		t.all = append(t.all, &cp)
	})
	m.notify()
}

// Add defines and registers a Spec for owner.
func (m *Manager) Add(owner string, spec Spec) error {
	c, err := Define(spec)
	if err != nil {
		return err
	}
	m.Register(owner, c)
	return nil
}

// removeFrom takes a command and all its names out of a table.
func removeFrom(t *table, c *Command) {
	t.commands = slices.DeleteFunc(t.commands, func(x *Command) bool { return x == c })
	for k, v := range t.byName {
		if v == c {
			delete(t.byName, k)
		}
	}
}

// Remove takes away the command a name or alias belongs to, and any it replaced.
func (m *Manager) Remove(name string) error {
	c, ok := m.Command(name)
	if !ok {
		return ErrNotFound
	}
	m.edit(func(t *table) {
		t.all = slices.DeleteFunc(t.all, func(old *Command) bool { return old == c || sharesName(old, c) })
	})
	m.notify()
	return nil
}

// Command is the command a name or alias belongs to.
func (m *Manager) Command(name string) (*Command, bool) {
	c, ok := m.state.Load().byName[strings.ToLower(name)]
	return c, ok
}

// Commands are all registered commands, in the order registered.
func (m *Manager) Commands() []*Command { return slices.Clone(m.state.Load().commands) }

// Wrap adds middleware around every command for owner; the last added runs first.
func (m *Manager) Wrap(owner string, mw Middleware) {
	if mw == nil {
		return
	}
	m.edit(func(t *table) { t.wraps = append(t.wraps, ownedMiddleware{owner: owner, fn: mw}) })
}

// SetEnumOptions sets the options of an enum type for everyone, for enums whose type
// does not give its own (EnumOptions). Item and Block are filled by the engine. A dynamic
// enum's new options are sent to online players at once; any other's with the next list.
func (m *Manager) SetEnumOptions(enumType string, options []string) {
	m.edit(func(t *table) { t.options[enumType] = slices.Clone(options) })
	m.RefreshEnum(enumType)
}

// RefreshEnum sends the options of a dynamic enum to online players again, after what
// its Options method answers changed.
func (m *Manager) RefreshEnum(enumType string) {
	if fn := m.enum.Load(); fn != nil {
		(*fn)(enumType)
	}
}

// EnumOptions are an enum type's options for a source: its own Options if it has them,
// else those set with SetEnumOptions.
func (m *Manager) EnumOptions(enumType string, src Source) []string {
	t := m.state.Load()
	for _, c := range t.commands {
		for _, o := range c.overloads {
			for _, p := range o.params {
				if p.enum != nil && p.enum.Type() == enumType {
					return m.optionsOf(t, p.enum, src)
				}
			}
		}
	}
	return slices.Clone(t.options[enumType])
}

// optionsOf is an enum's options for a source.
func (m *Manager) optionsOf(t *table, e Enum, src Source) []string {
	if o, ok := e.(EnumOptions); ok {
		return o.Options(src)
	}
	return t.options[e.Type()]
}

// DynamicEnums are the dynamic enum types any command uses.
func (m *Manager) DynamicEnums() []string {
	var out []string
	for _, c := range m.state.Load().commands {
		for _, o := range c.overloads {
			for _, p := range o.params {
				if p.enum != nil && isDynamic(p.enum) && !slices.Contains(out, p.enum.Type()) {
					out = append(out, p.enum.Type())
				}
			}
		}
	}
	return out
}

// Execute runs a line a source typed, without or with the slash, and returns what the
// source is told. It never panics on a command's behalf: a panic in Run is recovered,
// logged with the command's owner, and reported to the source as BDS's unknown error.
func (m *Manager) Execute(src Source, line string) *Output {
	out := &Output{}
	line = strings.TrimPrefix(strings.TrimSpace(line), "/")
	name, _, _ := strings.Cut(line, " ")
	t := m.state.Load()
	c, ok := t.byName[strings.ToLower(name)]
	// As BDS, before anything else about the line is looked at, an unknown command too.
	if s, limited := src.(CheatSource); limited && !s.CheatsAllowed() && (!ok || c.cheat) {
		out.Fail(keyDisabled)
		return out
	}
	// As BDS, a line that reads wrong says so before the permission is looked at, but who it means is
	// looked for only after.
	refused := ok && src.Permission() < c.permission
	run, reads := m.read(t, src, line, refused, out)
	if !reads {
		return out
	}
	if refused {
		out.Fail(KeyPermission, name)
		return out
	}
	call := &Call{Command: c, Source: src, Line: line, Output: out}
	next := func() { m.safeRun(c, c.owner, func() { run(src, out) }, out) }
	for _, mw := range t.middleware {
		inner, mw := next, mw
		next = func() { m.safeRun(c, mw.owner, func() { mw.fn(call, inner) }, out) }
	}
	next()
	return out
}

// read finds how to run a line without its slash, or tells out what is wrong with it and gives false. With
// lazy, what the line names, such as a player, is not looked for.
func (m *Manager) read(t *table, src Source, line string, lazy bool, out *Output) (run func(Source, *Output), ok bool) {
	name, rest, _ := strings.Cut(line, " ")
	c, ok := t.byName[strings.ToLower(name)]
	if !ok || c.permission == Internal && src.Permission() != Internal {
		// BDS reads an unknown command as a line that is wrong from its start.
		tail := line[len(name):]
		out.Fail(KeySyntax, "", name, tail[:min(len(tail), syntaxContext)])
		return nil, false
	}
	run, err := c.match(&matcher{m: m, t: t, src: src, lazy: lazy}, name, rest)
	if err != nil {
		err.Report(out)
		return nil, false
	}
	return run, true
}

// Check is what Execute would say of a line that does not read, without running it: nothing for one that
// reads. What the line names is not looked for, nor is whether src may run it.
func (m *Manager) Check(src Source, line string) *Output {
	out := &Output{}
	m.read(m.state.Load(), src, strings.TrimPrefix(strings.TrimSpace(line), "/"), true, out)
	return out
}

// safeRun runs fn, owner's code, turning a panic into a logged error.
func (m *Manager) safeRun(c *Command, owner string, fn func(), out *Output) {
	defer func() {
		if r := recover(); r != nil {
			if fn := m.onPanic.Load(); fn != nil {
				(*fn)(owner, r)
			} else {
				m.log.Error("command panicked", "command", c.name, "owner", owner, "panic", r)
			}
			out.Fail(KeyException)
		}
	}()
	fn()
}

// BDS's message keys, from its en_US.lang.
const (
	// KeyPermission is a command the source may not run (param: its name).
	KeyPermission = messagekey.CommandsGenericErrorPermissions
	// KeySelector is a selector used by a source that may only name players.
	KeySelector = messagekey.CommandsGenericPermissionSelector
	// KeySyntax is a line that does not read as the command (params: what stands before the
	// wrong part, the part, what stands after it).
	KeySyntax = messagekey.CommandsGenericSyntax
	// keyDisabled is a cheat command run while the world's cheats are off.
	keyDisabled = messagekey.CommandsGenericDisabled
	// keyInvalidOperation is a /scoreboard players operation operator that is not one
	// (param: the word typed).
	keyInvalidOperation = messagekey.CommandsScoreboardPlayersOperationInvalidOperation
	// KeyDuplicateArg is a selector argument given twice that may be given once (param:
	// the argument).
	KeyDuplicateArg = messagekey.CommandsGenericDuplicateSelectorArgument
	// KeyException is a command that failed on its own mistake.
	KeyException = messagekey.CommandsGenericException
	// KeyNum is a number that is none or does not fit (param: the word typed).
	KeyNum = messagekey.CommandsGenericNumInvalid
	// KeyNoTarget is a selector nothing matches.
	KeyNoTarget = messagekey.CommandsGenericNoTargetMatch
	// KeyNoPlayer is a player's name nobody online has.
	KeyNoPlayer = messagekey.CommandsGenericPlayerNotFound

	// KeyInvalidMode is a selector's m that is no game mode (param: the word typed).
	KeyInvalidMode = messagekey.CommandsGamemodeFailInvalid
	// KeyRadiusNegative is a selector's r or rm below 0.
	KeyRadiusNegative = messagekey.CommandsGenericRadiusNegative
	// KeyRadiusError is a selector whose rm is above its r.
	KeyRadiusError = messagekey.CommandsGenericRadiusError
	// KeyRotationError is a selector's rx, rxm, ry or rym outside its range.
	KeyRotationError = messagekey.CommandsGenericRotationError
	// KeyLevelError is a selector whose lm is above its l.
	KeyLevelError = messagekey.CommandsGenericLevelError
	// KeyTooManyNames is a selector with a second name it must match.
	KeyTooManyNames = messagekey.CommandsGenericTooManyNames
	// KeyDuplicateType is a selector with a second type it must match.
	KeyDuplicateType = messagekey.CommandsGenericDuplicateType
	// KeyInvalidPlayerType is a type given to a selector that finds players only.
	KeyInvalidPlayerType = messagekey.CommandsGenericInvalidPlayerType
	// KeyItemMissing is a hasitem that names no item.
	KeyItemMissing = messagekey.CommandsHasitemFailNoItem
	// KeyItemNoLocation is a hasitem with a slot and no location.
	KeyItemNoLocation = messagekey.CommandsHasitemFailSlotNoLocation
	// KeyItemData is a hasitem whose data is not a whole number it takes.
	KeyItemData = messagekey.CommandsHasitemFailInvalidData
	// KeyItemQuantity is a hasitem whose quantity is not a range it takes.
	KeyItemQuantity = messagekey.CommandsHasitemFailInvalidQuantity
	// keyItemSlot is a hasitem whose slot is not a range it takes.
	keyItemSlot = messagekey.CommandsHasitemFailInvalidSlot
	// KeyInvalidPermission is a haspermission in another letter case than its own. BDS sends
	// it without the word it is about.
	KeyInvalidPermission = messagekey.CommandsInputpermissionSetInvalidfilter
	// TextCountZero is a selector with a count of 0. It has no key: BDS sends the words.
	TextCountZero = "Entity count cannot be 0"
)
