# Code layout

File-by-file map of the engine. Not loaded into agent context; search it for the package or file you are about to touch.

Folders:

- root (`helix`): the server, its config and what plugins import from it; names of moved parts are aliases.
- `block/`: one block family's own behaviour per package: `attach`, `blockuse`, `bubble` (bubble
  columns), `circuit` (redstone), `connect`, `copper`, `drip`, `egg` (turtle egg, sniffer egg, dried
  ghast), `fall`, `farm`, `fire`, `liquid` (frosted ice too), `place` (the state a block is placed in), `sculk`, `sign`, `shape` (collision boxes, rays).
- `game/`: game-wide systems: `crafting`, `daytime`, `direction`, `effect` (mob effects), `enchant` (enchanting rules), `endfight`
  (dragon fight), `function` (packs' functions, scheduled runs), `gamerule` (mob event rules too), `item` (item stacks), `loot`, `particle`, `poi` (points of interest), `portal`,
  `ride` (seats and riders), `scoreboard`, `structure` (saving, turning and placing, waiting loads), `tickingarea`,
  `village`, `weather`.
- `server/`: server plumbing: `chat`, `config` (server.properties), `form`, `network`, `ops`, `plugin`
  (`plugin/manager` runs them), `pack` (behaviour packs of a world), `registry`, `skin` (checks skins before other clients get them), `task`.
- `internal/`: `alloctest` (counts a test's allocations, and tells whether the race detector is on), `nbtnum` (numbers, byte arrays and lists out of untyped NBT, whatever kind they were saved as), `forward` (writes the `moved.go` files),
  `inside` (the key that opens private state to the engine's tests), `playertest` (a world with a
  player in it for the tests in test/), `regiontest` (runs a test's code on a region), `regtest`
  (vanilla's registry for tests), `servertest` (starts a real `helix.Server` for a test).
- `debug/`: tools for finding problems: `playback` (/playback: records the held world and plays it back, from the memory copies of `playback/image`), `memwatch` (memory and goroutine growth), `sim`
  (load tests) and `view` (the debug views of /debug). The mob watcher is `actor/player/debug_mob.go`.
- `test/`: `test/<path>/` holds the tests of package `<path>` written from outside it (`package foo_test`), also those that start a whole server (`internal/servertest`); no test is in `test/` itself. `test/layout` checks the code structure rules of AGENTS.md on the files, with today's violations in `debt.txt` (entries may only shrink). `test/names` fails when a package gains a string literal for something with a name; its `debt.txt` counts those left per package (they may only go down). `test/command/vanilla/console_blocks_test.go`: /replaceitem and /structure from the console, there and in another dimension. `test/debug/sim/restart_midway_test.go`: a restart in the middle of falling blocks, lit TNT and working machines ends as the same scene left alone.
- `actor/`: `player`, `mob`, `vehicle` and `projectile`.
- `player`, `mob`, `circuit`, `server/particle`, `block/frostedice` and `game/mobevent` only forward to the new
  places (one generated `moved.go` each, written by `go run ./internal/forward`; `test/layout` checks them).
- Top level: `world`, `world/generator` (the world types), `world/open` (opens and closes a server's
  world), `world/level` (what a world's folder holds), `command`
  (the command system; Helix's built-in commands are `command/vanilla`), `cmd` (the programs).
- Big types are split by topic. Root: `server.go` (start, stop), `config.go`,
  `servertick.go` (tick rate, clock). `actor/mob`: `mob.go`, `runtime.go`, `components.go`
  (reads the definition), `movement.go`, `hurt.go`, `inside.go` (a bare mob or dragon with its private state, for the tests
  in `test/actor/mob`). `world`: `config.go` (`Config`, `DefaultConfig`), `dimension.go`, `entity.go`, `entityload.go`,
  `entitychunk.go` (chunk and region changes), `entityindex.go` (lookups), `entitytick.go`,
  `entityview.go` (who sees what), `ticks.go`, `tickqueue.go`, `findblocks.go`, `light.go` (`light_spread.go`: light after a changed block), `region.go`, `region_save.go`, `regionblocks.go` (reading and
  setting blocks), `netchunk.go`. `block/circuit`:
  `circuit.go`, `kinds.go`, `states.go`, `wire.go`.
- `actor/player`: every file name starts with its area (list in AGENTS.md). `projectile.go` is the type
  and its tick; beside it `projectile_flight.go`, `_hit`, `_stuck`, `_homing`, `_shoot`, `_owner`.
  `vehicle_minecart.go` has `_hurt`, `_use`. `vehicle_riding.go` (`settleRiders`) says when a
  vehicle lets a rider go: one crossing to another region stays seated, one who leaves the game has the seat kept
  (`vehicle_keep_seat.go`). Every vehicle moves through its `moveVehicle`, which takes the players on it along when it
  leaves for another region (`test/actor/player/vehicle_ridefar_test.go`). A player gets off through `leaveVehicle` (its own
  side) or `letOff` (the vehicle's): apart, in two regions, each does only its own half (`test/actor/player/vehicle_leave_test.go`).
  `command_blockentity.go`: what becomes of a block's items when
  a command or a structure replaces the block (`test/block/attach/holdersgone_test.go`). No item is lost or doubled while blocks that
  keep items are used (`container_conserve_holder_test.go`) or items are used on blocks (`block_use_conserve_test.go`). `mob.go` has `mob_env.go` (what mobs
  ask the server), `mob_hurt.go`, `mob_show.go` (what clients are sent), `mob_player_actor.go`.

- `helix` (root): `Server`, the main struct, and its `Config`.
- `server/network`: transports (NetherNet, RakNet; `serve.go` opens a server's and adds the
  checks of who is on it, `Guests`) and the login sequence as named,
  replaceable steps, in BDS 1.26.60's order. `guard.go` has the limits on logins in progress (`Guard`,
  `Listener.PendingLogins`), `packetlimit.go` those on a player's packets. Tests: `test/server/network`;
  `inside.go` lets them at a NetherNet transport's signaling and the packet count.
- `server/registry`: the one boot `Setup` (register, replace, delete) and the
  frozen tables. Blocks so far: dense state IDs, network hashes, a per-state
  property table swapped whole on live changes (collision boxes
  from helix-data's `blocks.json` (collision) included, plus BDS's shape rules
  that read only the state, in `collision.go` and `collision_more.go`;
  `selection.go`: BDS's selection (outline) boxes of blocks without
  collision, per state, in `Properties.Selection`: item frames, signs
  (standing, wall, hanging), banners, buttons, levers, torches, the small
  flowers, saplings and dead bush, sweet berry bushes, pressure plates,
  rails, tripwire and hooks, every crop (wheat by BDS's 1/7 formula,
  pitcher crop by half and growth, torchflower crop), double plants by half,
  short grass, ferns, seagrass, wither roses, mushrooms, nether sprouts,
  hanging roots, pink petals and wildflowers, redstone wire, cobwebs, small
  dripleaf, kelp, portals, fire, sea pickles, nether wart, cactus, coral
  plants and fans, vines, glow lichen and sculk veins (the unread ones and
  the unverified ones listed in the file; no random XZ offset);
  `Properties.SelectionRule`: fire's outline is left at the origin (BDS's
  quirk, `SelectionUnmoved`), a vine with no side bit takes its box from the
  blocks above and below (`SelectionVine`, `VineSelection`);
  `CollisionComputed` marks the states that need the world, a block
  entity or the colliding entity: doors (`Door`), shulker boxes,
  scaffolding, powder snow, end gateways, piston parts), BDS's climbable flag
  and material per block, its liquid facts (reaction, can contain liquid,
  solid material; helix-data's `blocks.json` (liquids)), and `chunk.BlockRegistry`
  for the world library. Items: BDS's network IDs, versions and
  components, stack sizes and tags, and the ItemRegistry packet built once.
  Biomes: BDS's numeric IDs, climate and tags, `Resolve` for deleted or
  unknown saved IDs (plains). Entity types: identifiers, runtime IDs and
  behaviour pack definitions (engine hooks come with entities). Creative
  inventory and recipes are `Live` packets swapped on change, re-sent to
  online players. Unchanged, every packet is BDS's own; once a plugin
  changes biomes or entity types they are rebuilt (tests check the rebuild
  of vanilla is byte for byte BDS's). `Vanilla` loads helix-data.
- `block/liquid`: water and lava as BDS 1.26.60 (`Liquids`, the default
  `Config.BlockTicker`): the tick (depth from the neighbours, infinite
  water, falling, spreading along the shortest way down), lava solidifying,
  water beside blue ice turning into brittle ice (BDS 1.26.70),
  and the old `flowing_*` names turning into water and lava. Stairs and slabs
  close faces to liquid as BDS does (`blocking`/`crosses` in `tick.go`, from
  `registry.Properties.LiquidClosed` plus the corner-stair side check), for flow
  in, out, down, the slope search and the depth feed. Not ported: lava fire. `settle.go` is Helix's own rule, not BDS's: as
  `world.Config.Settler` it finds liquid generation left beside open space
  (below or on a side) and queues its tick, inside the chunk on the loading
  worker, at the chunk's edge on its ticks once the next chunk is loaded. It
  runs on every chunk that loads, generated or saved, and skips liquid
  already ticking.
- `world/open` (`World`; `world.go` opens, `blocks.go` has vanilla's block tickers and their calls to
  the players, `save.go` closes and saves level.dat and its keys, `hold.go` is /save hold): opens the world folder and its stores (`world/hxdb`, Helix's
  own format `world/hx`; the world and player stores can be replaced
  through `Config.Storage`) with the block registry. `world/level/folder.go`: a BDS
  world (a `db` folder, no `world.hx`) is converted on start into
  `<name>.converting`, then moved aside to `<name>-bds` untouched while the
  Helix world takes its name (a stop halfway starts again; one between the
  renames finishes them); `Server.ExportBDS` exports the running world to a
  BDS world from a snapshot, `ExportBDSWorld` (cmd/helix `-export-bds`) a
  stopped one. `TestBDSWorldStart` (`HELIX_BDS_WORLD`) runs a real world
  through it.
- `world` (package): the world in memory. A `Dimension` per dimension,
  split into regions (RFC 0002): groups of sections (8 by 8 chunks) that
  each own their chunks and viewers and tick at 20 TPS on a shared
  `Scheduler`, earliest deadline first. Regions merge when they come
  within `MergeDistance` sections and split when their sections part,
  only between ticks: a region that must merge with one still ticking
  parks until it ends, so no tick waits. `RunAt` runs code on the owner
  of a chunk, loading it. `Entity` is the part every entity shares (IDs,
  position, rotation), owned by its region and indexed by chunk; a
  player's entity follows its viewer and sees every entity in BDS's
  57-chunk disc by default (`EntityViewRadius2`, changeable while running
  through `SetEntityViewRadius2`, never wider than the gap between
  regions; spawn packets on entering, RemoveActor on leaving), and
  each entity's movement is built once per tick for everyone who sees it.
  Other entities live in loaded chunks only, and think and take input only
  while their chunk ticks, as BDS ticks actors (`EntityConfig.TickAnywhere`
  lifts that for BDS's global actors: the ender dragon, lightning bolts,
  firework rockets, projectiles a player shot or threw, and any mob or
  projectile saved with IsGlobal set, which Helix saves and loads): `Apply` refuses a move into
  an unloaded chunk, an entity that moved into another region's section
  is handed to it at the end of the tick, and one whose chunk unloads is
  unloaded with it (`EntityConfig.Unloaded`).
  Regions tick in BDS's order (measured on BDS 1.26.70 with gdb): queued
  work, the players (their think and the packets they queued: BDS handles
  packets before its level tick), the view, the chunks (block ticks, then
  block entities), every other entity (BDS ticks actors after its chunks,
  so what a piston pushes moves on in the same tick; a chunk marks its
  entities as it ticks, `markActors`, then `EntityConfig.Input` runs from the
  newest entity to the oldest and `EntityConfig.Flight`, the projectiles, in the
  order marked; an entity that moves to another chunk changes lists only
  after that, `settleCrossings`; the chunks round a player tick in an order
  drawn anew every second, `shuffleZone`), then the circuits
  (`RegionTicker.AfterEntities`: BDS evaluates redstone last), then light,
  chunk sending, visibility, movement, one flush per player, saving. Crowded regions spread their work over idle cores with
  `Region.Parallel` (`parallel.go`; `Config.ParallelMin`, `ParallelHelpers`,
  `Dimension.SetParallel`): every entity's `EntityConfig.Think` (mob AI,
  players' `Setup.Think` steps, the physics of items, orbs, TNT, falling
  blocks, projectiles, fireworks, carts and boats), each player's
  visibility scan, movement fan-out, block change packets and zone
  planning, random tick planning (`randomplan.go`), relighting changes far
  apart (`lightparallel.go`) and redstone's separate circuits. A parallel
  item only reads the region and changes its own state; everything else is
  applied afterwards in a fixed order, so results are the same on one core
  and many. Handlers that change blocks (queued ticks, random ticks
  themselves, block entities, weather) still run in BDS's order. Block ticks (`ticks.go`, the queue in `tickqueue.go`) are BDS 1.26.60's: each chunk
  in a simulation zone ticks once per world tick, random ticks first
  (BDS's count and position generator, `RandomTickSpeed`), then its two
  queues (pending ticks and the random ticking queue, up to 100 each, in
  time then priority order, waiting while chunks within 8 blocks are not
  loaded, run only if the block type is still there). As in BDS a queue keeps every tick asked for, repeats for the same block included, since machines run on such a backlog (helix#59): a queue takes 100 a tick, counting those whose block is gone, and the rest wait. The heap is BDS's step for step, because where ticks alike in time and priority sit in it decides which runs first; each takes 8 bytes and names a slot that says what its ticks are for. Cancelled ticks keep their place in the heap and never run. Saved ticks load in the order saved, dropping those outside the chunk (the world library's `chunk.DecodeTicks`; long queues are stored packed). Past a million waiting ticks those due later go into a backlog (`tickbacklog.go`): sorted by when they are due and compressed, about 0.02 bytes each, moved to the heap when their turn comes and never behind one due later. Only which of two ticks alike in time and priority runs first can differ there. The chunk is logged once. Blocks get their
  behaviour through `Config.Ticker` (`BlockTicker`): ticks, `Placed`
  (BDS's onPlace, from `Region.SetBlock` when the state changes) and
  `NeighbourChanged` (from `Region.UpdateNeighbours`, BDS's order -x +x
  +z -z +y -y, layer 0 then the second layer). Beyond BDS: past 1024 calls inside each other (`maxUpdateDepth`; no vanilla chain is deeper than the world is tall) a position waits and the outermost call tells its neighbours afterwards, so no chain can overflow the stack; a chain that never ends is stopped after 2^20 waiting positions with a warning. Gameplay that changes a
  block calls `SetBlock` then `UpdateNeighbours`, as BDS's update flag.
  `SetBlock` of air on layer 0 moves a block's second layer (water in a
  waterlogged block) down, as BDS's chunk does. `Region.ScheduleTick`
  adds ticks; `Region.Local` keeps a system's per-region working state. The queues are saved with the chunk; the world tick clock
  lives on the `Scheduler` and in level.dat's currentTick. Tickets
  (`ticket.go`, RFC 0003): `Dimension.KeepLoaded(area, ticking)` holds
  every chunk of an `Area` (`Chunks`, `Box`, `Radius`) as a simulation
  zone does, claiming sections so regions form around it, until
  `Ticket.Release`; a ticking ticket's chunks get block ticks after the
  players' zones, a frozen one's only stay loaded. A region keeps its
  ticket holds in ticket order; they move with their sections on merges
  and splits, and the release goes to every region. `areahold.go`:
  `AreaHold` is one holder's (`Holder`: spawn, map, command, ticking
  area, gateway) movable box; ticking areas, commands and gateways use a
  ticket, while spawn and map boxes (loaded, never ticked, on BDS) are only
  declared (`Dimension.Declared`) and a chunk of one loads, by its own
  ticket, when `Region.Reach` asks for it outside every view
  (`holdTouched`), or when it is about to unload while it or a chunk next
  to it holds an entity that ticks anywhere, such as a player's thrown pearl
  (`declaredAreas.keep`, `Region.nearGlobal`), staying while a box covers it; the ring beside a
  ticking area inside such a box is loaded at once (`loadDeclaredRings`). `actor/player/player_spawnpoint.go`
  declares 112 blocks around a player's own spawn point while it is online;
  `game/worldmap/turn.go` 128 blocks around each player a map follows, moved
  only when the map updates. A viewer whose centre
  moves more than `MergeDistance` sections from every section of its
  region (a teleport) is handed, with its player's entity and its queued
  work, to the region owning the new section or a new one, as entities
  are handed off, instead of merging the two regions. Loads, generation, network encoding and
  saves run on a worker pool (`pool.go`) that takes the most urgent first:
  chunks tickets and `RunAt` hold and block entities being opened, then saves
  (a few for each load), then chunks made before that only have to be read or
  encoded, then (`Viewer.priority`) the chunks players stand on or beside, then
  what joining players wait for, one player after another, then the views, one
  player's whole view with the zone in it that ticks after another's in turns
  (`viewTurn`; in a view the nearest first), so that the terrain around one place
  is made once; every 8th pick is a view's, so none starves. When a player gets to another chunk its loads are put in order
  again, those behind it last (`Region.reorderLoads`). A load nobody holds the chunk of any more when its turn comes is
  skipped (`chunkLoad`). Jobs for one chunk run one at a time in order, on any free
  worker. Each player is a `Viewer`
  with two zones: the simulation zone is held loaded, the view zone is
  sent and released. The ring of chunks around the simulation zone (every
  chunk beside one of its chunks, in the view) is held too, not ticked, so
  what reaches past the border finds them loaded as on BDS (`edge.go`).
  The chunks beside a ticking area that are in a view are held the same way.
  Chunks further out with a torch, repeater or comparator are held the
  same way while a view or a declared area has them, so clocks there keep
  running; what circuits remember outlives their chunk's unload
  (`block/circuit/far.go`, `world/views.go`). Chunks load in stages (`stage.go`): a held chunk
  loads whole, one only shown loads its terrain and its block entities'
  network data (`TerrainLoader`, `BlockEntityViewer`; hxdb does both,
  never reading a chest's Items for it), with no entities or live block
  entities. A view load whose players all moved away before it ran is
  skipped (`Dimension.wanted`). Encoded chunks (`NetChunk`) are shared by every
  player and kept in a byte-budget cache. Changed chunks are saved at the
  end of each tick from a copy-on-write snapshot, then wait
  `Config.SaveDelayTicks` (5 s by default), or 100 times as long as their
  last save took (up to 10 minutes), before saving again, so a machine
  changing a chunk every tick does not re-save its block entities 20 times
  a second and slow saves never queue up; the auto-save waits too, only
  unloading and Close save at once; every `Config.AutoSaveTicks`
  (30 s by default, spread over the ticks by chunk) each loaded chunk also
  saves its entities and tick queues, and online players are saved on the
  same interval (`Player.autoSave`), so a crash loses at most that much.
  Tick rates (`tps.go`): `TickMeter` (TPS and MSPT over the last 100 ticks,
  falling at once when ticks stop), `Region.TPS`/`MSPT`, `RegionInfo.TPS`,
  `Dimension.TPS` (mean of its regions); `Server.TPS` is the mean of every
  region, `Player.TPS` the client's own tick rate (its PlayerAuthInput
  arrivals), `Player.RegionTPS` the player's region's. `-testcmds` adds /tps.
  Debug views (`debug/view/view.go`): Helix's own debug system, drawn with
  the client's debug shapes (PrimitiveShapes) so any client sees it. A
  per-player manager (made on first use, one nil check a tick otherwise)
  (`view.Manager`; it asks a `view.Server`, which `actor/player/debug_player.go` answers from the host, and
  is handed the views that read mobs: `hitboxes`, `paths`, `mobinfo`, `spawns`)
  owns every view (`view.Views`, `Player.SetDebugView`/`StopDebugView`/
  `StopDebugViews`/`DebugViewRange`): each view has a range in blocks or
  chunks, a refresh interval in ticks (chunk views also at once on entering
  another chunk or sub-chunk), its own shape ID block ((i+1)<<40), sends only
  what changed and removes what left range; things go nearest first under a
  per-player cap of 1500 live shapes and 250 sent a tick (the rest wait a
  tick); a region or dimension change clears everything. Non-entity views
  list keyed shapes each refresh in a shape set (`debug/view/shapes.go`). Text that
  views put on the same entity or block is one merged label
  (`debug/view/labels.go`, IDs from 12<<40): each view sets its section (above a
  mob: mob info, then goals; on a block: block info, redstone links, mob
  info's block entity panel, redstone "in N t", redstone ticks lock/order/
  "in N t"), a grey separator parts views, repeated text shows once; sections
  a view's refresh did not set again, or of a view turned off, go; the label
  is sent after the refreshes, nearest first under the same caps, only when
  its text, size (largest section's) or place changes (above the head; a
  block's panel spot when it has a panel, else just above the block), and
  removed when empty. Views:
  `hitboxes` (`debug_hitboxes.go`, 16/64 blocks: server box white, eye height
  red, 2-block blue look line, the ender dragon's 8 part boxes yellow:
  head, neck, body, 3 tail parts, 2 wings, from `mob.DragonPartBoxes`; every
  tick); `paths` (`debug_pathview.go`, 16/64
  blocks: path lines from the feet, end box, line to the move target; every
  tick, a mob walking its same path resends only its first line and wanted
  line; its goal text is the mob's merged label's goals section; `debug_pathgoals.go`: running goals by priority in green with a
  line of their definition's scalar parameters, then the last 4 stopped
  goals in gold with their age in 0.5 s steps for 10 s, at most 8 lines,
  bright § colour codes); `mobinfo`
  (`debug_mob_info.go`, its tabs `debug_mob_sections.go`, its text `debug_mob_text.go`, 16/32 blocks, every 4 ticks: the entity whose server box
  the player's look meets first, in front of the first block whose real
  collision boxes it meets (`debug_lookray.go`: `blockRay` walks every block a
  ray crosses, `Host.lookBlock` stops at collision boxes, else at the
  registry's selection boxes (placed by their `SelectionRule`), else at a block with neither that has a block
  entity, `Player.lookAt` adds the entities before it), gets a text panel over its head (the first
  section of its merged label, `debug/view/labels.go`), text scale 0.6, at most 12 lines under its
  header and a "+N more"; one tab at a time, `Player.SetMobInfoTab`/
  `MobInfoTab`, `MobInfoTabs`: general (health, position and dimension,
  velocity in blocks a tick, yaw/pitch/head yaw, ground, water, lava,
  fire ticks, age from minecraft:ageable with its growth timer, air,
  persistent), attributes (`mob.Mob.AppendAttributes`: value, base and
  range of health, movement, underwater/lava/flying speed, follow range,
  knockback resistance, the attack's damage range, jump strength,
  strength, luck (the mob's real attribute instance) and the engine's
  absorption, each attribute instance with a line per modifier (name,
  operation, amount, operand); a player's tab lists all its attribute
  instances with their base, range and modifiers), effects (amplifier, ticks left,
  ambient; harmful in red), flags (the set actor flags by name,
  `debug_mob_info_flags.go`), links (target, leash holder, ride and riders,
  owner, home, bed/meeting area/job site POIs; lines red to the target,
  white to the leash holder, aqua to the ride), components (group stack
  from `Mob.AppendStack` into a reused buffer, adds green and removes red,
  property values, variant/mark variant/skin ID), equipment, inventory
  (size, used, up to 8 entries) and boxes (collision size, scale, eye
  height, corners; box and eye height line drawn as in `debug_hitboxes.go`);
  entities that are not mobs show only general and boxes, players also
  attributes; when the look meets a block with a block entity first it
  gets the panel (a section of the block's merged label, at the panel
  spot): an item frame's item and count, rotation step 0-7, drop
  chance, glow and facing, any other block's name, position and block
  entity ID (read from its save once per block); the panel's
  text is made a string only when it changed); `chunks`
  (`debug/view/chunkview.go`, 2/8 chunks, every 10 ticks: the player's chunk's corner
  edges, sub-chunk rings 2 above and below, a 2-block wall grid through its
  sub-chunk and North/East/South/West labels laid flat on its walls facing out; corner edges of
  the chunks around; walls where neighbouring chunks belong to different
  regions, from `Dimension.RegionIDAt`/`SectionChunks`); `chunkinfo`
  (`debug/view/chunkview.go`, 2/6 chunks, every 10 ticks: a text panel above the
  chunk's middle with its position, sub-chunk, region ID/TPS/MSPT, state and
  zone (`Region.ChunkTicked`, `Region.ViewerChunkZone`), biome, height-map
  top, entity and block entity counts and light at the feet; a square per
  chunk at the feet, green ticking, yellow loaded, magenta another region,
  aqua sent only, red nothing); `redstone` (`debug/view/redstone.go`, 8/24
  blocks, every 2 ticks: a label laid flat on each block redstone deals
  with (`circuit.Ticker.IsComponent`, through `CircuitHooks.IsComponent`),
  on the floor for wire and rails and on the slab for repeaters and
  comparators, fixed to read upright facing north (never turns), with its
  circuit strength (`Signal`; red 0, gold 1-7, yellow 8-14, green 15) and a
  short detail (repeater delay, comparator cmp/sub, piston ret/mov/ext); an
  aqua outline and a facing "in N t" (merged label section) on blocks with
  a block tick waiting (`Region.EachTickIn`); a magenta outline on blocks a piston is moving;
  reads only the box in range with `Region.FindBlocksIn`, which skips
  sub-chunks by palette; `debug/view/redstone_links.go`, pins in `debug/view/redstone_pins.go`: the part looked at within 8
  blocks (the first non-air block along `blockRay`) and up to 8 pinned
  parts within range each get a small panel (a section of the block's
  merged label after block info; text scale 0.6, bottom half a
  block over the block, or within 3 blocks of the player beside the block
  on the player's side at eye height, `panelAt`; header name/position/power first, "§d[pinned]" on
  pins) listing "Powered by" and "Powers" from the circuit graph
  (`block/circuit/links.go`: `Ticker.Links`, the redstone library's
  `Component.EachSource`/`EachDest`, which link a source to everything its
  signal reaches up to the next part, so each part lists only its direct
  feeders and what it feeds directly, wire and powered blocks between
  included; wire and powered blocks list as "Powers" the parts whose path runs through them;
  an entry the rails handed on to another source lists that source, its line through the place
  the entry names; `test/block/circuit/directlinks_test.go`, `test/block/circuit/handedsource_test.go`): links merged by position (highest strength, all faces,
  fewest rails), parts first (4 each, +N more), wire as one count line;
  powered solid blocks are left out; a part reaching itself shows once,
  under "Powered by", as "(itself)" and only while that loop carries power.
  Rail power inheritance is resolved with the library's own rail rule
  (`System.EachRailAlong`, `Link.Carried`): a rail lists the real source
  of the rail that takes power directly "via N rails", a source counts the
  rails it reaches that way per rail kind ("Golden Rail xN via rails").
  Each link to a part comes with its path (`Link.Path`): the wire the
  signal takes (shortest by the graph's recorded loss, stepping with the
  library's wire rule `System.EachWireStep`), then the rail line, or with
  no wire the powered block between the two (`blockPath`); a link with no
  path and not next to the part reads "(no path)" and gets no line; drawn as
  segments 0.1 over each block's floor from source centre to fed centre
  (256 per panel), with a 0.3 box on each linked part (8 per list; none on
  wire or rails counted "via rails"). Text, paths and boxes take the
  linked part's role colour (`redstone.Role`, `Component.Role`,
  `Ticker.Role`: producers gold, consumers yellow, wire and powered blocks
  white), settable per player for the session (`SetRedstoneColour`).
  Pins (`PinRedstone`, `UnpinRedstone`, `UnpinAllRedstone`,
  `RedstonePins`; a sneaking use with a stick toggles one,
  `RedstonePinClick`, cancelled so nothing is placed or used) are dropped
  when their block stops being a part and when the view turns off; `light`
  (`debug/view/lightview.go`, 8/24 blocks, every 10 ticks and at once when a block
  change in the region changed light, `Region.LightEdits`, through the
  manager's optional `debugEager`): a number laid flat, fixed yaw, on each
  surface a mob could stand on (registry collision: a full-footprint box,
  top at most 1, under a state with no collision that is not a liquid),
  the light of the block above from `Region.Light`; modes (`SetLightMode`,
  `LightModes`) block (default), sky and max (stored values, before night
  and weather), spawn (the spawner's brightness now: sky less the sky
  darkening, 10 in a thunderstorm, or block light); colours red 0, gold
  1-7, yellow 8-14, green 15, in spawn mode `lightSpawnClass`: red block
  light 0 and brightness under 8 (every hostile: the monster darkness
  check and the 0-7 spawn rule filters), yellow up to 11 (only the
  hostiles that skip that check; zombified piglins take up to 11), green
  over 11; reads only the box in range with `FindBlocksIn`, and the block
  above only for a surface whose next found block is not right above it;
  `spawns` (`debug_spawntrack.go`, 2/6 chunks, every 5 ticks): the natural
  spawner's attempts in the player's region from its `spawnLog` (a
  `spawn.Tracker` set on the region's spawner only while the view or
  stats read it in the last 40 ticks, else nil; a 1024-attempt ring and
  60 one-second buckets, no allocations): a green box and the mob's type
  for 5 s per spawn, a red box with the spawner's reason (and the mob
  tried) for 3 s per refusal, the newest 20; `Player.SpawnStats` (spawns
  per pool over the last minute, mobs in the 9x9 chunks around the player
  against the dimension's caps, top refusal reasons); `redstoneticks`
  (`debug/view/redstone_ticks.go`, 8/24 blocks, every tick; its text is sections of
  the block's merged label): above each circuit part
  that changed in the region's last circuit evaluation its place in the
  order the evaluation changed the parts and its new strength ("3 =15"),
  gold for the producer phase, green for the phase of everything else,
  light purple (a line above, "lock") for a repeater's lock change; from
  `circuit.Ticker.Changes` through `CircuitHooks.Changes`
  (`block/circuit/record.go`: the redstone library's `System.Record`, at most 512
  changes an evaluation, on only while asked in the last 40 region ticks,
  the recorded evaluation then runs on one goroutine with the same result;
  a source set between evaluations, such as a lever, is not listed, what it
  feeds is). While the world runs the last evaluation that changed
  something shows for 20 ticks; while the ticks are frozen only the very
  last evaluation shows, bright when it ran in the tick the world stands
  at and grey when that tick had none (circuits evaluate every other
  tick), so /tick step shows each step's changes. Circuit blocks with a
  block tick waiting get the aqua outline and "in N t" (`EachTickIn`);
  `blockinfo` (`debug/view/blockinfo.go`, 8/32 blocks of reach, every 4 ticks): the
  block looked at (`lookBlock`, else the first block along the look that
  is not air, so liquids count) gets a white outline and a panel (the
  first section of the block's merged label, placed by `panelAt`): name and position, every state and value by name (12 a
  layer, +N more), the second layer's block and states when it is not air
  (waterlogging), sky and block light in the block and in the one above,
  each waiting block tick with its ticks left (both queues, 4 at most; a
  tick for another block than layer 0's names it) and the block entity's
  save in short (`SaveData`, read once a second): its ID, then the
  top-level keys in order without id/x/y/z (12, +N more) with numbers,
  strings cut at 24 bytes with line breaks and § signs taken out, an item
  as "item xN", other compounds as "{N keys}", a list of items as "N
  stacks, M items", other lists as "[N]": nothing inside a compound or a
  list is ever sent, so a container's contents never reach the client
  (Helix's own rule). Name, states and layers are put into text only when
  the block looked at changes; `regions` (`debug/view/regionview.go`, 4/8 chunks,
  every 20 ticks and on entering another chunk): gold walls 32 blocks
  tall wherever a chunk of the player's region meets one that is not
  (`regionCache`), and a panel over the player's chunk, 5 blocks north of
  its middle: region ID, chunks, players (viewers) and entities
  (`Region.Size`), server TPS (`Host.meanTPS`, the mean of every region as
  `Server.TPS`) and region TPS, the region's last and mean tick time in
  ms, a row per part of the tick with last and mean (players; block
  ticks, liquids; mobs, entities; redstone; light; chunk send; network
  send = movement and flush; save; other), and the mean and P95 of every
  region's ticks (`TickTimes`). The parts come from `Region.PhaseTimes`
  (`world/phases.go`): the tick is timed by part already, and a region
  keeps the last 100 ticks' parts (`phaseRecord`, sums kept as it goes,
  no allocations) only while asked in its last 100 ticks, one nil check
  a tick otherwise; liquids run as scheduled block ticks and are not
  timed apart.
  Flat text (`debug/view/flattext.go`): text shapes with their own
  rotation (degrees), no background, front only; lists stay facing text.
  The server program always registers (operators only, `registerToolCommands`) /debug <view> [radius|off], /debug off, /debug list,
  /debug texttest (flat N E S W labels for 10 s), /debug tab
  <tab> (also a dropdown on the view's page), /debug colour
  <producer|consumer|transporter> <colour> (also three dropdowns and pin
  toggles on the Redstone page), /debug pin|unpin [all]|pins, /debug
  light mode <block|sky|max|spawn> (also a dropdown on the Light levels
  page), /debug spawns stats, /debug group <group> [radius] (adds a
  component group to the mobs near you, `Host.AddMobGroupNear`), /debug
  trace (the mob watcher of `actor/player/debug_mob.go`: the looked-at mob, near
  [r], type <id> [r], list, level 1-3, pause, resume, step [n], dump, off;
  `cmd/helix/debugmobscmd.go`, also two pages in the menu), and
  /debug alone opens
  the debug menu; /debug is for operators only (hidden from others and
  answered as unknown), its menu answers are ignored once op is gone, and
  `Player.SetPermission` below the operators' command level turns every
  debug view off (`Player.CommandPermission`). The server program also always registers the
  operator-only /nbt (`cmd/helix/nbtcmd.go`, like /data get:
  `Player.SavedNBT` in `actor/player/entity_savednbt.go` encodes what is looked at,
  held (hand), the looked-at block entity (block) or the player (self)
  exactly as the world saves it; printed as coloured SNBT, an optional
  dot/index path, cut at 50 lines or 6000 characters, `copy` shows it whole
  in a form) and /remove [selector] (`removecmd.go`,
  `Player.RemoveEntity` in `actor/player/player_remove.go`: each kind's own despawn
  removal, no death, drops or experience; fires `EntityRemoveEvent` (command); riders, rides and
  leashes let go with no lead dropped; players skipped).
  Tick rate: `Scheduler.SetTickLength` (min `MinTickLength`, 0.1 ms: 10000 ticks a
  second) changes how
  long a tick is; regions, `CurrentTick` (so scheduled ticks and the time of
  day) and the global loop (weather, sleeping, plugin tasks) follow it, and
  region TPS is capped at that rate (`TickMeter.RateTPS`).
  `Server.SetTickRate`/`TickRate` (`Host.SetTickRate`, `MinTickRate`/`MaxTickRate`).
  Tick freeze, step and sprint (`world/tickstate.go`, Helix's own; BDS has
  none): the scheduler's clock is gated (`TickMode` running, frozen, stepping,
  sprinting; `Scheduler.Freeze`/`Unfreeze`/`Step`/`StopStep`/`Sprint`/
  `StopSprint`/`TickState`/`Frozen`/`Sprinting`), and each simulating part (a
  region, the Host's global loop) owns a `SimGate` and asks
  `Scheduler.Advance` once per tick of its own, which counts that part's
  simulated ticks: a step or sprint of N runs every part exactly N times on
  any number of cores, a part behind catching up one per tick; a new sprint
  starts from the furthest part. Frozen, a region tick still drains its work,
  ticks players, sends chunks and movement and saves, but skips block ticks
  (random, scheduled, block entities, chunk weather, spawning), circuits and
  every entity that is not a player unless `Region.KeepTicking` marked it this
  tick (what a player rides and its riders, `Player.keepRideTicking`); when a
  region's simulation stops its entities are sent zero motion so clients do
  not let them drift (`stillEntities`). `CurrentTick` stands still (so the
  time of day does; clients get the clock as paused), `Region.CurrentTick` is
  the region's own simulated tick, `Region.Simulating`. Running normally a
  region's tick goes up by exactly one per region tick (never repeated, never
  left out: redstone clocks stop otherwise), so it may be up to `maxTickDrift`
  off the world's; further off it jumps, and the ticks waiting in its chunks
  move along (`Region.advance`, `shiftTicks`), as they do when regions merge. A sprint schedules
  regions back to back (`Scheduler.Pace`), ignores freeze while it runs
  (freeze/unfreeze then set what it returns to), reports a `SprintResult`
  (ticks ran, time, `TPS`, `PerTick`) and puts the world back at the tick the
  furthest part reached. `Scheduler.TickTimes`: mean, P50, P95, P99 over a
  lock-free ring of the last 100 simulated region tick times, no allocations.
  `actor/player/host_tickstate.go`: `Host.FreezeTicks`/`UnfreezeTicks`/`StepTicks`/
  `StopStepTicks`/`SprintTicks`/`StopSprintTicks`/`TickState`/`TickTimes`
  (the same on `Server`) fire the cancellable `TickStateEvent`
  (`OnTickState`; `ErrTickStateCancelled`) first; frozen, the global loop skips
  sleeping and the weather (plugin tasks run on); `Host.TellOperators`. Not
  saved: a restart runs normally at 20. The server program always registers
  the operator-only /tick (`cmd/helix/tickcmd.go`): query, rate
  <1-10000>, freeze, unfreeze, step [time|stop], sprint <time|stop>, a time
  being ticks (20, 20t), seconds (5s) or days (1d); every change is answered
  to the runner and shown to the operators online; the debug menu's Ticks page
  (`tickmenu.go`) runs the same code.
  Generators: `Flat`
  (level.dat's layers), `Empty`, any `Generator`; a `ColumnGenerator` also
  hands over block entities, a `Spawner` answers the spawn height.
- `world/generator`: the world types `Config.WorldType` picks by name (`Types`,
  `Default`: vanilla, flat, void; plugins add their own `Type`). `Vanilla`
  is worldgen's 1.26.60 overworld built over the registry's own states
  (`blocks.New`), so its indices are Helix state IDs; block tags and
  translucency come from the registry (`Blocks.Tags`, `Properties.Translucency`).
  `Nether` and `End` (dimensions.go) are worldgen's Nether and End the same way;
  `End.ExitPortal` hands the engine the podium shape, which generation never places.
- `actor/player/portal_trip.go`: items, orbs, TNT, boats and minecarts in portals (`stepPortal`).
- `game/portal`: nether portal frames (BDS's PortalShape), lighting and breaking (`Ticker`
  wraps the fire ticker for neighbour changes), the `portals` level key records, finding
  or building an arrival portal (`Portals.Find`, `Make`), the End's arrival platform and
  the end portal frame ring, opened by its last eye and taken down when a frame goes
  (`Portals.FrameRemoved`, called through `world.Config.BlockRemoved`, SetBlock's hook for a
  block replaced by another kind). `game/endfight` (`Fight`, `fight.go`) builds the End's exit portal on the first
  arrival and keeps the dragon fight's `Gateways` list (BDS's shuffle of the 20 ring
  places from the level seed); `Server.SpawnEndGateway` opens the next ring gateway
  (radius 96, height 75) with its outer partner. The dragon fight: the first arrival spawns the
  ender dragon at (0, 128, 0) (`DragonSpawned`); its death (`player.Config.OnDragonDeath`) opens the
  exit portal, opens the next ring gateway, places the egg on the first kill (`PreviouslyKilled`)
  and drops 12000 experience, 500 after. The dragon itself is `actor/mob/dragon.go` (what it does to
  the world and the mobs) over the package `actor/mob/dragon` (`graph.go`: the node graph and A* path, `flight.go`: its flight, look and
  sounds, `parts.go`: the boxes of its parts and the blocks it flies through, `hits.go`: its hits, healing crystals and experience) with
  `actor/player/mob_dragon.go` as its engine side (crystal lookup, wing push, breath cloud). The dragon
  ticks wherever it is, as BDS's global actor, and while it lives the fight keeps the chunks within
  96 blocks of the origin loaded (`Fight.area`), so it flies while the players stand on the
  platform. `actor/player/mob_boss.go` is the boss bar of the wither and the dragon (purple, 125 blocks, offered every second to each player in range whose client has not registered for it, whether or not the client has the dragon, and kept for a registered player while it is in range; a registered player whose client no longer has the boss (it left their view) counts as unregistered, so the bar is offered again and comes back once the boss is back in view; BossEvent packets a client sends (register, unregister, query) are handled as BDS does, so a client that dropped the bar is offered it again,
  empty while it dies, a sliver on its last flight). Killed in a fight it keeps 1 health and its death goal flies it to within
  10 blocks of the exit portal first; /kill takes it to 0 where it is, as BDS, so it dies there.
  The dying dragon stays in place for 200 ticks and drops its experience there in ten bursts
  plus a last fifth (`actor/player/mob_boss.go` dragonDeathTick). The server never moves it up, as BDS:
  after a fight the clients rise it themselves (death event at the last hit, dragon death
  animation event at the podium, no health 0 attribute); after /kill they do not (health 0).
  `game/endfight/respawn.go` respawns it as BDS: after a kill, a crystal placed in the End checks for one on
  each side of the exit portal's bedrock ring; with four, the portal closes (`IsRespawning`), the
  beams point up, every pillar is cleared, blown up and built again (worldgen `End.Spike`) with an
  invulnerable crystal, then a new dragon appears and the four crystals blow up; breaking one of
  them stops it and reopens the portal. It runs on the global tick (`Fight.Tick`), each step on the
  region of the chunk it touches; crystal calls are `actor/player/end_crystal_fight.go`.
  `game/endfight/portal.go`: after a kill, every 100 global ticks with a player within 200 blocks of the
  End's origin, the loaded chunks 8 around chunk 0, 0 are searched for an end portal block
  (`Region.ChunkHasBlock`); with none left the exit portal is built again, open, as BDS. Every build of the portal
  (`setExitPortal`) writes all its blocks first and updates neighbours after, so its torches are
  replaced without dropping.
- `server/config`: `properties.go`: `Properties` (behind `Config.LoadProperties`), `settings.go`: the keys (`Key`) and
  the one table of settings that both reads and writes the file (a new setting is one entry there), the server settings file in
  BDS's server.properties format (`level-type`, `level-type-options` are
  Helix's own keys; `mob-spawning`, `Config.MobSpawning`, off by default, keeps mobs from spawning on their own whatever the world's domobspawning says; `achievements`, `Config.Achievements`, off by default and not in the written template, tells clients that achievements are on and starts the world with its cheats off whatever `allow-cheats` says (`world/level/achievements.go`: a new world is made survival instead of creative; a world last saved with cheats or a creative one gives none for good, kept as hasBeenLoadedInCreative in level.dat, but one that lost them and was last opened before 1.26.60 gets them back if it is no flat world, has no cheats, experiments or behaviour packs, is no editor project and does not make everyone an operator, as BDS; turning cheats on while running stops them until cheats are off again, and for good at the next start); `server-port` sets the RakNet port and the NetherNet signaling port together, so several servers can share a machine); cmd/helix reads it (`-config`), flags given on the
  command line win.
- `config.go`: `Setup`, the one boot builder: the registry's `Setup` plus
  `Player`, the player package's Setup. Vanilla registers through both
  first, then `Config.Setup`.
- `actor/player` (package): everything a player is and does, one file per job.
  `host.go`: the `Host` the server builds once the world is open
  (`NewHost`, from the frozen player Setup); it admits players
  (`Admit`, with the duplicate and full checks on the global owner),
  finds and broadcasts to them, and disconnects and saves them on
  `Close`. `player_tablist.go`: the global owner (RFC 0002), one goroutine at 20
  TPS that owns the player list and publishes a copy for readers.
  `event_join.go`: `OnJoin` and `OnQuit` on the global owner, and the
  messages BDS 1.26.60 sends: `JoinMessage` to everyone but the joining
  player once it is on the list, `QuitMessage` to everyone left; listeners
  change or hide them (`test/debug/sim/joinquit_test.go` with real bots).
  `setup.go`: the packet handler table: `Handle[T]` replaces the handler
  of a packet type, `WrapHandle[T]` wraps it; system hooks (`Movement`,
  `WrapMovement`) swap one vanilla system without rewriting the packet;
  frozen into a slice indexed by packet ID. `player_input.go`: each player's
  ordered input queue (network goroutine to region tick, bounded, two
  swapped buffers), drained in the region's player input phase through
  the frozen handlers; vanilla's PlayerAuthInput handler hands movement
  to the movement hook; after a MovePlayer teleport its input is skipped until the client
  acknowledges it (InputFlagHandledTeleport, or 40 inputs at most: `player_teleport.go`, Helix's
  own rule), so input sent before the teleport does not pull the player back. `player_join.go`: the join in BDS's order and the read
  loop. `player_send.go`: every packet to a player goes through `send` /
  `sendNow`, which check the write and log the first failure (a closed
  connection at debug level). `data.go`: the player's BDS data, loaded
  and saved; a player saved dead joins alive at its respawn point (`reviveOnJoin`). `player_view.go`: what other players see (AddPlayer, MovePlayer)
  and the synched actor data BDS sends a joining player about itself
  (gravity, collision, hitbox), which the client's physics run on.
  `player_zones.go`: the chunks published around the player. `container_window.go`:
  the player's window (BDS's window ID counter, `showWindow`, `closeWindow`), opening the inventory
  (Interact) and ContainerClose as BDS answers them, and the container events (`OnContainerOpen`,
  `OnContainerClose`, `OnContainerItem`). Every window opens through `mayOpen` and `showWindow`. A close
  the server sends itself carries the open window's own type (`closeType`), or the client leaves the
  window up; a container pushed by a piston or broken closes its viewers' windows
  (`test/debug/sim/pistoncontainer_test.go`).
  `container_windowleave.go`: screens whose items are in the player's UI slots (stations, trades) close when the
  block or trader is gone or too far (`tickStation`), and what is left in the UI slots of any closed window
  goes back to the player (`tickUIReturn`): Helix's own rules, beyond BDS.
  `player.go`: `Player` = session (connection, identity, skin) + entity +
  saved data. Joins in BDS's order as far as built (PlayerList broadcast,
  StartGame, registry packets, full PlayerList), shows players to each
  other with AddPlayer and MovePlayer, and saves Pos, Rotation,
  DimensionId and UniqueID back into the player's BDS data on leave.
  Entity unique IDs come from one counter as BDS's level hands them out
  (`Host.newUniqueID`): level.dat's worldStartCount in the high 32 bits (-1
  for a new world, one less saved each start, `world/open`), a count of every
  new entity in the low ones; a player without saved data gets one after
  its data loads, saved entities keep theirs.
  `player_abilities.go`: BDS's layered abilities (custom cache, base and spectator layers),
  permission levels and the per-game-mode rules, read from and saved in
  the player's BDS data; `attributes.go`: BDS's 17 player attributes in
  its join order, each an `entity/attribute` instance (base, range,
  modifiers, value worked out only when they change); `effects.go`
  `applyEffectModifiers` puts each effect's modifiers on under its UUID
  (BDS's for Speed, Slowness, Health Boost, Strength and Weakness on attack
  damage, which only the Attack hooks turn into damage) and takes them off
  when it goes, sending only attributes whose value or maximum moved;
  `combat_armormods.go`: Soul Speed's movement modifier on soul sand and soul soil
  (each tick the wearer moves, 4% boot wear) and armour knockback
  resistance modifiers ("knockback_modifier_<slot>", MD5 name UUID, amount
  from helix-data's item_combat armour knockback) for players and mobs;
  `player_attrsave.go`: BDS's "Attributes" entry for mobs and players (Name, Base,
  DefaultMin, DefaultMax, Min, Max, Current, Modifiers with Name, Amount,
  Operation, Operand, UUIDMost, UUIDLeast) and its load rules. The killer's
  luck counts in a mob's death loot (`mob_equip.go`) as in fishing. `SetGameMode` sends what BDS sends: UpdatePlayerGameType to all, then the abilities.
  `item_stack.go` (network IDs and copies of `game/item` stacks), `container_player_items.go`, `container_request.go` (the debug log's text of a refused request: `debug_stack_request.go`): the server-held items
  (BDS's saved format) and BDS's checks on stack
  requests (take, place, swap, destroy, creative items), applied all or
  nothing on a copy. The client's view of its items is never read back. Book pages are sent only
  with books in the player's own slots, never in other windows, other players' hands, items on the
  ground or inside another item, a shulker box's or a bundle's, at any depth (`game/item/network.go`:
  `networkTag`, `NetworkShown`), and a book a request puts in
  the player's own slots is sent again whole: Helix's own rule, so a chest of shulker boxes of full
  books is not one packet of 28 MB. A book edit is ignored when a page is over 4096 bytes or the
  photo name, title, author or XUID is over 256 bytes (`actor/player/item_book.go`; Helix's own rule, BDS has
  no limit). An item's nested `Items` (a shulker box's contents) is kept as an `nbt.Raw`, encoded
  bytes the collector never scans (`game/item/contents.go`). Contents of 16 KB or more go further
  (the same file, Helix's own rule): an `item.Contents` whose bytes the background
  `item.Writer` moves into the world's `items.hx` records (`HostConfig.Items`, hxdb), keyed by SHA-256;
  the item then keeps only a reference and the items as shown (no pages), saves write the
  `helix:items` reference, and nothing reads the contents while the item lies, moves or is
  shown. Items on the ground, picked-up items and chest items read back from disk are handed to
  the writer. A box placed from such an item stays cold on that reference (`actor/player/player_held_chest.go`)
  until it is opened or a hopper uses it, and breaking it unopened gives the item the same
  reference. Every holder loads items through `Host.loadedItem` (or offloads them itself:
  players, mobs, items on the ground), so chests, barrels, boxes, machines, furnaces, carts,
  boats, frames, shelves, bookshelves, pots, campfires, lecterns and inventories all keep only
  references. Block entities that show items (frames, shelves, chiseled bookshelves, decorated
  pots, campfires, suspicious blocks) send them as `ItemStack.shownNBT`: no book pages, a box's
  items without pages; lecterns send their book whole, which the client reads. A book's
  `pages` of 16 KB or more go the same way (a holder under `pages`, saved as `helix:pages`) and
  are read back only where they are used: the book sent to the player's own slots, a book edit
  (ignored if they cannot be read), a lectern's page count and its network data.
  Records no reference uses are not removed yet. What one shulker box or one bundle holds
  is capped at 2 MB saved (`heldMaxBytes`, `actor/player/host_holdlimit.go`): an item that would take it over
  is refused, by request or hopper, so every holder of items holds at most its slots times that
  (Helix's own rule; BDS takes any amount). A refused request resends
  all the player's slots (Helix's own rule, beyond BDS) so a client out of step recovers.
  `game/container/inventory.go`: the `Inventory` every set of slots is reached through, the kinds of container, and the only code
  that writes InventorySlot and InventoryContent, through the per-player view (`OnInventoryView`,
  `Inventory.SetView`). It knows no player: `container_inventory.go` tells it who looks (`slotServer`, the holders).
  Tests: `test/game/container`. Packets written in many places have one wrapper each so a protocol change is
  made once: `sound.go` (`playSound`, `soundEvent`, `blockSound`), `entity_data.go` (`actorData`,
  `actorEvent`), `player_send.go` (`blockPos`, own-slot sends). Add to these rather than writing those
  packets by hand.
  `item_drop.go`: drops from stack requests and the legacy transaction, stricter
  than BDS: client items are compared, never kept (lead's decision, core
  architecture, not anti-cheat). `Give`, pick-up and held item updates.
  `item_actor.go`: item entities with BDS 1.26.60's tick (`DropItem`, `PickUp`
  systems), saved with their chunk in BDS's format. World gained
  `EntityConfig.Owner`, `Region.AppendEntitiesIn`, and for saving `EntityConfig.Save`
  and `Dimension.SetEntityLoader` (saved entities nothing takes, such as mobs, stay
  in the chunk's data untouched). `item_view.go`: the plugin API on an item:
  `SetVisibility` (per player; refused players get no packets and cannot pick it
  up), `SetView` (per player name and shown item, server unchanged), `SetStack`
  (the real item), `SetLifetime` and the server-wide `Host.SetItemLifetime`,
  events `OnItemDrop`, `OnItemLoad`. Rules are not saved; items with a
  visibility rule or a different lifetime never merge, a view does not stop a merge. Packets about an entity go through `Entity.Send`,
  which reaches only those who see it, never `Region.Broadcast`; the world's
  `EntityConfig.VisibleTo` and `SpawnFor` work for any entity.
  Armour and offhand take the items BDS allows (registry `Wearable`,
  `ArmorSlot`, `Offhand`, from the item_equipment table of helix-data's `items.json`).
  `game/crafting` (package): the recipes by network ID from the `CraftingData` packet and BDS's fit rule; knows nothing
  of players. `actor/player/container_craft.go`: the crafting table's window and the craft actions of a stack request (`OnCraft`), and recipes whose result takes over an item's data (`keepData`). `actor/player/container_craftspecial.go`: BDS's special recipes for hand and crafter (`craftSpecial`, `gridRecipeOf`: fireworks, banner copies and patterns, book copies). `actor/player/item_recipeunlock.go`: the recipes a player unlocked for its recipe book (by `game/crafting/unlock.go`'s table: items, water, many items), saved, sent and changed by `/recipe` (`command/vanilla/recipe.go`).
  `actor/player/container_smith.go`: the smithing table's action, upgrades and armour trims (`OnSmith`; registry `Trims`, helix-data's trim table of `items.json`); `server/registry/smithing.go`: `EditSmithing` and `Smithing`, the
  plugin API over the recipes (clear, remove, change, for an item), boot or live; `server/registry/recipes.go`: `EditRecipes` and
  `Recipes`, the same for shaped and shapeless recipes of every block. `block/attach/`: torches, lanterns and ladders: which faces of each block hold things (helix-data `blocks.json` (support)), where they may go, which way they face, and falling off when the holder goes. A torch (not the soul torch), banner, item frame or button set without a holder looks for one a tick later and breaks, however it was set (`Ticker.Placed`); other blocks stay until something changes. Crystal clusters (amethyst clusters and buds, ice crystals) need the face they grow from to hold things (and no dirt path below when placed) and break when it goes. `actor/player/item_recipes.go`: `Player.EditRecipes`, rules taking recipes from one player, applied to its packet and checked on every craft. `-testcmds` adds /smithtest and /recipetest.
  `block_slab.go`: a slab put onto a single slab of its kind (the clicked one's open half, or one on the side clicked) makes the double slab, as BDS (`newDoubleSlabs`: every double slab by its single one). `block_breaking.go`, `block_placing.go`, `block_mining.go`, `host_systems_vanilla.go`, `event.go`:
  block breaking and placing as BDS 1.26.60 does them (research notes are
  private). PlayerAuthInput's block actions run before movement, in BDS's
  order (server-authoritative breaking: crack LevelEvents, reach 6.7 / 12
  to the block corner, progress per input tick, break at 0.99999, the
  resend of four blocks after a refused prediction; in creative and for
  blocks with no break time the block breaks as soon as breaking starts, as
  BDS's GameMode start does; after a block breaks, breaking stays on at that
  position, with a 250 ms cooldown before the next block makes progress; one
  extra beyond BDS as read so far: LevelEvent 3602 when the break rate changes,
  so the crack keeps up after landing; and, beyond BDS, the crack is tracked on
  the block it was last started on, so a start or continue on another block,
  an abort, a stop, death, leaving, a dimension or game mode change stop it
  there and a fast sweep leaves no cracks behind). Every step is a hook
  in `Setup.Systems()` (BreakStart, BreakTime, ToolSpeed, BreakTick,
  BreakFinish, PlaceState, PlaceCheck, Place) to replace or wrap. The
  break speed is assembled from parts that can each be changed:
  the tool rule (helix-data's mining table), each enchantment's
  `ToolSpeed` (Efficiency) and `Underwater` (Aqua Affinity), each
  effect's `BreakSpeed` (Haste, Conduit Power, Mining Fatigue, on the
  speed only as BDS 1.26.70) and `BreakRate` (no vanilla user), and the player's `SetBreakSpeed`
  and `SetReachScale`. Enchantments and effects are registered entries
  (`RegisterEnchantment`, `RegisterEffect`). Per-block behaviour is set
  with `SetBlockBehaviour` (optional interfaces: `PlacementStater`,
  which wins over vanilla's placement; vanilla's is `block/place`:
  BDS's placement traits and getPlacementBlock rules per block from
  helix-data's `blocks.json` (placement); `item_bucket.go` pours water and lava,
  `Replaceable`; without one, a block is built over if it carries BDS's
  replaceable component, from helix-data's break_place table of `items.json`). Held
  tools wear by BDS's rule per item from the same table (the `Wear`
  hook; Unbreaking is the enchantment's `DamageChance`), and break with
  the break sound. Effects count down each tick and are removed when
  they run out. `player_move_state.go`, `fall.go`, `player_hunger.go`, `combat_health.go`:
  the movement states (sneak, sprint, swim, glide, crawl) from the
  client's start and stop input flags (BDS decides them in its own
  simulation, which belongs to the anti-cheat module), shown to others
  as actor flags; after each movement BDS's fall distance (cleared in
  water, on climbable blocks, gliding, slow falling) and fall damage, and
  BDS's exhaustion for moving, jumping, mining and damage (values from
  the player definition), burning saturation then hunger. `combat_health.go`: BDS's hurt (armour and toughness, armour
  enchantments, each effect's `Resist`, 10 hurt ticks letting through only what is above the last hurt, absorption,
  armour wear). `player_hunger.go` also has the food tick: regaining health and starving. `combat_attack.go`: players hitting players
  (BDS's checks, damage from the attribute, item, enchantments and effects, critical hits, knockback, item wear, arm
  swing relay); numbers from helix-data's item_combat table of `items.json`. `combat_shield.go`: BDS's shield (`ShieldUp`, `ShieldBlock`, `OnPlayerBlock`, actor flags in the second set), `combat_totem.go`: its totem (`Totem`, `OnPlayerTotem`, asked before health reaches 0 so those who see the player never see it dead), `combat_armoruse.go`: using armour swaps it with what is worn (`EquipArmor`, `OnArmorEquip`). Effects (`game/effect/` holds the list, BDS's merge and countdown, save format and visible effects data, shared by players and mobs; `actor/player/effect.go`, `actor/player/effect_vanilla.go`): all 38 of BDS 1.26.60's effects registered (ID, name, harmful, colour); hooks `Added`, `Removed`, `Tick`, `Apply` (instant), `Died`, `Hurt`, `Modifiers` (attribute modifiers on value or maximum: Speed, Slowness, Health Boost); `GiveEffect` merges as BDS's StoredEffects (stronger takes over, weaker longer one waits), `EffectInfinite`, `ApplyInstantEffect` (splash scale), `ClearEffects`; saved as BDS's ActiveEffects; Invisibility flag and the visible effects actor data. `command/vanilla/effect.go` is /effect: players and, as BDS, any picked entity (mobs through `actor/player/effect.go`, other entities fail with notAMob). Potions (`actor/player/effect_potion.go`, `actor/player/effect_potioncloud.go`): BDS 1.26.60's 49 potions by ID (the item's meta; `RegisterPotion`, `Host.Potion`), drinking (32 ticks, effects, glass bottle), splash potions (thrown_potion_effect: effects on players within 4 blocks, scaled by distance; douse_fire for water) and lingering potions (spawn_aoe_cloud: `AreaEffectCloud`, shrinking to nothing over its life, saved with its chunk as BDS saves it; other projectiles' spawn_aoe_cloud, the dragon fireball's harming cloud, takes the definition's potion and is owned by the shooter, `effectCloud`). Mobs have effects too (`actor/mob/effects.go`: the list, goal hooks HasEffect/EffectAmplifier/AddEffect/RemoveAllEffects/drink_potion, state components through `mob.EffectHooks`; `actor/player/mob_effects.go`: giving through BDS's canBeAffected (alive, Mob actor type, undead family kept from Regeneration and Poison, mob_effect_immunity, class rules for the wither, dragon, spiders and Skeleton variant 1), ticking (`Effect.MobTick`/`MobApply`/`MobAdded`/`MobRemoved`: regeneration, poison, wither, instant health and damage swapped for undead actor types), Speed/Slowness, Health Boost on the health maximum, Absorption (saved attribute, taken last after Resistance, effect removed when used up, as for players), Invisibility, Strength/Weakness on their melee damage, Resistance after armour, the death and hurt effects (`MobDied`/`MobHurt`: wind charged, weaving, oozing, infested, sharing `effectSite` with players), saving; splash potions and lingering clouds reach mobs; the melee goals' hit gives minecraft:attack's effect_name unless a shield blocks it, `EffectHooks.MeleeEffect`). `item_food.go`: items used in the air, so far foods, read from each
  item's own data. `item_bucket.go` fills and pours; `world.Region.SetBlock` keeps a water source in the second layer of a block
  that can hold it. All are `Systems` hooks (MoveFlags, Jump, Fall, FallDamage, MoveCost, Hurt, TakeHit, HitParts, Exhaust,
  FoodTick, Attack, AttackParts, Knockback, UseItem, FoodOf, Eat), with events `OnHit`,
  `OnItemUse`, `OnItemEat`. `combat_hit.go`: every hurt is a `Hit` of parts (Bonuses, Reductions, After; each
  `Off` or `Scale`d, plus `PartCustom`), built by AttackParts/HitParts, changed in one `OnHit`, resolved in
  BDS's order; a mob's hurt of a player scales with the difficulty (`PartDifficulty`, `DamageSource.Mob`); a mob's melee push uses its `minecraft:apply_knockback_rules` preset as BDS (`actor/mob/hurt.go`, `actor/player/mob_weapon.go` `hitKnockback`: the drowned pushes a target down only while the target's feet and head are in non-air blocks); a melee hit's target is a `Living`, so Smite, Bane of Arthropods, Impaling and the weapon's after-attack enchantments (`PartAfterAttack`) also work on mobs; `Player.EditEnchantment` gives one player its own copy of an enchantment. `player_elytra.go`: gliding (`Systems.StartGlide`, `GlideTick`, `GlideCrash`, `OnGlide`): BDS's start and stop rules, elytra wear, wall crashes. `item_firework.go`: firework rockets (`FireworkRocket`, `Host.LaunchFirework`, `Systems.Firework`, `OnFirework`): use while gliding (glide boost by `MovementEffect`), use on a block, dispensers, the explosion's particles and damage. `portal.go`: the player's portal time and cooldowns, moving between dimensions (ChangeDimension), arriving at a found or built portal, eyes of ender in end portal frames, lighting nether portals. `item_endereye.go`: throwing an eye of ender (its use and its tick, as BDS): it flies to the stronghold `world.Dimension.EnderEyeTarget` finds (only the overworld generator has one, through worldgen's `EnderEyeTarget`), then after 80 ticks drops 4 times in 5 or shatters. Ender pearls play LevelEvent 1032 where the player left and arrived. `host_tuning.go`: every number of hunger, health, armour, falling and knockback as a `Tune`, read in three levels: the
  player's own (`Player.SetTuning`, `ClearTuning`, `ClearAllTuning`; not saved), the server's while running (the same on `Host`
  and `Server`), the default (vanilla's, or `Setup.SetTuning`). Vanilla's systems read `Player.Tuning` instead of constants; a new
  number of these systems gets a Tune too. `-testcmds` adds /tune. `combat_death.go`: BDS's death (`Die`: items thrown unless
  `keepinventory`, death event and message) and its Respawn packet sequence
  (`Respawn`), the search around the world spawn in `game/respawn/respawn.go` (grid search over the spawnradius, then the 16-block climbing fallback and the spawn itself, as BDS; only a survival player not flying is moved down onto the ground there, others keep the Y; leaves stop the fallback's walk down and reject the place; a bed respawn starts at the place saved when the spawn was set, as it is, so blocks built there since are climbed and a tower there puts the player on top of it; only a saved place that is the bed block itself gets a place to get up beside the bed (no room: the block above it), saved in its stead; that place is checked as any respawn point with the same fallback around it, so a place to get up on leaves is left for a column within 16 blocks, and that climbing search never moves the player down); on respawn the player is spawned again for everyone who sees it (`world.Entity.Respawn`: RemoveActor and fresh spawn packets), since their clients still hold the dead body. Events: `OnBlockBreak`, `OnBlockPlace` (cancellable),
  on the minimal event core (named priorities, registration order, no
  allocation without listeners, panics recovered per plugin). Block
  changes, and any packet given to `Region.Broadcast`, reach every
  player whose client has the chunk, in other regions too.
- `plugin.go` (`AnyPlugin`, the embedded `Plugin`, `Plugins`;
  Helix's own plugins come first, and a server plugin of the same name takes
  one's place), `plugin.go` (Helix's own plugins: so far "chat"),
  `server/plugin/manager` behind `Plugins` (`order.go`: `Info`, dependency order;
  `plugins.go`: set up, enable, disable, `PanicLimit`, what each allocates), `command/vanilla/plugins.go`
  (`/plugins`).
  Plugins come in through `Config.Plugins`.
- `server/plugin`: an `Owner` per plugin ("minecraft" and "server" too): on or off,
  panics, sampled time; `MeasureAllocs` credits Go's heap profile to plugins.
  `actor/player/host_events.go` calls only enabled plugins' listeners and allocates nothing
  (`BenchmarkEventFire`: 50 plugins with 50 listeners each). Every `On...`
  registration takes `ListenOption`s after the priority; `IgnoreCancelled()`
  skips a listener once an earlier one cancelled the event (checked at its
  turn, so an uncancel brings it back; `test/actor/player/event_listen_option_test.go`).
  Listener modes (`event.go`, RFC 0005): default listeners run where the
  event fires; scoped ones (`InDimension`, `InArea`) only for `Located`
  events in their places (`host_event_where.go`: each built-in event's `Where`,
  read only from what is safe anywhere, and the slices a Global copy gets
  of its own); `Global()` ones on the global owner, through one
  `globalQueue` per server that keeps the order across every kind of event
  without allocating (two lists of copies per event, swapped each run).
  `host_customevent.go`: `NewEvent`, `Listen`, `Event.Fire` and `Event.Has`,
  events declared outside the package, kept per server by id.
  Every built-in event's list is declared once, in `host_systems_vanilla.go`'s
  `eventLists`, which the open Setup and the frozen gameplay share;
  `addListener` records each list it starts, and the freeze sorts exactly
  those (`actor/player/event_lists_test.go` fires every `On...` once);
  `actor/player/player_hook.go`
  does the same for packet, movement and think handlers.
- `server/task`: the plugins' scheduler (`Plugin.Tasks`, `ForPlayer`, `ForRegion`),
  run by the global owner's tick.
- `server/playerlist`: what the lists of players in the server folder share: the JSON file with
  its atomic save and kept faulty entries (`Store`), who an entry is for and which identities to trust.
- `server/allowlist`: BDS's allowlist.json (`Config.Allowlist`, `allow-list`; `Config.AllowlistFile`): who may
  join while it is on, asked by the login step `network.StepAllowlist`; entries with ignoresPlayerLimit
  join a full server. `/allowlist` is the console's (`command/vanilla/allowlist.go`).
- `server/network/packetlimitfile.go`: BDS's packetlimitconfig.json (`Config.PacketLimitsFile`), read at the
  start and on `/reloadpacketlimitconfig`; its groups stand in for `PacketLimits.Groups`.
- `server/ops`: the operator list, BDS's permissions.json (`Config.OperatorsFile`, `ops.FileName`
  in the server folder): a JSON list of `{"permission": "operator", "name": "...", "xuid": "..."}`,
  BDS's entry with Helix's `name` beside it; permission is visitor, member, operator or custom
  (the player keeps the custom abilities of its own saved data). An entry
  with an XUID matches only that XUID; a name-only entry is bound (`List.Bind`, under the list's
  lock, so of two same-name joins only the first binds) to the first player Xbox Live vouched
  for who joins with that name, its XUID saved, the name kept as a label updated on join. With
  online mode off (`Config.Trusted` false) or an unauthenticated login nothing matches or binds
  and a start-up warning says so. Saves are atomic (temp file, sync, rename); a file that does
  not read keeps the last good list and is not overwritten; invalid entries are logged, skipped
  and written back as they were. `Reload`, `ReloadIfChanged` (one stat, from the server's
  periodic goroutine every 256 ticks), `Add`, `Remove`, `List`, `Lookup`, `IsOperator`,
  `OnChange`. `Server.Operators()` returns it; `actor/player/player_operators.go` wires it to the players:
  `joinPermission` at join (an operator or custom player the list does not name joins as a
  member, and saved abilities and command level never outrank the level), `Host.operatorsChanged` gives online players their
  new level on their region (`SetPermission`, which resends abilities and the command list and
  stops debug views), `PermissionEvent` (`OnPermission`, fired after the
  level changed), `Player.Authenticated`, the console's `ConsoleSource` (Owner level,
  `Host.RunConsole`, `Server.RunCommand`; `cmd/helix/console.go` reads stdin) and
  `SourceHost`. `command/vanilla/op.go`: BDS's /op and /deop (Admin level, its messages; players online only) and the console's /permission reload|list|set. Tests: `server/ops/ops_test.go`.
- `actor/player/player_permission_levels.go`: changing a player's permissions: the permission screen's
  `RequestPermissions` (`handleRequestPermissions`: only a sender with the operator commands
  ability may, whatever the packet claims; anything else changes nothing), `SetPermission`,
  `SetCustomAbilities` with an `AbilitySet`, `GivePermission` (also writes the operator list),
  `Permission`, `PermissionAbilities` and the cancellable `PermissionChangeEvent`
  (`OnPermissionChange`). The last custom set is kept in `AbilityLayerCustomCache` while online.
- `server/chat`: Helix's chat, one of its own plugins on the public API only ("chat"
  in `/plugins`, added by `plugin.go`): a player's chat message goes to the
  global owner, where the `chat.Chat` event fires (`OnChat`; listeners change
  `Message`, `Recipients` and `Format`, or cancel), then to its recipients.
  `Send` sends one from a player. Tested by `test/debug/sim/chat_test.go`.
- `debug/sim`: the load test harness (PRIORITIES item L). `Start` runs a real `helix.Server`
  (flat world by default, temporary folder, offline) with a square held loaded and ticking
  by a ticket; a `Scenario` adds one kind of load (`Start` once, `Tick` every 50 ms for
  loads that end by themselves) or bots (`Bot`, n bots each on its own 50 ms client tick).
  Bots (`bot.go`) log in like vanilla clients over `network.Memory` (the in-process
  transport, given to the server through `Config.Transports`), decode only the packets
  they need (a test names more with `NewBot`'s record IDs and reads them back with
  `Bot.Received`), and time each block action until its block update arrives. `Run`/`Sweep`
  warm up, measure through the world's tick observer (`Dimension.SetTickObserver`,
  `TickStats`, the `Phase` constants) and runtime/metrics, and give a `Report` (region
  tick median/p99/worst, late ticks, time per phase, cost per unit, allocations per tick,
  GC CPU share, live heap, action delays, moves seen per bot). Scenarios: idle, items,
  tnt, falling, fireworks, mobs, clouds, redstone (observer clocks), players, breakers,
  miners, explorers (vanilla terrain: generation, saving, reloading). A mechanic that
  can lag a server gets a scenario here. `cmd/sim` runs them and prints a table (`-json`,
  `-log`, `-memprofile`). Region ticks are timed with `world/clock*.go`'s fine clock:
  Go's own clock moves in 0.5 ms steps on Windows.
- Packet path: the movement fan-out (`Region.encodeOutbox`) encodes each move once per
  tick with a `packet.RawWriter` and every player whose connection takes raw bytes
  (`Viewer.SetRaw`, `network.Conn.RawOK`: latest version, no packet-out hook) gets the
  same bytes; the others get the packet. PlayerAuthInput structs are reused: the
  connection reads into released ones, and the region tick releases each packet after
  its handler (`Player.releasePacket`), so a handler must not keep a packet.
- `cmd/helix`: the server program. `-memwatch-dir` (default `memwatch`, empty turns it off) runs `debug/memwatch`: every 30 s it reads the live heap, heap objects, goroutines and GC cycles, logs each 5-minute window's floor (lowest value) at info, warns when the heap or goroutine floor rises 3 windows in a row, and writes heap and goroutine profiles into the folder then and whenever the live heap passes 1 GiB (doubling each time). `-tick-distance` sets `Config.TickDistance`. `-trace Interact,ItemStackRequest` logs only those packets, whole, both ways, at info level (`Config.TracePackets`, `actor/player/debug_mob.go`), for in-game testing without `-debug`'s noise; PlayerAuthInput only when its input flags change. `-log-file` also writes the log to a file. `-testcmds` adds a stand-in /gamemode
  (and /gm), listed to the client with an AvailableCommands packet on its
  first input, for in-game testing until commands are designed, a countdown
  name tag over dropped items through an item view, and /itemtest to try the
  item API (private drops, lifetimes per player's drops and server-wide).
- `game/enchant`: the rules of enchanting without a player: which enchantments go together, a table's costs, options and draw, bookshelves, what enchantments are worth on an anvil, and `Rules` (what is read about items and blocks); tests in `test/game/enchant`. `gameplay.book` asks it with the registered enchantments.
- `actor/player/item_enchant.go`: `Enchantment` (every vanilla one from helix-data's enchantments table of `items.json`, on the struct plugins use; a table swapped whole for `Host.EditEnchantment`, `SetEnchantment`, `RemoveEnchantment`; read through `gameplay.enchant`), BDS's add rule (one activation list compared, same level goes one up), rules on `Setup` and `Host` (`SetItemEnchantable`, `SetItemRepair`, `SetEnchantPathBlock`, `SetEnchantBookshelf`, `SetEnchantMaterial`). Nothing reads a vanilla ID: flags on the entry (`Knockback`, `SilkTouch`, `Fortune`, `StaysWorn`, `VanishesOnDeath`, `Curse`, `Mends`), so a removed enchantment does nothing. `Systems.EnchantRequire` decides level and lapis; when it differs from what the client takes, the lapis slot is settled after the request and resent. `actor/player/container_enchanttable.go`: BDS's Random (MT19937), seed, bookshelves, costs and draw, the table's window and action (`Systems.EnchantOptions`, `OnEnchantOptions`, `OnEnchant`, `Host.EnchantItem` for later loot). `actor/player/container_anvil.go`: anvil (`Systems.Anvil`, `OnAnvil`; `Systems.AnvilWear` and `TuneAnvilWearChance` for its wear) and grindstone (`Systems.Grindstone`, `OnGrindstone`) worked out by the server alone, BDS's repairable component rules read from the item registry, and Mending. A craft's level, seed and experience changes wait in `craftState.after` until the whole request passes. `-testcmds` adds /enchanttest.
- `block/fall`: gravity for blocks as BDS 1.26.60 (`Table`, `Ticker` in the default chain under
  `block/circuit`): sand, red sand, gravel, concrete powder, anvils and the dragon egg fall when the
  block under them is free to fall into (lowest of a column first), snow layers when the block
  right under them changes; landing places the block, or adds snow to snow (rest on top).
  `actor/player/entity_fallingblock.go` is the entity (`FallingBlock`, `Host.StartFalling`,
  `SpawnFallingBlock`, `OnBlockFall`; breaks into its item when it cannot land, saved with its
  chunk). `block/fall/scaffolding.go`: scaffolding's stability (0 on a block that holds things on top,
  the same as the scaffolding below, else one more than the steadiest side neighbour, up to 7),
  kept in its state on place and neighbour changes; at 7 a new one falls and a settled one breaks
  with its drops (`Ticker.SetBreak`), so a tower whose base goes comes down. `actor/player/player_scaffolding.go`
  is the item: using it on scaffolding builds on top of the column. A falling block can hurt the mobs
  it lands in (FallingBlockActor's causeFallDamage: floor(ceil(fallen - 1) * per block), at
  most 40): falling stalactites, and anvils (`actor/player/combat_anvil_fall.go`: 2 a block, cause Anvil; a
  landing wears the anvil by chance 0.05 + 0.05 a block, chipped, damaged, then it breaks and
  vanishes; LevelEvent 1022 when one lands). Suspicious sand and gravel fall too, and break where they
  land or cannot land, with no item. An arrow, trident or fishing hook stuck in any falling block
  with nothing under it makes that block look in 2 ticks whether it falls (`Table.Stuck`, BDS
  1.26.70), and a falling block stops projectiles other than tridents. Not done: concrete powder
  hardening, entities that break falling blocks.
- `block/farm/seabed.go`: bone meal on seagrass (grows tall) and on the sea floor (seagrass, coral and fans); `block/farm/foliage.go` holds the rules of plants with a place to stand on: tall seagrass and other double plants keep their halves together, and seagrass, sea pickles and coral fans set by a command bring their water (`KeepsWater`).
- `block/farm/coral.go`: coral that dries out of water: when a block, plant or fan of it looks (a plant put down dry on the random ticking queue) and what it then needs (`test/block/farm/coral_test.go`). `block/farm/foliage.go` also has `SetHalf` (one half of a double plant alone, from a structure) and `IdleRandomTicks` (plants that take random ticks in which nothing happens; /fill asks).
- `block/farm/leaves.go`: leaves decay as BDS 1.26.70: a log or leaves that another kind of block takes the place of marks the leaves around (`BlockRemoved`, wired in `world/open/world.go`), and marked leaves in a random tick stay when a log is at most 4 steps of leaves away, else they break (`test/block/farm/leaves_test.go`). `block/farm/grow.go` (`staysUnder`): under which blocks farmland and dirt paths turn to dirt (`test/block/farm/soil_covered_test.go`). `block/farm/ground.go`: random ticks of mycelium, nylium and budding amethyst; `foliage.go` also has mushrooms (what they stand on, how they spread; both in `test/block/farm/mycelium_test.go`). `block/drip/magma.go` also melts ice and snow layers by light (`test/block/drip/melt_test.go`). `block/blockuse/blockuse.go` (`Ores`): redstone ore lights when stood on, clicked or hit and goes out in its next random tick (`actor/player/block_ore_test.go`).
- `block/farm/chorus.go`: chorus plants and flowers as BDS 1.26.60: plant connections kept in their states (each side joins chorus, the bottom also end stone) on place and neighbour changes, both blocks' survival (a tick 1 later, then a plant breaks with its drops and a flower with none), flowers growing on random ticks (up, side branches, or dying at age 5, with BDS's grow and death sounds), and projectiles breaking flowers under projectilescanbreakblocks. `actor/player/item_chorusfruit.go`: eating chorus fruit (on_use_action chorus_teleport): up to 16 random places within on_use_range of the player, each walking down to ground (not air, barrier, border block, portal, water or lava), on top of its collision boxes, with room for the player and no liquid; teleport cause ChorusFruit, the teleport sound where the player left and arrived, game event 64; foods with cooldown_type/cooldown_time start their cooldown when eaten and are not eaten while it runs.
- `block/blockuse`: what vanilla doors, trapdoors, gates, levers and buttons do when clicked,
  with its `Ticker` for buttons popping out and doors breaking (as BDS: a door half that lost its
  support or other half breaks one tick later through `SetBreak`, with its drops, so the lower half
  drops the door). A door's lower half needs BDS's full-face hold on top of the block under it
  (`attach.Table.HoldsDoor` through `SetDoorHold` and `DoorFits`) or a grass path: fences, walls,
  panes, chains and rods hold a torch but not a door.
- `game/structure/`: `capture.go` (what a save takes, `EachChunk` runs a part per chunk on its owner), `place.go` (`Placement` sets the cells through a `Site`, which `actor/player/structure.go` is), `animation.go` (loads placed over time), `request.go` (loads that wait). `game/structure/turn.go`: how a structure turns as it is placed (`Turn`: mirror, then rotation, then the corner), cells, entities and block states; a state turns by the direction `game/direction` reads from it.
- `game/loot/tablewords.go`, `command/vanilla/words.go`, `cmd/helix/words.go`: the words of loot tables, of the commands' answers and of the test commands, each named once; the first also makes a loot table's path (`TablePath` from its short name, `Path` from any name data gives it) and names the folders of the tables and the ones the engine asks for itself.
- `test/block/attach/holds_test.go`: which tops hold a torch, a door, wire or snow. `block/attach/holds.go`: which faces of a block hold what (`Kind`, `Table.Supports`), the narrow undersides that hold no lever, and what blocks that hang or lean need (`leans`; `test/block/attach/leans_test.go`). `test/block/attach/floating_test.go`: blocks that float go at any change beside them. `test/block/attach/torchface_test.go`: which side a torch turns to when the block clicked holds none. `test/block/attach/settle_test.go`: blocks set in the air by a command and by a structure, which go and which stay. `actor/player/item_adventure_test.go`: items with can_place_on or can_destroy keep to stacks of their own.
- `game/direction`: every direction beyond `cube`'s faces and positions: `Cardinal` and the numberings block states use for it, the orders BDS walks a block's sides in (`Updates`, `Spread`, `Clockwise`, `Sides`), yaw to direction, axes, how a rail lies (`Rail`: `Ends`, `Ascends`, `RailBetween`), the bits of vines and of blocks that cling to faces (`Cardinal.VineBit`, `MultiFaceBit`), the face a state value names (`ParseFace`) and BDS's table sine. Systems name what they mean here instead of keeping tables of numbers; a test pins each numbering and order to BDS's.
- `block/circuit` (written from BDS's code and not fully tested: only the basics have been tried in game, nothing compared with BDS): vanilla's redstone blocks on the `redstone` library, one System per region (`Ticker`, a `world.RegionTicker`); its components move with their chunks on merges and splits. Tests: `test/block/circuit`; `inside.go` gives them the look at far circuits and what unloaded chunks keep. `wire.go`: `Ticker.WireStateOf` (`WireNone`, `WireSide`, `WireUp` per side). `comparator.go` has what wire connects to, what comparators read (`SignalEntity` for block entities that work it out themselves) and the comparator's block entity (`Ticker.Entities` wraps the world's list). `piston.go` has pistons and the blocks they move, as block entities (a move starts as in BDS: one block at a time, farthest along first, the moving block set where it goes and the old place emptied, each telling its neighbours; `SetEntityPush` is how they move entities: `Host.PistonPush` moves a player on the server and sends `CorrectPlayerMovePrediction`; entities are pushed as BDS: once as a move starts and after each step, moved blocks farthest along first, each block's shape in the whole block it was in and the one it is in, the arm at its start-of-tick place while they move, and a long push jumping all but its last 0.4 when nothing solid is where it lands, so a piston bolt carries a minecart as in BDS, see `test/block/circuit/pistonbolt_test.go`); a moving block is solid to moving entities as BDS (`MovingBlockBox`, read by `player/`block/shape/boxes.go`): the carried block's shape over the whole block it was in at the start of the tick and the one it is in now, so where it stood while its piston pushes; the check before a long push jumps leaves moving blocks out, as BDS. Helix looks for boxes only in the blocks an entity's box covers (BDS one block further), so the part of the box reaching back into the block it left is met only from its own block; `TakeBlockEntity` moves one without spilling it; a `world.BlockEntityMover` (every `Chest`) is carried as the live object, as BDS's moving block keeps its block actor, others as saved data loaded again where they land. The client gets a moving block with the client view of the block entity it carries, as BDS, so a moved piston is drawn with its head. `-testcmds` adds /chestbomb [count] [pistons]: chests full of shulker boxes full of 50-page books, to try lag machines. Hoppers, dispensers and droppers are in `actor/player/container_machine.go`, as `Chest`s with a `machineSpec`, since they share the chest's slots and window. `actor/player/block_dispense_armour.go`: dispensers put humanoid armour on the first humanoid monster (by BDS class), armour stand or non-spectating player in front whose slot is empty, and horse armour into the first empty equip slot that takes it; wolf armour, saddles, heads and the other wearables are thrown out.
- `actor/player/item_lodestone.go`: lodestones and lodestone compasses as BDS 1.26.70 (`lodestoneEntity`, the "Lodestone" block entity with trackingHandle, saved only once set; `trackDB` on `Host.trackers`, the tracking records saved at once as level keys `PosTrackDB-0x%08x` plus `PositionTrackDB-LastId`, IDs from 1, -1 none). A compass used on a lodestone (`useCompassOnLodestone`, from `vanillaUseBlock`) becomes a new lodestone compass (Curse of Vanishing and name kept, one used up outside creative, given or dropped), a lodestone compass is relinked in hand; the link sound plays. `handlePositionTrackingRequest` answers every client with Update, Destroy (removed) or NotFound. Breaking the lodestone deletes its record and broadcasts Destroy with status 2. A piston carries the lodestone as a `world.BlockEntityMover` without destroying its record; as BDS the record keeps the old position and nothing is broadcast, so compasses keep pointing at the old cell.
- `actor/player/block_skull.go`: mob heads and skulls (`skullEntity`, BDS's "Skull" block entity: SkullType from the block, Rotation from the placer's look in 22.5 degree steps, DoingAnimation and MouthTickCount, the old Rot and MouthMoving read on load). A dragon or piglin head takes DoingAnimation from the circuit strength at it each tick (no circuit part keeps it), counts MouthTickCount while powered and sends itself when the flag flips. Every head is a circuit consumer (`block/circuit/circuit.go` `kindHead`, half pulse accepted).
- `actor/player/block_bed.go`: beds and straw beds (`bedEntity`, the colour block entity; placing; using; the bed respawn point, saved under
  BDS's Spawn keys with its dimension). `actor/player/block_bedsleep.go`: sleeping, the sleep counter and
  the night skip on the global owner's tick, and the time since a player last slept (`countSinceRest`), which
  brings phantoms; tests in `test/actor/player/block_bedsleep_test.go`. `BedEnterEvent` and why a bed refused (`BedNotSafe`: monsters near) are in
  `actor/player/event_actions.go`. `actor/player/block_respawnanchor.go`: respawn anchors (glowstone charges
  to 4, a charged one sets the spawn in the Nether and explodes elsewhere when respawn blocks
  explode, calmed by water around it; respawning takes a charge and stands the player by BDS's
  search on solid blocks, helix-data's `blocks.json` (block_solid); only a player who dies in the
  Nether respawns at it, as BDS checks the spawn against the dimension of death). `actor/player/container_shelf.go`: shelves (`Shelf` block entity saved as BDS's "Shelf",
  `ShelfAt`; clicking the front swaps the held item with a slot; a powered one swaps its whole row, up to
  three shelves facing the same way, with the hotbar; `ComparatorSignal` for a comparator behind it: `actor/player/container_shelfrow.go`, rows linked by
  `block/circuit/shelf.go` on power changes, whose rule for a row (`ShelfDirection`, `ShelfSide`) both use; BDS's row repair without a power change is not ported). `block/blockuse/bed.go` has the halves (`BedOther`, `BedHeadPos`) and the blockuse
  Ticker removes a half whose other half went. `actor/player/entity_cushion.go`: cushions (`Cushion`, placing,
  breaking, the rest check, riders kept across leaving and restarts as `LinksTag`, `reseat` on join).
- `actor/player/block_creakingheart.go`: creaking hearts (`CreakingHeart`): dormant, awake or uprooted by the
  logs around and the time of day, the one creaking of each, its trail and resin.
- `actor/player/block_farming.go`: the player's side of farming (hoes, bone meal by hand and dispenser,
  berries, trampling); the rules are in `block/farm` (what holds seagrass: `test/block/farm/seagrass_test.go`). `block/farm/eyeblossom.go`: eyeblossoms open and close with the time of day (`EyeblossomNow`), in a flower pot too (`SetPots`; `tickPot` in `actor/player/block_flowerpot.go`), `touchEyeblossom` in `actor/player/combat_burning.go` poisons a bee in an open one (`test/block/farm/eyeblossom_test.go`, `actor/player/block_eyeblossom_test.go`). `block/farm/sapling.go`: which tree a sapling grows into, propagules and poplar saplings included.
- `actor/player/container_bookshelf.go`: chiseled bookshelves (`Bookshelf` block entity saved as BDS's
  "ChiseledBookshelf", `BookshelfAt`; clicking a slot on the front takes its book or puts in one
  of the held item tagged minecraft:bookshelf_books, `books_stored` shows them, the comparator
  reads the last slot used plus one, books drop when it goes). `actor/player/container_lectern.go`: lecterns
  (`Lectern` block entity saved as BDS's "Lectern", `LecternAt`; a book and quill or written book
  goes on an empty one, clicking one with a book opens window type 25, LecternUpdate sets the
  page and gives a redstone pulse through `block/circuit/pulse.go`, hitting or breaking it knocks the
  book off, the comparator reads how far through the book it is). `actor/player/item_book.go`: writing in
  books and quills and signing them (BookEdit on the packet's inventory slot: replace, add, delete
  and swap pages, 50 at most; signing makes one written book with author, xuid, title, generation 0). `actor/player/block_lightningrod.go` and
  `game/weather/rod.go`: lightning rods (a strike goes to the nearest rod within 64 blocks that is
  open to the sky and rained on; a struck rod gives power for 8 ticks, `block/circuit/pulse.go`;
  the strike cleans oxidation off the copper it stands on and copper around it, `actor/player/block_copper.go`;
  Channeling tridents on a rod call lightning). Copper ageing, scraping with axes and waxing are not built. `actor/player/item_uses.go`: axes strip logs, wood, stems, hyphae and bamboo blocks (keeping pillar_axis, wear 1, ItemUseOn sound).
- Game events (vibrations): `game/gameevent` names them (`ID`: number, name in definitions, what silences it, frequency) for players, mobs and blocks alike. `world/gameevent.go` is BDS's dispatcher (`Region.PostGameEvent`, a
  `GameEvent` passed by value; block entities that are `GameEventListener`s are kept per chunk and
  hear events within their range and 16 blocks; listeners in other regions' chunks do not hear;
  chunks that load give listener blocks without a block entity one, as generation places sculk
  without). `actor/player/block_game_event.go`: BDS 1.26.60's event IDs, flags and frequencies, the ignore
  checks (sneaking, wool and carpet dampers), `Host.postGameEvent`; posted so far: block place
  and destroy by players, players walking or swimming (BDS's movement tracking, three times the
  distance per step), landing (hit_ground), standing on sculk, mob deaths (entity_die). Other mob events, projectiles, doors,
  containers, explosions and the other events are not posted yet. `actor/player/block_sculk.go`: sculk
  sensors and calibrated sensors (`SculkSensor`: the vibration selector and flight, wool
  occlusion, power by distance, amethyst resonance, comparator reads the frequency, calibrated
  input from behind) and shriekers (`SculkShrieker`: warnings through each player's warden
  tracker, saved as BDS's Warden* keys, the shriek, darkness, the warden summoned at level 4);
  `block/circuit/sculk.go` is their block phases and power (and the catalyst's queued tick).
  `actor/player/block_sculk_catalyst.go`: sculk catalysts (`SculkCatalyst`, saved as "SculkCatalyst" with its
  cursors under "cursors" only when there are any): a mob's or player's death posts entity_die
  (`Mob.postDeathEvent`, `Player.postDeathEvent`), the first catalyst within 10 blocks takes the
  mob's experience as if a player killed it as charge and the mob drops none (`Mob.sculkTaken`;
  a player's 7 per level up to 100, none with keepInventory, `Player.sculkCharge`), then blooms
  for 8 ticks. `block/sculk`: its charge spreader as BDS (32 cursors of at most 1000,
  acting every 2 ticks, merging capped at 1000, veins, sculk on BDS's fixed replaceable states,
  sensor and shrieker growth with can_summon off, cursors on air live on; events 2037/2038 as
  compound tags, `actor/player/block_sculk_spread.go` `cursorEventData`; `sculk.Level` is the world it sees, `actor/player`'s
  `sculkRegion` in play, a fake in tests).
- Cheat holes closed with Helix's own rules, beyond BDS (cheats work on BDS; a vanilla client is never refused): `actor/player/player_sight.go`, line of sight from the eyes on every block click and every use on an entity (only full-cube collision blocks it, so no use or hit through walls); `actor/player/player_ground.go`, the client's vertical collision counts as landing only with a block or entity box top under the feet (no fake landings for fall damage); one break tick per input with break credits earned per server tick (`breakCreditMax`), attack and item-on-block credits the same way (`attackCreditMax`, `placeCreditMax`, one per tick, a bank of 4); clicks on air are refused (no air place). `actor/player/player_aim.go`: an attack counts only when the player looked at the target in one of its last 3 inputs (mouse and gamepad: the look passes through the box grown by 0.2; touch: the box within 80 degrees of the look), so kill aura cannot hit what the player does not face. An input whose look disagrees with itself (a pitch past 90, a crosshair player's interact rotation more than 2 degrees off its rotation, or a camera direction more than about 25 degrees off the look, either way round for third person in front) never counts for an attack, so kill aura that fakes only the rotation it sends cannot hit; it is logged at debug level. Reach and hitbox (`actor/player/player_aim.go`): an attack must reach, aim at and see the target's real server box within 3.5 blocks of the eyes (6.5 in creative), where the target is or anywhere it was in the attacker's round trip plus 3 ticks of client smoothing (`world.Entity.AppendPast`: every entity keeps its last 20 positions by world tick; the whole second when the connection measures no round trip); the attacker's own look needs no allowance, its rotation comes in the same inputs as its attack, so grown hitboxes and long reach do nothing. `actor/player/player_steal.go`: nothing is taken (moved, swapped or dropped) out of a chest, barrel, cart, boat or shulker box slot until its window has been open 3 ticks, and each take costs 2 take credits, earned one a server tick with at most 6 kept (10 takes a second, 3 in a burst), so chest stealers empty containers no faster than fast clicking; creative is left alone. `world/viewer.go` `SubChunks`: a sub chunk request asking for more than 64 sub chunks of chunks the client was not sent (another dimension included), or for more than it has earned (16,384 a second, at most 131,072 kept, enough for a whole view at join), is ignored without building an answer, so a flood of far requests costs the server almost nothing. `actor/player/block_respawnanchor.go`: a use of a respawn anchor needs 2 ticks since the player's last use of it, 4 since it placed it and 3 since it changed its held slot (by MobEquipment or the slot an item use names); a use too soon does nothing and the anchor and held item are sent back, so auto anchor cannot place, fill and set one off at once. A packet that does not decode disconnects the player with BDS's bad packet reason and is logged at info level ("packet unreadable") with its ID, size and up to 4096 bytes in hex (`actor/player/player_join.go` `readFailed`, from protocol's `conn.DecodeError`), so a cheat's malformed packet can be told from a decoder bug. Impossible inputs (NaN, infinite or far positions, huge velocity or move stick, tick 0 after counting) are dropped whole (`actor/player/player_input.go`); touch counts for aim only when the login says touch; a critical hit needs the server to have seen the player in the air for 3 movements after a real jump or drop; arm swing relays are 2 a tick, commands 10 banked plus 5 a second, view radius changes once a second after the first. The movement checks (phase, speed, vertical, vehicles, input rate, corrections, no slowdown, knockback, fast stop, jump delay) and the movement sim, and the anti X-ray, live on the `anti-cheat` branch, off main until they are stable (2026-11-23). Research on the client these come from is private.
- `actor/player/player_void.go`: the void as BDS's OutOfWorldSystem (below the dimension's min height minus 16; `Systems.OutOfWorld`, `Systems.Void`, `OnVoid`, `TuneVoidDamage`, `OutOfWorlder` for an owner's own answer). Every entity's tick calls `Host.checkVoid`; a new entity kind calls it too.
- `actor/player/host_explosion.go`: BDS's explosion as a struct anyone can run (`Explosion`, `Host.Explode`, `Systems.Explode`, `OnExplosionStart` (before anything), `OnExplosion` (once the blocks are known, `Keep`), `OnExplosionHit` (per entity reached), what set it off (`Kind`, `FromBlock`, `Block`, `BlockPos`, `Attacker`), block behaviour `Exploded`, entity owner `Blastable`). `actor/player/entity_primedtnt.go`: lit TNT (`PrimedTNT`, `Host.SpawnTNT`, `OnTNTPrime`, saved with its chunk; its fuse burns after every entity's move, in `EntityConfig.Flight`, and it goes off where its last move began, `Explosion.SourceAt`, a TNT minecart too) and vanilla's TNT block as a block behaviour.
- `actor/player/host_explosion_hits.go`: what an explosion does to the entities it reaches: how much of them its rays see (`exposure`), the damage and the push, and players, dropped items and orbs as its targets (`Exploded`, `Blastable`).
- `block/circuit/config.go`: `Config`, every number redstone runs by, BDS's by default (`DefaultConfig`), and `Settings`, which holds it for the regions to read while `Server.SetRedstone` swaps it. A new redstone number goes here, not in a constant. The circuit library's own numbers are `redstone.Rules`.
- `actor/player/item_fishing.go`: fishing rods and the fishing hook as BDS 1.26.60 (`FishingHook`, `Player.FishingHook`, `OnFishCatch`): casting and reeling in (rod wear 3 for an entity, 1 for a catch, 2 in the ground), floating and bobbing, the lure and bite timers with their bubbles (Lure, rain, ocean, sky), hooking what `actor/player/item_fishing_hookable.go` lists (`Hookable`: players, mobs, boats, minecarts, lit TNT, End crystals), the catch from the hook's loot table (jungle in jungles, Luck of the Sea and luck) with experience. `actor/player/player_motion.go`: `Moving` (`Velocity`, `SetVelocity`, `Pull`) on players and mobs, and `PullVelocity`, BDS's pull toward a point; use it for any pull that is not a hit's knockback. `actor/player/player_body.go`: `AttachPoint` and `Player.AttachPos`, BDS's attach points (ActorLocation) on a player: feet, body, weapon, head, drop, explosion, eyes, breathing, mouth; start and aim things from these, not the eyes (hook cast and throw sounds from the drop point, bow sound from the weapon point, pulls toward the head). Mobs answer `Mob.AttachPos` (`actor/mob/actor.go`): feet, body and weapon (box centre), head and breathing (their class offsets; every other mob has the base mob's, 0.85 and 0.9 of its height up, as BDS's mob constructor sets them), the rest at the eyes (`actor/mob/eyes.go`: 0.9 of the box height up over its centre for the base mob, animals 0.85 of the width ahead of it along the head yaw, panda, armadillo, guardians, breeze, endermite and shulker their own, as BDS's classes set them); a mob's box is its definition size times its scale (babies), while the actor data keeps the unscaled size (`setSize`, `SyncedSize`), and a shulker's box grows out of its face as its shell opens (`fitShulkerBox`); the look control aims from the breathing point. `actor/player/container_item_storage.go`: storage items (any item with minecraft:storage_item; vanilla's are the bundles), as BDS 1.26.60: what one holds lives in its stack (`ItemStack.Stored`), saved as BDS's storage_item_component_content + bundle_weight, sent with a runtime bundle_id; stack requests on container 63 (dynamic) with BDS's weight, slot, banned/allowed and nesting rules, checked on the request's copy; the client is sent each one's slots in window 125 (InventoryContent once, then InventorySlot per change) as BDS's DynamicContainerTracker; a destroyed one on the ground spills; using one in the air (`dropStored`, from `vanillaUseItem` in `actor/player/item_food.go`) throws out the stack in its last filled slot as a player drop, one stack a use, as BDS 1.26.70 does with or without sneaking and in creative too (`actor/player/item_bundle_drop_test.go`). Storage rules come from helix-data's item definitions (`registry.ItemType.Storage`).
- `actor/player/item_fishing_catch.go`: from the lure time to the catch: the coming fish, its bubbles, what the loot gives and what reeling in costs the rod.
- `actor/player/projectile.go`: everything shot or thrown as one `Projectile` with a `ProjectileSpec` read from its definition (`Host.SpawnProjectile`); `throwItem`, `releaseBow` and `dispenseProjectile` (`projectile_shoot.go`; `dispensedShots` is the table of what a dispenser shoots) start them. `isProjectile` (the definition has the projectile component) keeps every such type out of the mob runtime: loading, `/summon` and `SpawnMob` never make one a mob. Ice balls (1.26.70) are snowball-like and all definition: damage from speed only, a push, no freezing, no cooldown. Its tick checks portals before it moves, as BDS's entity inside step runs before the actor's move: a projectile already in an end portal's touch box goes before a move that would hit the portal's 0.25-high shape, and one whose move enters the box goes on the next tick. Out of water, each honey block a flying projectile's box is in keeps 0.4 of its sideways speed and holds its fall at 0.12 a tick (`insideHoney`, after gravity), as for items, so honey slows a thrown pearl. Each bubble column cell its box is in pushes it up or down as it does an item (`shape.BubblePush`, before honey); it drags as in water (liquid inertia) when the middle of its box was in water or a bubble column at the start of the tick (`wet`), so a pearl dropped into an upward column under honey hovers there (pearl stasis). `actor/player/projectile_hit.go`: what a hit does, with bottles o' enchanting (grant_xp: splash, then orbs). `actor/player/combat_death.go`: where a player last died (synched actor data and BDS's DeathPosition* save keys), which the client's recovery compass points to; the plain compass points to the world spawn from SetSpawnPosition. Lodestone compasses are not built. Foods take away their remove_effects (honey bottles cure poison). Like every entity that is not a player's, they stop where chunks do not tick, as BDS's do.
- `block/circuit/bulb.go`: copper bulbs (`kindBulb`, a consumer taking no power from a capacitor's side, as BDS): a power change that differs from powered_bit queues a tick 1 game tick later (`bulbDelay`); on it powered_bit follows the strength and a rising edge flips lit with the turn on/off sound. Light by oxidation comes from helix-data, the comparator reads 15 when lit (`block/circuit/comparator.go`), ageing and waxing are `block/copper`'s.
- `block/circuit/pulse.go`: target blocks (`Ticker.HitTarget`, reached by `Host.HitTarget`); projectiles call it once they exist, and `-testcmds` adds /targettest.
- `game/gamerule`: the game rules (`Rules`, a plain value), their names, limits, level.dat fields and packets. `player.Host.SetGameRules` swaps in a changed copy, tells the players and calls `open.World.ApplyGameRules`, which hands it to the clock, weather, fire and random ticks; systems in `actor/player` read `Host.rules()` at each use.
- `game/daytime`: the overworld clock (`Clock`, worked out from the world tick so any core reads it without a lock; `SetPaused` stops it beside the game rule, `Save` and `LoadPaused` keep that in the world, `openClock` in `world/open/save.go` starts it), BDS's sun angle and sky darkening, and what a daylight sensor reads. `world/light.go`: sky and block light as BDS 1.26.60's relighter and height map, kept per sub chunk (`Region.Light`, `SkyLight`, `BlockLight`, `Brightness`; `Config.Light` and `Config.Sky` replace the rules), worked out on the loading worker and relit at the end of the tick after block changes. `block/circuit/sensors.go`: daylight sensors' block entity. `block/circuit/button.go`: buttons breaking off and arrows on wood buttons. `actor/player/player_clock.go`: SyncWorldClocks.
- `actor/player/container_furnace.go`: furnaces, blast furnaces and smokers, as a `Chest` with a `machineSpec` and a `Furnace` (events, lit swap through `world.BlockEntityKeeper`, experience orbs, who may put what in). Their rules are `game/container/furnace.go` (`Furnace`: tick, fuel, smelting, saved fields, hopper sides, window data; it asks its block through `FurnaceBlock`); `crafting.Table.Smelt` finds their recipes. The ingredient slot takes only an item the furnace kind has a recipe for (the client's own rule; BDS's server takes anything). `Furnace.started` is false for a loaded one until its first tick has set the block lit or unlit; one set by a command stays as it was set until its fuel is used up.
- `actor/player/block_campfire.go`: campfires and soul campfires as BDS 1.26.60 (`Campfire` block entity, `CampfireAt`, `OnCampfireCook`): food on four slots cooks 600 ticks while lit and drops out cooked, flint and steel or Fire Aspect lights, shovels put out, a lit one burns players and mobs (1, soul 2, then 8 s on fire; Frost Walker boots stop it), something burning lights an unlit one. `block/fire/campfire.go`: lighting, putting out and water (`LightCampfire`, `DouseCampfire`, `SetCampfireWet`); water in its block or the block above puts it out when it is placed or a neighbour changes, not when it is relit.
- `actor/player/player_join.go`: `playerDefinition`, the player's vanilla entity definition, looked up once per process.
- `actor/player/player_body.go`: the player's body, each number in one place: where its feet, eyes and head are
  and how large its box is, per pose, and the points things are attached to (`AttachPoint`, `Player.AttachPos`).
- `block/attach/family.go`: `Family`, groups of block types vanilla flags alike (doors, carpets...), read
  from the type bits in the block data (`Family.Of`), with `IsRail`, `IsWater`, `IsLava` and `IsFire`. Ask
  these, never a block's name.
- `actor/player/item_uses.go`: `vanillaItemUses`, what each item with a use of its own does on a block and
  in the air (`itemUse`); families of items (spawn eggs, boats, signs) are asked for in `useSpecialOn`.
- `actor/player/mob_class.go`: `mobClasses`, what a mob type does beside its definition file (`mobClass`:
  drop chances, shields, armour...). Ask `Mob.class`, never compare a type.
- `actor/mob/eyes.go`: the table of a mob type's eye, head and breathing points; nothing else adds a height.
- `actor/player/player_breath.go`: breathing and drowning. Players run the entity library's minecraft:breathable component (`state.Breathable`, the same one mobs run, `TickFor` with a `state.Breather`), from the player definition: 15 s of air, 2 damage a second once gone (drowning with the head under water, else suffocation), 3.75 s to breathe back in; Respiration, Water Breathing, Conduit Power; air saved under BDS's `Air`, sent as actor data with the breathing flag (`Player.Breathable`, `Setup.SetBreathable`). Mobs run the same component from their definitions (`actor/mob/state.go`: the medium at the breathing point, air and flag as actor data); whoever cannot breathe with the head under water and keeps generates_bubbles sends BDS's bubble level event 2015 with data 8 at the head every tick (`state.Breather.LevelEventData`), which is what the client draws the bubble cloud from: creepers, villagers, cows and every mob without breathes_water bubble, zombies, skeletons, fish and the like do not.
- `actor/player/container_transfer.go`: `ContainerTransferEvent` (a hopper, hopper minecart, dropper or crafter about to move one item into another container or decorated pot; `mayTransfer`, asked by every `takeOne` just before the item goes in) and `ContainerPickupEvent` (a hopper about to take in an item entity; `mayPickUp`). Nobody listening costs nothing, 50 plugins 0 allocations (`BenchmarkContainerTransfer`).
- `actor/player/container_hopperslots.go`: blocks other than chests whose slots hoppers, droppers and
  crafters fill and empty (`slotBlock`: decorated pot, chiseled bookshelf, jukebox, shelf; not a lectern),
  each with what its slots take (`mayPush`) and give (`mayPull`: a jukebox its disc once the song is over).
  A new such block implements `slotBlock` here. `actor/player/container_jukebox.go`: the jukebox itself
  (`jukeboxEntity`: disc, redstone, comparator, who hears the song).
- `actor/player/container_cartography.go`: the cartography table and the map recipes (extend, clone, lock,
  upgrade) at it and at the crafting table (`mapRecipeResult`).
- `actor/player/item_brush.go`: brushes on suspicious sand and gravel as BDS 1.26.60 (`Brushable`, BDS's "BrushableBlock" block entity: one stroke per 10 ticks, the loot table rolled into its slot on the first, `brushed_progress` from the count, 10 strokes throw the item out of the brushed side and leave sand or gravel, brush wear 1 per finished block, the brush sound every 8 ticks per player; the count decays by 2 every 10 ticks once 40 ticks pass without a stroke). Suspicious blocks do not fall yet.
- `actor/player/block_cauldron.go`: cauldrons as BDS 1.26.60 (`Cauldron`, the "Cauldron" block entity: PotionId, PotionType, CustomColor). Buckets of water, lava and powder snow fill and empty a cauldron, bottles take and add two levels of water or a potion, a different liquid or potion empties it (LevelEvent 3501), plain arrows are tipped 16 a level, dyes mix into water (BDS's dye table, averaged with the colour it had), armour dipped in dyed water takes the colour and leather/wolf armour is washed in plain water, dyed shulker boxes and banner patterns are washed off. `actor/player/block_cauldronfill.go`: rain adds a level of water and snow (below 0.15) a level of powder snow by chance against the downfall (`Host.CauldronPrecipitation`, reached through `weather.Config.Precipitation` on the block under the rain's top), and stalactites drip into cauldrons (`Host.DripAccepts`, `Host.Drip`: lava fills an empty one, water adds 2 levels to an empty or water one with no potion). `block/drip`: the dripstone side as a `world.BlockTicker` in the vanilla chain (a hanging dripstone base with a water or lava source above drips by chance, 0.42 or 0.07, to the first cauldron under its tip within 10 blocks of air and queues the cauldron's tick at drop height + 50; the cauldron's queued tick looks up for the tip and fills; the source is the one on top of the block the stalactite hangs from). `block/drip/fall.go` + `actor/player/block_dripstone.go`: pointed dripstone losing its hold (BDS 1.26.60 canSurvive, neighborChanged, tick): a stalagmite with nothing under it breaks with its drops, a stalactite falls tip first, the tip hurting the mobs it lands in by its fall times the dripstone stacked on it (1 to 6, cause Stalactite), and breaks where it lands (item, LevelEvents 2021 and 1064). Landing on a stalagmite's tip, pointed dripstone or icicle (BDS 1.26.70), adds 2 to the fall and doubles its damage (cause Stalagmite, players only). A thrown trident faster than 0.6 breaks pointed dripstone under projectilescanbreakblocks. Placed dripstone or icicle (BDS 1.26.70) hangs when nothing holds it from below, or when put against the bottom of a block that holds it; otherwise it stands. `block/drip/thickness.go`: dripstone_thickness as BDS 1.26.70 for both blocks (tip, frustum, middle, base, merge from the block ahead and behind; a piece joining an opposite tip of its own block merges unless the player sneaks), worked out on placement (`drip.Thickness`) and again when the block above or below a piece that can stay changes. A cauldron under water filling, and lava in one burning, are not built. `block/drip/magma.go`: magma melting the block on it as BDS 1.26.70 (a neighbour turning to water, ice, an icicle or a snow layer queues its tick 160 to 319 ticks on; one tick in eight melts ice into water, takes a snow layer down a layer, or melts an icicle as light does, then queues again).
- `block/drip/icicle.go`, growth: `Ticker.Grow` and `Ticker.GrowStalagmite` grow a stalactite and the stalagmite below it a piece at a time until they merge (`dripstoneGrowth`, `icicleGrowth` and `sulfurGrowth` have what each block needs: pointed dripstone a dripstone block with a water source on it, icicles, sulfur spikes). Tests: `test/block/drip/grow_test.go`.
- `block/drip/icicle.go` + `actor/player/block_dripstone.go`: icicles as BDS 1.26.70: the same support, falling and trident break as pointed dripstone (a piece only joins pieces of its own block), `attached_bit` set on placement when the holding block is not an icicle, and the random tick melting an icicle in block light 5+ or the Nether (root pieces stay, hanging pieces fall without hurting, standing ones break). In the dark (block light below 5, outside the Nether) the random tick grows an icicle instead, by chance 0.0113778, from a stalactite's top piece under packed ice: the tip (searched among 4 hanging icicle pieces) gets a new hanging tip under it in air, or merges with a standing tip right under it.
- `actor/player/container_jukeboxplaylist.go`: the 1.26.70 jukebox playlist: with a chest, trapped chest or copper chest on top, an idle jukebox swaps in the next disc after `PlaylistPosition` (saved), the finished disc going back into that slot; after a round it waits 200 ticks or until the chest changes. `actor/player/combat_armorvisibility.go`: the invisiblearmor game rule (players hide their armour on request; actor flag 132 in data key 139, changed at most once a second, saved as HideArmor).
- `actor/player/block_beehive.go`, `actor/player/block_beehive_use.go`, `actor/player/block_beehive_item.go`, `actor/player/block_beehive.go`, `actor/mob/home.go`, `actor/mob/garden.go`: bees, hives and nests as BDS 1.26.60. The `Beehive` block entity (`BeehiveAt`; Occupants, ShouldSpawnBees) holds up to 3 bees, saved whole, for 2400 ticks with nectar or 600 without (100 for a nest's first bees), and keeps them in at night and in rain; a new hive spawns 2 or 3 bees on its first tick unless a player placed it, and generated nests get theirs when their chunk joins (`world.GeneratedBlockEntity`). Bees enter through move_to_block/go_home block triggers (`behavior.TriggerRunner`, `mob.BlockEventEnv`), deliver nectar (honey +1, a 1 in 100 extra, to 5) and leave by a free face; shears (3 honeycomb) or a glass bottle (honey bottle) empty a full hive, angering the bees unless a lit campfire is up to 5 blocks below; breaking one without Silk Touch angers them, fire lets them out, and bees near a broken hive hear it through minecraft:block_sensor. Homes save as HomePos/HomeDimensionId. minecraft:grows_crop grows crops (tag minecraft:crop) a step and cave vines berries under a bee with nectar (`mob.CropEnv`). A creative break (with tile drops on) or a Silk Touch break drops the hive item with HoneyLevel and Occupants in its data, and placing it puts them back. A dispenser with shears or a glass bottle harvests a full hive in front without angering the bees or wearing the shears. A home set before a mob's components are built (a bee leaving a hive, a loaded mob) is kept until they are (`mob.Mob.SetHomeAt`). `actor/player/block_beehive.go` and `cmd/helix/hivecmd.go`: the -testcmds `/hive honey <0-5>` and `/hive rush` stand-ins for watching bees.
- `actor/player/end_crystal.go`: end crystals as BDS 1.26.60 (`EndCrystal`, "minecraft:ender_crystal"): placed on obsidian or bedrock with two air blocks above and no entity in the way, any damage (a hit, an arrow, another explosion) sets off a power 6 explosion on its next tick that breaks blocks only with mobGriefing, and in the End it lights fire in its own block. Pistons push it (its definition's pushable allows pistons; `PistonBox` uses its 2x2 box; helix#33). The End generator's pillar crystals spawn from `actor/player/mob_spawn.go` on their chunk's first tick, with the ShowBottom flag. The dragon fight (beams, respawning the dragon) is not built.
- `actor/player/block_flowerpot.go`: flower pots as BDS 1.26.60 (`FlowerPot`, the "FlowerPot" block entity: PlantBlock, the plant's block state). Using one puts a held pottable plant in (39 plants, the blocks BDS gives flower_pottable) or takes the plant out to the inventory; update_bit follows whether a plant is in; the plant drops when the pot is broken, except by a player who builds instantly. A flower pot needs a block below that holds things on its top (canSurvive): it cannot be placed without one and pops off, with its plant, when that block goes.
- `actor/player/container_decoratedpot.go`: decorated pots as BDS 1.26.60 (`DecoratedPot`, the "DecoratedPot" block entity: sherds, item, animation). Using one adds one of the held item to an empty pot or a pot of the same item with room (insert sound pitched by fullness, dust plume), else it wobbles (insert_fail); the animation ends after 7 or 10 ticks. The contents drop on breaking, the pot item keeps its sherds and gives them to the placed pot, A trident or a tool without silk touch shatters it: the shatter sound, and its four sherds (bricks for plain sides) drop instead of the pot. With projectilescanbreakblocks on, a projectile hitting a pot shatters it the same way. The pot is a one-slot container (at most 64): hoppers, hopper minecarts and droppers fill and empty it, comparators read it, and a hopper under it still collects items. A generated pot's loot table is rolled into it the first time a player uses it.
- `actor/player/container_beacon.go`: beacons as BDS 1.26.60 (`Beacon`, the "Beacon" block entity: primary, secondary). Its layers, tiers, reach, payments and saved fields are `game/container/beacon.go`; the effect IDs are `game/effect/id.go`. Every 80 ticks: full layers of iron, gold, emerald, diamond or netherite blocks (up to 4), the column above loaded and clear of opaque blocks (bedrock lets the beam through), the activate/deactivate sound when it turns on or off, and the effects (tiers speed+haste, resistance+jump boost, strength, regeneration; 180 + 40 per layer ticks, ambient) to players within 21/31/41/51 blocks across and anywhere above. The screen (ContainerBeacon) takes a payment in UI slot 27 with the BeaconPayment action, which the request must consume; the slot takes one iron ingot, gold ingot, diamond, emerald or netherite ingot only. The beam's colour from stained glass is the client's.
- `actor/player/block_conduit.go`: conduits as BDS 1.26.70 (`Conduit`, the "Conduit" block entity: Active, Target). Every 40 ticks: all 26 blocks around must hold water (waterlogged counts; failing turns it off with no client update), then the 42-block frame (outer rings of the three 5x5 squares) counts prismarine, prismarine bricks, dark prismarine and sea lanterns; 16 turn it on, reach 16 per full 7. On: Conduit Power (260 ticks, ambient) to players within reach on every axis of the block corner, under water or in rain; with all 42 it hunts a random live monster (`mob.MonsterType`) in water or rain within 8 blocks, keeps it while it stays alive, wet and within 8 blocks, and hurts it for 4 magic damage each check, no knockback (attack sound, the only one the server sends: activate, deactivate and ambient sounds are the client's). Placed only on top of a block of solid material or one that holds a block on its top (`attach.MayPlace`); it never breaks when that block goes. The block entity is sent after every successful check and on a target change; particles are the client's.
- `actor/player/end_gateway.go`: end gateways as BDS 1.26.70 (`EndGateway`, the "EndGateway" block entity: Age, ExitPortal; cooldown not saved). Ages every tick in any dimension and is sent again only when age < 200 (spawning beam) or cooldown > 0 flips; in the End with an exit and no cooldown it sends each player, mob, dropped item and projectile whose box meets the block (not ender pearls, riders, or entities carrying riders) to exit + (0.5, 1, 0.5): cooldown 100 during the trip, 20 and block event 1 after it. A mob, item or projectile whose exit chunk no region holds waits (`trips`) while a ticket loads it, retried each tick. A loaded gateway with an exit is checked once (`verify`, `VerifyEndGateway` in `end_gateway_exit.go`); `EndGatewayBadPosChecked` is saved as 1. `block/shape` gives the gateway a box only with its block entity. A thrown ender pearl hits a gateway (`shape.Shapes.ForPearl`), so its thrower lands in it and goes through, as seen on BDS.
- `actor/player/item_actor_move.go`: dropped items and experience orbs go through end portals as BDS sends any actor: the first tick their box (grown 0.05 up and down) meets an end portal block, out of the End to the world spawn (`endExitFeet`, shared with mobs) and into the End onto (100, 50, 0); saved, removed and made again there, keeping age, motion and an item's pick-up delays.
- `actor/player/end_gateway_exit.go`: finding and building an end gateway's outer partner as BDS (`LinkEndGateway`): `gatewayOrigin` (1024 out, walked over the End generator's land, `HostConfig.EndLand`), `gatewaySpot` (nearest spot to stand on: firm end stone or under a frame first, then plain, then the last-resort column top), `gatewayTallest`, `placeGatewayFrame` (the worldgen frame), `gatewayIsland` (worldgen's `end.GatewayIsland`); `whenLoaded` holds and waits for a side's chunks (up to a minute of real time, however fast the world ticks) so no region tick waits.
- `actor/player/block_trial_spawner.go`, `block/spawner` (the rules: the configurations by name, from helix-data, a run and its cooldown in `Trial`, the schedule, what is saved; tests in `test/block/spawner`), `actor/player/entity_ominous_spawner.go`: trial spawners as BDS 1.26.70 (`TrialSpawner`, the "TrialSpawner" block entity kept through its state changes; every saved key; states 0-5 and `ominous` set on the block). Each tick: tracked mobs dropped when gone, dead or past 47 blocks; spawning needs not peaceful and the world's domobspawning (`gamerule.Rules.DoMobSpawning`), else the run clears to state 1; a player scan every 20 ticks (`spawner.ScanTick`) registers survival/adventure players in `required_player_range` (sight only while nobody is registered: `trialSees`, a ray from the eyes to the spawner's centre through camera shapes, `cameraClip`, taken as collision shapes, whose first hit must be the spawner), turns Bad Omen into Trial Omen (18000 x level) and a Trial Omen player in range makes the spawner ominous (its mobs removed, run restarted) before players register, in any state: a cooling spawner then registers the player and starts an ominous run; active: one mob per `ticks_between_spawn` within the per-player limits (`spawner.Config.Limits`) at a free, seen spot within `spawn_range` (no spawn rules), facing yaw 0 and pitch 0, made persistent, baby by `minecraft:as_baby`, slime size 0/1/2 by spawn_small/medium/large (`trialSlime`), ominous gear from its equipment table (`Mob.equipTrial`); ominous: every 160 ticks, while a registered player counts, an `OminousItemSpawner` over the head of a random registered player or (on a coin flip) one of the run's own mobs, 2 to 5 blocks up or under the first block in the way (`dropTarget`, `ominousSpot`), its projectile shot down at the projectile's base uncertainty; its item NBT and ticks left in synced data, letting the item go after 60-120 ticks (one projectile shot down at its own power, else one item at rest), saved with `ticks_before_removal` and `item`; finished: cooldown, reward table picked 40 ticks later (`spawner.PickDue`), one roll per registered player every 30 ticks (`spawner.EjectDue`) thrown from 1 block up with `spawner.EjectVelocity` and no pick-up delay, then state 5 until the cooldown ends. Configs (`spawner.Config`) load as BDS (ominous starts as a copy of normal); a trial chamber template's config name (`minecraft:trial_chamber/<kind>/<mob>/<normal|ominous>`, kept by worldgen) builds the structure's values (`spawner.Configs.Named`). Level events 3611/3615/3612/3613/3616 and sounds as a BDS packet capture shows (shutter sounds at the block's corner, rewards and the eject sound at y + 1 with the block in the sound, no ambient sound from the server: the client plays it); clients get only `spawn_data` as {TypeId, Weight} (`NetworkData`). Not checked against BDS: the item spawner's synced slots, the slime weight/size pairing, the thin blocks the sight ray skips.
- `actor/player/block_trial_reward.go`: what a trial spawner throws out: the reward of each player and the items an ominous run drops over them.
- `actor/player/block_vault.go`, `block/vault` (the rules: states, ranges, key, rewarded players, what is thrown out and saved; tests in `test/block/vault`): vaults as BDS 1.26.70 (`Vault`, the "Vault" block entity kept through its state changes, saved as `config` (loot table, ranges, key item, display table) and `data` (shown item, resume tick, items to throw out, rewarded players, total); clients get only the shown item, connected players and particle range; `VaultAt`, `useVault`). Every 20 ticks inactive/active look for players (not spectating, not rewarded, creative counts) within 4/4.5 blocks; active re-rolls the shown item on ticks divisible by 20 from the display (or loot) table. The key (item, aux, count) on an active vault rolls the table with the player's luck and a seed from world seed, block and player; a non-empty roll takes it (not in creative), unlocks 14 ticks, then throws one item every 20 ticks (spread 0.034455, lift 0.2) with the eject sound's progress; rewarded players capped at 128 (oldest dropped); wrong key: fail sound, rewarded: reject sound, once per 30 ticks. Trial chamber vaults get their key and table from worldgen. The roll matches BDS item for item (names, counts, aux, eject order: last rolled thrown first); enchant levels and enchantments come from an unseeded random, as in BDS (the same player and vault get different enchantments on two servers). Pick-up delay of thrown items not checked against BDS.
- `actor/player/container_dispenser.go`: a dispenser or dropper firing (`Dispense`): the slot, the dispense point (`dispensePoint`), and
  which item does what (`dispenseSpecial`). Buckets (`dispenseBucket`) pour in front as BDS 1.26.70: water and lava
  replace a nether portal but not an end portal or end gateway (which throw the bucket out), powder snow also replaces
  a nether portal, and water in the Nether boils away (`evaporate`) once the target could take it. What acts on the block in front (fire, shulker boxes, boats, spawn eggs, wax, anchors, golems)
  is `block_dispense_use.go`, on a mob there (brush, saddle, chest, mount armour) `block_dispense_mob.go`, what somebody there wears or
  holds `block_dispense_armour.go`, and what flies `projectile_shoot.go`.
- `actor/player/item_shears.go`: shears carving pumpkins (one seed, wear 1). `actor/player/mob_interact.go`: using an item on a mob runs its minecraft:interact (`mob.Mob.Interact`) and does the item work (hurt_item, use_item, spawn_items, play_sounds, swing): shearing sheep, snow golems, bogged, mooshrooms. Beehives are `actor/player/block_beehive_use.go`; shears in a dispenser are `actor/player/item_shears.go` (`dispenseShears`: a full hive, else the leads of the first entity in front, else the first shearable mob; wear 1, never thrown out; a mob in a chunk that does not tick is sheared by every firing until it ticks), measured on BDS 1.26.70. The entity event response `drop_item` (`actor/mob/responses.go`) drops a sheared sulfur cube's block.
- `actor/player/mob_bucket.go`: buckets past water and lava, as BDS 1.26.60's BucketItem: a water bucket takes cod, salmon, tropical fish, pufferfish, axolotls and tadpoles and an empty one the sulfur cube (the mob's group stack and health go in the bucket's tag, `mob.Mob.Stack`/`Restore`); pouring brings the mob back (with water for water animals); powder snow buckets (a player's and a dispenser's, `Host.placePowderSnow`: into the second layer of a block that can hold a liquid, so a bubble column keeps its place and only its water goes, which leaves a column with no water once flowing water has washed the snow away; a dispenser also puts it over a nether portal); milk (drunk in 32 ticks, clears effects) and milking through minecraft:interact's transform_to_item. `item_bucket.go`'s water boils away in the Nether.
- `actor/player/combat_mace.go`: the mace (`MaceBonus` in the base damage; after a hit with over 1.5 blocks of fall: the fall stops, smash sound and dust, nearby players and mobs pushed away). Wind Burst not built.
- `actor/player/item_trident.go`: tridents (thrown as thrown_trident carrying the item, saved under `Trident`; Riptide sound only, the launch is the client's; Loyalty return, Impaling, Channeling). `ProjectileSpec.StopOnHurt` reads stop_on_hurt. Pistons and projectiles as BDS 1.26.70 (helix-memory research piston-observer-stuck-projectile): projectiles with pushable_by_block (`ProjectileSpec.PushableByBlock`, all but shulker bullets) are pushed out of arms and moved blocks like other actors, and a cobweb or powder snow they flew through leaves its slowdown on them, which their own flight neither uses nor clears; the next push is scaled by it and takes all their speed, so a wind charge fired through powder snow into the cell an arm shoots into hangs where the arm left it (`shape.Slowdown`, `Projectile.pistonPush`, `PistonBox`, helix#64; a stuck one stays stuck while the block it stuck in has a box at the point where it stuck, wherever the push took it, else flies a tick from rest and lies down again only where the ray of its next move meets a block right where it is; so pushed north or west, where the block moving in fills that block half way, it hangs on to it, `test/block/circuit/pistontridenthold_test.go`, helix#10; slime throws a loose one along the push, a block ray that starts inside a box hits the face it leaves by (`shape.RayHits`), a moving block shows a ray its box only in the whole block it was in at the start of the tick (`circuit.MovingBlockRayBox`), a long push jumps through piston bases and end rods as through moving blocks (`shape.Shapes.JumpsThrough`), and the arm does not push as a move starts, only after each step: a trident on a trapdoor pulled by slime sticks in the side of the block beside it, `test/block/circuit/pistontrapdoor_test.go`, helix#70), nothing carries a stuck one with its block: one on top of a block moving sideways steps half a block on each of the move's three pushes while over the block's whole block at the start of the tick (BDS measured: 1.5 blocks from the middle; `test/block/circuit/pistontrident_test.go`), one in the face the block moves to is pushed out of its way, a piston starting to retract knocks the stuck ones touching its arm's block loose for a tick, so one lying in a mob hits it (one entity each time: with multiple_targets false, `ProjectileSpec.SingleTarget`, a flight hits one, and lying down ends the flight), and one staying extended keeps them on the ground (`circuit.Ticker.SetGround`, `Host.PistonGround`; trident killers, `test/block/circuit/tridentkiller_test.go`). Projectiles save BDS's keys: `StuckToBlockPos` while stuck, `actor/player`, `isCreative` (Helix's old inGround, stuckAt, pickup are still read).
- `actor/player/container_brewing.go`: brewing stands as BDS 1.26.60, as a `Chest` with a `machineSpec` and a `BrewingStand` (`Chest.BrewingStand`, `Systems.BrewFuel`, `Systems.BrewResult`, `OnBrew`): blaze powder gives 20 brews, a brew takes 400 ticks and stops when the ingredient changes, every bottle with a mix becomes its result, the block shows the bottles, window data, BDS's slot rules for the window and hoppers (top: ingredient; sides: bottles or fuel; bottom takes bottles). How it brews, its saved fields, slots and window data are `game/container/brewing.go` (`BrewingStand`, which asks its block through `BrewingBlock`). `game/crafting/brewing.go`: the recipes from the CraftingData packet (`Table.Brew`, `HasBrew`, `BrewIngredient`, `BrewBottle`), BDS's PotionBrewing mix order. Drinking potions is not built.
- Structure blocks and /structure as BDS 1.26.70 (measured on a running BDS). `actor/player/structure_block.go`: using the block opens the editor (ContainerOpen of the structure editor type, as BDS; no window kept), the "StructureBlock" block entity (`StructureBlock`, `StructureBlockAt`; every saved key, new ones in Save mode, whose structure_block_type state follows the mode from placement on), the editor's StructureBlockUpdate (creative building + operator commands, reach 14/8.7, size and y offset held to the limits, Save/Load on should_trigger) and redstone's rising edge (`PowerStructureBlock`, hooked through `block/circuit`'s `SetPowerStructure`). `actor/player/structure_store.go`: saved structures in memory, then structure sources (behaviour pack roots, `AddStructureSource`; the server adds its `structures` folder, `Config.StructuresDir`, Helix's own addition, `.mcstructure` under structures/<namespace>/ and for mystructure also structures/), then the world (`Structure`, `SaveStructure`, `DeleteStructure`, `StructureNames`), the size limit (`StructureLimits`, `SetStructureLimits`, vanilla 64 on x and z, zero for none) and the template packets (export of the box now, of a stored structure, preview query). `actor/player/structure.go`: saving (`SaveStructureFrom`; blocks with their block entities and waiting ticks, structure_void left void, entities whose box overlaps the saved box, never players; without blocks an empty index list and palette) and placing (`LoadStructureAt`, `StructureLoad`; mirror then rotation, cells in template order with integrity, the waterlogged rule, block entities moved to their new place with a double chest's partner and a structure block's own box and turn, ticks put back, every neighbour told after all cells are set, entities turned with new unique IDs (`structure_ids.go`: riders, leads and owners follow; a tamed copy belongs to `StructureLoad.Owner`, who placed it, or to nobody), layer-by-layer and block-by-block animation timed as BDS). A save reaching into another region's chunks has those parts run there (`Dimension.RunAt`) and finishes a tick later. A load loads no chunk itself: until its whole area is held and ticks (`AreaTicking`) it waits in `actor/player/structure_queue.go`, then it is placed at once; waiting and running animated loads are saved with the world in BDS's format (`game/structure/request.go`: `Request`) and go on after a restart. `actor/player/mob_spawn.go` and `structure_cart.go`: the mobs and chest carts generation puts into structures. `game/structure/turn.go` (`structure.Turn`, `Keeps`, `Seed`; a structure block placed by a structure turns in `actor/player/structure_block.go`): the turn of cells, entities (whole sizes, BDS's yaw pairing, pitch and motion), structure blocks and block states (BDS's measured tables per state; int `direction` per block kind), integrity's Mersenne Twister draw and `StructureSeed`. `command/vanilla/structure.go`: /structure save, load (two forms, with and without an animation) and delete with BDS's defaults and messages. `world`: `Entity.Saved`, `Entity.ActorBox`, `Region.AppendTickDelays` for saving. Not built: the editor's name prefix hook and the area tracker (no server effect seen), players in saves.
- Command blocks as BDS 1.26.70 (from BDS's code; names, output and edits compared with BDS, not tested in game). `block/commandblock` holds the rules (`Block`, `Table`, `Edit`, `Runner`; tests in `test/block/commandblock`), `actor/player/block_command.go` who may edit, the packets and running the commands. The "CommandBlock" block entity (`CommandBlock`, `CommandBlockAt`; every BDS key, the misspelt `LPCondionalMode` kept; mode = the block: impulse, repeating, chain; kept across mode swaps), using the block opens the editor for a player passing the operator block check (ContainerOpen of the command block type), the editor's CommandBlockUpdate in BDS's order (trimmed command, tracking off clears LastOutput, mode swaps the block keeping facing_direction, conditional_bit, Always Active schedules a run; reply = block change + block entity), redstone (`PowerCommandBlock`: rising edge schedules a run after TickDelay or next tick with ExecuteOnFirstTick, power loss cancels it) and the scheduled tick (`TickCommandBlock`: impulse, repeating with its reschedule, chain walk bounded by maxCommandChainLength, conditional via the block behind's SuccessCount, once per tick, delayed chain blocks scheduling their own tick), both hooked through `block/circuit`'s `SetCommandBlocks`; Always Active blocks schedule again after their chunk loads. Runs go through the command system as `CommandBlockSource` (block centre, custom name or "!", host level); SuccessCount (a comparator's signal), LastOutput/LastOutputParams while TrackOutput is on (resent to viewers), commandblocksenabled and commandblockoutput (successes shown to operators as "[name: message]" in italics) from `Level`. Placement facing in `block/place` (`commandFacing`). /time, /weather and /summon take a command block source. Not built: the script hook on updates.
- `game/item`: an item stack as a value, below players and the world. `stack.go` (`Stack`, tags, name, lore, damage, price; `player.ItemStack` is
  the same type), `enchant.go`, `enchantid.go` (`EnchantSharpness` and the other vanilla IDs), `repair.go` (`RepairRules`: what mends an item in an anvil), `food.go` (`Food`), `banner.go` (`Banner`, `BannerTable`, a banner item's patterns), `book.go` (the pages of a book's tag), `firework.go` (`NewRocket`, `NewStar`, `StarShape`), `adventure.go` (can_place_on, can_destroy, item_lock, keep_on_death), `storage.go` (what a bundle holds and weighs),
  `save.go` (BDS's saved form), `network.go` (what clients are sent), `contents.go` and `writer.go` (big contents, kept apart from the item),
  `old.go` (items of older versions; `Named` reads a name of the game's data, old or with an aux value).
- `game/poi`: the world's points of interest as BDS keeps them, by dimension: `kind.go` (`Types`: the types from the game's list, `ByState`),
  `index.go` (`Index`: points by region of 512 by 512 blocks, `Changed`, `SetChunk`, `Nearest`), `save.go`. `actor/player/host_poi.go` joins it to
  the dimensions. Tests: `test/game/poi`, `test/game/poi/pointsofinterest_test.go`; ore lit by things resting on it: `test/block/blockuse/orelight_test.go`.
- `actor/mob/clocks.go`, `actor/player/mob_save_clocks.go`: what a mob's counting components have left, saved so that no timer starts anew when its chunk loads.
- `test/debug/sim`: `crash_player_test.go` (the server is killed with a player on), `foodeffects_test.go` (food and effects tick by tick, totem, rejoin),
  `death_experience_test.go`; `writtenSteps` in `restart_steps_test.go` are signs, command blocks and vehicles with items over a restart.
  `EntityTarget.VehicleChest` is in `actor/player/command_selector_items.go`; the measured foods are in `test/actor/player/item_food_test.go`.
- `test/actor/player/container_chestloot_test.go`: chests filled from a table and seed hold the same item, count and data in each slot as on BDS,
  read from `testdata/bds_chests.txt` beside it (one recorded chest a line). `entity_splash_test.go` there: the one splash
  an entity that is no mob makes when it falls into water, its place and loudness, and none for what appears under water.
- `game/scoreboard`: the world's scoreboard (`Board`: objectives, identities by `Key`, scores, display slots, `Watch` for changes, `View` for a joining player's state), `filter.go` the selector scores ranges, `scoreboard.go` also BDS's overflow-checked arithmetic (`Add`, `Operate`), `save.go` the `scoreboard` level key (`Load`, `Board.Save`, `Dirty`). The server loads it in `world/open` (`openScoreboard`, `saveScoreboard` with level.dat and on close). `actor/player/host_scoreboard.go` sends changes and the join state (`Host.Scoreboard`, `ScoreKey`); `actor/player/command.go` `matchesScores` is the selector argument. `command/vanilla/scoreboard.go` is /scoreboard, `command/vanilla/executescore.go` /execute if|unless score (a holder is a plain target: one player, entity or name), `command/vanilla/tellraw.go` /tellraw and /titleraw over `command/vanilla/rawtext.go`. Command system: `command.ScoreHolders` (BDS's wildcard target), `Operator`, `CompareOperator`, `WildcardInt`, `ParseSelector`, `SplitArgs`; selector brackets nest (`scores={...}`), `command/scores.go` checks a scores value's grammar for BDS's syntax error; soft enums take any word. `actor/mob/molang.go` answers `query.scoreboard` through `mob.Runtime.Scores`; `actor/player/host_scoreboard.go` also writes the belowname score tag.
- Aim assist priorities as BDS 1.26.70: `game/aimassist`: `Table` gives presets, item categories and kinds of target their numbers (`Held`, `Target`) and works out what each target counts for, for the presets in use (`Join`, `Leave`); `actor/player/player_aimassist.go` keeps those numbers in the actor data of players (`tickAimAssist`) and mobs (`tickAimTarget`), and the global tick sends the table to every client when it changed (`Changes`). A client that joins later hears it at the next change, as on BDS.
- NPCs and their dialogues as BDS 1.26.70 (compared with recorded BDS output): `game/dialogue`: `library.go` reads the scenes of the packs' `dialogue` folders (`Load`, `Library.Find`; the topmost pack has the word), `action.go` the buttons and opening and closing commands (`TypedActions` from an NPC's editor, `SavedActions` from a save, `Data` as actor data has them, `Packet` as an opened dialogue sends them); `actor/mob/npc`: name, text, actions and skin of one NPC, written to its actor data at each change; `actor/player/mob_npc.go`: what players press and type (`handleNPCRequest`), the commands run as the NPC with the player as `@initiator` (`npcSource`), the close five ticks after a button (`tickDialogue`), the save's fields (`npcFields`); `command/vanilla/dialogue.go`: `/dialogue`.
- Functions as BDS 1.26.70 (compared with recorded BDS output): `server/pack`: finds the packs in `behavior_packs`, `development_behavior_packs` and the world's own folder (`.mcpack` too) and stacks those the world lists (`Stack.Files`); `game/function`: `library.go` reads the function files and each pack's `tick.json`, `schedule.go` the scheduled runs, `saved.go` their form in the world's save; `actor/player/command_function.go` runs one (`Host.RunFunction`, limit = functioncommandlimit over nested lines too), `command_functionqueue.go` runs what is due each tick (tick.json, delays, areas that load) on its own goroutine; `command/vanilla/function.go` and `schedule.go` are the commands, `packstack.go` lists the packs. Tests: `test/game/function`, `test/server/pack`, `test/debug/sim/commands_function_test.go`.
- `command/vanilla/execute.go`: BDS 1.26.70's /execute, one struct per chained overload (`execWord` gives BDS's word lists), each with a `Step` that hands contexts on depth first; `actor/player/command_execute.go` is its context (`ContextSource`: origin, executor, position and the entity it came from, rotation, dimension, the region it runs on) with `SourceDimension`, `SourceRegion`, `BlockAt`, `LiquidAt`, `TargetPosition`, `TargetEyeHeight` and `Host.DimensionNamed`. `SourcePlace` is where a command adds an entity: its own region, so the entity is there for the next command of the same tick, else the dimension. `SourcePlayer` gives a context's executor, `SourceHost` its origin's host; selectors use `Host.selectFrom` with the region the command runs on. Bot test: `test/debug/sim/execute_test.go`.
- `command/vanilla/help.go`: /help, by page or by command name, over `Manager.HelpPages` and `HelpOf`.
- `command/vanilla/gamerule.go`: /gamerule and /daylock (alias /alwaysday).
- `world/hold.go`: `Tick(held...)` runs one world tick of dimensions held still (`Dimension.Hold`), region after region on one goroutine, so the same world runs the same way every time (/playback); `Host.HoldClock` (`player_tablist.go`) does the same for what the Host ticks itself.
- `world/randomplan.go`: `Region.Rand()`, the generator of every roll that changes the world: it is world state, so a world put back rolls the same again. Never use math/rand's global functions for such a roll; a mob or player with its own generator uses that. `Dimension.Rand()` is for rolls outside the regions.
- `debug/playback/`: `playback.go` records and runs again; `filming.go` makes a film of an area while the recording runs again (/playback save); `reels.go` is the folder of the films, the only place that turns a name into a path; `show.go` shows a film to the clients only, the world stays as it is (`Region.PaintBlock`, `Held.Veil`, `Host.Appearance`); `place.go` puts a film's end into the world by `Host.LoadStructureAt` (/playback load). `debug/playback/film/`: the file format, which checks everything it reads.
- `debug/playback/image/`: copies the memory a world is made of by following pointers from its roots (`image.go`: `Take`, `Restore` in place, `Types`, `WorldRules`; `walk.go`: the walk, what is left out). A field that belongs to a goroutine, a file or a connection, not to the world, is tagged `image:"-"`. Variables a function captured and changes are not seen: make them fields.
- `actor/player/host_console.go`: `RunAtBlock`, which takes a block command typed on the console to the region that holds the blocks; `Host.RunConsoleAndWait` (`Server.RunCommandAndWait`) holds the regions of the dimensions a command needs until it is done (`world/hold.go`: `Dimension.Hold`), so `@e` finds every region's entities, `RunsOn` lets it work on their players at once and every answer comes back; `RunAtLoaded` refuses a chunk that is not loaded. `actor/player/player_teleport.go`: `EntityTarget.Teleport`, /tp for everything but players.
- Tests of `world`: in `test/world` what a caller of the package sees: views and saving (`world_test.go`), the loaded ring around a zone and
  blasts into it (`edge_test.go`), tickets, holds and declared areas (`ticket_`, `hold_`, `areahold_`), entities that are added, pushed out of a chunk
  that does not tick, released and hidden (`addtick_`, `entitymove_`, `resting_`, `visibility_`), freeze, step and sprint (`tickstate_`), a tick that
  fails (`crash_`) and players flying about (`everyheld_`). `world/inside.go` gives them the few private numbers they need. Beside the code stay the tick queues
  and their backlog, the load pool and flyers, the ways an item is saved with its source (`ties_`, `passage_`, `close_`, `playersaves_`), light, layout of
  regions and caches: they set private state up by hand or check a rule of it.
- `world/entity.go`: `Place` is where a new entity can go: a `Dimension` from anywhere, or the `Region` that runs, whose own chunks take it at once (`Region.Add` in `world/ties.go`; for another region's chunk it joins at the start of that one's next tick). `Region.RunAt` runs at once in the region's own chunks.
- `world/seen.go`, `actor/player/entity_target.go`: entities as other regions' commands see them. While the world has more than one region, each writes down at the end of its tick what a selector asks of its entities (`Seen`, filled in by the `EntityLook`; items and properties once a second), so `@e` from a player or command block sees every dimension as on BDS. `EntityTarget.seen` marks one of another region: commands ask `OnSource`, else queue with `RunOnTarget` (`Entity.Do`, run at the start of that region's next tick; the entity's `orders` go with it from region to region and into a released chunk, so they are done in the order asked); `End` queues what ends one and hides it at once. /ride does not reach other regions yet. `world/resting.go` is the same for released chunks that BDS keeps loaded (views, declared areas, 8 chunks round a ticking area): `Region.release` writes down their awake entities (`Resting`, an index only, the saved chunk stays the truth), `Region.arrive` strikes them out, a sweep once a second forgets those of chunks BDS would have unloaded and that they ticked. A change (`Resting.Do`) loads the chunk and finds the entity by unique ID; asked twice in 10 s, the chunk stays loaded until 10 s after the last time. `test/world/released_test.go`.
- When an added entity first ticks (`Dimension.Add`, `Region.takeAdds` in `world/entityload.go`), as measured on BDS 1.26.70: one added by queued work or a player's packets, before the chunks tick, ticks in that same tick, and players see it first where it starts; one a block's tick adds in its own chunk ticks in that tick too, and is seen first after it; one a block entity, an entity or a circuit adds ticks in the next. `EntityConfig.Added` runs before either: a mob builds its definition there (`Mob.added`), so its first packet has its baby scale, equipment and flags.
- `command/vanilla/loot.go`: /loot, one generic form per target and source, over `actor/player/command_loot.go` (`TableLoot`, `KillLoot`, `MineLoot`; the loot of a mob on another region is rolled there, `ContextSource.RunAtSource`). Every roll of a table starts from `Host.lootContext` (`actor/player/mob_items.go`): difficulty and special multiplier; `test/actor/player/command_loot_test.go` compares how often gear is enchanted with BDS.
- `command/vanilla/music.go`: /music, over `actor/player/player_sound.go` (`Host.PlayMusic`, `QueueMusic`, `StopMusic`, `SetMusicVolume`). `command/vanilla/mobevent.go`: /mobevent, over `game/gamerule` (`MobEvents`, saved under the level key `mobevents`; `Host.MobEvents`).
- `command/vanilla/server.go`: /stop, /save, /setmaxplayers, /changesetting, over `actor/player/player_serversettings.go` (`Host.StopServer`, `SetMaxPlayers`, `SetCheats`, `SaveAll`, `WorldSaver`). `world/open/hold.go`: the server's `WorldSaver`, a copy of the world while it runs; `world/unsaved.go`: `Dimension.SaveAll`. Cheats: `command.Spec.Cheat`, `command.CheatSource`, `gamerule.Rule.Cheat`; `commands.Register` marks every built-in command but those in `withoutCheats`.
- `world/unsaved.go`: what happens to a chunk the store refuses (full or locked disk): a loaded one is saved again later and does not cool, an unloaded one is kept until it is stored or loaded again from memory; Close tries a few times and returns an error for what is left.
- `world/playersaves.go`: `PlayerSaves`, the one way players' data goes to the store, shared by every dimension (`Config.PlayerSaves`, `Server.PlayerStore`): what the store refuses is kept, tried again and read from there when the player joins again. A chunk and a player whose items moved between them (`Region.SaveTied`) are tied until the store has both, and every save of one takes everything tied to it along in one commit (`mcdb.LinkedStore`), other chunks and dimensions included.
- `command/vanilla/spawnpoint.go`: /spawnpoint, /clearspawnpoint, /setworldspawn. `actor/player/player_spawnpoint.go`: a player's respawn point (`SpawnPoint`: bed, anchor or forced, in any dimension; `forcedRespawn` is BDS's place for a forced one) and the world's (`Host.WorldSpawn`, `SetWorldSpawn`).
- `command/vanilla/place.go`: /place feature and featurerule (names from helix-data's command enums) over `actor/player/command_place.go` (`FeaturePlacer`), which `world/generator/trees.go` fulfils with worldgen's features in the running world.
- `command/vanilla/ride.go`: /ride. `actor/player/command_ride.go`: its engine side (`StartRiding`, `StopRiding`, `EvictRiders`, `SummonAt`; `actor/player/command_summon.go` is /summon's own, `CanSummon` and `Summon`, with `placeActor` for all that is no mob (`summonActors`, also the types only a spawner can make; spawners make theirs with it, `actor/player/block_spawner_test.go`; a spawn egg used on an `eggSettable`, a spawner or trial spawner, sets its mob: `actor/player/block_spawner.go`), a leash knot only on a fence; `RideFromAfar` brings a rider and a ride of different regions together, then seats them; `test/actor/player/command_summon_test.go` tests what both make, in the same tick) and the boats and minecarts of /summon (`summonedVehicle`).
- `command/vanilla/spreadplayers.go`: /spreadplayers, moving points apart; `actor/player/player_spread.go` finds the safe place in a column (`SpreadSpot`).
- `command/vanilla/tag.go`: /tag; the tags live on `world.Entity` (`world/tags.go`), which saves them with every entity.
- `command/vanilla/title.go`, `command/vanilla/say.go` (/say, /me, /list, /kick; `messageText` turns selectors in a message into names), `command/vanilla/playsound.go` (/playsound, /stopsound), `command/vanilla/screen.go` (/hud, /camerashake, /playanimation), `command/vanilla/xp.go`.
- `command/vanilla/blocks.go` (/setblock, /fill, the shared `blockSpace` and `box`), `command/vanilla/clone.go`, `command/vanilla/testfor.go` (/testfor, /testforblock, /testforblocks): BDS 1.26.70's block commands. `actor/player/command_blocks.go` is their engine side: `ParseCommandBlock` (block and `command.BlockStates`, with BDS's errors), `PlaceCommandBlock`, `CopyBlock`/`PasteBlock`, `SettleCommandBlock` (turns a torch set without a direction to its holder), `TickFilledBlock` and `TellCopiedBlock` (what blocks set by /fill and /clone do once their neighbours were told; `CircuitHooks.ArmAlone` finds a piston's arm with no piston), `halfAlone` (half a door, bed or double plant, which a structure leaves out). `test/debug/sim/commands_test.go` replays lines with BDS's answers: add new commands' cases there. `commands_answers_test.go` beside it has /execute if score, /loot and /structure load, `commands_permission_test.go` the console's /permission set and /tell.
- `test/debug/sim/commands_answers_test.go`: what commands answer, as recorded from BDS, with a lone "*" as a target (`TestStarTarget`).
- Restarts, in `test/debug/sim`: `restart_containers_test.go` (every kind of container keeps what was put in and taken out), `restart_leash_test.go` (leads over chunk and region borders), `crash_test.go` (a server killed while items move: each is there exactly once), `crash_player_test.go` (the same while a player moves items by hand, dies and travels), `restart_steps_test.go` (three rounds of changes with restarts between them against one server without; `writtenSteps` adds signs, command blocks, crafters, books and vehicles with items), `restart_tickingarea_test.go` (a far ticking area is alive after every start: `Host.HoldTickingAreas` in `actor/player/host_tickingarea.go` runs once all that brings a chunk to life is hooked up). `test/world/open/clock_test.go`: the clock and its pause, whoever saved the world. `test/debug/sim/foodeffects_test.go`: exhaustion, effects, totems, health over a rejoin and eggs on trial spawners some ticks later, as measured on BDS 1.26.70. `test/debug/sim/commands_answers_test.go`: BDS's recorded answers of /execute if score, /loot and /structure load. `actor/player/container_stationfields_test.go`: stations give an item back with the data Helix does not know.
- `command/vanilla/locate.go`: BDS 1.26.70's /locate structure <structure> [useNewChunksOnly] and /locate biome <biome>, and /locate poi <type or #group> (`game/poi`) (game directors; StructureFeature soft enum `LocateStructures`, BDS's old one-word aliases, `LocateStructureName`; messages and the horizontal cut distance as BDS). It asks the source's dimension: `world.StructureLocator`/`BiomeLocator` (`Dimension.LocateStructure`, `Structures`, `LocateBiome`; `generator` hands them to worldgen's `Locate`/`LocateBiome`, BDS's search order); useNewChunksOnly skips start chunks the store has (`ChunkSaved`, `Dimension.Store`). Not built: the poi form. `cmd/helix/tpstructurecmd.go` is the `-testcmds` /tpstructure <structure> [next]: the same search off the tick (the dimension that has the structure; Nether coordinates scaled), a standing spot read from `Dimension.GenerateScratch` chunks (inside underground structures, else the surface), then `Player.Teleport`; "next" skips the start chunks already visited.
- `command/vanilla/`: Helix's built-in commands, one file each (`give.go`), public API only, `Register` called by `server.go` for the owner "minecraft". New ones go here as their own file plus an entry in `all`. `host_events.go`: BDS 1.26.70's /event entity <target> <eventName> (game directors): `player.RunEntityEvent` and `Mob.RunEvent` (`actor/player/entity_data.go`) run the event of a mob's own file; "commands.event.success" lists the entity types that ran it and "commands.event.error.failed" those that could not (no such event, a loop, vetoed; players and non-mob entities have no events in Helix), each type once; empty name "commands.event.error.empty".
- `internal/playertest`: `Open` gives a test in `test/` a flat world with one player without a client, made by `actor/player/inside.go` (`InsidePlayer`), as the tests inside `actor/player` get theirs; `World.In` is the player's private state, `World.HostIn` the host's, and `Mob`, `Ride`, `Minecart`, `Boat`, `Projectile` and `Item` give theirs. Its difficulty is normal. `World.Drop` drops an item that may be picked up at once. `OpenLine` is a world with a line of rails (or any block), `OpenPool` one with a pool, `OpenFloor` one with mobs, fire and a stone floor under the player, where `World.Settled` spawns a mob beside it; `OpenHost` makes a host with a plugin's listeners and no world, `World.Join` adds a player with chunk zones. `World.HostIn.Systems` are the steps of the game (`Systems`): call those before opening a private name. `internal/regiontest` opens the world, places blocks by name and finds the ground for both; its `scenes.go` lays the rails, the pool and a stone floor (`actor/player/vehicle_scene_test.go` calls it for the tests inside), its `logs.go` has `PacketLog` (what a viewer was sent), `LevelStore` (level keys in memory) the waits for a zone and for ticks, and `TickLog` (a ticker that notes scheduled ticks). Take a private state once before a benchmark's loop: making it allocates.
- Tests of `actor/player` from outside, in `test/actor/player`: fighting in the `combat_` files (`combat_hit_test.go`: foods, armour enchantments, knockback, what armour goes on; deaths, equip sounds, falling, Lunge, frostbite, burning mobs), doors, scaffolding and shulker boxes in the way of what moves in `block_solid_test.go`, the server's side in the `host_` files (explosions, systems of plugins, vanilla's mining numbers, tuning, tick state, the spawn point's chunks, a plugin's own events), enchanting tables, anvils, grindstones and Mending in `item_enchant_test.go`, smithing tables in `container_smith_test.go` (both on `container_station_scene_test.go`: a player at a block with a window, who clicks it and asks for items as a client does), enchantments in `item_enchant_sim_test.go` (hits, bows, crossbows, maces), `item_enchant_misc_test.go`, `item_looting_test.go`, `item_fortune_test.go`, `item_trident_enchant_test.go` and `mob_gear_enchant_test.go` (what a mob wears and holds), items in the other `item_` files (saves of older versions, adventure stacks, bundles, Frost Walker and frosted ice), dropped items in `item_drop_test.go` (a refused drop) and `item_actor_test.go` (sliding, thrower, where from), fishing hooks and what a projectile pushes in `item_fishing_test.go`, projectiles in `projectile_test.go` (their numbers, sticking, the void), out of a dispenser in `projectile_dispense_test.go` and fire charges in `projectile_fire_charge_test.go`, hoppers, droppers and dispensers in `container_machine_test.go`, with full or odd containers in `container_machinetarget_test.go` (`machineSceneOf`, crafters too) and blocks with slots of their own in `container_hopperslots_test.go`, shears and armour out of a dispenser in `item_shears_dispense_test.go` (`newShearScene`) and `block_dispense_armour_test.go`, their events in `container_transfer_test.go`, looms and shields in `container_loom_test.go`, blocks in the `block_` files (sniffer egg, dried ghast, copper chest, cobweb, the redstone settings), what falls in the `entity_` files (ticks TNT and sand live, cobwebs), single mobs in the `mob_` files (blaze, breeze, ghast, sniffer, copper golem, nautilus, wither), the permission screen in `player_permission_levels_test.go` (`newPermissionGame`), handlers and wraps of plugins in `player_hook_test.go`, listeners in `event_global_test.go` (scopes, Global) and `event_listen_option_test.go`. `test/world/waterlog_test.go`: blocks that keep the water they are put in. `internal/playertest` builds their worlds and uses items as a client does (`UseHeld`, `Draw`); `actor/player/inside.go` makes their player and opens its private state, `host_inside.go`, `vehicle_inside.go` and `entity_inside.go` beside it that of the rest. Inside stay the tests of private numbers, caches and texts: every `debug_` one, `combat_blast_ray_test.go` (against the slow walk it replaced), `event_lists_test.go` (fires every event), `event_bench_test.go`, `block_hotblock_test.go` (against the slow search), and of `item_enchant_test.go` the draws, their generator, the list rules and what a request may name. A test never skips for a block, item or mob vanilla has: it fails.
- `internal/testwait`: `Limit`, how long a test waits for something before it fails; every wait uses it, none has a limit of its own.
- `internal/regtest`: vanilla's registry and block loot for tests. `Vanilla` is built once per test binary and shared; `Own` is a registry of the test's own, for one that changes recipes. `FailingStore` is a world store that refuses chunks when told.
- `game/particle`: particle effect names: the vanilla resource pack's 192 (`vanilla.go`, generated from Mojang's bedrock-samples by `game/particle/internal/gen`: regenerate, do not edit), `Vanilla`, `IsVanilla`. `world/particle.go`: `Region.SpawnParticle` and `SpawnParticles` (a burst within a spread) for every player whose client has the chunk, `ParticlePacket` (the one place the SpawnParticleEffect packet is built, with its dimension), `SpreadOffset`. `Player.SpawnParticle` and `SpawnParticles` (`actor/player/player_data.go`) show one to a single player. `command/vanilla/particle.go`: BDS's /particle.
- `command/`: the command system, no player or world imports: `Spec`/`Define` (struct overloads read by reflection in `params.go`), `Builder`, `Manager` (copy-on-write table behind an atomic pointer, `Register` by owner, `Wrap`, `Execute` with panic recovery), `parse.go` (scanner, selectors, reading arguments, BDS's error keys from en_US.lang), `match.go` (overload matching: optional arguments may stand before required ones; who may use a selector), `help.go` (what /help says of the commands a source may run), `packet.go` (AvailableCommands, the same for everyone, with each command's level and the limits of list words clients keep back (`Limit`, `SetEnumLimits`), soft enums (a `PrefixedEnum`, `params.go`, has words that all start with the same characters, as the # of a group; `text.go` reads them), chained subcommand sets for commands with a `Chain`), chained commands (`Chain` reads the rest against the same overloads with selectors left unresolved; `CommandLine` is a whole command as an argument, checked while reading, run with `CommandLine.Run`; `chain_test.go`), `vanilla_enums.go` (generated from a dump of BDS 1.26.60's enums: regenerate, do not edit). `actor/player/command.go`: `CommandSource`, `SourcePlayer`, selectors over `Player.State` (`actor/player/player_state.go`, a seqlock any region may read, published at the end of each player tick), the Item/Block/EntityType/Biome lists, sending the list and handling CommandRequest. `cmd/helix/testcmd_register.go` puts the `-testcmds` stand-ins on it.
- `world/entityview.go`: which players may see an entity besides range and `EntityConfig.VisibleTo`: every entity is visible or hidden by default (`SetVisibleByDefault`, atomic) and each player's entity keeps, by unique ID, the entities it sees the other way (`InvertVisibility`, `MaySee`); the visibility scan reads both, and hiding wins over `StaySeen`. `actor/player/player_visibility.go`: `Player.HideEntity`, `ShowEntity` and `CanSee` for any `AnyEntity`, kept per plugin (an entity stays the other way while any plugin that asked is on; `Host.refreshVisibility` runs on every plugin toggle), hidden players kept off the player list (`unlisted`, which `global.join` reads), hidden items not picked up (`tickPickup`).
- `actor/player/player_data.go`: what a plugin reads and changes about a player by the names plugins know from other servers: place (`Position`, `EyePosition`, `Rotation`, `Location`, `EyeLocation`, `BlockPos`, `Direction`, `Facing`, `PlayerState.Location` from anywhere), `GameMode` (the world's for `GameModeDefault`), movement (`OnGround`, `InWater`, `Climbing`, `Sneaking`, `Sprinting`, `Swimming`, `Crawling`), turning (`SetRotation`, `LookAt`), flight (`AllowFlight`, `SetFlying`, `FlySpeed`), numbers (`MovementSpeed`, saved with the player; `MaxHealth` through `TuneMaxHealth`; `Absorption`; `TotalExperience`), the login (`Ping`, `Locale`, `DeviceOS`, `DeviceModel`, `ClientVersion`, `Protocol`, `Address`), `Kick` and `Transfer`. Air is `Player.Breathable`. `world/entity.go`: `Location` (dimension, position, rotation), `Rotation.Direction` and `LookVector` (the one look vector every system uses) and `BlockAt` (the block a position is in).
- `game/weather`: BDS's weather: `Weather` (rain and thunder levels, timers, /weather, sleep clearing it, level.dat's four values) ticked on the player package's global owner, and `Ticker`, the overworld's `world.Config.Weather` (lightning, ice, snow on every ticking chunk; `RainingAt` and friends, which farm, fire and players read). `actor/player/host_lightning.go` is the bolt, `actor/player/player_fog.go` the /fog stack, `command/vanilla/weather.go` and `command/vanilla/fog.go` the commands.
- `actor/player/player_achievement.go`: `Player.awardAchievement`, the one way the server tells a client it earned an achievement (an Event packet, or AwardAchievement for the newest IDs; the client makes the award, the server keeps no record, as BDS), and the mob conditions: a ghast hit by its own fireball from a player (1000 damage), a skeleton of any kind killed by an arrow from 50 blocks, a frostbite killed by an ice ball, a strider ridden 50 blocks through overworld lava, a witch poisoned by a splash potion (`effect_potion.go`), a pig falling under its rider, a bred mule (`mob_breed.go`), a cat's gift, a bucketed fish (`mob_bucket.go`), a full set of netherite armour and swimming in lava with Fire Resistance. Also a trade below the base price (`container_trade.go`), a dolphin fed for the first time (`mob_tame.go`), all three froglights held (counted when what the player holds changed), TNT given to a sulfur cube (`mob_interact.go`), a honey bottle taken from a hive (`block_beehive_use.go`) and the regeneration axolotls give the killer of what they hunt (`Mob.HelpKiller`, `actor/mob/celebrate.go`). Scaffolding on the top block of the world is awarded in `player_scaffolding.go`. To everyone near: a star rocket with trail and twinkle from a dispenser (`item_firework.go`), a conduit still whole at its next look (`block_conduit.go`), a crafter made by a crafter (`container_crafter.go`, `awardCrafter`). To one player: dried kelp blocks lighting a furnace they look into (`container_furnace.go`), a sculk catalyst taking the death of a mob they hurt (`block_sculk_catalyst.go`), posing a fully dressed armour stand with an item held like a tool (`entity_armorstand.go`). `Host.achievementsOn` is what StartGame says: the world gives achievements, its cheats are off and it is not creative.
- `actor/player/item_windflight.go`: `windFlight`, a player thrown up by a wind charge or a mace smash until it lands, swims, is teleported or is slowed after 40 ticks; the achievement comes when a flight that got 7 blocks above its start ends.
- `actor/player/player_buildachievement.go`: the achievements for what stands or happens in the world, given to everyone near (`awardNear`: a full beacon, a built wither, a piston pulled back by the piston it pushed), everyone in the End (`AwardDragonRespawn`) or everyone online (`awardEveryone`: three hoppers between chests and one furnace, an item a hopper took from a chest cart or chest boat put in a chest), and to who fills the last frame of a wall of 3x3 explored maps (`awardMapRoom`). `block/circuit/circuit_setup.go` tells it of hoppers and pistons (`AchievementHooks`).
- `actor/player/event_facts.go`: the facts BDS tells a player's client in an Event packet, from which the client counts achievements, whatever the achievements setting says: a mob killed (`killFact`), a boss killed, to everyone who hurt it (`bossFact`), the player's own death (`deathFact`), copper waxed or unwaxed (`waxFact`), a target hit or a bell rung by a projectile (`projectileFacts`); what last hurt the player goes in its own packet (`sendLastHurtBy`, from `vanillaTakeHit`), as does an item used up (`sendUseDone` in `item_food.go`); a dimension change is sent by `arrive` in `portal.go`, a vault opened by `useVault`. `actorTypeOf` is BDS's actor type number.
- `actor/player/event_actions.go`: `LoginEvent` (`Host.Login`, the server's "plugins" login step before login success), `KickEvent` (`Kick` waits for the player's tick when it has listeners), `CommandEvent` (`handleCommandRequest`), `HeldSlotEvent` (`chooseSlot`, from MobEquipment and an item use's slot; `HeldSlot`, `SetHeldSlot`, `sendHotBar`), `ItemPickupEvent` (`vanillaPickUp`), `AttackEvent` and `EntityInteractEvent` (`useOnEntityAllowed` in `handleUseOnEntity`, before every kind of entity's own use), `SwingEvent` (`handleAnimate`), `BedEnterEvent` (`bedEnter` between `sleepCheck` and lying down; `BedResult`) and `BedLeaveEvent` (end of `stopSleep`).
- `actor/player/combat_lifeevents.go`: `DeathEvent` (`decideDeath`, fired from `vanillaTakeHit` before `Systems.Die`, which reads the choice through `deathChoice`), `RespawnEvent` (`decideRespawn` when the client presses respawn, `respawnSet` on its respawn action) and `GameModeEvent` (fired by `SetGameMode`). `command/vanilla/gamemode.go`: BDS's /gamemode. `command/vanilla/commands.go` holds what the commands share: `targetsOr`, `players`, `onEach` (a target on the runner's region answered at once, one elsewhere on its region's tick).
- `server/form`: Bedrock's forms as clients read them (`ActionForm`, `ModalForm`, `CustomForm` and its elements) and `Read`, which checks an answer against its form (`Response`), no player imports. `actor/player/player_forms.go`: `SendForm`, `CloseForms`, the forms waiting by ID (`maxForms`) and the ModalFormResponse handler. `actor/player/player_forms.go`: titles, the action bar, popups, tips and toasts. `actor/player/player_hud.go`: a player's own boss bar (`BossBar`). `actor/player/player_hud.go`: a sidebar of lines (`Sidebar`, the `helix:sidebar` objective). `actor/player/player_sound.go`, `world/sound.go`: `PlaySound`, `StopSound`, `StopAllSounds`, `Region.PlaySound` and `SoundPacket`.
- `actor/player/command_selector.go`: what a target selector's arguments ask of a player or entity (`selectorFilter`: box, rotation, dimension; `actorShape`: families and boxes of entities that are no mobs, from their definitions); `actor/player/command_selector_items.go` for hasitem (`itemsSeen` is a player's items for other regions; `EntityTarget.VehicleChest` is the slots of a cart or boat that carries some), has_property and haspermission, read by `command/selectorfilter.go`; `actor/player/command.go` picks, sorts and counts.
- `actor/player/player_camera.go`: the player's camera (`SetCamera`, `ClearCamera`, `Camera`, `FadeCamera`, `SetFieldOfView`, `TargetCamera`, `AttachCamera`, `PlayCameraSpline` and their opposites) and `TargetUniqueID`; the presets are `registry.Registry.CameraPresets`, sent at join. `command/vanilla/camera.go` is /camera set, `command/vanilla/cameraeffect.go` its other forms.
  The same file has `SetControlScheme` (/controlscheme, in `command/vanilla/cameraeffect.go`; `data.CameraTakesScheme` says which camera takes which) and `SetAimAssist` (/aimassist, `command/vanilla/aimassist.go`; given only while the client allows it).
- `actor/player/player_looks.go`: name and score tags (`NameTag`, `SetNameTag`, `ScoreTag`, `SetScoreTag`, `showData`; `spawnPackets` in `actor/player/player_view.go` carries them to players who see the player later), `SendBlock`, `ResetBlock`, the HUD (`HUDElement`, `HideHUD`, `ShowHUD`) and camera shakes (`ShakeCamera`, `StopCameraShake`). `actor/player/block_sign.go`: `SignEditEvent` (fired in `handleBlockActorData`) and `OpenSign`. `ExecuteCommand` is in `actor/player/command.go`, `CanPickUp` and `SetCanPickUp` in `actor/player/item_drop.go`.
- `actor/player/combat_stateevents.go`: `HealEvent` (`heal`, from Regeneration, Instant Health, peaceful and food regeneration), `EffectEvent` (`effectGiven` in `GiveEffect`, `effectTaken` in `removeEffect`), `ItemDamageEvent` and `ItemBreakEvent` (`wearStack` in `actor/player/item_durability.go`, split into `wearDamage` and `applyWear`), `EmoteEvent` and the emote relay (`handleEmote`, `emoteEvery`).
- `actor/player/item_food.go`: `FoodEvent` (`hungerTo`, from `feed` in `actor/player/item_food.go` and the burn and peaceful hunger in `actor/player/player_hunger.go`) and `Exhaust`. `actor/player/portal.go`: `PortalEvent` (`portalAllowed` in `enterNetherPortal` and `enterEndPortal`), `DimensionChangeEvent` (`finishArrival` in `actor/player/portal.go`, from `portalState.from`) and `Host.Dimension`. `actor/player/player_spawnpoint.go`: `SpawnPoint`, `SetSpawnPoint`, `ClearSpawnPoint` and `SpawnSetEvent` (`spawnSet`, from `setBedSpawn` in `actor/player/block_bed.go` and `setAnchorSpawn` in `actor/player/block_respawnanchor.go`); `sendSpawnPoint` (the player-type SetSpawnPosition BDS sends on join, when a bed, anchor or `SetSpawnPoint` sets it, and cleared) and `forgetSpawn` (a gone bed or anchor: BDS's notValid message, cleared). `SkinChangeEvent`, `Skin`, `SetSkin` and `showSkin` are in `actor/player/player_skin.go`, `BookEditEvent` in `actor/player/item_book.go`.
- `actor/player/mob_events.go`: `MobHurtEvent` (`Hurting`, the `mob.HurtingHooks` hook that `hurt` in `actor/mob/hurt.go` calls once the damage sensors and hurt time let a hurt through) and `MobDeathEvent` (`dropsOfDeath` in `hurtWith`: `deathItem` keeps the death's drops from `dropInventoryOnDeath`, `dropOnDeath` and its helpers for the event, and `dropExperience` gives the event's experience). `actor/player/mob_api.go`: the mob API plugins use.
- `actor/player/mob_spawn.go`: `MobSpawnEvent` and its `SpawnReason`s. A mob made with `newMob` goes into the world through `spawn` (or `spawnAllowed` first, where blocks or another mob must wait for the answer: golems, transformations), which fires the event on the mob's region once `mob.Mob.Ready` has run its definition (a natural spawn gets the zombie family's spawn bonus first); `spawnMobFor` is `SpawnMob` with the event. A peaceful world refuses what `mob.LeavesPeaceful` (`actor/mob/class.go`) names. What makes an entity takes a `world.Place`: a dimension, or the region that runs.
- `actor/player/item_events.go`: `ItemSpawnEvent`, `ItemDespawnEvent` and `ItemMergeEvent`, and the item API plugins use. The game's own items go into the world through `spawnItemFor` (`item_actor.go`), which asks first; `spawnItem` (and `SpawnItem`) does not. `merge` asks before two items join, then checks again that they still may.
- `actor/player/entity_removeevents.go`: `EntityRemoveEvent` (`OnEntityRemove`) and `RemoveReason`: an entity other than a player leaving the world without dying, not cancellable. `Host.entityRemoved` is the one place it fires; each non-death removal path calls it once behind its kind's gone flag: a mob's despawn (`mob.go`, an ended mob that is not dead), `/remove` (`player_remove.go`), the plugin `Remove` methods of mobs, items and projectiles, the vanilla void (`player_void.go`, guarded by `world.Entity.Removed`), item, orb and stuck-arrow lifetimes, transformation, bucket capture, a bee entering its hive and a mob going through a portal. Deaths, pickups, merges, hits and explosions fire their own events instead; a chunk unload saves and fires nothing. `ItemDespawnEvent` still fires first for an item and can keep it.
- `actor/player/block_growth.go`: `BlockGrowEvent`, `BlockSpreadEvent`, `BlockFadeEvent`, `MoistureChangeEvent`, `StructureGrowEvent` and `BlockFertilizeEvent`. `hookBlockChanges` sets the farm package's guard (`block/farm/guard.go`: `Change`, `GuardFunc`, `change` and `mayGrow`, which the growth code calls before it sets blocks) to `farmGuard`, which fires the event for the change's kind.
- `actor/player/block_fireevents.go`: `BlockIgniteEvent` and `BlockBurnEvent`. `hookBlockChanges` sets the fire package's guard (`block/fire/fire.go`: `Change`, `GuardFunc`, and `goOut`, which all fire going out goes through) to `fireGuard`, which fires the event for the change's kind; flint and steel and lightning ask `igniteAllowed`.
- `actor/player/block_liquidevents.go`: `BlockFromToEvent` and `BlockFormEvent`. `hookBlockChanges` sets the liquid package's guard (`block/liquid/liquid.go`: `Change`, `GuardFunc` and `allowed`, which `spreadTo`, `solidifyOnce`, `lavaUnderWater` and lava falling into water ask before they set blocks) to `liquidGuard`, which fires the event for the change's kind.
- `actor/player/block_circuit_events.go`: `PistonExtendEvent`, `PistonRetractEvent`, `NotePlayEvent` (and `Instrument`) and `BlockDispenseEvent`. `Host.CircuitGuard`, which the server sets as the circuit package's guard (`block/circuit/circuit_setup.go`: `Change` and `GuardFunc`; a piston's `ask` and `playNote` ask it), fires the piston and note events; `Dispense` (`actor/player/container_machine.go`) asks `dispenseAllowed` before a dispenser or dropper fires.
- `actor/player/item_bottle.go`: a glass bottle used on a block as BDS 1.26.70 (`fillBottle`, from `useSpecialOn`): a dragon's breath cloud within 10 blocks of the player on x and z whose current radius covers the click point gives a bottle of dragon's breath and adds a pickup (radius -0.5 each, `AreaEffectCloud.currentRadius`); else a still water block clicked gives a water bottle and stays. A cauldron is left to its own use. The last bottle is replaced in hand; otherwise one is used (none with instant build) and the filled one is given or dropped. Sound bottle.dragonbreath or bottle.fill, game event fluid_pickup.
- `actor/player/item_bucket.go`: `BucketFillEvent`, `BucketEmptyEvent` and `BucketEntityEvent`. `fillBucket` (`actor/player/item_bucket.go`) finds the source with `bucketSource` and asks before taking it; `pourLiquid`, `pourMobBucket` and the powder snow bucket ask before anything changes, a snow layer the bucket empties into broken (`breakSnow`) only once let through; water in an ultra-warm dimension (the Nether) boils away instead of going in (`evaporate`, shared with a dispenser's pour); `bucketMob` (`actor/player/mob_bucket.go`) asks before a mob is caught, sending the held item again when refused.
- `actor/player/vehicle_ride_events.go`: `MountEvent`, `LeashEvent` and `UnleashEvent`. `mount` (`actor/player/vehicle_riding.go`) and `mountMob` (`actor/player/mob_ride.go`) ask `mountAllowed` once the seat would take the player (`ride.Vehicle.CanAdd`, `mob.Mob.CanAddRider`); `leashMob` (`actor/player/mob_breed.go`) asks `leashAllowed` with what `mob.Mob.LeashInteraction` says the use would do, sending the held lead again when a leash is refused.
- `actor/player/host_worldevents.go`: `ChunkLoadEvent` and `ChunkUnloadEvent`, fired by `Host.chunkHooks`, which every dimension gets (`world/chunkhooks.go`: `ChunkHooks` and `Dimension.SetChunkHooks`). A region's `arrive` runs `Loaded` once the chunk is set up and the work waiting for it ran, letting that work's holds go only after; `release` runs `Unloading` before the chunk is saved.
- `actor/player/vehicle_events.go`: `VehicleDamageEvent`, `VehicleDestroyEvent`, `HangingBreakEvent` (and `HangingCause`) and `HangingPlaceEvent`. A boat's and a minecart's hurt (`actor/player/vehicle_boat.go`, `actor/player/vehicle_minecart.go`) ask `vehicleDamaged`, then `vehicleDestroyAllowed` before breaking; a painting (`actor/player/entity_painting.go`) asks `hangingBreakAllowed` before coming down and `hangingPlaceAllowed` before it is hung, which may swap its motive.
- `actor/player/container_menu.go`: `Menu`, `MenuKind`, `Host.NewMenu` and `Player.OpenMenu`. A menu's inventory has `menuHolder` as holder, so the window code (`actor/player/container_window.go`) treats it as any container; `showStandIns` shows named stand-in blocks at `menuSpot`, `tickMenu` opens a double chest's window once they are paired (`menuPairTicks`) and `leaveMenu` shows the world's blocks again on close.
- `actor/player/player_clock.go`: per-player time (`SetPersonalTime`, `ResetPersonalTime`, `PersonalTime`, `SeenTime`) and weather (`SetPersonalWeather`, `ResetPersonalWeather`, `PersonalWeather`). The clock's syncs (`actor/player/player_clock.go`) send each player `seenClock` through `syncClockOf`; the world's weather events (`actor/player/host_weather.go`, under `weatherMu`) skip a player with weather of its own.
- `actor/player/mob_events.go`: `TameEvent` and `BreedEvent`. `Mob.MayTame` implements `mob.TameHooks`, which `mob.Mob.Tame` hands to the entity library as `state.Env.CanTame` for the one try; `Born` (`actor/player/mob_breed.go`) asks `breedAllowed` once the baby is made, before it spawns.
- `actor/player/container_trade.go`: `TradeEvent`, asked by `craftTrade` (`actor/player/container_trade.go`) before a trade request takes anything. `DismountEvent` is in `actor/player/vehicle_ride_events.go`: `getOff` (`actor/player/vehicle_riding.go`), which sneaking (`actor/player/player_input.go`) and the leave button (`actor/player/container_window.go`) call, asks it and sends the seat again when refused. `CombustEvent` is in `actor/player/block_fireevents.go`, asked by `Player.SetOnFire` (`actor/player/combat_burning.go`) and `Mob.SetOnFire` (`actor/player/mob_living.go`).
- `game/trade`: what villagers trade by. `table.go` reads the trade tables of helix-data, `make.go` makes a trader's offers from one (the random draws in BDS's order; `actor/player`'s `offerMaker` is the trader), `offer.go` an offer's price, demand, discounts and restock, `save.go` the offers' tag for the save and the trade window. Tests: `test/game/trade/table_test.go`.
- `actor/player/host_worldevents.go`: `LightningStrikeEvent` (`Host.StrikeFor`, which the world's thunderstorms, Channeling tridents and lightning rods strike through), `TimeSkipEvent` (`skipNight`, the sleepers' jump to morning) and `WeatherChangeEvent`/`ThunderChangeEvent`, fired from the weather's `Guard` (`weather.Change`, set by `Host.SetWeather`). The weather asks its guard with no lock held; `gen` lets a command or a night slept through that lands meanwhile stand over the cycle's change.
- `actor/player/projectile_owner.go`: who shot a projectile and who may pick it up once it is stuck, as BDS: the shooter is kept and saved by unique ID (`shotBy`, `findOwner`, `saveOwner`, `loadOwner`), nobody takes what a mob shot, a trident with Loyalty is only its owner's (`mayPickUp`, `giveTrident`). Tests: `actor/player/projectile_owner_test.go`.
- `actor/player/projectile_events.go`: `ProjectileLaunchEvent` and `ProjectileHitEvent`. A projectile is made with `newProjectile` (`projectile.go`), set up, then put in the world by `launch` (`launchAllowed`, then `add`); a trident asks first and adds after its wear. `apply` asks `hitAllowed` before a hit's effects and reports whether the hit happened, so `fly` lets a refused one fly on; the projectile API plugins use is at the end of the file.
- `command/vanilla/difficulty.go`: /difficulty by name, letter or 0-3. `actor/player/host_worldevents.go` `Host.SetDifficulty`: the live difficulty (`Host.Difficulty`, an atomic every system reads instead of `Level.Difficulty`, which is only the value the world opened with), sent to everyone, fire spread updated, saved to level.dat with the next level save.
- `block/fire`: fire and soul fire (`Ticker`, wrapping `block/liquid` in the default ticker chain; `Rules` from level.dat, `PrimeFunc` for TNT) and lava setting fire on random ticks. `actor/player/combat_fire.go`: flint and steel (`lightFire`), the fire charge (`useFireCharge`) and putting fire out when breaking starts (`putOutFire`). Block flags fire reads come from `registry.Properties` (`FlameOdds`, `BurnOdds`, `LavaFlammable`, `Material`) and `registry.Biome.Humid`.
- `block/sign/`: what signs hold and how they turn (`Sign`, `Entity`, `Table`, `BackFaces`). `actor/player/block_sign.go`: signs and hanging signs (`signEntity`, BDS's FrontText/BackText/IsWaxed block entity, placing for both items, `useSign` with dyes, glow ink, ink and honeycomb, `sign.Table` for which item and blocks belong together, read from what each sign drops, the editor lock and `handleBlockActorData` for the client's edit, `SignAt`, `SetSignAt`); `block/attach` holds standing and wall signs like banners and ceiling hanging signs like lanterns.
- `actor/player/item_banner.go`: banners (`bannerEntity`, BDS's Base/Type/Patterns block entity, placing, drops through `blockEntityDrops`, `BannerAt`, `SetBannerAt`, `item.BannerTable` from helix-data's banner table of `items.json`, changed through `Setup.Banners`); `block/attach` holds them (solid material below or behind). `actor/player/container_loom.go`: the loom's window and action (`Systems.Loom`, `OnLoom`), UI slots 9, 10, 11. `actor/player/combat_shieldbanner.go`: BDS's shield + banner special recipe (`Systems.ShieldBanner`, `OnShieldBanner`), reached through `crafting.Table.Special` (multi recipes by network ID to UUID) from `craftRecipe`; other special recipes go to `craftSpecial` too, which picks each one's system by UUID. `actor/player/container_craftrepair.go`: BDS's repair item special recipe (`Systems.CraftRepair`, `OnCraftRepair`), reusing the anvil's repairable component rules and the enchantment add rule for curses. `actor/player/container_craftpot.go`: BDS's decorated pot special recipe (`Systems.CraftPot`, `OnCraftPot`), four sherds or bricks to a pot with those sides. `Player.SetHeldDamage`, `Held`, `MaxDamage` and `ItemStack.Damage` set and read wear directly (no Unbreaking roll, never breaks); `-testcmds` adds /damageitem.
- `block/circuit/bell.go`: bells (`Ticker.RingBell`, `bellEntity`); one that warns calls the function set with `Ticker.SetBellHeard` (`world/open/blocks.go` sets `Host.BellHeard`, which makes villagers near hide). Tests: `test/block/circuit/bell_test.go`. `actor/player/container_crafter.go`: crafters, as a `Chest` with a `machineSpec` like hoppers (`Chest.craft`, `handleToggleCrafterSlot`); which slot takes an item, the slots turned off, the comparator and the orientations are `game/container/crafter.go`. What anvils and grindstones make is `game/container/anvil.go` (with the repairs of two items, `RepairPair`, and what they ask of the server, `ItemRules`) and `grindstone.go`; their events, actions and wear are `actor/player/container_anvil.go`. Crafters make the special recipes too: `CraftRepairFunc`, `CraftPotFunc` and `ShieldBannerFunc` take the `Host`, since a crafter has no player. `actor/player/container_machine.go`: hoppers, droppers and crafters moving items; `Host.machineTargetAt` is what a dropper or crafter has in front (container, chest cart or boat, pot) and `Chest.giveOne` fills it by the slots that one takes; a dropper keeps an item that has no room.
- `block/circuit/circuit_setup.go` makes the redstone component of each kind of block; `block/circuit/piston_moving.go` is the block entity of a block being pushed (`movingEntity`), with the box others collide with. Tests of plain pistons: `test/block/circuit/piston_test.go`.
- `actor/player/container_chest.go` is a chest block entity and its lid; beside it `container_chest_data.go` (what kind of chest a block is, loading and saving), `container_chest_pair.go` (double chests), `container_chest_window.go` (who has it open).
- `actor/player/container_machine.go`: the blocks that only have slots. `container_hopper.go` beside it moves items by hopper (when it is due, `AddOne` and the checks of its slots are `game/container/hopper.go`), `container_dispenser.go` is what a dispenser and a dropper do with an item, `block_piston.go` how a piston pushes entities.
- `actor/player/container_request_actions.go`: the item stack request's actions that move, swap, destroy or make items; `container_request.go` checks and answers the request.
- `block/circuit/rails.go`, `actor/player/vehicle_minecart.go`: rails as BDS's `Rail` (shapes, power, detector) and all five minecarts as one `Minecart` with a `cartSpec`, on the same `Chest` slots as machines (`Chest.cart`; `Player.windowChest` finds what is open). Hoppers see carts through `Host.cartsAt`. Tests: `test/actor/player/vehicle_minecart_test.go`, `vehicle_cart_window_test.go` (two players at one cart), `vehicle_hit_test.go` (fire), `vehicle_projectile_test.go` (falls and arrows), `vehicle_pull_test.go`; boats: `vehicle_boat_sink_test.go`, `_bubble`, `_leash`. `actor/player/vehicle_minecart_hurt.go`: fire and lava break a boat or cart within a few ticks and light a TNT cart (`Minecart.Burn`), and a burning one lights candles and campfires.
- `actor/player/block_stackable.go`: `is_stackable` as BDS has it on boats, chest boats and all four minecarts: `appendStacked` finds the other stackable entities within 2 blocks, and their boxes are solids in the cart's (`moveBy`) and the unsteered boat's (`plan`) move, so they land on and stop against each other. Also the table of blocks that take more of themselves (`piles`, `pileOf`: how many fit and what is placed), candles included.
- `is_collidable` on boats and chest boats: `Host.Collidables` lists the boats touching a mob's move box and `actor/mob/world.go` adds their boxes to its collision boxes (beside shulkers and other collidable mobs, the ridden vehicle left out), so mobs stand on boats and stop against them; boats also send the collidable actor flag.
- `actor/player/entity_painting.go`: paintings (`Painting`, `Motive`, BDS's 51 motives in its order, `Setup.SetMotives`, `Host.SpawnPainting`): placing picks a random biggest motive that fits (solid wall behind, no block boxes, no other painting), the survive check every 80 to 119 ticks, breaking with BDS's level events and no item (as BDS does in game), saved as BDS saves them. `actor/player/block_item_frame.go`: item frames and glow item frames (`ItemFrame` block entity, `FrameAt`, `Put`, `Turn`, `Take`): clicking puts in or turns the item, starting to break takes it out, the item drops when the frame goes; `block/attach` holds frames on solid material and `block/circuit` reads them only when they face the comparator's way. `actor/player/item_uses.go`: goat horns (the call by aux value, the 140 tick cooldown, `Player.Cooldown`, `StartCooldown`).
- `actor/player/mob_living.go`: `Living`, what players and mobs share for the world's hazards (`TakeDamage`, fire timer, `Wet`, blast box). Fire and lava blocks, burning, cactus and berry bushes (`Host.tickHazards`), landing (`Host.landed` for mobs; players keep `Systems.Fall`), lightning, explosions and projectiles hurt any `Living`. A new hazard is written against `Living` so it hurts mobs as well as players. Mobs also push each other and are pushed by players (`actor/mob/push.go`, entity's ``). `actor/mob/body.go`: a mob's body components around its physics tick, as BDS 1.26.60's movement systems: entity's `Set.ApplyBody` (water_movement, friction_modifier, air_drag_modifier, bounciness, variable_max_auto_step, can_stand_on_powder_snow, buoyant's auto step; the size stays Helix's), buoyant floating (`Set.BeforeMove`), block_climber's scaffolding and powder snow flags with their fall reset, and the block slowdown of cobwebs, berry bushes and powder snow (block_movement_slowdown_immunity, Weaving, the wither immune); flying_speed is the body's air speed. `actor/mob/ride.go` + `actor/player/mob_ride.go`: riding mobs, as BDS 1.26.60: minecraft:rideable makes a mob a vehicle in the `ride` package (seats, families, passenger_max_width, dismount_mode, on_rider_enter/exit); players get on by interacting (after minecraft:interact, feeding and leashing), mobs through find_mount and minecraft:addrider (riders spawned with their event, not again on load); a riding mob does not move by itself and sits in its seat after its vehicle's move (rotation_locked_to_vehicle turns it with it); a dead or removed vehicle lets everyone off, mobs landing as riders do; a tamed, saddled horse steered by its rider is client-predicted, as boats. tamemount runs on the riders. A vehicle saves its riders as BDS's LinksTag and seats them again when they load. `actor/mob/steer.go`: pigs and striders steered with a control item (entity's controlled_by_player, item_controllable) and boosted by a boost item (minecraft:boostable, `Player.boostMount` wears the stick and swaps in its replace_item). `actor/mob/steer_dash.go` + `Player.rideJump`/`steerMob`: input_ground_controlled mobs the client does not predict (camels) are moved by the server from the controlling rider's input, as BDS 1.26.60: yaw eased towards the rider's, half its pitch, the stick (strafe halved, backward a quarter), +0.1 speed while sprinting with dash_action off cooldown, a charged jump released into a dash (dash_action momentum, low-jump blocks, Jump Boost), flag 108 cooldown ending with dash_ready at the head, and the camel's start/stop_sitting events. Horse power jumps are not built. `actor/mob/parrot` + `actor/player/player_shoulder.go` + jukebox: the Parrot class as BDS 1.26.60: a player is a vehicle with its own minecraft:rideable (two shoulder seats for parrot_tame) that find_mount reaches through `mob.PlayerMountHooks`; the player's canAddPassenger (no spectator, no parrot another online player owns); the player places its riders after its move; parrots get off when a jump ends no higher than it began, on death, leaving or another region; LeftShoulderRiderID/RightShoulderPassengerID saved, a saved rider within 10 blocks comes back. A riding parrot takes only void damage, sits down only on the ground (`state.Sitter`), imitates a nearby monster (1 in 800, 20 blocks) or any (1 in 1000) as its ambient sound, and does not dance on the server: as in BDS, the client starts and stops the dance (it stops when the parrot's moving flag turns on). A shoulder rider gets its seat data (offset, rotation lock), links as rider then passenger, its head turned to the player's facing with a level pitch, its body yaw left alone, and the moving flag while the player carries it. Every mob's moving flag follows whether its position changed that tick (own steps, a fall, a push). `actor/mob/actions.go` + `actor/player/mob_actions.go`: the state components' actions as BDS 1.26.60: minecraft:teleport (ground below the target, room and no liquid, the trail LevelEvent 2023, LevelEvent 1018, the teleport game event), minecraft:spawn_entity (sound, items with spawn_item_event, entities by the born/spawned/summoned methods, entity_place, should_leash, a rideable newborn carrying its parent), minecraft:trail's blocks (air only, mayPlace, snow by its survive rule) and the game events mobs post. Bribing (bribeable) and giving (giveable) are in `actor/mob/tame.go` and `actor/player/mob_tame.go`.
- `actor/player/block_hotblock.go`: BDS 1.26.60's hot-block step for players and mobs: with a hurting block near the feet, standing on magma hurts 1 (cause 22) unless Frost Walker boots, fire immunity or sneaking; it marks a mob as on a hot block, which lets its pathfinder through hurting nodes. Skipped while riding and on a mob's first tick.
- `actor/mob/items.go`, `actor/mob/share.go`, `actor/player/mob_items.go`: mob items as BDS 1.26.60 (pickup_items, equip_item, share_items). Item entities are shown to mobs, picking up runs at Apply, a zombie riding a chicken never picks up an egg. share_items reads other mobs' shareables and inventory from their snapshot (`Snapshot.shares`, a copy) and throws the stack from the drop attach point toward the target (10 tick pick-up delay, 40 tick throw time). craft_into (wheat into bread) reads the crafting table recipe that makes the item from that one input (`crafting.Table.InputPer`).
- `actor/mob/kinetic.go`, `actor/player/combat_kinetic.go`, `actor/player/combat_spear.go`: spears as BDS 1.26.60. A charge (`KineticCharge`) comes from the held item's minecraft:kinetic_weapon (helix-data item definitions): a mob's use_kinetic_weapon goal starts it, a player's item use starts it and letting go ends it. Each tick after the delay the engine hits players and mobs along the head look between the reach's ends (creative reach for creative players; box grown by half the hitbox margin, blocks in front stop it, 10 ticks between hits on one target, in the order the region finds them, as BDS which does not sort), with damage, knockback and dismount conditions on the speeds along the look; dismount takes players and mobs off what they ride; then the end, else the next tick (BDS's system order). A player wielder pays attack exhaustion, shows critical particles by speed, wears the spear and has its inventory sent. The jab is the client's use-as-attack with minecraft:piercing_weapon: the player's melee attack on each target along the look, the swing sound, Lunge (push along the look, spear wear, exhaustion, sound) and the attack cooldown. `hitPlayer`/`hitMob` in actor/player/mob.go are shared with melee.
- `actor/mob/freeze.go`: mobs freezing in powder snow as BDS 1.26.70 (the players' freezing system, `actor/player/player_freeze.go`): strength up 1/140 a tick in powder snow or with the Freezing effect, down 2/140 out; `minecraft:freezing_immune` and being on fire stop it climbing (dead players and spectators thaw too, leather armour for players); not alive and not fully frozen drops it to 0; at full strength the shaking flag and freezing damage every 40 ticks (1, 1.5 with the effect at any amplifier, 5 times with `minecraft:freezing_vulnerable`); the "Freeze effect" movement modifier (strength * -0.05) while frozen. A skeleton in powder snow turning into a stray is its JSON (environment_sensor, timer, transformation).
- `actor/mob/attributes.go`: a mob's health, movement, follow range, knockback resistance, luck and attack damage (with the attack component; its range is its damage, so Strength and Weakness's modifiers on it move nothing) as `entity/attribute` instances (`AttributeInstance`, `InstanceNames`), with BDS's ranges; modifiers: sprinting (`movement.go`), Speed and Slowness (`SetEffectSpeed`), Health Boost on health's maximum, freezing (`player_freeze.go`), boosting (`steer.go`), the witch's drinking penalty (`effect.go`), the zombie, husk and drowned random spawn bonus (`actor/mob/zombie`, `AddSpawnBonus`, natural spawns only, saved), Strength and Weakness on attack damage (`actor/player/mob_effects.go`), Soul Speed and armour knockback (`actor/player/combat_armormods.go`); a mob's melee damage is attack damage, then Strength and Weakness, then the held item and its enchantments (`actor/player/mob_effects.go` `meleeDamage`); freezing and boosting carry BDS's UUIDs but are not saved, as the freeze strength and boost timer they come from are not (`mob.Rebuilt`). Movement's base before the mob's component is BDS's 0.7. `actor/player/mob_save.go` saves every instance in BDS's format and loads luck, follow range and knockback resistance whole and the saved modifiers of health and movement, dropping a saved freeze or boost modifier.
- `actor/mob/attrroll.go`: rolled attributes as BDS 1.26.60: health, movement and horse jump strength are drawn from their component's range when it first appears or changes (health rounded and made the maximum), saved per mob (`actor/player/mob_save.go`: movement base and horse jump strength in Attributes) and not rolled again on load; a baby blends its parents' (`actor/mob/inherit.go` inheritAttributes: parent_centric_attribute_blending around the parents' mean within the range, else the mean of parents and own roll).
- `actor/mob/<family>`: one package per mob family with its numbers, state and rules (`bat`, `blaze`, `camel`, `creeper`, `dragon`, `enderman`, `goat`, `golem`, `guardian`, `npc`, `panda`, `parrot`, `piglin`, `shulker`, `slime`, `squid`, `wither`, `wolf`); `actor/mob/families.go` holds the steps of the small ones, which ask the package and act on the mob. A new family rule goes into its package.
- `actor/mob/slime`: slimes and magma cubes as BDS's slime code: the jump squish (squish.big from size 2, squish.small below; none at size 0) and the land squish (only above size 2 for slimes, above 0 for magma cubes) at the feet; touch damage is minecraft:area_attack, whose hurt of players and mobs goes through `mob.HurtHooks` (`actor/player/mob.go` `HurtOther`: an entity attack from the mob hits as its melee, knockback included); a dead one of size 2 or more splits when removed into 2 to 4 slimes of its type, born at the middle of its block, with half its size's component group (slime_small/medium/large) and its name. Land particles and the squish shape are the client's.
- `actor/mob/summon.go`, `actor/player/entity_evokerfang.go`: the evoker as BDS 1.26.60: `SummonHooks` runs summon_entity (fangs, vexes), `EvokerFang` (`Host.SpawnEvokerFang`) bites once for 6 magic damage credited to its evoker (on players scaled by the difficulty, as BDS 1.26.70) and spares illagers and its vexes; vexes get the two goals BDS adds in code, the target of their owner, a limited life (`Mob.SetLifespan`) and no block collision. Fangs and the life left are saved (`actor/player/mob_save_clocks.go`); `Host.Summon` makes what /summon names, fangs included. Adult zombies, skeletons, piglins and illagers sit 0.5 under their seat (`actor/mob/ride.go`). Death messages name the mob (`DamageSource.Name`). A fang's numbers and who an evoker spares are in `actor/mob/evoker`.
- Endermen carry blocks with their state: `actor/mob/carryblock.go` asks the host (`actor/player/mob_env.go` `BlockItem`, `ItemBlock`) for an item that keeps the taken block's state, and place_block puts that exact state back (`Host.SetBlock` takes a `PlacedBlock.Data` state ID).
- Creepers (`actor/player/mob_equip.go` `dropHead`, `killerMob`): a mob a charged creeper's blast kills drops its head 1 block up, as BDS's mob death (creeper, zombie, skeleton, wither skeleton and piglin only, when death loot drops). A mob's projectile hurts as its shooter, and a mob killed by another mob passes that mob's type to its loot table (`killed_by_entity`), so a skeleton's arrow killing a creeper drops a music disc.
- `actor/mob/actions.go`: how a mob comes to be (`SpawnBorn`, `SpawnSummoned`; `SpawnInit` turns it into the definition's event).
- `actor/mob/pathable.go` (`Blocks.flattened`: the blocks an old name of a definition stands for now), `actor/mob/navigator.go`, `actor/mob/home.go`: what the entity library's pathfinder asks Helix, as BDS 1.26.60: each block's own path-through check (helix-data's `blocks.json` (block_path_rules): doors and trapdoors by side, short blocks by the block above, top snow, scaffolding, fire for the fire-immune and for zombies and iron golems chasing a target, grown berry bushes for mobs whose damage sensor stops contact damage), the search settings (preferred_path, break_blocks, blocks_to_avoid with block tags, powder snow climbing from can_stand_on_powder_snow or leather boots, door breaking, lava walking, the bee and allay start), and minecraft:home: set_home_position sets it, goals read it, and all_movement keeps searches inside its radius.
- `actor/player/mob_equip.go`: mob equipment and death drops: the minecraft:equipment table rolled once when a mob is created (not loaded), items put where BDS puts them, MobEquipment/MobArmourEquipment (hand changes made by goals, such as a witch's potion while it drinks, are broadcast and kept for the death drop at Apply: `syncHands`), shooter shots at the target (`Mob.Shoot`; a thrown potion carries the shooter's aux_val as its potion, set before its first AddActor, and a witch fires from its drop attach point; each projectile entry rolls its chance before its filters, lose_target drops the target, the sound plays at the weapon attach point; `magic` does nothing in BDS's shot), equipment drop chances (an enderman's every slot always drops, unworn, as its BDS constructor sets), minecraft:loot and experience_reward on death (doMobLoot); a baby leaves neither gear nor loot unless it is a monster (`leavesLoot`). `game/loot/entity.go` rolls entity loot tables as BDS 1.26.60 (Looting adds nothing to a count of 0; `EntityTables`, `EntityContext`, `SpecialMultiplier`); `actor/mob/equipment.go` is the mob's view of its slots and the ranged-attack hooks. `actor/player/mob_armor.go`: a mob's worn armour cuts and wears as a player's; a witch skips protection enchantments, takes nothing from itself (self-destruct aside) and 15% of magic damage (`witchReduction`). Mob filters: `actor_health` and `has_mob_effect` read players too (playerActor Health/HasEffect) and other mobs' effects from their snapshot (`actor/mob/tests.go` hasMobEffect), so a witch picks Slowness, Poison and Weakness. A mob's AddActor carries the ambient sound defaults (interval 8, range 16, "ambient"), from which the client plays its ambient sound, and a zombie-class mob its aux value (36: husk 2, drowned 4, frostbite 5, others 0; `mob.ZombieAux`). `has_equipment_tag` reads a mob's own worn items' tags (a zombie in leather armour does not turn into a frostbite); `in_block` looks at both layers of every block the subject's box covers. `actor/player/mob_weapon.go`: the witch's tick sends its spell particles (ActorEvent 24, 0.00075 a tick); the drink_potion goal sends ActorEvent 29 when a potion is finished. `actor/player/mob_weapon.go`: a mob's hit adds its held weapon's damage and melee enchantments (`meleeDamage`), its Knockback and its after-attack enchantments (Fire Aspect, Bane of Arthropods); the weapon never wears, as BDS.
- `actor/player/mob_natural_spawn.go`: natural spawning: answers the entity library's spawner about a region
  (`SpawnTick` per ticking chunk, `PopulationSpawn` for a new chunk) and holds its tables (`spawning`), phantoms by
  the time without sleep included (`spawnWorld.Players` gives it every player of the dimension).
- `actor/player/player_state.go`: what others read of a player on another region (`PlayerState`), and `killGear`: the
  held item and looting a kill counts, also for a killer who is on another region by then.
- `actor/player/mob_golem.go`: the iron golem's throw and cracks, building iron and snow golems, and copper
  golem statues' comparator signal.
  `actor/player/mob_portal.go`: mobs in portals (cooldown, `tickPortal`, the arrival saved with the mob).
  `actor/player/mob_horse.go`: the horse window (`openHorse`); its slots are laid out in `actor/mob/horse`, and `actor/mob/horse.go` keeps them.
- `actor/player/player_pick.go`: picking a block or an entity (`pickedItem`, `pickedActorItem`) into the
  hotbar. `actor/player/combat_crossbow.go`: loading and shooting crossbows.
- `actor/player/vehicle_minecart_use.go`: using a minecart: sitting in it, opening its slots, its riders.
- `actor/player/vehicle_minecart_command.go`: the command block minecart on `commandblock.Cart` (`block/commandblock/cart.go`; `base.go` is what it shares with the block): its window, the editor's update, running on a powered activator rail, saving. `actorSource` (`actor/player/command_execute.go`) is an entity running commands as itself, NPCs too.
- `actor/mob/think.go`: the two halves of a mob's tick: what may run on several cores, and the changes to
  others queued for `Apply` (`op`, `Mob.do`). Read it before a mob changes anything but itself.
  `actor/mob/control.go`: look and body control. `actor/mob/trace.go`: recording what a mob does.
- `actor/mob/shulker.go`: the shulker's block, face, shell and teleport. `actor/mob/squid`: squid movement (`actor/mob/jumpctl.go`: the jump and hop controls).
  `actor/mob/transport.go`: taking and placing items in containers (`TransportEnv`).
- `actor/mob/trade.go`: the mob's side of trading (the offers are in `actor/player/container_trade.go`).
- `actor/mob/molang_parse.go` reads Molang expressions, `actor/mob/molang.go` works them out.
  `actor/mob/love.go`: villagers' breeding. `actor/mob/barter.go`: admiring and bartering (`BarterHooks`).
- `actor/player/mob_wither.go` runs the wither's pre-goal flight and turning, three firing heads, and boss phases; it gives the wither BDS's follow range of 70, so targets its target goal picks past 16 blocks are kept. `actor/player/mob_save.go` restores its phase before the first viewer receives its attributes and flags. Its boss bar (`actor/player/mob_boss.go`) is offered to a player within 55 blocks until their client registers for it, taken away when they leave, and sent the health on each tick its whole points change, as BDS does. A wither's AddActor is followed by its whole actor data, as BDS, so a client that gets it back does not replay the charge-up.
- `actor/player/mob_wither_attack.go`: the wither's shots of all three heads, its charge and the blocks it breaks. The numbers, the state and when each is due are in `actor/mob/wither`.
- `actor/player/mob_save_fields.go`: the values of a mob's save as one table, read and written by the same entry (`mobFields` for every mob, `mobTypeFields` for one type). `actor/player/mob_save.go`: mobs saved with their chunk in BDS 1.26.60's actor format (Mob's fields: identifier, definitions, UniqueID, Pos, Rotation, Motion, CustomName, Persistent, flag bytes, actor data values, Fire, Air, Mainhand/Offhand/Armor, Attributes); fields Helix does not run are kept from the loaded data and written back; `loadEntity` loads every type the mob runtime runs. Age (Age, GrowthPaused), breeding (InLove, LoveCause, BreedCooldown), LeasherID, anger_level's Nuisances, minecraft:trust's TrustedPlayer keys, TargetCaptainID and a guardian's Elder are saved; ActiveEffects too; anger timers are not yet. `actor/player/mob_warden.go`: the warden's sonic boom (the sonic boom's damage, push and particle level events); `actor/mob/warden.go` and `actor/mob/tame.go` are the warden and trust hooks. `actor/mob/movement.go` (sneak, sprint and the movement attribute's modifiers), `actor/mob/pack.go` (play, follow_target_captain, follow_caravan), `actor/mob/aquatic.go` (guardians and other water mobs), `actor/mob/class.go` (what a mob type has from its own class, not from its entity file: `classes`, one entry per type), `actor/mob/garden.go` (raid_garden, lay_egg's path probe), `actor/mob/host.go`, `actor/mob/projectile.go` (phantom circling and swooping, breeze shots), `actor/mob/host.go` (target_when_pushed's pusher), `actor/mob/illager.go` (hold_ground, send_event, knockback_roar), `actor/mob/breakdoor.go` (break_blocks, ravager_blocked; `actor/mob/outline.go` has the block outlines, `server/registry/randomoffset.go` plants' and dripstone's random offset, also in `Properties.CollisionAt`), `actor/mob/panda` (roll, sneeze, snacking's item parts), `actor/mob/sensors.go` (friends that minecraft:angry alerts are angered at Apply and fire on_friendly_anger), `actor/mob/prey.go` (eat_mob, drop_item_for), `actor/mob/ram.go` (ram_attack, stalk_and_pounce_on_target; goat horn drops wait on an engine `HornHooks`), `actor/mob/host.go` (jump_around_target, jump_to_block) and `actor/mob/mingle.go` (mingle, swim_with_entity) hook more goals; `actor/player/mob_goals.go` is their engine side (guardian hits, minecraft:on_raided on crops, berry bushes and cave vines, aimed projectiles, goal loot drops, the time of day). Every dimension now has the entity loader and the block entities. `actor/player/block_spawner.go`: monster spawners (`MobSpawner` block entity, BDS's spawner tick, save fields and defaults; spawns pass the entity library's `spawn.CheckSpawnRules`) and spawn eggs (on a spawner they set its mob in any game mode, elsewhere they spawn the mob facing the player). Zombie villager curing is data (interact + transformation): `has_component` sees active effects as `minecraft:effect.<name>` (`actor/mob/host.go`), begin_transform_sound plays when a transformation is added (`actor/mob/state.go`), and a transformed mob's entity_transformed event gets the old mob as other (`mob.Mob.SetInitOther`, `actor/player/mob_transform.go`), so a cured villager keeps its profession. The cure timer is not saved, as BDS (no save key): a reload restarts it with a new random delay. -testcmds `/transformfast [seconds] [radius]` (`cmd/helix/transformcmd.go`, `actor/player/mob_transform.go`) sets how long transforming mobs near you have left. Spawn eggs on mobs: `actor/player/mob_interact.go` + `actor/mob/attrroll.go` (minecraft:spawn_egg_interaction: the mob's own egg makes a born, persistent baby at it, in BDS's interaction order after name tags). Name tags: `actor/player/mob_interact.go`'s `nameMob` and `mob.Mob.Name` (as BDS's nameable component: name, can-show flag, persistent, name_actions). `actor/mob/breed.go` + `actor/player/mob_breed.go`: feeding (ageable then breedable, BDS order), mating in Apply (babies through Hooks.Born, persistent; on_bred experience), leads on mobs. `actor/player/entity_leashknot.go`: leash knots on fences and walls (tie leashed mobs and boats on use, break on hit/use or when the fence goes). A new knot joins its region and is shown at once (`Region.AddEntityNow`), before the mobs tied to it name it as holder. `actor/player/vehicle_boat_leash.go`: leads on boats (boat leashable and leashable_to, the dampened spring pull, `boatActor` as a mob's lead holder).
- `game/village`: BDS 1.26.60's villages: the POI table (`game/village/poi.go`: `Table`, `Vanilla` from helix-data: beds, bells, the 13 job
  sites with their weights and become_X events), one `Manager` per dimension (POI scans of 32x8x32
  around dwellers, 1024 blocks a tick; beds found villages, bells and job sites join one within 64
  blocks), each village ticked by the region holding its centre chunk (`ChunkTick`, from the
  Host's chunk spawn tick): POIs whose block went, inactive dwellers, and on ticks where
  tick % 30 == 15 the claims (first free bed and bell; job sites by preferred profession, else a
  weighted random pick). Losing a job site makes a villager not locked into its trades (trade tier
  and experience 0) run become_unskilled; goals read villages through published snapshots.
  `game/village/dweller.go`: how mobs join and leave a village (`Manager.DwellerTick`); one whose chunk is not
  loaded keeps its village, bed and work (`test/game/village/village_test.go`; `game/village/inside.go` gives the tests its private state).
  Villages are saved as BDS saves them (`game/village/save.go`: the VILLAGE_<dim>_<uuid>_INFO,
  DWELLERS, POI, PLAYERS and, during a raid, RAID keys; loaded when a dimension's manager is made,
  saved every 600 ticks and on close), and dwellers save DwellingUniqueID and
  PreferredProfession. `actor/mob/dweller.go` is the mob side (Dweller, Sleeper, Worker,
  Indoorer, Hider, DoorUser, PlayerTrader), `actor/player/mob_village.go` the Host's glue,
  `actor/mob/villager` its numbers and rules (shelter, getting up, bells, cure prices).
  `actor/mob/breakdoor.go`: minecraft:annotation.break_door (zombies, husks, drowned, zombie
  villagers, vindicators) through entity's nav.DoorBreaking, run after the open_door system:
  actor flag 79 while the mob has it, flag 80 while it cracks a door; the break sets the door to
  air with no drops and sends 1012 and 2021. `DoorBreakHooks` can refuse a break. Vanilla gives the group to one zombie spawn in ten; /debug group <group> [radius] (`Host.AddMobGroupNear`) gives it to the mobs near you.
  `actor/player/container_trade.go`: villager trading (tables, offers and prices are `game/trade`): offers generated from
  the trade tables (all tiers at once, num_to_select per group, filters, enchanted books priced by
  enchant_book_for_trading), priced when the window opens (demand, Hero of the Village), the
  window (UpdateTrade, the trade slots in the UI, CraftRecipe and CraftRecipeAuto by offer net
  ID), notifyTrade (uses, experience, tiers, riches, orbs), the daily restock on
  trade_resupply, saved as BDS's Offers/Riches/TradeTier/TradeExperience. Offers go with the
  economy_trade_table component, so a reroll is the component's removal. `actor/player/mob_cure.go`:
  what a transformation carries (keep_level's tier data 101-103; the offers, kept on a zombie
  villager as persistingOffers/persistingRiches; the cured discount data 114-117) and the
  cure's discounts (the cured villager's, then the nearby one for villager_v2 within 16
  blocks), in the price as BDS (low + 5 x high, times the price multiplier) and saved as
  Low/HighTierCuredDiscount, NearbyCuredDiscount(TimeStamp). Not built: the legacy nearby
  discount running out, the level-up Regeneration, random_dye, item pick-up and sharing.
- `game/raid`: what a village's raid is, without village, world or mobs. `game/raid/raid.go`: `Raid` with its
  states (`State`), result (`Status`), times, number of waves by difficulty (`Waves`), raiders and heroes;
  each tick returns the `Action`s the village has to do. `game/raid/groups.go`: the mobs of each wave from the
  game data (`LoadGroups`, `Herd`). `game/raid/save.go`: the save format (`Raid.Save`, `Load`).
- `game/village/raid.go`: the raid inside its village: started by `Manager.StartRaid`, ticked with the region
  of the village's centre (`tickRaid`), raiders as members of the village, who killed one (`Manager.Died`).
  Others read it through `RaidView` (`Raids`, `NearestRaid`); what it needs from the engine is `RaidEnv`.
- `actor/player/mob_raid.go`: the Host's `RaidEnv`: where a wave comes in, spawning it, the bells, the
  heroes' reward and the plugin events `RaidStartEvent`, `RaidWaveEvent`, `RaidEndEvent`.
- `actor/player/player_raid.go`: a raid as a player brings and sees it: Bad Omen into Raid Omen into a raid
  where that began (saved with the player), and the raid's bar (`tickRaidBar`). Tests:
  `test/actor/player/player_raid_test.go`; waves and bells in `mob_raid_test.go` there (`openRaid`), raiders of
  another region or unloaded in `mob_raid_region_test.go`, patrols in `mob_patrol_test.go`.
- `game/worldmap`: the world's maps. `map.go` a map's data and saved form, with the tags of its item; `store.go` which maps there are,
  loading, saving and making them; `turn.go` a carrier's turn on a tick (`Map.Carry`, `Turn`): the players the map follows, their markers
  and the chunks held around them; `packets.go` what holders are sent; `palette.go` the colour each block and biome draws, `draw.go` the drawing;
  `explorer.go` the search and the sea drawing of explorer maps. Tests: `test/game/worldmap/turn_test.go`.
  `actor/player/item_map.go` is the items in a player's hands, with explorer maps (exploration_map in loot and trade tables): the
  destinations with their item, marker and search are helix-data's (`data.ReadExplorerMaps`); the map is made when a player first carries
  it, searched from there in the background, with BDS's biome preview.
- `actor/loose`: how dropped things move (`Body`: `Flow`, `Float` (water lifts only from a source block, at `ItemProbe` for items; `test/actor/player/item_float_test.go`), `PushOut`, `Collide`, `Land`, `Slow`, `Stick`; `Slowed`, `Rebound` and `Gravity` for lit TNT and falling blocks too; tests in `test/actor/loose`). `pushout.go`: BDS's push out of blocks, which only items and experience orbs run; `Properties.PushesOut` and `Stairs` are the block facts it reads. Before an item's move sweeps, `Shapes.Depenetrate` pushes it the shortest way out of any block box it is inside, as BDS 1.26.70's move does (an item dropped into a stair's lower half lands on the slab, off the step); a dispenser facing down throws its item upward from 0.4 below itself, as measured on BDS.
- `game/ride`: riding for anything rideable: seats, seat offset, who may get on, links, where a rider lands. It knows nothing of carts or players: a vehicle keeps a `ride.Vehicle`, a rider implements `ride.Rider`, and `actor/player/vehicle_riding.go` is the player's side of it (the `vehicle` interface, `mount`, `letOff`).
- `block/connect`: the arms of fences, panes, bars and trip wire, kept in their block states since 1.26, from helix-data's rules, stair corners (`stairs.go`, BDS's corner rule) and walls (`wall.go`: arms from the same rules, short or tall by the outline of the block above, the post bit, and a tick one tick after a neighbour changes, as BDS).
- Block entities: `world/blockentity.go` keeps them with their chunk (`BlockEntity`, optional
  `BlockEntityTicker`, `BlockEntityPlacer`, `BlockEntityRemover`, `BlockEntityBinder` with its `ChunkHandle`; `Dimension.SetBlockEntities` names who
  makes them; those it does not take stay saved as they were). Each tick a chunk's tickers run in a fresh
  random order (`tickBlockEntities`, BDS's per-tick shuffle; replaced or removed ones skipped).
  `world/clientdata.go` is the one place every block entity passes on its way to a client, live or
  stored, in sub chunks and in BlockActorData: contents, loot tables, their seeds and a type's own
  server data (a vault's config, a hive's bees...) stay on the server, by type (Helix's own rule,
  beyond BDS, which sends the saved compound). A chunk's block entities are read from the store
  one at a time on the load worker (`storedBlockEntities`, mcdb's `EachBlockEntity`), never as the
  whole stored value, which chests full of books make hundreds of megabytes. A `ColdBlockEntity`
  leaves its big data on disk while unused (Helix's own rule, beyond BDS): chests, barrels and
  shulker boxes (`actor/player/container_coldchest.go`) unused for a cooling round (`coolEveryTicks`, 10 s) in a
  chunk whose stored copy is current keep only each slot's count for comparators, load that way
  from disk (`RawBlockEntities.LoadRaw`; hxdb gives their Items light from each container's
  summary, `player.LoadsCold`, and keeps every slot as its own record, so a save writes only
  the slots that changed and never holds a chest whole), and read their items back before anything touches them; a save
  copies their stored compounds as they are. Opening one and hoppers read them on the chunk's worker
  (`Chest.whenWarm`, `ChunkHandle.StoredLater`): the window opens once they are back, a hopper tries
  again later; other code reads them on the tick (`Warm`, `ChunkHandle.Stored`). `actor/player/container_chest.go` runs chests, ender chests
  (items in `playerItems.ender`, reached as `Player.EnderChest`), hoppers, dispensers, droppers, crafters
  and carts' slots: BDS 1.26.60's pairing, lid and window, with `playerItems.open` as a stack request's copy
  of the open container (container `ContainerLevelEntity`), and the chest API (`Chest.Inventory`, `Kind`,
  `OnChestPair`, `OnChestSpill`, name and pairing). A `Chest` marks its chunk for saving through the
  `world.ChunkHandle` it is bound to, so `Inventory` methods need no region. Items a stack
  request moves between the player and a container saved with a chunk (chests, machines, chest
  boats and carts) are saved with the player in one commit at the end of the tick
  (`actor/player/vehicle_keep_seat.go`, `Region.SaveTied`, `world/playersaves.go`), so a crash or a
  kill never leaves them on both sides or neither: Helix's own rule, beyond BDS. `actor/player/container_shulker.go` is what a
  shulker box does differently, as a `Chest` with `shulker` set (container `ContainerShulkerBox` in stack
  requests). `ContainerOpenEvent`, `ContainerItemEvent` and the methods, which fire no events, are in
  `container_window.go` and `container_inventory.go`. `actor/player/block_drop.go`: what a player's break drops (`Systems.Drops`, from
  the `game/loot` package, BDS's rule per block), `OnBlockDrops`, `Setup.SetBlockDrops`.
  `actor/player/entity_xporb.go`: experience orbs (`XPOrb`, BDS's sizes, merging every 10 ticks of only the orbs whose unique IDs are a multiple of 13 apart, so one drop keeps its sizes, a new orb's random speed and yaw, pull and touch; saved with the chunk) and
  levels (`AddExperience`, `OnExperience`). `-testcmds` adds /chesttest to try the container events in game (`price`, `noopen`, `nobang`, `playersonly` too).

- `block/egg` (`block_egg.go`) + `actor/player/block_egg.go`: the dried ghast block as BDS: a tick every 6000 ticks on the random ticking queue (so faster with the random tick speed) rehydrates it one `rehydration_level` stage while its liquid layer holds water, or dries it one stage out of water, playing `state_change` on each stage change; the tick at stage 3 in water hatches a baby happy ghast (ghastling) with particle 53 and removes the block.
- `block/egg` (`turtle.go`) + `actor/player/block_egg.go`: turtle eggs as BDS 1.26.60: the block's random-queue ticks (`egg.TurtleTicker`), cracking and hatching on sand, stacking to four, breaking one of a pile at a time, trampling by entities standing or landing on them.
- `actor/player/block_ice.go`: brittle ice as BDS 1.26.70: mobs and players on the ground crack it a stage at a time (24-tick hold-off through a queued tick, mobgriefing, not riding, not `can_stand_on_brittle_ice`), the fourth crack breaks it into air and cracks the brittle ice around it; particles, crack/break sounds, block_change/block_destroy game events.
- `actor/projectile`: a projectile without its entity, out of `actor/player` (#66). `Parse` reads a definition's minecraft:projectile and minecraft:explode into a `Spec` (`player.ProjectileSpec` is the same type; `Host.ProjectileSpec` in `actor/player/projectile_shoot.go` keeps each kind read once); `Aim` (spread), `Facing`, `BowPull`, and the `Spec`'s `Start`, `Damage` and `XP`. Particle numbers of definitions are `particle.TypeID`.
- `actor/vehicle`: how carts and boats move by themselves, out of `actor/player` (#66); plain values the entity holds (`Minecart.cart`, `Boat.motion`, and `hull`, what a hit leaves of it and how it shakes, `hull.go`). A boat's component groups and buoyancy are `groups.go`; tests in `test/actor/vehicle`. `World{Shapes, Attach}` is made on the spot (`Host.vehicles()`). `cart.go`: `Cart` (speed, top speed, on ground, flipped), a tick is `Fall`, `Slow` when on a rail, `Start`, then `Finish` with the boats and carts around the step's box; `Turn`, `PushedBy`, `PushedByWalker`, `PushAlong`. `rail.go`: the rail table, finding a rail, speed, slopes, powered rails. `boat.go`: `Boat`, a tick is `Drift` (current, friction) then `Move`, which ends with gravity and the water's lift for the next tick; `Enter` pushes a new boat out of the blocks it was put in. `columns.go`: `Columns`, the boat's bubble column groups and the timer to sink. `actor/player` keeps riding, chests, damage, drops, saving (`stackData` and `savedStack` of `entity_data.go` write and read the group stack), events, packets and who is near.
- `server/registry/items.go`: also the names clients show, as a running BDS puts them into command answers: `ShownItemName` and `ShownEntityName` (`player.ItemShownName` takes a stack).
- `block/shape`: the collision of blocks for anything that moves, out of `actor/player` (#66). `Shapes{Blocks, End}` is two pointers made on the spot (`Host.shapes()`). `boxes.go`: a block's boxes: `At` for a ray or a lid, `ForBox` for a moving box, `ForMover` when more is known about who moves (`Mover`: fall distance, sneaking, riding), `ForPearl` for a thrown pearl; doors, scaffolding, powder snow, end gateways (`EndGateway` marks their block entity), piston arms, moving blocks. `sweep.go`: `Sweep`/`SweepCube`/`Clip` along one axis, `Depenetrate`, `Blocked`, `Overlaps`, `TouchesBlock`. `loose.go`: `Steps`, the move of lit TNT and falling blocks through entity physics' `Depenetration` (y, x, z; pushed out of a block less than a block deep the shortest way, sideways too, as BDS), with `Loose` keeping its state and its box, and `BoxesAround`, the block boxes a moving box may meet (also a new boat's push out). `touch.go`: `Bounce` and `Restitution`, `StandingOn`, bubble columns (`BubblePush`). Benchmarks: `test/actor/player/vehicle_bench_test.go`. `Ray` is the first box a straight line meets (projectiles, fishing lines, the camera), with `Enters`, `Clamp`, `Contains` and `Side` for one box.
- `block/bubble` + `block/shape/touch.go`: bubble columns as BDS (block rules read on 1.21.3, entity numbers on 1.26.70). `bubble.Ticker` (in the vanilla chain over `block/drip`): soul sand or magma whose block above turns to water queues a tick (soul sand in 2 on the random queue; magma in 1 on the ordinary one, only with none waiting), and one placed under a water source does too (Helix's own step, see the package doc); the tick turns the water source above into a column (soul sand up, magma down) whose water stays in the second layer; a column asks for a tick 1 after it is placed (and goes at once without a water source in its second layer) and 6 after a neighbour changes; the tick checks the base (soul sand, magma or a column right below, else it goes and its water comes back to layer 0), turns to its base's way, then climbs into the water source above. A magma tick that makes no column is handed to the magma melting. Entities: entity physics' `BubblePush` (mobs, inside rules after the move), `shape.Shapes.BubblePush` for items (after their move) and empty boats (cells under a column's top only); players' pushes are their client's movement, their fall distance is cleared by the water the column holds. Breathing counts a column as air (`actor/player/player_breath.go`, `actor/mob/state.go`). Boats (`actor/player/vehicle_boat_bubble.go`): boat.json's inside_block_notifier groups, steered or not: touching a column swaps floating for the column group (out_of_control, actor flag 96, and flat buoyancy sent as actor data 121); a down column's 3 s timer sinks it (no buoyancy, no rideable, riders let off); leaving the column brings floating and riding back; while out of control each column top it touches throws the splash particle at y + 0.7, 1 in 30 with the splash sound and game event 61. A steered boat stays its client's prediction, so it is never corrected. Unread on BDS: drag_down_on_buoyancy_removed, what a sunk boat's gravity is and what actor data 121 becomes then, the splash particle's direction variable (not sent); the gravity a sunk boat keeps is Helix's floating one (BDS's not confirmed). The groups are saved and loaded as BDS's "definitions" stack (`actor/vehicle/groups.go`): a removed group takes its components away even from the base, so a boat saved sunk (the sink event, /summon boat ~ ~ ~ minecraft:sink) comes back with no buoyancy and no seats and sinks; bad or missing lists give a normal boat; a column group comes back with its down timer started over.
- `block/liquid/frostedice.go` + `actor/player/item_frostwalk.go`: Frost Walker and frosted ice as BDS 1.26.70. A mob or player on the ground, not riding, freezes still water (depth 0, air above, nothing that blocks building in it) in the layer under its feet within level+2 blocks across (at most 16) into frosted ice, on a tick its feet move into another block or it lands. `liquid.FrostedIceTicker` queues the ice a tick 20 to 39 ticks on, on the random ticking queue (its clock goes with the random tick speed), when it is placed and after every tick, but not for a new stage (`Region.SetState`), so each ice block has one tick waiting; a tick cracks it when the brightness at it passes 11 less its age and its own dampening and, two times in three, at most one of its six neighbours is frosted ice. The crack step is shared with brittle ice (`crackIce`): the last stage melts into water and cracks the frosted ice around it once. A spectator player's Frost Walker is skipped entirely. Frosted and plain ice mined outside creative, without Silk Touch (on anything but an enchanted book), outside the Nether, leaves water when the block under it is liquid or blocks motion (`iceLeft`).
