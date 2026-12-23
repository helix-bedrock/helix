// Package inside lets the tests under test/ look at private state that must not become public.
//
// A package with such state has a function or method Inside that takes a Key and returns
// pointers into that state. Only code of the helix module can import this package, so only
// it can make a valid Key: a plugin that gets hold of a zero Key is given nothing. The
// engine itself never calls Inside.
//
// API: internal (a door for the engine's own tests).
package inside

// Key opens the Inside functions. The zero value opens nothing.
type Key struct{ valid bool }

// Open returns a Key that opens the Inside functions.
func Open() Key { return Key{valid: true} }

// Valid reports whether the Key came from Open. Every Inside function asks it first.
func (k Key) Valid() bool { return k.valid }
