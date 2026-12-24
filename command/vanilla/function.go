package vanilla

import (
	"strconv"
	"strings"

	"github.com/helix-bedrock/helix-data/commandenum"
	"github.com/helix-bedrock/helix-data/commandname"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/game/function"
)

// functionSpec is /function, which runs a function of the world's behaviour packs.
var functionSpec = command.Spec{
	Name: commandname.Function, Permission: command.GameDirectors,
	Overloads: []command.Runnable{functionOverload{}},
}

// functionPath is the name of a function: its file's path in a pack, which may have / in it.
type functionPath string

// Type is the list's name in BDS.
func (functionPath) Type() string { return commandenum.FunctionName }

// Dynamic has the list sent as one that may change, as BDS sends it.
func (functionPath) Dynamic() {}

// Path lets the name have / in it.
func (functionPath) Path() {}

// Options are the names of the world's functions.
func (functionPath) Options(src command.Source) []string {
	h, ok := player.SourceHost(src)
	if !ok {
		return nil
	}
	return h.Functions().Names()
}

// find is the function named, or false after answering why there is none.
func (n functionPath) find(src command.Source, out *command.Output) (*player.Host, *function.Function, bool) {
	h, ok := player.SourceHost(src)
	if !ok {
		out.Fail(messagekey.CommandsFunctionFunctionNameNotFound, string(n))
		return nil, nil, false
	}
	if strings.Contains(string(n), wordSpace) {
		out.Fail(messagekey.CommandsFunctionInvalidCharacters, string(n), wordSpace)
		return nil, nil, false
	}
	f, ok := h.Functions().Find(string(n))
	if !ok {
		out.Fail(messagekey.CommandsFunctionFunctionNameNotFound, string(n))
	}
	return h, f, ok
}

// functionOverload is /function <name>.
type functionOverload struct {
	Name functionPath `cmd:"name"`
}

// Run runs the function; one that ran nothing answers nothing.
func (c functionOverload) Run(src command.Source, out *command.Output) {
	h, f, ok := c.Name.find(src, out)
	if !ok {
		return
	}
	if n := h.RunFunction(src, f); n > 0 {
		out.Success(messagekey.CommandsFunctionSuccess, strconv.FormatInt(n, 10))
	}
}
