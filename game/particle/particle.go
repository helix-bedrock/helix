// Package particle names Minecraft's particle effects, for Region.SpawnParticle,
// Region.SpawnParticles and Player.SpawnParticle: a name is an effect's identifier, one of
// the vanilla effects below or one a resource pack adds. vanilla.go is generated from Mojang's
// bedrock-samples (go run ./server/particle/internal/gen <checkout> <version>).
//
// API: advanced (the names follow Minecraft versions).
package particle

import (
	"slices"
	"sync"

	"github.com/helix-bedrock/helix-data/data"
)

// Vanilla returns every vanilla particle effect's name, sorted. Runs: anywhere.
func Vanilla() []string { return slices.Clone(vanilla[:]) }

// IsVanilla reports whether name is a vanilla particle effect. Runs: anywhere.
func IsVanilla(name string) bool {
	_, ok := slices.BinarySearch(vanilla[:], name)
	return ok
}

// types are the numbers of the particle types by name, read once.
var types = sync.OnceValues(data.ParticleTypes)

// TypeID is the ParticleType number of a particle name as entity definitions write it
// ("mobspellambient", "dragonbreath"), and false for a name BDS does not know.
// Runs: anywhere; it is read while definitions load.
func TypeID(name string) (int32, bool) {
	numbers, err := types()
	if err != nil {
		return 0, false
	}
	id, ok := numbers[name]
	return id, ok
}
