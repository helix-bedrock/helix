// Package particle names Minecraft's particle effects, for Region.SpawnParticle,
// Region.SpawnParticles and Player.SpawnParticle: a name is an effect's identifier, one of
// the vanilla effects below or one a resource pack adds. vanilla.go is generated from Mojang's
// bedrock-samples (go run ./server/particle/internal/gen <checkout> <version>).
package particle

import "slices"

// Vanilla returns every vanilla particle effect's name, sorted. Runs: anywhere.
func Vanilla() []string { return slices.Clone(vanilla[:]) }

// IsVanilla reports whether name is a vanilla particle effect. Runs: anywhere.
func IsVanilla(name string) bool {
	_, ok := slices.BinarySearch(vanilla[:], name)
	return ok
}
