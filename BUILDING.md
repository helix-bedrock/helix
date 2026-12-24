# Building and running Helix

## Requirements

- Go 1.26.5 or newer (the version in `go.mod`). Nothing else: the libraries Helix uses are
  fetched by Go on the first build.

## Run a server

```bash
git clone https://github.com/helix-bedrock/helix
cd helix
go run ./cmd/helix
```

Settings are in `server.properties`, written with the defaults if missing. The world is
`worlds/Bedrock level`.

## Become an operator

Nobody is an operator at first, so commands such as `/gamemode` are refused in game. Add yourself
to `permissions.json` in the server folder (Helix creates it empty on the first run), then restart
the server or type `permission reload` in its console:

```json
[
  { "permission": "operator", "name": "YourGamertag" }
]
```

The first player signed in to Xbox Live who joins with that name is bound to it by their XUID, so
nobody else can take it later. With `online-mode=false` the list grants nothing. You can also type
`op <player>` in the server's console.

## Build a program

```bash
go build ./cmd/helix
./helix
```

This makes `helix.exe` on Windows and `helix` elsewhere.

For another system, set `GOOS` and `GOARCH`, for example a Linux server from Windows:

```bash
GOOS=linux GOARCH=amd64 go build -o helix ./cmd/helix
```

In PowerShell, which sets variables for the whole window:

```powershell
$env:GOOS = "linux"; $env:GOARCH = "amd64"
go build -o helix ./cmd/helix
Remove-Item Env:GOOS, Env:GOARCH
```

## Options

`go run ./cmd/helix -h` lists them all. The ones most often used:

| Option | What it does |
|---|---|
| `-config file` | the settings file (default `server.properties`) |
| `-testcmds` | stand-in commands while the real ones are built: `/gamemode`, `/damageitem`, `/enchanttest`, `/tune` and more |
| `-debug` | log every packet players send, and other details |
| `-trace Name,Name` | log these packets whole, both ways |
| `-log-file file` | also write the log to a file |
| `-export-bds folder` | write the world as a BDS world into the folder, then exit |
| `-pprof localhost:6060` | serve Go's profiler, to see where time goes |

## Working on the libraries too

To build Helix against your own copies of its libraries (protocol, world, worldgen, entity
and the rest), put them side by side and add a `go.work`, as `SETUP.md` in the
[helix-bedrock/.github](https://github.com/helix-bedrock/.github/blob/main/SETUP.md) repo
explains. Never commit the `go.work`.

## Platform notes

### Android (Termux)

The build fails with:

```
link: github.com/wlynxg/anet: invalid reference to net.zoneCache
```

A network library Helix uses (through pion) reaches into Go's `net` package on Android,
which Go 1.23 and later block by default. Turn that check off when building:

```bash
go run -ldflags=-checklinkname=0 ./cmd/helix
go build -ldflags=-checklinkname=0 -o helix ./cmd/helix
```

or once per shell: `export GOFLAGS=-ldflags=-checklinkname=0`. Other systems are not affected.
