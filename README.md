<div align="center">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset=".github/header-dark.svg">
  <img src=".github/header-light.svg" alt="Helix" height="140">
</picture>

A Minecraft: Bedrock Edition server, written from scratch in Go

[![Minecraft](https://img.shields.io/badge/minecraft-1.26.70-black)](https://helixbedrock.com/progress/)
[![License](https://img.shields.io/badge/license-noncommercial-orange)](LICENSE)
[![Discord](https://img.shields.io/discord/1568071670097518763?label=discord&logo=discord&logoColor=white&color=5865F2)](https://discord.gg/Fbmc69Gqr7)

</div>

Helix aims to play exactly like the official Bedrock Dedicated Server (BDS), use every CPU core, and let
plugins change anything.

> **In early development, not ready for real servers yet.** See [what works](https://helixbedrock.com/progress/).

## Run it

```shell
go run ./cmd/helix
```

Then join from Minecraft. Settings are in `server.properties`, the world is in `worlds/Bedrock level`. A BDS
world in that folder is converted on start, and the original is kept.

## More

- [What works and what is missing](STATUS.md)
- [Building, options and platforms](BUILDING.md)
- [How Helix is checked, features, roadmap and anti-cheat](docs/README.md)
- [Website and guides](https://helixbedrock.com)
- [Contributing](https://github.com/helix-bedrock/.github/blob/main/CONTRIBUTING.md) and [AI policy](https://github.com/helix-bedrock/.github/blob/main/AI_POLICY.md)

## License

Free for noncommercial use: run servers with it, even ones that make money, and sell your own plugins, but
never sell Helix itself. See [LICENSE](LICENSE), the [extra permissions](ADDITIONAL-PERMISSIONS.md) and
[NOTICE.md](NOTICE.md). Not an official Minecraft product; not approved by or associated with Mojang or
Microsoft.
