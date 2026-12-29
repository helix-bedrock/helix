// Package structure saves a box of the world as a structure and places it again: what a save takes
// (Capture), how a placement turns and mirrors cells, entities and block states (Turn), which cells
// a load with less than full integrity keeps, how the cells are set, at once or over time
// (Placement, Animation), and the loads that wait (Request). A box can reach into chunks another
// region owns: each chunk's part runs on its owner (EachChunk). The structure block, /structure and
// what a cell's block needs beyond being set (Site) are in the player package.
//
// API: advanced (the turn tables follow Minecraft versions).
package structure
