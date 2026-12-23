// Package manager runs a server's plugins: checks who they are, orders them by what they
// depend on, turns them on and off, counts what they cost and turns off one that panics too
// often. It knows a plugin only as Code, so it needs neither the server nor the players.
//
// API: internal; plugins use it through helix.Server.Plugins.
package manager

import (
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/helix-bedrock/helix/server/plugin"
)

// Info says who a plugin is.
type Info struct {
	// Name is the plugin's name, unique on the server: one word of letters, digits, _, - and .,
	// as it is typed in commands. Required.
	Name string
	// Description says in a sentence what the plugin does. Required.
	Description string
	// Version is shown in the log and the plugin list.
	Version string
	// Dependencies are the names of plugins this one needs. They are set up and enabled
	// first; without one of them the server does not start, and says which is missing.
	Dependencies []string
}

// Code is what the Manager needs of a plugin: helix.AnyPlugin has more.
type Code interface {
	// Info says who the plugin is.
	Info() Info
	// Enable runs each time the plugin was turned on; an error leaves it off.
	Enable() error
	// Disable runs each time the plugin is about to be turned off.
	Disable()
}

// check says what is wrong with a plugin's Info.
func (i Info) check() error {
	switch {
	case i.Name == "":
		return errors.New("no Name")
	case strings.EqualFold(i.Name, plugin.OwnerVanilla) || strings.EqualFold(i.Name, plugin.OwnerServer):
		return errors.New("the name is the engine's own")
	case strings.ContainsFunc(i.Name, notInName):
		return errors.New("the name has characters other than letters, digits, dots, - and _")
	case i.Description == "":
		return errors.New("no Description")
	}
	return nil
}

// notInName reports a character a plugin's name may not have.
func notInName(r rune) bool {
	return !strings.ContainsRune("_-.", r) && (r > unicode.MaxASCII || !unicode.IsLetter(r) && !unicode.IsDigit(r))
}

// order checks the plugins (each also with check) and puts each after those it depends on, otherwise in the
// order given, Helix's own (own) first. The error names everything that is wrong.
func order(in, own []Code, check func(Code) error) ([]*entry, error) {
	entries := make([]*entry, 0, len(own)+len(in))
	byName := make(map[string]*entry, len(own)+len(in))
	var errs []error
	for i, pl := range in {
		e, err := newEntry(pl, check)
		if err != nil {
			errs = append(errs, fmt.Errorf("helix: plugin %d: %w", i, err))
			continue
		}
		key := strings.ToLower(e.info.Name)
		if _, ok := byName[key]; ok {
			errs = append(errs, fmt.Errorf("helix: two plugins are named %q", e.info.Name))
			continue
		}
		byName[key] = e
		entries = append(entries, e)
	}
	// Helix's own plugins come first, unless one of the server's has the same name and takes
	// its place.
	var first []*entry
	for _, pl := range own {
		e, err := newEntry(pl, check)
		if err != nil {
			errs = append(errs, fmt.Errorf("helix: own plugin: %w", err))
			continue
		}
		key := strings.ToLower(e.info.Name)
		if _, taken := byName[key]; taken {
			continue
		}
		byName[key] = e
		first = append(first, e)
	}
	entries = append(first, entries...)
	o := pluginOrder{byName: byName, state: map[*entry]visit{}}
	for _, e := range entries {
		o.visit(e)
	}
	if err := errors.Join(append(errs, o.errs...)...); err != nil {
		return nil, err
	}
	return o.out, nil
}

// newEntry reads a plugin's Info. A nil pointer's Info may panic.
func newEntry(pl Code, check func(Code) error) (e *entry, err error) {
	if pl == nil {
		return nil, errors.New("is nil")
	}
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("%T: Info panicked: %v", pl, v)
		}
	}()
	info := pl.Info()
	if err := info.check(); err != nil {
		return nil, fmt.Errorf("%T %q: %w", pl, info.Name, err)
	}
	if err := check(pl); err != nil {
		return nil, fmt.Errorf("%T: %w", pl, err)
	}
	return &entry{code: pl, info: info}, nil
}

// visit is how far pluginOrder is with a plugin.
type visit uint8

const (
	unseen visit = iota
	visiting
	ordered
)

// pluginOrder puts plugins after their dependencies.
type pluginOrder struct {
	byName map[string]*entry
	state  map[*entry]visit
	out    []*entry
	errs   []error
}

func (o *pluginOrder) visit(e *entry) {
	switch o.state[e] {
	case visiting:
		o.errs = append(o.errs, fmt.Errorf("helix: plugin %q depends on itself through its dependencies", e.info.Name))
		return
	case ordered:
		return
	}
	o.state[e] = visiting
	for _, name := range e.info.Dependencies {
		dep, ok := o.byName[strings.ToLower(name)]
		if !ok {
			o.errs = append(o.errs, fmt.Errorf("helix: plugin %q needs plugin %q, which is not there", e.info.Name, name))
			continue
		}
		e.needs = append(e.needs, dep)
		dep.neededBy = append(dep.neededBy, e)
		o.visit(dep)
	}
	o.state[e] = ordered
	o.out = append(o.out, e)
}
