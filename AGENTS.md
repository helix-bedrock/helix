# AGENTS.md

Rules for AI coding agents working in this repo. Also read the org-wide rules in
`../.github/AGENT_RULES.md` (online:
<https://github.com/helix-bedrock/.github/blob/main/AGENT_RULES.md>). Where they
disagree, this file wins for this repo.

## What this repo is

Helix, the Minecraft: Bedrock Edition server engine. It was restarted from
scratch on 2026-10-29 with its own architecture; the old Dragonfly fork is not
part of it. It builds on the Helix libraries (protocol, raknet, nethernet,
world, worldgen, entity, helix-data). When the engine needs something a library
should do, change the library.

## Commands

```bash
go build ./...
go vet ./...
golangci-lint run
go test ./...
go test ./test/layout ./test/names   # before every push: code structure and raw strings, no build, seconds
go run ./cmd/helix   # start a server with the default configuration
go test ./world -run '^$' -bench RegionLayout -benchtime 1x   # 400 fake players per region layout (~4 min)
go run ./cmd/sim -list                          # load test scenarios
go run ./cmd/sim -scenario tnt -n 0,100,1000    # one scenario at several sizes, each on a fresh server
```

Local development uses a `go.work` (never committed) that points at the
sibling library folders, so unreleased library changes are used.

## Layout

Per-file detail is in [`LAYOUT.md`](LAYOUT.md): search it for the package or
file you touch before changing it, and update its entry when behaviour changes.

- root: only what starts and describes a server and what plugins import from it: `Server`, `Config`,
  `Setup` (boot builder), the plugin types (`plugin.go`). Nothing else goes there.
- `world`: dimensions, regions, scheduler, chunks in memory, loading/saving. `world/open` opens, saves and
  closes a server's world with everything in it (above `actor/player`); `world/level` is what a world's folder
  holds (BDS conversion, `-export-bds`, achievements).
- `actor/player`: players and everything they touch, in one package because these types all need
  each other. Every file name starts with its area: `player_`, `mob_`, `item_`, `container_`
  (windows, crafting, trades), `block_`, `combat_`, `effect_`, `projectile_`, `vehicle_`
  (boats, minecarts), `entity_` (everything else that moves or hangs), `portal_`, `end_`,
  `structure_`, `command_`, `event_`, `host_` (server-wide), `debug_`. Name new files the
  same way, and put a small addition in the file that has the topic.
- `actor/`, below `actor/player`: `mob` (mob brains), `vehicle` (cart and boat movement),
  `projectile` (what a projectile's definition says, its aim, start and damage).
- `block/`: each block family's own behaviour: `liquid`, `fall`, `fire`, `farm`,
  `drip`, `connect`, `attach`, `blockuse`, `copper`, `place` (the state a block is placed in), `sign`, `egg`
  (turtle egg, sniffer egg, dried ghast), `sculk` (sculk spread), `shape` (collision boxes,
  moving a box or a ray through blocks, bounce, bubble columns).
- `game/`: game-wide systems: `daytime`, `weather`, `village`, `loot`,
  `crafting`, `item` (item stacks), `portal`, `direction`, `effect` (mob effects), `enchant` (enchanting rules), `gamerule`,
  `particle`, `ride` (seats and riders), `scoreboard`, `tickingarea`, `function`, `structure`
  (how a placed structure turns, mirrors and keeps cells),
  `worldmap` (maps: their data, drawing and the players on them),
  `endfight` (the dragon fight, exit portal and gateway ring; above `actor/player`).
- `server/`: plumbing: `network` (NetherNet/RakNet transports, login steps in
  BDS order), `registry` (boot `Setup`, frozen tables, `Vanilla` loads
  helix-data), `plugin` (who registered what), `plugin/manager` (order, on and off, panics), `task` (scheduler), `chat`,
  `form`, `skin`, `ops` (operator list, permissions.json),
  `config` (server.properties, level-seed).
- `block/circuit` (redstone, rails, bells,
  targets), `world/generator` (the world types).
- Old import paths (`player`, `mob`, `circuit`, `server/particle`, `block/frostedice`,
  `game/mobevent`) hold one generated `moved.go` that forwards to the new place, for plugins. Never
  import them here; after changing a public name of a moved package run `go run ./internal/forward`.
- `command` (system) and `command/vanilla` (built-ins, one file each);
  `cmd/helix` (server program), `cmd/sim`.
- `debug/`: `sim` (load tests), `memwatch` (memory growth), `view` (the debug views of /debug; those that
  read mobs are in `actor/player/debug_*.go`); the mob watcher is
  `actor/player/debug_mob.go`.
- `test/`: `test/<path>/` holds the tests of package `<path>` that are written from outside it,
  also those that start a whole server (`internal/servertest`); `test/layout` checks the structure rules,
  `test/names` that no name is a raw string. Both run before every push.

## No hard-coded values (strict)

No raw strings, keys, IDs or numbers for things that have a name: use typed values, or one named
constant in the package that owns them. Values belong to their type as fields and methods, come from
the game data or a rule, and have one source; no copied code and no special cases. What a server
owner may want to change goes in the config. Never add a new one, fix what you touch. Full rule:
"No hard-coded values" in `../.github/AGENT_RULES.md`.

`go test ./test/names` counts the raw strings that look like names, per package. The counts in
`test/names/debt.txt` may only go down: name the new string, never raise the count.

## Code structure (strict, issue #66)

`go test ./test/layout` checks these rules on the files (no build, about a second). Rules the
code broke when they were written are in `test/layout/debt.txt`: an entry may shrink or be
removed, never grow or be added. Fix what you touch.

- **Imports only go down.** A package imports its own layer or a lower one. Layers, top down:
  9 `cmd/*`, `debug/sim`, `test`; 8 root; 7 `command/vanilla`, `server/chat`, `game/endfight`, `world/open`; 6 `actor/player`;
  5 `actor/mob`, `debug/view`; 4 `block/*`, `game/{portal,ride,village,weather,worldmap,structure}`,
  `actor/{vehicle,projectile}`; 3 `world`, `world/generator`, `world/level`; 2 `server/registry`, `game/{container,enchant,item,trade}`; 1 the rest of `game/*`,
  `command`, `server/*`, `debug/memwatch`, `debug/playback/image`, `debug/playback/film`, `internal/inside`, `internal/nbtnum`, `internal/alloctest` (these never import `world` or the registry). A new
  package goes into the table in `test/layout/layout_test.go` on purpose.
- **Rules below, actors above.** Code that needs only blocks, numbers and `world` does not go
  into `player`: it goes into (or becomes) a small package below and `player` holds its state as
  a field and calls it directly (no interface on hot paths). New subsystems never start in
  `player`.
- **Sizes.** Files 80 to 800 lines (tests: at most 800); packages 150 to 20,000 lines of code
  (a mob family has its own package in `actor/mob/<family>`, however small).
  Exempt from the 80: `doc.go`, `inside.go`, generated files, build-tag files, `package main`, a package's
  only file, `command/vanilla` (one file per command).
- **Names.** `area_topic.go`, lower case, at most three words. Never `x2.go`, `misc`, `util`,
  `helpers`, `common`, `types`, `constants`. At most 40 files without an area prefix per
  package. `player`'s areas are a closed list (`player`, `mob`, `item`, `container`, `block`,
  `combat`, `effect`, `projectile`, `vehicle`, `entity`, `portal`, `end`, `structure`,
  `command`, `event`, `host`, `debug`); a new area needs a change to the spec on issue #66.
- **API line.** Each package doc comment says `API: stable`, `API: advanced` (may change
  with Minecraft versions) or `API: internal` plus the reason.
- **Tests.** A test written from outside its package (`package foo_test`) lives in
  `test/<path of foo>/`; new tests are written that way. A test that starts
  a whole server (`internal/servertest`) is in the folder of what it tests; none is in `test/` itself.
  Look for a public name first. A private name a test needs is opened with a full doc comment when
  a plugin can do no harm with it (constants, pure functions, read-only methods). State a plugin
  could break the engine with (region ownership, locks, save state, queues, frozen tables) stays
  private: the package's `inside.go` hands it out against an `internal/inside` key, which only this
  module can make. A test that still needs risky private names stays beside its code.
- **Inside a package.** Constants in the file that uses them; event types in the file that
  fires them; an incoming packet's handler in the file of its topic; outgoing packets built next
  to the state they show; debug views only in `debug_` files; dropped items, orbs and paintings
  in `entity_`, `item_` only for the item in a hand or slot.
- **Moving code.** A move commit changes no logic; rewrites are separate commits. Moving a
  public name that plugins may use keeps the old name working (alias or forwarding function).

## Design

The engine's design is in the "Engine design" section of
`../.github/API_DESIGN.md` (registry, world in memory, regions, players and
entities, events, storage, build order). Read it before adding anything. In
short:

- One `Setup` at boot; blocks, items, biomes and entity types are frozen
  then; behaviour and properties can be replaced or wrapped while running.
- Two zones per player: the simulation zone is loaded and ticked, the view
  zone is sent and released (the ring of chunks around the simulation zone stays loaded, unticked: `world/edge.go`). Client-side chunk generation on for vanilla
  worlds.
- Regions per RFC 0002, with parallel work inside crowded regions and
  fixed-order apply; encode once, send to many.
- A player is session + entity + profile.
- Events: priorities `First` to `Last` then `Monitor`, no allocations,
  parallel listeners by default.
- Storage: Helix's own format per world (`world/hx`), converting to and
  from BDS worlds without loss; pluggable stores.

Build order: storage (`world` library), registry, world in memory, regions,
players (replaces `play.go`).

## Invariants: do not break these

1. Vanilla behaviour is one-to-one with BDS 1.26.70 (redstone included,
   required). Extra checks beyond BDS are allowed only when they never refuse
   what BDS accepts, and are documented as such.
2. Every login refusal uses BDS's disconnect reason for that case.
3. Never panic. Bad input from clients returns an error.
4. No felt lag with 400 players in one spot: no steady-state allocations on
   hot paths, no waiting inside a tick, proven by benchmarks.
5. Never assume the player is right. What a client says is a request, not
   the truth: the server's state decides, with BDS's own checks and
   corrections as the base. Where a cheat or exploit works on BDS, Helix
   closes it with its own stricter rule (marked "Helix's own rule, beyond
   BDS") that never refuses legit play; inventory, items, enchanting and
   client sounds are always checked against server state. Anti-cheat checks
   (movement first, then reach, kill aura, CPS, packet limits) live in one
   anti-cheat module with a shared check interface, not as one-off code.

## Gotchas

- Topics `API_DESIGN.md` does not mark as decided (event list, custom
  events, entity visibility API, commands, permissions, config file) are
  designed with the owner first; ask before adding public packages for them.
