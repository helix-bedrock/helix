package vanilla

import (
	"math"
	"strconv"
	"strings"

	"github.com/helix-bedrock/helix-data/commandname"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// /spawnpoint, /clearspawnpoint and /setworldspawn as BDS 1.26.70 has them: messages and order
// checked on the running server.

// keyOutOfWorld is BDS's answer for a place that is not loaded.
const keyOutOfWorld = messagekey.CommandsGenericOutOfWorld

var spawnPointSpec = command.Spec{
	Name: commandname.Spawnpoint, Permission: command.GameDirectors,
	Overloads: []command.Runnable{spawnPoint{}},
}

var clearSpawnPointSpec = command.Spec{
	Name: commandname.Clearspawnpoint, Permission: command.GameDirectors,
	Overloads: []command.Runnable{clearSpawnPoint{}},
}

var setWorldSpawnSpec = command.Spec{
	Name: commandname.Setworldspawn, Permission: command.GameDirectors,
	Overloads: []command.Runnable{setWorldSpawn{}},
}

// spawnPoint is /spawnpoint [player] [spawnPos].
type spawnPoint struct {
	Player   command.Optional[command.Targets]
	SpawnPos command.Optional[command.Position]
}

// clearSpawnPoint is /clearspawnpoint [player].
type clearSpawnPoint struct {
	Player command.Optional[command.Targets]
}

// setWorldSpawn is /setworldspawn [spawnPoint].
type setWorldSpawn struct {
	SpawnPoint command.Optional[command.Position]
}

// Run gives every target a forced respawn point in the runner's dimension: the place given, at
// any height, or else where the target stands.
func (c spawnPoint) Run(src command.Source, out *command.Output) {
	list, ok := onlyPlayers(out, targetsOr(src, c.Player))
	if !ok {
		return
	}
	dim := player.SourceDimension(src)
	var at cube.Pos
	names := make([]string, 0, len(list))
	for _, p := range list {
		if c.SpawnPos.Set {
			at = world.BlockAt(c.SpawnPos.Value.Resolve(src))
		} else {
			feet := p.State().Position
			at = cube.Pos{int(math.Floor(float64(feet[0]))), int(feet[1]), int(math.Floor(float64(feet[2])))}
		}
		sp := player.SpawnPoint{Stand: at, Dimension: dim, Forced: true}
		onRegion(src, p, func(p *player.Player) { p.SetSpawnPoint(sp) })
		names = append(names, p.Name())
	}
	key := messagekey.CommandsSpawnpointSuccessSingle
	switch {
	case len(list) == 1:
	case c.SpawnPos.Set:
		key = messagekey.CommandsSpawnpointSuccessMultipleSpecific
	default:
		key = messagekey.CommandsSpawnpointSuccessMultipleGeneric
	}
	out.Success(key, strings.Join(names, ", "), strconv.Itoa(at[0]), strconv.Itoa(at[1]), strconv.Itoa(at[2]))
	countEach(out, len(list))
}

// Run takes every target's own respawn point away.
func (c clearSpawnPoint) Run(src command.Source, out *command.Output) {
	list, ok := onlyPlayers(out, targetsOr(src, c.Player))
	if !ok {
		return
	}
	names := make([]string, 0, len(list))
	for _, p := range list {
		onRegion(src, p, func(p *player.Player) { p.ClearSpawnPoint() })
		names = append(names, p.Name())
	}
	key := messagekey.CommandsClearspawnpointSuccessSingle
	if len(list) > 1 {
		key = messagekey.CommandsClearspawnpointSuccessMultiple
	}
	out.Success(key, strings.Join(names, ", "))
	countEach(out, len(list))
}

// Run moves the world's spawn: to the place given, its height held inside the world, or to the
// top of the column the runner stands in.
func (c setWorldSpawn) Run(src command.Source, out *command.Output) {
	h, ok := player.SourceHost(src)
	if !ok {
		return
	}
	if player.SourceDimension(src).ID() != mcdb.Overworld {
		out.Fail(messagekey.CommandsSetworldspawnWrongDimension)
		return
	}
	var at cube.Pos
	if c.SpawnPoint.Set {
		at = world.BlockAt(c.SpawnPoint.Value.Resolve(src))
	} else {
		pos := src.Position()
		at[0], at[2] = int(math.Floor(float64(pos[0]))), int(math.Floor(float64(pos[2])))
		space, found := spaceOf(src)
		if found {
			at[1], found = h.AboveTopSolid(space.r, at[0], at[2])
		}
		if !found {
			out.Fail(keyOutOfWorld)
			return
		}
	}
	at = h.SetWorldSpawn(at)
	out.Success(messagekey.CommandsSetworldspawnSuccess, strconv.Itoa(at[0]), strconv.Itoa(at[1]), strconv.Itoa(at[2]))
}

// onRegion runs fn with p at once when p is on the runner's region, else on p's own region at
// its next tick.
func onRegion(src command.Source, p *player.Player, fn func(p *player.Player)) {
	if r := player.SourceRegion(src); r != nil && p.State().Region == r {
		fn(p)
		return
	}
	p.Run(fn)
}

// countEach counts the targets after the first as successes too: the line told counts one.
func countEach(out *command.Output, n int) {
	for range n - 1 {
		out.Succeed()
	}
}
