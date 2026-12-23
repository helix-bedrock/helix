package command

import (
	"slices"
	"strconv"
	"strings"

	"github.com/helix-bedrock/helix-data/commandword"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// listBuilder puts together one source's AvailableCommands.
type listBuilder struct {
	pk         *packet.AvailableCommands
	valueIndex map[string]uint32
	enumIndex  map[string]uint32
	softIndex  map[string]uint32
	// names are the names of the enums so far.
	names map[string]bool
	// chainWords indexes the words of chained subcommands.
	chainWords map[string]uint32
}

// ArgTypeCommandLine is the argument type BDS 1.26.70 sends for a whole command typed as an
// argument (/execute run). The protocol library's list of argument types ends three short of
// 1.26.70's, so its command type is not this one.
const ArgTypeCommandLine = 0x5a

// What the names of the lists made for one command end in.
const (
	// chainSuffix ends the name of the set of words a chained command goes on with.
	chainSuffix = "ChainedOption_0"
	// aliasSuffix ends the name of the list of a command's other names.
	aliasSuffix = "CommandAliases"
)

// levelsSuffix is what follows a Levels number.
const levelsSuffix = "l"

// chainWord is the index of a chained subcommand's word, added once.
func (b *listBuilder) chainWord(w string) uint32 {
	if i, ok := b.chainWords[w]; ok {
		return i
	}
	i := uint32(len(b.pk.ChainedSubcommandValues)) //nolint:gosec // few words
	b.pk.ChainedSubcommandValues = append(b.pk.ChainedSubcommandValues, w)
	b.chainWords[w] = i
	return i
}

// chainName is the name BDS gives a command's chained subcommand set: /execute's is
// ExecuteChainedOption_0.
func chainName(command string) string {
	if command == "" {
		return ""
	}
	return strings.ToUpper(command[:1]) + command[1:] + chainSuffix
}

// value is the index of an enum value, added once.
func (b *listBuilder) value(v string) uint32 {
	if i, ok := b.valueIndex[v]; ok {
		return i
	}
	i := uint32(len(b.pk.EnumValues)) //nolint:gosec // far fewer than 2^32
	b.pk.EnumValues = append(b.pk.EnumValues, v)
	b.valueIndex[v] = i
	return i
}

// enum is the index of an enum, added the first time its type is seen.
func (b *listBuilder) enum(enumType string, values []string) uint32 {
	key := enumType + "\x00" + strings.Join(values, "\x00")
	if i, ok := b.enumIndex[key]; ok {
		return i
	}
	e := protocol.CommandEnum{Type: b.freeName(enumType)}
	for _, v := range values {
		e.ValueIndices = append(e.ValueIndices, b.value(v))
	}
	i := uint32(len(b.pk.Enums)) //nolint:gosec // few enums
	b.pk.Enums = append(b.pk.Enums, e)
	b.enumIndex[key] = i
	return i
}

// freeName is the list name, or it with a number once another list has it: a command's word
// "set" and a plugin's list "set" are not the same, and a client keeps one list per name.
func (b *listBuilder) freeName(name string) string {
	free := name
	for n := 2; b.names[free]; n++ {
		free = name + strconv.Itoa(n)
	}
	b.names[free] = true
	return free
}

// soft is the index of a soft enum.
func (b *listBuilder) soft(enumType string, values []string) uint32 {
	if i, ok := b.softIndex[enumType]; ok {
		return i
	}
	b.names[enumType] = true
	i := uint32(len(b.pk.DynamicEnums)) //nolint:gosec // few enums
	b.pk.DynamicEnums = append(b.pk.DynamicEnums, protocol.DynamicEnum{Type: enumType, Values: values})
	b.softIndex[enumType] = i
	return i
}

// argTypes are the protocol's types for the plain kinds.
var argTypes = map[kind]uint32{
	kindInt: protocol.CommandArgTypeInt, kindFloat: protocol.CommandArgTypeFloat, kindString: protocol.CommandArgTypeString,
	kindText: protocol.CommandArgTypeMessageRoot, kindJSON: protocol.CommandArgTypeJSON, kindPosition: protocol.CommandArgTypePosition,
	kindBlockPosition: protocol.CommandArgTypeBlockPosition, kindTargets: protocol.CommandArgTypeTarget,
	kindRelativeFloat: protocol.CommandArgTypeRValue, kindCommandLine: ArgTypeCommandLine,
	kindScoreHolders: protocol.CommandArgTypeWildcardTarget, kindOperator: protocol.CommandArgTypeOperator,
	kindCompare: protocol.CommandArgTypeCompareOperator, kindWildcardInt: protocol.CommandArgTypeWildcardInt,
	kindBlockStates: protocol.CommandArgTypeBlockStates, kindRange: protocol.CommandArgTypeIntegerRange,
	kindTimeMarker: protocol.CommandArgTypeClockTimeMarker,
}

// param is the protocol's form of an argument; chain is the index of the command's chained
// subcommand set, for a Chain.
func (b *listBuilder) param(m *Manager, t *table, src Source, p param, chain uint32) protocol.CommandParameter {
	out := protocol.CommandParameter{Name: p.name, Optional: p.optional}
	switch p.kind {
	case kindChain:
		out.Type = protocol.CommandArgValid | protocol.CommandArgTypeChainedCommand | chain
		out.Options = protocol.ParamOptionAsChainedCommand
	case kindCommandLine:
		// BDS marks its command argument as one with a semantic constraint.
		out.Type = protocol.CommandArgValid | ArgTypeCommandLine
		out.Options = protocol.ParamOptionHasSemanticConstraint
	case kindBool:
		out.Type = protocol.CommandArgValid | protocol.CommandArgEnum | b.enum(EnumBoolean, []string{commandword.True, commandword.False})
	case kindLevels:
		i := slices.Index(b.pk.Suffixes, levelsSuffix)
		if i < 0 {
			i = len(b.pk.Suffixes)
			b.pk.Suffixes = append(b.pk.Suffixes, levelsSuffix)
		}
		out.Type = protocol.CommandArgSuffixed | uint32(i) //nolint:gosec // one suffix
	case kindLiteral:
		out.Type = protocol.CommandArgValid | protocol.CommandArgEnum | b.enum(p.list, []string{p.literal})
	case kindEnum:
		values := m.optionsOf(t, p.enum, src)
		if isDynamic(p.enum) {
			out.Type = protocol.CommandArgValid | protocol.CommandArgSoftEnum | b.soft(p.enum.Type(), values)
		} else {
			out.Type = protocol.CommandArgValid | protocol.CommandArgEnum | b.enum(p.enum.Type(), values)
		}
	default:
		out.Type = protocol.CommandArgValid | argTypes[p.kind]
	}
	return out
}

// Visible reports whether a source may see and run a command.
func Visible(c *Command, src Source) bool {
	return !c.hidden && c.permission != Internal && src.Permission() >= c.permission
}

// flagNotCheat marks a command players may run with cheats off, for the client's command list.
const flagNotCheat = 128

// Packet is the command list a source is sent: only the commands it may run, with the
// enum options it would be offered.
func (m *Manager) Packet(src Source) *packet.AvailableCommands {
	t := m.state.Load()
	b := &listBuilder{pk: &packet.AvailableCommands{}, valueIndex: map[string]uint32{}, enumIndex: map[string]uint32{}, softIndex: map[string]uint32{}, names: map[string]bool{}, chainWords: map[string]uint32{}}
	for _, c := range t.commands {
		if !Visible(c, src) {
			continue
		}
		pc := protocol.Command{Name: c.name, Description: c.description, PermissionLevel: byte(c.permission), AliasesOffset: ^uint32(0)}
		if !c.cheat {
			pc.Flags |= flagNotCheat
		}
		if len(c.aliases) > 0 {
			// BDS's alias enum, as registerAlias names it; it holds the aliases.
			pc.AliasesOffset = b.enum(c.name+aliasSuffix, c.aliases)
		}
		chained := c.chained()
		chain := uint32(len(b.pk.ChainedSubcommands)) //nolint:gosec // few chained commands
		set := protocol.ChainedSubcommand{Name: chainName(c.name)}
		for _, o := range c.overloads {
			po := protocol.CommandOverload{Chaining: chained}
			for _, p := range o.params {
				po.Parameters = append(po.Parameters, b.param(m, t, src, p, chain))
			}
			if chained && len(o.params) > 0 {
				b.addChainWords(&set, m, t, src, o.params[0], po.Parameters[0])
			}
			pc.Overloads = append(pc.Overloads, po)
		}
		if chained {
			pc.ChainedSubcommandOffsets = []uint32{chain}
			b.pk.ChainedSubcommands = append(b.pk.ChainedSubcommands, set)
		}
		b.pk.Commands = append(b.pk.Commands, pc)
	}
	return b.pk
}

// addChainWords adds the words a chained command's overload starts with to its subcommand
// set, each pointing at the enum it is sent as, in the order the overloads first use them.
func (b *listBuilder) addChainWords(set *protocol.ChainedSubcommand, m *Manager, t *table, src Source, first param, sent protocol.CommandParameter) {
	if sent.Type&protocol.CommandArgEnum == 0 {
		return
	}
	words := []string{first.literal}
	if first.kind == kindEnum {
		words = m.optionsOf(t, first.enum, src)
	}
	for _, w := range words {
		i := b.chainWord(w)
		if !slices.ContainsFunc(set.Values, func(v protocol.ChainedSubcommandValue) bool { return v.Index == i }) {
			set.Values = append(set.Values, protocol.ChainedSubcommandValue{Index: i, Value: sent.Type & 0xffff})
		}
	}
}

// SoftEnumUpdate is the packet that gives a source a dynamic enum's options now.
func (m *Manager) SoftEnumUpdate(enumType string, src Source) *packet.UpdateSoftEnum {
	return &packet.UpdateSoftEnum{EnumType: enumType, Options: m.EnumOptions(enumType, src), ActionType: packet.SoftEnumActionSet}
}
