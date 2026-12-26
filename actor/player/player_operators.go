package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/server/allowlist"
	"github.com/helix-bedrock/helix/server/ops"
	"github.com/helix-bedrock/helix/server/pack"
	"github.com/helix-bedrock/helix/world"
)

// Operators is the server's operator list (permissions.json), nil when the Host was made
// without one. Runs: anywhere.
func (h *Host) Operators() *ops.List { return h.operators }

// Allowlist is the server's allowlist, nil when the Host was made without one. Runs: anywhere.
func (h *Host) Allowlist() *allowlist.List { return h.allowlist }

// joinsFull reports whether the allowlist lets p in even when the server is full. Runs: anywhere.
func (h *Host) joinsFull(p *Player) bool {
	if h.allowlist == nil {
		return false
	}
	_, pastLimit := h.allowlist.Admits(p)
	return pastLimit
}

// ReloadPacketLimits reads the file of the packet limits again; on an error the last good ones
// stay. Runs: anywhere.
func (h *Host) ReloadPacketLimits() error {
	if h.reloadPacketLimits == nil {
		return nil
	}
	return h.reloadPacketLimits()
}

// Packs are the behaviour packs the world runs with, the topmost first. Runs: anywhere.
func (h *Host) Packs() pack.Stack { return h.packs }

// Authenticated says Xbox Live vouched for the player's name and XUID at login. With online
// mode off it is false, and the name and XUID are only what the client claimed. Runs: anywhere.
func (p *Player) Authenticated() bool { return p.conn != nil && p.conn.Authenticated() }

// listPermission is the permission level the operator list gives p, whose level is now
// current, and whether it changes it. A listed player gets its entry's level; a name entry is
// bound to p on the way (ops.List.Bind). See listedLevel for the rest.
func (p *Player) listPermission(join bool) (uint8, bool) {
	list := p.s.operators
	if list == nil {
		return p.abilities.Permission, false
	}
	lv, listed := list.Bind(p)
	level := p.abilities.listedLevel(uint8(lv), listed, join, list.Trusted(), p.s.DefaultPermission())
	return level, level != p.abilities.Permission
}

// listedLevel is the permission level of a player with the abilities a when the operator list
// has level for it (listed), or nothing. A custom entry lets a player that is custom in its
// saved data stay so, as BDS's does. An operator or custom player the list does not name
// gets def, the level of new players: always when joining (join), since a saved or claimed level is not trusted.
// On a change of the list that goes only for those who may run the operators' commands, and
// only while the list is trusted, so what the console or a plugin gave with online mode off
// stays until the player leaves.
func (a *Abilities) listedLevel(level uint8, listed, join, trusted bool, def uint8) uint8 {
	switch {
	case listed && level != PermissionCustom:
		return level
	case listed && a.Permission != PermissionOperator:
		return a.Permission
	case listed:
		return PermissionMember
	case join && (a.Permission == PermissionOperator || a.Permission == PermissionCustom),
		!join && trusted && a.permissionSet().Has(AbilityOperatorCommands):
		return def
	}
	return a.Permission
}

// joinPermission settles a joining player's permission level from the operator list, after
// its saved data was read; one without saved data starts at the level of new players. An operator
// made so is written to the operator list, as BDS does, so it stays one when that level changes. It keeps its command level no higher than that level gives, so a
// saved command level never outranks the list. Runs: the player's goroutine, before it is
// in the world.
func (p *Player) joinPermission() {
	if p.saved == nil {
		p.abilities.SetPermission(p.s.DefaultPermission())
	}
	lv, _ := p.listPermission(true)
	p.abilities.settle(lv)
	if list := p.s.operators; list != nil && lv == PermissionOperator && !list.IsOperator(p) {
		p.keepPermission()
	}
}

// settle gives a joining player's abilities the level lv. They are set again even when it has
// that level already, so saved abilities never outrank it; only a custom player's stay.
func (a *Abilities) settle(lv uint8) {
	if lv != PermissionCustom {
		a.SetPermission(lv)
		return
	}
	a.CommandPermission = min(a.CommandPermission, a.levelCap())
}

// levelCap is the highest command level a joining custom player gets from its abilities.
func (a *Abilities) levelCap() uint8 {
	if a.permissionSet().Has(AbilityOperatorCommands) {
		return CommandPermissionGameDirectors
	}
	return CommandPermissionAny
}

// refreshPermission gives an online player the level the operator list gives it now, after
// the list changed. Runs: the player's region (Player.Run).
func (p *Player) refreshPermission() {
	if lv, change := p.listPermission(false); change {
		p.applyPermission(permissionRequest{level: lv, last: true})
	}
}

// operatorsChanged gives every online player its level from the changed operator list, on
// its own region. Runs: anywhere (the operator list's OnChange).
func (h *Host) operatorsChanged() {
	for _, p := range h.Online() {
		if !p.Run((*Player).refreshPermission) {
			h.log.Warn("Cannot update a player's permission level: its queue is full", "name", p.name)
		}
	}
}

// PermissionEvent fires after a player's permission level changed while it is online: by
// SetPermission, /op, /deop, the permission screen or a change of the operator list. It cannot
// be cancelled (PermissionChangeEvent can). Runs: the player's region.
type PermissionEvent struct {
	Player *Player
	// Old and New are the levels before and after: PermissionVisitor, PermissionMember,
	// PermissionOperator or PermissionCustom.
	Old, New uint8
}

// OnPermission listens to players' permission levels changing.
func OnPermission(s *Setup, fn func(e *PermissionEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.permissionEv, fn, p, opts...)
}

// ConsoleSource is the server console running a command: the server's owner, at the
// Owner command level, with no place in the world (selectors look from 0, 0, 0).
type ConsoleSource struct {
	h *Host
	// waits is set when commands may wait for a region (Host.RunConsoleAndWait).
	waits bool
	// held are the dimensions the running command keeps still, by dimension; nil values are
	// those that were closing. Nil while it holds none.
	held map[*world.Dimension]*world.Held
}

// Console is the console's command source. Runs: anywhere.
func (h *Host) Console() *ConsoleSource { return &ConsoleSource{h: h} }

// RunConsole runs a line typed on the server console, with or without the slash, as the
// server's owner, and returns what the console is told. Runs: anywhere; commands that change
// a player do it on the player's region, and commands that work on blocks do it at the next tick
// of the region that holds them, without an answer here (RunConsoleAndWait has it).
func (h *Host) RunConsole(line string) *command.Output {
	return h.commands.Execute(h.Console(), line)
}

// Name is the console's name in messages, as BDS names it.
func (c *ConsoleSource) Name() string { return "Server" }

// Permission is the console's command level: the owner's.
func (c *ConsoleSource) Permission() command.Permission { return command.Owner }

// Position is the console's place: the world's origin.
func (c *ConsoleSource) Position() mgl32.Vec3 { return mgl32.Vec3{} }

// Rotation is where the console looks: nowhere in particular.
func (c *ConsoleSource) Rotation() (yaw, pitch float32) { return 0, 0 }

// Targets resolves a selector over every player online and, for a console that waits
// (Host.RunConsoleAndWait), every entity.
func (c *ConsoleSource) Targets(sel command.Selector) []command.Target {
	return c.h.selectFrom(nil, sourceSight(c, sel), c.h.overworld, mgl32.Vec3{}, sel)
}

// SourceHost is the Host behind a command's source: a player's, the console's, a command
// block's, or that of the source an /execute context came from.
func SourceHost(src command.Source) (*Host, bool) {
	switch s := src.(type) {
	case *CommandSource:
		if s.p != nil {
			return s.p.s, true
		}
	case *ConsoleSource:
		if s.h != nil {
			return s.h, true
		}
	case *CommandBlockSource:
		if s.h != nil {
			return s.h, true
		}
	case *npcSource:
		return s.h, true
	case *ContextSource:
		return SourceHost(s.origin)
	}
	return nil, false
}
