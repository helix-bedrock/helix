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

// TypeID is the ParticleType number of a particle name as entity definitions write it
// ("mobspellambient", "dragonbreath"), and false for a name BDS does not know. The names are
// BDS 1.26.60's ParticleType reflection table, in enum order from "none" at 0,
// with the one value after portal that the table leaves unnamed (mobportal): BDS's cloud
// sends mobspellambient as 35 and its tick checks dragonbreath as 49.
// Runs: anywhere; it is read while definitions load.
func TypeID(name string) (int32, bool) {
	names := [...]string{
		"none", "bubble", "bubblemanual", "crit", "blockforcefield", "smoke", "explode", "evaporation",
		"flame", "candleflame", "lava", "largesmoke", "reddust", "risingborderdust", "iconcrack",
		"snowballpoof", "largeexplode", "hugeexplosion", "breezewindexplosion", "mobflame", "heart",
		"terrain", "townaura", "portal", "", "watersplash", "watersplashmanual", "waterwake", "dripwater",
		"driplava", "driphoney", "stalactitedripwater", "stalactitedriplava", "fallingdust", "mobspell",
		"mobspellambient", "mobspellinstantaneous", "ink", "slime", "rainsplash", "villagerangry",
		"villagerhappy", "enchantingtable", "trackingemitter", "note", "witchspell", "carrotboost",
		"mobappearance", "endrod", "dragonbreath", "spit", "totem", "food", "fireworksstarter",
		"fireworks", "fireworksoverlay", "balloongas", "coloredflame", "sparkler", "conduit",
		"bubblecolumnup", "bubblecolumndown", "sneeze", "shulkerbullet", "bleach", "dragondestroyblock",
		"myceliumdust", "fallingborderdust", "campfiresmoke", "campfiresmoketall", "dragonbreathfire",
		"dragonbreathtrail", "soul", "obsidiantear", "portalreverse", "snowflake", "wax",
		"electricspark", "shriek", "sculksoul", "sonicexplosion", "dustplume", "whitesmoke",
		"vaultconnection", "windexplosion", "wolfarmorcrack", "creakingcrumble", "paleoakleaves",
		"eyeblossomopen", "eyeblossomclose", "blueflame", "greenflame", "pausemobgrowth",
		"resetmobgrowth", "sulfurcube", "orangepoplarleaves", "redpoplarleaves", "yellowpoplarleaves",
		"iceballbreak",
	}
	for i, n := range names {
		if n == name && n != "" {
			return int32(i), true //nolint:gosec // under 100 names
		}
	}
	return 0, false
}
