<div align="center">

<img src=".github/helix-mark.svg" alt="Helix" width="120">

<p>
  <b>A source-available Minecraft: Bedrock Edition server engine in Go</b><br>
  BDS, but better: the same mechanics, with access to everything from the lowest level to the highest
</p>

[![Minecraft](https://img.shields.io/badge/minecraft-v1.26.70_(Bedrock)-black)](https://feedback.minecraft.net/hc/en-us/sections/360001186971-Release-Changelogs)
[![Go](https://img.shields.io/badge/go-1.26-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![License](https://img.shields.io/badge/license-noncommercial-orange)](LICENSE)
[![Status](https://img.shields.io/badge/status-in_development-orange)](https://helixbedrock.com/progress/)
[![Website](https://img.shields.io/badge/website-helixbedrock.com-2ea44f)](https://helixbedrock.com)
[![Discord](https://img.shields.io/discord/1568071670097518763?label=discord&logo=discord&logoColor=white&color=5865F2)](https://discord.gg/Fbmc69Gqr7)

</div>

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
go run ./command/cmd/helix
```

> [!WARNING]
> **Android (Termux):** the build fails with `link: github.com/wlynxg/anet: invalid reference to
> net.zoneCache`. A network library Helix uses (through pion) reaches into Go's `net` package on
> Android, which Go 1.23 and later block by default. Turn that check off when building:
>
> ```bash
> go run -ldflags=-checklinkname=0 ./command/cmd/helix
> ```
>
> or once per shell: `export GOFLAGS=-ldflags=-checklinkname=0`. Other systems are not affected.

Settings are in `server.properties`, written with the defaults if missing. The server opens the world
in `worlds/Bedrock level`. Add `-testcmds` for stand-in
commands while real ones are built: `/gamemode`, `/damageitem` (wear the held item, to try repairs),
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

Our **main focus right now** is adding every entity in the game and a fully working entity AI system.

As a rough estimate, Helix is **about 60% of the way to a stable release**.

These lists only cover what we know about: there are surely mechanics we have not found yet that still need to be added.

We are **actively looking for contributors**. If you know Go or Minecraft's mechanics, there is plenty to add: see
[Contributing](#contributing).

Live progress, by feature: [helixbedrock.com/progress](https://helixbedrock.com/progress/). Engine
notes with API names: [STATUS.md](STATUS.md). Updated 2026-12-02.

| Part | State |
|---|---|
| Networking and login (NetherNet, RakNet, Xbox Live, encryption, resource packs) | ✅ done |
| World storage (Helix's own format; BDS worlds converted on start, and back with `-export-bds`) | ✅ done |
| Registry (blocks, items, biomes, entities, creative items, recipes) | ✅ done |
| Chunks, regions (parallel ticking, merge and split), light, weather, day cycle | ✅ done |
| Vanilla terrain ([worldgen](https://github.com/helix-bedrock/worldgen)), the Nether and the End, portals | ✅ works in game |
| Players: movement, health, hunger, combat, shields, totems, elytra, beds | ✅ works in game |
| Inventory, containers, crafting, smithing, enchanting, anvils | ✅ works in game |
| Redstone ([redstone](https://github.com/helix-bedrock/redstone)), pistons, observers, TNT, rails and minecarts | ✅ works in game |
| Farming, plants, falling blocks, fire, fishing, bundles, fireworks | ✅ works in game |
| Mobs ([entity](https://github.com/helix-bedrock/entity)): spawning, fighting, equipment, drops | 🟡 works in game; **main focus now**, checked against BDS one mob at a time |
| Potions, tipped arrows, effects, brewing, crossbows, tridents, mace, spears, breeding, leads, spawners, armour stands | 🧪 built, being tested in game |
| Villages and trading, riding and taming, mob effects, maps, beacons, cauldrons, sculk sensors, beehives, curing villagers, golem building, structure loot | 🧪 built, being tested in game |
| Command system, selectors, `/give`, `/summon`, `/teleport`, `/kill`, `/effect`, `/difficulty`, `/msg` | 🟡 works; most vanilla commands still to add |
| Raids, Ender Dragon, Wither | ⬜ not started |
| Load testing (400 players in one region, heavy redstone, mass entities) | 🟡 test harness and scenarios built; bot players next |
| Plugin API (WASM plugins, sandbox, custom content) | ⬜ not started |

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

## Contributing

- **Found a bug or a difference from vanilla?** Open an [issue](https://github.com/helix-bedrock/helix/issues)
- **Want to contribute code?** Read the [contributing guide](https://github.com/helix-bedrock/.github/blob/main/CONTRIBUTING.md)
  and the [AI policy](https://github.com/helix-bedrock/.github/blob/main/AI_POLICY.md)

## License

Noncommercial use only: [PolyForm Noncommercial 1.0.0](LICENSE) with Helix's
[extra permissions](ADDITIONAL-PERMISSIONS.md). Anyone may use it, run servers with it
(even ones that make money) and sell their own plugins, but nobody may sell Helix or its
code. Helix's game behaviour is re-engineered from Minecraft's Bedrock Dedicated Server;
see [NOTICE.md](NOTICE.md). Not an official Minecraft product. Not approved by or
associated with Mojang or Microsoft.
