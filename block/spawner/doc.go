// Package spawner is what trial spawners do: their configs (config.go) and when they look for
// players and throw their rewards, and which one (schedule.go). A config is what a trial spawner
// spawns, how many, how fast, and what it gives back, as BDS 1.26.70 keeps them. A spawner holds two, one for normal
// and one for ominous runs, each given as a compound or by its name
// ("minecraft:trial_chamber/melee/zombie/normal"), and saved the way it was given. Configs has the
// named ones; measured on BDS, a name that is none of them, spelled in full, gives the config of a
// spawner without one. The block itself, its players and mobs are the player package's.
//
// API: advanced (block behaviour follows Minecraft versions).
package spawner
