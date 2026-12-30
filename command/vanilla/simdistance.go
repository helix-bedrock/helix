package vanilla

import (
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/server/config"
)

// simDistanceName is Helix's own command for the simulation distance; BDS only takes it from
// server.properties.
const simDistanceName = "simdistance"

// simDistanceSpec is /simdistance, for operators and the console.
var simDistanceSpec = command.Spec{
	Name: simDistanceName, Description: "Shows or changes how many chunks around players are ticked.",
	Permission: command.GameDirectors,
	Overloads:  []command.Runnable{simDistance{}},
}

// simDistance is /simdistance [chunks]: without chunks it shows the distance.
type simDistance struct {
	Chunks command.Optional[int32] `cmd:"chunks"`
}

// Run shows the simulation distance, or changes it until the server stops.
func (c simDistance) Run(src command.Source, out *command.Output) {
	h, ok := hostOf(src, out)
	if !ok {
		return
	}
	if !c.Chunks.Set {
		out.Printf("The simulation distance is %d chunks.", h.SimulationDistance())
		return
	}
	if !inRange(out, c.Chunks.Value, config.MinTickDistance, config.MaxTickDistance) {
		return
	}
	h.SetSimulationDistance(c.Chunks.Value)
	out.Printf("The simulation distance is now %d chunks, until the server stops. To keep it, set %s in server.properties.",
		c.Chunks.Value, config.KeyTickDistance)
}
