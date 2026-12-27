# What Helix does

Status as of 2026-12-13. Helix follows **Minecraft 1.26.70** (protocol 2259). Helix was **restarted
from scratch with its own architecture.** Everything is written from BDS 1.26.60's and 1.26.70's code, so it should behave as vanilla does; the marks say how far each
part has been checked.

| Mark | Means |
|---|---|
| ✅ | Works, and checked in game or against BDS (the basics at least; not every case) |
| 🧪 | Built from BDS's code, not tested in game yet |
| 🟡 | Partly built: some of it is missing |
| ⬜ | Not built yet |

The full notes for each part (API names, what is assumed, what differs from BDS) are at the
[bottom of this page](#full-notes).

## Server and world

- ✅ Joining: NetherNet, Xbox Live login, encryption, resource packs
- 🧪 Signing in to Microsoft's signaling service (only run against a fake service)
- ⬜ RakNet on by default (it is off)
- ✅ Opening and saving BDS worlds, in BDS's own format
- ✅ Flat and void worlds
- ✅ Vanilla terrain generation in the overworld (the worldgen library) and world types picked in `server.properties`
- ✅ Loading, sending and saving chunks; keeping chunks loaded without a player
- ✅ Regions ticking on many cores, merging and splitting as players move
- ✅ Registry: blocks, items, biomes, entities, creative items and recipes, byte for byte BDS's
- 🟡 Block ticks: random and scheduled ticks run; many blocks' tick behaviour is added, not all
- 🧪 World time and the day cycle (`/time` with `-testcmds`)
- 🧪 Random tick speed while running (`/tickspeed` with `-testcmds`, `Server.SetRandomTickSpeed`)
- 🧪 Sky light and block light, kept per block as BDS keeps them (torches, lanterns, lava and every block that gives off light)
- ⬜ Weather
- 🧪 The void (damage below the world, items removed)

## Players

- ✅ Spawning, seeing each other, the player list
- ✅ Abilities, game modes, permission levels, attributes
- 🧪 Sneaking, sprinting, swimming, gliding, crawling
- ✅ Fall damage, hunger and exhaustion
- ✅ Health, natural regeneration, starving
- ✅ Hitting other players: damage, critical hits, knockback, armour
- 🧪 Damage pipeline: every hurt is made of parts plugins can turn off or scale, one `OnHit` event, per-player enchantments
- ✅ Totems
- 🧪 Shields, putting armour on by using it
- 🧪 Death, death messages, respawning
- 🟡 Respawning at beds and respawn anchors, experience drops on death
- 🧪 Riding (minecarts and boats so far)
- ⬜ Server-side movement checks (left to the optional anti-cheat module)

## Items and inventory

- ✅ Inventory, held by the server: every change the client asks for is checked
- ✅ Creative inventory
- 🧪 Pick block
- 🧪 Dropping and picking up items, items floating and joining up
- 🧪 Eating food
- 🧪 Tools wearing out and breaking
- 🧪 Buckets (water and lava)
- 🧪 Lodestone compasses: linking, tracking records saved as BDS 1.26.70, compasses spin once the lodestone breaks, and keep pointing at the old cell when a piston moves it (as BDS)
- 🧪 Trial spawners as BDS 1.26.70: detection, waves per player, Trial Omen and ominous runs, ominous item spawners, rewards per player, cooldown; trial chamber spawners get their mob configs
- 🧪 Vaults as BDS: player detection, key use with per-player rewards, unlocking and item ejection, shown item; trial chamber vaults get their key and loot table
- 🧪 Sculk catalysts as BDS 1.26.70: a mob's death within 10 blocks becomes charge (its experience as a player kill, no orbs dropped), a player's death too with keepInventory off, bloom, charge cursors spreading veins, sculk, sensors and shriekers that cannot summon; cursor events as BDS's compound tags; saved cursors with BDS's keys. Not checked against BDS: whether players carry the mob category the trigger asks for, and which growths the density check counts
- 🧪 Experience orbs and levels
- ✅ Bows and arrows
- 🟡 Snowballs, eggs, ender pearls: built, but not working in game yet
- 🧪 Nether and End, nether and end portals, moving between dimensions
- ⬜ Potions, milk, crossbows, tridents, mace, fishing

## Blocks

- 🧪 Breaking blocks (speed, tools, enchantments, effects)
- 🧪 Placing blocks, facing and turning as BDS places them
- 🧪 Block drops and experience, for all 1,480 blocks
- 🧪 Water and lava flowing, making obsidian, cobblestone, stone and basalt
- 🧪 Bubble columns: soul sand and magma under water sources, pushing players, mobs, items and boats (boats over a column go out of control, sink in a down column after 3 s and splash; a sunk boat has no gravity and glides through the air until it hits something, and the ground slows it like any boat)
- 🧪 Doors, trapdoors, fence gates, levers, buttons
- 🧪 Fences, panes, bars, stair corners
- 🧪 Walls joining up
- 🧪 Torches, lanterns, ladders falling off without support
- 🧪 Beds, straw beds and cushions, sleeping through the night
- 🧪 Banners (standing and on walls, patterns kept)
- 🧪 Signs and hanging signs (placing, writing both sides, dyes, glow ink, wax)
- 🧪 Jukeboxes and music discs
- 🧪 Items and orbs pushed out of blocks
- 🧪 Fire: spreading, burning blocks away, burning out, soul fire, lava setting fire, flint and steel and fire charges, putting fire out
- 🧪 Burning: players and dropped items hurt by fire and lava, set on fire, put out by water; netherite does not burn
- 🧪 Farming: hoes tilling, farmland wetting and drying, crops and melon and pumpkin stems growing, torchflowers, pitcher crops, nether wart, sweet berries (picking too), cocoa, sugar cane, cactus (and cactus flowers), cactus and berry bush damage, bamboo, kelp, saplings growing into trees, bone meal (also on grass, short grass and ferns, and from dispensers), trampling
- ⬜ Cauldrons
- 🧪 Weather: rain and thunder coming and going, /weather, /toggledownfall, lightning, ice and snow forming, rain wetting farmland and putting out fire, /fog

## Containers and crafting

- ✅ Chests, trapped chests, copper chests, double chests
- 🧪 Ender chests
- ✅ Shulker boxes (items kept when broken)
- ✅ Furnaces, blast furnaces, smokers
- 🧪 Hoppers, dispensers (shears take honeycomb, cut leads and shear mobs, fire charges fly as small fireballs), droppers, crafters
- 🧪 Chest and hopper minecart windows
- ⬜ Barrels, loot tables in chests
- 🧪 Explorer maps from loot chests and cartographers: search for the structure, marker and biome preview as BDS
- ✅ Crafting in the inventory and on the crafting table, and from the recipe book
- 🧪 Special recipes: fireworks (rockets, stars, fade colours), banner copies and patterns, book copies, maps, decorated pots, shields with banners and repairs. Crafters make fireworks, banners and books, not yet the others
- 🧪 Recipes that keep an item's data: dyed shulker boxes and bundles keep their contents and name (by hand, recipe book and crafter); dyed harnesses and cushions keep nothing, as in BDS
- 🧪 Repairing two items in the crafting grid
- ✅ Smithing tables: upgrades and armour trims
- ⬜ Stonecutter, cartography table, brewing stand
- 🧪 Unlocking recipes (by items, water and many items, `/recipe`, saved; tested with bots against BDS 1.26.70's answers, not in game yet)

## Enchanting and repairing

- ✅ Enchanting tables (the lead reports them working in game)
- 🧪 Anvils: repairing, merging, books, renaming, anvils wearing
- 🧪 Grindstones
- 🧪 Looms
- 🟡 Enchantment effects: most built; Fire Aspect, Smite, Bane, Depth Strider, Frost Walker and a few more are not

## Redstone

- ✅ Wire, repeaters, torches, lamps, comparators
- 🧪 Copper bulbs, every oxidation and waxed: toggle on power a game tick later, sounds, light by oxidation, comparator 15 when lit (BDS 1.26.70)
- ✅ Pistons and sticky pistons
- ✅ Observers, pressure plates, note blocks, daylight sensors, target blocks
- ✅ Tripwire, bells, trapped chests
- 🧪 Dragon and piglin heads: the mouth moves while powered (BDS 1.26.70's skull block entity)
- 🧪 TNT and explosions
- ✅ Rails and minecarts (plain, chest, hopper, TNT)
- 🧪 Boats and chest boats (every wood and the bamboo raft; an empty boat floats, falls and slides on its own)
- 🧪 Command blocks (impulse, repeating, chain)
- ⬜ Command block minecarts

Redstone basically fully works in game, but it was written from BDS's code and is not fully tested:
it is not yet compared with BDS side by side, so timing, big circuits and edge cases are unproven.

## Commands
- 🧪 `/particle`: BDS's syntax and answer

- 🧪 Command system (`command` package): commands as Go structs or built in code, no namespace prefix
- 🧪 Suggestions as the client shows BDS's: enums, live (soft) enums, per-player lists, items and blocks
- 🧪 BDS's prebuilt lists (game modes, effects, enchantments, entity types, biomes, game rules...)
- 🧪 Selectors (@a @p @r @s @e @initiator) over every player in every region; `scores={obj=range,...}`; `family`, `dx/dy/dz` (against the target's box) and `rx/rxm/ry/rym` filter as BDS 1.26.70 does, `r`, `rm` and `dx/dy/dz` only find targets in the command's dimension; `hasitem`, `has_property` and `haspermission` too
- 🧪 Scoreboards (BDS 1.26.70): `/scoreboard` with every subcommand and BDS's messages, sidebar/list/belowname slots sent to clients, players kept by unique ID while offline, fake players, saved in the world's `scoreboard` key in BDS's layout; `/execute if|unless score`; `/tellraw` and `/titleraw` with score and selector parts; plugin API `Server.Scoreboard()` (see full notes)
- 🧪 BDS's error messages, permission levels, aliases, middleware
- 🧪 Operators: BDS's permissions.json (by XUID, or by a name bound to the first Xbox Live account that joins with it; nothing granted with online mode off), `/op`, `/deop`, `/permission reload|list|set`, the server console as owner, `Server.Operators()`, `OnPermission`
- 🧪 Reaching any player from any region: `Player.State` to read, `Player.Run` to act, `Host.Find`, `FindName`, `FindXUID`
- 🧪 `/tick` (Helix's own, operators; BDS has none): `query` (target rate, state, mean and P50/P95/P99 tick time), `rate <1-10000>`, `freeze`, `unfreeze`, `step [time|stop]`, `sprint <time|stop>`; players and what they ride are never frozen; `Server.FreezeTicks`/`StepTicks`/`SprintTicks`/`TickState`/`TickTimes`, cancellable `TickStateEvent`; also a page of the `/debug` menu
- 🧪 `/debug redstoneticks [radius|off]` (Helix's own debug system, operators): a number above each circuit part that changed in the last circuit evaluation, its place in the evaluation's order, coloured by phase, with its new strength, and the ticks left on circuit blocks with a block tick waiting; with `/tick freeze` and `/tick step` it shows what each step changed. Not tried in game.
- 🧪 `/debug blockinfo [radius|off]` (Helix's own debug system, operators): a panel beside the block you look at with its name, position, every state, the second layer (waterlogging), sky and block light, the block ticks waiting with ticks left, and its block entity's saved data in short (top-level keys; items and lists are counted, never listed, so a container's contents never reach the client). Not tried in game.
- 🧪 `/debug regions [radius|off]` (Helix's own debug system, operators): the border of your region and a panel refreshed once a second with the region's ID, chunks, players and entities, server and region TPS, and the region's last and average tick time in ms by part of the tick (players, block ticks with liquids, mobs and entities, redstone, light, chunk send, network send, save); `Region.PhaseTimes` records the parts only while a view asks. Not tried in game.

## Not started


- ⬜ Mobs ([entity](https://github.com/helix-bedrock/entity))
- 🧪 `/give` (in the `command/vanilla` package; plugins can remove or replace any built-in command)
- 🧪 `/teleport` and `/tp` (BDS's ten overloads, players and any entity, selectors, ~ and ^, rotation and facing, other dimensions)
- 🧪 `/execute` (BDS 1.26.70's chained subcommands: as, at, in, positioned, positioned as, rotated, rotated as, facing, facing entity, align, anchored, if/unless block, blocks, entity and score, run; `/execute in the_end run tp ~ ~ ~` changes dimension). Not built: block states in if block, block entities in if blocks, other entities' eye heights, commands.execute.failed
- 🧪 `/place feature` and `/place featurerule`. Not built: `/place structure` and `/place jigsaw` (structures are only assembled while a chunk is generated), the cave carver features and clay with dripleaves
- 🧪 `/gamerule` and `/daylock`: every rule changes the running server, is sent to players and saved. `recipesunlock`, `dolimitedcrafting`, `doinsomnia` and `functioncommandlimit` are only stored: Helix has no recipe unlocking, phantom spawning or functions yet.
- 🧪 `/summon` (every BDS 1.26.70 form: rotation, facing, spawn event, name tag)
- 🧪 `/tag` and the selector argument `tag=`: tags on players and entities, saved with them
- 🧪 `/title`, `/say`, `/me`, `/list`, `/kick`, `/playsound`, `/stopsound`, `/hud`, `/camera`, `/aimassist`, `/controlscheme`, `/camerashake`, `/playanimation`, `/dialogue`, `/xp`
- 🧪 `/stop`, `/setmaxplayers`, `/changesetting` and `/save hold|query|resume`. `allow-cheats` (server.properties) and `/changesetting allow-cheats` leave players the commands BDS leaves them. `/save hold` copies a snapshot of the world into `worlds/.save-hold/` and `/save query` lists that copy, as Helix's world files cannot be held still in place
- 🧪 `/loot` (spawn, give, insert, replace; from a loot table, a mob's death or a block's drops; tested with bots against BDS 1.26.70's answers, not in game yet)
- 🧪 `/music` and `/mobevent`. The ender dragon's event holds back the End's first dragon; the other two hold back pillager patrols and the wandering trader
- 🧪 `/setblock`, `/fill`, `/clone`, `/testfor`, `/testforblock`, `/testforblocks` (block states, every mode; answers match a running BDS 1.26.70, tested with bots in `test/debug/sim/commands_test.go`, not tested in game). A command reaches the blocks of the region it runs on, and not from the console
- ⬜ The other vanilla commands (/gamemode and the rest; test stand-ins with `-testcmds`)
- 🧪 Forms, titles, the action bar, toasts, boss bars, sidebars and sounds (see below)

[API_DESIGN.md](https://github.com/helix-bedrock/.github/blob/main/API_DESIGN.md) lists which
topics are designed. **The API is not stable yet:** names and behaviour may still change between
commits.

## Full notes

<details>
<summary>Every part in detail</summary>

- **Scoreboards (from BDS 1.26.70's code, research note scoreboard-1.26.70; tested with bots in `test/debug/sim/scoreboard_test.go` and `game/scoreboard` unit tests, not tested in game or compared with BDS):** `game/scoreboard` is the model: objectives (name, display name, criteria dummy only), identities by BDS's numbers (never reused, LastUniqueID) for players (unique ID, kept while offline), entities (unique ID) and fake players (name), scores, the list, sidebar and belowname slots with ascending/descending, and the `scoreboard` level key's NBT (LastUniqueID, Entries, Criteria, Objectives with Scores, DisplayObjectives) read and written in BDS's layout, saved with level.dat and on close when changed. An identity holding no score is forgotten. `/scoreboard` (game directors, `command/vanilla/scoreboard.go`): objectives add (criteria checked first, then a used name, then an empty one), remove, list (by name), setdisplay (sortable list/sidebar, belowname without order, descending by default, no objective clears); players set/add/remove (add and remove detect overflow and skip that holder, one summary line: holder and new score for one, a count for more, nothing when none changed), reset, list, test (inclusive, `*` for no bound), random (min must be below max), operation (`+= -= *=` overflow is BDS's integerOverflow error and stops; `/=` and `%=` round toward zero and do nothing for 0; `<` `>` `><`; `*` on both sides is noMultiWildcard; sources without a score skipped, none left is allMatchesFailed). `*` is every tracked identity; a name that is no online player's is a fake player; objective arguments are a soft enum (any word, as typed). Clients (`actor/player/host_scoreboard.go`, as BDS sends it): a slot set sends SetDisplayObjective and, for list and sidebar, all its scores (belowname's come on join and as they change; the same objective and order again sends nothing), a cleared slot an empty SetDisplayObjective, a removed objective a SetScore remove per score while still shown and then RemoveObjective (shown or not), score changes and resets of shown objectives SetScore; a joining player gets every slot in use with its scores; offline players' scores go as player entries with their unique ID. A joining player whose name a fake player has takes over its identity and scores (SetScoreboardIdentity to all when it shows). An entity removed for good (death, /kill; not a chunk unload) loses its scores and identity (`world.Dimension.OnEntityRemoved`). Selectors read `scores={obj=range,...}` (N, N.., ..N, N..M, ! per objective; no score fails, negated or not). `/tellraw` and `/titleraw` (`command/vanilla/tellraw.go`, `command/vanilla/rawtext.go`): BDS's rawtext checks and error keys (commands.tellraw.jsonStringException and commands.tellraw.error.*), selector parts (names joined ", ") and score parts (scores of all found joined ", ", a plain name no one has read as a fake player, missing ones left out) worked out when the command runs, "*" per reader (its own name or score); sent as a text object (TextPacket json), /tellraw silent with one success, /titleraw clear/reset/title/subtitle/actionbar/times with commands.titleraw.success. Plugin API: `Server.Scoreboard()`/`Host.Scoreboard()` give the `scoreboard.Board` (AddObjective, RemoveObjective, Objectives, SetDisplay, ClearDisplay, Score, SetScore, AddScore, Modify, ResetScore, ResetScores, RemoveIdentity, Scores, ScoresOf, Identities, Watch for changes); `player.ScoreKey` gives a player's or entity's key; `Player.SetScoreboard` shows one player a plugin's own `scoreboard.New()` board instead of the world's, as Paper's per-player scoreboards (nil goes back). Gaps closed 2026-12-19 (research sections 9-10): success count is one per success line (BDS's rule, confirmed), `players list *` is one line like no name; belowname writes "<score> <display name>" into each online player's score tag (set on slot set, score change and join; cleared on reset, slot clear, objective removal; plugin score tags left alone when clearing); slot filters: sidebar leaves out fake players named `#...`, list shows players and such fake players, belowname players only; a slot set again in another order is cleared first; slots of other names and criteria other than dummy from a world file are kept and saved, an objective of an unknown criteria dropped on load, read-only criteria give objectiveReadOnly; a `*` score part the reader has no score for is sent as written, a `*` selector part is the reader's name tag; random reports set.success for one, operation.success for more; operation tells operation.notFound [objective, source] per target and source without a score; malformed `scores=` is commands.generic.syntax at the bad token, `scores` twice is duplicateSelectorArgument, syntax errors show 10 characters of context; an unknown operator is invalidOperation; /execute if|unless score tells score.notFound; Molang `query.scoreboard` answers entities' scores. Still unconfirmed: the exact grammar token BDS's syntax error points at per malformed case (built from the grammar's expected token); BDS reads part of this in 1.21.3 only (same shape expected in 1.26.70).
- **/execute (from BDS 1.26.70's command list and code, tested with bots in `test/debug/sim/execute_test.go`, not tested in game or compared with BDS):** `command/vanilla/execute.go`, game directors, sent to the client with BDS's chained overloads (ExecuteChainedOption_0, its words and enums). Each subcommand hands each of its contexts to the next, depth first, as BDS does. as (executor), at (position, rotation and dimension of each target), in (dimension; x and z scaled by 8 in and out of the nether), positioned (~ ^ from the context), positioned as, rotated (~ from the context's), rotated as, facing a point or an entity's eyes or feet (BDS's angles), align (each of x, y, z once, else commands.execute.align.invalidInput), anchored eyes|feet (moves the position to the eyes or feet of the entity it was taken from, so ~ and ^ both start there), if|unless block (type only), blocks (both layers, masked skips air, 32768 limit, BDS's not-loaded and out-of-world errors), entity, and run. A selector finding nothing gives noTargetMatch for that context; a failed test gives commands.execute.falseCondition wherever it stands and drops the context; a test that ends the line answers trueCondition (if blocks: with the count). The lines and success counts of every command run are /execute's. Selectors in the chain are read from each context (@s is the executor, distances from the context's position). `/tp` to a position moves into the context's dimension. A context whose executor is a player on another region runs its command there at that player's next tick, and the player who typed /execute is told its lines then (Helix's regions; BDS has one thread). Command system: `command.Chain` (rest of a chained command), `command.CommandLine` (a whole command as an argument, syntax checked while reading), `Output.Append`; engine: `player.ContextSource` (`NewContextSource`, `With...`, `RunOnExecutor`), `SourceDimension`, `SourceRegion`, `BlockAt`, `LiquidAt`, `TargetPosition`, `TargetEyeHeight`, `Host.DimensionNamed`. if|unless score (`command/vanilla/executescore.go`: compare forms and matches with a range, "!" inverting it; a missing objective is BDS's objectiveNotFound error and counts as no score, which fails if and passes unless). Not built: block states in if block (no block state argument), comparing block entities in if blocks, eye heights of entities other than players (they use their feet), commands.execute.failed for executors whose command failed, and `as` with a non-player entity moving it with /tp (tp moves players only).
- **/teleport (written from BDS 1.26.60's code, not tested in game):** `command/vanilla/teleport.go`, BDS's TeleportCommand with its alias /tp and its ten overloads in BDS's order: to a position, to a position with yRot and xRot (~ from the victim's own), to a position facing a position or an entity, the same four with a victim first, to an entity, and a victim to an entity; checkForBlocks and forceProvidedPositionOnDimensionChange are taken as BDS has them. Positions are read from the runner (~ and ^ work), selectors pick players (@s, @p, @a, @r, @e for players, names, r, rm, x, y, z, m, l, lm, c). A victim gets off what it rides, keeps its rotation unless told, and lands with its fall distance reset; going to a player in another dimension changes dimension and puts the victim at that player's place. Messages: commands.tp.success.coordinates (names, x y z to two places) and commands.tp.success, commands.generic.tooManyTargets for a destination selector that finds more than one, noTargetMatch. New player API: `Player.Teleport(dim, feet, rot)`, `Player.Dimension`, `player.EyeHeight`. Not built: checkForBlocks refusing a spot inside blocks (commands.tp.safeTeleportFail), commands.tp.far, and entities other than players. Whole x and z coordinates are the middle of the block, as in BDS (5 is 5.5, -5 is -4.5; y, 5.0, ~ and ^ are left as typed); the command parser does this for every position argument (/tp and its facing point, /summon, /particle, /execute positioned and facing), not for rotations or selector x, y, z.
- **Built-in commands and reaching players (written from BDS 1.26.60's code, not tested in game):** built-in commands live in the `command/vanilla` package, one file each, on the public API only, registered for the owner "minecraft" by the server; a plugin removes one with `player.Commands(setup).Remove` or replaces it by registering the same name. `/give <player> <itemName> [amount] [data]` follows BDS's GiveCommand: amount 1 to 32767 and data 0 to 32767 with BDS's too small and too big messages, whole stacks into the inventory and the rest dropped at the player, "commands.give.success" to the runner and "commands.give.successRecipient" to each player; the components argument is not built, and the item's name in the message is the name typed (BDS's item display name not read). Operators only (game directors), as in BDS; operators come from the operator list (permissions.json, `/op`, `/deop`). `/event entity <target> <eventName>` matches BDS 1.26.70's /event (code read, not tested in game): any entity type, success and failure lists of entity types, players take the raid omen events of their entity file (counted as run; they change nothing until raids are built). New player API: `Player.Run` runs a function on the player's own region at its next tick (the way to reach a player in another region; panics are caught and logged), `Host.FindName`, `Host.FindXUID`, `Host.NewItem`, `Host.MaxStack`, `Player.Drop`, `Player.Message`, `Player.MessageTranslated` and `Player.SetPermission`.
- **Commands (written from BDS 1.26.60's code, not tested in game):** the `command` package. A command is a `Spec` of struct overloads (exported fields are the arguments: int, float, bool, string, `Text`, `Position`, `BlockPosition`, `Targets`, `Literal`, `Item`, `Block`, any enum type, `Optional[T]`) or made with `NewBuilder` (`Param`, `Opt`, `Lit`, `Args`). There is no namespace prefix: a plugin's `home` is /home, and registering a taken name replaces it, logged with both owners. `player.RegisterCommand`, `player.Commands` and `Host.Commands` give the `Manager`: `Register`, `Add`, `Remove`, `Command`, `Commands`, `Wrap` (middleware around every command), `SetEnumOptions`, `RefreshEnum`, `Execute`, `Packet`. Enums are string types with `Type()`; `Options(src)` gives per-player options and `Dynamic()` makes a soft enum whose new options reach players at once (UpdateSoftEnum). BDS 1.26.60's own lists, dumped from its memory (`enum_probe.py`, private), are prebuilt with constants (`EnumItem`, `EnumGameMode`...): game modes, difficulties, dimensions, enchantments, effects, damage causes, equipment slots, game rules, easings, structure rotation and mirror, weather, HUD, permission levels, times of day, fill and setblock modes; Item, Block, EntityType and Biome are filled from the registry in BDS's order (full name then short; short first for entity types). Players get only the commands their command permission allows, at join after the recipes (where BDS sends it is not checked) and again when anything changes. Parsing gives BDS's messages (unknown command, syntax error with the place, not a number, not true or false, no player, no targets); with several overloads the error is the one that got furthest. A panic in a command is caught, logged with its owner, and reported as BDS's unknown error. Output goes back in a CommandOutput. Selectors resolve players only (no other entities yet) with name, type, m, r, rm, x, y, z, l, lm and c, reading every player through the new `Player.State`, which any region may read. `RelativeFloat` is a number that takes ~ (BDS's RelativeFloat, sent as the value type). Not done yet: most vanilla commands, the console as a source, BDS's exact parser (its grammar tables) and selector arguments beyond those, ^ coordinates checked against BDS, whether BDS also puts a command's own name in its alias enum, and the syntax error's context, which shows the whole line where BDS may cut it.

### What works

- **Networking:** NetherNet (RakNet is off by default), and the login the way BDS 1.26.60 does it (Xbox Live
  checks, encryption, resource packs). NetherNet's HTTP server, its limits, its timing, the status reply, public addresses and `server-udp-ports` (`-udp-ports`) were compared with the BDS code and match it. NetherNet LAN signaling is on, and each connection has its own UDP port as in BDS; `-udp-port` puts them all on one port instead. Signing in to Microsoft's signaling service is written from the BDS code (`-nethernet-id`, `-application-id`, `-application-tenant-id`, `AppCertificate.pfx`) but has only run against a fake service. Still different: WebRTC is pion where BDS has libwebrtc. Stricter than BDS on purpose, against floods and oversized input only: a message is cut at the 256 KiB announced in SDP and a packet at 16 MiB, at most 1024 offers are negotiated at once, one address may hold 16 of the 64 HTTP connections, and LAN discovery takes packets from local networks only. One-segment packets are received with no copy, and SCTP skips its checksum when the client offers that. Writes to one connection run one at a time, outgoing packet hooks and version conversion included (protocol 30d0e8f), and the Listener keeps its own copies of the configured resource packs and experiments, so changing the config's slices after `network.New` changes nothing (both from a 2026-11-08 concurrency review). **Stopping:** Ctrl-C, and on Windows Ctrl-Break or closing the window (SIGTERM), tell every player the server shut down (Disconnect, reason Shutdown), all at once, before the network listener closes (closing it closes the sockets players are connected over), waiting up to 2 seconds for each client to acknowledge it (nethernet 3c60f03), then save the world; a second one kills the server at once. A panic in a region tick, a chunk job, a player's goroutines, the global owner or the periodic saver is recovered: every player gets the same disconnect at once, without waiting for a tick, then the server stops and saves what it can, and `Server.Run` returns the crash (`world.Scheduler.SetPanicHandler`, `player.HostConfig.OnPanic`, `Host.Kick`). This is Helix's choice: BDS only installs a crash dump handler and sends nothing. If the crashed region was needed to save, stopping may hang; the second Ctrl-C ends it.
- **Worlds:** the world folder (`worlds/Bedrock level`, BDS's layout) opens at boot through the
  `world` library's stores. Players spawn at the level.dat spawn, or where a BDS world saved them.
  Flat and void worlds generate.
- **World types and settings:** `server.properties` (BDS's format; `-config` names another file,
  written with the defaults if missing) holds `server-name`, `max-players`, `online-mode`,
  `view-distance`, `tick-distance`, `level-name`, `level-seed` and Helix's own `level-type` and
  `level-type-options`. `level-type` is `vanilla` (BDS 1.26.60's overworld from the worldgen library,
  built over Helix's own block and biome registry), `flat`, `void`, or a type a plugin adds to
  `Config.Generators` (`generator.Type`). Empty means what level.dat says; a new world is vanilla.
  The options are a worldgen JSON file for vanilla (biomes, features, structures, terrain) and the
  flat layers for flat. Structure block entities (chests, beds, bells, spawners) come with their
  chunks; chests keep their loot table and seed but are not filled when opened yet. Springs come with the
  block tick BDS's spring feature leaves pending (one tick after generation, on the chunk's queue), so
  they pour out of cave walls in Helix's own liquid ticks. Unchanged
  generated chunks are not saved, as BDS. Players start on the ground of the spawn column
  (`world.Spawner`): BDS's spawn search is not ported. The Nether and the End open beside the
  overworld with worldgen's vanilla terrain (also in a flat world, as BDS; a void world's stay void);
  the End crystal on top of each obsidian pillar spawns on its chunk's first tick, with its bedrock base showing. Text seeds are refused: how BDS turns text into a number
  is not read. Vanilla terrain through Helix's registry is not yet compared block for block with a
  BDS world of the same seed; a check of 64 chunks gave real terrain at about 25 ms a chunk.
- **Chunks:** each player's simulation zone (tick-distance) stays loaded and changed chunks are
  saved at the end of each tick. The view zone (view-distance) is loaded, encoded once, sent in
  BDS's sub-chunk request mode and released. A ticket (`KeepLoaded` on a box, a radius or a list of
  chunks) keeps chunks loaded without a player, ticking or frozen, until it is released. BDS keeps
  the whole view loaded; Helix keeps, past the simulation zone, the ring of chunks around it loaded
  and not ticked, so what reaches past the border (a dispenser's shears, redstone, a plate) finds
  them there, and shears reach mobs that do not tick, again and again, as on BDS 1.26.70 (tested
  with units, not in game). An entity a piston pulls out of such a chunk stays in it, not ticking,
  wherever it now stands, until the chunk ticks or any entity is created in the world (every
  dimension counts), as measured on BDS 1.26.70; /tp moves it for good at once. Queued block ticks in the zone's outer 8 blocks now run, as on BDS.
  A clock or counter of repeaters, comparators and torches further out in the view runs on too, in
  step with one that ticks, while its blocks keep their look until their chunk ticks: Helix holds
  just the chunks with such parts. Out of every view it stands still and later goes on where it
  stopped (measured on BDS 1.26.70; tested with units, not in game). Helix remembers at most
  262144 circuit parts of unloaded chunks; past that the oldest start from what their blocks show.
- **Regions:** loaded chunks belong to regions that tick in parallel at 20 TPS each and merge and
  split as players move (`TickCores` sets how many cores tick). A player who moves far away, such
  as by a teleport, goes straight to the region there instead of merging the two.
- **Block ticks:** random ticks at the level's random tick speed and the two scheduled tick queues,
  loaded from and saved to the chunk, on a world tick kept in level.dat.
- **Players and entities:** players see each other (AddPlayer within BDS's 57-chunk disc,
  `EntityViewRadius2`, changeable while running), MovePlayer for their movement, and the player
  list. Other entities stay in loaded chunks, pass to the region they move into and unload with
  their chunk; where they were is saved when they leave. The void is BDS's (not tested in game yet):
  more than 16 blocks below the dimension's lowest block, so it moves with a deeper world. Players
  there take 4 void damage a tick, creative and spectator too, as in BDS; everything else (items,
  orbs, TNT, carts, projectiles, cushions) is removed. `Systems.OutOfWorld` and `Systems.Void`
  replace the check and what it does, `OnVoid` can stop or change it, `TuneVoidDamage` sets the
  damage, and an entity owner can answer with its own `OutOfWorld`. Trident Loyalty is not built.
- **Abilities:** permission levels, game mode and attributes follow BDS 1.26.60 (layered abilities,
  its per-game-mode rules, its saved format) and are sent at join in BDS's order.
- **Player data for plugins (tested with bots, not in game):** a player's place (`Position`,
  `EyePosition`, `Rotation`, `Location`, `BlockPos`, `Direction`, `Facing`; `State().Location()` from
  any region), game mode, movement flags (on ground, in water, climbing, sneaking, sprinting, swimming,
  crawling), turning it (`SetRotation`, `LookAt`, which keep its fall distance), flight
  (`SetAllowFlight`, `SetFlying`, `SetFlySpeed`), movement speed (saved), maximum health, absorption,
  total experience, what its client said at login (ping, language, device, version, protocol,
  address), `Kick` with a message and `Transfer` to another server (`test/debug/sim/playerdata_test.go`).
- **Particles (tested with bots, not in game):** `Region.SpawnParticle` shows a particle effect to
  every player whose client has the chunk, `SpawnParticles` a burst of them within a spread, and
  `Player.SpawnParticle` and `SpawnParticles` show them to one player alone. The `game/particle` package
  names the 192 vanilla effects, generated from Mojang's bedrock-samples 1.26.60.5. `/particle
  <effect> [position]` is BDS's: game directors, any name, answered with BDS's
  commands.spawnParticleEmitter.success (`test/debug/sim/particle_test.go`). Jukebox and note block particles
  now name their dimension, so they show in the nether and the end too.
- **Entity visibility (tested with bots, not in game):** `Player.HideEntity` hides any entity
  (players, mobs, items, projectiles...) from one player for a plugin, `ShowEntity` shows it
  again, and `CanSee` asks. The client is told the entity is gone, a hidden player leaves that
  player's list and is listed again before it is shown, a hidden item cannot be picked up, and it
  holds by unique ID, so a player who comes back or a mob that loads again stays hidden. An entity
  is hidden while any plugin that hid it is on: turning the plugin off shows it, on hides it again.
  `world.Entity.SetVisibleByDefault(false)` hides an entity from everyone but the players shown it
  (`test/debug/sim/visibility_test.go`, `world/visibility_test.go`).
- **Death, respawn and game mode events (tested with bots, not in game):** `OnDeath` may change the
  death message and its parameters (none shows no message) and keep the player's items; `OnRespawn`
  may bring the player back anywhere, facing a set way, in another dimension too, and the client is
  shown the place when it presses respawn; `OnGameMode` may refuse a game mode change or give
  another, and `SetGameMode` reports a refusal. `/gamemode` is BDS's: a mode by name, letter or
  number (0, 1, 2, 5) for the runner or named players, answered with BDS's lines for the mode the
  player got (`test/debug/sim/life_test.go`).
- **What players do (tested with bots, not in game):** `OnLogin` sees who logs in and what its
  client says of itself, and may refuse it with a message; `OnKick` may keep a player kicked or
  change the message; `OnCommand` may cancel a typed command or run another; `OnHeldSlot` may
  refuse a hotbar slot, and `HeldSlot` and `SetHeldSlot` read and set it; `OnItemPickup`,
  `OnAttack`, `OnEntityInteract` and `OnSwing` may refuse a pickup, an attack, a use of an entity
  (riding, feeding...) or a swing shown to others; `OnBedEnter` sees vanilla's answer to a bed and
  may refuse it or let the player sleep anyway (by day, from afar), and `OnBedLeave` hears players
  getting up (`test/debug/sim/actions_test.go`).
- **Screen, sounds and forms (tested with bots, not in game):** `ShowTitle` (a title, its subtitle
  and its times), `ClearTitle`, `ResetTitle`, `SendActionBar`, `SendPopup`, `SendTip` and
  `SendToast` show a player text on its screen; `PlaySound`, `StopSound` and `StopAllSounds` play
  and stop sounds for one player, `Region.PlaySound` for everyone near a place. `SendForm` shows a
  player a form from the `server/form` package (`ActionForm`: buttons with pictures; `ModalForm`: yes or
  no; `CustomForm`: labels, text inputs, toggles, sliders, step sliders and dropdowns) and hands
  the plugin its answer, checked against the form: one that does not fit counts as closed. Up to 64
  forms wait for a player, and `CloseForms` closes them (`test/debug/sim/screen_test.go`, `server/form/form_test.go`).
  `ShowBossBar` and `HideBossBar` give a player a boss bar of its own (title, progress, colour);
  `ShowSidebar` and `HideSidebar` a sidebar of lines, in order (`test/debug/sim/bars_test.go`).
- **How a player looks and what it sees (tested with bots, not in game):** `SetNameTag` and
  `SetScoreTag` show another name and a line under it over a player's head, to those who see it and
  to those who come to see it later; `SendBlock` shows one player a block the world does not have,
  until `ResetBlock`; `HideHUD` and `ShowHUD` hide and show parts of its HUD; `ShakeCamera` and
  `StopCameraShake` shake its view; `ExecuteCommand` runs a command as the player and tells it what
  the command said; `OpenSign` opens a sign's editor, and `OnSignEdit` may change or refuse what is
  written; `SetCanPickUp` stops a player picking up items (`test/debug/sim/looks_test.go`).
- **Health, effects, wear and emotes (tested with bots, not in game):** `OnHeal` may refuse or
  change a heal (food, peaceful, Regeneration, Instant Health; a refused food heal costs no
  exhaustion); `OnEffect` may refuse or change an effect given, or keep one taken away, and hears
  effects run out; `OnItemDamage` may refuse or change the wear of a player's item, and
  `OnItemBreak` hears it break; `OnEmote` may keep a player's emote from the others. Emotes are
  shown to those who see the player, at most one every 10 ticks (Helix's own rule, not yet
  compared with BDS) (`test/debug/sim/vitals_test.go`).
- **Food, portals, skins, respawn points and books (tested with bots, not in game):** `OnFood` may
  refuse or change hunger changing from food, exhaustion or the peaceful difficulty (`SetFood`
  fires none), and `Exhaust` costs a player exhaustion; `OnPortal` may keep a player from going
  through a nether or end portal, and `OnDimensionChange` hears it arrive in another dimension by a
  portal, a teleport or a respawn; `OnSkinChange` may refuse or change the skin a player changes
  to while playing, and `Skin` and `SetSkin` read and set it; `SpawnPoint`, `SetSpawnPoint` and
  `ClearSpawnPoint` read, set and clear a player's own respawn point, and `OnSpawnSet` may refuse
  a bed's or a respawn anchor's; `OnBookEdit` may refuse or change a book's edit or signing;
  `Host.Dimension` finds a dimension by its number (`test/debug/sim/selfevents_test.go`).
- **Mob hurts, deaths and the mob API (tested with bots, not in game):** `OnMobHurt` may refuse
  or change a mob's hurt once its damage sensors and hurt time let it through, and says which
  player or mob hurt it; `OnMobDeath` may change what a dying mob drops and the experience it
  leaves; a mob's `Position`, `Dimension`, `MaxHealth`, `SetHealth`, `Kill`, `Remove`, `NameTag`,
  `SetNameTag`, `SetNameTagAlwaysShown`, `Persistent`, `SetPersistent`, `Baby`, `Target`,
  `SetTarget` and `Teleport` read and change it (`test/debug/sim/mobevents_test.go`).
- **Mob spawns (tested with bots, not in game):** `OnMobSpawn` hears a mob about to enter the
  world and why (`SpawnReason`: the world's spawning, a spawner, a spawn egg, breeding, a hatched
  egg, a beehive, a built golem, a bucket, a jockey's rider, a structure, a transformation, a
  shrieker's warden, a definition's summons, a slime's split, Oozing or Infested, /summon). The
  mob's definition has run when it fires, so the listener sees it as it spawns (a calf, its
  health) and may set it up or refuse it: a refused spawn egg is kept, a refused golem leaves its
  blocks, a refused transformation leaves the mob as it was. `SpawnMob`, `SpawnMobEvent` and a
  saved mob loading with its chunk fire none (`test/debug/sim/mobspawn_test.go`).
- **A village's own mobs (measured on BDS 1.26.70, not tested in game):** iron golems come to a
  village with 20 beds and a bed for every villager, once three in four villagers worked in the last
  day, up to one for every ten villagers; cats come up to one for every four, five at most. Places,
  ground, rate (about 100 golems an hour) and the village's box match, so iron farms work as there. A
  village ticks only with a player near (`game/village/spawn.go`).
- **Wandering trader (measured on BDS 1.26.70, not tested in game):** he comes on his own, with two
  llamas, to the bell of the village a player is at (`game/trader`).
- **Structure spawn areas (written from BDS 1.21.3's code, not tested in game):** pillager
  outposts (pillagers, captains), swamp huts (witches), ocean monuments (guardians) and nether
  fortresses (blazes, wither skeletons, zombified piglins, magma cubes, skeletons) keep
  spawning their mobs, as BDS: the generator gives
  each chunk's areas (`world.SpawnAreaGenerator`, rebuilt from the seed, not saved, as BDS
  1.26.70), the entity library's spawner spawns there before the normal cluster.
- **Mob persistence (written from BDS 1.21.3's code, not tested in game):** as BDS, a mob
  becomes persistent (never despawns) when it accepts any player interaction (fed, sheared,
  milked, leashed, named, ridden, traded with), when it follows a player's food (tempt), and
  when it spawns from a spawn egg, breeding, hatching, a bucket, a structure, a transformation,
  a slime split or /summon. Natural spawns persist only when their spawn rule has
  `minecraft:is_persistent`; spawner mobs never do. Assumed: every hatch counts (BDS lists
  chicks and turtles; sniffers and happy ghasts not checked).
- **Entity and projectile order (measured on BDS 1.26.70, not in game, helix#63):** entities tick
  newest first; projectiles fly after them, a chunk's oldest first, what players threw newest
  first, and hit wind charges, ghast fireballs, wither skulls, shulker bullets and llama spit.
  The chunks round a player tick in an order drawn anew every second. That chunk order holds
  while fewer entities tick than there ever were projectiles at once; otherwise projectiles fly
  by their place in the world's list of projectiles (or of entities), the last place first, as
  BDS walks the shortest of those three lists (`Region.flightOrder`). The newest removed in a
  tick frees its place first (one BDS /kill measured).
- **Projectile events (tested with bots, not in game):** `OnProjectileLaunch` hears a player, a
  mob or a dispenser launch a projectile (a throw, a bow or crossbow shot, a trident, a mob's shot)
  before it enters the world, and may change it or refuse it: a refused launch costs the player
  nothing (the item stays, no cooldown, no wear; a crossbow's charge is spent all the same) and a
  dispenser keeps its item. `OnProjectileHit` hears a flying projectile hit a block, a player, a
  mob or an end crystal before anything comes of it; refused, it flies on as if nothing were there
  (through an entity, which it never hits again, or on into the block). A projectile's `Owner`,
  `Shooter`, `Position`, `Critical`, `SetCritical`, `Stuck` and `Remove`. `SpawnProjectile` fires
  no launch event (`test/debug/sim/projectile_test.go`).
- **Item events (tested with bots, not in game):** `OnItemSpawn` hears an item about to enter the
  world (a block's, a mob's or an explosion's drops, and the other items the game throws out), and
  may change its stack, speed and pickup delay or refuse it; a player's drop fires `OnItemDrop`
  instead, and `SpawnItem` fires none. `OnItemDespawn` hears an item that has lain its lifetime;
  kept, it lies for another. `OnItemMerge` hears an item about to join a stack near it; kept apart,
  they try again on a later tick. An item's `Position`, `Velocity`, `SetVelocity`, `PickupDelay`,
  `SetPickupDelay`, `Age` and `Remove` (`test/debug/sim/itemevents_test.go`).
- **World events (tested with bots, not in game):** `OnLightningStrike` hears lightning about to
  strike (a thunderstorm's, or a Channeling trident's on what it hit or on a lightning rod) and
  may move it or refuse it: no bolt, no fire, no one hurt. `Host.StrikeFor` strikes with the event,
  `Host.Strike` without. `OnTimeSkip` hears the night about to be skipped by sleepers and may
  shorten it or refuse it; the sleepers wake all the same. `OnWeatherChange` and
  `OnThunderChange` hear rain and thunder about to start or stop and why (the weather's cycle, a
  command, a night slept through) and may refuse it: the weather stays as it was, and a cycle's
  timer is drawn again (`test/debug/sim/worldevents_test.go`, `game/weather/weather_test.go`).
- **Block growth events (tested with bots, not in game):** `OnBlockGrow` hears a plant about to
  grow on a random tick or from bone meal (crops, stems and their melons and pumpkins, nether
  wart, cocoa, sweet berries, pitcher crops, sugar cane, cactus, bamboo, kelp, chorus flowers,
  weeping, twisting and cave vines, big dripleaves), with the plant it grows from.
  `OnBlockSpread` hears grass spreading onto dirt and vines onto the blocks around them.
  `OnBlockFade` hears a smothered grass block or farmland turning to dirt (dried out, under a
  solid block or trampled). `OnMoistureChange` hears farmland getting wetter or drier.
  `OnStructureGrow` hears a sapling about to grow into a tree, and may change the tree it grows.
  `OnBlockFertilize` hears bone meal about to be used by a player or a dispenser. Each may be
  refused: the blocks stay as they are, and refused bone meal or growth from it uses no bone
  meal. What bone meal scatters around (grass, flowers, seagrass, coral, sea pickles) fires only
  `OnBlockFertilize`. The farm package asks through its `Guard` (`farm.Change`)
  (`test/debug/sim/blockgrowth_test.go`).
- **Fire events (tested with bots, not in game):** `OnBlockIgnite` hears a block about to catch
  fire, with the cause: fire spreading into the air near it or lighting a campfire beside it,
  lava setting fire near it, a player's flint and steel or fire charge, or lightning. `OnBlockBurn` hears a
  block about to burn in the fire beside it (burnt away, often to fire, or TNT lit). Fire going
  out (rained on, with nothing to stand on or left to burn, or old; soul fire off soul sand or
  soul soil) is an `OnBlockFade`. Each may be refused: nothing is lit, the block does not burn,
  or the fire burns on and asks again on its next tick; refused flint and steel is not worn and a refused fire charge is kept. The
  fire package asks through its `Guard` (`fire.Change`) (`test/debug/sim/fireevents_test.go`).
- **Liquid events (tested with bots, not in game):** `OnBlockFromTo` hears water or lava about
  to flow from one block into the next, with the liquid it would put there. `OnBlockForm` hears
  lava about to turn to obsidian, cobblestone or basalt (water beside or above it, or blue ice
  over soul soil), and water about to turn to stone with lava flowing down into it. Each may be
  refused: the liquid does not flow there, or the blocks stay as they are and are asked about
  again when they next change or tick. The liquid package asks through its `Guard`
  (`liquid.Change`) (`test/debug/sim/liquidevents_test.go`).
- **Circuit events (tested with bots, not in game):** `OnPistonExtend` hears a piston about to
  push out, with the blocks that move and the ones in the way that break. `OnPistonRetract`
  hears a piston about to pull its arm in, a sticky one with the blocks it pulls back.
  `OnNotePlay` hears a note block about to play (used, hit or given power), and may change the
  instrument and the note. `OnBlockDispense` hears a dispenser or dropper given power about to
  fire one of the item in a slot. Each may be refused: a piston stays as it is and tries again
  every redstone tick, a note block plays nothing (a use still tunes it), and a dispenser or
  dropper keeps the item and clicks as an empty one does. The circuit package asks through its
  `Guard` (`circuit.Change`) (`test/debug/sim/circuitevents_test.go`, `block/circuit/guard_test.go`).
- **Bucket events (tested with bots, not in game):** `OnBucketFill` hears a player about to fill
  an empty bucket from water, lava or powder snow, with the block and the bucket it becomes.
  `OnBucketEmpty` hears a player about to empty a bucket of water, lava, powder snow or a mob,
  with where it empties. `OnBucketEntity` hears a player about to catch a fish, an axolotl, a
  tadpole or a sulfur cube in a bucket. Each may be refused: the block, the mob and the bucket
  stay as they were, and a snow layer the bucket would empty into stays
  (`test/debug/sim/bucketevents_test.go`).
- **Mount and leash events (tested with bots, not in game):** `OnMount` hears a player about to
  get on a boat, a minecart, a cushion or a mob it rides (a horse, a pig, a strider). `OnLeash`
  hears a player about to tie a mob to itself with a lead, and `OnUnleash` one about to take its
  lead off. Each may be refused: the player stays off, and the mob stays as it was, the lead
  kept in the player's hand (`test/debug/sim/rideevents_test.go`).
- **Chunk events (tested with bots, not in game):** `OnChunkLoad` hears a chunk loaded whole into
  the world (a player's simulation distance, a dispenser at its border or a ticket holds it), read from the save or just
  generated (`New`). `OnChunkUnload` hears a chunk about to unload, before it is saved, so what a
  listener changes in it is saved with it. The world package runs them through
  `Dimension.SetChunkHooks` (`test/debug/sim/chunkevents_test.go`, `world/chunkhooks_test.go`).
- **Vehicle and hanging events (tested with bots, not in game):** `OnVehicleDamage` hears a boat
  or a minecart about to take a hit, with the damage, which a listener may change;
  `OnVehicleDestroy` hears one about to break. `OnHangingBreak` hears a painting about to come
  down (hit, an explosion, or its wall gone: `HangingCause`), and `OnHangingPlace` a player about
  to hang one, with the picture, which a listener may swap for another that fits. Each may be
  refused: the vehicle takes nothing or stays, worn out, and asks again on the next hit; the
  painting stays up or stays in hand (`test/debug/sim/vehicleevents_test.go`).
- **Menus (tested with bots, not in game):** as Paper's custom inventories, `Host.NewMenu` makes a
  chest, double chest, hopper or dispenser window no block holds, with a title, and
  `Player.OpenMenu` shows it to one player. Its slots are a plain `Inventory` the plugin fills;
  `ContainerItemEvent` hears each change the player asks for with `Menu` set (cancel it for a
  button), and `ContainerCloseEvent` its closing. The client is shown named stand-in blocks above
  the player's head, put back once the window closes; a double chest's window waits a few ticks
  for the client to pair them (`actor/player/container_menu_test.go`, `test/debug/sim/menu_test.go`).
- **Personal time and weather (tested with bots, not in game):** as Paper's player time and
  weather, `Player.SetPersonalTime` gives a player a time of day of its own, standing still or
  running a set number of ticks from the world's, and `Player.SetPersonalWeather` weather of its
  own (clear, rain or thunder). Only what that player sees changes: the world's day, mobs,
  daylight sensors, fires and lightning go by the world's. The world's time syncs and weather
  changes pass the player by until `ResetPersonalTime` or `ResetPersonalWeather`;
  `PersonalTime`, `SeenTime` and `PersonalWeather` read them. A clock standing still is sent
  paused in SyncWorldClocks, which was not checked with a client (`test/debug/sim/personal_test.go`).
- **Dismount, tame, breed, trade and burn events (tested with bots and in package tests, not in
  game):** `OnDismount` hears a player about to get off what it rides, by sneaking or the leave
  button; refused, it stays seated and its client is told so. `OnTame` hears a player about to
  tame a mob once the roll took; refused, the try fails as a lost roll does. `OnBreed` hears two
  mobs about to have a baby, made but not yet in the world, with the player who fed them;
  refused, no baby comes. `OnTrade` hears a player about to trade with a villager or a wandering
  trader; refused, the trade is refused. `OnCombust` hears a player or a mob about to be set on
  fire (fire, lava, a campfire, Fire Aspect, lightning, a burning hit), for seconds a listener
  may change; a mob's own definition lighting it, as a zombie in the sun, is not asked.
  Shearing goes through `OnEntityInteract`. Not done: an event for a mob choosing its target, as
  mobs choose while thinking, where plugins may not run (`test/debug/sim/rideevents_test.go`,
  `actor/player/mob_animal_events_test.go`).
- **Inventory:** items are loaded from and saved in BDS's format. Pick block works as BDS does (not yet tested in game; a block's data on the item is not built). Every inventory change the client
  asks for is checked as BDS checks it (stack network IDs, counts, stack sizes, armour slots and
  offhand items as BDS lists them, creative-only destroy and creative items) before it happens.
  Stricter than BDS on purpose: what a client says it holds is only compared, never kept, so a
  dropped item is always cut from the server's own stack. A drop asking for more than the stack
  holds is refused (BDS clamps it), and a legacy transaction must be exactly one inventory slot
  plus one world drop.
- **Item drops and pick-up (not yet tested in game):** Q and dropping from the inventory screen
  throw items as BDS does. Items fall, float in water and lava, drift with the current, slow down on the block under them,
  join nearby stacks, vanish after 6000 ticks, and go to the offhand and inventory in BDS's order
  when touched, leaving what does not fit. Other players see the held item change. Plugins can decide
  who sees an item (others are sent nothing about it and cannot pick it up), show each player its own
  name or item, change the real stack, and set when it vanishes, per item or for the whole server.
- **Registry:** built at boot from BDS 1.26.60's data: 23,960 states of 1,480 blocks with their
  network hashes and BDS's runtime numbers (light, flammability, explosion resistance, friction,
  destroy time, and BDS's collision boxes for every state: data for the 888 blocks whose shape is
  fixed and BDS's own rules for the rest (stairs, slabs, walls, fences, trapdoors, cauldrons and
  about 40 more). Doors, shulker boxes, scaffolding, powder snow, end gateways and piston parts
  need the world or the colliding entity and are only marked so far), 2,080 items, 89 biomes with BDS's numeric IDs and 138 entity types with their
  definitions, plus the creative inventory and recipes, which can change while running. Joining
  players get the registry packets; untouched, each is byte for byte BDS's.
- **Plugins:** every event registration takes options after the priority; `player.IgnoreCancelled()`
  skips a listener when an earlier one cancelled the event. Listener modes (RFC 0005): by default a
  listener runs where the event happens, in that region, and may cancel or change it;
  `player.InDimension` and `player.InArea` scope it to places (events elsewhere never call it), and
  `player.Global()` runs it on the global owner instead, from a queue, with a copy of the event as the
  region's listeners left it, one event at a time in the order they happened across every kind of
  event, so its plugin needs no locks; the region never waits for it. Every built-in event says where
  it happens (`Where`, the `Located` interface). Plugins (and Helix's own) declare events of their own
  with `player.NewEvent`, listen with `player.Listen` in any mode and fire them with `Fire`; each
  server keeps its own listeners. Tested with walking bots (`test/debug/sim/listenmode_test.go`: region
  listeners in the regions, Global ones on the global owner's goroutine, never two at once, every move
  delivered). Chat is one of Helix's own plugins ("chat" in `/plugins`, turned off and on like any
  plugin; a server plugin named "chat" takes its place): a player's message goes to the global owner,
  where `chat.Chat` fires (`chat.OnChat`), and listeners may cancel it, change it, choose who gets it
  (`Recipients`) or give it a line of their own per recipient (`Format`: a rank, colours); the server,
  not the client, says who spoke. `chat.Send` sends a message from a player. Tested with bots
  (`test/debug/sim/chat_test.go`). `player.OnJoin` and `player.OnQuit` hear players
  join and leave, and change or hide the yellow joined / left messages, which the other players now get
  as in BDS 1.26.60 (when BDS sends the joined message relative to the PlayerList entry, and the one
  disconnect path where it skips the left message, are not compared yet). Plugins can add, replace and delete any registry entry in `Config.Setup`. World packets go
  through a handler table plugins can replace or wrap, per packet or per system (movement so far),
  on the player's region tick. Every set of item slots is an `Inventory` (a player's inventory, armour,
  offhand, UI slots and ender chest, chests, shulker boxes, hoppers, dispensers, droppers, crafters and
  carts) that shows its changes to whoever looks (`Player.Inventory`, `Chest.Inventory`, `SetItem`,
  `AddItem`, `RemoveItem`, `Clear`, `Viewers`). Every window (own inventory, containers, carts and screens
  such as crafting tables and anvils) fires `OnContainerOpen`, which can keep it shut per player, and
  `OnContainerClose`; `OnContainerItem` fires for each slot a player's request changes. What each player
  sees of any item can be changed per player, one slot or a whole window at a time, without changing the
  server's item (`OnInventoryView`, `Inventory.SetView`, `Refresh`, `RefreshSlots`, `RefreshFor`,
  `Player.RefreshItems`, `ItemStack.WithLore`); what the player was shown is resent after it moves items.
  `OnExplosionStart` can stop any explosion before it does anything or change it (`BreaksBlocks`,
  damage, knockback), and `OnTNTPrime` any TNT from lighting. Every explosion says what set it off
  (`Explosion.Kind`, the block it came from, the player behind it), `OnExplosionHit` can change or
  stop what each entity it reaches gets (only players hurt, say) and `ExplosionEvent.Keep` spares a
  block. Chests also have pairing and spilling events and their name and pair (`Host.ChestAt`,
  `Host.WithChest`, `Chest`). None of this is tested in game yet; what other players see a player hold
  or wear has no per-player view yet.
  Beds, straw beds and cushions are written from BDS 1.26.60's code (not tested in game yet). Beds have
  their block entity (the colour the client draws them with), BDS's placing rule (facing, both halves
  free and held, no end portal near) and break as one; sleeping checks distance, the night and room to
  get up, sets the bed as the respawn point, and once enough players (`playerssleepingpercentage`) have
  slept 100 ticks the night is skipped. Outside the overworld a bed explodes and a straw bed falls apart
  (`respawnblocksexplode`). A straw bed never sets the spawn and is used up when its sleeper gets up.
  Cushions go on any top face at the exact height clicked, turned to the nearest quarter, never on or
  into another cushion; one hit breaks them; a seated player stays seated through leaving and a restart
  (`Host.SpawnCushion`, `Cushion`, `Player.Sleeping`, `Player.StopSleeping`). Not built: monsters
  keeping a player awake (there are none yet), weather clearing on the night skip, beds bouncing.
  Experience has `OnExperience`, `Player.AddExperience`, `SetLevel` and `Host.SpawnExperience`. Block breaks say what is left behind and
  how much the tool wears, and `OnBlockDrops` and `Setup.SetBlockDrops` decide what comes out, where
  and how fast (not yet tested in game).

- **Breaking and placing (first pass, not yet tested in game):** block breaking the way BDS
  1.26.60 does it with server-authoritative breaking: cracks and BDS's hit, break and place sounds for everyone near, the reach,
  the break speed from the tool, Efficiency, Aqua Affinity, Haste, Conduit Power, Mining Fatigue,
  being in the air or under water, BDS's short pause after each broken block, and BDS's resend when the client got it wrong. Placing puts the
  held block item's block where the player clicked (replacing grass, water and the other blocks BDS
  lets you build over), with the place sound, and uses up one item. Tools wear as in BDS
  (Unbreaking included) and break when worn out; effects run out.
  Every step, every enchantment and effect, and the player's own break speed and reach can be
  changed by plugins; `OnBlockBreak` and `OnBlockPlace` events can cancel or change them.
- **Player physics data and the inventory window (not yet tested in game):** the player gets its
  own synched actor data on joining, entry for entry as BDS 1.26.60 sends it (gravity and
  collision flags, the 0.6 by 1.8 box, air supply), so the client's own physics run; before
  this the player floated. Opening the inventory (Interact) and closing a container answer as
  BDS does.

- **Using items, hitting, health and hunger (built from BDS 1.26.60, not yet tested in game):** foods are eaten
  by holding the use button, with hunger, saturation, leftovers such as bowls and effects. Players hit each other with BDS's
  checks and damage: the held item, Sharpness, Strength, Weakness, critical hits, knockback, the Knockback enchantment and
  sprinting. Armour, toughness and armour enchantments reduce damage, a hit gives 10 ticks where only harder hits count, and
  absorption goes first. A full player regains health and an empty one starves, by difficulty. Empty buckets take
  liquids, and a block that can hold water keeps the source it is placed in. Not done yet: potions, milk, bows,
  tridents, mace, most item cooldowns, interacting with entities, mobs.
- **Elytra and fireworks (built 2026-11-08, checked in game by the lead the same day; what other players see not checked yet):** gliding follows BDS 1.26.60: a start from the
  client is refused (and sent back) on the ground, riding, in water, after rising 0.15 or more, or without an elytra
  that still flies (damage below max - 1); gliding stops when that changes. The elytra takes 1 damage every 20 gliding
  ticks (Unbreaking counts). Hitting a wall hurts (speed lost x 10 - 3, fly-into-wall) with the fall sounds; BDS
  measures the speed in its own glide simulation, Helix from the client's movements. The glide physics run on the
  client. Rockets (`FireworkRocket`, `Host.LaunchFirework`): used while gliding they ride with the player and send the
  glide boost (`MovementEffect`) for their lifetime; used on a block they fly up from the click; dispensers shoot
  them out of their face. Lifetime 10 x (Flight + 1) + rand(6) + rand(7); the explosion shows the particles to all
  who see it (also on a gliding player) and, with stars, hurts 5 + 2 per star: the rider in full, players within 5
  blocks it sees by distance. Hooks: `Systems.StartGlide`, `GlideTick`, `GlideCrash`, `Firework`; events `OnGlide`,
  `OnFirework`. **Not built (known gaps):** rockets shot from crossbows (BDS's `fireworksRocketServerProjectileHit`);
  sculk vibrations (BDS sends
  game events when a rocket launches and explodes and every 10 ticks of gliding, which sculk sensors, and through them
  redstone, would pick up; Helix has no sculk sensors or game events yet); flying rockets are not saved with the chunk
  (BDS saves them); BDS's telemetry for star rockets with trail and twinkle (the achievement is given); a player-ability
  check on launching from a block whose meaning was not found; `/give` with firework data is not checked.
- **Damage pipeline (built 2026-11-08, not yet tested in game):** every hurt of a player (melee, arrows, falls,
  fire, the void, explosions, starving, Thorns) is a `Hit`: a base and lists of parts (bonuses: melee enchantments,
  Strength and Weakness, critical hit, damage scale; reductions: damage scale, helmet, armour, toughness, Breach,
  protection enchantments, Resistance, hurt time, absorption; after: knockback, Thorns, armour and weapon wear,
  exhaustion). One `OnHit` event lets a plugin turn any part off, scale it or add its own, then the engine works
  the damage out in BDS 1.26.60's order and caps. `Player.EditEnchantment` gives one player its own copy of an
  enchantment (say weaker Sharpness). `OnPlayerAttack` and `OnPlayerHurt` are gone; `OnHit` replaces both. A plain
  hurt (`Systems.Hurt`) still takes a damage and source. Damage sensors, mobs and the mace are not built.
- **Shields, totems and putting armour on by using it (built from BDS 1.26.60, not yet tested in game):** sneaking raises a shield in the
  offhand or hand, and after 5 ticks it stops hits from in front, wears down, shakes and pushes the attacker back; an axe puts it on
  cooldown for 5 seconds. A totem in either hand saves a player from a killing hit, except from the void: 1 health, its effects and
  its animation. Regeneration and Absorption now work, for golden apples too. Using a piece of armour swaps it with what is worn,
  unless the worn piece has the Curse of Binding. Plugins can change the numbers, replace each step and listen to each.
- **Changing health, hunger and combat numbers (not yet tested in game):** a plugin can change how fast hunger drains, how
  health recovers and starving hurts, the most health and hunger, food's worth, armour and protection added or taken away,
  fall damage, hit damage and every part of knockback. A value can be set for one player or the whole server, and clearing it
  goes back to the default. Values for one player are not saved.
- **Joining and game modes (not yet tested in game):** the spawn position, difficulty, commands flag and game rules are
  sent in BDS's order, and a game mode change sends what BDS sends.
- **Movement state, falling and hunger (first pass, not yet tested in game):** sneaking,
  sprinting, swimming, gliding and crawling are taken from the client's start and stop input and
  shown to other players. Fall distance follows BDS (cleared in water, on ladders and vines, while
  gliding or slow falling, and when not moving down), and landing deals BDS's fall damage
  (distance minus 3, minus the Jump Boost level) with the fall sounds. Sprinting, swimming, jumps,
  sprint jumps, breaking blocks and taking damage cost BDS's exhaustion from the player
  definition, which burns saturation and then hunger (not on peaceful, not in creative). Health
  goes down and the player is shown hurt. Each step is a system plugins can replace.
- **Placement states (not yet tested in game):** placed blocks face, turn and split into halves
  as BDS 1.26.60 places them: its placement traits (furnaces, chests, doors, observers, slabs,
  amethyst...) and its own rules for stairs, logs, trapdoors, pistons, dispensers, barrels, glazed
  terracotta, skulls, buttons, levers, torches, ladders, lanterns, bells, grindstones, hoppers, end
  rods, cocoa, tripwire hooks, vines and leaves. Whether a wall holds a torch, ladder or lantern is
  judged from collision boxes (BDS asks each block).
- **Water and lava (not yet tested in game):** liquids flow as BDS 1.26.60's: they spread one
  depth per block (lava two, every 30 ticks; water every 5) towards the nearest way down, fall,
  dry up when their source goes, make infinite water between two sources, and lava turns to
  obsidian, cobblestone, stone or basalt where it meets water or blue ice, with the fizz sound.
  Liquids flow into waterloggable blocks' second layer and replace plants, torches and the like
  (no drops yet). Breaking or placing a block wakes the liquids beside it. Buckets pour water
  and lava (water into waterloggable blocks) and become empty buckets outside creative.
- **Fire (not yet tested in game):** written from BDS 1.26.60's FireBlock, SoulFireBlock, lava's
  random tick and FlintAndSteelItem (package `block/fire`, `fire.Ticker`, `Server.Fire`, `SetRules`). Fire
  ages, ticks every 30 to 39 ticks, burns the six blocks around it by their burn odds (turning them to
  fire or air, lighting campfires, priming TNT), and lights empty blocks from one below to four above
  by the flame odds around them, more on harder difficulties and half as much in humid biomes. It
  burns forever on netherrack, magma and bedrock with `infiniburn_bit`, goes out without a block to
  stand on or burn, and turns to soul fire on soul sand and soul soil; soul fire stays only there.
  `dofiretick` off stops all of it. Lava's random tick, and every lava tick (so soon after lava is
  placed or flows), tries ten blocks around it and sets fire next to the first lava-flammable one (BDS's own flag per block, now in helix-data's `block_properties.json`
  as `lava_flammable`; it is not the flame odds). Flint and steel sets fire on the clicked face and
  wears; a fire charge does the same with the ghast's shot as its sound, lights TNT, campfires,
  candles and candle cakes, and is used up only when it lit something; starting to break a block puts out fire on the clicked face. Not done: rain putting fire out
  (no weather yet), mobs burning (there are no mobs yet), bees in a
  burning hive.
- **Burning (not yet tested in game):** from BDS 1.26.60 (`actor/player/combat_burning.go`). Fire and lava hurt a
  player inside them each tick (1, soul fire 2, as `death.attack.inFire`) and set it on fire for 8
  seconds, 15% less per level of Fire Protection worn; lava also deals 4 a tick (the player's
  `minecraft:hurt_on_condition`, `death.attack.lava`). The hurt cooldown lets only the larger hit
  through. On fire, the player takes 1 every 20 ticks (`death.attack.onFire`) until the time runs
  out; water puts it out unless the player is still in lava, with the fizz sound and smoke (for
  burning items too). Fire Resistance stops the damage.
  Creative and spectator players are not set on fire (assumed, not read). `Player.SetOnFire`,
  `Extinguish`, `OnFire`. Dropped items have 5 health and take the same fire damage, so they burn
  away in five ticks, fizzing each tick in lava or fire; netherite items and ancient debris (BDS's fire-resistant flag, helix-data's
  the item_flags table of `items.json`) do not burn. Not done: rain putting fire out, the contents of a burnt
  bundle or shulker box spilling.
- **Creative inventory:** items can be taken from the creative menu (the client's results
  message after a creative take is accepted).

- **Portals and dimensions (built 2026-11-08 from BDS 1.26.60's code, not tested in game):** the
  Nether and the End are open and players move between them (`actor/player/portal.go`, the `game/portal`
  package, `game/endfight`). Portals take no one until their client said it finished joining (SetLocalPlayerAsInitialised), so a player who rejoins standing in a portal is not moved mid-join. Between portals that face different ways the traveller turns a quarter, right into the Nether and left out of it, and keeps its motion; mobs only go when there is a portal to come out of and build none; dropped items, experience orbs, primed TNT and empty boats and minecarts go through nether and end portals the same way (`actor/player/portal_trip.go`), all as measured on BDS 1.26.70. A portal built for an arrival sets all its blocks in each of BDS's four passes before updating any neighbours, as BDS does with flag 2; updating them block by block let the half-built portal break itself, which also dropped its record so a second traveller got a new portal elsewhere (fixed 2026-11-08, not yet rechecked in game). Checked in game 2026-11-08: lighting a nether portal and travelling overworld to Nether and back work (End portals, ender pearls and a second player watching not yet checked). A teleport MovePlayer always carries its teleport data (cause; the client disconnects with BadPacket, codeword "Block", without it, as its MovePlayer check requires for mode teleport): portal arrivals send cause 0 as BDS's transfer does, ender pearls cause Projectile with source 0 (BDS sends the pearl's actor type, not looked up yet). A dimension change first closes the old dimension's viewer so nothing more from there reaches the client (the likely cause, not yet confirmed in game, of clients disconnecting with "Block" after a portal trip), then sends what BDS's PlayerDimensionTransferer sends: ChangeDimension, then the new chunks, and the dimension change done action only once the player is placed (no PlayStatus PlayerSpawn, which BDS sends only on the first spawn, and no StopSound, which its transfer steps do not send). Nether portals: fire inside an empty obsidian frame (flint and steel, or fire placed or spreading
  there in the overworld or the Nether, as BDS's fire onPlace) (2 to 21 wide, 3 to
  21 tall, corners not needed) fills it with portal blocks (all set before any neighbour update, as BDS does, so the portal does not break itself while filling); a frame that breaks or loses a portal block
  breaks the portal. A survival or adventure player goes through after standing 80 ticks in it, a
  creative one at once, with BDS's cooldowns (10 ticks, 300 after a trip) and the time falling by 4 a
  tick outside. x and z are divided or multiplied by 8 (y kept, within 32 million); the arrival takes
  the nearest recorded portal within 128 blocks, else builds one the way BDS does (the nearest spot within
  16 blocks with room for it, else in the open at y 70 or more on an obsidian platform with BDS's
  netherrack ledge). Portals are recorded in the world's `portals` key (field names BDS's; not compared
  byte for byte with a BDS world). End portals: an eye of ender goes into a frame (sound, used up outside
  creative); a ring of twelve frames with eyes, each facing the middle, opens the 3 by 3 end portal, and any frame of
  a finished ring that goes (broken, or replaced by a command) takes all its end portal blocks with it, as on BDS
  1.26.70 (a frame only turned or without its eye leaves them). Into the End you land on
  BDS's 5 by 5 obsidian platform at 100, 50, 0; the first arrival builds the exit portal (podium) closed,
  as BDS's dragon fight does, and keeps where it is in the End's level key. After the dragon was killed, an exit portal whose
  end portal blocks are all gone is built again within 5 seconds while a player is within 200 blocks of the island's centre, as BDS. Out of the End you go to
  your bed or the world spawn. Dying in the Nether or the End respawns you in the overworld. The
  player's dimension is saved. End gateways (`actor/player/end_gateway.go`, from BDS 1.26.70's code): the block entity keeps Age and ExitPortal, ages in every dimension and sends itself again only when the spawning beam (age under 200) or the cooldown flips; in the End, once its cooldown is over, every player, mob, dropped item or projectile in its block (not thrown ender pearls, riders or those carrying riders) goes to the middle of the exit block, one above it, then it cools down 20 ticks with block event 1; mobs drop their lead. A gateway loaded with no exit (0, 0, 0) finds and builds its outer partner (`actor/player/end_gateway_exit.go`): 1024 blocks out on its heading, walked in over the generator's land and out over the void 16 blocks a step, the nearest end stone fit to stand on (a small island at height 75 when there is none), the partner 10 above the tallest block near it in its bedrock frame, and both exits set; the chunks load off the region ticks. As in BDS a gateway still without an exit sends those in it to 0, 0, 0, and one made with /setblock looks for a partner only once its chunk was saved and loaded again. The ring a dragon's death opens is ready for the dragon as `Server.SpawnEndGateway` (`end.go`): the next of the 20 places around the exit portal from the saved `Gateways` list, shuffled from the level seed as BDS, gets a gateway linked with an outer one. A mob, item or projectile whose exit chunk is not loaded has it loaded and goes as soon as it is. A gateway loaded with an exit has it checked as BDS does (`VerifyEndGateway`): one not on firm ground moves to the nearest end stone (an island is built if there is none), its partner's exit is checked the same way, and an old world's near-origin exit (no `EndGatewayBadPosChecked` tag) is first moved out on the gateway's heading. **Not built:** the credits on leaving the End, respawning the dragon with four end crystals, fire charges lighting portals, mobs, items and other entities going through portals, the yaw turn when the portal's axis
  differs, zombified piglins from portals, and the level-setting check BDS makes before lighting.

### What is left

- **World generation:** BDS's spawn search, filling structure chests from their loot tables when
  first opened (the engine's job, not worldgen's), text seeds, and the mobs structures spawn.
- **Block behaviour:** water and lava are the only blocks with behaviour so far. Lava does not set
  fire, blocks liquids replace drop nothing, and placing a waterloggable block into water does not keep the water.
  Walls, fences, panes, redstone wire, snow layers, scaffolding, petals, glow lichen
  and dripstone are placed in their item's state (their state needs the neighbours), the second
  door half is not placed, and clicking blocks that open or toggle (chests, doors, levers) is not
  done. Buckets do not pick liquids up.
- **Movement:** the client's position is taken as it is. BDS's server-side simulation and
  corrections will come with the optional anti-cheat module. Other containers (chests and the
  like, other than chests) do not open.
- **Block use (first pass, not yet tested in game):** clicking a block follows BDS's order: the
  `OnBlockUse` event, the block's use, then the held item, and a held click stays with whichever the
  first click did. Doors, trapdoors, fence gates, levers and buttons work (new `block/blockuse` package). A door, trapdoor or gate opened by hand no longer shuts itself straight away: redstone took its new open state as power and then shut it when it found none (fixed 2026-11-05, not yet re-tested in game).
  Doors place both halves with BDS's hinge rule and fall apart without their other half or support.
  Buttons pop out after 20 or 30 ticks. No redstone output yet. Other blocks with a use (furnaces,
  beds...) do not react yet, so a block in hand is placed against them.
- **Fences, panes and bars (not yet tested in game):** since 1.26 their arms are in the block's own
  state, so the server works them out on placing and when a neighbour changes (new `block/connect` package,
  from BDS's per-state rules in helix-data's `blocks.json` (connections)). Walls join walls, panes,
  bars, gates along them and solid sides, with tall arms under a block that covers them and a post
  unless they run straight, set one tick after a neighbour changes (`wall.go`).
  Stairs work the same way for their corner (`minecraft:corner`, a state since 1.26.50), from BDS
  1.26.60's rule (`block/connect/stairs.go`): a stair facing across in front makes an outer corner, one
  behind makes an inner corner, on the same half only, unless the block on the other side is the very
  same stair. Not tested in game.
- **Block entities and chests (first pass, not yet tested in game):** block entities now live with
  their chunk while it is loaded (`world.BlockEntity`): made when their block is set, removed when it
  changes type, ticked, saved in BDS's format and sent to clients in the chunk and when they change.
  Ones the engine does not run yet keep their saved data untouched. Chests, trapped chests and copper
  chests follow BDS 1.26.60: they pair with the chest beside them facing the same way, open unless the
  block above stops the lid (BDS's list, then collision boxes), share one window between everyone
  using them, move items with BDS's checks, re-pair after a load, and throw their items when broken.
  Ender chests open the same way but never pair, and show each player their own items, which are saved
  on the player in BDS's `EnderChestInventory` and stay through death.
  Not done yet: loot tables, cats on chests, redstone from
  trapped chests, barrels.
- **Death and respawn (first pass, not yet tested in game):** at 0 health the player dies as BDS
  1.26.60's order has it: without `keepinventory`, vanishing items go and armour, offhand, cursor and
  inventory are thrown at random (items kept on death stay), others see the death, the death screen
  and the death message show, and the respawn button runs BDS's Respawn packets and brings the player
  back with full health and hunger. Not done yet: experience drops, beds and respawn anchors, BDS's
  search for a safe spot within `spawnradius` (Helix uses the world spawn itself) and waiting for the
  chunks there. Which attributes reset is a first reading.
- **Health:** Armour, Feather Falling, Protection, Resistance, absorption, the
  invulnerability ticks after a hit, natural regeneration and starving are not done. Blocks
  that change a fall (slime, hay, beds) are not ported; "in water" is the feet or eye block
  holding water, not BDS's exact liquid-height check. Elytra durability is not done.
- **Breaking leftovers:** only the placing
  player blocks a placement (BDS checks every entity against the placed block's collision boxes).
  Spears and other data-driven items do not wear yet. Stacking petals and leaf litter, and BDS's
  own snow layer rule, are not done.
- **Block drops (first pass, not yet tested in game):** survival players breaking a block with the
  right tool get BDS 1.26.60's drops for all 1,480 blocks (new `game/loot` package, from helix-data's
  `blocks.json` (block_drops) and its block loot tables). Plugins can change all of it (see Plugins above).
  Blocks give BDS's experience orbs, which follow the nearest player and raise its level (how
  far they spread at first and what BDS sends about them are not compared yet). Not done yet: items built from a block entity (the plain item drops), chests filling
  from `LootTable`, enchantment loot functions, drops from anything but a player breaking the block. The
  speed items leave a broken block at was not read from BDS.
- **Enchanting (first pass; the lead reports it working in game, anvil wear and the edge cases not separately confirmed):** all 42 of BDS 1.26.60's enchantments are registered on the same
  `Enchantment` struct plugins use, from helix-data's enchantments table of `items.json`: max level, weight, slots, group, costs,
  compatibility and every hook can be changed or removed in `Setup`, or while running with `Host.EditEnchantment`, `SetEnchantment`
  and `RemoveEnchantment`; a removed one does nothing on items, Silk Touch and curses included. `Systems.EnchantRequire` sets what a table's option
  asks for (level, levels taken, lapis), `SetEnchantMaterial` the item in place of lapis, `Systems.Bookshelves` the shelf count, and the anvil's and grindstone's numbers are Tunes. Anvils wear as BDS's do, and a name over 30 characters is refused (`TuneAnvilNameLength`, the limit of the game's own text box; BDS has none).
  Items have `Enchants`, `WithEnchant`, `WithoutEnchant`, `RepairCost`; players `EnchantSeed` and `SetEnchantOptions`. **Enchanting tables** (BDS's seed and draw, bookshelves, lapis and levels, `OnEnchantOptions`,
  `OnEnchant`), **anvils** (materials, merging, books, names, the price of earlier work, `OnAnvil`) and **grindstones**
  (curses kept, experience back, `OnGrindstone`) work, each with a `Systems` hook. **Effects built:** Thorns, Breach, Density, Impaling in water and
  Mending, with Sharpness, Efficiency, Unbreaking, Aqua Affinity, Silk Touch, Fortune and the armour kinds from before. Not done yet:
  anvils on maps, Fire Aspect (needs burning), Impaling in rain, Smite and Bane (no mobs),
  bows, crossbows, tridents, fishing, Depth Strider, Respiration, Soul Speed, Swift Sneak, Frost Walker and Fire Protection's burn
  time, and enchant loot functions. Run with `-testcmds`, `/enchanttest` gives levels and changes a maximum.
- **Crafting** is a first pass from BDS 1.26.60: the inventory's small grid and the crafting table's large
  one, by hand and from the recipe book, with `OnCraft` to change the results or refuse. Recipes come from the
  `CraftingData` packet, so plugins change them through `Registry.Crafting`. A player's unlocked recipes are
  `actor/player/item_recipeunlock.go`; `doLimitedCrafting` refuses locked ones. All of BDS's 14 special recipes work by hand and in a crafter (`container_craftspecial.go`). Not done yet: other screens (furnace, stonecutter...). **Smithing tables** work for every BDS recipe, upgrades and armour trims, with a
  plugin API: `Registry.EditSmithing` and `Setup.EditSmithing` clear, remove or change recipes (`Clear`, `Remove`,
  `RemoveFor`, `Set`), and `OnSmith` changes or refuses one use; `Setup.EditTrims` and `Registry.Trims` change the
  trim patterns and materials. **All recipes** have the same API: `Registry.EditRecipes` and
  `Setup.EditRecipes` list, clear (`Clear`, `ClearBlock`, `ClearSpecial`, `ClearBrewing`), remove (`Remove`,
  `RemoveFor`) or change and add (`Set`) shaped and shapeless recipes of any block, at boot or while running. Screens
  not built yet list their recipes but cannot use them. Torches, lanterns and ladders place and fall off by BDS's rules (`block/attach` package, helix-data `blocks.json` (support)): which way they face, what may hold them, and they drop when their holder goes. A grid only makes recipes tagged for the crafting table, whatever recipe the client names. `Player.EditRecipes` takes recipes away from one player (`Remove`, `RemoveFor`, `ClearBlock`, `Clear`, `Reset`): that player gets a filtered list and the server refuses the rest. Those rules are not saved. Items left in a grid stay there when the window closes:
  no return was found in BDS, so the client is taken to move them, which is not confirmed. **Item entities** are a first pass: they are saved with their chunk
  (not yet compared with a world BDS saved), do not burn in lava or fire, and their
  spawn data is not yet compared with BDS. Item stack requests inside PlayerAuthInput are ignored.
  Every broken container (chests, barrels, hoppers, dispensers, droppers, crafters, furnaces, carts)
  drops each slot as one whole item through one helper (`Host.spillSlots`), not tested in game. BDS's
  code throws chest, barrel and hopper slots in piles of 10 to 30, but in game BDS ends with one
  stack, so Helix drops them whole by the lead's choice. Items lying within BDS's merge box (0.5
  past their own, every 25 ticks) join up to the item's max stack; a plugin's item view does not
  stop a merge.
- **Rails and minecarts (written from BDS 1.26.60's code, not tested in game):** rail, powered, detector and activator rails: shapes and slopes from the rails around (`block/circuit/rails.go`), falling without a floor (also a rail a piston sets down over a gap, as BDS checks a rail when it is set down), power along powered and activator rails for nine rails, comparators reading a chest cart on a detector rail. Minecart, chest, hopper and TNT minecarts (`actor/player/vehicle_minecart.go`): BDS's rail movement, slopes, powered rail boost, brake and start against a block, slowdown by rider or by how full, riding with walking forward, players pushing carts and carts pushing carts, placing, dispensing, breaking with drops, saving with the chunk. Hoppers take from and give to carts in the block's space, so a moving cart counts and a cart on a block above the hopper does not. Hopper carts take from containers and items above, stopped by a powered activator rail; TNT carts light on one. Not done: command block carts, water speed, the entitydrops game rule. The powered rail boost was checked again against 1.26.60 and matches: 0.06 along the way it moves above speed 0.01, otherwise 0.02 away from a block. Read from BDS but unsure: nothing found that carries rail power up a slope, so power stops at a slope unless the lead sees otherwise; the hopper cart's 4 tick timer; what stops a cart being placed (only other carts here).
- **Projectiles (written from BDS 1.26.60's code, not tested in game):** snowballs, eggs and ender pearls thrown, bows with arrows, and dispensers shooting snowballs, eggs and arrows (`actor/player/projectile.go`). One `Projectile` with a `ProjectileSpec` read from each entity's definition, flying as BDS's ProjectileSystem does: blocks and players along the path, nearest first, slowing and gravity. Bows: draw time, full draw critical, Power, Punch, Infinity, wear, offhand arrows first. Arrows stick, shake, fall when the block goes, last a minute, can be picked up (creative only for Infinity or creative shots), and save with the chunk. Pearls teleport and cost 5 fall damage. Like any actor on BDS, they are pushed by flowing water and lava (before the move), bubble columns and explosions, and slowed by honey; cobwebs and powder snow do not slow them. They reach the client as BDS sends them: AddActor with the velocity (invisible until the end of the second tick), then only MoveActorDelta with the changed fields under BDS's limits and per player by distance (Ticks 0 near by), on the ground once stuck, and ActorEvent 39 for the shake. Clients fly them themselves; BDS sends a projectile no SetActorMotion or MotionPredictionHints. Beyond BDS, by the project lead's choice: they keep flying past the loaded chunks, holding the chunks ahead of them and staying shown to those who see them (`ProjectileSpec.StayInLoaded` turns this off); they are removed 64 blocks below the world (assumed). Target blocks take their hits. Not done: crossbows, tridents, potions, tipped arrow effects, Flame (Helix has no burning), hit particles, egg chicks and endermites (no mobs), hitting anything but players and blocks, lighting TNT. Thrown items, bows, crossbows and tridents start at the player's eyes in its pose (`Player.EyeHeight`, as BDS 1.26.70: 1.62 standing, 1.27 sneaking, 0.2 swimming, crawling or gliding, 0.4 asleep), so an ender pearl thrown sneaking from a honey block's edge is caught by the honey. Assumed, not read from BDS: bows, crossbows and tridents use the same eyes as a throw, a stuck arrow waits out its shake before pick up, the knockback is a melee hit's first push along the flight, and what a dispenser uses for an arrow's numbers.
- **World time (written from BDS's code, not tested in game):** the overworld clock (`game/daytime` package, `Server.Clock`) runs by the `dodaylightcycle` game rule unless `/time pause` stopped it (kept over a restart), is read from and saved in level.dat's Time and the WorldClocks key, and clients get it in SyncWorldClocks at join and every 256 ticks. With `-testcmds`, `/time set`, `add` and `query` change it, as BDS's command moves it (a named time goes to its next occurrence), and `Server.SetTime` does so for plugins. Not done: the real `/time` command, sleeping skipping the night, weather.
- **Light (written from BDS 1.26.60's code, not tested in game):** `world/light.go` keeps sky and block light for every block, a nibble each per sub chunk (one value while a sub chunk is all the same), as BDS's SubChunkRelighter does. Each block's light and dampening come from helix-data (BDS's own numbers); a cell counts the larger of its two layers, and light entering a cell loses its dampening, at least 1. Sky light is 15 down to BDS's height map, the cell above the highest block that dampens light or is a half slab (read from 1.26.60's height map code and its slab block, which gives the half slab flag to single slabs only); below that it only spreads, so it falls off even straight down under leaves or water. Light is not saved, as in BDS: the loading worker lights a new chunk on its own, the region lets light across its sides when it joins, and a block change relights what it touches at the end of the tick (or at once when light is read). Chunks not loaded let no light through. Clicking a light block with a light block never places one; in creative it moves the block to the next level, 15 going round to 0 (BDS 1.26.60's light block click). With `-testcmds`, `/lighttest` shows the server's sky and block light where you stand. API: `Region.Light`, `SkyLight`, `BlockLight`, `Brightness` (with the night's darkening from `daytime.SkyDarken`); `world.Config.Light` (`LightRules`) replaces the rules and `Config.Sky` turns sky light on or off. Assumed, not read from BDS: only the overworld has sky light (the Nether and the End have none); BDS has a second height map that lets water through, used only when a dimension option is on, which Helix does not use. Not done: light is not sent to players (the client works out its own), mobs and ice melting do not read it yet, and a chunk unloading does not take back light it let into its neighbours, as in BDS.
- **Being killed:** level.dat is written every 30 seconds while running (how often BDS does was not read), so a killed server loses little of the world tick and the time. A chunk saved with a tick clock ahead of the world tick moves its queue back to it, so its ticks do not wait out what was lost (beyond BDS).
- **Redstone settings:** every number redstone runs by can be changed through `Config.Redstone` (`circuit.Config`), at boot or while running with `Server.SetRedstone`; `circuit.DefaultConfig` is BDS's. Hoppers: `MoveCooldown`, `PickupCooldown`, `FirstItemCooldown`, `ItemsPerMove`, `ChainDepth` and the pick up box. Also circuit interval, signal reach, torch burn out, rail reach, load radius, hopper carts, dispensers, lamps, observers, plates, target blocks, pistons, tripwire, detector rails, bells, crafters and TNT. Hoppers now wait 4 ticks after a move, read from BDS's hopper constructor (sets the field its move copies into the cooldown); Helix had assumed 8. Static read only, not timed on a running BDS. Moving items and picking up share one cooldown in BDS; they are two settings here with the same default. Block shapes, the 0 to 15 signal strength the block state holds and repeater delays of 1 to 4 are not settings.
- **Chest and hopper minecart windows (written from BDS 1.26.60's code, not tested in game):** clicking the cart opens it as BDS does: a chest cart opens a plain container window and a hopper cart a hopper window, naming the block the cart is in and the cart. Helix had sent the cart window types. Refused without the open containers ability, for a dead player, with a window open, and past 12 blocks measured to the middle of the cart's block. Every take is checked against the server's slots, including two players on one stack, a slot past the hopper cart's five, a cart that broke, and a cart that left the player's region or unloaded, whose items in memory may already be saved. Helix also opens a cart from an Interact aimed at it, which BDS does not (it opens the player's own inventory unless riding something with slots); kept because the client was seen asking this way.
- **Doors and other shapes that need the world (written from BDS 1.26.60's code, not tested in game):** every moving entity, explosion ray, arrow and dismount now collides with a door's panel, worked out from both its halves (`actor/player/combat_cramming.go`). Scaffolding holds only what is wholly above it, a shulker box is a whole block. Not done: an open shulker's lid box, powder snow (its box depends on the entity's fall distance), piston arms, moving blocks and the end gateway have no box for these yet.
- **Shulker boxes (written from BDS 1.26.60's code, not tested in game):** they open like chests, on the same `Chest` API and events. Each opens towards the side it was placed on and needs the lower half of that block free; it never pairs, and its lid moves at half a chest's speed with its own sounds. No shulker box can go in one, by a player or a hopper. Breaking one keeps the items and name in the dropped box and placing that box brings them back; in creative, only a box with items in it drops. Not done: the lid pushing entities and its taller collision box, dispensers placing boxes, recipes keeping the items when dyeing, washing in a cauldron. Assumed, not traced: nothing spills when a box goes some other way than a break. Not identified: a value in BDS's box that is 1 where a chest's is 64 (77), not used.
- **Jukebox songs (written from BDS 1.26.60's code, not tested in game):** the song is sent as a sound with a handle to each player in reach (view radius in blocks plus 46, along the ground), with `RecordStarted` when it starts; one who comes later gets it from where it has got to, one who leaves reach and everyone at the end or eject get it stopped. As in BDS a jukebox loaded from disk keeps its disc but does not play. Not done: the note particle's colour, and a sound event BDS sends each second (id 441, not identified).
- **Pushed out of blocks (written from BDS 1.26.60's code, not tested in game):** items and experience orbs inside a block's collision box are pushed out (`actor/player/item_actor_move.go`, helix-data `blocks.json` (block_push)): the nearest open side, 0.25 blocks a tick, 0.1 for stairs. With every side closed and a plain block they rise through the blocks with collision off until out. BDS runs this for those two only, so other entities do not get it.
- **Weather (written from BDS 1.26.60's code, not tested in game, package `game/weather`):** the overworld's rain and thunder, as BDS's Weather. Each level moves 0.01 a tick towards its target. With `doweathercycle`, two timers count down (both only while both are 2 or more): when the rain timer runs out rain flips, lasting 12000 to 23999 ticks, and clear spells 12000 to 179999; when the thunder timer runs out thunder flips, lasting 3600 to 15599 ticks, clear 12000 to 179999. Rain changing is told to everyone (level event 3001 or 3003, its data BDS's new rain time times 65535); thunder changing on its own is told to no one, as in BDS, and players see it when they next join (BDS sends a joining player thunder at its level if there is any, else rain at its level). `/weather clear|rain|thunder [duration]` (ticks, 1 to 1000000, else 6000 to 17980) sets both timers and the targets and tells everyone 3001/3003 and 3002/3004 with the levels, `/weather query` answers from the saved levels, `/toggledownfall` starts rain (12000 to 23999 ticks) or stops rain and thunder. Sleeping through the night stops rain and thunder at once and draws new timers (BDS registers this at level start; that it runs on the night skip was not traced further). The four values are kept in level.dat's rainLevel, rainTime, lightningLevel and lightningTime; a new world starts clear with both timers drawn as BDS's are (the world library's defaults said full rain and thunder, fixed there). Rain and thunder each dim the sky by up to 5/16 of the daylight (`daytime.SkyDarken`), which crops, daylight sensors and beds read, so players can sleep in a thunderstorm. Every ticking overworld chunk, before its random ticks: when rain times thunder is above 0.9, one tick in 100000 lightning strikes a random player out in the open in the chunk, else the top of a random column, unless the biome has no downfall or is colder than 0.2. Then `randomtickspeed` tries: a random column's top water (source, 0.15 or colder, block light under 10, not walled in by water) freezes one try in 16, and where rain times the biome's downfall is above 0, one try in 256 - 512 x that (at least 16) a snow layer settles (0.15 or colder, block light under 12, on air or a snowlogging plant, which moves to the second layer under a covered snow layer, or one more layer on a snow layer, up to the biome's snow_accumulation maximum), or in the column north or south with less snow, with `doweathercycle` only. What rain falls through, what stops it and what snow settles on is each block's precipitation behaviour, read from the running BDS (helix-data `blocks.json` (precipitation)). Temperatures are worldgen's BDS temperature (frozen ocean patches, cooling above sea level + 17); other world types use each biome's own with the cooling. It rains at a block when the biome has rain, the rain level is above 0.2, nothing above stops sunlight or rain, and it is warmer than 0.15. Rain wets farmland (on the block above), puts out fire on or beside the block, stops fire spreading into a block it rains on, and makes a burning block vanish instead of catching; it puts out burning players (rain at the block over their head). A lightning bolt lives 2 ticks, flashes 1 to 3 more times 3 to 14 ticks apart, plays thunder and the impact sound, sets fire at its block and four random blocks around it (normal difficulty or harder, `dofiretick`, air where fire may stay) and again on each flash, and hits each player within 3 blocks (6 more up) once: 5 lightning damage and 8 seconds of fire unless it does not burn. `/fog <victim> push <fogId> [userProvidedId]`, `pop` and `remove` keep each player's fog stack (at most 16, saved as fogCommandStack) and send it (PlayerFog), also at join. API: `Server.Weather`, `Host.Weather`, `weather.Weather` (`Set`, `Stop`, `Toggle`, `Query`, `Rain`, `Thunder`, `SetCycle`, `SetGuard`), `weather.Ticker` (`RainingAt`, `SnowingAt`, `Precipitating`, `ShouldFreeze`, `PlaceSnow`, `RainTop`, `Temperature`), `world.Config.Weather` to replace it, `Host.Strike`, `Host.StrikeFor`, `Player.PushFog`, `PopFog`, `RemoveFogs`. For testing (`-testcmds`): `/lightning` strikes you, `/lightning odds <n>` makes a stormy chunk get lightning one tick in n (`weather.Ticker.SetLightningOdds`), `/lightning reset` goes back to BDS's 100000; `/tickspeed` does not change lightning, which is tried once a chunk tick. Assumed or left out: the snow rule's last check of the block below (a material flag BDS reads as a bit, taken here as a solid material or dirt, leaves or ice); the biome's snow limit is taken as snow_accumulation's maximum; lightning's skeleton horse trap, lightning rods, copper losing its rust and mobs other than players being struck (Helix has none); items and other entities are not hit; blocks' own reaction to rain (cauldrons filling) is not built; the sky flash timer is not kept; the doweathercycle game rule cannot be changed while running (no /gamerule); fog IDs are not checked against the resource packs.
- **Farming (written from BDS 1.26.60's code, not tested in game, package `block/farm`):** a hoe (any item tagged minecraft:is_hoe) used on dirt, grass or a dirt path makes farmland, on coarse dirt makes dirt, on rooted dirt makes dirt and drops hanging roots, with no check of what is above, as BDS's dirt blocks do; it works while sneaking, as BDS's useItemOn allows hoes, and except on rooted dirt it plays the use-on sound with the new block and wears the hoe a point (not in creative). Farmland's random tick wets it fully when water is within 4 blocks on x and z at its level or one up, else dries it a step, and dry farmland with no crop, stem or torchflower on it turns to dirt; it turns to dirt too under a solid block, and when a player lands on it (past half a block of fall, at odds growing with the fall, with the mine ability). Wheat, carrots, potatoes, beetroot and torchflower crops are BDS's CropBlock definition (growth base 25, grows from light 9, survives from light 8 or under the open sky, age 7): a random tick grows one stage at odds of one in 25 / speed + 1, the speed counting the farmland under and around (3 for wet, 1 for dry, a quarter off the middle) and halved by the same crop on a diagonal or on both an x and a z side; crops and stems can only be placed on farmland and break with their drops when it goes. Melon and pumpkin stems grow the same way and, fully grown, put their fruit on a random side that is air over a dirt-tagged block and face it; changing that side lets go. Bone meal adds 2 to 4 stages (a creative player's crop grows fully; the torchflower crop goes 0 to 1, then to the end; a stem 2 to 4) with BDS's growth particles, and is used up outside creative. Whether a crop sees the sky is taken from full sky light (BDS reads its height map), and which block a landing player tramples is the one 0.2 under the feet (Helix's choice). Rain on the block above wets farmland too (since the weather was built). Bone meal on a grass block (BDS's GrassBlock onFertilized, needs air above): 48 tries, each a walk of 1 to 3 steps from the block above (x and z -1 to 1, y down one in 9 else up one in 8) that stops on a block not over a grass block or a solid one; where it ends, in air, a flower one in 8, else a fern one in 7, else short grass, and on short grass with air above, one in 10, tall grass. The flower is BDS's by biome tag: flower_forest picks from the red flower list (poppy, blue orchid, allium, azure bluet, red, orange, white and pink tulips, oxeye daisy, cornflower, lily of the valley) by BDS's flower simplex noise (Random 2345, one octave, worldgen's port) at x/48, z/48, a blue orchid becoming a poppy; plains tulips where that noise at x/200, z/200 is under -0.8, else a dandelion one in 4, else poppy, azure bluet, oxeye daisy or cornflower; swamp a blue orchid; pale_garden a closed eyeblossom; meadow or birch (not hills) wildflowers of growth 0 to 2; forest or forest_generation (not taiga or extreme_hills) a lily of the valley or a dandelion; else a dandelion one in 3, else a poppy. Bone meal on short grass or a fern grows tall grass or a large fern, with air above and dirt, grass, podzol, coarse dirt, mycelium, rooted dirt, moss, pale moss, mud, muddy mangrove roots or farmland below. A dispenser with bone meal fertilizes the block in front: if it grew, a click, the growth particles and one bone meal used; else a failed click (data 1000) and nothing used; it smokes either way (BoneMealItem's dispense). Assumed: the flower forest list is the red flower group's order as BDS builds it (read from its static data, not checked at runtime); "solid" for the walk is Helix's attach table's solid list; whether the chosen flower may stand there is not asked (it always stands on a grass block). **The other plants (written from BDS 1.26.60's code, not tested in game, `block/farm/plants.go`):** the torchflower crop grows a stage at a time as the other crops do and becomes a torchflower at age 7 (TorchflowerCropBlock's stage for an age past 6), bone meal taking it from 0 to 1, then to the flower. Pitcher crops grow from their lower half at the crops' odds and light 9, to growth 4, two blocks tall from growth 3 (only with air above); the upper half stays only on its lower half, and the lower only on farmland and, from growth 3, under its upper half, so breaking either half takes the other; bone meal adds a stage (not on the upper half); a full crop drops a pitcher plant, else a pitcher pod. Nether wart grows one in 10 random ticks to age 3, with no light needed, and stays only on soul sand; bone meal does nothing. Sweet berry bushes grow one in 5 random ticks to growth 3 and stay on BDS's plant soil list (the one tall grass uses); bone meal adds a stage, or grows it fully for a creative player; clicking one from growth 2 drops its drops (1 to 2 berries at growth 2, 2 to 3 when full), plays the pick sound and sets it back to growth 1, except with bone meal in hand on a bush not fully grown, which takes the bone meal. Cocoa grows one in 5 random ticks to age 2, stays only on a jungle log or jungle wood (stripped or not) on the side its direction names, and bone meal adds a stage. Sugar cane, with air above and fewer than 3 in the column, grows a year older each random tick and at age 15 puts a new cane on top; it stays on sugar cane, or on a dirt or sand block with water (either layer) or frosted ice beside that block, and breaks on its random tick or next tick otherwise; bone meal grows the column to 3 blocks where there is air. Cactus grows the same way (at full height it still ages to 8), and at age 7 may grow a cactus flower on top instead, 10 in 100, or 25 in 100 when 3 tall; it stays only with no solid block or lava beside it, no lava above and cactus or sand under it; bone meal does nothing. Assumed: the tags BDS's sugar cane and cactus read are taken as the dirt and sand tags (their names are built at startup and were not read); a flag of the block below sugar cane and of the block in cocoa's second layer that BDS checks (byte 33, bit 2) is not ported; cactus's side test reads BDS's material solid bit as Helix's solid material; the pitcher crop's mayPlaceOn is taken as farmland; BDS's pitcher growth checks for air above when growing from 2, Helix whenever it grows past 3 from below it; the berry pick sound is taken as block.sweet_berry_bush.pick. **Bamboo and kelp (written from BDS 1.26.60's code, not tested in game, `block/farm/bamboo.go`):** a bamboo sapling or stalk's first random tick sets its age_bit; after that, one in 3, with air above lit to 9, a sapling becomes bare thin bamboo with a thin small-leaved stalk on top, and a stalk grows a new top while its column is shorter than 12 plus BDS's hash of x and z mod 5. A new top is thick with large leaves when the stalk under it is thick or the one two down has leaves, else thin with small leaves; when it is placed (BDS's onPlace, players' bamboo too) the stalk under it gets small leaves (thick unless it is thin with no bamboo under it) and a bamboo two down loses its leaves and turns thick. Bamboo needs no water or lava in its block and stands on bamboo, a bamboo sapling, a grass block, or a dirt (not farmland), sand or gravel block; bone meal grows a sapling, or a stalk one block while shorter than its height. Kelp placed on anything but kelp takes a random age 0 to 24 and, with a water source above, a growth tick one more than a geometric draw (BDS's p 0.0001025, about 9750 ticks on average) away; the tick puts kelp one older on top and gives it its own growth tick, up to age 25. Kelp stays in a water source on kelp or a solid block that is not magma or soul sand; bone meal brings the top kelp's growth tick to the next tick. Assumed: the one block BDS leaves out of the dirt tag for sugar cane and bamboo is taken as farmland (a one-block list BDS fills at startup); bamboo's onPlace and its sapling's tag list were read in part; kelp's support below is Helix's attach table's solid list, and a startup list of other blocks kelp refuses was not read; bone meal on kelp works without the pending tick BDS looks for; Helix's own random numbers replace BDS's, so the draws match in kind, not value. **Cactus and berry bush damage (written from BDS 1.26.60's code, not tested in game, `actor/player/combat_burning.go`):** each tick the blocks inside a player's or dropped item's box (shrunk by 0.001, the walk fire uses) are looked at; a cactus deals 1 contact damage (cause 1) and a sweet berry bush past growth 0 deals 1 to a player that moved more than 0.003 blocks along x or z, through the normal hurt (its 10 hurt ticks, armour); creative and spectator take nothing. A dropped item touching a cactus loses 1 of its 5 health each tick (no hurt cooldown, as BDS's ItemActor), so it is gone in five ticks; berry bushes leave items alone (BDS hurts only mobs). Death messages death.attack.cactus and death.attack.sweetBerry. Jumping on a berry bush does nothing in BDS. Assumed: BDS keeps one touched block per tick, written by whichever system runs last; Helix prefers a cactus when both are touched; the movement checked for berries is the client's last delta (BDS's posDelta). The berry bush slowdown (0.8, 0.75, 0.8) is the client's own; no server movement uses it yet. **Saplings (written from BDS 1.26.60's code, not tested in game, `block/farm/sapling.go`, trees by worldgen's `PlaceFeature` through `generator.Vanilla.GrowFeature`):** a sapling's random tick, with light 9 above, one in 7, sets its age_bit, or grows it once set. Growing: with a 2x2 tree and a 2x2 of the same sapling around it (looked for to +x+z, +x-z, -x+z, -x-z), the four turn to air and the 2x2 tree grows at the square's lowest corner; else with a beehive tree, 5 in 100 when a flower (BDS's 25 blocks, tulips, cherry leaves and spore blossom among them) is within 2 blocks at the sapling's level, that tree; else its own tree; a tree that fails puts the saplings back. Trees: oak random_oak_tree_from_sapling (beehive variant), spruce select_standing_spruce (2x2 mega_spruce), birch birch_tree (beehive), jungle select_undecorated_jungle (2x2 mega_jungle), acacia savanna_tree, dark oak only the 2x2 select_roofed_tree, cherry cherry_tree (beehive), pale oak only the 2x2 pale_oak_tree; `Ticker.SetSaplingTrees` changes them. Bone meal: a dark or pale oak sapling outside a 2x2 takes none; a creative player's sapling grows at once; otherwise 45 in 100 it takes the age_bit step or grows, and the bone meal is used either way. The tree's blocks are set with neighbour updates and its block ticks queued. Assumed or not built: bee nests come without their bees or block entity (worldgen gives none); a tree reaching past the region's loaded chunks loses those blocks; Helix's random numbers replace BDS's. Worlds that are not vanilla (flat, void) build a vanilla overworld for trees on another goroutine at start, and saplings there grow only once it is ready (Helix's choice). BDS's SaplingBlock also registered select_poplar_tree_feature for a sapling not found among the vanilla blocks; not ported. Mangrove propagules and azaleas are other blocks, not built. Not built: placing bamboo on the ground making a bamboo sapling (BDS's placement rule for bamboo is not ported), cave vines, mushrooms, chorus, mobs trampling.
- **Boats (written from BDS 1.26.60's code, not tested in game):** every boat, chest boat and bamboo raft (woods 0 oak to 10 poplar as BDS registers them, `actor/player/vehicle_boat.go`). Placing is BDS's: only on a block's top with air above, at the point clicked, turned to the player's yaw plus 90, refused when an entity other than a dropped item is in BDS's check box, the item's name kept as the boat's. Hits are BDS's: integrity 40, back a point a tick, damage times ten off, broken at 0 or at once by a creative player; breaking drops the boat's own item (named as the boat) unless creative or doentitydrops is off, and a chest boat spills its items first. Riding uses entities/boat.json's seats (one in the middle, two side by side, the raft's higher, a chest boat's one front seat), rotation locked to 90 and turned -90. The driver's client predicts the boat, as in BDS (whose server ignores a client's MoveActorAbsolute in 1.26.60); Helix takes the boat's place from the driver's PlayerAuthInput, whose position is the boat's own when the input names it as the client-predicted vehicle (measured in game with the `-debug` boat trace: the reported y is the boat's float height; not yet found in BDS), turned by its vehicle rotation (taken as pitch then yaw, not yet checked). Chest boats open as a plain container window like a chest cart when used crouching or asked for by Interact, 27 slots, saved with the boat. An empty boat moves by itself (`actor/player/vehicle_boat_physics.go`) as BDS 1.26.60's systems run it: the buoyancy timer (speed times 30 plus 1, times 0.05, big waves 0.03 odds at 10 times), gravity ((vy - 0.04) * 0.98), the float (how far below its waterline, the waves' (sin + 1) * 0.035, a climb of at most vy * 0.7 + 0.05), the friction (0.9 in water, the block it rests on while on the ground, none in the air), then a move through the blocks' collision boxes; explosions push it. A boat's position is BDS's: 0.375 ('s height offset) above the bottom of its box, added when it is placed as BDS does, and saved that way; boats saved before this sit 0.375 too low once. Every boat sends BDS's buoyancy JSON in actor data 121 (BuoyancyData, written by JsonCpp's FastWriter), which the client needs to float a boat, its own driven one included. Whether it floats compares its position with BDS's liquid height (a source reaching the block's top, a ninth higher than Helix's other liquid surface). Which order BDS runs the friction against the move is not read yet (Helix slows it first, as Java did); waves is BDS's movement type 1 (checked in the JSON writer). A player who leaves the game in a boat keeps the seat (saved in BDS's LinksTag, the cushion's way, now shared in `actor/player/vehicle_keep_seat.go`) and is put back when it returns near the boat, once the boat has been shown to it (a link sent before the boat's AddActor left the client not predicting it, so the boat sat a seat's height low). Getting out lands the rider standing on the boat over its seat, the vehicle's top or one or two blocks higher where there is room: the upward one of the three landing searches BDS picks from; which components make BDS pick it for a boat is not read yet, it matches what BDS does in game. Players push an empty boat as BDS does from the player's side (legacy_boat push): touching it with the box grown 0.2 sideways pushes it away at min(1, 1/d) * 0.1 * 0.5 per tick, not when closer than 0.55, sneaking, riding, or right after getting off it until they part; a steered boat is not pushed. Where BDS runs the push against the boat's buoyancy systems is not read yet (Helix adds it before the float). With `-debug` the boat logs when its driver's client starts or stops predicting it. With `-debug` an empty boat logs its position for two seconds after its driver gets out, to compare the server's float with the client's. Leads on boats (`actor/player/vehicle_boat_leash.go`, from BDS 1.26.60/1.26.70's code, not tested in game): a lead ties a boat to the player (used up outside creative, riders do not stop it), the holder's use takes it off and drops the lead; a player leading mobs who uses a boat ties them to it (leashable_to, tried first); boats tie to fences, drop their lead when the holder dies, leaves or goes too far (10 blocks), and save the holder as LeasherID. Past the soft distance (2) the dampened spring pulls an unsteered boat: past the hard distance (4) by the extra distance (times 0.3 while it already moves towards the holder), across times 0.8 and up times 0.2, plus 0.11 of the gap to the holder's velocity. Not matched: the happy ghast holder's quad_dampened spring (four anchors that also turn the boat) runs as the dampened one; the leash plugin events hear mobs only. Not built: lava damage, pulling mobs in, dispensers placing boats, hoppers taking from chest boats, the paddles other players see, keeping riders across a restart, mobs pushing boats (entity's PushActors has the rule; Helix does not run it on boats yet), boats pushing each other.
- **Riding (written from BDS 1.26.60's code, not tested in game):** its own package, `ride`, for anything with a rideable component, used by minecarts first and meant for mobs later. Who may get on (seats free, family, width, crouching), which seat each rider gets by how many ride, seat offset with the rider's height added, position turned with the vehicle, seat data and links, and where a rider lands (`ExitVehicleSystem`: beside, behind and ahead of the vehicle, on its level, a block up, a block down, else on top). The server puts a rider in its seat and riders use no hunger. Not done: the `on_top_center` and `look_direction` dismount modes (they land on top), `rotate_rider_by` expressions, pulling mobs in, steering, comparing what is sent with BDS. One block property BDS lets a rider land in is not identified yet.
- **Furnaces, blast furnaces and smokers (written from BDS 1.26.60's code, not tested in game):** `actor/player/container_furnace.go`, as a `Chest` with a `machineSpec` like hoppers, with BDS's numbers in helix-data's furnace table of `items.json`. One item smelts in 200 ticks in a furnace and 100 in a blast furnace or smoker, from the recipes BDS sends for each block. Fuel burns for the cook time times the item's share from BDS (coal and charcoal 8 cooks, coal blocks 80, logs, planks and other wood 1.5, sticks and saplings 0.5, lava buckets 100 and leave the bucket; nether wood is no fuel), so a blast furnace burns fuel twice as fast. A furnace lights when it has something to smelt, cools by 2 ticks a tick when it cannot cook, starts again when the input changes, swaps between its lit and unlit block keeping its slots, plays its sound every 20 to 99 ticks while lit, and turns a bucket in the fuel slot into a water bucket when it dries a sponge. Players get the experience of what they take out at once, as orbs, rounded at random; items hoppers take out store theirs, which a broken furnace gives as orbs with what its result slot is worth. Hoppers feed the input from above and fuel from the sides, and take the result and empty buckets from below; players can only put fuel in the fuel slot and nothing in the result. Saved as BDS saves it (BurnTime, CookTime, BurnDuration, StoredXPInt). API: `Systems.FurnaceFuel`, `FurnaceResult` (return false to stop an item smelting, per furnace if wanted) and `FurnaceXP`; `OnFurnaceBurn` (change the burn time, cancel, or clear `Consume` for free fuel) and `OnFurnaceSmelt` (change the result, cancel, or keep the input); `Chest.Furnace()` reads and sets burn time, cook progress, stored experience and the cook speed (`SetCookTicks`, not saved). Not done: the fuel aux value BDS also sends to the window, the achievements BDS sends, and recipes placed from the recipe book into the furnace. The window's data keys are the protocol package's, not checked against BDS.
- **Repairing two items in the crafting grid (written from BDS 1.26.60's code, not tested in game):** `actor/player/container_craftrepair.go`, BDS's repair item special recipe (found by its UUID in CraftingData, so the grid and the recipe book both work). Exactly two items, of one kind that has durability, one of each, anywhere in the inventory's or a table's grid. The result is a new item of that kind whose durability is the two items' added up plus a twentieth of the most, capped at full; it keeps nothing of the inputs (enchantments, names, earlier anvil work, trims all go) except curses, which both items pass on. An item whose repairable component names its own kind (only spears in vanilla) is instead repaired through that rule, each way round, keeping the less damaged one with all its data, plus the other's curses. Anvils (material, two of one item, books) and grindstones were already built (`actor/player/container_anvil.go`). API: `Systems.CraftRepair`, `OnCraftRepair`. To try repairs, `Player.SetHeldDamage` (with `Held`, `MaxDamage`, `ItemStack.Damage`) sets the damage of the item in hand, and with `-testcmds` `/damageitem <amount>`, `max` or `fix` does it from the game (never breaking the item, refusing one that cannot be damaged).
- **Signs and hanging signs (written from BDS 1.26.60's code; the lead checked writing, glow ink, ink sacs and dyes in game on 2026-11-05, nothing compared with BDS side by side):** `actor/player/block_sign.go`. All 13 woods' standing, wall and hanging signs place as BDS's SignItem and HangingSignItem do: a sign never under a block, standing on top (16 ways), on the side clicked otherwise; a hanging sign under a block (attached and turned 16 ways when sneaking or when the block above has no full underside, else 4 ways) or hung from any other face across it, turned to face the player. Placing opens the editor on the front. The block entity saves FrontText, BackText (text, owner, colour, glow, outline, formatting) and IsWaxed as BDS does, and is sent with LockedForEditingBy. Clicking a sign opens the side the player sees (BDS's rule from the sign's rotation, taken from the block's middle rather than the sign's shape); honeycomb waxes it (then only the waxed sound plays), a glow ink sac makes that side glow, an ink sac takes the glow off, a dye colours the text with BDS's colour table, each only when there is text and something changes, and each used up outside creative. Adventure players cannot change signs, and a sign open in someone's editor is theirs until they finish. The client's edit is taken per side whose text changed, owned by the editor's XUID; Helix takes it only from the player editing (BDS's packet handler before that was not read). Standing and wall signs fall without solid material below or behind, ceiling hanging signs without something to hang from (a lantern's rule, BDS's support check read only roughly), side hanging signs never. API: `SignAt`, `SetSignAt`. Not built: signs that come with text on the item, a hanging sign lining up with one above it, text filtering, signs saved before 1.20's two sides.
- **Banners and the loom (written from BDS 1.26.60's code, not tested in game):** `actor/player/item_banner.go` and `actor/player/container_loom.go`, with BDS's pattern table, dyes and pattern items in helix-data's banner table of `items.json` (dumped from BDS's memory). A banner goes standing on top of a block (turned the 16 ways a sign turns, by where the player looks) or hanging on the side clicked, never under a block, and only against a block whose material is solid; it falls off when that block goes. Its block entity saves Base, Type and Patterns as BDS does and is sent to clients so they draw it. Breaking it drops the banner with its colour as the aux value and its patterns and type in the tag, which placing brings back; pick block does the same. The loom opens its window and works out the result itself from the slots the server holds: a known pattern, a normal (not ominous) banner with fewer than 6 patterns, one of the 16 dyes (ink sacs, lapis, bone meal and cocoa beans are not dyes here, as in BDS), enough banners and dye for how many the client asks to make at once, and the pattern's own banner pattern item for creeper, skull, flower, Mojang, bricks, bordure, piglin, globe, flow and guster (never used up), nothing in that slot for the rest. One banner and one dye are used per banner made. As in BDS the loom also accepts the base and illager patterns with no item. API: `Systems.Loom` (what a loom makes), `OnLoom` (change or refuse a result), `Setup.Banners` (change the patterns, dyes, pattern items and the limit), `BannerAt` and `SetBannerAt`. **Shields with banners:** a shield and a banner anywhere in the crafting grid make the shield with the banner's colour (Base) and patterns, keeping the shield's own data, as BDS's shield recipe does (found by the UUID BDS sends it under in CraftingData, so the recipe book and grid both work); a shield that already has a banner takes none, a banner with more than 6 patterns is refused, and an ominous banner gives the illager pattern in white. Other items in the grid are not looked at, as in BDS, and are used up. API: `Systems.ShieldBanner`, `OnShieldBanner`. Not built: washing a pattern off a banner or shield in a cauldron (Helix has no cauldrons), the other banner crafting recipes (copying, adding a pattern on the crafting table), ominous banners from raids and loot (an ominous banner loaded from a world keeps its type).
- **Redstone (written from BDS 1.26.60's code, not fully tested):** the lead has checked in game that wire, repeaters, torches, lamps, copper bulbs and comparators work, but only those basics. Nothing has been compared with BDS side by side, and timing, large circuits and edge cases are unproven, so do not treat redstone as one-to-one yet. The circuits are the new `redstone` library, connected by the `block/circuit` package: wire with BDS's connection rule, breaking a tick after losing its support, torches, repeaters, comparators, levers, buttons, redstone blocks, lamps, doors, trapdoors and fence gates. Wire, repeaters and comparators can only be placed where they survive. Items named differently from their block place it (redstone, repeaters, comparators, string, sugar cane, seeds, crops, berries, cocoa); seeds and crops have no check of what they stand on. Comparators save their output in BDS's block entity and read chests, saved containers, composters, cauldrons, cakes, candle cakes, end portal frames, beehives, respawn anchors and copper bulbs, through a solid block too, with BDS's click sound. Circuits move with their chunks when regions merge or split. Pistons and sticky pistons (BDS's push table, 12 block limit, slime and honey, blocks breaking, block entities carried along), hoppers, dispensers and droppers are built but untested in game. Pistons push dropped items, lit TNT and players out of the way and carry what stands on a block moving sideways (a straight push, not BDS's full sweep: no slime bounce, and only players stop at blocks; a player's client gets a movement correction), a moved double chest loses its partner, hoppers work with chests, hoppers, dispensers, droppers and furnaces (no composters or minecarts), and a dispenser throws every item but TNT, water buckets, lava buckets and empty buckets out as an item (no arrows, fish or powder snow buckets and so on; water still pours in the nether). Observers, pressure plates (wood for anything, stone and blackstone for mobs, weighted by count, seen by players and dropped items), note blocks (BDS's instrument table, tuning, saved note) and trapped chests are built but untested in game. Daylight sensors (written from BDS's code, not tested in game) read the sky every 20 clock ticks and give power by the sun, inverted ones by what the sky lacks; weather is left out as Helix has none, and they read the stored sky light (`Region.SkyLight`). Buttons (not tested in game) can only be placed on, and fall off without, a block whose face holds things, so not on doors, and arrows press and hold wood buttons and wood plates (BDS's box for buttons; a projectile's box on plates is assumed centred on it). Target blocks are built from BDS's code: a projectile's hit (`Host.HitTarget`) gives 1 to 15 by how near the centre of the face it lands, for 8 ticks or 20 for an arrow or trident, and `/targettest` with `-testcmds` does the same without one. A punch does nothing, as in BDS. Not ported: a flag BDS sets on the target's component whose meaning was not found, and its telemetry and script events. Note particles have no colour. Tripwire hooks and tripwire (attaching, setting off, cutting with and without shears, sounds) are built but untested in game. TNT and explosions are built from BDS's code but untested in game: redstone, flint and steel, fire charges, Fire Aspect, dispensers and other explosions light TNT; explosions break blocks by BDS's rays and resistance, drop items, hurt and push players, items, orbs, lit TNT and projectiles (a blast with no actor behind it, such as a bed's, takes projectiles away; TNT, mobs and wind charges only push them, as BDS), and can be run by plugins (`Explosion`, `Host.Explode`, `OnExplosion`, `Systems.Explode`, `Exploded`, `Blastable`, `Host.SpawnTNT`). Shields do not stop blasts yet, pistons push lit TNT only as straight pushes, and game rules are read when the world opens. Jukeboxes and music discs are built from BDS's code but untested in game: a disc goes in and plays, a click throws it out, the jukebox gives full power while the song lasts, a comparator reads the disc's level from BDS's table, and breaking it drops the disc. Hoppers do not feed jukeboxes (not checked in BDS). Water and lava flowing in front of an observer fire it, as in BDS; a block set to the state it already has no longer wakes observers. Comparators read 0 from lecterns, item frames, command blocks, crafters, chiseled bookshelves, shelves, sculk sensors, creaking hearts, copper golem statues and detector rails, whose block entities or carts are not run yet. Bells ring when clicked from the right side or when power comes, change between side and between-two with their holders, and fall without one. Crafters take items evenly over the enabled slots, make crafting table recipes on a redstone pulse into the container in front or out of the front, and comparators read them; recipes made in code (fireworks, banner copies) do not craft yet.
- **Everything else** (mobs, combat, commands, UI) comes after core player gameplay.
  [API_DESIGN.md](https://github.com/helix-bedrock/.github/blob/main/API_DESIGN.md) lists which
  topics are designed.
- **The API is not stable yet.** Names and behaviour may still change between commits.

</details>
