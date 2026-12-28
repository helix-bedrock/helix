// Package egg is the ticking of the blocks that hatch into mobs, as BDS does it: turtle eggs
// (turtle.go), sniffer eggs (sniffer.go), the dried ghast (driedghast.go) and frogspawn
// (frogspawn.go). Each kind has
// its own Ticker that wraps another world.BlockTicker; the cracking, the stages and the babies
// are the player package's, reached through each kind's engine-side interface.
//
// API: advanced (block behaviour follows Minecraft versions).
package egg
