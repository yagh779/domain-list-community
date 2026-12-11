# domain-list-community (fork)

**English** | [简体中文](README.zh.md)

A minimal repackaging fork of
[`v2fly/domain-list-community`](https://github.com/v2fly/domain-list-community).
It does not maintain its own domain data. It rebuilds a trimmed `dlc.dat`
directly from the upstream source tree (the `data/` directory) that contains
exactly the data required by two sing-box rule-sets in
[`yagh779/sing-geosite`](https://github.com/yagh779/sing-geosite):

| Entry | Content | Feeds tag |
| --- | --- | --- |
| `cn` | The `cn` closure resolved with inclusion bans (`@-attr`) ignored, keeping only domains tagged `@!cn` | `cn@!cn` |
| `geolocation-!cn` | Upstream `geolocation-!cn`, keeping only domains tagged `@cn` | `geolocation-!cn@cn` |

Only `dlc.dat` and `dlc.dat.sha256sum` are published, on the `release` branch.

## Why the two tags look the way they do

`geolocation-!cn@cn` is the upstream `geolocation-!cn` list resolved normally,
so it is identical to what upstream v2fly builds.

`cn@!cn` needs a different resolution: upstream excludes overseas-only services
from `geolocation-cn` with ban filters such as `include:airchina @-!cn` and
`include:icbc @-!cn`. Resolving the `cn` closure with those bans **ignored**
keeps every domain tagged `@!cn`, which is the set sing-box needs for `cn@!cn`.
This is done by `internal/dlc`'s `IgnoreBanAttrs` option.

## Data sources

- Both tags are derived from the source tree of
  [`v2fly/domain-list-community`](https://github.com/v2fly/domain-list-community)
  (its `data/` directory). No pre-built `dlc.dat` from any third party is used.
- The parser and inclusion resolver are a port of the upstream build program,
  kept in [`internal/dlc`](internal/dlc/dlc.go).

## Build pipeline

The `Build dlc.dat` workflow ([.github/workflows/build.yml](.github/workflows/build.yml))
runs on a daily schedule (`30 20 * * *` UTC) and on manual dispatch:

1. Download a fresh checkout (tarball) of the upstream source tree.
2. Build a candidate `dlc.dat` from `.work/v2fly-src/data` with `cmd/build`.
3. Compute a stable fingerprint of each target tag (`cn@!cn`, `geolocation-!cn@cn`)
   and compare it with `sync-state.json`.
4. Stop without publishing when both fingerprints are unchanged (unless a manual
   run forces a rebuild).
5. Push the trimmed `dlc.dat` with its checksum to the `release` branch.
6. Commit the updated `sync-state.json` back to `master`.

`sync-state.json` stores both fingerprints under their tag names:

```json
{
  "cn@!cn": "<sha256>",
  "geolocation-!cn@cn": "<sha256>"
}
```

## Local usage

```sh
# build the trimmed dlc.dat from a checkout of the upstream source tree
go run ./cmd/build <v2fly-src/data> dist/dlc.dat

# fingerprints of the two tags
go run ./cmd/sync hashtag dist/dlc.dat 'cn@!cn'
go run ./cmd/sync hashtag dist/dlc.dat 'geolocation-!cn@cn'
```

## Repository layout

| Path | Purpose |
| --- | --- |
| `internal/dlc/` | Ported upstream parser and inclusion resolver |
| `cmd/build/` | Builds the trimmed `dlc.dat` from the upstream source tree |
| `cmd/sync/` | Stable tag fingerprint helper for change detection |
| `sync-state.json` | Last-published tag fingerprints |

The upstream `data/` tree (thousands of per-category lists) is fetched at build
time and is not committed; the upstream build program, its tests and helper
packages are replaced by the ported parser in `internal/dlc`.

Domain rule syntax (`domain:`, `full:`, `keyword:`, `regexp:`, `@attr`, `include:`)
follows upstream; see the
[upstream README](https://github.com/v2fly/domain-list-community#structure-of-data)
for details.
