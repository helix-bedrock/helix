# Helix in detail

The short version is the [README](../README.md).

## How it is checked

Helix follows Minecraft 1.26.70 (protocol 2259). Behaviour comes from the decompiled Bedrock
Dedicated Server (BDS), 1.26.60 and 1.26.70, compared with other
servers (PocketMine-MP, PowerNukkitX, Allay) and checked against BDS itself: the packets a player is
sent, the world files BDS writes and what happens in game. The decompiled code is **not** in this
repo; it was only used to read how the game works.

## Why Helix?

No Bedrock server software matches the official Bedrock Dedicated Server (BDS) one-to-one yet.
Helix aims to be the first: every mechanic works exactly as it does in BDS, so a survival server
plays the same as vanilla.

Helix is BDS, but better. It is built to run any kind of server and gives you access to everything,
from the lowest level (packets, chunks, ticks) to the highest (gameplay, mobs, worlds). Every
mechanic is the BDS one by default but can be replaced, and the API aims to be as rich as possible: richer than PocketMine-MP,
PowerNukkitX and Allay on Bedrock, and on par with what Paper gives Java Edition servers. Vanilla
features are modules built on the same public API plugins use, so a Skyblock or minigame server can
turn them off, keep the fast core and replace anything, down to the engine's fundamentals. Regions
tick on many cores at once, so large servers stay smooth.

## Quick Start

```bash
go run ./cmd/helix
```

Building a program, the options, working on the libraries and platform notes (Android) are in
[`BUILDING.md`](../BUILDING.md).

Settings are in `server.properties`, written with the defaults if missing. The server opens the world
in `worlds/Bedrock level`. Add `-testcmds` for stand-in
commands anyone may use: `/gm` (game mode), `/damageitem` (wear the held item, to try repairs),
`/enchanttest`, `/tune` and more.

## Features

- **Same as vanilla:** the login, the registry packets, the world format and the game rules follow
  BDS 1.26.70 (most systems were written from 1.26.60 and checked against 1.26.70's data).
- **Everything replaceable:** registry entries and packet handlers can be added, replaced or wrapped
  by plugins, also while running.
- **Data-driven:** blocks, items, biomes, entities, creative items and recipes are loaded from
  Mojang's data in [helix-data](https://github.com/helix-bedrock/helix-data), not hard-coded.
- **The server decides:** items, inventories and craft results are held and worked out by the server.
  What a client sends is checked against that and never kept.
- **Multi-core:** regions tick in parallel and merge and split as players move.
- **BDS worlds:** converted on start (the original is kept) and exported back with `-export-bds`.

## Roadmap

Helix is **in early development and not ready for real servers yet**. The road to a stable release:

1. ✅ Engine core: networking, world storage, regions, terrain (done, Oct to Nov 2026).
2. 🟡 Every vanilla mechanic, one-to-one with BDS (in progress, aiming for summer 2027).
3. ⬜ Plugin API and custom content (2027 to 2028).
4. ⬜ Testing on real servers, then a stable release (around 2028).

Our **main focus right now** is checking every mob one-to-one: the same scenes run on BDS and on Helix, and
what differs gets fixed. Villagers, the Wither, the Nether mobs, illagers, golems and most hostile mobs and
animals have been through it.

As a rough estimate, Helix is **about 60% of the way to a stable release**.

These lists only cover what we know about: there are surely mechanics we have not found yet that still need to be added.

We are **actively looking for contributors**. If you know Go or Minecraft's mechanics, there is plenty to add: see
[Contributing](https://github.com/helix-bedrock/.github/blob/main/CONTRIBUTING.md).

What works and what is missing: [STATUS.md](../STATUS.md), and by feature on
[helixbedrock.com/progress](https://helixbedrock.com/progress/).

### Anti-cheat branch

The [`anti-cheat`](https://github.com/helix-bedrock/helix/tree/anti-cheat) branch holds Helix's
movement anti-cheat (speed, fly, phase, vehicles, knockback, the server's own movement simulation)
and the anti X-ray. **It does not fully work and is not stable at all:** normal players get a lot of
movement corrections, which is why it is kept off `main`. Main keeps the checks that are stable
(reach, aim, line of sight, break speed, air place, chest stealing, packet floods). If you want to
work on the anti-cheat, go for it: open a PR against the `anti-cheat` branch.

**The goal is to match the latest Minecraft version exactly.** After that, every time Minecraft
updates, Helix will be updated to the new version and gain everything the update adds. The project
is maintained.
