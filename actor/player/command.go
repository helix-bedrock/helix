package player

import (
	"cmp"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/commandword"
	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/identifier"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/game/gamerule"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/game/scoreboard"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// Commands is the server's command manager, for registering commands at boot. Vanilla
// and plugins share it; RegisterCommand records who registered what.
func Commands(s *Setup) *command.Manager { return s.h.commands }

// RegisterCommand defines and registers a command for the Setup's owner.
func RegisterCommand(s *Setup, spec command.Spec) error { return s.h.commands.Add(s.owner, spec) }

// WrapCommands runs mw around every command, for the Setup's owner.
func WrapCommands(s *Setup, mw command.Middleware) { s.h.commands.Wrap(s.owner, mw) }

// Commands is the server's command manager. Commands may be added, replaced and removed
// while running; online players get the new list at once. Runs: anywhere.
func (h *Host) Commands() *command.Manager { return h.commands }

// CommandSource is a player running a command. Commands get the player back with
// SourcePlayer.
type CommandSource struct{ p *Player }

// SourcePlayer is the player behind a command's source, if a player runs it: for an
// /execute context, the player it runs as.
func SourcePlayer(src command.Source) (*Player, bool) {
	switch s := src.(type) {
	case *CommandSource:
		if s.p != nil {
			return s.p, true
		}
	case *ContextSource:
		p, ok := s.executor.(*Player)
		return p, ok && p != nil
	}
	return nil, false
}

// SourceReader is the player who is told what a command answers later, once it ran on another
// region: SourcePlayer, but nobody for a line of a function, which gives no answers of its own.
func SourceReader(src command.Source) (*Player, bool) {
	if c, ok := src.(*ContextSource); ok && c.run != nil {
		return nil, false
	}
	return SourcePlayer(src)
}

// Name is the player's name.
func (s *CommandSource) Name() string { return s.p.name }

// Permission is the player's command permission level.
func (s *CommandSource) Permission() command.Permission {
	return command.Permission(s.p.abilities.CommandPermission)
}

// CheatsAllowed is whether the world's cheats are on, without which BDS refuses a player most
// commands.
func (s *CommandSource) CheatsAllowed() bool { return s.p.s.Cheats() }

// CommandPermission is the player's command level, the one commands check:
// command.GameDirectors for an operator, command.Any below. Runs: the player's region.
func (p *Player) CommandPermission() command.Permission {
	return command.Permission(p.abilities.CommandPermission)
}

// Position is the player's feet.
func (s *CommandSource) Position() mgl32.Vec3 { return s.p.State().Position }

// Rotation is where the player looks.
func (s *CommandSource) Rotation() (yaw, pitch float32) {
	r := s.p.State().Rotation
	return r.Yaw, r.Pitch
}

// Targets resolves a selector over every player online, in any region.
func (s *CommandSource) Targets(sel command.Selector) []command.Target {
	return s.p.s.selectPlayers(s.p, SourceDimension(s), s.Position(), sel)
}

// commandGameModes are the game mode names and letters a selector's m takes.
var commandGameModes = map[string]int32{
	"0": GameModeSurvival, commandword.S: GameModeSurvival, commandword.Survival: GameModeSurvival,
	"1": GameModeCreative, commandword.C: GameModeCreative, commandword.Creative: GameModeCreative,
	"2": GameModeAdventure, commandword.A: GameModeAdventure, commandword.Adventure: GameModeAdventure,
	"5": GameModeDefault, commandword.D: GameModeDefault, commandword.Default: GameModeDefault,
	"6": GameModeSpectator, commandword.Spectator: GameModeSpectator,
}

// selectPlayers resolves a selector to players: a name, @s and @initiator (the runner),
// @a (everyone), @e (everyone and every entity), @p (nearest) and @r (random),
// that pass every argument; c counts last, once they are sorted. Players are read through
// State, so every region's are seen. self may be nil (the console). dim is the dimension
// the command runs in and from where.
func (h *Host) selectPlayers(self *Player, dim *world.Dimension, from mgl32.Vec3, sel command.Selector) []command.Target {
	in := selectorSight{others: true}
	if self != nil {
		if r := self.entity.Region(); r != nil {
			in.regions = []*world.Region{r}
		}
	}
	return h.selectFrom(self, in, dim, from, sel)
}

// selectFrom resolves a selector as selectPlayers does, with @e seeing the entities
// in sees. An argument that is not read here matches nobody.
func (h *Host) selectFrom(self *Player, in selectorSight, dim *world.Dimension, from mgl32.Vec3, sel command.Selector) []command.Target {
	if sel.Kind == "" {
		o, ok := h.FindName(sel.Name)
		if !ok && sel.AnyWorld {
			o, ok = h.server.FindName(sel.Name)
		}
		if !ok {
			return nil
		}
		return []command.Target{o}
	}
	filter := newSelectorFilter(sel, dim, from)
	if len(sel.Items) > 0 {
		for _, r := range in.regions {
			h.publishItemsOf(r)
		}
	}
	list := h.selectorCandidates(self, sel)
	list = slices.DeleteFunc(list, func(f selected) bool {
		return !filter.matchesPlayer(f.p) || !h.matchesScores(scoreboard.PlayerKey(f.p.uniqueID), sel)
	})
	for i := range list {
		list[i].dist = list[i].p.State().Position.Sub(filter.at).Len()
		list[i].t = list[i].p
	}
	if sel.Kind == command.SelectEntities {
		for _, r := range in.regions {
			list = h.appendSelectedEntities(list, r, &filter)
		}
		list = h.appendSeenEntities(list, in, &filter)
	}
	list = orderSelected(list, sel, h.Rand())
	out := make([]command.Target, len(list))
	for i, f := range list {
		out[i] = f.t
	}
	return out
}

// selected is what a selector picked, with its distance from the selector's origin; p is
// set for players.
type selected struct {
	p    *Player
	t    command.Target
	dist float32
}

// appendSelectedEntities adds the entities other than players of region r that pass the
// selector's arguments. As with BDS, one that died or was taken out is not found. Runs: r.
func (h *Host) appendSelectedEntities(list []selected, r *world.Region, f *selectorFilter) []selected {
	for _, e := range r.AppendEntities(nil) {
		if _, isPlayer := e.Owner().(*Player); isPlayer || e.Removed() {
			continue
		}
		if l, ok := e.Owner().(Living); ok && l.Dead() {
			continue
		}
		t := EntityTarget{e: e}
		t.ensureReady()
		if h.matchesEntity(t, f) {
			list = append(list, selected{t: t, dist: e.Position().Sub(f.at).Len()})
		}
	}
	return list
}

// matchesScores checks a target's scores against the selector's scores arguments,
// {objective=range,...}: every range must hold a score the target has, as with BDS. A
// value not written that way matches nothing.
func (h *Host) matchesScores(k scoreboard.Key, sel command.Selector) bool {
	for _, a := range sel.Args {
		if a.Key != command.SelectorScores {
			continue
		}
		filters, ok := scoreboard.ParseFilters(a.Value, command.SplitArgs)
		if !ok || !h.board.Matches(k, filters) {
			return false
		}
	}
	return true
}

// matchesEntity checks an entity against a selector's arguments; any player-only one (m, l,
// lm) leaves it out. Runs: the entity's region, or anywhere for one of another region.
func (h *Host) matchesEntity(t EntityTarget, f *selectorFilter) bool {
	if t.seen == nil && t.e.Region() == nil || f.elsewhere(t.Dimension()) || f.turned && !f.facing(t.Rotation()) {
		return false
	}
	if f.boxed {
		if lo, hi := t.body(h); !f.inside(lo, hi) {
			return false
		}
	}
	dist := t.position().Sub(f.at).Len()
	for _, a := range f.sel.Args {
		var ok bool
		switch a.Key {
		case command.SelectorName:
			ok = strings.EqualFold(t.Name(), a.Value)
		case command.SelectorType:
			// A mob goes by the name commands know too: type=villager finds the villagers of today.
			typ, want := t.entityType(), identifier.Full(a.Value)
			ok = typ == want || typ == presentMob(want)
		case command.SelectorTag:
			ok = matchesTag(t.Tags(), a.Value)
		case command.SelectorFamily:
			ok = inFamily(t.families(h), a.Value)
		case command.SelectorMode, command.SelectorLevelMax, command.SelectorLevelMin:
			return false
		case command.SelectorRadiusMax, command.SelectorRadiusMin:
			v, err := strconv.ParseFloat(a.Value, 32)
			if err != nil {
				return false
			}
			ok = dist <= float32(v)
			if a.Key == command.SelectorRadiusMin {
				ok = dist >= float32(v)
			}
		case command.SelectorCount, command.SelectorX, command.SelectorY, command.SelectorZ, command.SelectorDX, command.SelectorDY, command.SelectorDZ, command.SelectorPitchMax, command.SelectorPitchMin, command.SelectorYawMax, command.SelectorYawMin, command.SelectorScores:
			// Read before (newSelectorFilter), after (orderSelected) or by matchesScores.
			continue
		case command.SelectorHasItem:
			ok = len(f.sel.Items) > 0 && t.holds(f.sel.Items)
		case command.SelectorHasProperty:
			ok = len(f.sel.Properties) > 0 && t.hasProperties(f.sel.Properties)
		default:
			return false
		}
		if ok == a.Negated {
			return false
		}
	}
	return h.matchesScores(scoreboard.EntityKey(t.UniqueID()), f.sel)
}

// matchesTag checks an entity's tags against a selector's tag argument: an empty one asks for an
// entity with no tags.
func matchesTag(tags []string, tag string) bool {
	if tag == "" {
		return len(tags) == 0
	}
	return slices.Contains(tags, tag)
}

// selectorAxes are the selector arguments that move its origin, with their axis.
var selectorAxes = [...]struct {
	key string
	i   int
}{{command.SelectorX, 0}, {command.SelectorY, 1}, {command.SelectorZ, 2}}

// selectorOrigin is where the selector measures from: from, with its x, y and z arguments
// set or, after ~, added.
func selectorOrigin(from mgl32.Vec3, sel command.Selector) mgl32.Vec3 {
	at := from
	for _, axis := range selectorAxes {
		a, ok := sel.Arg(axis.key)
		if !ok {
			continue
		}
		v, err := strconv.ParseFloat(strings.TrimPrefix(a.Value, "~"), 32)
		if err != nil {
			continue
		}
		if strings.HasPrefix(a.Value, "~") {
			at[axis.i] += float32(v)
		} else {
			at[axis.i] = float32(v)
		}
	}
	return at
}

// selectorCandidates is who the selector chooses from: the runner for @s and
// @initiator, else everyone online.
func (h *Host) selectorCandidates(self *Player, sel command.Selector) []selected {
	if sel.Kind == command.SelectSelf || sel.Kind == command.SelectInitiator {
		if self == nil {
			return nil
		}
		return []selected{{p: self}}
	}
	online := h.Online()
	list := make([]selected, 0, len(online))
	for _, o := range online {
		list = append(list, selected{p: o})
	}
	return list
}

// orderSelected orders the players picked and keeps as many as the c argument asks:
// nearest first (@r shuffled instead), the farthest first for a negative c, one for @p
// and @r without c.
func orderSelected(list []selected, sel command.Selector, rnd *rand.Rand) []selected {
	count := 0
	if a, ok := sel.Arg(command.SelectorCount); ok {
		count, _ = strconv.Atoi(a.Value)
	}
	if (sel.Kind == command.SelectNearest || sel.Kind == command.SelectRandom) && count == 0 {
		count = 1
	}
	if sel.Kind == command.SelectRandom {
		rnd.Shuffle(len(list), func(i, j int) { list[i], list[j] = list[j], list[i] })
	} else {
		slices.SortStableFunc(list, func(a, b selected) int { return cmp.Compare(a.dist, b.dist) })
	}
	if count < 0 {
		slices.Reverse(list)
		count = -count
	}
	if count > 0 && count < len(list) {
		list = list[:count]
	}
	return list
}

// matchesPlayer checks a player against a selector's arguments. Runs: anywhere.
func (f *selectorFilter) matchesPlayer(p *Player) bool {
	st := p.State()
	if st.Region != nil && f.elsewhere(st.Region.Dimension()) || f.turned && !f.facing(st.Rotation) {
		return false
	}
	if f.boxed {
		if lo, hi := st.playerBody(); !f.inside(lo, hi) {
			return false
		}
	}
	dist := st.Position.Sub(f.at).Len()
	for _, a := range f.sel.Args {
		var ok bool
		switch a.Key {
		case command.SelectorName:
			ok = strings.EqualFold(p.name, a.Value)
		case command.SelectorType:
			ok = identifier.Full(a.Value) == entityname.Player
		case command.SelectorTag:
			ok = p.entity != nil && matchesTag(p.entity.Tags(), a.Value)
		case command.SelectorFamily:
			ok = inFamily(p.s.actorShapes[registry.Player].families, a.Value)
		case command.SelectorMode:
			mode, known := commandGameModes[strings.ToLower(a.Value)]
			ok = known && mode == st.GameMode
		case command.SelectorRadiusMax, command.SelectorRadiusMin, command.SelectorLevelMax, command.SelectorLevelMin:
			v, err := strconv.ParseFloat(a.Value, 32)
			if err != nil {
				return false
			}
			switch a.Key {
			case command.SelectorRadiusMax:
				ok = dist <= float32(v)
			case command.SelectorRadiusMin:
				ok = dist >= float32(v)
			case command.SelectorLevelMax:
				ok = float64(st.Level) <= v
			case command.SelectorLevelMin:
				ok = float64(st.Level) >= v
			}
		case command.SelectorCount, command.SelectorX, command.SelectorY, command.SelectorZ, command.SelectorDX, command.SelectorDY, command.SelectorDZ, command.SelectorPitchMax, command.SelectorPitchMin, command.SelectorYawMax, command.SelectorYawMin, command.SelectorScores:
			// Read before (newSelectorFilter), after (orderSelected) or by matchesScores.
			continue
		case command.SelectorHasItem:
			ok = len(f.sel.Items) > 0 && p.seenItems.holds(f.sel.Items)
		case command.SelectorHasProperty:
			// Players have no properties.
			ok = len(f.sel.Properties) > 0 && matchesProperties(nil, nil, f.sel.Properties)
		case command.SelectorHasPermission:
			ok = len(f.sel.Permissions) > 0 && p.InputLocks().allowed(f.sel.Permissions)
		default:
			return false
		}
		if ok == a.Negated {
			return false
		}
	}
	return true
}

// setRecipeOptions gives /recipe the recipes that can be unlocked now.
func (h *Host) setRecipeOptions() {
	h.commands.SetEnumOptions(command.EnumUnlockableRecipe, append([]string{"*"}, h.Recipes().Unlocks().IDs()...))
}

// setUpCommands fills the lists of names the commands take, which are the same in every world, and
// has the players of every world told when commands change.
func (h *Host) setUpCommands() {
	m := h.commands
	lists, err := data.CommandNameLists()
	if err != nil {
		h.log.Error("no lists of names for the commands", "err", err)
	}
	h.setCommandNames(command.EnumItem, h.commandItemList(), lists)
	var blocks []string
	seen := map[string]bool{}
	for id := range uint32(h.reg.Blocks.Count()) { //nolint:gosec // block counts are small
		if name := h.reg.Blocks.Name(id); !seen[name] {
			seen[name] = true
			blocks = appendCommandNames(blocks, name)
		}
	}
	h.setCommandNames(command.EnumBlock, blocks, lists)
	// BDS's EntityType list has the short name first, its Biome list only full names.
	var entities []string
	for _, e := range h.reg.EntityTypes.All() {
		names := []string{e.Name}
		if short, ok := strings.CutPrefix(e.Name, identifier.Prefix); ok {
			names = []string{short, e.Name}
		}
		entities = append(entities, names...)
	}
	h.setCommandNames(command.EnumEntityType, entities, lists)
	m.SetEnumOptions(command.EnumSelectorType, entities)
	allBiomes := h.reg.Biomes.All()
	biomes := make([]string, 0, len(allBiomes))
	for _, b := range allBiomes {
		biomes = append(biomes, b.Name)
	}
	h.setCommandNames(command.EnumBiome, biomes, lists)
	h.setRuleLimits()
	h.setRecipeOptions()
	m.SetEnumOptions(command.EnumEntityProperty, h.entityProperties())
	m.SetEnumOptions(command.EnumEntityEvents, h.entityEvents())
	s := h.server
	m.OnChange(func() {
		for _, p := range s.Online() {
			p.sendNow(m.Packet(&CommandSource{p: p}))
		}
	})
	m.OnEnumChange(func(enumType string) {
		for _, p := range s.Online() {
			p.sendNow(m.SoftEnumUpdate(enumType, &CommandSource{p: p}))
		}
	})
}

// setCommandNames fills one of the commands' lists with the names of the game's things, both ways
// they are written, as BDS has it: without the things its commands do not take, with the old names
// they still take, and those and the names with a namespace left out of clients' suggestions.
func (h *Host) setCommandNames(enumType string, names []string, lists map[data.CommandEnum]data.CommandNames) {
	list := lists[data.CommandEnum(enumType)]
	withheld, unlisted := map[string]bool{}, map[string]bool{}
	for _, name := range list.Withheld {
		withheld[name] = true
	}
	// A copy: the caller keeps its list, as selectors take the names no command makes too.
	names = slices.DeleteFunc(slices.Clone(names), func(name string) bool { return withheld[identifier.Full(name)] })
	have := map[string]bool{}
	for _, name := range names {
		have[name] = true
	}
	for _, name := range list.Unlisted {
		unlisted[name] = true
		if !have[name] {
			names = append(names, name)
		}
	}
	h.commands.SetEnumOptions(enumType, names)
	if len(unlisted) == 0 {
		return
	}
	h.commands.SetEnumLimits(enumType, func(word string) []command.Limit {
		if unlisted[word] || strings.HasPrefix(word, identifier.Prefix) {
			return []command.Limit{command.LimitUnlisted}
		}
		return nil
	})
}

// setRuleLimits has clients keep the game rules that need cheats from their suggestions while the
// world's cheats are off.
func (h *Host) setRuleLimits() {
	for _, enum := range []string{command.EnumBoolGameRule, command.EnumIntGameRule} {
		h.commands.SetEnumLimits(enum, func(word string) []command.Limit {
			if rule, ok := gamerule.Find(word); ok && rule.Cheat {
				return []command.Limit{command.LimitCheats}
			}
			return nil
		})
	}
}

// appendCommandNames adds a name as BDS's Item and Block lists have it: the
// full name, then for the minecraft namespace the short one.
func appendCommandNames(list []string, name string) []string {
	list = append(list, name)
	if short, ok := strings.CutPrefix(name, identifier.Prefix); ok {
		list = append(list, short)
	}
	return list
}

// commandsPacket is the command list the player is sent.
func (p *Player) commandsPacket() *packet.AvailableCommands {
	return p.s.commands.Packet(&CommandSource{p: p})
}

// CommandBudget is how fast a player who is no operator may send commands: Helix's own rule,
// beyond BDS. A player may bank Burst commands and earns one back every Every: faster than
// anyone types or clicks a command block button, but cheat clients sending hundreds a second
// are refused the rest. It goes by time, not ticks: on a server that falls behind, a player's
// commands would else be lost too. Operators and the console have no budget.
type CommandBudget struct {
	// Burst is how many commands a player may send at once. 0 means DefaultCommandBurst.
	Burst int
	// Every is how long a player takes to earn one command back. 0 means DefaultCommandEvery.
	Every time.Duration
}

// The default command budget: 10 at once, 5 a second.
const (
	DefaultCommandBurst = 10
	DefaultCommandEvery = 200 * time.Millisecond
)

// withDefaults is b with every unset field at its default.
func (b CommandBudget) withDefaults() CommandBudget {
	return CommandBudget{Burst: cmp.Or(b.Burst, DefaultCommandBurst), Every: cmp.Or(b.Every, DefaultCommandEvery)}
}

// commandRefused is what a player whose command budget is spent is told.
const commandRefused = "Too many commands at once: wait a moment and send it again."

// spendCommand takes one of the player's command credits at now, false if none is left. An
// operator spends none. Region tick.
func (p *Player) spendCommand(now time.Time) bool {
	if p.abilities.Permission == PermissionOperator {
		return true
	}
	b := p.s.commandBudget
	full := p.commandsFull
	if full.Before(now) {
		full = now
	}
	if full.Sub(now) > time.Duration(b.Burst-1)*b.Every {
		return false
	}
	p.commandsFull = full.Add(b.Every)
	return true
}

// ExecuteCommand runs line as a command the player typed (its slash may be left out), with
// the player's permission, and shows the player its output as chat, failures in red. No
// CommandEvent fires and no command credit is spent. Runs: the player's region.
func (p *Player) ExecuteCommand(line string) *command.Output {
	out := p.s.commands.Execute(&CommandSource{p: p}, line)
	for _, m := range p.s.feedback(out) {
		colour := ""
		if !m.Success {
			colour = "§c"
		}
		if !m.Translate {
			p.send(&packet.Text{TextType: packet.TextTypeRaw, Message: colour + m.Text})
			continue
		}
		key := m.Text
		if colour != "" {
			key = colour + "%" + key
		}
		p.send(&packet.Text{TextType: packet.TextTypeTranslation, NeedsTranslation: true, Message: key, Parameters: m.Params})
	}
	p.flush()
	return out
}

// feedback is what the player who ran a command is told of it: with the sendcommandfeedback
// game rule off only failures and the answers the command is for.
func (s *Host) feedback(out *command.Output) []command.Message {
	msgs := out.Messages()
	if s.rules().SendCommandFeedback {
		return msgs
	}
	return slices.DeleteFunc(msgs, func(m command.Message) bool { return m.Success && !m.Always })
}

// handleCommandRequest runs a command a player typed and sends what it said back as BDS
// does, in a CommandOutput.
func handleCommandRequest(p *Player, pk *packet.CommandRequest) {
	if !p.spendCommand(time.Now()) {
		p.send(&packet.CommandOutput{CommandOrigin: pk.CommandOrigin, OutputType: packet.CommandOutputTypeAllOutput,
			OutputMessages: []protocol.CommandOutputMessage{{Message: commandRefused}}})
		p.flush()
		return
	}
	line := pk.CommandLine
	if ev := &p.s.game.commandEv; ev.Has() {
		e := CommandEvent{Player: p, Line: line}
		ev.fire(&e)
		if e.Cancelled() {
			return
		}
		line = e.Line
	}
	out := p.s.commands.Execute(&CommandSource{p: p}, line)
	msgs := p.s.feedback(out)
	if len(msgs) == 0 {
		return
	}
	res := &packet.CommandOutput{CommandOrigin: pk.CommandOrigin, OutputType: packet.CommandOutputTypeAllOutput, SuccessCount: out.Successes()}
	for _, m := range msgs {
		res.OutputMessages = append(res.OutputMessages, protocol.CommandOutputMessage{Success: m.Success, Message: m.Text, Parameters: m.Params})
	}
	p.send(res)
	p.flush()
}

// CommandItem is NewItem with the item a command names by name and data value. Runs: anywhere.
func (s *Host) CommandItem(name string, count int, data int16) (ItemStack, bool) {
	return s.NewItem(item.FromCommand(name, data, count))
}

// commandItemList is the item names clients are offered, as BDS's Item list has them: every item,
// then the old names commands still take.
func (h *Host) commandItemList() []string {
	var items []string
	// Block-only entries (MaxStack 0: double slabs, wall signs...) are not items, and
	// BDS's Item list leaves them out. It leaves hidden items out too.
	h.reg.Items.Each(func(t registry.ItemType) {
		if t.MaxStack > 0 && !t.Hidden {
			items = appendCommandNames(items, t.Name)
		}
	})
	items = appendCommandNames(items, blockname.Air) // no item, but /replaceitem empties a slot with it
	if old := item.CommandNames(); old != nil {
		for _, name := range old.Listed {
			items = appendCommandNames(items, name)
		}
		for _, name := range old.ListedShort {
			items = append(items, identifier.Short(name))
		}
	}
	return items
}

// ItemShownName is the name shown for an item nobody has renamed. Potions are all shown as
// their water bottle. Runs: anywhere.
func ItemShownName(s ItemStack) string { return registry.ShownItemName(s.Name, s.Meta) }
