package vanilla

import (
	"math"
	"math/rand/v2"
	"strconv"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/commandname"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// /spreadplayers as BDS 1.26.70 has it, checked on the running server. The targets start at
// random points of the square and step apart a block at a time until all keep the distance;
// then each point needs a safe place to stand. Any target can be spread, not only players. The
// blocks are those of the region the command runs on: a column it does not hold counts as empty
// and safe, as one in a chunk that is not loaded does in BDS.

const (
	// spreadRounds is how often the points are moved before BDS gives up.
	spreadRounds = 10000
	// spreadStill is the shortest way between two points that has a direction.
	spreadStill = 0.0001
)

var spreadPlayersSpec = command.Spec{
	Name: commandname.Spreadplayers, Permission: command.GameDirectors,
	Overloads: []command.Runnable{spreadPlayers{}},
}

// spreadPlayers is /spreadplayers <x> <z> <spreadDistance> <maxRange> <victim> [maxHeight].
type spreadPlayers struct {
	X              command.RelativeFloat
	Z              command.RelativeFloat
	SpreadDistance float32 `cmd:"spreadDistance"`
	MaxRange       float32 `cmd:"maxRange"`
	Victim         command.Targets
	MaxHeight      command.Optional[command.RelativeFloat]
}

// Run spreads the targets. ~ counts from the block the runner is in.
func (c spreadPlayers) Run(src command.Source, out *command.Output) {
	at := src.Position()
	x := c.X.Resolve(floorOf(at[0]))
	z := c.Z.Resolve(floorOf(at[2]))
	if c.SpreadDistance < 0 {
		out.Fail(messagekey.CommandsGenericNumTooSmall, twoDecimals(c.SpreadDistance), twoDecimals(0))
		return
	}
	if least := c.SpreadDistance + 1; c.MaxRange < least {
		out.Fail(messagekey.CommandsGenericNumTooSmall, twoDecimals(c.MaxRange), twoDecimals(least))
		return
	}
	if len(c.Victim.List) == 0 {
		out.Fail(command.KeyNoTarget)
		return
	}
	top := player.SpreadTop(player.SourceDimension(src))
	if c.MaxHeight.Set {
		top = int(floorOf(c.MaxHeight.Value.Resolve(floorOf(at[1]))))
	}
	s := spread{x: float64(x), z: float64(z), distance: float64(c.SpreadDistance), reach: float64(c.MaxRange), top: top}
	run := func(src command.Source, out *command.Output) { s.run(src, out, c.Victim.List) }
	if !player.RunAtBlock(src, out, cube.Pos{int(floorOf(x)), 0, int(floorOf(z))}, run) {
		run(src, out)
	}
}

// floorOf is the block a coordinate lies in.
func floorOf(v float32) float32 { return float32(math.Floor(float64(v))) }

// spreadPoint is where one target is to stand.
type spreadPoint struct{ x, z float64 }

// spreadColumn is what was found in a column.
type spreadColumn struct {
	y    int
	safe bool
}

// spread is one run of /spreadplayers.
type spread struct {
	// x, z is the middle of the square and reach how far it goes to each side.
	x, z, reach float64
	// distance is how far the targets have to be apart.
	distance float64
	// top is the Y the ground is looked for from.
	top int
	// h and r are the server and the region whose blocks are read, r nil when there is none, and
	// d the dimension the command runs in.
	h *player.Host
	d *world.Dimension
	r *world.Region
	// points are the targets' places, and columns those already looked at.
	points  []spreadPoint
	columns map[[2]int]spreadColumn
}

// run finds the places, moves the targets there and answers.
func (s *spread) run(src command.Source, out *command.Output, targets []command.Target) {
	h, ok := player.SourceHost(src)
	if !ok {
		return
	}
	s.h, s.d, s.columns = h, player.SourceDimension(src), map[[2]int]spreadColumn{}
	if space, ok := spaceOf(src); ok {
		s.r = space.r
	}
	s.points = make([]spreadPoint, len(targets))
	for i := range s.points {
		s.points[i] = s.random()
	}
	params := []string{strconv.Itoa(len(targets)), twoDecimals(float32(s.x)), twoDecimals(float32(s.z))}
	nearest, done := s.settle()
	switch {
	case !done && len(targets) == 1:
		out.Fail(messagekey.CommandsSpreadplayersFailurePlayersUnsafe, append(params, strconv.Itoa(spreadRounds))...)
		return
	case !done:
		out.Fail(messagekey.CommandsSpreadplayersFailurePlayers, append(params, twoDecimals(float32(nearest)))...)
		return
	}
	for i, t := range targets {
		p := s.points[i]
		y := s.column(p).y + 1
		h.SpreadTo(t, mgl32.Vec3{float32(math.Floor(p.x) + 0.5), float32(y), float32(math.Floor(p.z) + 0.5)})
	}
	out.Success(messagekey.CommandsSpreadplayersSuccessPlayers, params...)
	countEach(out, len(targets))
}

// random is a point anywhere in the square.
func (s *spread) random() spreadPoint {
	return spreadPoint{
		x: s.x + (rand.Float64()*2-1)*s.reach, //nolint:gosec // a scatter, not a secret
		z: s.z + (rand.Float64()*2-1)*s.reach, //nolint:gosec // a scatter, not a secret
	}
}

// settle moves the points until they are far enough apart and safe; false when they are not
// after spreadRounds, with the smallest distance between two of them.
func (s *spread) settle() (nearest float64, ok bool) {
	for range spreadRounds {
		var moved bool
		if nearest, moved = s.push(); moved {
			continue
		}
		safe := true
		for i, p := range s.points {
			if !s.column(p).safe {
				s.points[i], safe = s.random(), false
			}
		}
		if safe {
			return nearest, true
		}
	}
	return nearest, false
}

// push takes every point that is too near to others a block away from them and keeps it in the
// square. It reports the smallest distance seen and whether any point moved.
func (s *spread) push() (nearest float64, moved bool) {
	nearest = math.MaxFloat64
	for i := range s.points {
		p := &s.points[i]
		var dx, dz float64
		near := 0
		for j, o := range s.points {
			if i == j {
				continue
			}
			d := math.Hypot(o.x-p.x, o.z-p.z)
			nearest = min(nearest, d)
			if d < s.distance {
				dx, dz = dx+o.x-p.x, dz+o.z-p.z
				near++
			}
		}
		if near > 0 {
			dx, dz = dx/float64(near), dz/float64(near)
			switch l := math.Hypot(dx, dz); {
			case l == 0:
				*p = s.random()
			case l >= spreadStill:
				p.x, p.z = p.x-dx/l, p.z-dz/l
			}
			moved = true
		}
		in := spreadPoint{min(max(p.x, s.x-s.reach), s.x+s.reach), min(max(p.z, s.z-s.reach), s.z+s.reach)}
		if in != *p {
			*p, moved = in, true
		}
	}
	return nearest, moved
}

// column looks at the column a point is in, once per command.
func (s *spread) column(p spreadPoint) spreadColumn {
	key := [2]int{int(math.Floor(p.x)), int(math.Floor(p.z))}
	c, seen := s.columns[key]
	if !seen {
		c.y, c.safe = s.h.SpreadSpot(s.r, s.d, key[0], key[1], s.top)
		s.columns[key] = c
	}
	return c
}
